package cmd

import (
	"errors"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/docker"
)

const missingFileOut = `docker build --file /tmp/w/echo-server/Dockerfile --tag t --quiet -- /tmp/w/echo-server: exit status 1: Dockerfile:3
--------------------
   1 |     FROM scratch
   2 |
   3 | >>> COPY artifacts/build/release/linux/amd64/echo-server /bin/echo-server
--------------------
ERROR: failed to build: failed to solve: failed to compute cache key: failed to calculate checksum of ref abc::def: "/artifacts/build/release/linux/amd64/echo-server": not found`

const runFailOut = `docker build --file /d/Dockerfile --tag t --quiet -- /d: exit status 1: Dockerfile:7
--------------------
   6 |     WORKDIR /w
   7 | >>> RUN curl -L https://example.com/x.tar.gz | tar xz
--------------------
ERROR: failed to build: failed to solve: process "/bin/sh -c curl -L https://example.com/x.tar.gz | tar xz" did not complete successfully: exit code: 1`

func TestBuildHintMissingFile(t *testing.T) {
	h := buildHint(missingFileOut)
	for _, w := range []string{"/artifacts/build/release/linux/amd64/echo-server", "is not in the build context (it does not exist, or .dockerignore excludes it)", "make, goreleaser, npm build", "convert again", `a build argument used in the path is empty (a "--" or "//" in the path is a sign)`} {
		if !strings.Contains(h, w) {
			t.Errorf("hint %q lacks %q", h, w)
		}
	}
}

func TestBuildHintFailedRun(t *testing.T) {
	h := buildHint(runFailOut)
	if !strings.Contains(h, "an ARG without a default that is not given") {
		t.Errorf("hint %q", h)
	}
	if !strings.Contains(h, "run docker build without --quiet to see the output of the step, which is not shown here") {
		t.Errorf("hint %q", h)
	}
}

// the command of a RUN step can hold escaped double quotes (real output of the redlib build, run 45439008280)
const runFailEscapedQuotesOut = `ERROR: failed to build: failed to solve: process "/bin/sh -c curl -L \"https://example.com/redlib.tar.gz\" |     tar xz -C /usr/local/bin/" did not complete successfully: exit code: 1`

func TestBuildHintFailedRunWithEscapedQuotes(t *testing.T) {
	if h := buildHint(runFailEscapedQuotesOut); !strings.Contains(h, "run docker build without --quiet to see the output of the step, which is not shown here") {
		t.Errorf("hint %q", h)
	}
}

// A COPY --from that fails prints the same checksum line as a COPY from the
// context, so the hint must not blame the build context. On the old code the
// hint blames the context: "has no /app/x" and the "earlier stage" text fail.
const copyFromOut = `docker build --file /tmp/w/echo-server/Dockerfile --tag t --quiet -- /tmp/w/echo-server: exit status 1: Dockerfile:3
--------------------
   1 |     FROM scratch
   2 |
   3 | >>> COPY --from=builder /app/x /x
--------------------
ERROR: failed to build: failed to solve: failed to compute cache key: failed to calculate checksum of ref abc::def: "/app/x": not found`

func TestBuildHintCopyFrom(t *testing.T) {
	h := buildHint(copyFromOut)
	for _, w := range []string{"/app/x", "COPY --from", "has no /app/x", "check the path in that stage or image"} {
		if !strings.Contains(h, w) {
			t.Errorf("hint %q lacks %q", h, w)
		}
	}
	if strings.Contains(h, "build context") || strings.Contains(h, "goreleaser") {
		t.Errorf("hint %q blames the build context", h)
	}
}

// the older BuildKit form of the missing source line; on the old code no hint
// is returned, so the first assertion fails
const missingOldOut = `ERROR: failed to solve: failed to compute cache key: "/dist/app" not found: not found`

func TestBuildHintMissingFileOldForm(t *testing.T) {
	if h := buildHint(missingOldOut); !strings.Contains(h, `"/dist/app"`) || !strings.Contains(h, "is not in the build context") {
		t.Errorf("hint %q", h)
	}
}

