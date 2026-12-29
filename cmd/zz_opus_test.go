package cmd

import (
	"strings"
	"testing"
)

// passes on both versions: the file variable of the image, with the secret mounted, is not looked up
func TestOpusFileVariableOfTheImageWithTheSecretMounted(t *testing.T) {
	h := pgWhole(t, myDB+"      POSTGRES_DB: example\n    secrets:\n      - db-password\nsecrets:\n  db-password:\n    file: db/password.txt\n", func(h *hubHarness) {
		h.write("db/password.txt", "x\n")
		h.dock.images["postgres:16"].Env = []string{"POSTGRES_PASSWORD_FILE=/run/secrets/db-password"}
	})
	out := h.stdout.String()
	if !strings.Contains(out, "It sets no password: POSTGRES_PASSWORD_FILE is /run/secrets/db-password, which") || strings.Contains(h.plan.Services[0].PostUp, "pwfile='/") {
		t.Errorf("%s", out)
	}
}
