package cmd

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/observe"
)

func TestVolumesFlag(t *testing.T) {
	for _, flag := range []bool{true, false} {
		h := newHarness(t)
		h.write("compose.yaml", "name: demo\nservices:\n  db:\n    image: db:1\n    volumes:\n      - dbdata:/var/lib/mysql\n      - ${OTHER}:/var/lib/other\nvolumes:\n  dbdata:\n  other:\n")
		h.env["OTHER"] = "other"
		h.haveAll("db:1")
		sys := filepath.Join(h.dir, "sys")
		h.write("sys/var/lib/mysql/ibdata1", "data")
		h.write("sys/var/lib/other/f", "data")
		h.app.Observe = func(ctx context.Context, o observe.Options) (*observe.Result, error) {
			return &observe.Result{Sysroot: sys, Program: "/usr/bin/app", Argv: []string{"/usr/bin/app"}, Made: []string{"/var/lib/mysql/ibdata1", "/var/lib/other/f"}}, nil
		}
		args := []string{"convert"}
		if flag {
			args = append(args, "--volumes")
		}
		h.mustRun(0, args...)
		out := h.stdout.String()
		script := filepath.Join(h.dir, "nanos", "create-volumes.sh")
		line := "sh " + script + "    (before ops compose up"
		if !flag {
			if strings.Contains(out, line) || h.genIn[0].KeepVolumes || h.wrote[0].Services[0].Volumes != nil {
				t.Errorf("without --volumes:\n%s", out)
			}
			continue
		}
		if i, j := strings.Index(out, line), strings.Index(out, "ops compose up -f"); i < 0 || i > j {
			t.Errorf("the script is not before ops compose up:\n%s", out)
		}
		if want := map[string]map[int]bool{"db": {1: true}}; !reflect.DeepEqual(h.genIn[0].VariableSources, want) {
			t.Errorf("VariableSources = %v", h.genIn[0].VariableSources)
		}
		if m := h.wrote[0].Services[0].Manifest.Mounts; len(m) != 1 {
			t.Errorf("Mounts = %v\n%s", m, out)
		}
		if !strings.Contains(out, "its source in the compose file holds a variable") {
			t.Errorf("the volume with a variable is not reported:\n%s", out)
		}
		if _, err := os.Stat(script); err == nil {
			t.Error("the fake writer made a file")
		}
	}
}

const oneVolume = "services:\n  db:\n    image: db:1\n    volumes:\n      - dbdata:/var/lib/mysql\nvolumes:\n  dbdata:\n"

// volumeProject converts a project of the folder folder with these files, with env set. It
// gives the name of the ops volume ("" when none is kept), the package and the output.
func volumeProject(t *testing.T, folder string, files, env map[string]string, flags ...string) (string, string, string) {
	t.Helper()
	h := newHarness(t)
	h.dir = filepath.Join(h.dir, folder)
	for n, s := range files {
		h.write(n, s)
	}
	for k, v := range env {
		h.env[k] = v
	}
	h.haveAll("db:1")
	h.write("sys/var/lib/mysql/ibdata1", "data")
	sys := filepath.Join(h.dir, "sys")
	h.app.Observe = func(ctx context.Context, o observe.Options) (*observe.Result, error) {
		var want []string
		if slices.Contains(flags, "--volumes") {
			want = []string{"/var/lib/mysql"}
		}
		if !reflect.DeepEqual(o.CarryRenamed, want) {
			t.Errorf("CarryRenamed = %v, want %v", o.CarryRenamed, want)
		}
		return &observe.Result{Sysroot: sys, Program: "/usr/bin/app", Argv: []string{"/usr/bin/app"}, Made: []string{"/var/lib/mysql/ibdata1"}}, nil
	}
	h.mustRun(0, append([]string{"convert"}, flags...)...)
	out := h.stdout.String() + h.stderr.String()
	pkg := h.wrote[0].Services[0].PackageName
	for n := range h.wrote[0].Services[0].Manifest.Mounts {
		return n, pkg, out
	}
	return "", pkg, out
}

