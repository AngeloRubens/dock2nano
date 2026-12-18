package cmd

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/docker"
)

// Probes of the fourth review. Each one states the behaviour the round 4 fixes claim, and is red when the claim is wrong.

// The original is named by its ID without the sha256: prefix (short or full): it has no name but the private tag,
// so removing the tag would delete it (docker image rm of the last tag of an image). removeTag only knows the
// form "sha256:..." and the digest.
func TestProbe4OriginalNamedByBareIDKeepsPrivateTag(t *testing.T) {
	for _, name := range []string{"abcdef012345", strings.TrimPrefix(camelID, "sha256:")} {
		t.Run(name[:12]+fmt.Sprint(len(name)), func(t *testing.T) {
			h, ff := camelHarness(t)
			h.write("compose.yaml", "services:\n  web:\n    image: "+name+"\n")
			h.dock.have[name] = true
			h.dock.images[name] = h.dock.images[camelImage]
			ff.images[name] = ff.images[camelImage]
			h.mustRun(0, "convert")
			if got := h.names(); !reflect.DeepEqual(got, []string{camelTag}) {
				t.Fatalf("observed %v\n%s", got, h.stderr)
			}
			if len(h.dock.rmi) != 0 {
				t.Errorf("the private tag of an original named by its ID %s is removed (rmi %v): the image has no other name\n%s", name, h.dock.rmi, h.stderr)
			}
		})
	}
}

// The inspect before the removal of the private tag fails (a daemon that times out): the warning says the name
// moved, which is not what happened, and the error is lost.
func TestProbe4InspectFailureBeforeTagRemovalIsSaid(t *testing.T) {
	h, _ := camelHarness(t)
	h.dock.onBuild = func(docker.BuildOptions) {
		h.dock.inspectErr = map[string]error{camelImage: errors.New("daemon timeout")}
	}
	h.mustRun(0, "convert")
	if !strings.Contains(h.stderr.String(), "daemon timeout") {
		t.Errorf("the failed inspect is not said:\n%s", h.stderr)
	}
}

// JAVA_HOME is itself a link (/opt/java -> /opt/jdk-21, a common layout): a path that leads to the real home
// (/jre -> /opt/jdk-21, or ENV JDK=/opt/jdk-21) is the JVM of the original and must not be copied.
func TestProbe4LinkedJavaHomeRealPlaceIsNotCopied(t *testing.T) {
	for name, extra := range map[string]struct {
		env   string
		links map[string]string
		path  string
	}{
		"link":   {"JRE=/jre", map[string]string{"/opt/java": "/opt/jdk-21", "/jre": "/opt/jdk-21"}, "/jre"},
		"direct": {"JDK=/opt/jdk-21", map[string]string{"/opt/java": "/opt/jdk-21"}, "/opt/jdk-21"},
	} {
		t.Run(name, func(t *testing.T) {
			h, ff := camelHarness(t)
			c := h.dock.images[camelImage]
			c.Env[0] = "PATH=/opt/java/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
			c.Env[1] = "JAVA_HOME=/opt/java"
			c.Env = append(c.Env, extra.env)
			files := ff.images[camelImage]
			delete(files, "/opt/java/openjdk/bin/java")
			delete(files, "/opt/java/openjdk/release")
			files["/opt/jdk-21/bin/java"] = muslELF("/lib/ld-musl-x86_64.so.1")
			files["/opt/jdk-21/release"] = "JAVA_VERSION=\"21.0.13\"\n"
			files["/opt/jdk-21/lib/server/libjvm.so"] = muslELF("/lib/ld-musl-x86_64.so.1")
			ff.links = extra.links
			df := builtDockerfile(h)
			h.mustRun(0, "convert")
			if strings.Contains(*df, " "+extra.path+" "+extra.path+"\n") {
				t.Errorf("%s, the real place of JAVA_HOME, is copied:\n%s\n%s", extra.path, *df, h.stderr)
			}
		})
	}
}

// A chain of more links than maxLinkHops that ends in JAVA_HOME: the target is not judged, the path is copied, and
// COPY (which follows up to 40 links) puts the musl JVM in the derived image.
func TestProbe4LongLinkChainToJavaHomeIsNotCopied(t *testing.T) {
	h, ff := camelHarness(t)
	c := h.dock.images[camelImage]
	c.Env = append(c.Env, "JRE=/l0")
	ff.links = map[string]string{}
	for i := 0; i < 10; i++ {
		ff.links[fmt.Sprintf("/l%d", i)] = fmt.Sprintf("/l%d", i+1)
	}
	ff.links["/l10"] = "/opt/java/openjdk"
	df := builtDockerfile(h)
	h.mustRun(0, "convert")
	if strings.Contains(*df, " /l0 /l0\n") {
		t.Errorf("the chain to JAVA_HOME is copied:\n%s\n%s", *df, h.stderr)
	}
}

