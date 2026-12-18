package cmd

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/docker"
)

// Tests of round JVM 5 (the fourth review): each one is red when its fix is reverted, except the ones marked as guards.

const chainReason = "a cycle or a chain of more than 8 links"

// m1: JAVA_HOME is itself a link (/opt/java -> /opt/jdk-21, a common layout): a path that leads to the real home
// (/jre -> /opt/jdk-21, or ENV JDK=/opt/jdk-21) is the JVM of the original and must not be copied.
func TestJvm5LinkedJavaHomeRealPlaceIsNotCopied(t *testing.T) {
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
			if *df == "" {
				t.Errorf("the swap did not happen:\n%s", h.stderr)
			}
		})
	}
}

// m2: a chain of more links than maxLinkHops that ends in JAVA_HOME is not judged, so the path is left out with its
// reason (COPY follows up to 40 links and would put the musl JVM in the derived image).
func TestJvm5LongLinkChainToJavaHomeIsNotCopied(t *testing.T) {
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
	if !strings.Contains(h.stderr.String(), "/l0 (") || !strings.Contains(h.stderr.String(), chainReason) {
		t.Errorf("the reason is not said:\n%s", h.stderr)
	}
}

// m2: the same for a link in a directory of the path: the directory is a chain that is too long.
func TestJvm5LongLinkChainInADirectoryIsNotCopied(t *testing.T) {
	h, ff := camelHarness(t)
	c := h.dock.images[camelImage]
	c.Env = append(c.Env, "JRE=/d0/bin")
	ff.links = map[string]string{}
	for i := 0; i < 10; i++ {
		ff.links[fmt.Sprintf("/d%d", i)] = fmt.Sprintf("/d%d", i+1)
	}
	ff.links["/d10"] = "/opt/java/openjdk"
	df := builtDockerfile(h)
	h.mustRun(0, "convert")
	if strings.Contains(*df, " /d0/bin /d0/bin\n") {
		t.Errorf("a path through the chain to JAVA_HOME is copied:\n%s\n%s", *df, h.stderr)
	}
	if !strings.Contains(h.stderr.String(), chainReason) {
		t.Errorf("the reason is not said:\n%s", h.stderr)
	}
}

// m3: a cycle of links named by the environment: it is left out with its reason, the build does not fail on it.
func TestJvm5LinkCycleIsLeftOutNotCopied(t *testing.T) {
	h, ff := camelHarness(t)
	c := h.dock.images[camelImage]
	c.Env = append(c.Env, "X=/a")
	ff.links = map[string]string{"/a": "/b", "/b": "/a"}
	df := builtDockerfile(h)
	h.mustRun(0, "convert")
	if strings.Contains(*df, " /a /a\n") {
		t.Errorf("a cycle of links is copied (the build fails on it):\n%s\n%s", *df, h.stderr)
	}
	if !strings.Contains(h.stderr.String(), "/a ("+"it is "+chainReason) {
		t.Errorf("the reason is not said:\n%s", h.stderr)
	}
}

// m4: a link to a directory in a directory of the PATH is not the program (the shell skips it); the next entry has it.
func TestJvm5PathLookupSkipsALinkToADirectory(t *testing.T) {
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

// m4: a link to a regular file in a directory of the PATH is the program (guard).
func TestJvm5PathLookupTakesALinkToAFile(t *testing.T) {
	h, ff := camelHarness(t)
	c := h.dock.images[camelImage]
	c.Env[0] = "PATH=/opt/tools:/usr/local/bin:/usr/bin:/bin"
	c.Entrypoint = []string{"tool"}
	c.Cmd = []string{"-jar", "/opt/camelbee/app/quarkus-run.jar"}
	ff.links = map[string]string{"/opt/tools/tool": "/opt/camelbee/run.sh"}
	ff.images[camelImage]["/opt/tools/other"] = "x"
	ff.images[camelImage]["/opt/camelbee/run.sh"] = "#!/bin/sh\n"
	ff.images[camelImage]["/usr/local/bin/tool"] = "#!/bin/sh\n"
	df := builtDockerfile(h)
	h.mustRun(0, "convert")
	if !strings.Contains(*df, " /opt/tools /opt/tools\n") || strings.Contains(*df, " /usr/local/bin/tool ") {
		t.Errorf("the program found is not /opt/tools/tool:\n%s\n%s", *df, h.stderr)
	}
}

// m5: #!/usr/bin/env mytool with mytool in a copied directory that the PATH of the original names: the derived image
// has PATH=/opt/camelbee/bin:${PATH}, so env finds it.
func TestJvm5EnvProgramInACopiedPathDirectory(t *testing.T) {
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

// m5: the program is not in the copied directory of the original: it is still refused (guard).
func TestJvm5EnvProgramNotInTheCopiedPathDirectoryIsRefused(t *testing.T) {
	h, ff := camelHarness(t)
	c := h.dock.images[camelImage]
	c.Env[0] = "PATH=/opt/camelbee/bin:/opt/java/openjdk/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
	c.Entrypoint = []string{"/opt/camelbee/run.sh"}
	c.Cmd = nil
	ff.images[camelImage]["/opt/camelbee/run.sh"] = "#!/usr/bin/env mytool\n"
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelImage}) || !strings.Contains(h.stderr.String(), "no mytool in its PATH") {
		t.Errorf("observed %v\n%s", got, h.stderr)
	}
}

