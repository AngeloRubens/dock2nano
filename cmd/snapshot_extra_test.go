package cmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/goldentest"
	"github.com/AngeloRubens/dock2nano/internal/observe"
)

// Snapshots of the texts and options that the other snapshots do not reach: the flags of the
// observation, two services with their own sysroots, two services with environment, the twin of an image
// pinned by a digest, the links of a copied path of the JVM swap, and the warnings of the hub about a stop.

func TestSnapshotObservationFlagsAndKeepTrace(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: web:1\n  db:\n    image: db:1\n")
	h.haveAll("web:1", "db:1")
	h.env["DOCK2NANO_KEEP_TRACE"] = "/keep"
	h.snapshot(t, "flags-exercise-no-jdk-libs-keep-trace", 0, []string{"convert", "--exercise", "/health", "--exercise-host", "web=example.test", "--exercise-cmd", "db=true", "--no-jdk-libs", "--seconds", "7", "--force"}, nil)
}

// Two services whose observations have a sysroot of their own with a file that says whose it is: a
// swap of the two sysroots in the plan is a difference.
func TestSnapshotTwoServicesWithTheirOwnSysroots(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: web:1\n    depends_on: [db]\n  db:\n    image: db:1\n")
	h.haveAll("web:1", "db:1")
	h.app.Observe = func(ctx context.Context, o observe.Options) (*observe.Result, error) {
		h.observed = append(h.observed, o)
		sys := t.TempDir()
		if err := os.MkdirAll(filepath.Join(sys, "etc"), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(sys, "etc", "marker"), []byte("sysroot of "+o.Image), 0o644); err != nil {
			return nil, err
		}
		return &observe.Result{Sysroot: sys, Program: "/usr/bin/" + strings.Split(o.Image, ":")[0], Argv: []string{"/usr/bin/app"}}, nil
	}
	h.snapshot(t, "two-services-own-sysroots", 0, []string{"convert"}, nil)
}

func TestSnapshotTwoServicesWithEnvironment(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", goldentest.TwoServicesEnv)
	h.write("first.env", "KEY=from-first\nONLY_FIRST=1\nMODE=dev\n")
	h.write("second.env", "KEY=from-second\nONLY_SECOND=2\n")
	h.haveAll("web:1", "db:1")
	h.snapshot(t, "two-services-environment-and-two-env-files", 0, []string{"convert"}, nil)
}

func TestSnapshotTwinOfAnImagePinnedByADigest(t *testing.T) {
	h := newHarness(t)
	img := "redis:7-alpine@sha256:" + strings.Repeat("a", 64)
	h.write("compose.yaml", "services:\n  cache:\n    image: "+img+"\n")
	h.haveAll(img)
	h.snapshot(t, "libc-image-pinned-by-a-digest", 0, []string{"convert"}, nil)
}

func TestSnapshotJvmSwapCopiedPathThatIsALink(t *testing.T) {
	h, ff := camelHarness(t)
	h.dock.images[camelImage].WorkingDir = "/srv/app"
	ff.links = map[string]string{"/srv/app": "../data/app-1.0"}
	ff.images[camelImage]["/data/app-1.0/lib/x.so"] = muslELF("/lib/ld-musl-x86_64.so.1")
	h.snapshot(t, "jvm-other-copied-path-is-a-link", 0, []string{"convert"}, nil)
}

func TestSnapshotHubWarningsOfAStop(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(h *harness)
	}{
		{"dependency missing", func(h *harness) {
			h.startErr["d"] = errors.New("exited at once")
			stoppedWith(h, map[string]int{"b": 1})
		}},
		{"dependency running", func(h *harness) { stoppedWith(h, map[string]int{"b": 3}) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.app.Hub = &stubHub{}
			h.write("compose.yaml", "services:\n  backend:\n    image: b\n    depends_on: [db]\n  db:\n    image: d\n")
			h.haveAll("b", "d")
			h.dock.images["b"] = &docker.ImageConfig{Architecture: "amd64"}
			h.dock.images["d"] = &docker.ImageConfig{Architecture: "amd64"}
			tc.setup(h)
			h.snapshot(t, "hub-stop-"+slug(tc.name), 0, []string{"convert"}, nil)
		})
	}
}

// The uwsgi row of the hub keeps --harakiri and its value: the option is in the new command.
func TestSnapshotStartModeUwsgiKeepsHarakiri(t *testing.T) {
	argv := []string{"uwsgi", "--http", "0.0.0.0:8080", "--master", "--processes", "2", "--harakiri", "30", "--wsgi-file", "app.py"}
	h := replacedHarnessWith(t, &docker.ImageConfig{Architecture: "amd64", Cmd: argv}, "/usr/local/bin/uwsgi", argv, 3, "", nil)
	h.snapshot(t, "startmode-uwsgi-keeps-harakiri", 0, []string{"convert"}, h.hubSections)
}