// volumeName converts a project of the folder "docker", whose compose file starts with head,
// with env set and, when dotenv is not empty, a .env beside the file.
func volumeName(t *testing.T, head, dotenv string, env map[string]string) (string, string) {
	t.Helper()
	files := map[string]string{"compose.yaml": head + oneVolume}
	if dotenv != "" {
		files[".env"] = dotenv
	}
	// the same folder name for every project
	name, _, out := volumeProject(t, "docker", files, env, "--volumes")
	return name, out
}

func TestVolumeNameFollowsTheProjectNameOfCompose(t *testing.T) {
	for label, c := range map[string]struct {
		head, dotenv string
		env          map[string]string
		project      string
	}{
		"folder":            {project: "docker"},
		"name":              {head: "name: shop\n", project: "shop"},
		"name variable":     {head: "name: ${PROJ}\n", env: map[string]string{"PROJ": "bank"}, project: "bank"},
		"name default":      {head: "name: ${PROJ:-mail}\n", project: "mail"},
		"name from .env":    {head: "name: ${PROJ}\n", dotenv: "PROJ=wiki\n", project: "wiki"},
		"environment":       {head: "name: shop\n", env: map[string]string{"COMPOSE_PROJECT_NAME": "bank"}, project: "bank"},
		".env":              {head: "name: shop\n", dotenv: "COMPOSE_PROJECT_NAME=wiki\n", project: "wiki"},
		"environment first": {dotenv: "COMPOSE_PROJECT_NAME=wiki\n", env: map[string]string{"COMPOSE_PROJECT_NAME": "bank"}, project: "bank"},
	} {
		t.Run(label, func(t *testing.T) {
			name, out := volumeName(t, c.head, c.dotenv, c.env)
			if !strings.HasPrefix(name, c.project+"_dbdata-") {
				t.Errorf("name = %q, want the project %s", name, c.project)
			}
			if !strings.Contains(out, "the project name is "+c.project+" (from ") {
				t.Errorf("the name used is not printed:\n%s", out)
			}
		})
	}
}

func TestVolumeNotKeptWithoutAProjectName(t *testing.T) {
	for label, c := range map[string]struct {
		head, dotenv string
		env          map[string]string
	}{
		"name unset":    {head: "name: ${NOPE_PROJ}\n"},
		".env unset":    {dotenv: "COMPOSE_PROJECT_NAME=${NOPE_PROJ}\n"},
		".env broken":   {dotenv: "this is not an entry\n"},
		"env files":     {env: map[string]string{"COMPOSE_ENV_FILES": "prod.env"}},
		"name mistaken": {head: "name: ${}\n"},
	} {
		t.Run(label, func(t *testing.T) {
			name, out := volumeName(t, c.head, c.dotenv, c.env)
			if name != "" || !strings.Contains(out, "cannot be determined") {
				t.Errorf("name = %q\n%s", name, out)
			}
		})
	}
}

func TestVolumeNameIsNormalisedAsCompose(t *testing.T) {
	for _, c := range [][2]string{{"Demo", "demo"}, {"my.app", "myapp"}, {"_-Shop 1", "shop1"}} {
		x, _ := volumeName(t, "name: "+c[0]+"\n", "", nil)
		y, _ := volumeName(t, "name: "+c[1]+"\n", "", nil)
		if x == "" || x != y {
			t.Errorf("%s and %s are one project in docker compose, volumes %q and %q", c[0], c[1], x, y)
		}
	}
	x, _, _ := volumeProject(t, "My.App", map[string]string{"compose.yaml": oneVolume}, nil, "--volumes")
	y, _, _ := volumeProject(t, "myapp", map[string]string{"compose.yaml": oneVolume}, nil, "--volumes")
	if x == "" || x != y {
		t.Errorf("folders My.App and myapp: %q and %q", x, y)
	}
}

