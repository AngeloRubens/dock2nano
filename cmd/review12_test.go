package cmd

import (
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/docker"
)

// puma reads config/puma.rb of its working directory when no -C is given (Puma::Configuration
// config_files): the file is carried and not read in the same way, and its worker hooks do not run
// with -w 0, so the report must say so as it does for -C.
func TestReview12PumaDefaultConfigurationFileIsSaid(t *testing.T) {
	img := &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"puma", "-w", "2", "config.ru"}, WorkingDir: "/app"}
	argv := []string{"ruby", "/usr/local/bundle/bin/puma", "-w", "2", "config.ru"}
	files := map[string]string{"sysroot:app/config/puma.rb": "workers 2\non_worker_boot do\n  puts 'boot'\nend\n"}
	h := replacedHarnessWith(t, img, "/usr/local/bin/ruby", argv, 2, "/app", files)
	h.mustRun(0, "convert")
	out := h.stdout.String()
	if len(h.observed) != 2 || !strings.Contains(out, "on_worker_boot") {
		t.Errorf("config/puma.rb is read by puma without -C and the report says nothing of it (observations %d):\n%s", len(h.observed), out)
	}
}

// the first positional word is told in the report when it is not the subcommand of the row; a
// positional word is never told elsewhere ("an argument that is not an option"), because it may be
// a secret
func TestReview12SubcommandWordIsNotTold(t *testing.T) {
	img := &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"celery", "-A", "tasks", "tok-S3CRET-4711"}}
	argv := []string{"python3.12", "/usr/local/bin/celery", "-A", "tasks", "tok-S3CRET-4711"}
	h := replacedHarnessWith(t, img, "/usr/local/bin/python3.12", argv, 2, "", nil)
	h.mustRun(0, "convert")
	for _, line := range strings.Split(h.stdout.String(), "\n") {
		if strings.Contains(line, "not known:") && strings.Contains(line, "tok-S3CRET-4711") {
			t.Errorf("the positional word is told in the withheld note: %s", line)
		}
	}
}
