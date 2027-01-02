package twin

import (
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/goldentest"
)

// Golden files of the plan of the stages of a Dockerfile: the decisions that Plan gives, what the file
// parser did not model, and the Dockerfile that Rewrite writes, for fixed Dockerfiles. They hold the
// notes about a builder that is kept because the final stage is FROM scratch or FROM
// gcr.io/distroless/static, and the comment lines (also inside a continued instruction).

var golden = goldentest.New()

func TestMain(m *testing.M) { golden.Main(m) }

func TestGoldenPlanOfTheStages(t *testing.T) {
	all := exists("golang:1.22", "node:20", "python:3.12")
	for _, c := range []struct{ name, text string }{
		{"final-scratch", "FROM golang:1.22-alpine AS build\nRUN go build -o /app .\nFROM scratch\nCOPY --from=build /app /app\n"},
		{"final-distroless-static", "FROM golang:1.22-alpine AS build\nRUN go build -o /app .\nFROM gcr.io/distroless/static:nonroot\nCOPY --from=build /app /app\n"},
		{"comment-lines", "# a comment before the first stage\nFROM golang:1.22-alpine AS build\n# a comment between instructions\nRUN go build \\\n# a comment inside a continued instruction\n  -o /app .\nFROM scratch\nCOPY --from=build /app /app\n"},
		{"from-continued-with-a-comment", "FROM \\\n# a comment inside the FROM\n  golang:1.22-alpine AS build\nRUN go build -o /app .\nFROM debian:12\nCOPY --from=build /app /app\n"},
		{"final-debian", "FROM golang:1.22-alpine AS build\nRUN go build -o /app .\nFROM debian:12\nCOPY --from=build /app /app\n"},
	} {
		f := parse(t, c.text)
		ds, err := Plan(f, -1, all)
		out := ""
		if err == nil {
			out, err = Rewrite(c.text, ds)
		}
		msg := "<none>"
		if err != nil {
			msg = err.Error()
		}
		golden.Check(t, "plan-"+c.name, goldentest.JSON(struct {
			Error     string
			Decisions []Decision
			Unknown   []string
			Rewritten string
		}{msg, ds, f.Unknown, out}))
	}
}
