package twin

import (
	"os/exec"
	"strings"
	"testing"
)

// A final stage FROM alpine pinned by digest stays Alpine: the builder that feeds it must be kept,
// as for FROM alpine:3.19 (the rule of Plan: "its output is linked against glibc and would not run
// there").
func TestReviewFinalAlpineByDigestKeepsTheBuilder(t *testing.T) {
	f := parse(t, "FROM golang:1.22-alpine AS build\nRUN go build -o /app .\nFROM alpine:3.19@sha256:"+strings.Repeat("a", 64)+"\nCOPY --from=build /app /app\n")
	got, err := Plan(f, -1, exists("golang:1.22"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Twin != "" {
		t.Errorf("the builder of a final alpine@sha256 stage was swapped to glibc: %+v", got)
	}
}

// A base image with a variable in its tag and alpine written in the FROM line is kept Alpine: that
// must be said (the project rule: nothing is dropped silently).
func TestReviewVariableTagWithAlpineIsSaid(t *testing.T) {
	f := parse(t, "ARG PY=3.12\nFROM python:${PY}-alpine\nCMD [\"python\"]\n")
	got, err := Plan(f, -1, exists("python:3.12"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Note == "" {
		t.Errorf("FROM python:${PY}-alpine is kept Alpine without a note: %+v", got)
	}
}

// The plan swaps golang:1.22-alpine to golang:1.22 for a builder whose output goes into FROM
// scratch (TestPlan "multi stage, scratch final"). golang:1.22 has gcc, so cgo is on and a program
// that imports net is linked against glibc: it cannot run in scratch. golang:1.22-alpine has no
// gcc and builds a static binary. Needs docker.
func TestReviewScratchFinalGetsAStaticBinaryFromTheTwin(t *testing.T) {
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("no docker")
	}
	f := parse(t, "FROM golang:1.22-alpine AS build\nRUN go build -o /app .\nFROM scratch\nCOPY --from=build /app /app\n")
	got, err := Plan(f, -1, exists("golang:1.22"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Twin == "" {
		t.Skipf("not swapped: %+v", got)
	}
	script := `set -e; mkdir -p /s && cd /s && printf 'package main\nimport ("fmt"; "net")\nfunc main() { fmt.Println(net.ParseIP("1.2.3.4")); _, _ = net.LookupHost("localhost") }\n' > m.go && go mod init m >/dev/null 2>&1 && go build -o app . && (ldd app 2>&1 || true)`
	for _, img := range []string{"golang:1.22-alpine", got[0].Twin} {
		out, err := exec.Command("docker", "run", "--rm", img, "sh", "-c", script).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", img, err, out)
		}
		t.Logf("%s: ldd says:\n%s", img, out)
		if strings.Contains(string(out), "libc.so") {
			t.Errorf("%s builds a binary linked against a libc; FROM scratch cannot run it:\n%s", img, out)
		}
	}
}
