//go:build integration

package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"regexp"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/compose"
)

var composeNameLine = regexp.MustCompile(`(?m)^name: "?([^"\n]*)"?$`)

// the tool against the real docker compose: when it keeps a volume, its project name is the one
// of docker compose
func TestIntegrationComposeProjectName(t *testing.T) {
	const body = "services:\n  db:\n    image: db:1\n    volumes: [dbdata:/d]\nvolumes:\n  dbdata:\n"
	kept, refused, n := 0, 0, 0
	folders := []string{"docker", "My.App", "_x 1"}
	heads := []string{"", "name: Shop.A\n", "name: ${P:-mail}\n", "name: \"${P}\"\n", "name: ${COMPOSE_PROJECT_NAME:-z}\n", "name: ${P:-a}-$${Q}\n", "name: \"\"\n"}
	dotenvs := []string{"", "P=wiki\n", "export P='Wi ki' # c\n", "COMPOSE_PROJECT_NAME=bank\n", "COMPOSE_PROJECT_NAME=\nP=q\n", "COMPOSE_PROJECT_NAME=\"b-${P}\"\n", "P=a\nCOMPOSE_PROJECT_NAME=${P}1\nCOMPOSE_PROJECT_NAME=last\n", "COMPOSE_FILE=\n", "COMPOSE_PROJECT_NAME: yam\n", "COMPOSE_DISABLE_ENV_FILE=1\nP=q\n"}
	envs := [][]string{nil, {"P=envp"}, {"COMPOSE_PROJECT_NAME="}, {"COMPOSE_PROJECT_NAME=envn"}, {"COMPOSE_DISABLE_ENV_FILE=true"}, {"P="}}
	for _, folder := range folders {
		for _, head := range heads {
			for _, de := range dotenvs {
				for _, env := range envs {
					for _, f := range []string{"", "compose.yaml"} {
						dir := filepath.Join(t.TempDir(), folder)
						os.MkdirAll(dir, 0o755)
						os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte(head+body), 0o644)
						if de != "" {
							os.WriteFile(filepath.Join(dir, ".env"), []byte(de), 0o644)
						}
						look := func(k string) (string, bool) {
							for _, e := range env {
								if a, b, _ := strings.Cut(e, "="); a == k {
									return b, true
								}
							}
							return "", false
						}
						a := &App{LookupEnv: look, Stat: os.Stat, Stderr: &strings.Builder{}}
						p, err := compose.ParseFile(filepath.Join(dir, "compose.yaml"))
						if err != nil {
							t.Fatal(err)
						}
						a.composeEnv = a.composeLookup(dir)
						name, _, why := a.composeProjectName(p.Name, dir)
						if why == "" && f == "" {
							why = a.otherComposeFiles(dir)
						}
						n++
						if why != "" {
							refused++
							continue
						}
						kept++
						args := []string{"compose"}
						if f != "" {
							args = append(args, "-f", f)
						}
						c := exec.Command("docker", append(args, "config")...)
						c.Dir = dir
						c.Env = append([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME")}, env...)
						out, err := c.CombinedOutput()
						got := ""
						if m := composeNameLine.FindStringSubmatch(string(out)); m != nil {
							got = m[1]
						}
						if err != nil || got != name {
							t.Errorf("folder %q head %q .env %q env %v -f %q: tool %q, docker %q (%v) %.200s", folder, head, de, env, f, name, got, err, out)
						}
					}
				}
			}
		}
	}
	t.Logf("%d cases, %d kept, %d refused", n, kept, refused)
}

// which other files docker compose reads, for every set of the default files
func TestIntegrationComposeFilesRead(t *testing.T) {
	all := append(append([]string{}, composeNames...), dockerOverrideNames...)
	for mask := 1; mask < 1<<len(all); mask++ {
		dir := t.TempDir()
		tool := ""
		for i, n := range all {
			if mask&(1<<i) != 0 {
				os.WriteFile(filepath.Join(dir, n), []byte("services:\n  s"+string(rune('0'+i))+":\n    image: a\n"), 0o644)
			}
		}
		for _, n := range composeNames {
			if _, err := os.Stat(filepath.Join(dir, n)); err == nil {
				tool = n
				break
			}
		}
		if tool == "" {
			continue
		}
		a := &App{LookupEnv: func(string) (string, bool) { return "", false }, Stat: os.Stat}
		why := a.otherComposeFiles(dir)
		c := exec.Command("docker", "compose", "config", "--services")
		c.Dir = dir
		out, err := c.Output()
		if err != nil {
			t.Fatal(err)
		}
		want := ""
		for i, n := range all {
			if n == tool {
				want = "s" + string(rune('0'+i))
			}
		}
		// the file that the tool takes is one that docker compose reads
		if !slices.Contains(strings.Fields(string(out)), want) {
			t.Errorf("mask %b: the tool takes %s, docker reads %q", mask, tool, out)
		}
		if only := strings.TrimSpace(string(out)) == want; only != (why == "") {
			t.Errorf("mask %b tool %s: docker reads %q, refusal %q", mask, tool, out, why)
		}
	}
}
