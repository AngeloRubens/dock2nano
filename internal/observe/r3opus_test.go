package observe

import (
	"fmt"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/trace"
)

// one temporary directory used again for each part: every file was in one part only
func TestR3OpusReusedDirectory(t *testing.T) {
	var known []string
	var rs []trace.Rename
	for i := 0; i < 200; i++ {
		known = append(known, fmt.Sprintf("/data/tmp/f%d", i))
		rs = append(rs, trace.Rename{From: "/data/tmp", To: fmt.Sprintf("/data/part%d", i)})
	}
	if out := movedByRenames(rs, known); len(out) > 1000 {
		t.Errorf("%d paths to ask docker for, 400 are there", len(out))
	}
}
