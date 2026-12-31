package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/observe"
	"github.com/AngeloRubens/dock2nano/internal/output"
	"github.com/AngeloRubens/dock2nano/internal/plan"
)

// realWriter makes h write on disk as the tool does, with a fresh sysroot for each observation.
func realWriter(h *harness) {
	home := h.t.TempDir()
	n := 0
	h.app.SameFile = nil
	h.app.Observe = func(ctx context.Context, o observe.Options) (*observe.Result, error) {
		h.observed = append(h.observed, o)
		n++
		sys := "sys" + strings.Repeat("x", n)
		h.write(sys+"/var/lib/mysql/ibdata1", "data")
		return &observe.Result{Sysroot: filepath.Join(h.dir, sys), Program: "/usr/bin/app", Argv: []string{"/usr/bin/app"}, Made: []string{"/var/lib/mysql/ibdata1"}}, nil
	}
	h.app.Write = func(p *plan.Plan, o output.Options) ([]string, error) {
		o.OpsHome = home
		return output.Write(p, o)
	}
}

// a compose.yaml (of ops) beside docker-compose.yml, as a run with -o . or of an older version
// leaves it: the next run must still convert docker-compose.yml, and say that docker compose would
// read the leftover
func TestSecondRunInTheSameFolder(t *testing.T) {
	for label, flags := range map[string][]string{"plain": nil, "volumes": {"--volumes"}} {
		t.Run(label, func(t *testing.T) {
			h := newHarness(t)
			h.write("docker-compose.yml", oneVolume)
			h.haveAll("db:1")
			realWriter(h)
			h.mustRun(0, append([]string{"convert", "-o", "."}, flags...)...)
			h.stderr.Reset()
			h.mustRun(0, append([]string{"convert", "-o", ".", "--force"}, flags...)...)
			said := h.stderr.String()
			if len(h.observed) != 2 || !strings.Contains(said, "skipped compose.yaml: it is a compose file of ops") {
				t.Errorf("observed %v\n%s", h.names(), said)
			}
			if !strings.Contains(said, "docker compose run here without -f would still read it") {
				t.Errorf("stderr:\n%s", said)
			}
			if strings.Contains(said, "no volume is kept") || strings.Contains(said, "takes the same one") {
				t.Errorf("stderr:\n%s", said)
			}
			_, err := os.Stat(filepath.Join(h.dir, "create-volumes.sh"))
			if (err == nil) != (flags != nil) {
				t.Errorf("create-volumes.sh: %v", err)
			}
		})
	}
}

// an ops file beside two files of docker compose is not named among the ignored ones, and
// docker compose would take it, so it is not said to take the same one
func TestSkippedOpsFileAndTwoOthers(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "packages:\n  - pkg: a\n")
	h.write("compose.yml", "services:\n  web:\n    image: web:1\n")
	h.write("docker-compose.yml", "services:\n  web:\n    image: web:1\n")
	h.haveAll("web:1")
	h.mustRun(0, "convert")
	if !strings.Contains(h.stderr.String(), "would still read it") {
		t.Errorf("stderr:\n%s", h.stderr)
	}
	if !strings.Contains(h.stderr.String(), "using compose.yml; ignored: docker-compose.yml\n") {
		t.Errorf("stderr:\n%s", h.stderr)
	}
}

func TestInputIsNotOverwritten(t *testing.T) {
	const input = "services:\n  web:\n    image: web:1\n"
	for label, args := range map[string][]string{
		"the folder of the input": {"-o", "."},
		"force":                   {"-o", ".", "--force"},
		"-f and force":            {"-o", ".", "-f", "compose.yaml", "--force"},
		"through a link":          {"-o", ".", "-f", "link.yaml", "--force"},
	} {
		t.Run(label, func(t *testing.T) {
			h := newHarness(t)
			path := h.write("compose.yaml", input)
			if label == "through a link" {
				if err := os.Symlink("compose.yaml", filepath.Join(h.dir, "link.yaml")); err != nil {
					t.Skip(err)
				}
			}
			h.haveAll("web:1")
			realWriter(h)
			code := h.run(append([]string{"convert"}, args...)...)
			if code != 1 || len(h.observed) != 0 || !strings.Contains(h.stderr.String(), "give another directory with -o") {
				t.Errorf("status %d, observed %v\n%s", code, h.names(), h.stderr)
			}
			if got, err := os.ReadFile(path); err != nil || string(got) != input {
				t.Errorf("the input is now %q (%v)", got, err)
			}
		})
	}
	h := newHarness(t)
	h.write("compose.yaml", input)
	h.haveAll("web:1")
	realWriter(h)
	h.mustRun(0, "convert", "-o", "out")
}

