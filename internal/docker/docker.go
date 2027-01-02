// Package docker drives the docker command line.
//
// It is a thin wrapper: every method builds an argument list in a small pure
// function and hands it to a Runner. The tool therefore needs no Docker Go
// SDK, and tests can replace the Runner with a fake that records the argv.
//
// Secrets never go on the command line, where any user of the machine sees
// them in ps: environment variables and build arguments are passed to docker
// by name (--env K, --build-arg K) and their values travel in the environment
// of the docker process (see EnvRunner).
//
// Linux and macOS are the supported hosts. The package builds on Windows (the
// process of a command is then killed without its process group), but that
// is not a supported way to run the tool.
package docker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// ErrNotRunning is returned (wrapped) by Exec when docker reports that the
// container is not running. It is not an *ExitError: the command never ran.
var ErrNotRunning = errors.New("container is not running")

// ErrNoContainer is returned (wrapped) by Exec when docker reports that the
// container does not exist. It is not an *ExitError: the command never ran.
var ErrNoContainer = errors.New("no such container")

// Runner runs `docker args...`, feeding stdin when it is not nil, and returns
// what the command wrote to stdout and stderr. A command that exits with a
// non-zero status must be reported as an *ExitError (possibly wrapped).
type Runner interface {
	Run(ctx context.Context, stdin io.Reader, args ...string) (stdout, stderr []byte, err error)
}

// EnvRunner is an optional extension of Runner: it runs the command with the
// variables env ("NAME=value") added to the environment of the command, after
// the environment of this process. The Client uses it to give docker the values
// of --env K and --build-arg K without putting them in the argument list. A
// Runner that does not implement it cannot run a call that has such values:
// the call fails with an error and docker is not started (the values are never
// put on the command line as a fallback).
//
// Export and CopyTar need no environment, so Streamer has no such variant.
type EnvRunner interface {
	RunEnv(ctx context.Context, env []string, stdin io.Reader, args ...string) (stdout, stderr []byte, err error)
}

// Streamer is an optional extension of Runner: it copies stdout to w as the
// command produces it, instead of buffering it. Export uses it when the
// Runner has it and falls back to Run otherwise.
type Streamer interface {
	Stream(ctx context.Context, w io.Writer, args ...string) (stderr []byte, err error)
}

// ExitError is a docker command that ran and exited with a non-zero status.
type ExitError struct {
	// Bin is the binary that was run; empty means "docker".
	Bin string
	// Args are the arguments given to the binary, when known. They are the raw
	// arguments and may hold secrets (--env K=V): Error() redacts them, but
	// code that prints Args itself must do the same.
	Args []string
	// Code is the exit status of the command, or -1 when a signal ended it.
	Code int
	// Signal describes the signal that ended the command, such as
	// "signal: killed". It is empty for a normal exit.
	Signal string
	// Stderr is what the command wrote to stderr (the last 64 KiB at most).
	Stderr string
}

// stderrTail is how many bytes of stderr an error message shows.
const stderrTail = 1024

// stderrKeep is how many bytes of stderr the exec runner keeps.
const stderrKeep = 64 << 10

// waitDelay is how long the exec runner waits, after the context is done,
// for the command and its pipes before it kills them.
const waitDelay = 2 * time.Second

func (e *ExitError) Error() string {
	bin := e.Bin
	if bin == "" {
		bin = "docker"
	}
	var b strings.Builder
	b.WriteString(formatCmd(bin, e.Args))
	if e.Signal != "" {
		b.WriteString(": ")
		b.WriteString(e.Signal)
	} else {
		fmt.Fprintf(&b, ": exit status %d", e.Code)
	}
	if tail := tailOf(e.Stderr); tail != "" {
		b.WriteString(": ")
		b.WriteString(tail)
	}
	return b.String()
}

// tailOf trims s and keeps its last stderrTail bytes, without cutting inside
// a UTF-8 sequence.
func tailOf(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > stderrTail {
		i := len(s) - stderrTail
		for i < len(s) && !utf8.RuneStart(s[i]) {
			i++
		}
		s = "..." + s[i:]
	}
	return s
}

// redactValue turns K=V into K=***. A value without '=' is kept.
func redactValue(v string) string {
	if i := strings.IndexByte(v, '='); i >= 0 {
		return v[:i+1] + "***"
	}
	return v
}

// redactArgs returns a copy of args in which the values after --env, -e and
// --build-arg (also in the --flag=K=V and -eK=V spellings) are redacted.
func redactArgs(args []string) []string {
	out := make([]string, len(args))
	for i, a := range args {
		switch {
		case i > 0 && (args[i-1] == "--env" || args[i-1] == "-e" || args[i-1] == "--build-arg"):
			out[i] = redactValue(a)
		case strings.HasPrefix(a, "--env="):
			out[i] = "--env=" + redactValue(a[len("--env="):])
		case strings.HasPrefix(a, "--build-arg="):
			out[i] = "--build-arg=" + redactValue(a[len("--build-arg="):])
		case strings.HasPrefix(a, "-e") && !strings.HasPrefix(a, "--") && strings.Contains(a, "="):
			out[i] = "-e" + redactValue(a[2:])
		default:
			out[i] = a
		}
	}
	return out
}

// quoteArg quotes an argument that is empty or has white space.
func quoteArg(a string) string {
	if a == "" || strings.ContainsAny(a, " \t\n\r") {
		return strconv.Quote(a)
	}
	return a
}

