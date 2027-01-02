package twin

import (
	"strings"
	"testing"
)

func byBase(ds []Decision, base string) *Decision {
	for i := range ds {
		if ds[i].Base == base {
			return &ds[i]
		}
	}
	return nil
}

// A final stage FROM alpine pinned by digest stays Alpine: the builder that feeds it must be kept,
// as for FROM alpine:3.19, and the pinned stage says that it has no twin.
func TestFinalAlpineByDigestKeepsTheBuilder(t *testing.T) {
	pinned := "alpine:3.19@sha256:" + strings.Repeat("a", 64)
	f := parse(t, "FROM golang:1.22-alpine AS build\nRUN go build -o /app .\nFROM "+pinned+"\nCOPY --from=build /app /app\n")
	got, err := Plan(f, -1, exists("golang:1.22"))
	if err != nil {
		t.Fatal(err)
	}
	b := byBase(got, "golang:1.22-alpine")
	if b == nil || b.Twin != "" {
		t.Errorf("the builder of a final alpine@sha256 stage was swapped to glibc: %+v", got)
	}
	p := byBase(got, pinned)
	if p == nil || p.Twin != "" || !strings.Contains(p.Note, "pinned by a digest") {
		t.Errorf("no note that the pinned image has no twin: %+v", got)
	}
}

// An image whose tag is Alpine and that is pinned by a digest is Alpine for the rule and has no twin.
func TestPinnedAlpineTagIsAlpine(t *testing.T) {
	ref := "python:3.12-alpine@sha256:" + strings.Repeat("b", 64)
	if !IsAlpine(ref) || IsAlpine("python:3.12-slim@sha256:"+strings.Repeat("b", 64)) {
		t.Error("IsAlpine does not read the repository and the tag of a pinned image")
	}
	if !IsAlpineOS("alpine@sha256:" + strings.Repeat("c", 64)) {
		t.Error("alpine@sha256 is not Alpine")
	}
	if _, ok := Candidates(ref); ok {
		t.Error("a pinned image got candidates")
	}
	f := parse(t, "FROM "+ref+"\nCMD [\"python\"]\n")
	got, _ := Plan(f, -1, exists("python:3.12"))
	if len(got) != 1 || got[0].Twin != "" || got[0].Note == "" {
		t.Errorf("got %+v", got)
	}
}

// A base image with a variable in its tag and alpine written in the FROM line is kept Alpine and said.
func TestVariableTagWithAlpineIsSaid(t *testing.T) {
	f := parse(t, "ARG PY=3.12\nFROM python:${PY}-alpine\nCMD [\"python\"]\n")
	got, err := Plan(f, -1, exists("python:3.12"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Note == "" || got[0].Twin != "" {
		t.Errorf("FROM python:${PY}-alpine is kept Alpine without a note: %+v", got)
	}
}

// A builder whose output goes into FROM scratch keeps its Alpine image: golang:1.22 has gcc, cgo is
// on, and a program that imports net would be linked against glibc and could not run in scratch.
func TestScratchFinalKeepsTheBuilder(t *testing.T) {
	f := parse(t, "FROM golang:1.22-alpine AS build\nRUN go build -o /app .\nFROM scratch\nCOPY --from=build /app /app\n")
	got, err := Plan(f, -1, exists("golang:1.22"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Twin != "" || !strings.Contains(got[0].Note, "FROM scratch") {
		t.Errorf("got %+v", got)
	}
}

// A COPY --from that names an Alpine image outside the file, into a swapped stage, is said.
func TestCopyFromExternalAlpineImageIsSaid(t *testing.T) {
	f := parse(t, "FROM python:3.12-alpine\nCOPY --from=busybox:1.36-alpine /bin/busybox /bin/b\nCOPY --from=nginx:1.25 /x /y\n")
	got, err := Plan(f, -1, exists("python:3.12"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Twin != "python:3.12" || got[1].Kind != "COPY --from" || got[1].Line != 2 || got[1].Twin != "" || got[1].Note == "" {
		t.Errorf("got %+v", got)
	}
}

// A FROM whose image is on a continuation line is followed by Rewrite.
func TestRewriteFollowsAContinuedFrom(t *testing.T) {
	src := "FROM \\\n  # a comment\n  --platform=linux/amd64 \\\n  python:3.12-alpine AS app\nCMD [\"x\"]\n"
	got, err := Rewrite(src, []Decision{{Line: 1, Base: "python:3.12-alpine", Twin: "python:3.12"}})
	if err != nil {
		t.Fatal(err)
	}
	want := "FROM \\\n  # a comment\n  --platform=linux/amd64 \\\n  python:3.12 AS app\nCMD [\"x\"]\n"
	if got != want {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
}