// m7: the start program is a link in /usr/bin to a copied script (ln -s /opt/camelbee/run.sh /usr/bin/start): the
// link is not copied, so it is made in the derived image, and the report says so.
func TestJvm5StartLinkInUsrBinToCopiedScript(t *testing.T) {
	h, ff := camelHarness(t)
	c := h.dock.images[camelImage]
	c.Entrypoint = []string{"start"}
	c.Cmd = nil
	ff.links = map[string]string{"/usr/bin/start": "/opt/camelbee/run.sh"}
	ff.images[camelImage]["/opt/camelbee/run.sh"] = "#!/bin/sh\nexec java -jar /opt/camelbee/app/quarkus-run.jar\n"
	df := builtDockerfile(h)
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelTag}) {
		t.Fatalf("observed %v; the start link to a copied script is not carried\n%s", got, h.stderr)
	}
	if !strings.Contains(*df, "RUN mkdir -p /usr/bin && ln -sfn /opt/camelbee/run.sh /usr/bin/start\n") {
		t.Errorf("the link is not made:\n%s", *df)
	}
	if !strings.Contains(h.stderr.String(), "the program /usr/bin/start of the start is a link in a directory of the system to /opt/camelbee/run.sh") {
		t.Errorf("the link is not said:\n%s", h.stderr)
	}
}

// m7: a start link in /usr/bin to a file that is not copied is not made in the derived image (guard; the fake gives the
// links of the original to the base too, so the swap goes on here).
func TestJvm5StartLinkToAFileThatIsNotCopiedIsNotMade(t *testing.T) {
	h, ff := camelHarness(t)
	c := h.dock.images[camelImage]
	c.Entrypoint = []string{"start"}
	c.Cmd = nil
	ff.links = map[string]string{"/usr/bin/start": "/usr/lib/start.sh"}
	ff.images[camelImage]["/usr/lib/start.sh"] = "#!/bin/sh\n"
	df := builtDockerfile(h)
	h.mustRun(0, "convert")
	if strings.Contains(*df, "ln -sfn") || strings.Contains(h.stderr.String(), "is a link in a directory of the system") {
		t.Errorf("a link to a file that is not copied is made:\n%s\n%s", *df, h.stderr)
	}
}

// m8: the original is named by its ID without the sha256: prefix (short or full): its only name is the private tag,
// so removing the tag would delete the image.
func TestJvm5OriginalNamedByBareIDKeepsPrivateTag(t *testing.T) {
	for _, name := range []string{"abcdef012345", strings.TrimPrefix(camelID, "sha256:")} {
		t.Run(fmt.Sprint(len(name)), func(t *testing.T) {
			h, ff := camelHarness(t)
			h.write("compose.yaml", "services:\n  web:\n    image: "+name+"\n")
			// an image that is named by its ID has no name but the private tag
			cfg := *h.dock.images[camelImage]
			cfg.RepoTags = []string{camelSrc}
			h.dock.have[name] = true
			h.dock.images[name] = &cfg
			h.dock.images[camelID] = &cfg
			ff.images[name] = ff.images[camelImage]
			h.mustRun(0, "convert")
			if got := h.names(); !reflect.DeepEqual(got, []string{camelTag}) {
				t.Fatalf("observed %v\n%s", got, h.stderr)
			}
			if len(h.dock.rmi) != 0 {
				t.Errorf("the private tag of an original named by its ID %s is removed (rmi %v): the image has no other name\n%s", name, h.dock.rmi, h.stderr)
			}
			if !strings.Contains(h.stderr.String(), "has no other name than the private tag") {
				t.Errorf("the tag that stays is not said:\n%s", h.stderr)
			}
		})
	}
}

