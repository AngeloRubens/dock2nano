package twin

import (
	"strings"
	"testing"
)

// A builder that stays Alpine (it uses apk to install a compiler) and whose output, linked against
// musl, is copied into a stage that is swapped to glibc: the swapped stage gets files that need the
// musl loader, which the glibc image does not have. The swap must not happen, or a note must say it.
func TestRound2KeptAlpineBuilderIntoSwappedStage(t *testing.T) {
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
func TestRound2ScratchFinalThroughAnArg(t *testing.T) {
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
