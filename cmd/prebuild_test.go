package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/dockerfile"
)

// runPrebuild writes the files in a new context, parses df and runs the checks.
func runPrebuild(t *testing.T, df string, files map[string]string, mut func(*prebuildInput)) []string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f, err := dockerfile.Parse(strings.NewReader(df))
	if err != nil {
		t.Fatal(err)
	}
	in := prebuildInput{File: f, ContextDir: dir, Single: true}
	if mut != nil {
		mut(&in)
	}
	return prebuildChecks(in)
}

// count returns how many warnings contain sub.
func count(ws []string, sub string) int {
	n := 0
	for _, w := range ws {
		if strings.Contains(w, sub) {
			n++
		}
	}
	return n
}

func TestPrebuildArgs(t *testing.T) {
	rows := []struct {
		name string
		df   string
		mut  func(*prebuildInput)
		want []string // names of the ARGs that are warned about
	}{
		{"global used in FROM", "ARG V\nFROM alpine:${V}\n", nil, []string{"V"}},
		{"global used in FROM without braces", "ARG V\nFROM alpine:$V\n", nil, []string{"V"}},
		{"global not used in FROM", "ARG V\nFROM alpine\n", nil, nil},
		{"global that is only part of a word", "ARG V\nFROM alpine:$VERSION\n", nil, nil},
		{"global with default", "ARG V=3\nFROM alpine:${V}\n", nil, nil},
		{"global with empty default", "ARG V=\nFROM alpine:${V}\n", nil, nil},
		{"stage without default", "FROM alpine\nARG VERSION\nRUN echo $VERSION\n", nil, []string{"VERSION"}},
		{"stage with default", "FROM alpine\nARG VERSION=1\n", nil, nil},
		{"stage redeclares a global default", "ARG VERSION=1\nFROM alpine\nARG VERSION\n", nil, nil},
		{"stage redeclares a global without default", "ARG VERSION\nFROM alpine\nARG VERSION\n", nil, []string{"VERSION"}},
		{"given", "FROM alpine\nARG VERSION\n", func(in *prebuildInput) { in.Args = map[string]string{"VERSION": "1"} }, nil},
		{"given empty", "FROM alpine\nARG VERSION\n", func(in *prebuildInput) { in.Args = map[string]string{"VERSION": ""} }, nil},
		{"predefined", "FROM alpine\nARG TARGETARCH\nARG http_proxy\n", nil, nil},
		{"twice is one warning", "FROM alpine AS a\nARG X\nFROM alpine\nARG X\nCOPY --from=a /a /a\n", nil, []string{"X"}},
		{"stage that is not built", "FROM alpine AS a\nARG X\nFROM alpine AS b\nARG Y\n", func(in *prebuildInput) { in.Target = "b" }, []string{"Y"}},
		{"stage copied from is built", "FROM alpine AS a\nARG X\nFROM alpine AS b\nCOPY --from=a /a /a\n", func(in *prebuildInput) { in.Target = "b" }, []string{"X"}},
		{"stage it builds on is built", "FROM alpine AS a\nARG X\nFROM a AS b\n", func(in *prebuildInput) { in.Target = "b" }, []string{"X"}},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			ws := runPrebuild(t, r.df, nil, r.mut)
			if count(ws, "without a default") != len(r.want) || len(ws) != len(r.want) {
				t.Fatalf("warnings %q, want ARGs %v", ws, r.want)
			}
			for i, n := range r.want {
				if !strings.Contains(ws[i], "ARG "+n+" ") || !strings.Contains(ws[i], "--build-arg "+n+"=VALUE") || !strings.Contains(ws[i], "build.args") {
					t.Errorf("warning %q does not name ARG %s and how to give it", ws[i], n)
				}
			}
		})
	}
}

