package cmd

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/AngeloRubens/dock2nano/internal/compose"
	"github.com/AngeloRubens/dock2nano/internal/docker"
)

// missingSource matches the line docker prints when a COPY or ADD source is
// not in the build context: the checksum or cache key step names the path
// and says it was not found.
var missingSource = regexp.MustCompile(`(?:failed to calculate checksum|failed to compute cache key)[^\n]*"([^"\n]+)": not found`)

// missingSourceOld matches the older BuildKit form of the same line, where the
// quoted path is followed by "not found: not found".
var missingSourceOld = regexp.MustCompile(`failed to compute cache key: "([^"\n]+)" not found: not found`)

// markedLine matches a line that docker marks as part of the failing
// instruction: an optional "NN |" and then ">>> ". Every line of a
// multi-line instruction is marked.
var markedLine = regexp.MustCompile(`^\s*(?:\d+\s*\|\s*)?>>>\s?(.*)$`)

// copyFrom matches the failing instruction, joined on one line, when it is a
// COPY that takes its files from a stage or image.
var copyFrom = regexp.MustCompile(`(?i)^COPY\b.*--from=`)

// failingCopyFrom reports whether the failing instruction is a COPY with
// --from. It joins the consecutive ">>>" lines of a block (a continuation
// backslash at the end of a line is dropped) and matches each joined block.
// Lines that are not marked, such as context lines, are never read.
func failingCopyFrom(text string) bool {
	var cur []string
	flush := func() bool {
		if len(cur) == 0 {
			return false
		}
		joined := strings.Join(cur, " ")
		cur = nil
		return copyFrom.MatchString(strings.TrimSpace(joined))
	}
	for _, line := range strings.Split(text, "\n") {
		m := markedLine.FindStringSubmatch(line)
		if m == nil {
			if flush() {
				return true
			}
			continue
		}
		cur = append(cur, strings.TrimSpace(strings.TrimSuffix(strings.TrimRight(m[1], " \t\r"), "\\")))
	}
	return flush()
}

// failedRun matches the line docker prints when a RUN step ends with an error.
var failedRun = regexp.MustCompile(`process ".*" did not complete successfully`)

// commandNotFound matches the exit code 127 of a RUN step.
var commandNotFound = regexp.MustCompile(`exit code: 127\b`)

// notFoundName matches a shell line of a command or file that is not found
// and captures the name. Only the last such line is the one of the failing
// command, and it is used only with exit code 127: another line, such as
// "sh: /etc/profile.d/x.sh: No such file or directory" printed before a
// failure with another code, says nothing about the failure.
var notFoundName = regexp.MustCompile(`(?m)\bsh: (?:\d+: )?(\S+): (?:not found|No such file or directory)[ \t\r]*$`)

// pullDenied matches the two forms of the line docker prints when it cannot
// pull a short image name (a bare word, no registry and no namespace): the
// BuildKit one, which names docker.io/library/NAME, and the older one.
var pullDenied = regexp.MustCompile(`docker\.io/library/([a-z0-9][a-z0-9._-]{0,127})(?::[^\s:]*)?: [^\n]*(?:pull access denied|repository does not exist)|pull access denied for ([a-z0-9][a-z0-9._-]{0,127}),`)

// pullDeniedName returns the short image name that docker could not pull, or "".
func pullDeniedName(text string) string {
	m := pullDenied.FindStringSubmatch(text)
	if m == nil {
		return ""
	}
	if m[1] != "" {
		return m[1]
	}
	return m[2]
}

// imageNotFound matches the line docker prints when the image of a FROM does not exist in its
// registry: the reference as docker resolves it, then "not found".
var imageNotFound = regexp.MustCompile(`failed to resolve source metadata for (\S+): \S+: not found`)

// imageDenied matches the line for a repository (with a namespace or a registry) that docker
// cannot read: it does not exist, or it needs a login.
var imageDenied = regexp.MustCompile(`failed to resolve source metadata for (\S+): pull access denied, repository does not exist or may require authorization`)

// badStageName matches the error for a FROM whose image is not a valid reference, such as the
// placeholder of a Maven filtered Dockerfile (@docker.java.image@).
var mavenPlaceholder = regexp.MustCompile(`@[\w.-]+@`)

var badStageName = regexp.MustCompile(`failed to parse stage name "([^"\n]+)": invalid reference format`)

// Only the text of the error is read. docker.ExitError shows the last 1 KiB of
// stderr in its message, which can cut the ">>>" lines; withBuildHint therefore
// reads the whole stderr kept by the runner (64 KiB) as well.
//
// buildHint reads the text of a failed docker build and returns a short hint
// for the two causes that are common and that the user can act on, or "" for
// any other text. It never replaces docker's text: the caller prints it below.
func buildHint(text string) string { return buildHintIn(text, hintContext{}) }

// hintContext is what the compose file says about the names a failed build may
// have tried to pull.
type hintContext struct {
	// images maps a short image name (as docker would pull it) to the service of
	// the project that has it as image:.
	images map[string]string

	// contexts are the names of build.additional_contexts of the service.
	contexts []string
}

// shortImageName returns the bare name of an image reference that docker pulls
// from docker.io/library (no registry, no namespace), without its tag or
// digest, or "".
func shortImageName(ref string) string {
	ref = strings.TrimPrefix(ref, "docker.io/library/")
	ref = strings.TrimPrefix(ref, "library/")
	// a "/" is checked before the tag is cut: in localhost:5000/base the ":" belongs
	// to the registry host, not to a tag
	if strings.Contains(ref, "/") {
		return ""
	}
	if i := strings.IndexByte(ref, '@'); i >= 0 {
		ref = ref[:i]
	}
	if i := strings.IndexByte(ref, ':'); i >= 0 {
		ref = ref[:i]
	}
	return ref
}

