package twin

import (
	"strings"
	"testing"
)

// A builder that stays Alpine (it uses apk to install a compiler) and whose output, linked against
// musl, is copied into a stage that is swapped to glibc: the swapped stage gets files that need the
// musl loader, which the glibc image does not have. The swap must not happen, or a note must say it.
func TestKeptAlpineBuilderIntoSwappedStage(t *testing.T) {
	f := parse(t, "FROM python:3.12-alpine AS build\nRUN apk add --no-cache gcc musl-dev\nRUN pip install --prefix=/install uvloop\nFROM python:3.12-alpine\nCOPY --from=build /install /usr/local\nCMD [\"python\"]\n")
	got, err := Plan(f, -1, exists("python:3.12"))
	if err != nil {
		t.Fatal(err)
	}
	var final *Decision
	noted := false
	for i := range got {
		if got[i].Line == 4 {
			final = &got[i]
		}
		if got[i].Line == 5 && got[i].Note != "" {
			noted = true
		}
	}
	if final != nil && final.Twin != "" && !noted {
		t.Errorf("the final stage is swapped to %s while it copies files built against musl from a stage that stays Alpine, and nothing is said: %+v", final.Twin, got)
	}
}

// FROM ${RUNTIME} with RUNTIME=scratch: the builder output goes into scratch as with FROM scratch.
func TestScratchFinalThroughAnArg(t *testing.T) {
	f := parse(t, "ARG RUNTIME=scratch\nFROM golang:1.22-alpine AS build\nRUN go build -o /app .\nFROM ${RUNTIME}\nCOPY --from=build /app /app\n")
	got, err := Plan(f, -1, exists("golang:1.22"))
	if err != nil {
		t.Fatal(err)
	}
	b := byBase(got, "golang:1.22-alpine")
	said := false
	for _, d := range got {
		if strings.Contains(d.Base, "RUNTIME") && d.Note != "" {
			said = true
		}
	}
	if b != nil && b.Twin != "" && !said {
		t.Errorf("the builder is swapped to glibc and its output goes into FROM ${RUNTIME} = scratch, nothing said: %+v", got)
	}
}

// The destination of the copy from a stage that stays Alpine is kept, with the note, and the
// decision reaches a chain of three stages.
func TestKeptAlpineBuilderKeepsTheDestinationWithANote(t *testing.T) {
	f := parse(t, "FROM python:3.12-alpine AS build\nRUN apk add gcc\nFROM python:3.12-alpine AS mid\nCOPY --from=build /install /usr/local\nFROM python:3.12-alpine AS last\nCOPY --from=mid /usr/local /usr/local\n")
	got, err := Plan(f, -1, exists("python:3.12"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %+v", got)
	}
	for _, d := range got[1:] {
		if d.Twin != "" || !strings.Contains(d.Note, "which stays Alpine (musl)") {
			t.Errorf("the stage at line %d was not kept with the note: %+v", d.Line, d)
		}
	}
}

func TestDistrolessStaticFinalKeepsTheBuilder(t *testing.T) {
	f := parse(t, "FROM golang:1.22-alpine AS build\nRUN go build -o /app .\nFROM gcr.io/distroless/static-debian12\nCOPY --from=build /app /app\n")
	got, _ := Plan(f, -1, exists("golang:1.22"))
	if len(got) != 1 || got[0].Twin != "" || !strings.Contains(got[0].Note, "gcr.io/distroless/static") {
		t.Errorf("got %+v", got)
	}
	// another distroless image has libc and is not in the rule
	f = parse(t, "FROM golang:1.22-alpine AS build\nFROM gcr.io/distroless/base-debian12\nCOPY --from=build /app /app\n")
	got, _ = Plan(f, -1, exists("golang:1.22"))
	if len(got) != 1 || got[0].Twin == "" {
		t.Errorf("got %+v", got)
	}
}

// The note of a variable base names the ARG that the FROM uses: a Debian runtime ARG gets none
// when only another ARG has Alpine in it.
func TestVariableBaseNoteIsSpecificToItsArg(t *testing.T) {
	f := parse(t, "ARG BUILD=golang:1.22-alpine\nARG RUN=debian:12\nFROM ${BUILD} AS build\nFROM ${RUN}\nCOPY --from=build /app /app\n")
	got, _ := Plan(f, -1, exists())
	if len(got) != 1 || got[0].Base != "${BUILD}" || !strings.Contains(got[0].Note, "ARG BUILD") {
		t.Errorf("got %+v", got)
	}
}

// An ARG with no default whose value comes from a build argument of the build.
func TestBuildArgumentSetsAnArgWithNoDefault(t *testing.T) {
	text := "ARG RUNTIME\nFROM golang:1.22-alpine AS build\nRUN go build -o /app .\nFROM ${RUNTIME}\nCOPY --from=build /app /app\n"
	got, err := PlanWithArgs(parse(t, text), -1, exists("golang:1.22"), map[string]string{"RUNTIME": "scratch"})
	if err != nil {
		t.Fatal(err)
	}
	if b := byBase(got, "golang:1.22-alpine"); b == nil || b.Twin != "" {
		t.Errorf("got %+v", got)
	}
	// a build argument for a name the file does not declare is not an ARG of it: no effect
	got, _ = PlanWithArgs(parse(t, "FROM golang:1.22-alpine AS build\nFROM ${X}\nCOPY --from=build /app /app\n"), -1, exists("golang:1.22"), map[string]string{"X": "scratch"})
	if b := byBase(got, "golang:1.22-alpine"); b == nil || b.Twin == "" {
		t.Errorf("an undeclared build argument was used: %+v", got)
	}
}

func TestBuildArgumentWithAlpineIsSaid(t *testing.T) {
	got, _ := PlanWithArgs(parse(t, "ARG B=debian:12\nFROM ${B}\n"), -1, exists(), map[string]string{"B": "python:3.12-alpine"})
	if len(got) != 1 || !strings.Contains(got[0].Note, "ARG B") {
		t.Errorf("got %+v", got)
	}
}

func TestArgForms(t *testing.T) {
	v := argValues(parse(t, "ARG A=x\nARG E=\nARG U\nFROM scratch\n"), nil)
	for in, want := range map[string]string{
		"${A:-d}": "x", "${U:-d}": "d", "${E:-d}": "d", "${E-d}": "", "${U-d}": "d",
		"${A:+w}": "w", "${U:+w}": "", "${E:+w}": "", "${E+w}": "w", "${U+w}": "", "${A}": "x", "$A": "x",
		"${U}": "${U}", "${N:-d}": "d", "${N-d}": "d", "${N:+w}": "", "${N+w}": "", "${N}": "${N}",
	} {
		if got := v.expand(in); got != want {
			t.Errorf("expand(%q) = %q, want %q", in, got, want)
		}
	}
}

// A final image that is a variable that cannot be expanded, fed by a swapped builder, is said.
func TestUnexpandableFinalImageIsSaid(t *testing.T) {
	got, _ := Plan(parse(t, "ARG RUNTIME\nFROM golang:1.22-alpine AS build\nRUN go build -o /app .\nFROM ${RUNTIME}\nCOPY --from=build /app /app\n"), -1, exists("golang:1.22"))
	n := byBase(got, "${RUNTIME}")
	if n == nil || !strings.Contains(n.Note, "could not be expanded") {
		t.Errorf("got %+v", got)
	}
}