func TestPrebuildSources(t *testing.T) {
	rows := []struct {
		name   string
		df     string
		files  map[string]string
		target string
		want   []string // sources reported as missing
	}{
		{"present", "FROM alpine\nCOPY app /app\n", map[string]string{"app": "x"}, "", nil},
		{"missing", "FROM alpine\nCOPY app /app\n", nil, "", []string{"app"}},
		{"missing add", "FROM alpine\nADD tool.tar /t\n", nil, "", []string{"tool.tar"}},
		{"directory present", "FROM alpine\nCOPY dist/ /app\n", map[string]string{"dist/a": "x"}, "", nil},
		{"context root", "FROM alpine\nCOPY . /app\n", nil, "", nil},
		{"leading slash is the context", "FROM alpine\nCOPY /app /app\n", map[string]string{"app": "x"}, "", nil},
		{"glob that matches", "FROM alpine\nCOPY bin/* /app\n", map[string]string{"bin/a": "x"}, "", nil},
		{"glob without match", "FROM alpine\nCOPY bin/* /app\n", map[string]string{"other/a": "x"}, "", []string{"bin/*"}},
		{"from stage", "FROM alpine AS a\nFROM alpine\nCOPY --from=a /nope /app\n", nil, "", nil},
		{"url", "FROM alpine\nADD https://example.com/x.tgz /x\n", nil, "", nil},
		{"variable", "FROM alpine\nCOPY bin/$T/app /app\n", nil, "", nil},
		{"outside the context", "FROM alpine\nCOPY ../x /x\n", nil, "", nil},
		{"two sources one missing", "FROM alpine\nCOPY a b /d/\n", map[string]string{"a": "x"}, "", []string{"b"}},
		{"same source twice", "FROM alpine\nCOPY a /1\nCOPY a /2\n", nil, "", []string{"a"}},
		{"stage not built", "FROM alpine AS a\nCOPY gone /g\nFROM alpine AS b\n", nil, "b", nil},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			ws := runPrebuild(t, r.df, r.files, func(in *prebuildInput) { in.Target = r.target })
			if got := count(ws, "is not in the build context"); got != len(r.want) {
				t.Fatalf("warnings %q, want missing %v", ws, r.want)
			}
			for i, n := range r.want {
				if !strings.HasPrefix(ws[i], "COPY source "+`"`+n+`"`) && !strings.HasPrefix(ws[i], "ADD source "+`"`+n+`"`) {
					t.Errorf("warning %q does not name %q", ws[i], n)
				}
				if !strings.Contains(ws[i], ".dockerignore is not checked") {
					t.Errorf("warning %q does not say that .dockerignore is not checked", ws[i])
				}
			}
		})
	}
}

func TestPrebuildHints(t *testing.T) {
	const df = "FROM alpine\nCOPY app /app\n"
	const mk = "VERSION=1\nbuild: deps\n\tgo build -o app\nbuild-all:\n\techo\nclean:\n\trm app\nFLAGS := -x\n"
	const wf = "jobs:\n  b:\n    steps:\n      - uses: actions/checkout@v4\n      - run: make release\n      - run: echo hi\n"
	rows := []struct {
		name  string
		files map[string]string
		want  []string // substrings of the lines, in order
	}{
		{"nothing", map[string]string{"README": "x"}, nil},
		{"makefile", map[string]string{"Makefile": mk}, []string{`found in Makefile: target "build" (make build)`, `target "build-all"`}},
		{"makefile without a build target", map[string]string{"Makefile": "FLAGS := -x\nclean:\n\trm app\n"}, nil},
		{"taskfile", map[string]string{"Taskfile.yml": "version: '3'\ntasks:\n  build:\n    cmds:\n      - go build\n  test:\n    cmds: []\n"}, []string{`found in Taskfile.yml: task "build" (task build)`}},
		{"goreleaser yaml", map[string]string{".goreleaser.yaml": "builds: []\n"}, []string{"found in .goreleaser.yaml:"}},
		{"goreleaser yml", map[string]string{".goreleaser.yml": "builds: []\n"}, []string{"found in .goreleaser.yml:"}},
		{"package json", map[string]string{"package.json": `{"scripts":{"build":"vite build","test":"x"}}`}, []string{`found in package.json: script "build": vite build`}},
		{"package json without build", map[string]string{"package.json": `{"scripts":{"test":"x"}}`}, nil},
		{"package json that is not json", map[string]string{"package.json": `{`}, nil},
		{"workflow", map[string]string{".github/workflows/ci.yml": wf}, []string{"found in .github/workflows/ci.yml: run: make release"}},
		{"at most three, in the order of the table", map[string]string{
			"Makefile": mk, "Taskfile.yml": "tasks:\n  build:\n", ".goreleaser.yaml": "x: 1\n", "package.json": `{"scripts":{"build":"x"}}`, ".github/workflows/ci.yml": wf,
		}, []string{"found in Makefile", "found in Makefile", "found in Taskfile.yml"}},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			ws := runPrebuild(t, df, r.files, nil)
			var hint string
			for _, w := range ws {
				if strings.Contains(w, "candidates for the step") {
					hint = w
				}
			}
			if len(r.want) == 0 {
				if hint != "" || len(ws) != 1 {
					t.Fatalf("no hint expected: %q", ws)
				}
				return
			}
			if hint == "" || !strings.Contains(hint, "not run by this tool") {
				t.Fatalf("hint missing or without the note that it is not run: %q", ws)
			}
			lines := strings.Split(hint, "\n")[1:]
			if len(lines) != len(r.want) || len(lines) > 3 {
				t.Fatalf("lines %q, want %d", lines, len(r.want))
			}
			for i, w := range r.want {
				if !strings.Contains(lines[i], w) {
					t.Errorf("line %d is %q, want it to contain %q", i, lines[i], w)
				}
			}
		})
	}
	// no hint when nothing is missing
	ws := runPrebuild(t, df, map[string]string{"app": "x", "Makefile": mk}, nil)
	if len(ws) != 0 {
		t.Errorf("nothing is missing, got %q", ws)
	}
}

