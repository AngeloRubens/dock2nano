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

const webInput = "services:\n  web:\n    image: web:1\n"

// a compose file of docker compose in the output folder is not replaced, with --force either,
// and it is refused before anything is observed
func TestForceKeepsTheComposeFileOfTheUserInTheOutputFolder(t *testing.T) {
	const mine = "services:\n  mine:\n    image: mine:1\n"
	for label, c := range map[string]struct {
		file string
		args []string
	}{
		"nanos":         {"nanos/compose.yaml", nil},
		"nanos, force":  {"nanos/compose.yaml", []string{"--force"}},
		"another -o":    {"deploy/compose.yaml", []string{"-o", "deploy", "--force"}},
		"the folder -o": {"compose.yaml", []string{"-o", ".", "--force", "-f", "docker-compose.yml"}},
	} {
		t.Run(label, func(t *testing.T) {
			h := newHarness(t)
			h.write("docker-compose.yml", webInput)
			p := h.write(c.file, mine)
			h.haveAll("web:1")
			realWriter(h)
			code := h.run(append([]string{"convert"}, c.args...)...)
			if code != 1 || len(h.observed) != 0 || !strings.Contains(h.stderr.String(), "is not a compose file of ops") {
				t.Errorf("status %d, observed %v\n%s", code, h.names(), h.stderr)
			}
			if got, err := os.ReadFile(p); err != nil || string(got) != mine {
				t.Errorf("the file of the user is now %q (%v)", got, err)
			}
		})
	}
}

func TestForceKeepsThePostUpScriptOfTheUser(t *testing.T) {
	h := newHarness(t)
	h.write("docker-compose.yml", webInput)
	h.haveAll("web:1")
	realWriter(h)
	w := h.app.Write
	var path string
	h.app.Write = func(p *plan.Plan, o output.Options) ([]string, error) {
		s := &p.Services[0]
		s.PostUpFile = plan.PostUpName(s.PackageName)
		s.PostUp = "#!/bin/sh\n" + plan.PostUpHeader + "\n"
		path = h.write("nanos/"+s.PostUpFile, "#!/bin/sh\n# mine\n")
		return w(p, o)
	}
	code := h.run("convert", "--force")
	got, err := os.ReadFile(path)
	if code != 1 || err != nil || !strings.Contains(string(got), "# mine") {
		t.Errorf("status %d, script %q %v\n%s", code, got, err, h.stderr)
	}
}

// the refusal comes before the observation for a parent that is a file, and for a link that
// leads nowhere
func TestOutputFolderThatCannotBeMade(t *testing.T) {
	const file, link = "is not a directory: give another one with -o", "cannot be followed"
	for label, c := range map[string]struct {
		link bool
		args []string
		want string
	}{
		"a parent is a file":   {false, []string{"-o", "nanos/x/y"}, file},
		"a dangling link":      {true, nil, link},
		"under a dangling one": {true, []string{"-o", "nanos/x"}, link},
	} {
		t.Run(label, func(t *testing.T) {
			h := newHarness(t)
			h.write("docker-compose.yml", webInput)
			if c.link {
				if err := os.Symlink("missing", filepath.Join(h.dir, "nanos")); err != nil {
					t.Skip(err)
				}
			} else {
				h.write("nanos", "a file")
			}
			h.haveAll("web:1")
			realWriter(h)
			code := h.run(append([]string{"convert"}, c.args...)...)
			if code != 1 || len(h.observed) != 0 || !strings.Contains(h.stderr.String(), c.want) {
				t.Errorf("status %d, observed %v\n%s", code, h.names(), h.stderr)
			}
		})
	}
}

func TestNoteOfTheBuildContext(t *testing.T) {
	const note = "is inside the docker build context"
	for label, c := range map[string]struct {
		ignoreName, ignore string
		args               []string
		want               string
	}{
		"no .dockerignore":        {want: "add nanos/ to "},
		"excluded":                {ignoreName: ".dockerignore", ignore: "nanos/\n"},
		"excluded by the other":   {ignoreName: "Dockerfile.dockerignore", ignore: "nanos\n"},
		"not excluded":            {ignoreName: ".dockerignore", ignore: "*.log\n", want: "add nanos/ to "},
		"not known":               {ignoreName: ".dockerignore", ignore: "*\n!src\n", want: "could not be told"},
		"the context itself":      {args: []string{"-o", "."}, want: "add compose.yaml to "},
		"outside the build scope": {args: []string{"-o", "../out-of-context"}},
	} {
		t.Run(label, func(t *testing.T) {
			h := newHarness(t)
			// two services of one context: one line
			h.write("docker-compose.yml", "services:\n  web:\n    build: ./app\n  job:\n    build: ./app\n")
			h.write("app/Dockerfile", "FROM web:1\n")
			if c.ignoreName != "" {
				h.write("app/"+c.ignoreName, c.ignore)
			}
			args := []string{"convert", "--no-hub", "--no-libc-swap"}
			if label == "outside the build scope" {
				args = append(args, c.args...)
			} else if len(c.args) > 0 {
				args = append(args, "-o", "app")
				c.want = "add compose.yaml to "
			} else {
				args = append(args, "-o", "app/nanos")
			}
			h.haveAll("web:1")
			h.mustRun(0, args...)
			said := h.stderr.String()
			n := strings.Count(said, note)
			if c.want == "" && n != 0 || c.want != "" && (n != 1 || !strings.Contains(said, c.want)) {
				t.Errorf("%d notes:\n%s", n, said)
			}
		})
	}
}

