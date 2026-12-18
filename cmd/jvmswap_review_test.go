package cmd

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/docker"
)

// R6: the program of the entrypoint is a script under /usr/local/bin (a
// system directory for the rule): it is not copied, yet the swap is said to
// be done and the derived image is observed without it.
func TestReviewEntrypointProgramUnderUsrLocalIsNotLost(t *testing.T) {
	for _, ep := range []string{"/usr/local/bin/start.sh", "docker-entrypoint.sh"} {
		t.Run(ep, func(t *testing.T) {
			h, ff := camelHarness(t)
			c := h.dock.images[camelImage]
			c.Entrypoint = []string{ep}
			name := ep
			if !strings.HasPrefix(name, "/") {
				name = "/usr/local/bin/" + name
			}
			ff.images[camelImage][name] = "#!/bin/sh\nexec java -jar /opt/camelbee/app/quarkus-run.jar\n"
			var df string
			h.dock.onBuild = func(o docker.BuildOptions) {
				b, _ := os.ReadFile(o.Dockerfile)
				df = string(b)
			}
			h.mustRun(0, "convert")
			if reflect.DeepEqual(h.names(), []string{camelTag}) && !strings.Contains(df, " "+name+" "+name+"\n") {
				t.Errorf("the derived image is used and has no %s:\n%s", name, df)
			}
		})
	}
}

// R7: an Alpine image whose JVM is linked to glibc (a glibc shim, as the older
// AdoptOpenJDK alpine images) is swapped although its JVM is not musl.
func TestReviewGlibcJvmOnAlpineIsNotSwapped(t *testing.T) {
	h, ff := camelHarness(t)
	ff.images[camelImage]["/opt/java/openjdk/bin/java"] = muslELF("/usr/glibc-compat/lib/ld-linux-x86-64.so.2")
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelImage}) {
		t.Errorf("observed %v, the JVM of the image is glibc", got)
	}
}

// R8: the paths of the service in the compose file (command, working_dir) are
// not read: the jar that the command of the service runs is not copied.
func TestReviewPathsOfTheComposeServiceAreCopied(t *testing.T) {
	h, ff := camelHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: "+camelImage+"\n    command: [\"java\", \"-jar\", \"/srv/app.jar\"]\n")
	c := h.dock.images[camelImage]
	c.Entrypoint = nil
	c.Cmd = []string{"jshell"}
	ff.images[camelImage]["/srv/app.jar"] = "PK"
	var df string
	h.dock.onBuild = func(o docker.BuildOptions) {
		b, _ := os.ReadFile(o.Dockerfile)
		df = string(b)
	}
	h.mustRun(0, "convert")
	if reflect.DeepEqual(h.names(), []string{camelTag}) && !strings.Contains(df, " /srv/app.jar /srv/app.jar\n") {
		t.Errorf("the derived image is used and has no /srv/app.jar:\n%s", df)
	}
}
