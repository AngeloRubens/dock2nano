package cmd

import (
	"errors"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// Round JVM 3 of the review of the JVM swap: each test names the defect it
// would find (the probes of the second review, adopted, and the ones of the
// fixes).

func jvmOut(h *harness) string { return h.stdout.String() + h.stderr.String() }

// jdkInOpt makes the image a JVM in /opt/jdk found through the PATH only, with no JAVA_HOME.
func jdkInOpt(h *harness, ff *fakeFiles, workdir string) {
	c := h.dock.images[camelImage]
	c.Env = []string{"PATH=/opt/jdk/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", "JAVA_VERSION=jdk-21.0.13.1+2"}
	c.WorkingDir = workdir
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
}

// M1: no JAVA_HOME, the JVM is found in a directory of the PATH (/opt/jdk/bin) and WORKDIR /opt holds it:
// the JVM is the JAVA_HOME of the original, so /opt holds JAVA_HOME and the swap is refused, as with JAVA_HOME set.
// Before the fix the musl JVM was copied with /opt and put first in the PATH of the derived image.
func TestJvmDirFoundInPathIsTreatedAsJavaHome(t *testing.T) {
	h, ff := camelHarness(t)
	jdkInOpt(h, ff, "/opt")
	df := builtDockerfile(h)
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelImage}) {
		t.Errorf("observed %v, want the original: /opt holds the JVM\n%s\n%s", got, *df, jvmOut(h))
	}
	if strings.Contains(*df, "/opt/jdk/bin:${PATH}") || strings.Contains(*df, " /opt /opt\n") {
		t.Errorf("the musl JVM of the original is copied and comes first in the PATH of the derived image:\n%s", *df)
	}
	if !strings.Contains(h.stderr.String(), "holds JAVA_HOME") {
		t.Errorf("the refusal does not say why:\n%s", h.stderr)
	}
}

// M1: with WORKDIR /opt/app the swap is done, the JVM directory is not copied and its bin is not put in the PATH.
func TestJvmDirFoundInPathIsNotCopiedNorInThePath(t *testing.T) {
	h, ff := camelHarness(t)
	jdkInOpt(h, ff, "/opt/app")
	df := builtDockerfile(h)
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelTag}) {
		t.Fatalf("observed %v\n%s", got, jvmOut(h))
	}
	if strings.Contains(*df, "/opt/jdk") || strings.Contains(*df, "ENV PATH") {
		t.Errorf("the JVM of the original is in the derived image:\n%s", *df)
	}
	if !strings.Contains(*df, "COPY --from="+camelSrc+" --chown=10001:65533 /opt/app /opt/app\n") {
		t.Errorf("the application is not copied:\n%s", *df)
	}
	if !strings.Contains(h.stderr.String(), "left out, the base sets them: PATH, JAVA_VERSION") {
		t.Errorf("the PATH is not left out:\n%s", h.stderr)
	}
}

// M1: the release file and javac are read in the JVM home found through the PATH.
func TestJvmDirFoundInPathGivesTheVersionAndTheJdk(t *testing.T) {
	h, ff := camelHarness(t)
	jdkInOpt(h, ff, "/opt/app")
	h.dock.images[camelImage].Env = []string{"PATH=/opt/jdk/bin:/usr/bin:/bin"}
	ff.images[camelImage]["/opt/jdk/bin/javac"] = "x"
	h.dock.manifests = map[string]bool{"eclipse-temurin:21-jdk": true}
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelTag}) {
		t.Fatalf("observed %v\n%s", got, jvmOut(h))
	}
	if len(h.dock.builds) != 1 || !strings.Contains(jvmOut(h), "eclipse-temurin:21-jdk") {
		t.Errorf("the JDK of the home found through the PATH is not seen:\n%s", jvmOut(h))
	}
}

