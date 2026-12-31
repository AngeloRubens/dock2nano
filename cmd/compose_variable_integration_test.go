//go:build integration

package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// COMPOSE_FILE makes docker compose take another file than the first default one, which is why
// the tool does not say that docker compose takes the same one when it is set
func TestIntegrationComposeFileVariable(t *testing.T) {
	for _, c := range []struct{ env, want string }{{"COMPOSE_FILE_NOT=x", "first"}, {"COMPOSE_FILE=docker-compose.yml", "second"}} {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte("services:\n  first:\n    image: a\n"), 0o644)
		os.WriteFile(filepath.Join(dir, "docker-compose.yml"), []byte("services:\n  second:\n    image: a\n"), 0o644)
		cmd := exec.Command("docker", "compose", "config", "--services")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), c.env)
		out, err := cmd.Output()
		if err != nil || !slices.Equal(strings.Fields(string(out)), []string{c.want}) {
			t.Errorf("%s: docker reads %q (%v), want %s", c.env, out, err, c.want)
		}
	}
}
