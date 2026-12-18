package cmd

import (
	"reflect"
	"strings"
	"testing"
)

// Probes of the third review of the JVM swap. Each one is red on the branch when the defect it names is there.

// A start program that is a link (ln -s /opt/app/run.sh /usr/local/bin/start) to a copied script: COPY follows
// the link and copies the script, whose interpreter (#!/bin/ash) the base does not have. ReadFile of a link gives
// no bytes, so the shebang is never read and the swap is said to be done.
func TestReviewJvm3LinkedStartScriptShebangIsChecked(t *testing.T) {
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
func TestReviewJvm3EnvShebangProgramMissingInTheBase(t *testing.T) {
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
func TestReviewJvm3LinkToJavaHomeIsNotCopied(t *testing.T) {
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
func TestReviewJvm3RelativeLinkUnderALinkedDirectory(t *testing.T) {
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