func TestVolumeNotKeptWithAProjectNameComposeRefuses(t *testing.T) {
	for label, c := range map[string]struct {
		head, dotenv string
		env          map[string]string
	}{
		"environment":             {env: map[string]string{"COMPOSE_PROJECT_NAME": "Shop"}},
		".env":                    {dotenv: "COMPOSE_PROJECT_NAME=my.app\n"},
		"nothing left":            {head: "name: \"...\"\n"},
		"env files in it":         {dotenv: "COMPOSE_ENV_FILES=prod.env\n"},
		"name expands to nothing": {head: "name: \"${P}\"\n", env: map[string]string{"P": ""}},
		"disable env file in it":  {dotenv: "COMPOSE_DISABLE_ENV_FILE=1\nCOMPOSE_PROJECT_NAME=wiki\n"},
	} {
		t.Run(label, func(t *testing.T) {
			name, out := volumeName(t, c.head, c.dotenv, c.env)
			if name != "" || !strings.Contains(out, "cannot be determined") {
				t.Errorf("name = %q\n%s", name, out)
			}
		})
	}
}

// an empty COMPOSE_PROJECT_NAME hides the one of the .env, not the other checks. With -f, so
// that the refusal is not the one of the files that docker compose reads without it
func TestVolumeNameWithAnEmptyVariableStillChecks(t *testing.T) {
	name, _, out := volumeProject(t, "docker", map[string]string{"compose.yaml": "name: ${P:-mail}\n" + oneVolume},
		map[string]string{"COMPOSE_PROJECT_NAME": "", "COMPOSE_ENV_FILES": "prod.env"}, "--volumes", "-f", "compose.yaml")
	if name != "" || !strings.Contains(out, "cannot be determined") {
		t.Errorf("name = %q\n%s", name, out)
	}
}

func TestVolumeNameWithoutTheEnvFile(t *testing.T) {
	for label, head := range map[string]string{"variable": "", "name": "name: ${P:-docker}\n"} {
		name, out := volumeName(t, head, "COMPOSE_PROJECT_NAME=wiki\nP=bank\n", map[string]string{"COMPOSE_DISABLE_ENV_FILE": "1"})
		if !strings.HasPrefix(name, "docker_dbdata-") {
			t.Errorf("%s: name = %q\n%s", label, name, out)
		}
	}
}

func TestVolumeNotKeptWhenComposeReadsOtherFiles(t *testing.T) {
	over := "services:\n  web:\n    image: web:1\n    volumes: [dbdata:/x]\n"
	for label, c := range map[string]struct {
		files, env map[string]string
		why        string
	}{
		"compose.override.yaml":        {files: map[string]string{"compose.override.yaml": over}, why: "override file compose.override.yaml"},
		"compose.override.yml":         {files: map[string]string{"compose.override.yml": "name: shop\n"}, why: "override file compose.override.yml"},
		"docker-compose.override.yaml": {files: map[string]string{"docker-compose.override.yaml": over}, why: "override file docker-compose.override.yaml"},
		"docker-compose.override.yml":  {files: map[string]string{"docker-compose.override.yml": over}, why: "override file docker-compose.override.yml"},
		"COMPOSE_FILE":                 {env: map[string]string{"COMPOSE_FILE": "compose.yaml:x.yaml"}, why: "COMPOSE_FILE of the environment"},
		"COMPOSE_FILE of .env":         {files: map[string]string{".env": "COMPOSE_FILE=compose.yaml:x.yaml\n"}, why: "COMPOSE_FILE of the .env file"},
		"COMPOSE_FILE and a name":      {files: map[string]string{".env": "COMPOSE_FILE=x.yaml\n"}, env: map[string]string{"COMPOSE_PROJECT_NAME": "shop"}, why: "COMPOSE_FILE of the .env file"},
		"env files and a name":         {env: map[string]string{"COMPOSE_PROJECT_NAME": "shop", "COMPOSE_ENV_FILES": "prod.env"}, why: "COMPOSE_ENV_FILES"},
	} {
		t.Run(label, func(t *testing.T) {
			files := map[string]string{"compose.yaml": oneVolume}
			for n, s := range c.files {
				files[n] = s
			}
			name, _, out := volumeProject(t, "docker", files, c.env, "--volumes")
			if name != "" || !strings.Contains(out, c.why) {
				t.Errorf("name = %q, want %q said\n%s", name, c.why, out)
			}
		})
	}
}