// M1: a java found through the PATH outside a bin directory has no home that can be told: refused.
func TestJvmJavaInPathOutsideABinDirectoryIsRefused(t *testing.T) {
	h, ff := camelHarness(t)
	jdkInOpt(h, ff, "/opt/app")
	h.dock.images[camelImage].Env = []string{"PATH=/opt/jdk:/usr/bin:/bin", "JAVA_VERSION=21"}
	ff.images[camelImage]["/opt/jdk/java"] = muslELF("/lib/ld-musl-x86_64.so.1")
	delete(ff.images[camelImage], "/opt/jdk/bin/java")
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelImage}) || !strings.Contains(h.stderr.String(), "is not in a bin directory of a JVM") {
		t.Errorf("observed %v\n%s", got, h.stderr)
	}
}

// M2: the start program is a program of the system that the base does not have (tini): the swap is refused, the program is named.
func TestJvmSystemProgramOfTheStartMissingInTheBaseRefusesTheSwap(t *testing.T) {
	h, ff := camelHarness(t)
	c := h.dock.images[camelImage]
	c.Entrypoint = []string{"tini", "--"}
	c.Cmd = []string{"java", "-jar", "/opt/camelbee/app/quarkus-run.jar"}
	ff.images[camelImage]["/sbin/tini"] = muslELF("/lib/ld-musl-x86_64.so.1")
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelImage}) || len(h.dock.builds) != 0 {
		t.Fatalf("observed %v, builds %v\n%s", got, h.dock.builds, jvmOut(h))
	}
	if !strings.Contains(h.stderr.String(), "the program tini of the start (/sbin/tini) is a program of the system of the original, and the base eclipse-temurin:21-jre does not have it") {
		t.Errorf("the program is not named:\n%s", h.stderr)
	}
}

// M2: the base has the program: the swap goes on.
func TestJvmSystemProgramOfTheStartInTheBaseIsFine(t *testing.T) {
	h, ff := camelHarness(t)
	c := h.dock.images[camelImage]
	c.Entrypoint = []string{"tini", "--"}
	c.Cmd = []string{"java", "-jar", "/opt/camelbee/app/quarkus-run.jar"}
	ff.images[camelImage]["/sbin/tini"] = muslELF("/lib/ld-musl-x86_64.so.1")
	ff.images["eclipse-temurin:21-jre"] = map[string]string{"/sbin/tini": "x"}
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelTag}) {
		t.Errorf("observed %v\n%s", got, jvmOut(h))
	}
}

// M2: a copied script whose interpreter the base does not have (#!/bin/ash): the swap is refused and says it.
func TestJvmShebangInterpreterMissingInTheBaseRefusesTheSwap(t *testing.T) {
	for _, tc := range []struct {
		interp string
		arg    string
		swap   bool
	}{{"/bin/ash", "-e", false}, {"/bin/sh", "-e", true}, {"/usr/bin/env", "sh", true}, {"/usr/bin/env", "-S sh -e", true}, {"/usr/bin/env", "-e", true}, {"/opt/camelbee/bin/shell", "-e", true}} {
		t.Run(tc.interp+" "+tc.arg, func(t *testing.T) {
			h, ff := camelHarness(t)
			h.dock.images[camelImage].Entrypoint = []string{"/opt/camelbee/run.sh"}
			ff.images[camelImage]["/opt/camelbee/run.sh"] = "#!" + tc.interp + " " + tc.arg + "\nexec java -jar /opt/camelbee/app/quarkus-run.jar\n"
			h.mustRun(0, "convert")
			got := h.names()
			if tc.swap {
				if !reflect.DeepEqual(got, []string{camelTag}) {
					t.Errorf("observed %v\n%s", got, h.stderr)
				}
				return
			}
			if !reflect.DeepEqual(got, []string{camelImage}) || !strings.Contains(h.stderr.String(), "the script /opt/camelbee/run.sh of the start names the interpreter "+tc.interp+", which the base eclipse-temurin:21-jre does not have") {
				t.Errorf("observed %v\n%s", got, h.stderr)
			}
		})
	}
}

