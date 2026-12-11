package twin

import (
	"strings"
	"testing"
)

// docker expands a variable that no ARG declares as unset, so ${B:-base} is the stage base and the
// apk of app runs on it: the stage is kept because of apk, not for a variable that cannot be expanded.
func TestReview13UndeclaredDefaultNamesAStage(t *testing.T) {
	text := "FROM node:20-alpine AS base\nFROM ${B:-base} AS app\nRUN apk add curl\nFROM base AS other\nCOPY --from=base /a /b\n"
	got, _ := Plan(parse(t, text), -1, exists("node:20"))
	if len(got) != 1 || got[0].Twin != "" || !strings.Contains(got[0].Note, "RUN uses apk") {
		t.Errorf("got %+v", got)
	}
}
