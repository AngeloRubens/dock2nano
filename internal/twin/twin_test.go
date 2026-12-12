package twin

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/dockerfile"
)

func TestCandidates(t *testing.T) {
	for _, c := range []struct {
		ref  string
		want []string // nil: not Alpine, no twin to look for
	}{
		{"redis:7-alpine", []string{"redis:7", "redis:7-bookworm", "redis:7-slim", "redis:7-bookworm-slim"}},
		{"redis:7.2.4-alpine3.19", []string{"redis:7.2.4", "redis:7.2.4-bookworm", "redis:7.2.4-slim", "redis:7.2.4-bookworm-slim"}},
		{"nginx:alpine", []string{"nginx:latest", "nginx:bookworm", "nginx:slim", "nginx:bookworm-slim"}},
		{"nginx:alpine3.19", []string{"nginx:latest", "nginx:bookworm", "nginx:slim", "nginx:bookworm-slim"}},
		{"nginx:latest-alpine", []string{"nginx:latest", "nginx:latest-bookworm", "nginx:latest-slim", "nginx:latest-bookworm-slim"}},
		{"node:20.11.0-alpine", []string{"node:20.11.0", "node:20.11.0-bookworm", "node:20.11.0-slim", "node:20.11.0-bookworm-slim"}},
		{"python:3.12-slim-alpine", []string{"python:3.12-slim", "python:3.12-slim-bookworm"}},
		{"php:8.3-cli-alpine", []string{"php:8.3-cli", "php:8.3-cli-bookworm", "php:8.3-cli-slim", "php:8.3-cli-bookworm-slim"}},
		{"eclipse-temurin:21-jre-alpine", []string{"eclipse-temurin:21-jre", "eclipse-temurin:21-jre-bookworm", "eclipse-temurin:21-jre-slim", "eclipse-temurin:21-jre-bookworm-slim"}},
		{"golang:1.22-alpine3.20", []string{"golang:1.22", "golang:1.22-bookworm", "golang:1.22-slim", "golang:1.22-bookworm-slim"}},
		{"nginx:1.25-alpine-perl", []string{"nginx:1.25-perl", "nginx:1.25-perl-bookworm", "nginx:1.25-perl-slim", "nginx:1.25-perl-bookworm-slim"}},
		{"rabbitmq:3-management-alpine", []string{"rabbitmq:3-management", "rabbitmq:3-management-bookworm", "rabbitmq:3-management-slim", "rabbitmq:3-management-bookworm-slim"}},
		{"node:20-bookworm-alpine", []string{"node:20-bookworm", "node:20-bookworm-slim"}},
		{"docker.io/library/redis:7-alpine", []string{"docker.io/library/redis:7", "docker.io/library/redis:7-bookworm", "docker.io/library/redis:7-slim", "docker.io/library/redis:7-bookworm-slim"}},
		{"localhost:5000/team/app:2-alpine", []string{"localhost:5000/team/app:2", "localhost:5000/team/app:2-bookworm", "localhost:5000/team/app:2-slim", "localhost:5000/team/app:2-bookworm-slim"}},
		// no twin to look for
		{"alpine", nil},
		{"alpine:3.19", nil},
		{"alpine:latest", nil},
		{"library/alpine:edge", nil},
		{"nginx", nil},
		{"nginx:1.25", nil},
		{"redis:7-bookworm", nil},
		{"redis:7@sha256:abc", nil},
		{"redis:7-alpine@sha256:abc", nil},
		{"localhost:5000/redis", nil},
		{"myapp:alpinefoo", nil},
		{"myapp:1-alpinish", nil},
		{"", nil},
	} {
		got, ok := Candidates(c.ref)
		if ok != (c.want != nil) || !reflect.DeepEqual(got, c.want) {
			t.Errorf("Candidates(%q) = %q, %v; want %q", c.ref, got, ok, c.want)
		}
	}
}

func TestIsAlpineOS(t *testing.T) {
	for ref, want := range map[string]bool{"alpine": true, "alpine:3.19": true, "library/alpine:edge": true, "docker.io/library/alpine@sha256:abc": true, "alpine:3.19@sha256:abc": true, "redis:7-alpine@sha256:abc": false, "redis:7-alpine": false, "myalpine:3": false, "": false} {
		if got := IsAlpineOS(ref); got != want {
			t.Errorf("IsAlpineOS(%q) = %v, want %v", ref, got, want)
		}
	}
}