// every leftover compose file of ops gets the advice, only the first one the claim about docker
func TestAdviceForEveryLeftoverOfOps(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "packages:\n  - pkg: a\n")
	h.write("compose.yml", "packages:\n  - pkg: a\n")
	h.write("docker-compose.yml", webInput)
	h.haveAll("web:1")
	h.mustRun(0, "convert")
	said := h.stderr.String()
	if strings.Count(said, "move or delete it") != 2 || strings.Count(said, "would still read it") != 1 {
		t.Errorf("stderr:\n%s", said)
	}
}

// what the tool wrote into the context is in the image after a second conversion: it is not
// carried, the files of the user in the same folder are
func TestCarryCopiedLeavesTheFilesOfTheTool(t *testing.T) {
	for label, dest := range map[string]string{"a folder of the application": "/app", "a folder of the system": "/var/www"} {
		t.Run(label, func(t *testing.T) {
			h := newHarness(t)
			h.write("docker-compose.yml", "services:\n  web:\n    build: .\n")
			h.write("Dockerfile", "FROM web:1\nCOPY . "+dest+"\n")
			h.write("nanos/compose.yaml", "packages:\n  - pkg: a\n")
			h.write("nanos/create-volumes.sh", "#!/bin/sh\n"+plan.VolumeScriptHeader+"\n")
			h.write("nanos/notes.txt", "mine")
			image := map[string]string{"/var": "/", dest: "/", dest + "/nanos": "/"}
			for _, f := range []string{"/nanos/compose.yaml", "/nanos/create-volumes.sh", "/nanos/notes.txt"} {
				image[dest+f] = "data"
			}
			h.haveAll("web:1")
			h.app.Files = carryFiles{files: image, opened: &[]string{}}
			sys := t.TempDir()
			observeFake := h.app.Observe
			h.app.Observe = func(ctx context.Context, o observe.Options) (*observe.Result, error) {
				r, err := observeFake(ctx, o)
				if err == nil {
					r.Sysroot = sys
				}
				return r, err
			}
			h.mustRun(0, "convert", "--no-hub", "--no-libc-swap", "--carry-copied", "--force")
			out := h.stdout.String()
			if !inSysroot(sys, dest+"/nanos/notes.txt") {
				t.Errorf("the file of the user is not carried:\n%s", out)
			}
			for _, f := range []string{"/nanos/compose.yaml", "/nanos/create-volumes.sh"} {
				if inSysroot(sys, dest+f) {
					t.Errorf("%s is carried:\n%s", f, out)
				}
			}
			if !strings.Contains(out, "wrote into the build context") {
				t.Errorf("the report does not say why:\n%s", out)
			}
		})
	}
}

// carryContextWith converts the context of the test folder, where an earlier run left nanos/, with
// --carry-copied --strict; it returns the report and the sysroot
func carryContextWith(t *testing.T, df, ignore string, ownRoot bool, image map[string]string) (string, string) {
	t.Helper()
	h := newHarness(t)
	h.write("docker-compose.yml", "services:\n  web:\n    build: .\n")
	h.write("Dockerfile", df)
	if ignore != "" {
		h.write(".dockerignore", ignore)
	}
	h.write("nanos/compose.yaml", "packages:\n  - pkg: a\n")
	h.write("mine.yaml", "mine")
	if ownRoot {
		h.write("compose.yaml", "mine")
	}
	h.haveAll("web:1")
	h.app.Files = carryFiles{files: image, opened: &[]string{}}
	sys := t.TempDir()
	observeFake := h.app.Observe
	h.app.Observe = func(ctx context.Context, o observe.Options) (*observe.Result, error) {
		r, err := observeFake(ctx, o)
		if err == nil {
			r.Sysroot = sys
		}
		return r, err
	}
	h.mustRun(0, "convert", "-f", "docker-compose.yml", "--no-hub", "--no-libc-swap", "--carry-copied", "--force", "--strict")
	return h.stdout.String(), sys
}