// m1: a class path wildcard under /usr/local is copied.
func TestJvmClasspathWildcardUnderUsrLocalIsCopied(t *testing.T) {
	h, ff := camelHarness(t)
	c := h.dock.images[camelImage]
	c.Entrypoint = []string{"java", "-cp", "/usr/local/app/lib/*", "com.example.Main"}
	ff.images[camelImage]["/usr/local/app/lib/a.jar"] = "PK"
	df := builtDockerfile(h)
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelTag}) {
		t.Fatalf("observed %v\n%s", got, h.stderr)
	}
	if !strings.Contains(*df, " /usr/local/app/lib /usr/local/app/lib\n") {
		t.Errorf("the jars of -cp /usr/local/app/lib/* are not copied:\n%s", *df)
	}
}

// m2: an Alpine image whose java names the glibc loader and has no glibc is kept with a warning, never silent.
func TestJvmGlibcLoaderNameOnAlpineWithoutGlibcIsSaid(t *testing.T) {
	h, ff := camelHarness(t)
	files := ff.images[camelImage]
	files["/opt/java/openjdk/bin/java"] = muslELF("/lib64/ld-linux-x86-64.so.2")
	files["/lib/ld-musl-x86_64.so.1"] = "musl"
	files["/lib64/ld-linux-x86-64.so.2"] = ""
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelImage}) {
		t.Errorf("observed %v", got)
	}
	if !strings.Contains(h.stderr.String(), "whose java names the glibc loader /lib64/ld-linux-x86-64.so.2 and the image has no /usr/glibc-compat") {
		t.Errorf("an Alpine Java image is kept without a word:\n%s", jvmOut(h))
	}
}

// m2: with the glibc of Alpine (/usr/glibc-compat) the image is kept and nothing is said: it is a glibc JVM.
func TestJvmGlibcLoaderOnAlpineWithGlibcCompatIsSilent(t *testing.T) {
	h, ff := camelHarness(t)
	files := ff.images[camelImage]
	files["/opt/java/openjdk/bin/java"] = muslELF("/lib64/ld-linux-x86-64.so.2")
	files["/usr/glibc-compat/lib/ld-linux-x86-64.so.2"] = "x"
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelImage}) || strings.Contains(jvmOut(h), "glibc loader") {
		t.Errorf("observed %v\n%s", got, jvmOut(h))
	}
}

// m3: a home that cannot be written in a RUN line is said.
func TestJvmDroppedHomeIsSaid(t *testing.T) {
	h, ff := camelHarness(t)
	ff.images[camelImage]["/etc/passwd"] = "root:x:0:0:root:/root:/bin/ash\ncamelbee:x:10001:65533::/srv/my home:/sbin/nologin\n"
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelTag}) {
		t.Fatalf("observed %v", got)
	}
	if !strings.Contains(jvmOut(h), "the home /srv/my home of the original cannot be written in a RUN line, so the user is created without a home") {
		t.Errorf("the home /srv/my home of the user is left out and not said:\n%s", jvmOut(h))
	}
}

// m4: the private tag that could not be removed is said, with the command that removes it.
func TestJvmPrivateTagThatStaysIsSaid(t *testing.T) {
	h, _ := camelHarness(t)
	h.dock.rmiErr = errors.New("conflict: unable to remove repository reference")
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelTag}) {
		t.Fatalf("observed %v", got)
	}
	if !strings.Contains(h.stderr.String(), "the private tag "+camelSrc+", made to build the derived image, could not be removed (conflict: unable to remove repository reference); it stays on this machine, remove it with: docker image rm "+camelSrc) {
		t.Errorf("the private tag %s stays and is not said:\n%s", camelSrc, jvmOut(h))
	}
}

// n1: the files are read from the image by its ID, as they are copied from it by its ID.
func TestJvmImageIsOpenedByItsID(t *testing.T) {
	h, ff := camelHarness(t)
	h.mustRun(0, "convert")
	if len(ff.opened) == 0 || ff.opened[0] != camelID {
		t.Errorf("opened %v, want the image ID %s", ff.opened, camelID)
	}
}

