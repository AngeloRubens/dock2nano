package gendiff

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/compose"
	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/gen"
	old "github.com/AngeloRubens/dock2nano/internal/genold"
	"github.com/AngeloRubens/dock2nano/internal/observe"
)

func sysroots(t *testing.T) []string {
	out := []string{""}
	pkgs := []string{"", "{", `{"scripts":{}}`, `{"scripts":{"start":"node a.js","dev":"x","restart":""}}`, `{"scripts":{"foo":"y","test":"t"}}`}
	rcs := []string{"", "ignore-scripts=true\n", "ignore-scripts=false\n", "[a]\nignore-scripts=true\n"}
	libs := []string{"", "app/libcoreclr.so", "usr/src/app/libcoreclr.so", "usr/share/dotnet/shared/Microsoft.NETCore.App/8.0.1/libcoreclr.so", "other/libcoreclr.so"}
	write := func(root, name, text string) {
		f := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range pkgs {
		for _, rc := range rcs {
			for _, l := range libs {
				root := t.TempDir()
				if p != "" {
					write(root, "usr/src/app/package.json", p)
				}
				if rc != "" {
					write(root, "usr/src/app/.npmrc", rc)
				}
				if l != "" {
					write(root, l, "")
				}
				out = append(out, root)
			}
		}
	}
	return out
}

var programs = []string{"/usr/local/bin/node", "/bin/sh", "/bin/bash", "/bin/busybox", "/usr/bin/dotnet", "/usr/share/dotnet/dotnet", "/usr/lib/dotnet/x", "/app/Web", "/sbin/tini", "/usr/bin/dumb-init_1.2.5_x86_64", "/sbin/docker-init", "/sbin/catatonit", "/usr/bin/supervisord", "/command/s6-svscan", "/command/s6-log", "/usr/bin/runsvdir", "/usr/sbin/runsv", "/usr/bin/python3", "/usr/local/bin/npm", "/usr/local/bin/yarn", "/usr/local/bin/gunicorn", "/usr/sbin/apache2", "/usr/sbin/nginx", "/usr/bin/dash", "/bin/ash", "/bin/zsh", "/bin/ksh", "/bin/mksh", "/usr/bin/java", "/usr/local/bin/pm2-runtime"}

var words = []string{"node", "nodejs", "sh", "bash", "busybox", "-c", "-m", "-W", "ignore", "npm", "npx", "yarn", "yarnpkg", "pnpm", "pnpx", "corepack", "start", "restart", "run", "test", "dev", "foo", "install", "--prefix", "-r", "web", "npm start", "npm run dev", "yarn foo", "pnpm run foo", "server.js", "/usr/local/bin/npm", "/usr/local/bin/npx", "/usr/local/bin/yarn", "/usr/local/bin/pnpm", "/usr/local/lib/node_modules/npm/bin/npm-cli.js", "/app/node_modules/.bin/nodemon", "/app/node_modules/pm2/bin/pm2", "/app/node_modules/.bin/concurrently", "/app/node_modules/.bin/run-p", "/app/node_modules/.bin/npm-run-all", "/usr/bin/supervisord", "tini", "dumb-init", "supervisord", "s6-supervise", "runsv", "manage.py", "runserver", "uvicorn", "app:app", "--workers", "4", "-DFOREGROUND", "dotnet", "App.dll"}

var labels = []string{"npm", `npm (script "start")`, "npx", "yarn", "yarnpkg", "pnpm", "pnpx", "corepack", "sh -c", "bash (script file)", "tini", "dumb-init", "docker-init", "catatonit", "java", "jspawnhelper", "node", "sleep", "id", "hostname", "server"}

func pick(r *rand.Rand, from []string) string { return from[r.Intn(len(from))] }

func list(r *rand.Rand) []string {
	var n int
	switch r.Intn(10) {
	case 0, 1, 2, 3, 4:
		return nil
	case 5, 6, 7:
		n = 1 + r.Intn(3)
	case 8:
		n = 3 + r.Intn(8)
	default:
		n = 15 + r.Intn(60)
	}
	out := make([]string, n)
	for i := range out {
		if n > 10 && r.Intn(2) == 0 {
			out[i] = fmt.Sprintf("x%d", i)
		} else if i > 0 && r.Intn(4) == 0 {
			out[i] = out[i-1]
		} else {
			out[i] = pick(r, labels)
		}
	}
	return out
}

func TestOldAndNewReportsAreTheSame(t *testing.T) {
	roots := sysroots(t)
	seen := map[string]int{}
	const cases = 600000
	lookup := func(string) (string, bool) { return "", false }
	for i := 0; i < cases; i++ {
		r := rand.New(rand.NewSource(int64(i)))
		o := &observe.Result{Sysroot: pick(r, roots), Program: pick(r, programs), WorkingDir: pick(r, []string{"/usr/src/app", "/", ""})}
		if r.Intn(20) != 0 {
			o.Argv = []string{pick(r, words)}
			if r.Intn(2) == 0 {
				o.Argv[0] = o.Program
			}
			for n := r.Intn(5); n > 0; n-- {
				o.Argv = append(o.Argv, pick(r, words))
			}
		}
		o.PassedOver, o.ChildLaunchers, o.Beside, o.BeforeWaiter, o.NotRun = list(r), list(r), list(r), list(r), list(r)
		o.PassedJVM, o.BesideNear = r.Intn(4) == 0, r.Intn(2) == 0
		o.Children = r.Intn(3)
		o.StoppedEarly, o.ExitCode = r.Intn(2) == 0, r.Intn(4)/3
		o.TmpMade, o.LocalNames = r.Intn(8) == 0, r.Intn(8) == 0
		if r.Intn(8) == 0 {
			o.JDKLibs, o.JDKLibDir = 3, "/opt/java/lib"
		}
		if r.Intn(16) == 0 {
			o.ConfigurationFiles, o.CreatedAtRuntime = list(r), list(r)
		}
		project := &compose.Project{Name: "proj", Services: []*compose.Service{{Name: "web"}}}
		var img *docker.ImageConfig
		if r.Intn(4) == 0 {
			img = &docker.ImageConfig{Cmd: o.Argv}
		}
		a, errA := gen.Generate(gen.Input{Project: project, Dir: "/work/app", Services: map[string]gen.ServiceInput{"web": {Observed: o, Image: img}}, HostEnv: lookup})
		b, errB := old.Generate(old.Input{Project: project, Dir: "/work/app", Services: map[string]old.ServiceInput{"web": {Observed: o, Image: img}}, HostEnv: lookup})
		if fmt.Sprint(errA) != fmt.Sprint(errB) || !reflect.DeepEqual(a, b) {
			t.Fatalf("case %d differs\nobs %+v\nerr %v / %v\nnew %+v\nold %+v", i, o, errA, errB, a, b)
		}
		if a != nil {
			for _, it := range a.Report {
				seen[it.Key]++
			}
		}
		if errA != nil {
			seen["error"]++
		}
	}
	t.Logf("DIFF %d cases, no difference; items: %v", cases, seen)
	for _, k := range []string{"dotnet", "launcher", "launcher passed over", "launcher child", "supervisor", "init kept", "init passed over"} {
		if seen[k] < 1000 {
			t.Errorf("only %d items %q: the inputs do not reach it", seen[k], k)
		}
	}
}
