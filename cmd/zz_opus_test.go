package cmd

import (
	"strings"
	"testing"
)

// The stage of a FROM with a variable that is not resolved is left out: the report must say it.
func TestOpusUnresolvedBaseStage(t *testing.T) {
	for name, df := range map[string]string{
		"platform": "FROM alpine AS base-amd64\nCOPY late /app/\nFROM base-$TARGETARCH\nCOPY other /other/\n",
		"nested":   "ARG A=rt\nARG B=$A\nFROM alpine AS rt\nCOPY late /app/\nFROM $B\nCOPY other /other/\n",
	} {
		out, sys := carryRun(t, "", df, map[string]string{"late": "x", "other": "y"},
			map[string]string{"/app": "/", "/app/late": "x", "/other": "/", "/other/other": "y"})
		if !inSysroot(sys, "other/other") {
			t.Fatalf("%s: the fixture carries nothing\n%s", name, out)
		}
		if !inSysroot(sys, "app/late") && !strings.Contains(out, "carry-copied line 2") && !strings.Contains(out, "TARGETARCH") && !strings.Contains(out, "$B") {
			t.Errorf("%s: the COPY of the base stage is neither carried nor reported\n%s", name, out)
		}
	}
}

// docs: a source that does not tell (a directory of another stage, an archive) is reported as not
// carried; the reason must not be that the image lacks it.
func TestOpusSourceThatDoesNotTell(t *testing.T) {
	for name, df := range map[string]string{
		"directory": "FROM alpine AS build\nFROM alpine\nCOPY --from=build /out /opt\n",
		"archive":   "FROM alpine\nADD out.tar.gz /opt/\n",
	} {
		out, sys := carryRun(t, "", df, map[string]string{"out.tar.gz": "x"}, map[string]string{"/opt": "/", "/opt/tool": "t"})
		if inSysroot(sys, "opt/tool") {
			continue
		}
		if strings.Contains(out, "it is not in the built image") {
			t.Errorf("%s: wrong reason\n%s", name, out)
		}
	}
}

// A volume with nocopy hides what the image has, as a bind mount does.
func TestOpusNocopyVolume(t *testing.T) {
	out, sys := carryRun(t, "    volumes: [\"data:/app:nocopy\"]\nvolumes:\n  data:\n", "FROM alpine\nCOPY late /app/\n", map[string]string{"late": "x"},
		map[string]string{"/app": "/", "/app/late": "x"})
	if inSysroot(sys, "app/late") {
		t.Errorf("a file that the volume hides is carried\n%s", out)
	}
}