// A cycle of links named by the environment: COPY of /a fails (too many levels of links), so the whole swap fails
// at the build, instead of leaving out /a with its reason.
func TestProbe4LinkCycleIsLeftOutNotCopied(t *testing.T) {
	h, ff := camelHarness(t)
	c := h.dock.images[camelImage]
	c.Env = append(c.Env, "X=/a")
	ff.links = map[string]string{"/a": "/b", "/b": "/a"}
	df := builtDockerfile(h)
	h.mustRun(0, "convert")
	if strings.Contains(*df, " /a /a\n") {
		t.Errorf("a cycle of links is copied (the build fails on it):\n%s\n%s", *df, h.stderr)
	}
}

// #!/usr/bin/env mytool with mytool in a copied directory that the PATH of the original names: the derived image
// has PATH=/opt/camelbee/bin:${PATH}, so env finds it. Only the base PATH is searched, so the swap is refused.
func TestProbe4EnvProgramInACopiedPathDirectory(t *testing.T) {
	h, ff := camelHarness(t)
	c := h.dock.images[camelImage]
	c.Env[0] = "PATH=/opt/camelbee/bin:/opt/java/openjdk/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
	c.Entrypoint = []string{"/opt/camelbee/run.sh"}
	c.Cmd = nil
	ff.images[camelImage]["/opt/camelbee/run.sh"] = "#!/usr/bin/env mytool\n"
	ff.images[camelImage]["/opt/camelbee/bin/mytool"] = "#!/bin/sh\nexec java -jar /opt/camelbee/app/quarkus-run.jar\n"
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelTag}) {
		t.Errorf("observed %v; mytool is copied and in the PATH of the derived image\n%s", got, h.stderr)
	}
}

// The start program is a link in /usr/bin to a copied script (ln -s /opt/camelbee/run.sh /usr/bin/start): the
// script is copied, the link is not, and the swap is refused because the base has no /usr/bin/start.
func TestProbe4StartLinkInUsrBinToCopiedScript(t *testing.T) {
	h, ff := camelHarness(t)
	c := h.dock.images[camelImage]
	c.Entrypoint = []string{"start"}
	c.Cmd = nil
	ff.links = map[string]string{"/usr/bin/start": "/opt/camelbee/run.sh"}
	ff.images[camelImage]["/opt/camelbee/run.sh"] = "#!/bin/sh\nexec java -jar /opt/camelbee/app/quarkus-run.jar\n"
	df := builtDockerfile(h)
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelTag}) || !strings.Contains(*df, "/usr/bin/start") {
		t.Errorf("observed %v; the start link to a copied script is not carried\n%s\n%s", got, *df, h.stderr)
	}
}

// A PATH entry holds a link of the name of the program that leads to a directory: it is not the program (the shell
// skips it), the next PATH entry has the real one. The lookup takes the link, so the real program is not copied.
func TestProbe4PathLookupSkipsALinkToADirectory(t *testing.T) {
	h, ff := camelHarness(t)
	c := h.dock.images[camelImage]
	c.Env[0] = "PATH=/opt/tools:/usr/local/bin:/usr/bin:/bin"
	c.Entrypoint = []string{"tool"}
	c.Cmd = []string{"-jar", "/opt/camelbee/app/quarkus-run.jar"}
	ff.links = map[string]string{"/opt/tools/tool": "/opt/tooldir"}
	ff.images[camelImage]["/opt/tools/other"] = "x"
	ff.images[camelImage]["/opt/tooldir/x"] = "y"
	ff.images[camelImage]["/usr/local/bin/tool"] = "#!/bin/sh\n"
	df := builtDockerfile(h)
	h.mustRun(0, "convert")
	if !strings.Contains(*df, " /usr/local/bin/tool /usr/local/bin/tool\n") {
		t.Errorf("the program found is not /usr/local/bin/tool:\n%s\n%s", *df, h.stderr)
	}
}

// Falsification attempt, expected green: a java that is a relative link (/usr/bin/java -> ../lib/jvm/j17/bin/java)
// with no JAVA_HOME gives the home /usr/lib/jvm/j17, a system directory: the swap goes on and the JVM is not copied.
func TestProbe4RelativeJavaLink(t *testing.T) {
	h, ff := camelHarness(t)
	c := h.dock.images[camelImage]
	c.Env = []string{"PATH=/usr/bin:/bin", "JAVA_VERSION=17.0.9", "LIB=/usr/lib/jvm/j17/lib"}
	files := ff.images[camelImage]
	delete(files, "/opt/java/openjdk/bin/java")
	files["/usr/lib/jvm/j17/bin/java"] = muslELF("/lib/ld-musl-x86_64.so.1")
	ff.links = map[string]string{"/usr/bin/java": "../lib/jvm/j17/bin/java"}
	h.dock.manifests = map[string]bool{"eclipse-temurin:17-jre": true}
	df := builtDockerfile(h)
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelTag}) || strings.Contains(*df, " /usr/lib") {
		t.Errorf("observed %v\n%s\n%s", got, *df, h.stderr)
	}
}