// hintContextFor reads the project for the hint of a failed build of service s.
func hintContextFor(p *compose.Project, s *compose.Service) hintContext {
	hc := hintContext{images: map[string]string{}}
	if s.Build != nil {
		hc.contexts = s.Build.ContextNames
	}
	for _, o := range p.Services {
		// a service that is only an image is not built by the tool: nothing is tagged with its name
		if o.Image == "" || o.Build == nil {
			continue
		}
		if n := shortImageName(o.Image); n != "" {
			hc.images[n] = o.Name
		}
	}
	return hc
}

func buildHintIn(text string, hc hintContext) string {
	m := missingSource.FindStringSubmatch(text)
	if m == nil {
		m = missingSourceOld.FindStringSubmatch(text)
	}
	if m != nil {
		if failingCopyFrom(text) {
			return fmt.Sprintf("hint: the Dockerfile copies %q with COPY --from: the stage or image named in --from has no %s: "+
				"check the path in that stage or image.", m[1], m[1])
		}
		return fmt.Sprintf("hint: the Dockerfile copies %q and it is not in the build context "+
			"(it does not exist, or .dockerignore excludes it). "+
			"It is probably made by a step that runs before docker build (make, goreleaser, npm build): "+
			"run that step first, then convert again. "+
			"Another cause: a build argument used in the path is empty (a \"--\" or \"//\" in the path is a sign).", m[1])
	}
	if name := pullDeniedName(text); name != "" {
		if slices.Contains(hc.contexts, name) {
			return fmt.Sprintf("hint: docker could not pull %s as an image. %s is a named build context of this service "+
				"(build.additional_contexts), and this tool does not pass named contexts to docker, so the build cannot work here: "+
				"build the image yourself (docker compose build) and convert from that image.", name, name)
		}
		if svc, ok := hc.images[name]; ok {
			return fmt.Sprintf("hint: docker could not pull %s as an image. %s is the image: of the service %s of this compose file, "+
				"but this tool tags the image it builds with its own name (%s/PROJECT/SERVICE:latest), not with image:, "+
				"so a FROM %s or COPY --from=%s of another service cannot find it and docker looks for it in the registry. "+
				"Build the services yourself (docker compose build) and convert from the images, or name an image that docker can pull.",
				name, name, svc, ToolName, name, name)
		}
		return fmt.Sprintf("hint: docker could not pull %s as an image. If %s is a named build context of the Dockerfile "+
			"(COPY --from=%s, with docker build --build-context %s=DIR or build.additional_contexts in the compose file), "+
			"this tool does not pass named contexts to docker, so the build cannot work here: "+
			"build the image yourself (docker compose build, or docker build --build-context) and convert from that image. "+
			"If %s should be an image, check its name.", name, name, name, name, name)
	}
	if m := imageNotFound.FindStringSubmatch(text); m != nil {
		return fmt.Sprintf("hint: the base image %s was not found in its registry: the tag was removed or never existed. "+
			"The Dockerfile names an image that cannot be built on; this tool does not change your Dockerfile: use a tag that exists.", m[1])
	}
	if m := imageDenied.FindStringSubmatch(text); m != nil {
		return fmt.Sprintf("hint: docker was denied access to the base image %s: the repository does not exist, was made private or was removed, or it needs a login (docker login). "+
			"Use an image that docker can read.", m[1])
	}
	if m := badStageName.FindStringSubmatch(text); m != nil {
		if mavenPlaceholder.MatchString(m[1]) || true {
			return fmt.Sprintf("hint: the FROM of the Dockerfile is %q, which is not an image name: the file is a template whose placeholder is filled by a step before docker build "+
				"(a Maven filtered Dockerfile). Run that step to make the real Dockerfile, then convert it.", m[1])
		}
		return fmt.Sprintf("hint: the FROM of the Dockerfile is %q, which is not a valid image name. Check the values of the ARG lines that the FROM uses (an empty value before a / gives this) "+
			"and that the name is in lower case.", m[1])
	}
	if failedRun.MatchString(text) {
		if commandNotFound.MatchString(text) {
			all := notFoundName.FindAllStringSubmatch(text, -1)
			if len(all) > 0 && strings.Contains(all[len(all)-1][1], "/") {
				m := all[len(all)-1]
				return "hint: a RUN step of the Dockerfile fails, so the build itself fails: " +
					"the file " + m[1] + " or its interpreter is missing (exit 127), for example a glibc binary on a musl image. " +
					"Run docker build without --quiet to see the output of the step, which is not shown here."
			}
			return "hint: a RUN step of the Dockerfile fails, so the build itself fails: " +
				"a command used by the RUN step is not in the image (exit 127); " +
				"install it in an earlier step or use an image that has it. " +
				"Run docker build without --quiet to see the output of the step, which is not shown here."
		}
		return "hint: a RUN step of the Dockerfile fails, so the build itself fails: " +
			"run docker build without --quiet to see the output of the step, which is not shown here; " +
			"a common cause is an ARG without a default that is not given."
	}
	return ""
}

// withBuildHint adds the hint, when there is one, on a line below the error.
func withBuildHint(err error) error { return withBuildHintIn(err, hintContext{}) }

// withBuildHintIn is withBuildHint with what the compose file says about names.
func withBuildHintIn(err error, hc hintContext) error {
	if err == nil {
		return nil
	}
	text := err.Error()
	var ee *docker.ExitError
	if errors.As(err, &ee) {
		text += "\n" + ee.Stderr
	}
	h := buildHintIn(text, hc)
	if h == "" {
		return err
	}
	return fmt.Errorf("%w\n%s", err, h)
}
