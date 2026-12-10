package twin

import (
	"strings"
	"testing"
)

// builderKeptOrSaid fails when the golang builder is swapped to glibc and no decision says
// anything about the final stage, whose image has no libc (scratch).
func builderKeptOrSaid(t *testing.T, text string) {
	t.Helper()
	got, err := Plan(parse(t, text), -1, exists("golang:1.22"))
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
		t.Errorf("the builder is swapped to glibc and its output goes into a scratch final stage, nothing said: %+v", got)
	}
}

// FROM ${RUNTIME:-scratch}: BuildKit expands the default form in FROM, the final stage is scratch.
func TestReview3ScratchThroughTheDefaultForm(t *testing.T) {
	builderKeptOrSaid(t, "ARG RUNTIME\nFROM golang:1.22-alpine AS build\nRUN go build -o /app .\nFROM ${RUNTIME:-scratch}\nCOPY --from=build /app /app\n")
}

// Two ARG lines of one name before the first FROM: the later one is the value of the FROM.
func TestReview3LaterArgBeforeFromWins(t *testing.T) {
	builderKeptOrSaid(t, "ARG RUNTIME=debian:12\nARG RUNTIME=scratch\nFROM golang:1.22-alpine AS build\nRUN go build -o /app .\nFROM ${RUNTIME}\nCOPY --from=build /app /app\n")
}