// m8: another name of the image remains (the name of the compose file moved, but the image has a second tag): the
// private tag is removed.
func TestJvm5PrivateTagIsRemovedWhenAnotherNameRemains(t *testing.T) {
	h, _ := camelHarness(t)
	h.dock.onBuild = func(docker.BuildOptions) {
		h.dock.images[camelImage] = &docker.ImageConfig{ID: "sha256:" + strings.Repeat("9", 64)}
		h.dock.images[camelID] = &docker.ImageConfig{ID: camelID, RepoTags: []string{"other/name:1", camelSrc}}
	}
	h.mustRun(0, "convert")
	if !reflect.DeepEqual(h.dock.rmi, []string{camelSrc}) {
		t.Errorf("image rm calls %v, want only %s\n%s", h.dock.rmi, camelSrc, h.stderr)
	}
}

// m8: the private tag is removed while the helper container of the original still exists: removeTag runs before
// the reader of the original is closed (defers run last in, first out).
func TestJvm5RemoveTagRunsBeforeTheHelperContainerIsClosed(t *testing.T) {
	h, ff := camelHarness(t)
	ff.onClose = func(image string) { h.dock.calls = append(h.dock.calls, "close "+image) }
	h.mustRun(0, "convert")
	rm, closed := slices.Index(h.dock.calls, "rmi "+camelSrc), slices.Index(h.dock.calls, "close "+camelID)
	if rm < 0 || closed < 0 || rm > closed {
		t.Errorf("rmi at %d, close of the original at %d in %v", rm, closed, h.dock.calls)
	}
}

// n1: the inspect before the removal of the private tag fails (a daemon that times out): the error is said, not
// that the name moved.
func TestJvm5InspectFailureBeforeTagRemovalIsSaid(t *testing.T) {
	h, _ := camelHarness(t)
	h.dock.onBuild = func(docker.BuildOptions) {
		h.dock.inspectErr = map[string]error{camelID: errors.New("daemon timeout")}
	}
	h.mustRun(0, "convert")
	out := h.stderr.String()
	if !strings.Contains(out, "could not be inspected (daemon timeout)") || strings.Contains(out, "no longer names") || len(h.dock.rmi) != 0 {
		t.Errorf("rmi %v\n%s", h.dock.rmi, out)
	}
}

// n4: a link inside a copied directory whose target is not copied is said; one whose target is copied is not.
func TestJvm5LinksInsideCopiedPathsAreReported(t *testing.T) {
	h, ff := camelHarness(t)
	ff.links = map[string]string{}
	ff.links["/opt/camelbee/lib/libfoo.so"] = "/usr/lib/libfoo.so"
	ff.links["/opt/camelbee/lib/current"] = "main"
	ff.links["/opt/camelbee/lib/rel"] = "../../../usr/lib/librel.so"
	h.mustRun(0, "convert")
	out := h.stderr.String()
	for _, want := range []string{"links inside the copied paths whose target is not copied: ", "/opt/camelbee/lib/libfoo.so -> /usr/lib/libfoo.so", "/opt/camelbee/lib/rel -> /usr/lib/librel.so"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "lib/current ->") {
		t.Errorf("a link to a copied path is listed:\n%s", out)
	}
}

// n4: no link outside, no line (guard).
func TestJvm5NoLinksNoLine(t *testing.T) {
	h, _ := camelHarness(t)
	h.mustRun(0, "convert")
	if strings.Contains(h.stderr.String(), "links inside the copied paths") {
		t.Errorf("a line about links with no link:\n%s", h.stderr)
	}
}

// n5 (guard of the fake): links in links are resolved from the root down, in the same way at every run.
func TestJvm5FakeResolvesNestedLinks(t *testing.T) {
	ctx := context.Background()
	ff := &fakeFiles{images: map[string]map[string]string{"i": {"/data/real/x": "1", "/data/c/x": "2"}}, links: map[string]string{}}
	ff.links["/a"] = "/b"
	ff.links["/b"] = "/data"
	ff.links["/a/c"] = "never"
	want := map[string]string{"/a/real/x": "1", "/a/l/x": "1", "/a/c/x": "2"}
	ff.links["/data/l"] = "real"
	for i := 0; i < 20; i++ {
		r := &fakeReader{f: ff, files: ff.images["i"], image: "i"}
		for p, w := range want {
			if got, _, _ := r.ReadFile(ctx, p, 10); string(got) != w {
				t.Fatalf("run %d: %s read %q, want %q", i, p, got, w)
			}
		}
	}
	ff.links = map[string]string{}
	ff.links["/p"] = "/q"
	ff.links["/q"] = "/p"
	r := &fakeReader{f: ff, files: ff.images["i"], image: "i"}
	if _, found, _ := r.ReadFile(ctx, "/p/x", 10); found {
		t.Error("a cycle found a file")
	}
}