// n3: one file and two files.
func TestJvmMuslFilesPlural(t *testing.T) {
	h, ff := camelHarness(t)
	ff.images[camelImage]["/opt/camelbee/bin/native2"] = muslELF("/lib/ld-musl-x86_64.so.1")
	h.mustRun(0, "convert")
	if !strings.Contains(h.stderr.String(), "2 copied files are linked to musl and will not load on glibc") {
		t.Errorf("stderr:\n%s", h.stderr)
	}
	h, _ = camelHarness(t)
	h.mustRun(0, "convert")
	if !strings.Contains(h.stderr.String(), "1 copied file is linked to musl and will not load on glibc") || strings.Contains(h.stderr.String(), "1 copied files") {
		t.Errorf("stderr:\n%s", h.stderr)
	}
}

// n4: what is not carried names the STOPSIGNAL and the LANG and LC_ALL that the derived image gains.
func TestJvmNotCarriedNamesStopsignalAndLocale(t *testing.T) {
	h, _ := camelHarness(t)
	h.mustRun(0, "convert")
	for _, want := range []string{"the STOPSIGNAL", "the LANG and LC_ALL of the base"} {
		if !strings.Contains(h.stderr.String(), want) {
			t.Errorf("missing %q in:\n%s", want, h.stderr)
		}
	}
}

// n5: a copied path that is a link is followed by COPY: its target is scanned for musl and the link is said.
func TestJvmCopiedPathThatIsALinkIsScanned(t *testing.T) {
	h, ff := camelHarness(t)
	h.dock.images[camelImage].WorkingDir = "/srv/app"
	ff.links = map[string]string{"/srv/app": "../data/app-1.0"}
	ff.images[camelImage]["/data/app-1.0/lib/x.so"] = muslELF("/lib/ld-musl-x86_64.so.1")
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelTag}) {
		t.Fatalf("observed %v\n%s", got, h.stderr)
	}
	out := h.stderr.String()
	for _, want := range []string{"copied paths that are links in the original: /srv/app -> /data/app-1.0;", "/data/app-1.0/lib/x.so (interpreter /lib/ld-musl-x86_64.so.1)"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	// a link to nothing is said too
	h, ff = camelHarness(t)
	h.dock.images[camelImage].WorkingDir = "/srv/app"
	ff.links = map[string]string{"/srv/app": "/gone"}
	h.mustRun(0, "convert")
	if !strings.Contains(h.stderr.String(), "/srv/app -> /gone (not in the image)") {
		t.Errorf("stderr:\n%s", h.stderr)
	}
}

var realJvmRunSuffix = jvmRunSuffix

// n6: the private tag has a part of the run: two runs with the same service and the same image do not share it. The
// derived tag has none: it is the name the compose file gets.
func TestJvmPrivateTagHasAPartOfTheRun(t *testing.T) {
	var srcs, derived []string
	for i := 0; i < 2; i++ {
		h, _ := camelHarness(t)
		jvmRunSuffix = realJvmRunSuffix
		h.mustRun(0, "convert")
		if len(h.dock.tagged) != 1 || len(h.dock.builds) != 1 {
			t.Fatalf("tagged %v, builds %v", h.dock.tagged, h.dock.builds)
		}
		srcs = append(srcs, strings.Fields(h.dock.tagged[0])[1])
		derived = append(derived, h.dock.builds[0].Tag)
	}
	if srcs[0] == srcs[1] {
		t.Errorf("two runs share the private tag %s", srcs[0])
	}
	re := regexp.MustCompile(`^dock2nano/jvm-src/web:abcdef012345-[0-9a-f]{8}$`)
	for _, s := range srcs {
		if !re.MatchString(s) {
			t.Errorf("private tag %q", s)
		}
	}
	if derived[0] != camelTag || derived[1] != camelTag {
		t.Errorf("the derived tags are %v, want %s for both", derived, camelTag)
	}
}