// formatCmd renders a command line for an error message, without secrets.
func formatCmd(bin string, args []string) string {
	var b strings.Builder
	b.WriteString(bin)
	for _, a := range redactArgs(args) {
		b.WriteByte(' ')
		b.WriteString(quoteArg(a))
	}
	return b.String()
}

// tailWriter keeps the last max bytes written to it.
type tailWriter struct {
	max int
	buf []byte
}

func (t *tailWriter) Write(p []byte) (int, error) {
	if len(p) >= t.max {
		t.buf = append(t.buf[:0], p[len(p)-t.max:]...)
		return len(p), nil
	}
	t.buf = append(t.buf, p...)
	if len(t.buf) > t.max {
		n := copy(t.buf, t.buf[len(t.buf)-t.max:])
		t.buf = t.buf[:n]
	}
	return len(p), nil
}

func (t *tailWriter) Bytes() []byte { return t.buf }

// errWriter passes writes to w and remembers the first error. It calls
// onErr, when set, on that first error.
type errWriter struct {
	w     io.Writer
	err   error
	onErr func()
}

func (e *errWriter) Write(p []byte) (int, error) {
	if e.err != nil {
		return 0, e.err
	}
	n, err := e.w.Write(p)
	if err != nil {
		e.err = err
		if e.onErr != nil {
			e.onErr()
		}
	}
	return n, err
}

type execRunner struct {
	bin string
}

// NewExecRunner returns a Runner that starts the binary bin (usually
// "docker") with os/exec. Errors carry the arguments and the tail of stderr.
func NewExecRunner(bin string) Runner {
	return &execRunner{bin: bin}
}

func (r *execRunner) Run(ctx context.Context, stdin io.Reader, args ...string) ([]byte, []byte, error) {
	return r.RunEnv(ctx, nil, stdin, args...)
}

// RunEnv implements EnvRunner.
func (r *execRunner) RunEnv(ctx context.Context, env []string, stdin io.Reader, args ...string) ([]byte, []byte, error) {
	var out bytes.Buffer
	stderr, err := r.run(ctx, env, stdin, &out, args)
	return out.Bytes(), stderr, err
}

// Stream implements Streamer.
func (r *execRunner) Stream(ctx context.Context, w io.Writer, args ...string) ([]byte, error) {
	return r.run(ctx, nil, nil, w, args)
}

func (r *execRunner) run(ctx context.Context, env []string, stdin io.Reader, stdout io.Writer, args []string) ([]byte, error) {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(runCtx, r.bin, args...)
	stop := setupCancel(cmd)
	defer stop()
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	cmd.Stdin = stdin
	// A failing stdout writer stops the command instead of leaving it
	// blocked on a pipe nobody reads.
	ew := &errWriter{w: stdout, onErr: cancel}
	cmd.Stdout = ew
	errBuf := &tailWriter{max: stderrKeep}
	cmd.Stderr = errBuf
	err := cmd.Run()
	if err == nil {
		return errBuf.Bytes(), nil
	}
	line := formatCmd(r.bin, args)
	if ew.err != nil {
		return errBuf.Bytes(), fmt.Errorf("%s: writing the output: %w", line, ew.err)
	}
	if ctx.Err() != nil {
		return errBuf.Bytes(), fmt.Errorf("%s: %w", line, ctx.Err())
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		x := &ExitError{Bin: r.bin, Args: args, Code: ee.ExitCode(), Stderr: string(errBuf.Bytes())}
		if x.Code < 0 {
			x.Signal = ee.String()
		}
		return errBuf.Bytes(), x
	}
	return errBuf.Bytes(), fmt.Errorf("%s: %w", line, err)
}

// Client drives docker through a Runner.
type Client struct {
	r Runner
	// sleep and attemptTimeout replace the wait between the attempts of
	// ManifestExists and the bound of one attempt; tests set them.
	sleep          func(ctx context.Context, d time.Duration) error
	attemptTimeout time.Duration
}

// New returns a Client that uses r.
func New(r Runner) *Client {
	return &Client{r: r}
}

// Default returns a Client that runs the "docker" binary found in PATH.
func Default() *Client {
	return New(NewExecRunner("docker"))
}

// do runs docker and wraps a failure with the name of the operation.
func (c *Client) do(ctx context.Context, op string, args []string) ([]byte, error) {
	stdout, stderr, err := c.r.Run(ctx, nil, args...)
	if err != nil {
		return stdout, wrap(op, err, stderr)
	}
	return stdout, nil
}

// doEnv is do with the variables env added to the environment of docker. With
// no variables it is do. Without an EnvRunner it fails and starts nothing.
func (c *Client) doEnv(ctx context.Context, op string, args, env []string) ([]byte, []byte, error) {
	if len(env) == 0 {
		stdout, stderr, err := c.r.Run(ctx, nil, args...)
		return stdout, stderr, err
	}
	er, ok := c.r.(EnvRunner)
	if !ok {
		return nil, nil, fmt.Errorf("%s: the runner cannot pass environment variables, and secrets are never put on the command line", op)
	}
	return er.RunEnv(ctx, env, nil, args...)
}

