package cmd

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/docker"
)

// Tests of round JVM 4 (the third review): each one is red when its fix is reverted.

// A start program that is a link (ln -s /opt/app/run.sh /usr/local/bin/start) to a copied script: COPY follows
// the link and copies the script, whose interpreter (#!/bin/ash) the base does not have. ReadFile of a link gives
// no bytes, so the shebang is never read and the swap is said to be done.
func TestJvm4LinkedStartScriptShebangIsChecked(t *testing.T) {
	h, ff := camelHarness(t)
	c := h.dock.images[camelImage]
	c.Entrypoint = []string{"start"}
	c.Cmd = nil
	ff.images[camelImage]["/usr/local/bin/start"] = ""
	ff.links = map[string]string{"/usr/local/bin/start": "/opt/camelbee/run.sh"}
	ff.images[camelImage]["/opt/camelbee/run.sh"] = "#!/bin/ash\nexec java -jar /opt/camelbee/app/quarkus-run.jar\n"
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelImage}) || !strings.Contains(h.stderr.String(), "/bin/ash") {
		t.Errorf("observed %v; the script behind the link names /bin/ash, which the base does not have\n%s", got, h.stderr)
	}
}

// #!/usr/bin/env ash: the base has /usr/bin/env, not ash. Only env is checked, so the swap is said to be done.
func TestJvm4EnvShebangProgramMissingInTheBase(t *testing.T) {
	h, ff := camelHarness(t)
	h.dock.images[camelImage].Entrypoint = []string{"/opt/camelbee/run.sh"}
	ff.images[camelImage]["/opt/camelbee/run.sh"] = "#!/usr/bin/env ash\nexec java -jar /opt/camelbee/app/quarkus-run.jar\n"
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelImage}) || !strings.Contains(h.stderr.String(), "ash") {
		t.Errorf("observed %v; the script runs ash through env, the base has no ash\n%s", got, h.stderr)
	}
}

// A copied path that is a link to JAVA_HOME (ENV JRE=/jre, /jre -> /opt/java/openjdk): COPY follows it and puts
// the musl JVM of the original in the derived image. Excluded is applied to the path, not to its link target.
func TestJvm4LinkToJavaHomeIsNotCopied(t *testing.T) {
	h, ff := camelHarness(t)
	c := h.dock.images[camelImage]
	c.Env = append(c.Env, "JRE=/jre")
	ff.links = map[string]string{"/jre": "/opt/java/openjdk"}
	df := builtDockerfile(h)
	h.mustRun(0, "convert")
	if strings.Contains(*df, " /jre /jre\n") {
		t.Errorf("the link /jre to JAVA_HOME is copied, so the musl JVM is in the derived image:\n%s\n%s", *df, h.stderr)
	}
}

// A relative link target is resolved against the directory of the link as written (/srv/app), not against the
// directory it really lies in (/data/app, where /srv/app points): the scan says "not in the image" for a target
// that COPY copies, and its musl file is not listed.
func TestJvm4RelativeLinkUnderALinkedDirectory(t *testing.T) {
	h, ff := camelHarness(t)
	h.dock.images[camelImage].WorkingDir = "/srv/app/current"
	ff.links = map[string]string{"/srv/app": "/data/app", "/srv/app/current": "../releases/1"}
	ff.images[camelImage]["/data/releases/1/lib/x.so"] = muslELF("/lib/ld-musl-x86_64.so.1")
	h.mustRun(0, "convert")
	out := h.stderr.String()
	if strings.Contains(out, "(not in the image)") || !strings.Contains(out, "/data/releases/1/lib/x.so") {
		t.Errorf("the target of /srv/app/current is /data/releases/1:\n%s", out)
	}
}