// TestBuildHintOther and TestBuildErrorWithoutHintIsUnchanged are negative
// guards: they pass on the base by design (no hint existed there). The
// coordinator runs finer revert checks on the positive tests.
func TestBuildHintOther(t *testing.T) {
	for _, s := range []string{"", "ERROR: failed to solve: no such file", `sh: foo: not found`, `process "/bin/sh -c x" exited`} {
		if h := buildHint(s); h != "" {
			t.Errorf("%q: unexpected hint %q", s, h)
		}
	}
}

func TestBuildErrorKeepsDockerTextAndAddsHint(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    build: .\n")
	h.dock.buildErr = errors.New(missingFileOut)
	h.mustRun(1, "convert")
	out := h.stderr.String()
	i := strings.Index(out, `"/artifacts/build/release/linux/amd64/echo-server": not found`)
	j := strings.Index(out, "hint: the Dockerfile copies")
	if i < 0 || j < 0 || j < i || !strings.Contains(out, "service web: ") {
		t.Errorf("docker text must stay and the hint come after it:\n%s", out)
	}
}

func TestBuildErrorWithoutHintIsUnchanged(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    build: .\n")
	h.dock.buildErr = errors.New("no space")
	h.mustRun(1, "convert")
	if strings.Contains(h.stderr.String(), "hint:") {
		t.Errorf("stderr %q", h.stderr)
	}
}

const errTail = `ERROR: failed to build: failed to solve: failed to compute cache key: failed to calculate checksum of ref abc::def: "/app/x": not found`

func hintFor(instr string) string {
	return buildHint("Dockerfile:8\n--------------------\n" + instr + "\n--------------------\n" + errTail)
}

// docker marks every line of a multi-line instruction; --from on a
// continuation line must still give the --from hint (fails on old code).
func TestBuildHintCopyFromContinuationLine(t *testing.T) {
	h := hintFor("   7 | >>> COPY --chown=a:b \\\n   8 | >>>     --from=builder /app/x /x")
	if !strings.Contains(h, "COPY --from") || strings.Contains(h, "build context") {
		t.Errorf("hint %q", h)
	}
}

func TestRegressionGuardBuildHintCopyFromAfterOtherOption(t *testing.T) {
	h := hintFor("   3 | >>> COPY --chmod=755 --from=builder /a /a")
	if !strings.Contains(h, "COPY --from") || strings.Contains(h, "build context") {
		t.Errorf("hint %q", h)
	}
}

// a context line (not marked) with --from must not decide the hint
func TestRegressionGuardBuildHintCopyFromOnContextLineOnly(t *testing.T) {
	h := hintFor("   2 |     COPY --from=builder /a /a\n   3 | >>> COPY dist/app /app")
	if !strings.Contains(h, "build context") || strings.Contains(h, "COPY --from") {
		t.Errorf("hint %q", h)
	}
}

// ExitError shows only the last 1 KiB of stderr; the hint must still see the
// ">>>" line that the tail cuts (fails on old code: blames the context).
func TestBuildErrorHintReadsFullStderr(t *testing.T) {
	stderr := "Dockerfile:3\n   3 | >>> COPY --from=builder /app/x /x\n" + strings.Repeat("x\n", 1500) + errTail
	err := &docker.ExitError{Args: []string{"build"}, Code: 1, Stderr: stderr}
	if strings.Contains(err.Error(), ">>>") {
		t.Fatalf("test setup: the tail should cut the >>> line")
	}
	out := withBuildHint(err).Error()
	if !strings.Contains(out, "COPY --from") || strings.Contains(out, "build context") {
		t.Errorf("out %q", out)
	}
}

// banyandb: COPY --from=reporoot, a named build context that the tool does not
// pass to docker: docker takes it for an image and the pull fails. Only then is
// the named context said.
func TestBuildHintPullDenied(t *testing.T) {
	rows := []struct{ name, stderr, want string }{
		{"buildkit", "ERROR: failed to solve: reporoot: failed to resolve source metadata for docker.io/library/reporoot:latest: pull access denied, repository does not exist or may require authorization: server message: insufficient_scope: authorization failed", "reporoot"},
		{"older", "pull access denied for reporoot, repository does not exist or may require authorization", "reporoot"},
	}
	for _, r := range rows {
		err := &docker.ExitError{Args: []string{"build"}, Code: 1, Stderr: r.stderr}
		out := withBuildHint(err).Error()
		for _, w := range []string{"could not pull " + r.want + " as an image", "--build-context", "additional_contexts"} {
			if !strings.Contains(out, w) {
				t.Errorf("%s: no %q in %q", r.name, w, out)
			}
		}
	}
	// a name with a namespace or a registry is not a named context, and other failures say nothing of it
	for _, s := range []string{
		"failed to resolve source metadata for docker.io/kiegroup/workbench:7.74: pull access denied, repository does not exist",
		"pull access denied for kiegroup/workbench, repository does not exist",
		"failed to resolve source metadata for docker.io/library/alpine:3.1: not found",
	} {
		if h := buildHint(s); strings.Contains(h, "could not pull") {
			t.Errorf("%q: hint %q", s, h)
		}
	}
}