// cliReads says whether the docker CLI itself reads the variable name from its environment. A
// proxy address with a user name in it is not one: it may hold a password.
func cliReads(name, val string) bool {
	u := strings.ToUpper(name)
	// an address with a user name may hold a password: it stays off the command line, and in the
	// environment it replaces the CLI's own setting (the trade-off is the user's). The name
	// DOCKER_HOST is the exception: ssh://user@host is its documented form, with no password.
	if strings.Contains(val, "@") && u != "DOCKER_HOST" {
		return false
	}
	switch u {
	case "DOCKER_HOST", "DOCKER_CONTEXT", "DOCKER_CONFIG", "DOCKER_CERT_PATH", "DOCKER_TLS_VERIFY", "DOCKER_TLS",
		"DOCKER_API_VERSION", "DOCKER_BUILDKIT", "DOCKER_DEFAULT_PLATFORM", "DOCKER_CONTENT_TRUST",
		"DOCKER_CONTENT_TRUST_SERVER", "HOME", "PATH", "USERPROFILE":
		return true
	}
	// DOCKER_PASSWORD, DOCKER_AUTH_CONFIG and the like are not here: they are secrets
	return strings.HasPrefix(u, "XDG_") || strings.HasPrefix(u, "DOCKER_CLI_") || strings.HasSuffix(u, "_PROXY")
}

// passEnv turns entries "NAME=value" into the arguments "flag NAME" and the
// environment "NAME=value" that carries the values. An entry without '=' is
// "flag NAME" alone: docker then takes the value from its own environment. A
// name that is empty or has NUL, and a value that has NUL, are errors; when a
// name is repeated the last value wins.
func passEnv(op, flag string, entries []string) (args, env []string, err error) {
	at := map[string]int{}
	for _, e := range entries {
		name, val, has := strings.Cut(e, "=")
		if name == "" || strings.ContainsRune(name, 0) || strings.ContainsRune(val, 0) {
			return nil, nil, fmt.Errorf("%s: %q is not a valid variable name with a value", op, name)
		}
		if has && cliReads(name, val) {
			// The docker CLI reads this name from its own environment (where its daemon,
			// configuration and certificates are): a value in that environment would
			// replace the tool's own. It is a setting, not a secret, so it goes on the
			// command line.
			args = append(args, flag, name+"="+val)
			continue
		}
		args = append(args, flag, name)
		if !has {
			continue
		}
		if i, dup := at[name]; dup {
			env[i] = name + "=" + val
			continue
		}
		at[name] = len(env)
		env = append(env, name+"="+val)
	}
	return args, env, nil
}

// redactSecrets replaces every value of vals that has at least minSecret bytes
// by "***". Longer values go first so that one that holds another is hidden
// whole.
func redactSecrets(s string, vals []string) string {
	var long []string
	for _, v := range vals {
		if len(v) >= minSecret {
			long = append(long, v)
		}
	}
	sort.Slice(long, func(i, j int) bool { return len(long[i]) > len(long[j]) })
	for _, v := range long {
		s = strings.ReplaceAll(s, v, "***")
	}
	return s
}

// minSecret is the shortest value that is hidden in the stderr of a build:
// shorter ones (a "1", "true") would hide too much of the message.
const minSecret = 6

// wrap adds the operation to err. An *ExitError already says everything, so
// it only gets the operation as a prefix. For other errors the tail of stderr
// is added when there is one.
func wrap(op string, err error, stderr []byte) error {
	var ee *ExitError
	if errors.As(err, &ee) {
		return fmt.Errorf("%s: %w", op, err)
	}
	if tail := tailOf(string(stderr)); tail != "" {
		return fmt.Errorf("%s: %w: %s", op, err, tail)
	}
	return fmt.Errorf("%s: %w", op, err)
}

// checkArg refuses an empty value and one that docker would take for an
// option.
func checkArg(op, what, v string) error {
	if v == "" {
		return fmt.Errorf("%s: no %s given", op, what)
	}
	if v[0] == '-' {
		return fmt.Errorf("%s: %s %q starts with '-'", op, what, v)
	}
	return nil
}

// BuildOptions are the options of Build.
type BuildOptions struct {
	// Context is the build context directory. It is required.
	Context    string
	Dockerfile string
	Target     string
	// Args are the build arguments. They are passed sorted by name.
	Args     map[string]string
	Tag      string
	Platform string
	// Quiet suppresses the build output (docker build --quiet).
	Quiet bool
}