// m4: a link to the root or to a system directory is not copied (COPY would walk the whole image).
func TestJvm4LinkToRootOrSystemDirIsNotCopied(t *testing.T) {
	for name, target := range map[string]string{"/rootlink": "/", "/syslink": "/usr/lib"} {
		t.Run(name, func(t *testing.T) {
			h, ff := camelHarness(t)
			c := h.dock.images[camelImage]
			c.Env = append(c.Env, "OTHER="+name)
			ff.links = map[string]string{name: target}
			df := builtDockerfile(h)
			h.mustRun(0, "convert")
			if got := h.names(); !reflect.DeepEqual(got, []string{camelTag}) {
				t.Fatalf("observed %v\n%s", got, h.stderr)
			}
			if strings.Contains(*df, " "+name+" ") || !strings.Contains(h.stderr.String(), name+" (it is a link to ") {
				t.Errorf("the link %s to %s is copied or not said:\n%s\n%s", name, target, *df, h.stderr)
			}
		})
	}
}

// m4: a start program found in a PATH directory that is a link into JAVA_HOME (/jre/bin, /jre to JAVA_HOME) is the JVM of the original.
func TestJvm4PathDirThroughALinkToJavaHomeIsNotCopied(t *testing.T) {
	h, ff := camelHarness(t)
	c := h.dock.images[camelImage]
	c.Env[0] = "PATH=/jre/bin:/usr/bin:/bin"
	c.Entrypoint = []string{"tool2"}
	c.Cmd = []string{"-jar", "/opt/camelbee/app/quarkus-run.jar"}
	ff.links = map[string]string{"/jre": "/opt/java/openjdk"}
	ff.images[camelImage]["/opt/java/openjdk/bin/tool2"] = "x"
	df := builtDockerfile(h)
	h.mustRun(0, "convert")
	if strings.Contains(*df, "/jre/bin/tool2") || !strings.Contains(h.stderr.String(), "is a link to /opt/java/openjdk") {
		t.Errorf("the program reached through /jre is copied or the refusal is not said:\n%s\n%s", *df, h.stderr)
	}
}

// n2: a java that is a link (/usr/bin/java to /opt/jdk/bin/java) is followed: /opt/jdk is the JVM home and is not copied.
func TestJvm4JavaThatIsALinkProtectsItsHome(t *testing.T) {
	h, ff := camelHarness(t)
	c := h.dock.images[camelImage]
	c.Env = []string{"PATH=/usr/bin:/bin", "JAVA_VERSION=jdk-21.0.13.1+2", "JDK=/opt/jdk"}
	files := ff.images[camelImage]
	delete(files, "/opt/java/openjdk/bin/java")
	files["/opt/jdk/bin/java"] = muslELF("/lib/ld-musl-x86_64.so.1")
	files["/opt/jdk/lib/libjvm.so"] = "x"
	ff.links = map[string]string{"/usr/bin/java": "/opt/jdk/bin/java"}
	df := builtDockerfile(h)
	h.mustRun(0, "convert")
	if strings.Contains(*df, " /opt/jdk ") || !strings.Contains(h.stderr.String(), "/opt/jdk (JAVA_HOME)") {
		t.Errorf("the home of the linked java is copied:\n%s\n%s", *df, h.stderr)
	}
}

// n2, n3: a start program under JAVA_HOME is not copied, also under /usr/local, and the refusal names the JVM, not the system.
func TestJvm4StartProgramInsideJavaHome(t *testing.T) {
	for _, home := range []string{"/usr/local/jdk", "/opt/java/openjdk"} {
		t.Run(home, func(t *testing.T) {
			h, ff := camelHarness(t)
			c := h.dock.images[camelImage]
			c.Env[0] = "PATH=" + home + "/bin:/usr/bin:/bin"
			c.Env[1] = "JAVA_HOME=" + home
			c.Entrypoint = []string{home + "/bin/run.sh"}
			files := ff.images[camelImage]
			delete(files, "/opt/java/openjdk/bin/java")
			delete(files, "/opt/java/openjdk/release")
			files[home+"/bin/java"] = muslELF("/lib/ld-musl-x86_64.so.1")
			files[home+"/release"] = "JAVA_VERSION=\"21.0.13\"\n"
			files[home+"/bin/run.sh"] = "#!/bin/sh\n"
			df := builtDockerfile(h)
			h.mustRun(0, "convert")
			want := "is a program of the JVM of the original (JAVA_HOME), and the base eclipse-temurin:21-jre does not have it"
			if got := h.names(); !reflect.DeepEqual(got, []string{camelImage}) || !strings.Contains(h.stderr.String(), want) || strings.Contains(*df, home+"/bin/run.sh") {
				t.Errorf("observed %v\n%s\n%s", got, *df, h.stderr)
			}
		})
	}
}

