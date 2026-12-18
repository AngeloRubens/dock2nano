package cmd

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

// Probe tests of the second review of the JVM swap. Each one fails on the
// branch under review when the defect it names is there.

func reviewOut(h *harness) string { return h.stdout.String() + h.stderr.String() }

// R2-1: an image without JAVA_HOME whose JVM is found in a directory of the PATH
// (/opt/jdk/bin): that directory is the JVM of the original and must be treated
// as JAVA_HOME. On the branch the WORKDIR /opt that holds it is copied and
// /opt/jdk/bin is put in front of the PATH of the base, so the derived image
// runs the musl java again.
func TestReviewJvmDirFoundInPathIsTreatedAsJavaHome(t *testing.T) {
	h, ff := camelHarness(t)
	c := h.dock.images[camelImage]
	c.Env = []string{"PATH=/opt/jdk/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", "JAVA_VERSION=jdk-21.0.13.1+2"}
	c.WorkingDir = "/opt"
	c.Entrypoint = []string{"java", "-jar", "/opt/app/app.jar"}
	files := ff.images[camelImage]
	for k := range files {
		if strings.HasPrefix(k, "/opt/") {
			delete(files, k)
		}
	}
	files["/opt/jdk/bin/java"] = muslELF("/lib/ld-musl-x86_64.so.1")
	files["/opt/jdk/release"] = "JAVA_VERSION=\"21.0.13\"\n"
	files["/opt/app/app.jar"] = "PK"
	df := builtDockerfile(h)
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelTag}) {
		return // the swap was refused: acceptable
	}
	if strings.Contains(*df, "/opt/jdk/bin:${PATH}") || strings.Contains(*df, " /opt /opt\n") {
		t.Errorf("the musl JVM of the original is copied and comes first in the PATH of the derived image:\n%s", *df)
	}
}

// R2-2: the program of the start is a program of the system of Alpine (tini,
// found in /sbin through the PATH) that the base does not have. The swap goes
// on and nothing says that the derived image starts with a program that may
// not be there.
func TestReviewSystemProgramOfTheStartIsSaid(t *testing.T) {
	h, ff := camelHarness(t)
	c := h.dock.images[camelImage]
	c.Entrypoint = []string{"tini", "--"}
	c.Cmd = []string{"java", "-jar", "/opt/camelbee/app/quarkus-run.jar"}
	ff.images[camelImage]["/sbin/tini"] = muslELF("/lib/ld-musl-x86_64.so.1")
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelTag}) {
		return // the swap was refused: acceptable
	}
	for _, l := range strings.Split(reviewOut(h), "\n") {
		if strings.Contains(l, "tini") && (strings.Contains(l, "base") || strings.Contains(l, "derived")) {
			return
		}
	}
	t.Errorf("the start program /sbin/tini is not copied and not said:\n%s", reviewOut(h))
}

// R2-3: a classpath wildcard under /usr/local (-cp "/usr/local/app/lib/*") is
// a START target; the jars are not copied on the branch.
func TestReviewClasspathWildcardUnderUsrLocalIsCopied(t *testing.T) {
	h, ff := camelHarness(t)
	c := h.dock.images[camelImage]
	c.Entrypoint = []string{"java", "-cp", "/usr/local/app/lib/*", "com.example.Main"}
	ff.images[camelImage]["/usr/local/app/lib/a.jar"] = "PK"
	df := builtDockerfile(h)
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelTag}) {
		return
	}
	if !strings.Contains(*df, " /usr/local/app/lib /usr/local/app/lib\n") && !strings.Contains(*df, " /usr/local/app /usr/local/app\n") {
		t.Errorf("the jars of -cp /usr/local/app/lib/* are not copied:\n%s", *df)
	}
}

// R2-4: a home that does not match the allow-list is dropped; the report must
// say it (nothing silently dropped).
func TestReviewDroppedHomeIsSaid(t *testing.T) {
	h, ff := camelHarness(t)
	ff.images[camelImage]["/etc/passwd"] = "root:x:0:0:root:/root:/bin/ash\ncamelbee:x:10001:65533::/srv/my home:/sbin/nologin\n"
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelTag}) {
		t.Fatalf("observed %v", got)
	}
	if !strings.Contains(reviewOut(h), "/srv/my home") {
		t.Errorf("the home /srv/my home of the user is left out and not said:\n%s", reviewOut(h))
	}
}

// R2-5: the private tag of the original could not be removed; it stays on the
// machine and nothing says it.
func TestReviewPrivateTagThatStaysIsSaid(t *testing.T) {
	h, _ := camelHarness(t)
	h.dock.rmiErr = errors.New("conflict: unable to remove repository reference")
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelTag}) {
		t.Fatalf("observed %v", got)
	}
	if !strings.Contains(reviewOut(h), camelSrc) {
		t.Errorf("the private tag %s stays and is not said:\n%s", camelSrc, reviewOut(h))
	}
}

// R2-7: the files are read from the image by its name, the copy is from its ID:
// when the tag moves between the inspect and the open, the musl scan and the
// existence of the paths are of another image. The image should be opened by ID.
func TestReviewImageIsOpenedByItsID(t *testing.T) {
	h, ff := camelHarness(t)
	ff.images[camelID] = ff.images[camelImage]
	h.mustRun(0, "convert")
	if len(ff.opened) == 0 || ff.opened[0] != camelID {
		t.Errorf("opened %v, want the image ID %s", ff.opened, camelID)
	}
}

// R2-8: an Alpine image whose java names the glibc loader (/lib64/ld-linux-x86-64.so.2)
// with no real glibc in the image (no /usr/glibc-compat: the name is the one of
// libc6-compat or gcompat, which put musl behind it). The image is kept and
// nothing is said.
func TestReviewGlibcLoaderNameOnAlpineWithoutGlibcIsNotSilent(t *testing.T) {
	h, ff := camelHarness(t)
	files := ff.images[camelImage]
	files["/opt/java/openjdk/bin/java"] = muslELF("/lib64/ld-linux-x86-64.so.2")
	files["/lib/ld-musl-x86_64.so.1"] = "musl"
	files["/lib64/ld-linux-x86-64.so.2"] = ""
	h.mustRun(0, "convert")
	if got := h.names(); reflect.DeepEqual(got, []string{camelTag}) {
		return // swapped: acceptable
	}
	for _, l := range strings.Split(reviewOut(h), "\n") {
		if strings.Contains(l, "JVM") && strings.Contains(l, "glibc") {
			return
		}
	}
	t.Errorf("an Alpine Java image is kept without a word:\n%s", reviewOut(h))
}