// buildArgs returns the arguments of docker build and the environment that
// carries the values of the build arguments (--build-arg NAME takes the value
// from the environment of docker).
func buildArgs(o BuildOptions) (args, env []string, err error) {
	args = []string{"build"}
	if o.Dockerfile != "" {
		args = append(args, "--file", o.Dockerfile)
	}
	if o.Target != "" {
		args = append(args, "--target", o.Target)
	}
	if o.Platform != "" {
		args = append(args, "--platform", o.Platform)
	}
	if o.Tag != "" {
		args = append(args, "--tag", o.Tag)
	}
	if o.Quiet {
		args = append(args, "--quiet")
	}
	keys := make([]string, 0, len(o.Args))
	for k := range o.Args {
		if k == "" {
			return nil, nil, errors.New("docker build: empty build argument name")
		}
		if strings.ContainsAny(k, "=\x00") {
			return nil, nil, fmt.Errorf("docker build: the build argument name %q must not contain '=' or NUL", k)
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	entries := make([]string, 0, len(keys))
	for _, k := range keys {
		entries = append(entries, k+"="+o.Args[k])
	}
	a, env, err := passEnv("docker build", "--build-arg", entries)
	if err != nil {
		return nil, nil, err
	}
	args = append(args, a...)
	// "--" keeps a context that starts with '-' from being read as an option.
	return append(args, "--", o.Context), env, nil
}

// Build runs docker build.
func (c *Client) Build(ctx context.Context, o BuildOptions) error {
	if o.Context == "" {
		return errors.New("docker build: no build context given")
	}
	args, env, err := buildArgs(o)
	if err != nil {
		return err
	}
	_, stderr, err := c.doEnv(ctx, "docker build", args, env)
	if err != nil {
		// The build prints its steps, which may show a value of a build
		// argument: hide the values before the tail of stderr is shown.
		vals := make([]string, 0, len(o.Args))
		for _, v := range o.Args {
			vals = append(vals, v)
		}
		var ee *ExitError
		if errors.As(err, &ee) {
			ee.Stderr = redactSecrets(ee.Stderr, vals)
		}
		return wrap("docker build", err, []byte(redactSecrets(string(stderr), vals)))
	}
	return nil
}

// Pull runs docker pull.
func (c *Client) Pull(ctx context.Context, image string) error {
	if err := checkArg("docker pull", "image", image); err != nil {
		return err
	}
	_, err := c.do(ctx, "docker pull", []string{"pull", image})
	return err
}

// HasImage reports whether the image is in the local store. Only docker's
// "No such image" (podman: "image not known") answer means false; any other failure, such as a daemon
// that is not running, is returned as an error.
func (c *Client) HasImage(ctx context.Context, image string) (bool, error) {
	if err := checkArg("docker image inspect", "image", image); err != nil {
		return false, err
	}
	_, stderr, err := c.r.Run(ctx, nil, "image", "inspect", "--format", "{{.Id}}", image)
	if err == nil {
		return true, nil
	}
	var ee *ExitError
	if errors.As(err, &ee) {
		low := strings.ToLower(ee.Stderr + "\n" + string(stderr))
		if strings.Contains(low, "no such image") || strings.Contains(low, "image not known") {
			return false, nil
		}
	}
	return false, wrap("docker image inspect", err, stderr)
}

// manifestWaits are the waits between the attempts of ManifestExists: three
// attempts in all.
var manifestWaits = []time.Duration{2 * time.Second, 5 * time.Second}

// manifestAttemptTimeout bounds one attempt of ManifestExists.
const manifestAttemptTimeout = 60 * time.Second

// LookupError is the error of ManifestExists when the registry could not be
// asked. Attempts is the number of attempts made; Err is the error of the last
// one. Its text is the text of Err.
type LookupError struct {
	Attempts int
	Err      error
}

func (e *LookupError) Error() string { return e.Err.Error() }
func (e *LookupError) Unwrap() error { return e.Err }

// definitiveLookup are the words of an answer of the registry that will not
// change with a new attempt.
var definitiveLookup = []string{
	"no such manifest", "manifest unknown", "name unknown", "repository does not exist",
	"unauthorized", "denied", "authentication required",
}

// transientWords are the texts of a failure that a new attempt may cure.
var transientWords = regexp.MustCompile(`(?i)\b(?:timeout|timed out|deadline exceeded|connection reset|connection refused|tls handshake|eof|unexpected eof|too many requests|toomanyrequests|internal server error|bad gateway|service unavailable|gateway timeout|temporary failure)\b`)

// transientStatus matches an HTTP status of the 5xx class or 429 as docker
// prints it ("unexpected HTTP status: 502 Bad Gateway", "status code 503",
// "HTTP/1.1 504"). A number alone does not count: it may be a port.
var transientStatus = regexp.MustCompile(`(?i)\b(?:status(?:\s+code)?|http(?:/\d(?:\.\d)?)?)\s*[:=]?\s*(?:429|5\d\d)\b`)

// transientLookup says whether a failed lookup looks like one that a new
// attempt may cure: a deadline, a network timeout, an end of file, or, in
// what docker wrote to stderr, a timeout, a connection that is refused or
// reset, a 5xx answer or 429. It reads the error values and the stderr of the
// command, never the command line (an image name such as localhost:5000/x or
// geoffrey/x holds digits and letters that look like a status or an EOF). An
// answer such as "unauthorized" or "denied" is never transient.
//
// docker echoes the reference in its messages ("reg/http:503: not found"), so the reference, and its
// repository without the tag when it is a path, are taken out of the text before it is read.
func transientLookup(err error, stderr, image string) bool {
	text := strings.ToLower(stderr)
	var ee *ExitError
	if errors.As(err, &ee) {
		text += "\n" + strings.ToLower(ee.Stderr)
	}
	if image != "" {
		ref := strings.ToLower(image)
		text = strings.ReplaceAll(text, ref, " ")
		// the repository alone is taken out only when it is a path (reg/name): a short name such
		// as "a" is also a word of the answer
		if i := strings.IndexByte(ref, '@'); i > 0 {
			ref = ref[:i]
		}
		if i := strings.LastIndexByte(ref, ':'); i > 0 && !strings.Contains(ref[i:], "/") {
			ref = ref[:i]
		}
		if strings.Contains(ref, "/") {
			text = strings.ReplaceAll(text, ref, " ")
		}
	}
	for _, m := range definitiveLookup {
		if strings.Contains(text, m) {
			return false
		}
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return true
	}
	return transientWords.MatchString(text) || transientStatus.MatchString(text)
}

// sleepFor waits d, or until ctx ends.
func (c *Client) sleepFor(ctx context.Context, d time.Duration) error {
	if c.sleep != nil {
		return c.sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// ManifestExists reports whether the registry has the image, without pulling
// it (docker manifest inspect). Only the answers that say the manifest or the
// repository is not there mean false; any other failure, such as a registry that
// cannot be reached, is returned as an error (a *LookupError). A failure that
// looks transient (a timeout, a reset, a 5xx or 429 answer) is tried again, up
// to three attempts in all, after 2 s and after 5 s; each attempt is bounded
// to 60 s. A definitive answer is never tried again.
func (c *Client) ManifestExists(ctx context.Context, image string) (bool, error) {
	if err := checkArg("docker manifest inspect", "image", image); err != nil {
		return false, err
	}
	limit := manifestAttemptTimeout
	if c.attemptTimeout > 0 {
		limit = c.attemptTimeout
	}
	var last error
	for attempt := 1; ; attempt++ {
		actx, cancel := context.WithTimeout(ctx, limit)
		ok, stderr, err := c.manifestOnce(actx, image)
		// an attempt that ran out of its own time, while the run goes on
		timedOut := actx.Err() == context.DeadlineExceeded && ctx.Err() == nil
		cancel()
		if err == nil {
			return ok, nil
		}
		last = err
		if ctx.Err() != nil || attempt > len(manifestWaits) || !(timedOut || transientLookup(err, stderr, image)) {
			return false, &LookupError{Attempts: attempt, Err: last}
		}
		if serr := c.sleepFor(ctx, manifestWaits[attempt-1]); serr != nil {
			return false, &LookupError{Attempts: attempt, Err: last}
		}
	}
}

// manifestOnce is one attempt of ManifestExists.
func (c *Client) manifestOnce(ctx context.Context, image string) (bool, string, error) {
	_, stderr, err := c.r.Run(ctx, nil, "manifest", "inspect", image)
	if err == nil {
		return true, "", nil
	}
	var ee *ExitError
	if errors.As(err, &ee) {
		low := strings.ToLower(ee.Stderr + "\n" + string(stderr))
		for _, m := range []string{"no such manifest", "manifest unknown", "name unknown", "repository does not exist"} {
			if strings.Contains(low, m) {
				return false, "", nil
			}
		}
	}
	return false, string(stderr), wrap("docker manifest inspect", err, stderr)
}

// ImageConfig is what the converter needs from docker image inspect.
type ImageConfig struct {
	ID string
	// RepoTags are the names (repository:tag) that the image has on this machine.
	RepoTags []string
	// Entrypoint and Cmd are nil when the image does not set them.
	Entrypoint []string
	Cmd        []string
	WorkingDir string
	User       string
	Env        []string
	// ExposedPorts are sorted, in docker's spelling such as "80/tcp".
	ExposedPorts []string
	// Volumes are the sorted VOLUME paths of the image.
	Volumes      []string
	OS           string
	Architecture string
	// Variant is the CPU variant such as "v8"; empty when the image has none.
	Variant string
}

// configJSON is the Config object of docker image inspect.
type configJSON struct {
	Entrypoint   []string            `json:"Entrypoint"`
	Cmd          []string            `json:"Cmd"`
	WorkingDir   string              `json:"WorkingDir"`
	User         string              `json:"User"`
	Env          []string            `json:"Env"`
	ExposedPorts map[string]struct{} `json:"ExposedPorts"`
	Volumes      map[string]struct{} `json:"Volumes"`
}

// inspectJSON is the part of the docker image inspect output that is used.
type inspectJSON struct {
	ID           string      `json:"Id"`
	RepoTags     []string    `json:"RepoTags"`
	OS           string      `json:"Os"`
	Architecture string      `json:"Architecture"`
	Variant      string      `json:"Variant"`
	Config       *configJSON `json:"Config"`
}

func sortedKeys(m map[string]struct{}) []string {
	if len(m) == 0 {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// parseInspect reads the output of docker image inspect. It accepts the array
// that the command prints by default and the single object that
// --format {{json .}} prints.
func parseInspect(raw []byte) (*ImageConfig, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil, errors.New("empty output")
	}
	var info inspectJSON
	if raw[0] == '[' {
		var list []inspectJSON
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil, err
		}
		if len(list) == 0 {
			return nil, errors.New("no image in the output")
		}
		info = list[0]
	} else if err := json.Unmarshal(raw, &info); err != nil {
		return nil, err
	}
	cfg := &ImageConfig{ID: info.ID, RepoTags: info.RepoTags, OS: info.OS, Architecture: info.Architecture, Variant: info.Variant}
	if info.Config != nil {
		c := info.Config
		cfg.Entrypoint = c.Entrypoint
		cfg.Cmd = c.Cmd
		cfg.WorkingDir = c.WorkingDir
		cfg.User = c.User
		cfg.Env = c.Env
		cfg.ExposedPorts = sortedKeys(c.ExposedPorts)
		cfg.Volumes = sortedKeys(c.Volumes)
	}
	return cfg, nil
}

// Inspect runs docker image inspect and returns the configuration of the
// image.
func (c *Client) Inspect(ctx context.Context, image string) (*ImageConfig, error) {
	if err := checkArg("docker image inspect", "image", image); err != nil {
		return nil, err
	}
	out, err := c.do(ctx, "docker image inspect", []string{"image", "inspect", "--format", "{{json .}}", image})
	if err != nil {
		return nil, err
	}
	cfg, err := parseInspect(out)
	if err != nil {
		return nil, fmt.Errorf("docker image inspect %s: reading the output: %w", image, err)
	}
	return cfg, nil
}

// TagImage gives an image (a name or an ID) another name (docker image tag).
func (c *Client) TagImage(ctx context.Context, image, tag string) error {
	if err := checkArg("docker image tag", "image", image); err != nil {
		return err
	}
	if err := checkArg("docker image tag", "tag", tag); err != nil {
		return err
	}
	_, err := c.do(ctx, "docker image tag", []string{"image", "tag", image, tag})
	return err
}

// RemoveImage removes an image by its name (docker image rm). The image is not
// forced off: one that a container uses is not removed.
func (c *Client) RemoveImage(ctx context.Context, image string) error {
	if err := checkArg("docker image rm", "image", image); err != nil {
		return err
	}
	_, err := c.do(ctx, "docker image rm", []string{"image", "rm", image})
	return err
}

// CreateOptions are the options of Create.
type CreateOptions struct {
	// Image is required.
	Image string
	Name  string
	// Entrypoint nil keeps the entrypoint of the image; a pointer to an empty
	// slice clears it (--entrypoint ""). Docker takes only the program in
	// --entrypoint, so further elements are placed before Cmd.
	Entrypoint *[]string
	Cmd        []string
	// Env holds NAME=value entries. The values are not put on the command line:
	// they are passed in the environment of docker, which needs a Runner that is
	// an EnvRunner (the exec runner is).
	Env        []string
	WorkingDir string
	User       string
	// Labels are key=value labels (docker create --label).
	Labels []string
	// Binds are host:container[:mode] volume specs.
	Binds       []string
	CapAdd      []string
	SecurityOpt []string
	// Ports are publish specs such as "8080:80".
	Ports []string
	// Network is the network to join (docker create --network). It must not start with '-'.
	Network string
	// NetworkAliases are further names of the container on Network
	// (--network-alias); other containers of the network reach it by them.
	// They need a Network and must not start with '-'.
	NetworkAliases []string
	AutoRemove     bool
}

// createArgs returns the arguments of docker create and the environment that
// carries the values of o.Env.
func createArgs(o CreateOptions) (args, env []string, err error) {
	args = []string{"create"}
	if o.Network != "" {
		if err := checkArg("docker create", "network", o.Network); err != nil {
			return nil, nil, err
		}
	}
	if len(o.NetworkAliases) > 0 && o.Network == "" {
		return nil, nil, errors.New("docker create: network aliases need a network")
	}
	for _, al := range o.NetworkAliases {
		if err := checkArg("docker create", "network alias", al); err != nil {
			return nil, nil, err
		}
	}
	if o.Name != "" {
		args = append(args, "--name", o.Name)
	}
	var tail []string
	if o.Entrypoint != nil {
		ep := *o.Entrypoint
		if len(ep) == 0 {
			args = append(args, "--entrypoint", "")
		} else {
			args = append(args, "--entrypoint", ep[0])
			tail = append(tail, ep[1:]...)
		}
	}
	if o.User != "" {
		args = append(args, "--user", o.User)
	}
	if o.WorkingDir != "" {
		args = append(args, "--workdir", o.WorkingDir)
	}
	envArgs, env, err := passEnv("docker create", "--env", o.Env)
	if err != nil {
		return nil, nil, err
	}
	args = append(args, envArgs...)
	for _, l := range o.Labels {
		args = append(args, "--label", l)
	}
	for _, b := range o.Binds {
		args = append(args, "--volume", b)
	}
	for _, c := range o.CapAdd {
		args = append(args, "--cap-add", c)
	}
	for _, s := range o.SecurityOpt {
		args = append(args, "--security-opt", s)
	}
	for _, p := range o.Ports {
		args = append(args, "--publish", p)
	}
	if o.Network != "" {
		args = append(args, "--network", o.Network)
	}
	for _, al := range o.NetworkAliases {
		args = append(args, "--network-alias", al)
	}
	if o.AutoRemove {
		args = append(args, "--rm")
	}
	args = append(args, o.Image)
	args = append(args, tail...)
	return append(args, o.Cmd...), env, nil
}

// Create runs docker create and returns the id of the new container.
//
// Docker drops the CMD of the image whenever --entrypoint is given, even when
// the entrypoint is only changed or cleared. A caller that sets Entrypoint
// and wants the image CMD must pass it explicitly in Cmd.
func (c *Client) Create(ctx context.Context, o CreateOptions) (string, error) {
	if err := checkArg("docker create", "image", o.Image); err != nil {
		return "", err
	}
	args, env, err := createArgs(o)
	if err != nil {
		return "", err
	}
	out, stderr, err := c.doEnv(ctx, "docker create", args, env)
	if err != nil {
		return "", wrap("docker create", err, stderr)
	}
	id := strings.TrimSpace(string(out))
	if id == "" {
		return "", errors.New("docker create: no container id in the output")
	}
	return id, nil
}

// simple runs a command that takes one container id after fixed arguments.
func (c *Client) simple(ctx context.Context, op, id string, args ...string) error {
	if err := checkArg(op, "container id", id); err != nil {
		return err
	}
	_, err := c.do(ctx, op, append(args, id))
	return err
}

// NetworkCreate runs docker network create. It fails when a network with that
// name exists. Each label is "key=value" and is passed as --label.
func (c *Client) NetworkCreate(ctx context.Context, name string, labels ...string) error {
	if err := checkArg("docker network create", "network name", name); err != nil {
		return err
	}
	args := []string{"network", "create"}
	for _, l := range labels {
		if err := checkArg("docker network create", "label", l); err != nil {
			return err
		}
		args = append(args, "--label", l)
	}
	_, err := c.do(ctx, "docker network create", append(args, name))
	return err
}

// NetworkRemove runs docker network rm.
func (c *Client) NetworkRemove(ctx context.Context, name string) error {
	if err := checkArg("docker network rm", "network name", name); err != nil {
		return err
	}
	_, err := c.do(ctx, "docker network rm", []string{"network", "rm", name})
	return err
}

// Start runs docker start.
func (c *Client) Start(ctx context.Context, id string) error {
	return c.simple(ctx, "docker start", id, "start")
}

// Stop runs docker stop, waiting seconds before the container is killed.
func (c *Client) Stop(ctx context.Context, id string, seconds int) error {
	if seconds < 0 {
		return fmt.Errorf("docker stop: negative timeout %d", seconds)
	}
	return c.simple(ctx, "docker stop", id, "stop", "-t", strconv.Itoa(seconds))
}

// Kill runs docker kill.
func (c *Client) Kill(ctx context.Context, id string) error {
	return c.simple(ctx, "docker kill", id, "kill")
}

// Remove runs docker rm, with --force when force is true. The anonymous volumes of the container
// go with it (--volumes).
func (c *Client) Remove(ctx context.Context, id string, force bool) error {
	if force {
		return c.simple(ctx, "docker rm", id, "rm", "--force", "--volumes")
	}
	return c.simple(ctx, "docker rm", id, "rm", "--volumes")
}

// Running reports whether the container is running.
func (c *Client) Running(ctx context.Context, id string) (bool, error) {
	if err := checkArg("docker container inspect", "container id", id); err != nil {
		return false, err
	}
	out, err := c.do(ctx, "docker container inspect", []string{"container", "inspect", "--format", "{{.State.Running}}", id})
	if err != nil {
		return false, err
	}
	switch s := strings.TrimSpace(string(out)); s {
	case "true":
		return true, nil
	case "false":
		return false, nil
	default:
		return false, fmt.Errorf("docker container inspect %s: unexpected State.Running %q", id, s)
	}
}

// Wait blocks until the container stops and returns its exit code.
func (c *Client) Wait(ctx context.Context, id string) (int, error) {
	if err := checkArg("docker wait", "container id", id); err != nil {
		return 0, err
	}
	out, err := c.do(ctx, "docker wait", []string{"wait", id})
	if err != nil {
		return 0, err
	}
	s := strings.TrimSpace(string(out))
	code, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("docker wait %s: unexpected exit code %q", id, s)
	}
	return code, nil
}

// Exec runs cmd in the running container and returns what it wrote to
// stdout. When the command exits with a non-zero status, the error is an
// *ExitError with the exit code and the stderr of the command. When docker
// itself says that the container is not running or does not exist, the
// command never ran: the error then wraps ErrNotRunning or ErrNoContainer and
// is not an *ExitError.
func (c *Client) Exec(ctx context.Context, id string, cmd []string) ([]byte, error) {
	return c.exec(ctx, id, nil, cmd)
}

// ExecUser is Exec run as the given user (docker exec --user), such as "root"
// to read /proc of a process that belongs to another user. The user is passed
// as is: a name, a uid or user:group.
func (c *Client) ExecUser(ctx context.Context, id, user string, cmd []string) ([]byte, error) {
	if err := checkArg("docker exec", "user", user); err != nil {
		return nil, err
	}
	return c.exec(ctx, id, []string{"--user", user}, cmd)
}

// exec runs `docker exec opts... id cmd...` and classifies the failure as
// Exec documents.
func (c *Client) exec(ctx context.Context, id string, opts, cmd []string) ([]byte, error) {
	if err := checkArg("docker exec", "container id", id); err != nil {
		return nil, err
	}
	if len(cmd) == 0 {
		return nil, errors.New("docker exec: no command given")
	}
	args := append([]string{"exec"}, opts...)
	args = append(args, id)
	args = append(args, cmd...)
	stdout, stderr, err := c.r.Run(ctx, nil, args...)
	if err != nil {
		var ee *ExitError
		if errors.As(err, &ee) {
			if ee.Stderr == "" {
				ee.Stderr = string(stderr)
			}
			low := strings.ToLower(ee.Stderr)
			if strings.Contains(low, "no such container") {
				return stdout, fmt.Errorf("docker exec %s: %w: %s", id, ErrNoContainer, tailOf(ee.Stderr))
			}
			if strings.Contains(low, "container") && strings.Contains(low, "is not running") {
				return stdout, fmt.Errorf("docker exec %s: %w: %s", id, ErrNotRunning, tailOf(ee.Stderr))
			}
			return stdout, ee
		}
		return stdout, wrap("docker exec", err, stderr)
	}
	return stdout, nil
}

// networkSettingsJSON is the part of NetworkSettings that IPAddress reads.
type networkSettingsJSON struct {
	IPAddress string `json:"IPAddress"`
	Networks  map[string]struct {
		IPAddress string `json:"IPAddress"`
	} `json:"Networks"`
}

// IPAddress returns the IP address of the container: the address on the
// default bridge when it has one, otherwise the address on the first network
// (by name) that has one.
func (c *Client) IPAddress(ctx context.Context, id string) (string, error) {
	const op = "docker container inspect"
	if err := checkArg(op, "container id", id); err != nil {
		return "", err
	}
	out, err := c.do(ctx, op, []string{"container", "inspect", "--format", "{{json .NetworkSettings}}", id})
	if err != nil {
		return "", err
	}
	var ns *networkSettingsJSON
	if err := json.Unmarshal(bytes.TrimSpace(out), &ns); err != nil {
		return "", fmt.Errorf("%s %s: reading the output: %w", op, id, err)
	}
	if ns == nil {
		return "", fmt.Errorf("%s %s: no network settings", op, id)
	}
	if ns.IPAddress != "" {
		return ns.IPAddress, nil
	}
	names := make([]string, 0, len(ns.Networks))
	for n := range ns.Networks {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if ip := ns.Networks[n].IPAddress; ip != "" {
			return ip, nil
		}
	}
	return "", fmt.Errorf("%s %s: the container has no IP address", op, id)
}

// CopyFrom runs docker cp, copying containerPath of the container into the
// host directory hostDir.
func (c *Client) CopyFrom(ctx context.Context, id, containerPath, hostDir string) error {
	if err := checkArg("docker cp", "container id", id); err != nil {
		return err
	}
	if containerPath == "" || hostDir == "" {
		return errors.New("docker cp: container id, container path and host directory are all required")
	}
	// A relative host path that starts with '-' (a lone "-" means stdout) or
	// has a ':' (read as container:path) gets "./" in front.
	if !filepath.IsAbs(hostDir) && (hostDir[0] == '-' || strings.Contains(hostDir, ":")) {
		hostDir = "./" + hostDir
	}
	_, err := c.do(ctx, "docker cp", []string{"cp", id + ":" + containerPath, hostDir})
	return err
}

// CopyTar runs docker cp id:containerPath - and writes the tar stream to w.
// The stream holds the path itself (one entry named after the last element of
// the path, with its mode and, for a link, its target) and, for a directory,
// everything under it; a path that docker cannot represent in a tar, such as a
// socket, gives an empty stream. It streams when the Runner is a Streamer, so
// a writer that returns an error stops the command: that is how a caller that
// needs only the first header ends the copy early.
func (c *Client) CopyTar(ctx context.Context, id, containerPath string, w io.Writer) error {
	if err := checkArg("docker cp", "container id", id); err != nil {
		return err
	}
	if containerPath == "" {
		return errors.New("docker cp: no container path given")
	}
	args := []string{"cp", id + ":" + containerPath, "-"}
	if s, ok := c.r.(Streamer); ok {
		stderr, err := s.Stream(ctx, w, args...)
		if err != nil {
			return wrap("docker cp", err, stderr)
		}
		return nil
	}
	stdout, stderr, err := c.r.Run(ctx, nil, args...)
	if err != nil {
		return wrap("docker cp", err, stderr)
	}
	if _, err := w.Write(stdout); err != nil {
		return fmt.Errorf("docker cp: %w", err)
	}
	return nil
}

// Logs returns the output of the container: its stdout followed by its
// stderr, since docker logs writes each stream to the matching stream.
func (c *Client) Logs(ctx context.Context, id string) ([]byte, error) {
	if err := checkArg("docker logs", "container id", id); err != nil {
		return nil, err
	}
	return c.logs(ctx, "logs", id)
}

// LogsTail is Logs limited to the last lines lines (docker logs --tail).
func (c *Client) LogsTail(ctx context.Context, id string, lines int) ([]byte, error) {
	if err := checkArg("docker logs", "container id", id); err != nil {
		return nil, err
	}
	if lines < 0 {
		return nil, fmt.Errorf("docker logs: negative line count %d", lines)
	}
	return c.logs(ctx, "logs", "--tail", strconv.Itoa(lines), id)
}

func (c *Client) logs(ctx context.Context, args ...string) ([]byte, error) {
	stdout, stderr, err := c.r.Run(ctx, nil, args...)
	if err != nil {
		return nil, wrap("docker logs", err, stderr)
	}
	return append(stdout, stderr...), nil
}

// Export runs docker export and writes the filesystem tar of the container
// to w. It streams when the Runner is a Streamer.
func (c *Client) Export(ctx context.Context, id string, w io.Writer) error {
	if err := checkArg("docker export", "container id", id); err != nil {
		return err
	}
	args := []string{"export", id}
	if s, ok := c.r.(Streamer); ok {
		stderr, err := s.Stream(ctx, w, args...)
		if err != nil {
			return wrap("docker export", err, stderr)
		}
		return nil
	}
	stdout, stderr, err := c.r.Run(ctx, nil, args...)
	if err != nil {
		return wrap("docker export", err, stderr)
	}
	if _, err := w.Write(stdout); err != nil {
		return fmt.Errorf("docker export: %w", err)
	}
	return nil
}