func TestPrebuildEntrypointOnly(t *testing.T) {
	rows := []struct {
		name string
		df   string
		mut  func(*prebuildInput)
		want bool
	}{
		{"bare binary", "FROM alpine\nENTRYPOINT [\"ntfy\"]\n", nil, true},
		{"absolute path", "FROM alpine\nENTRYPOINT [\"/usr/bin/ntfy\"]\n", nil, true},
		{"with cmd", "FROM alpine\nENTRYPOINT [\"ntfy\"]\nCMD [\"serve\"]\n", nil, false},
		{"with arguments", "FROM alpine\nENTRYPOINT [\"ntfy\", \"serve\"]\n", nil, false},
		{"shell form", "FROM alpine\nENTRYPOINT ntfy\n", nil, false},
		{"script", "FROM alpine\nENTRYPOINT [\"/entrypoint.sh\"]\n", nil, false},
		{"no entrypoint", "FROM alpine\n", nil, false},
		{"more than one service", "FROM alpine\nENTRYPOINT [\"ntfy\"]\n", func(in *prebuildInput) { in.Single = false }, false},
		{"command given", "FROM alpine\nENTRYPOINT [\"ntfy\"]\n", func(in *prebuildInput) { in.CommandOverride = true }, false},
		{"entrypoint of an earlier stage", "FROM alpine AS a\nENTRYPOINT [\"ntfy\"]\nFROM alpine\n", nil, false},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			ws := runPrebuild(t, r.df, nil, r.mut)
			got := count(ws, "and no CMD") == 1
			if got != r.want || len(ws) > 1 {
				t.Fatalf("warnings %q, want note %v", ws, r.want)
			}
			if got && (!strings.Contains(ws[0], "line 2") || !strings.Contains(ws[0], "--command SERVICE=ARGS")) {
				t.Errorf("note %q", ws[0])
			}
		})
	}
}

func TestPrebuildLoopback(t *testing.T) {
	rows := []struct {
		name string
		df   string
		want string // the flag that is reported, "" for none
	}{
		{"cmd flag and value", "FROM alpine\nCMD [\"app\", \"--host\", \"127.0.0.1\"]\n", "--host 127.0.0.1"},
		{"cmd flag=value", "FROM alpine\nCMD [\"app\", \"--bind=127.0.0.1:8000\"]\n", "--bind=127.0.0.1:8000"},
		{"short flag with port", "FROM alpine\nCMD [\"gunicorn\", \"-b\", \"localhost:8000\"]\n", "-b localhost:8000"},
		{"shell form", "FROM alpine\nCMD app -h 127.0.0.1 -p 80\n", "-h 127.0.0.1"},
		{"entrypoint", "FROM alpine\nENTRYPOINT [\"app\", \"--listen=localhost:80\"]\n", "--listen=localhost:80"},
		{"ipv6", "FROM alpine\nCMD [\"app\", \"--addr\", \"[::1]:80\"]\n", "--addr [::1]:80"},
		{"all addresses", "FROM alpine\nCMD [\"app\", \"--host\", \"0.0.0.0\"]\n", ""},
		{"flag that is not a bind flag", "FROM alpine\nCMD [\"app\", \"--redis\", \"127.0.0.1:6379\"]\n", ""},
		{"loopback as an argument without a flag", "FROM alpine\nCMD [\"app\", \"127.0.0.1\"]\n", ""},
		{"flag as the last word", "FROM alpine\nCMD [\"app\", \"--host\"]\n", ""},
		{"no command", "FROM alpine\n", ""},
		{"earlier stage", "FROM alpine AS a\nCMD [\"app\", \"--host\", \"127.0.0.1\"]\nFROM alpine\n", ""},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			ws := runPrebuild(t, r.df, nil, nil)
			if r.want == "" {
				if len(ws) != 0 {
					t.Fatalf("warnings %q, want none", ws)
				}
				return
			}
			if len(ws) != 1 || !strings.Contains(ws[0], `"`+r.want+`"`) || !strings.Contains(ws[0], "0.0.0.0") {
				t.Fatalf("warnings %q, want one with %q", ws, r.want)
			}
		})
	}
}

func TestPrebuildNoStageOrTarget(t *testing.T) {
	if ws := prebuildChecks(prebuildInput{}); ws != nil {
		t.Errorf("no file: %q", ws)
	}
	if ws := prebuildChecks(prebuildInput{File: &dockerfile.File{}}); ws != nil {
		t.Errorf("no stage: %q", ws)
	}
	ws := runPrebuild(t, "FROM alpine\nCOPY gone /g\n", nil, func(in *prebuildInput) { in.Target = "nope" })
	if ws != nil {
		t.Errorf("unknown target: %q", ws)
	}
}