func TestAlpineIdiom(t *testing.T) {
	for _, c := range []struct {
		line string
		want bool
	}{
		{"apk add --no-cache curl", true},
		{"set -e && apk update && apk add git", true},
		{"/sbin/apk add curl", true},
		{"echo hi; apk add x", true},
		{"adduser -D app", true},
		{"addgroup -S app && adduser -S -G app app", true},
		{"adduser --system app", false},
		{"addgroup --system app", false},
		{"apt-get update && apt-get install -y curl", false},
		{"go build -o /app ./cmd/apkgen", false},
		{"pip install apkinfo", false},
		{"npm ci", false},
	} {
		if got := AlpineIdiom(c.line) != ""; got != c.want {
			t.Errorf("AlpineIdiom(%q) = %v, want %v", c.line, got, c.want)
		}
	}
}

// exists answers for the images of a set; the first candidate in it wins.
func exists(set ...string) Resolve {
	return func(cands []string) (string, error) {
		for _, c := range cands {
			for _, s := range set {
				if c == s {
					return c, nil
				}
			}
		}
		return "", nil
	}
}

func parse(t *testing.T, text string) *dockerfile.File {
	t.Helper()
	f, err := dockerfile.Parse(strings.NewReader(text))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

type want struct {
	base, twin, note string
}

func TestPlan(t *testing.T) {
	all := exists("golang:1.22", "node:20", "python:3.12", "redis:7", "eclipse-temurin:21-jre", "nginx:1.25-slim")
	for _, c := range []struct {
		name string
		file string
		have Resolve
		want []want
	}{
		{"single stage", "FROM python:3.12-alpine\nCOPY . /app\nCMD [\"python\", \"/app/x.py\"]\n", all,
			[]want{{"python:3.12-alpine", "python:3.12", ""}}},
		{"not alpine", "FROM python:3.12-slim\nRUN pip install flask\n", all, nil},
		{"bare alpine", "FROM alpine:3.19\nRUN apk add curl\n", all, nil},
		{"apk keeps", "FROM python:3.12-alpine\nRUN apk add --no-cache gcc musl-dev\n", all,
			[]want{{"python:3.12-alpine", "", "alpine stage kept: RUN uses apk"}}},
		{"apk in exec form", "FROM python:3.12-alpine\nRUN [\"apk\", \"add\", \"curl\"]\n", all,
			[]want{{"python:3.12-alpine", "", "alpine stage kept: RUN uses apk"}}},
		{"apk in heredoc", "FROM python:3.12-alpine\nRUN <<EOF\napk add curl\nEOF\n", all,
			[]want{{"python:3.12-alpine", "", "alpine stage kept: RUN uses apk"}}},
		{"adduser -D keeps", "FROM node:20-alpine\nRUN adduser -D app\n", all,
			[]want{{"node:20-alpine", "", "alpine stage kept: RUN uses adduser or addgroup with a busybox flag"}}},
		{"ash shell keeps", "FROM node:20-alpine\nSHELL [\"/bin/ash\", \"-c\"]\nRUN echo hi\n", all,
			[]want{{"node:20-alpine", "", "alpine stage kept: RUN uses the ash shell"}}},
		{"no twin", "FROM redis:6-alpine\n", all,
			[]want{{"redis:6-alpine", "", "alpine stage kept: no glibc twin of redis:6-alpine was found (tried redis:6, redis:6-bookworm, redis:6-slim, redis:6-bookworm-slim)"}}},
		{"later candidate", "FROM nginx:1.25-alpine\n", all,
			[]want{{"nginx:1.25-alpine", "nginx:1.25-slim", ""}}},
		{"multi stage, scratch final", "FROM golang:1.22-alpine AS build\nRUN go build -o /app .\nFROM scratch\nCOPY --from=build /app /app\n", all,
			[]want{{"golang:1.22-alpine", "", "alpine stage kept: the builder was kept because its output is copied into a stage FROM scratch, which has no libc to link against"}}},
		{"multi stage, debian final", "FROM golang:1.22-alpine AS build\nRUN go build -o /app .\nFROM debian:12\nCOPY --from=build /app /app\n", all,
			[]want{{"golang:1.22-alpine", "golang:1.22", ""}}},
		{"multi stage, both alpine", "FROM node:20-alpine AS build\nRUN npm ci\nFROM node:20-alpine\nCOPY --from=build /app /app\n", all,
			[]want{{"node:20-alpine", "node:20", ""}, {"node:20-alpine", "node:20", ""}}},
		{"builder swapped, final is alpine and stays", "FROM golang:1.22-alpine AS build\nRUN go build -o /app .\nFROM alpine:3.19\nCOPY --from=build /app /app\n", all,
			[]want{{"golang:1.22-alpine", "", "alpine stage kept: its output is copied into a stage that stays Alpine"}}},
		{"builder feeds a final that uses apk", "FROM golang:1.22-alpine AS build\nRUN go build -o /app .\nFROM node:20-alpine\nRUN apk add curl\nCOPY --from=build /app /app\n", all,
			[]want{{"golang:1.22-alpine", "", "alpine stage kept: its output is copied into a stage that stays Alpine"}, {"node:20-alpine", "", "alpine stage kept: RUN uses apk"}}},
		{"apk in a stage built on the swapped one", "FROM node:20-alpine AS base\nFROM base AS final\nRUN apk add curl\n", all,
			[]want{{"node:20-alpine", "", "alpine stage kept: RUN uses apk"}}},
		{"variable base", "ARG B=python:3.12-alpine\nFROM ${B}\n", all,
			[]want{{"${B}", "", "alpine stage kept: the base image ${B} is a variable, and its ARG B has Alpine in its default"}}},
		{"variable base without alpine in the ARG", "ARG B=python:3.12\nFROM $B\n", all, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := parse(t, c.file)
			got, err := Plan(f, -1, c.have)
			if err != nil {
				t.Fatal(err)
			}
			var w []want
			for _, d := range got {
				w = append(w, want{d.Base, d.Twin, d.Note})
			}
			if !reflect.DeepEqual(w, c.want) {
				t.Errorf("got  %+v\nwant %+v", w, c.want)
			}
		})
	}
}

