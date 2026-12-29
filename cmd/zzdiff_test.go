package cmd

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/hub"
	"github.com/AngeloRubens/dock2nano/internal/observe"
	"github.com/AngeloRubens/dock2nano/internal/output"
	"github.com/AngeloRubens/dock2nano/internal/plan"
)

type zzHub struct {
	*stubHub
	files []string
}

func (f *zzHub) FetchRecipe(ctx context.Context, p hub.Package, files []string) (*hub.Recipe, error) {
	f.files = append(f.files, fmt.Sprintf("%s %q", p.Ref(), files))
	return f.stubHub.FetchRecipe(ctx, p, files)
}

type zzRand struct{ *rand.Rand }

func (r zzRand) pick(s ...string) string { return s[r.Intn(len(s))] }
func (r zzRand) chance(p int) bool       { return r.Intn(100) < p }

var zzEnvPool = []string{
	"PG_VERSION=16.2-1.pgdg", "PG_VERSION=15.4", "PG_VERSION=11.3", "PG_VERSION=", "PG_VERSION=abc",
	"POSTGRES_VERSION=14.0", "POSTGRESQL_VERSION=11.3", "NGINX_VERSION=1.27.1", "APP_VERSION=2.0",
	"POSTGRES_PASSWORD=S3CRETpw", "POSTGRES_PASSWORD=", "POSTGRES_PASSWORD_FILE=/run/secrets/db-password",
	"POSTGRES_PASSWORD_FILE=/run/secrets/other", "POSTGRES_PASSWORD_FILE=", "POSTGRES_PASSWORD_FILE=relative/x",
	"POSTGRES_USER=app", "POSTGRES_USER=postgres", "POSTGRES_USER=eyberg", "POSTGRES_USER=",
	"POSTGRES_DB=example", "POSTGRES_DB=postgres", "POSTGRES_DB=", "MYSQL_ROOT_PASSWORD=S3CRETpw",
}

func (r zzRand) env(max int) []string {
	var out []string
	for i := r.Intn(max + 1); i > 0; i-- {
		out = append(out, zzEnvPool[r.Intn(len(zzEnvPool))])
	}
	return out
}

