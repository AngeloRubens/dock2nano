package cmd

import (
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/compose"
)

const deniedMydb = "ERROR: failed to solve: mydb: failed to resolve source metadata for docker.io/library/mydb:latest: pull access denied, repository does not exist or may require authorization"

// A service that has image: and no build is not built by the tool, so the hint
// must not blame the tag that the tool gives to the images it builds.
func TestHintServiceWithoutBuild(t *testing.T) {
	p := &compose.Project{Services: []*compose.Service{
		{Name: "db", Image: "mydb"},
		{Name: "app", Build: &compose.Build{Context: "app"}},
	}}
	h := buildHintIn(deniedMydb, hintContextFor(p, p.Services[1]))
	if h == "" {
		t.Fatal("no hint")
	}
	if strings.Contains(h, "tags the image it builds") {
		t.Fatalf("the hint blames the tag of a service the tool does not build: %q", h)
	}
}

// A name listed in build.additional_contexts of the failing service is a named
// context of it, also when another service has it as image: (the form
// "mydb: service:base").
func TestHintContextBeforeImage(t *testing.T) {
	p := &compose.Project{Services: []*compose.Service{
		{Name: "base", Image: "mydb", Build: &compose.Build{Context: "base"}},
		{Name: "app", Build: &compose.Build{Context: "app", ContextNames: []string{"mydb"}}},
	}}
	h := buildHintIn(deniedMydb, hintContextFor(p, p.Services[1]))
	if !strings.Contains(h, "mydb is a named build context of this service") {
		t.Fatalf("a listed named context is not called one: %q", h)
	}
}

// The image: of a service that the tool builds is named in the hint.
func TestHintImageOfBuiltService(t *testing.T) {
	p := &compose.Project{Services: []*compose.Service{
		{Name: "base", Image: "mydb:1", Build: &compose.Build{Context: "base"}},
		{Name: "app", Build: &compose.Build{Context: "app"}},
	}}
	h := buildHintIn(deniedMydb, hintContextFor(p, p.Services[1]))
	if !strings.Contains(h, "the image: of the service base") {
		t.Fatalf("hint %q", h)
	}
}

// shortImageName strips the tag, the digest and docker.io/library, and gives ""
// for a reference with a namespace or a registry host (with or without a port).
func TestShortImageName(t *testing.T) {
	for in, want := range map[string]string{
		"mybase":                             "mybase",
		"mybase:1.0":                         "mybase",
		"mybase@sha256:abcd":                 "mybase",
		"mybase:1.0@sha256:abcd":             "mybase",
		"docker.io/library/mybase:2":         "mybase",
		"library/mybase@sha256:abcd":         "mybase",
		"library/mybase":                     "mybase",
		"":                                   "",
		"org/mybase":                         "",
		"localhost:5000/base":                "",
		"localhost/base":                     "",
		"registry.example.com/app":           "",
		"registry.example.com:5000/team/app": "",
		"docker.io/org/app":                  "",
	} {
		if got := shortImageName(in); got != want {
			t.Errorf("shortImageName(%q) = %q, want %q", in, got, want)
		}
	}
}

// FROM NAME or COPY --from=NAME with NAME a key of build.additional_contexts is
// warned about before the build: the tool does not pass the context.
func TestPrebuildNamedContextNames(t *testing.T) {
	ctx := func(names ...string) func(*prebuildInput) {
		return func(in *prebuildInput) { in.ContextNames = names }
	}
	rows := []struct {
		name string
		df   string
		mut  func(*prebuildInput)
		want int
	}{
		{"FROM the name", "FROM mydb\nEXPOSE 80\n", ctx("mydb"), 1},
		{"FROM the name with a platform", "FROM --platform=linux/amd64 mydb\nEXPOSE 80\n", ctx("mydb"), 1},
		{"COPY --from the name", "FROM alpine\nCOPY --from=mydb /a /a\n", ctx("mydb"), 1},
		{"both", "FROM mydb AS b\nFROM alpine\nCOPY --from=mydb /a /a\nCOPY --from=b /x /x\n", ctx("mydb"), 2},
		{"another name", "FROM mydb\n", ctx("other"), 0},
		{"no contexts", "FROM mydb\nCOPY --from=mydb /a /a\n", nil, 0},
		{"a stage of the Dockerfile with that name", "FROM alpine AS mydb\nFROM mydb\nCOPY --from=mydb /a /a\n", ctx("mydb"), 0},
		{"a variable", "ARG B=mydb\nFROM ${B}\n", ctx("mydb"), 0},
		{"a stage that is not built", "FROM mydb AS x\nFROM alpine AS y\n", func(in *prebuildInput) { in.ContextNames = []string{"mydb"}; in.Target = "y" }, 0},
		{"the image with a tag is not the name", "FROM mydb:1\n", ctx("mydb"), 0},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			ws := runPrebuild(t, r.df, nil, r.mut)
			if got := count(ws, "named build context of this service"); got != r.want {
				t.Fatalf("%d warnings, want %d: %q", got, r.want, ws)
			}
		})
	}
}

// The warning is printed by convert before docker build, and the build goes on.
func TestConvertWarnsNamedContextUsedAsImage(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    build:\n      context: web\n      additional_contexts:\n        mydb: ./vendor/mydb\n")
	h.write("web/Dockerfile", "FROM alpine\nCOPY --from=mydb /a /a\nEXPOSE 80\n")
	h.mustRun(0, "convert")
	if !strings.Contains(h.stderr.String(), "named build context of this service") || len(h.dock.builds) != 1 {
		t.Fatalf("builds %d, stderr %q", len(h.dock.builds), h.stderr.String())
	}
}

// The error that convert prints carries text of the compose file (here the body
// of a bad ${...}): control and format characters are removed from it.
func TestConvertErrorTextIsCleaned(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    build:\n      context: \"web${A\\u202e\\x1b[31m B}\"\n")
	h.write("web/Dockerfile", "FROM alpine\nEXPOSE 80\n")
	if got := h.run("convert"); got == 0 {
		t.Fatalf("status %d", got)
	}
	e := h.stderr.String()
	if !strings.Contains(e, "invalid interpolation format: ${A[31m B}") {
		t.Fatalf("stderr %q", e)
	}
	if strings.ContainsAny(e, "\x1b\u202e") {
		t.Fatalf("stderr holds a control or format character: %q", e)
	}
}
