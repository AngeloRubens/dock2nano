//go:build integration

package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// what the real docker compose does; only logged
func TestIntegrationReviewDocker(t *testing.T) {
	for _, env := range []string{"X=1", "COMPOSE_FILE=", "COMPOSE_FILE=docker-compose.yml"} {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte("services:\n  first:\n    image: a\n"), 0o644)
		os.WriteFile(filepath.Join(dir, "docker-compose.yml"), []byte("services:\n  second:\n    image: a\n"), 0o644)
		c := exec.Command("docker", "compose", "config", "--services")
		c.Dir = dir
		c.Env = append(os.Environ(), env)
		out, err := c.CombinedOutput()
		t.Logf("REVIEW %s: %q %v", env, out, err)
	}
}