func TestPlanLast(t *testing.T) {
	f := parse(t, "FROM golang:1.22-alpine AS build\nFROM node:20-alpine AS other\n")
	got, err := Plan(f, 0, exists("golang:1.22", "node:20"))
	if err != nil || len(got) != 1 || got[0].Base != "golang:1.22-alpine" {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestPlanResolveError(t *testing.T) {
	f := parse(t, "FROM node:20-alpine\n")
	_, err := Plan(f, -1, func([]string) (string, error) { return "", errors.New("offline") })
	if err == nil || err.Error() != "offline" {
		t.Errorf("err = %v", err)
	}
}

func TestRewrite(t *testing.T) {
	src := "# syntax=docker/dockerfile:1\nFROM --platform=linux/amd64 golang:1.22-alpine AS build\nRUN go build\r\nFROM \"node:20-alpine\"\nCMD [\"x\"]\n"
	ds := []Decision{
		{Line: 2, Base: "golang:1.22-alpine", Twin: "golang:1.22"},
		{Line: 4, Base: "node:20-alpine", Twin: "node:20"},
	}
	got, err := Rewrite(src, ds)
	if err != nil {
		t.Fatal(err)
	}
	want := "# syntax=docker/dockerfile:1\nFROM --platform=linux/amd64 golang:1.22 AS build\nRUN go build\r\nFROM node:20\nCMD [\"x\"]\n"
	if got != want {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
	// a decision without a twin changes nothing
	if got, err := Rewrite(src, []Decision{{Line: 2, Base: "golang:1.22-alpine"}}); err != nil || got != src {
		t.Errorf("kept stage rewritten: %q, %v", got, err)
	}
	// a line that is not the FROM of the decision is an error
	if _, err := Rewrite(src, []Decision{{Line: 3, Base: "x", Twin: "y"}}); err == nil {
		t.Error("a RUN line was rewritten")
	}
	if _, err := Rewrite(src, []Decision{{Line: 99, Base: "x", Twin: "y"}}); err == nil {
		t.Error("a line past the end was rewritten")
	}
}
