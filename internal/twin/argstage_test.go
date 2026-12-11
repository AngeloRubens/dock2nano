package twin

import (
	"strings"
	"testing"
)

// grafana/grafana at e09ef249 (corpus run 48811587334, row grafana): the alias
// stages are Alpine, and the stages that run apk start FROM ${ARG} whose
// default is the alias.
const grafanaShape = `ARG GO_IMAGE=go-builder-base
ARG JS_IMAGE=js-builder-base
FROM golang:1.27.4-alpine AS go-builder-base
FROM node:26.13.0-alpine3.24 AS js-builder-base
FROM ${JS_IMAGE} AS js-builder
RUN apk add --no-cache bash make build-base python3
FROM ${GO_IMAGE} AS go-builder
RUN apk add --no-cache make build-base
`

func TestApkInStageThatInheritsThroughAnArg(t *testing.T) {
	got, err := Plan(parse(t, grafanaShape), -1, exists("golang:1.27.4", "node:26.13.0"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
	for _, d := range got {
		if d.Twin != "" || d.Note != "alpine stage kept: RUN uses apk" {
			t.Errorf("%s: %+v", d.Base, d)
		}
	}
}

func TestInheritanceThroughAnArgWithoutApkSwaps(t *testing.T) {
	text := "ARG B=base\nFROM node:20-alpine AS base\nFROM ${B} AS app\nRUN npm ci\n"
	got, _ := Plan(parse(t, text), -1, exists("node:20"))
	if len(got) != 1 || got[0].Twin != "node:20" {
		t.Errorf("got %+v", got)
	}
}

func TestInheritanceThroughABuildArgument(t *testing.T) {
	text := "ARG B\nFROM node:20-alpine AS base\nFROM ${B} AS app\nRUN apk add curl\n"
	got, _ := PlanWithArgs(parse(t, text), -1, exists("node:20"), map[string]string{"B": "base"})
	if len(got) != 1 || got[0].Twin != "" || !strings.Contains(got[0].Note, "RUN uses apk") {
		t.Errorf("got %+v", got)
	}
}

func TestInheritanceThroughAnArgAndAnAlias(t *testing.T) {
	text := "ARG B=base\nFROM node:20-alpine AS base\nFROM ${B} AS mid\nFROM mid AS app\nRUN apk add curl\n"
	got, _ := Plan(parse(t, text), -1, exists("node:20"))
	if len(got) != 1 || got[0].Twin != "" {
		t.Errorf("got %+v", got)
	}
}

// A FROM whose variable cannot be expanded may be an alias: the alias stage that
// no COPY --from uses is kept, and the reason is said.
func TestUnresolvedFromKeepsAliasStage(t *testing.T) {
	text := "ARG B\nFROM node:20-alpine AS base\nFROM ${B} AS app\nRUN apk add curl\n"
	got, _ := Plan(parse(t, text), -1, exists("node:20"))
	if len(got) != 1 || got[0].Twin != "" || !strings.Contains(got[0].Note, "cannot be expanded") || !strings.Contains(got[0].Note, "stage base") {
		t.Errorf("got %+v", got)
	}
}

func TestUnresolvedFromLeavesBuilderSwapped(t *testing.T) {
	text := "ARG R\nFROM golang:1.22-alpine AS build\nFROM ${R}\nCOPY --from=build /app /app\n"
	got, _ := Plan(parse(t, text), -1, exists("golang:1.22"))
	if b := byBase(got, "golang:1.22-alpine"); b == nil || b.Twin == "" {
		t.Errorf("got %+v", got)
	}
}