func TestZZDiff(t *testing.T) {
	outDir := os.Getenv("DIFFOUT")
	if outDir == "" {
		t.Skip("DIFFOUT not set")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for i := 0; i < 6000; i++ {
		t.Run(fmt.Sprintf("s%d", i), func(t *testing.T) {
			zzScenario(t, zzRand{rand.New(rand.NewSource(int64(i) + 1))}, filepath.Join(outDir, fmt.Sprintf("%05d.txt", i)), counts)
		})
	}
	for k, v := range counts {
		t.Logf("COUNT %s = %d", k, v)
	}
	fmt.Printf("COUNTS %v\n", counts)

	// ImageVersion, direct
	var b strings.Builder
	r := zzRand{rand.New(rand.NewSource(77))}
	for i := 0; i < 200000; i++ {
		ref := r.pick("", "docker.io/library/", "r:5000/a/") + r.pick("postgres", "POSTGRES", "postgresql", "Postgresql", "nginx", "postgres-x", "pg", "") + r.pick("", ":16", ":latest", ":alpine", ":16.2-alpine", ":v1", ":15") + r.pick("", "@sha256:ab")
		env := r.env(4)
		fmt.Fprintf(&b, "%q %q %q\n", ref, env, hub.ImageVersion(ref, env))
	}
	if err := os.WriteFile(filepath.Join(outDir, "imageversion.txt"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

func zzScenario(t *testing.T, r zzRand, out string, counts map[string]int) {
	h := newHubHarness(t, "app:1", nginxObserved(0))
	stub := &zzHub{stubHub: h.stub}
	h.app.Hub = stub

	images := []string{"postgres:16", "postgres", "postgres:latest", "postgresql:latest", "postgresql:15.4-alpine",
		"docker.io/library/postgres:16.2", "reg.io:5000/x/postgres:16", "pgvector/pgvector:pg16", "postgres:11",
		"nginx:1.27", "nginx", "app:1", "haproxy:2", "mysql:8", "myapp/postgres"}
	programs := []string{"/usr/lib/postgresql/16/bin/postgres", "postgres", "/x/POSTGRES", "/usr/sbin/nginx", "/usr/sbin/NGINX",
		"/usr/bin/haproxy", "/usr/sbin/mysqld", "/usr/bin/caddy", "/usr/sbin/apache2", "/usr/bin/app", "/usr/bin/python3.11"}

	results := map[string]*observe.Result{}
	nsvc := 1
	if r.chance(35) {
		nsvc = 2 + r.Intn(2)
	}
	var compose strings.Builder
	compose.WriteString("services:\n")
	secretsUsed := false
	var names []string
	for s := 0; s < nsvc; s++ {
		name := fmt.Sprintf("%s%d", r.pick("db", "web", "my_db"), s)
		img := r.pick(images...)
		if r.chance(40) {
			img = r.pick("postgres:16", "postgres", "postgres:latest", "postgresql:latest")
		}
		fmt.Fprintf(&compose, "  %s:\n    image: %s\n", name, img)
		h.dock.have[img] = true
		cfg := &docker.ImageConfig{Architecture: r.pick("amd64", "amd64", "amd64", "arm64"), Env: r.env(3)}
		h.dock.images[img] = cfg
		var prog string
		lower := strings.ToLower(img)
		switch {
		case r.chance(25):
			prog = r.pick(programs...)
		case strings.Contains(lower, "postg") || strings.Contains(lower, "pgvector"):
			prog = r.pick("/usr/lib/postgresql/16/bin/postgres", "postgres", "/x/POSTGRES")
		case strings.Contains(lower, "nginx"):
			prog = r.pick("/usr/sbin/nginx", "/usr/sbin/NGINX")
		case strings.Contains(lower, "haproxy"):
			prog = "/usr/bin/haproxy"
		case strings.Contains(lower, "mysql"):
			prog = "/usr/sbin/mysqld"
		default:
			prog = r.pick(programs...)
		}
		res := &observe.Result{Program: prog, Argv: []string{filepath.Base(prog)}, Env: r.env(2), UID: -1, GID: -1}
		if r.chance(30) {
			res.Children = 1 + r.Intn(3)
		}
		if r.chance(20) {
			res.StoppedEarly, res.ExitCode = true, r.Intn(3)
		}
		results[img] = res
		if env := r.env(5); len(env) > 0 {
			compose.WriteString("    environment:\n")
			seen := map[string]bool{}
			for _, e := range env {
				k, v, _ := strings.Cut(e, "=")
				if r.chance(4) && (k == "POSTGRES_DB" || k == "POSTGRES_USER") {
					v = "a\\nb"
				}
				if !seen[k] {
					seen[k] = true
					fmt.Fprintf(&compose, "      %s: \"%s\"\n", k, v)
				}
			}
		}
		if r.chance(15) {
			fmt.Fprintf(&compose, "    env_file: %s\n", r.pick("present.env", "missing.env"))
		}
		if r.chance(55) {
			secretsUsed = true
			compose.WriteString("    secrets:\n")
			switch r.Intn(5) {
			case 0, 1:
				compose.WriteString("      - db-password\n")
			case 2:
				compose.WriteString("      - source: db-password\n        target: /run/secrets/other\n")
			case 3:
				compose.WriteString("      - source: db-password\n        target: db-password\n      - source: second\n        target: db-password\n")
			case 4:
				compose.WriteString("      - second\n      - ext\n")
			}
		}
		if r.chance(12) {
			fmt.Fprintf(&compose, "    volumes:\n      - %s:%s\n", r.pick("./pw.txt", "vol"), r.pick("/run/secrets/db-password", "/run/secrets/other", "/data"))
		}
		if len(names) > 0 && r.chance(30) {
			fmt.Fprintf(&compose, "    depends_on:\n      - %s\n", names[0])
		}
		names = append(names, name)
	}
	if secretsUsed {
		fmt.Fprintf(&compose, "secrets:\n  db-password:\n    file: \"%s\"\n  second:\n    file: \"%s\"\n  ext:\n    external: true\n",
			r.pick("db/password.txt", "/srv/pw", "../up/pw", "with space/pw's", "./x/../pw", ".", "link/pw"),
			r.pick("second.txt", "/etc/passwd", "a\\tb"))
	}
	if strings.Contains(compose.String(), "vol:") {
		compose.WriteString("volumes:\n  vol: {}\n")
	}
	h.write("compose.yaml", compose.String())
	h.write("present.env", strings.Join(r.env(3), "\n")+"\n")
	h.write("db/password.txt", "S3CRETpw\n")
	if r.chance(10) {
		_ = os.Symlink("/etc", filepath.Join(h.dir, "link"))
	}

	h.app.Observe = func(ctx context.Context, o observe.Options) (*observe.Result, error) {
		h.observed = append(h.observed, o)
		src := results[o.Image]
		if src == nil {
			return nil, errors.New("no result for " + o.Image)
		}
		res := *src
		res.Sysroot = t.TempDir()
		conf := filepath.Join(res.Sysroot, "etc/nginx/nginx.conf")
		if err := os.MkdirAll(filepath.Dir(conf), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(conf, []byte(hubTestUserConf), 0o644); err != nil {
			return nil, err
		}
		return &res, nil
	}

	if r.chance(85) {
		rows, err := hub.DefaultRequired()
		if err != nil {
			t.Fatal(err)
		}
		h.app.HubRequired = rows
	}
	all := []struct{ ns, name, ver string }{
		{"francescolavra", "postgres", "16.2"}, {"francescolavra", "postgres", "16.0"}, {"francescolavra", "postgres", "16.3"}, {"francescolavra", "postgres", "14.0"},
		{"eyberg", "postgresql", "11.3.0"}, {"eyberg", "postgresql", "15.0"}, {"eyberg", "postgres", "15.4"},
		{"eyberg", "nginx", "1.28.3"}, {"eyberg", "nginx", "1.25.0"}, {"eyberg", "mysql", "5.7.29"}, {"eyberg", "haproxy", "2.0"},
		{"eyberg", "app", "2.0"}, {"eyberg", "caddy", "1.0"}, {"eyberg", "apache2", "2.4"}, {"eyberg", "python", "3.11"},
	}
	for _, p := range all {
		if r.chance(55) {
			pk := hubPkg(p.ns, p.name, p.ver)
			if r.chance(12) {
				pk.Arch = "arm64"
			}
			h.stub.pkgs = append(h.stub.pkgs, pk)
		}
	}
	h.stub.wholeFiles = map[string]string{"postgres": "ELF"}
	h.stub.args = []string{"./postgres", "-D", "db"}
	h.stub.conf = r.pick("", hubTestHubConf)
	if r.chance(5) {
		h.stub.manifestErr = errors.New("manifest down")
	}
	if r.chance(7) {
		h.stub.fetchErr = errors.New("fetch down")
	}
	if r.chance(5) {
		h.stub.staleFrom, h.stub.staleErr = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), errors.New("offline")
	}
	if r.chance(3) {
		h.app.Hub = nil
	}
	args := []string{"convert"}
	if r.chance(7) {
		args = append(args, "--no-hub")
	}

	var plans []*plan.Plan
	var trees []string
	write := h.app.Write
	h.app.Write = wrapZZ(write, &plans, &trees)
	status := h.run(args...)
	norm := h.normalizer(plans)
	var b strings.Builder
	sec := func(title, text string) { b.WriteString("=== " + title + " ===\n" + norm(text) + "\n") }
	sec("compose", compose.String())
	sec("args", fmt.Sprint(args, " exit ", status))
	sec("stdout", h.stdout.String())
	sec("stderr", h.stderr.String())
	for _, p := range plans {
		sec("plan", goldenJSON(p))
		for _, s := range p.Services {
			if s.PostUp != "" {
				counts["postup"]++
				if strings.Contains(s.PostUp, "pwfile=") {
					counts["pwfile"]++
				}
				if strings.Contains(s.PostUp, "pw=${POSTGRES_PASSWORD:-}") {
					counts["pwenv"]++
				}
				if strings.Contains(s.PostUp, "S3CRETpw") {
					counts["SECRET-in-script"]++
				}
			}
		}
	}
	sec("trees", strings.Join(trees, ""))
	sec("removed", goldenJSON(h.removed))
	sec("hub", goldenJSON(h.stub.calls)+goldenJSON(stub.files))
	sec("docker", goldenJSON(h.dock.calls))
	text := b.String()
	if strings.Contains(h.stdout.String()+h.stderr.String(), "S3CRETpw") {
		counts["SECRET-printed"]++
	}
	for _, k := range []string{"whole francescolavra", "whole eyberg", "recipe eyberg/nginx", "It sets no password: POSTGRES_PASSWORD_FILE", "/usr/local/nginx/conf/nginx.conf", "200m", "hub credentials", "is not converted", "post-up script"} {
		if strings.Contains(text, k) {
			counts[k]++
		}
	}
	if status != 0 {
		counts["nonzero"]++
	}
	if len(plans) > 0 {
		counts["planned"]++
	}
	if err := os.WriteFile(out, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func wrapZZ(write func(*plan.Plan, output.Options) ([]string, error), plans *[]*plan.Plan, trees *[]string) func(*plan.Plan, output.Options) ([]string, error) {
	return func(p *plan.Plan, o output.Options) ([]string, error) {
		*plans = append(*plans, p)
		for _, s := range p.Services {
			*trees = append(*trees, fmt.Sprintf("service %s\n%s", s.Name, treeOf(s.Sysroot)))
		}
		return write(p, o)
	}
}
