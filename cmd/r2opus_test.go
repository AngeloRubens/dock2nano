package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/carry"
	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/dockerfile"
)

func r2Chain(t *testing.T, df string) (bases []string, unknown bool) {
	t.Helper()
	f, err := dockerfile.Parse(strings.NewReader(df))
	if err != nil {
		t.Fatal(err)
	}
	chain, u := stageChain(prebuildInput{File: f}, &docker.ImageConfig{OS: "linux", Architecture: "amd64"})
	for _, s := range chain {
		bases = append(bases, s.Name)
	}
	return bases, u != nil
}

// What docker does with each of these is in r2opus_integration_test.go.
const r2Stages = "FROM busybox AS rt-amd64\nCOPY a /app/who\nFROM busybox AS rt-arm64\nCOPY b /app/who\n"

func TestR2PlatformDefault(t *testing.T) {
	got, unknown := r2Chain(t, "ARG TARGETARCH=arm64\n"+r2Stages+"FROM rt-$TARGETARCH\n")
	if unknown || got[0] != "rt-arm64" {
		t.Errorf("chain %q unknown %v", got, unknown)
	}
}

func TestR2UnsetArgWithDefaultWord(t *testing.T) {
	got, unknown := r2Chain(t, "ARG B\n"+r2Stages+"FROM ${B:-rt-arm64}\n")
	if unknown || got[0] != "rt-arm64" {
		t.Errorf("chain %q unknown %v", got, unknown)
	}
}

func TestR2UnsetArgSuffix(t *testing.T) {
	got, unknown := r2Chain(t, "ARG V\n"+r2Stages+"FROM rt-arm64${V:+-$V}\n")
	if unknown || got[0] != "rt-arm64" {
		t.Errorf("chain %q unknown %v", got, unknown)
	}
}

func TestR2AddGitReason(t *testing.T) {
	for _, df := range []string{
		"FROM alpine\nADD https://github.com/x/tool.git /opt/\n",
		"FROM alpine\nADD --unpack=true https://example.com/tool.tar.gz /opt/\n",
	} {
		out, _ := carryRun(t, "", df, nil, map[string]string{"/opt": "/", "/opt/tool": "t"})
		if strings.Contains(out, "it is not in the built image") {
			t.Errorf("%q: wrong reason\n%s", df, out)
		}
	}
}

func TestR2DotSlashLink(t *testing.T) {
	sys := t.TempDir()
	img := r2Links{carryReader{carryFiles{files: map[string]string{"/a": "/", "/a/f": "x", "/a/l": "->./f"}}}}
	res, err := (&carry.Carrier{Source: img, Sysroot: sys}).Dest(t.Context(), "/a", nil)
	if err != nil {
		t.Fatal(err)
	}
	if to, err := os.Readlink(filepath.Join(sys, "a/l")); err != nil || to != "./f" {
		t.Errorf("link %q %v why %q", to, err, res.Why)
	}
}