// n3: a directory of the name of the program in a PATH directory is not the program.
func TestJvm4PathLookupSkipsADirectory(t *testing.T) {
	h, ff := camelHarness(t)
	c := h.dock.images[camelImage]
	c.Entrypoint = []string{"tool"}
	c.Cmd = []string{"-jar", "/opt/camelbee/app/quarkus-run.jar"}
	ff.images[camelImage]["/opt/java/openjdk/bin/tool/x"] = "y"
	ff.images[camelImage]["/usr/local/bin/tool"] = "#!/bin/sh\n"
	df := builtDockerfile(h)
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelTag}) || !strings.Contains(*df, " /usr/local/bin/tool /usr/local/bin/tool\n") {
		t.Errorf("observed %v\n%s\n%s", got, *df, h.stderr)
	}
}

// m5: the base that cannot be opened or read (not an interruption) keeps the image and says it.
func TestJvm4BaseThatCannotBeReadKeepsTheImage(t *testing.T) {
	for name, mut := range map[string]func(ff *fakeFiles){
		"open": func(ff *fakeFiles) { ff.openErrs = map[string]error{"eclipse-temurin:21-jre": errors.New("boom")} },
		"read": func(ff *fakeFiles) { ff.baseReadErr = map[string]error{"/bin/sh": errors.New("boom")} },
	} {
		t.Run(name, func(t *testing.T) {
			h, ff := camelHarness(t)
			mut(ff)
			h.mustRun(0, "convert")
			if got := h.names(); !reflect.DeepEqual(got, []string{camelImage}) || !strings.Contains(h.stderr.String(), "looking for /bin/sh in the base eclipse-temurin:21-jre failed (boom)") {
				t.Errorf("observed %v\n%s", got, h.stderr)
			}
		})
	}
}

// m5: a helper container that could not be removed is said, with the command that removes it.
func TestJvm4HelperContainerThatStaysIsSaid(t *testing.T) {
	h, ff := camelHarness(t)
	ff.closeErr = errors.New("conflict: removal in progress")
	h.mustRun(0, "convert")
	out := h.stderr.String()
	for _, want := range []string{
		"the helper container made to read the files of image " + camelImage + " could not be removed (conflict: removal in progress); it stays on this machine, remove it with: docker rm -f helper-" + strings.ReplaceAll(camelID, ":", "_"),
		"the helper container made to read the files of image eclipse-temurin:21-jre could not be removed",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

// n3: when the name of the original moved during the run, its private tag is not removed (the image would be deleted).
func TestJvm4PrivateTagIsKeptWhenTheOriginalNameMoved(t *testing.T) {
	h, _ := camelHarness(t)
	h.dock.onBuild = func(docker.BuildOptions) {
		// the name moved to another image, and the original has no name but the private tag
		h.dock.images[camelImage] = &docker.ImageConfig{ID: "sha256:" + strings.Repeat("9", 64)}
		h.dock.images[camelID] = &docker.ImageConfig{ID: camelID, RepoTags: []string{camelSrc}}
	}
	h.mustRun(0, "convert")
	if len(h.dock.rmi) != 0 || !strings.Contains(h.stderr.String(), "the private tag "+camelSrc+", made to build the derived image, is not removed: the original image "+camelImage+" has no other name than the private tag") {
		t.Errorf("image rm calls %v\n%s", h.dock.rmi, h.stderr)
	}
}

// n3: when the name still names the original, exactly the private tag is removed, by its name.
func TestJvm4PrivateTagIsRemovedByName(t *testing.T) {
	h, _ := camelHarness(t)
	h.mustRun(0, "convert")
	if !reflect.DeepEqual(h.dock.rmi, []string{camelSrc}) {
		t.Errorf("image rm calls %v, want only %s", h.dock.rmi, camelSrc)
	}
}