// a RUN step that ends with exit code 127 (a command that is not in the image)
const runFail127Out = `ERROR: failed to build: failed to solve: process "/bin/sh -c wget https://example.com/etcd.tar.gz" did not complete successfully: exit code: 127`

func TestBuildHintFailedRunCommandNotFound(t *testing.T) {
	rows := []struct{ name, text string }{
		{"exit code 127", runFail127Out},
		{"not found line", "0.173 /bin/sh: 1: wget: not found\n" + runFail127Out},
	}
	for _, r := range rows {
		name, h := r.name, buildHint(r.text)
		if !strings.Contains(h, "a command used by the RUN step is not in the image (exit 127)") {
			t.Errorf("%s: hint %q", name, h)
		}
		if strings.Contains(h, "an ARG without a default") {
			t.Errorf("%s: hint %q names an ARG as the cause", name, h)
		}
	}
}

func TestBuildHintFailedRunFileNotFound(t *testing.T) {
	h := buildHint("0.2 /bin/sh: 1: ./app: not found\n" + runFail127Out)
	if !strings.Contains(h, "the file ./app or its interpreter is missing (exit 127), for example a glibc binary on a musl image") {
		t.Errorf("hint %q", h)
	}
	if strings.Contains(h, "a command used by the RUN step") {
		t.Errorf("hint %q", h)
	}
}

func TestBuildHintFileNotFoundForms(t *testing.T) {
	for _, line := range []string{
		"0.2 /bin/sh: 1: ./app: not found\r\n",
		"0.2 /bin/sh: 1: ./app: not found   \n",
		"0.2 /bin/sh: ./app: No such file or directory\n",
	} {
		h := buildHint(line + runFail127Out)
		if !strings.Contains(h, "the file ./app or its interpreter is missing (exit 127)") {
			t.Errorf("%q: hint %q", line, h)
		}
	}
}

func TestBuildHintStrayNotFoundLines(t *testing.T) {
	// a line of a failed profile script before a failure with another exit code says nothing about it
	h := buildHint("0.1 /bin/sh: /etc/profile.d/x.sh: No such file or directory\n" + runFailOut)
	if strings.Contains(h, "is missing") || strings.Contains(h, "not in the image") || !strings.Contains(h, "an ARG without a default") {
		t.Errorf("hint %q", h)
	}
	// with exit code 127 the last line is the one of the failing command
	h = buildHint("0.1 /bin/sh: /etc/profile.d/x.sh: No such file or directory\n0.2 /bin/sh: 1: wget: not found\n" + runFail127Out)
	if !strings.Contains(h, "a command used by the RUN step is not in the image (exit 127)") {
		t.Errorf("hint %q", h)
	}
	h = buildHint("0.1 /bin/sh: 1: wget: not found\n0.2 /bin/sh: 1: ./app: not found\n" + runFail127Out)
	if !strings.Contains(h, "the file ./app or its interpreter is missing") {
		t.Errorf("hint %q", h)
	}
}