func TestSameOneNotSaidWithComposeFile(t *testing.T) {
	for label, c := range map[string]struct{ env, dotenv string }{
		"environment": {env: "docker-compose.yml"},
		".env":        {dotenv: "COMPOSE_FILE=docker-compose.yml\n"},
		"unknown":     {dotenv: "COMPOSE_ENV_FILES=prod.env\n"},
	} {
		t.Run(label, func(t *testing.T) {
			h := newHarness(t)
			h.write("compose.yaml", "services:\n  web:\n    image: web:1\n")
			h.write("docker-compose.yml", "services:\n  web:\n    image: web:1\n")
			if c.env != "" {
				h.env["COMPOSE_FILE"] = c.env
			}
			if c.dotenv != "" {
				h.write(".env", c.dotenv)
			}
			h.haveAll("web:1")
			h.mustRun(0, "convert")
			if !strings.Contains(h.stderr.String(), "using compose.yaml; ignored: docker-compose.yml\n") {
				t.Errorf("stderr:\n%s", h.stderr)
			}
		})
	}
}

func TestEmptyFNamesNoFile(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: web:1\n")
	h.write("base.yaml", "services:\n  web:\n    image: base:1\n")
	h.haveAll("web:1", "base:1")
	h.mustRun(0, "convert", "-f", "base.yaml", "-f", "")
	if got := h.names(); len(got) != 1 || got[0] != "base:1" || strings.Contains(h.stderr.String(), "several -f") {
		t.Errorf("observed %v\n%s", got, h.stderr)
	}
}

// the second run of the quick start: nothing of the first one is beside the file of the user
func TestSecondRunWithTheDefaultOutput(t *testing.T) {
	h := newHarness(t)
	h.write("docker-compose.yml", oneVolume)
	h.haveAll("db:1")
	realWriter(h)
	h.mustRun(0, "convert", "--volumes")
	h.stderr.Reset()
	h.mustRun(0, "convert", "--volumes", "--force")
	if strings.Contains(h.stderr.String(), "skipped") {
		t.Errorf("stderr:\n%s", h.stderr)
	}
}

// without -o the files go into nanos/ of the current directory, whatever else the folder holds;
// the compose file of the user stays the only one that docker compose takes
func TestDefaultOutputFolder(t *testing.T) {
	const input = "services:\n  web:\n    image: web:1\n"
	for label, args := range map[string][]string{
		"beside the input":        {},
		"input in another folder": {"-f", "deploy/compose.yaml"},
	} {
		t.Run(label, func(t *testing.T) {
			h := newHarness(t)
			name := "compose.yaml"
			if len(args) > 0 {
				name = args[1]
			}
			path := h.write(name, input)
			mine := h.write("nanos/notes.txt", "mine")
			h.haveAll("web:1")
			realWriter(h)
			h.mustRun(0, append([]string{"convert", "--force"}, args...)...)
			if _, err := os.Stat(filepath.Join(h.dir, "nanos", "compose.yaml")); err != nil {
				t.Error(err)
			}
			if got, err := os.ReadFile(path); err != nil || string(got) != input {
				t.Errorf("the input is now %q (%v)", got, err)
			}
			if got, err := os.ReadFile(mine); err != nil || string(got) != "mine" {
				t.Errorf("the file of the user is now %q (%v)", got, err)
			}
			if len(args) > 0 {
				for _, p := range []string{"compose.yaml", "deploy/nanos"} {
					if _, err := os.Stat(filepath.Join(h.dir, p)); err == nil {
						t.Errorf("%s was written", p)
					}
				}
			}
		})
	}
}

func TestOutputFolderThatIsAFile(t *testing.T) {
	h := newHarness(t)
	h.write("docker-compose.yml", "services:\n  web:\n    image: web:1\n")
	path := h.write("nanos", "a binary of mine")
	h.haveAll("web:1")
	realWriter(h)
	code := h.run("convert", "--force")
	if code != 1 || len(h.observed) != 0 || !strings.Contains(h.stderr.String(), "is not a directory: give another one with -o") {
		t.Errorf("status %d, observed %v\n%s", code, h.names(), h.stderr)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "a binary of mine" {
		t.Errorf("the file is now %q (%v)", got, err)
	}
}

// a compose file of the user in the default output folder, given with -f, is not overwritten
func TestInputInTheDefaultFolderIsNotOverwritten(t *testing.T) {
	const input = "services:\n  web:\n    image: web:1\n"
	h := newHarness(t)
	path := h.write("nanos/compose.yaml", input)
	h.haveAll("web:1")
	realWriter(h)
	code := h.run("convert", "-f", "nanos/compose.yaml", "--force")
	if code != 1 || len(h.observed) != 0 || !strings.Contains(h.stderr.String(), "give another directory with -o") {
		t.Errorf("status %d, observed %v\n%s", code, h.names(), h.stderr)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != input {
		t.Errorf("the input is now %q (%v)", got, err)
	}
}
