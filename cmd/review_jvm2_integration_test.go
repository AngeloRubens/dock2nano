//go:build integration

package cmd

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/jvmswap"
)

// Probe tests of the second review of the JVM swap, run on real docker: the
// user script and the ENV lines of the derived Dockerfile on eclipse-temurin.

const reviewBase = "eclipse-temurin:21-jre"

func reviewDocker(t *testing.T, args ...string) (string, error) {
	t.Helper()
	out, err := exec.Command("docker", args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func reviewBuild(t *testing.T, name string, spec jvmswap.Spec) string {
	t.Helper()
	text, err := jvmswap.Dockerfile(spec)
	if err != nil {
		t.Fatalf("Dockerfile: %v", err)
	}
	dir := t.TempDir()
	df := filepath.Join(dir, "Dockerfile")
	if err := os.WriteFile(df, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	tag := "review-jvm2/" + name + ":t"
	out, err := reviewDocker(t, "build", "-t", tag, "-f", df, dir)
	if err != nil {
		t.Fatalf("build of\n%s\nfailed: %v\n%s", text, err, out)
	}
	t.Cleanup(func() { _, _ = reviewDocker(t, "image", "rm", "-f", tag) })
	return tag
}

func TestReviewUserScriptOnTheBase(t *testing.T) {
	if out, err := reviewDocker(t, "pull", "-q", reviewBase); err != nil {
		t.Fatalf("pull: %v %s", err, out)
	}
	passwd, _ := reviewDocker(t, "run", "--rm", "--entrypoint", "cat", reviewBase, "/etc/passwd")
	group, _ := reviewDocker(t, "run", "--rm", "--entrypoint", "cat", reviewBase, "/etc/group")
	t.Logf("passwd of the base:\n%s\ngroup of the base:\n%s", passwd, group)
	for _, a := range []jvmswap.Account{
		{User: "app", Group: "app", UID: 1000, GID: 1000, Home: "/home/app", Shell: "/bin/sh"},
		{User: "nobody", Group: "nobody", UID: 65534, GID: 65534, Shell: "/usr/sbin/nologin"},
		{User: "ubuntu2", Group: "ubuntu", UID: 1001, GID: 1000, Shell: "/bin/sh"},
		{User: "app", Group: "wheel", UID: 1000, GID: 50, Shell: "/bin/sh"},
		{User: "app", Group: "app", UID: 10001, GID: 1000, Home: "/home/app", Shell: "/bin/sh"},
		{User: "big", Group: "big", UID: 2000000, GID: 2000000, Home: "/home/big", Shell: "/bin/sh"},
	} {
		a := a
		name := fmt.Sprintf("%s-%d-%d", a.User, a.UID, a.GID)
		t.Run(name, func(t *testing.T) {
			tag := reviewBuild(t, name, jvmswap.Spec{Base: reviewBase, Original: "busybox:latest", Account: &a, User: a.User})
			id, err := reviewDocker(t, "run", "--rm", tag, "id")
			if err != nil {
				t.Fatalf("id: %v %s", err, id)
			}
			t.Logf("id: %s", id)
			if !strings.Contains(id, "uid="+strconv.Itoa(a.UID)+"("+a.User+")") || !strings.Contains(id, "gid="+strconv.Itoa(a.GID)+"(") {
				t.Errorf("id %q, want uid %d(%s) gid %d", id, a.UID, a.User, a.GID)
			}
			sizes, _ := reviewDocker(t, "run", "--rm", "--user", "0", tag, "sh", "-c", "ls -ls /var/log/lastlog /var/log/faillog 2>&1; du -sk /var/log")
			size, _ := reviewDocker(t, "image", "inspect", "-f", "{{.Size}}", tag)
			baseSize, _ := reviewDocker(t, "image", "inspect", "-f", "{{.Size}}", reviewBase)
			t.Logf("logs: %s; image size %s, base %s", sizes, size, baseSize)
			s, _ := strconv.ParseInt(size, 10, 64)
			b, _ := strconv.ParseInt(baseSize, 10, 64)
			if s-b > 50<<20 {
				t.Errorf("the user layer adds %d MiB to the image (useradd without -l writes lastlog/faillog at the offset of the uid)", (s-b)>>20)
			}
		})
	}
}

func TestReviewEnvAndStartOnTheBase(t *testing.T) {
	if out, err := reviewDocker(t, "pull", "-q", reviewBase); err != nil {
		t.Fatalf("pull: %v %s", err, out)
	}
	env := []string{`B1=a\`, `B2=q"q`, `B3=$HOME`, "B4=`id`", `B5=x\$y`, `B6=C:\p\`, `B7=${PATH}`, `B8=a b  c`, `a.b=dot`, `a-b=dash`, `B9=é€`, `B10='s'`, `B11=\\`, `B12=#x`, `B13=a\"b`, "PATH=/app/bin:/usr/bin"}
	plan, err := jvmswap.EnvPlan(env, "")
	if err != nil || len(plan.Refused) > 0 {
		t.Fatalf("plan %+v %v", plan, err)
	}
	for _, tc := range []struct {
		name    string
		ep, cmd []string
		want    string
	}{
		{name: "none", want: "null|null"},
		{name: "cmd-only", cmd: []string{"env"}, want: `null|["env"]`},
		{name: "ep-only", ep: []string{"env"}, want: `["env"]|null`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tag := reviewBuild(t, "env-"+tc.name, jvmswap.Spec{Base: reviewBase, Original: "busybox:latest", Env: plan.Keep, Entrypoint: tc.ep, Cmd: tc.cmd})
			cfg, _ := reviewDocker(t, "image", "inspect", "-f", "{{json .Config.Entrypoint}}|{{json .Config.Cmd}}", tag)
			t.Logf("entrypoint|cmd: %s", cfg)
			if strings.Contains(cfg, "cacert") || strings.Contains(cfg, "jshell") {
				t.Errorf("the start of the base leaks: %s", cfg)
			}
			if tc.name != "none" {
				return
			}
			out, err := reviewDocker(t, "run", "--rm", tag, "env")
			if err != nil {
				t.Fatalf("env: %v %s", err, out)
			}
			got := map[string]string{}
			for _, l := range strings.Split(out, "\n") {
				if k, v, ok := strings.Cut(l, "="); ok {
					got[k] = v
				}
			}
			for _, e := range env {
				k, v, _ := strings.Cut(e, "=")
				if k == "PATH" {
					if !strings.HasPrefix(got[k], "/app/bin:/opt/java/openjdk/bin") {
						t.Errorf("PATH %q", got[k])
					}
					continue
				}
				if got[k] != v {
					t.Errorf("%s = %q in the derived image, want %q", k, got[k], v)
				}
			}
		})
	}
}