// FROM mybase, where mybase is the image: of another service of the project:
// the tool tags built images with its own name, so docker pulls mybase and is
// denied. That is not a named build context and must not be called one.
func TestBuildHintPullDeniedOfAServiceImage(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  base:\n    image: mybase\n    build: base\n  app:\n    build: app\n")
	h.write("base/Dockerfile", "FROM alpine\nEXPOSE 80\n")
	h.write("app/Dockerfile", "FROM mybase\nEXPOSE 81\n")
	h.dock.buildErr = &docker.ExitError{Args: []string{"build"}, Code: 1, Stderr: "ERROR: failed to solve: mybase: failed to resolve source metadata for docker.io/library/mybase:latest: pull access denied, repository does not exist or may require authorization"}
	h.run("convert")
	out := h.stderr.String()
	if strings.Contains(out, "named build context") {
		t.Fatalf("the image of a service is called a named build context: %q", out)
	}
	if !strings.Contains(out, "mybase is the image: of the service base") {
		t.Fatalf("the hint does not name the service: %q", out)
	}
}

// build.additional_contexts names the contexts: a pull of one of them is said to be that
func TestBuildHintPullDeniedOfAnAdditionalContext(t *testing.T) {
	for _, build := range []string{
		"build:\n      context: app\n      additional_contexts:\n        reporoot: ..\n",
		"build:\n      context: app\n      additional_contexts:\n        - reporoot=..\n",
	} {
		h := newHarness(t)
		h.write("compose.yaml", "services:\n  app:\n    "+build)
		h.write("app/Dockerfile", "FROM alpine\nCOPY --from=reporoot /x /x\nEXPOSE 81\n")
		h.dock.buildErr = &docker.ExitError{Args: []string{"build"}, Code: 1, Stderr: "ERROR: failed to solve: reporoot: failed to resolve source metadata for docker.io/library/reporoot:latest: pull access denied, repository does not exist or may require authorization"}
		h.run("convert")
		out := h.stderr.String()
		if !strings.Contains(out, "reporoot is a named build context of this service (build.additional_contexts)") {
			t.Errorf("%q: %q", build, out)
		}
	}
	// a name that is not one of them keeps the general hint
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  app:\n    build:\n      context: app\n      additional_contexts:\n        other: ..\n")
	h.write("app/Dockerfile", "FROM alpine\nEXPOSE 81\n")
	h.dock.buildErr = &docker.ExitError{Args: []string{"build"}, Code: 1, Stderr: "ERROR: failed to solve: reporoot: failed to resolve source metadata for docker.io/library/reporoot:latest: pull access denied, repository does not exist or may require authorization"}
	h.run("convert")
	if out := h.stderr.String(); strings.Contains(out, "reporoot is a named build context of this service") || !strings.Contains(out, "If reporoot is a named build context") {
		t.Errorf("out %q", out)
	}
}

// The three docker errors below are the last lines of convert.stderr of rows of the corpus run v3
// (docs/corpus-results-v3.md) that failed at the FROM of the Dockerfile and had no hint:
// dubbo-quickstart (run 48811556533), jboss-business-central (48811542412), payara-micro (48811572399).
func TestBuildHintFromErrorsOfTheCorpus(t *testing.T) {
	rows := []struct{ name, stderr, want string }{
		{"dubbo-quickstart", "ERROR: failed to build: failed to solve: openjdk:17-jdk-alpine: failed to resolve source metadata for docker.io/library/openjdk:17-jdk-alpine: docker.io/library/openjdk:17-jdk-alpine: not found", "the base image docker.io/library/openjdk:17-jdk-alpine was not found"},
		{"jboss-business-central", "ERROR: failed to build: failed to solve: kiegroup/business-central-workbench:7.74.1.Final: failed to resolve source metadata for docker.io/kiegroup/business-central-workbench:7.74.1.Final: pull access denied, repository does not exist or may require authorization: server message: insufficient_scope: authorization failed", "denied access to the base image docker.io/kiegroup/business-central-workbench:7.74.1.Final"},
		{"payara-micro", `ERROR: failed to build: failed to solve: failed to parse stage name "@docker.java.image@": invalid reference format`, `the FROM of the Dockerfile is "@docker.java.image@"`},
	}
	for _, r := range rows {
		err := &docker.ExitError{Args: []string{"build"}, Code: 1, Stderr: r.stderr}
		out := withBuildHint(err).Error()
		if !strings.Contains(out, "hint: ") || !strings.Contains(out, r.want) {
			t.Errorf("%s: no %q in %q", r.name, r.want, out)
		}
		if strings.Contains(out, "could not pull") {
			t.Errorf("%s: the hint of a named build context was given: %q", r.name, out)
		}
	}
}