// without -f the tool takes the file that docker compose takes, so the other default names
// do not stop the volume
func TestVolumeKeptBesideAnotherDefaultName(t *testing.T) {
	files := map[string]string{"compose.yaml": oneVolume, "docker-compose.yml": "name: shop\n" + oneVolume}
	name, _, out := volumeProject(t, "docker", files, nil, "--volumes")
	if !strings.HasPrefix(name, "docker_dbdata-") || !strings.Contains(out, "using compose.yaml; ignored: docker-compose.yml") {
		t.Errorf("name = %q\n%s", name, out)
	}
}

// what docker compose would read and the tool does not is said, with and without --volumes,
// and only once
func TestIgnoredComposeFilesAreWarned(t *testing.T) {
	const override = "the override file compose.override.yaml"
	over := map[string]string{"compose.override.yaml": "name: shop\n"}
	for label, c := range map[string]struct {
		files, env map[string]string
		flags      []string
		once       []string // said exactly once
		never      string
	}{
		"override":                 {files: over, once: []string{"warning: " + override + " is not read"}},
		"COMPOSE_FILE":             {env: map[string]string{"COMPOSE_FILE": "x.yaml"}, once: []string{"warning: COMPOSE_FILE of the environment is not read"}},
		"COMPOSE_FILE of .env":     {files: map[string]string{".env": "COMPOSE_FILE=x.yaml\n"}, once: []string{"warning: COMPOSE_FILE of the .env file is not read"}},
		"override with -f":         {files: over, flags: []string{"-f", "compose.yaml"}, once: []string{"warning: " + override + " is not read: since -f is given"}},
		"-f not a default":         {files: map[string]string{"prod.yaml": oneVolume, "compose.override.yaml": "name: shop\n"}, flags: []string{"-f", "prod.yaml"}, never: "warning:"},
		"several -f":               {files: map[string]string{"base.yaml": oneVolume}, flags: []string{"-f", "base.yaml", "-f", "compose.yaml"}, once: []string{"warning: several -f: not read: base.yaml; "}},
		"nothing":                  {never: "warning:"},
		"--volumes, refused":       {files: over, flags: []string{"--volumes"}, once: []string{override}, never: "warning:"},
		"--volumes, refused, both": {files: over, env: map[string]string{"COMPOSE_FILE": "x.yaml"}, flags: []string{"--volumes"}, once: []string{override, "COMPOSE_FILE of the environment", "warning:"}},
		"--volumes, kept with -f":  {files: over, flags: []string{"--volumes", "-f", "compose.yaml"}, once: []string{override}, never: "warning:"},
		"--volumes, no name":       {files: over, env: map[string]string{"COMPOSE_PROJECT_NAME": "Shop"}, flags: []string{"--volumes"}, once: []string{"warning: " + override}},
		"--volumes, several -f":    {files: map[string]string{"base.yaml": oneVolume}, flags: []string{"--volumes", "-f", "base.yaml", "-f", "compose.yaml"}, once: []string{"warning: several -f", "docker compose merges", "-f is given more than once"}},
	} {
		t.Run(label, func(t *testing.T) {
			files := map[string]string{"compose.yaml": oneVolume}
			for n, s := range c.files {
				files[n] = s
			}
			_, _, all := volumeProject(t, "docker", files, c.env, c.flags...)
			// the messages of the run, not the report, which gives the reason of each volume
			out := ""
			for _, l := range strings.Split(all, "\n") {
				if strings.HasPrefix(l, "warning:") || strings.HasPrefix(l, "--volumes:") {
					out += l + "\n"
				}
			}
			for _, s := range c.once {
				if n := strings.Count(out, s); n != 1 {
					t.Errorf("%q said %d times:\n%s", s, n, out)
				}
			}
			if c.never != "" && strings.Contains(out, c.never) {
				t.Errorf("%q said:\n%s", c.never, out)
			}
		})
	}
}