// leaving out what the tool wrote is a note: --strict passes. A path where the file of the
// user may be is carried
func TestCarryCopiedOfTheOutputFolder(t *testing.T) {
	const tool = "/app/nanos/compose.yaml"
	for label, c := range map[string]struct {
		df, ignore string
		files      []string
		carried    bool
		path       string
	}{
		"the whole context":      {df: "COPY . /app/", files: []string{"/app/nanos/", tool}, path: tool},
		"the file itself":        {df: "COPY nanos/compose.yaml /app/", files: []string{"/app/compose.yaml"}, path: "/app/compose.yaml"},
		"excluded by ignore":     {df: "COPY * /app/", ignore: "nanos/\n", files: []string{"/app/compose.yaml"}, carried: true, path: "/app/compose.yaml"},
		"ignore not known":       {df: "COPY . /app/", ignore: "*.log\n!a.log\n", files: []string{"/app/nanos/", tool}, carried: true, path: tool},
		"nothing else there":     {df: "COPY nanos /var/www/", files: []string{"/var/", "/var/www/", "/var/www/compose.yaml"}, path: "/var/www/compose.yaml"},
		"ignore not known, file": {df: "COPY nanos/compose.yaml /app/", ignore: "*.log\n!a.log\n", files: []string{"/app/compose.yaml"}, carried: true, path: "/app/compose.yaml"},
		"two sources, one path":  {df: "COPY * /app/", files: []string{"/app/compose.yaml"}, carried: true, path: "/app/compose.yaml"},
		"a file at that path":    {df: "COPY . /app/\nCOPY mine.yaml /app/nanos/compose.yaml", files: []string{"/app/nanos/", tool}, carried: true, path: tool},
	} {
		t.Run(label, func(t *testing.T) {
			image := map[string]string{"/app": "/", "/app/x.txt": "x"}
			for _, f := range c.files {
				if d, ok := strings.CutSuffix(f, "/"); ok {
					image[d] = "/"
				} else {
					image[f] = "data"
				}
			}
			if c.path == "/app/compose.yaml" && label != "the file itself" {
				// the user's own compose.yaml beside nanos/, which the glob copies to the same path
				image["/app/compose.yaml"] = "mine"
			}
			df := "FROM web:1\n" + c.df + "\n"
			out, sys := carryContextWith(t, df, c.ignore, label == "two sources, one path", image)
			if got := inSysroot(sys, c.path); got != c.carried {
				t.Errorf("%s carried %v, want %v:\n%s", c.path, got, c.carried, out)
			}
			if strings.Contains(out, "there is no file there") {
				t.Errorf("a file that is left out is said not to be there:\n%s", out)
			}
			if !c.carried && !strings.Contains(out, "wrote into the build context") {
				t.Errorf("no note:\n%s", out)
			}
		})
	}
}

// a symlink on the way to the context does not hide that the output is inside it
func TestNoteOfTheBuildContextThroughALink(t *testing.T) {
	h := newHarness(t)
	h.write("docker-compose.yml", "services:\n  web:\n    build: ./app\n")
	h.write("app/Dockerfile", "FROM web:1\n")
	if err := os.Symlink("app", filepath.Join(h.dir, "link")); err != nil {
		t.Skip(err)
	}
	h.haveAll("web:1")
	h.mustRun(0, "convert", "--no-hub", "--no-libc-swap", "-o", "link/nanos")
	if said := h.stderr.String(); !strings.Contains(said, "is inside the docker build context") || !strings.Contains(said, "if a COPY or ADD takes it") || !strings.Contains(said, "add nanos/ to ") {
		t.Errorf("stderr:\n%s", said)
	}
}

// in the context itself the scripts are named with compose.yaml, and each is to be excluded
func TestNoteOfTheBuildContextNamesTheScripts(t *testing.T) {
	for label, c := range map[string]struct {
		ignore, want string
	}{
		"nothing excluded":    {"", "add compose.yaml, create-volumes.sh to "},
		"compose.yaml is not": {"compose.yaml\n", "add create-volumes.sh to "},
	} {
		t.Run(label, func(t *testing.T) {
			h := newHarness(t)
			h.write("docker-compose.yml", "services:\n  web:\n    build: ./app\n")
			h.write("app/Dockerfile", "FROM web:1\n")
			if c.ignore != "" {
				h.write("app/.dockerignore", c.ignore)
			}
			h.haveAll("web:1")
			w := h.app.Write
			h.app.Write = func(p *plan.Plan, o output.Options) ([]string, error) {
				out, err := w(p, o)
				return append(out, filepath.Join(filepath.Dir(o.ComposePath), plan.VolumeScriptName)), err
			}
			h.mustRun(0, "convert", "--no-hub", "--no-libc-swap", "-o", "app")
			said := h.stderr.String()
			if !strings.Contains(said, "(and create-volumes.sh beside it)") || !strings.Contains(said, c.want) {
				t.Errorf("stderr:\n%s", said)
			}
		})
	}
}
