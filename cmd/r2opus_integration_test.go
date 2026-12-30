//go:build integration

package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The facts of docker that the unit tests rely on.
func TestR2DockerFacts(t *testing.T) {
	for name, tc := range map[string]struct{ df, want string }{
		"platform default": {"ARG TARGETARCH=arm64\n" + r2Stages + "FROM rt-$TARGETARCH\n", "b"},
		"unset word":       {"ARG B\n" + r2Stages + "FROM ${B:-rt-arm64}\n", "b"},
		"unset suffix":     {"ARG V\n" + r2Stages + "FROM rt-arm64${V:+-$V}\n", "b"},
	} {
		dir := t.TempDir()
		for n, c := range map[string]string{"Dockerfile": tc.df, "a": "a", "b": "b"} {
			if err := os.WriteFile(filepath.Join(dir, n), []byte(c), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if out, err := exec.Command("docker", "build", "-t", "r2opus", dir).CombinedOutput(); err != nil {
			t.Errorf("%s: build: %v\n%s", name, err, out)
			continue
		}
		out, err := exec.Command("docker", "run", "--rm", "r2opus", "cat", "/app/who").CombinedOutput()
		t.Logf("%s: %q %v", name, out, err)
		if strings.TrimSpace(string(out)) != tc.want {
			t.Errorf("%s: docker gives %q, want %q", name, out, tc.want)
		}
	}
}