// docker compose -f reads only the file it names
func TestVolumeKeptBesideOtherFilesWithF(t *testing.T) {
	files := map[string]string{"compose.yaml": oneVolume, "docker-compose.yml": oneVolume, "compose.override.yaml": "name: shop\n", ".env": "COMPOSE_FILE=x.yaml\n"}
	name, _, out := volumeProject(t, "docker", files, map[string]string{"COMPOSE_FILE": "y.yaml"}, "--volumes", "-f", "compose.yaml")
	if !strings.HasPrefix(name, "docker_dbdata-") {
		t.Errorf("name = %q\n%s", name, out)
	}
}

func TestVolumeSettingsDoNothingWithoutTheFlag(t *testing.T) {
	base := map[string]string{"compose.yaml": oneVolume}
	_, plain, a := volumeProject(t, "docker", base, nil)
	other := map[string]string{"compose.yaml": oneVolume, "compose.override.yaml": "name: shop\n", ".env": "COMPOSE_PROJECT_NAME=wiki\n"}
	_, set, b := volumeProject(t, "docker", other, map[string]string{"COMPOSE_PROJECT_NAME": "Bank", "COMPOSE_ENV_FILES": "x", "COMPOSE_FILE": "y"})
	if plain != set || strings.Contains(a+b, "project name") || strings.Contains(a+b, "--volumes:") {
		t.Errorf("%s, %s\n%s\n%s", plain, set, a, b)
	}
}

// -f with a default file: docker compose without -f would read more than the tool
func TestVolumeWithFSaysWhatIsNotRead(t *testing.T) {
	const override = "services:\n  web:\n    image: web:1\n    volumes: [dbdata:/x]\n"
	for label, c := range map[string]struct {
		file       string
		files, env map[string]string
		said       string
	}{
		"override file":                {files: map[string]string{"compose.override.yaml": override}, said: "the override file compose.override.yaml is not read"},
		"COMPOSE_FILE":                 {env: map[string]string{"COMPOSE_FILE": "x.yaml"}, said: "COMPOSE_FILE of the environment is not read"},
		"COMPOSE_FILE of .env":         {files: map[string]string{".env": "COMPOSE_FILE=x.yaml\n"}, said: "COMPOSE_FILE of the .env file is not read"},
		"nothing else":                 {},
		"a file that is not a default": {file: "prod.yaml", files: map[string]string{"prod.yaml": oneVolume, "compose.override.yaml": override}},
	} {
		t.Run(label, func(t *testing.T) {
			files := map[string]string{"compose.yaml": oneVolume}
			for n, s := range c.files {
				files[n] = s
			}
			if c.file == "" {
				c.file = "compose.yaml"
			}
			name, _, out := volumeProject(t, "docker", files, c.env, "--volumes", "-f", c.file)
			if !strings.HasPrefix(name, "docker_dbdata-") {
				t.Errorf("name = %q\n%s", name, out)
			}
			if c.said == "" && strings.Contains(out, "is not read") || !strings.Contains(out, c.said) {
				t.Errorf("want %q said:\n%s", c.said, out)
			}
		})
	}
}

func TestVolumeNotKeptWithSeveralFiles(t *testing.T) {
	files := map[string]string{"base.yaml": "name: shop\nservices:\n  web:\n    image: web:1\n    volumes: [dbdata:/x]\n", "compose.yaml": oneVolume}
	name, _, out := volumeProject(t, "docker", files, nil, "--volumes", "-f", "base.yaml", "-f", "compose.yaml")
	if name != "" || !strings.Contains(out, "-f is given more than once") {
		t.Errorf("name = %q\n%s", name, out)
	}
	// without --volumes the last one is read, as before
	_, _, out = volumeProject(t, "docker", files, nil, "-f", "base.yaml", "-f", "compose.yaml")
	if strings.Contains(out, "more than once") {
		t.Errorf("said without --volumes:\n%s", out)
	}
}
