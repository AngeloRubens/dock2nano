package observe

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/trace"
)

const (
	tracerID = "tracer-1"
	appID    = "app-1"
	probeID  = "probe-1"
	loader   = "ld-musl-x86_64.so.1"
)

// the strace log of the scene: an entrypoint script starts the program (process 11), which opens
// its files. The line "11 execve" is where the final program starts.
const sceneTrace = `10 execve("/entry.sh", ["/entry.sh"], 0x7ffd /* 5 vars */) = 0
10 openat(AT_FDCWD, "/only/the/script", O_RDONLY) = 3
11 execve("/usr/bin/app", ["app", "--serve"], 0x7ffd /* 4 vars */) = 0
11 openat(AT_FDCWD, "/etc/app.conf", O_RDONLY) = 3
11 openat(AT_FDCWD, "/data/missing", O_RDONLY) = -1 ENOENT (No such file or directory)
11 openat(AT_FDCWD, "/proc/self/maps", O_RDONLY) = 4
11 openat(AT_FDCWD, "/lib/libc.so", O_RDONLY) = 5
11 openat(AT_FDCWD, "rel.txt", O_RDONLY) = 6
11 openat(AT_FDCWD, "/var/log/app.log", O_WRONLY) = 7
`

const tcpHeader = "  sl  local_address rem_address   st tx_queue\n"

type entry struct {
	data string
	mode os.FileMode
	link string
	dir  bool
	// zero is a file whose mode is 0000
	zero bool
	// fifo is an entry that is none of file, directory and link
	fifo bool
	// socket makes docker cp write nothing and succeed
	socket bool
	// partial is a file whose stream breaks after 3 of its 10 bytes
	partial bool
	// names are the entries below a directory (or a link, to make a stream that no docker
	// makes) that docker cp writes after it, relative to it ("libx.so", "server/libjvm.so"): each
	// one is the file the fake has under that path (a directory, a link or a file), with no data
	// when it has none. A directory with names has no "big" file.
	names []string
}

type fakeDocker struct {
	t *testing.T

	hasImage bool

	cfg *docker.ImageConfig

	traceTxt string

	files map[string]entry

	exec map[string]string

	// blockExec: a command that contains it blocks until its context is done
	blockExec string

	ip string

	logs string

	startErr map[string]error

	rmErr map[string]error

	onStart func()

	// onExec is called after ExecUser answered, with the command.
	onExec func(cmd string)

	pulled []string

	creates []docker.CreateOptions

	started []string

	stopped []string

	removed []string

	removeCtx []error

	copied []string

	bindDir string

	dirMode fs.FileMode

	listMode fs.FileMode

	listSizeAtStart int64

	// notRunning makes Running answer false for every container.
	notRunning bool
	// runningErr makes Running fail.
	runningErr error

	// waitCode is what the strace container exits with; tracedCode what the traced one exits with.
	waitCode   int
	tracedCode int

	noLoader bool

	noStrace bool

	users []string

	// cpErr makes docker cp of a path fail with this error.
	cpErr map[string]error

	// onTar runs at the start of every CopyTar, with the path.
	onTar func(p string)

	// tarStopped and tarCancelled tell, per path, that the writer of the tar was refused and
	// that its context was cancelled by then.
	tarStopped   map[string]bool
	tarCancelled map[string]bool

	// tailLines are the line counts LogsTail was asked for.
	tailLines []int

	// createErr, when set, is asked for every Create and can fail it.
	createErr func(o docker.CreateOptions) error
}

var containerName = regexp.MustCompile(`^dock2nano-[0-9a-f]{8}$`)

func (f *fakeDocker) Pull(ctx context.Context, image string) error {
	f.pulled = append(f.pulled, image)
	return nil
}

func (f *fakeDocker) HasImage(ctx context.Context, image string) (bool, error) {
	return f.hasImage, nil
}

func (f *fakeDocker) Inspect(ctx context.Context, image string) (*docker.ImageConfig, error) {
	return f.cfg, nil
}

func (f *fakeDocker) Create(ctx context.Context, o docker.CreateOptions) (string, error) {
	f.creates = append(f.creates, o)
	if f.createErr != nil {
		if err := f.createErr(o); err != nil {
			return "", err
		}
	}
	if o.Image == trace.StraceImage {
		return tracerID, nil
	}
	if o.Entrypoint != nil && len(*o.Entrypoint) == 1 && (*o.Entrypoint)[0] == passwdProbeEntrypoint {
		return probeID, nil
	}
	return appID, nil
}

func (f *fakeDocker) Start(ctx context.Context, id string) error {
	f.started = append(f.started, id)
	if err := f.startErr[id]; err != nil {
		return err
	}
	if id == appID {
		bind := f.creates[len(f.creates)-1].Binds[0]
		dir, _, _ := strings.Cut(bind, ":")
		f.bindDir = dir
		if st, err := os.Stat(dir); err == nil {
			f.dirMode = st.Mode().Perm()
		}
		if st, err := os.Stat(filepath.Join(dir, "files")); err == nil {
			f.listMode = st.Mode().Perm()
			f.listSizeAtStart = st.Size()
		}
		if err := os.WriteFile(filepath.Join(dir, "files"), []byte(f.traceTxt), 0666); err != nil {
			f.t.Fatal(err)
		}
		if f.onStart != nil {
			f.onStart()
		}
	}
	return nil
}

func (f *fakeDocker) Stop(ctx context.Context, id string, seconds int) error {
	f.stopped = append(f.stopped, id)
	return nil
}

func (f *fakeDocker) Remove(ctx context.Context, id string, force bool) error {
	f.removed = append(f.removed, id)
	f.removeCtx = append(f.removeCtx, ctx.Err())
	return f.rmErr[id]
}

func (f *fakeDocker) Running(ctx context.Context, id string) (bool, error) {
	if f.runningErr != nil {
		return false, f.runningErr
	}
	return !f.notRunning, nil
}

func (f *fakeDocker) Wait(ctx context.Context, id string) (int, error) {
	if id == tracerID {
		return f.waitCode, nil
	}
	return f.tracedCode, nil
}

func (f *fakeDocker) ExecUser(ctx context.Context, id, user string, cmd []string) ([]byte, error) {
	f.users = append(f.users, user)
	if f.blockExec != "" && strings.Contains(strings.Join(cmd, " "), f.blockExec) {
		// a command that never ends (head on a FIFO): only the context stops it
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if f.onExec != nil {
		defer f.onExec(strings.Join(cmd, " "))
	}
	if v, ok := f.exec[strings.Join(cmd, " ")]; ok {
		return []byte(v), nil
	}
	return nil, errors.New("fake exec: no answer for " + strings.Join(cmd, " "))
}

// CopyFrom is only used for the strace container.
func (f *fakeDocker) CopyFrom(ctx context.Context, id, containerPath, hostDir string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if id != tracerID {
		f.t.Errorf("CopyFrom of %s %s", id, containerPath)
		return errors.New("unexpected CopyFrom")
	}
	out := filepath.Join(hostDir, "out")
	if err := os.MkdirAll(out, 0755); err != nil {
		return err
	}
	for _, name := range []string{"strace", loader} {
		if (name == "strace" && f.noStrace) || (name == loader && f.noLoader) {
			continue
		}
		if err := os.WriteFile(filepath.Join(out, name), []byte("x"), 0755); err != nil {
			return err
		}
	}
	return nil
}

// CopyTar writes what docker cp id:path - writes: one entry named after the last element.
func (f *fakeDocker) CopyTar(ctx context.Context, id, containerPath string, w io.Writer) error {
	f.copied = append(f.copied, containerPath)
	if f.onTar != nil {
		f.onTar(containerPath)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := f.cpErr[containerPath]; err != nil {
		return err
	}
	e, ok := f.files[containerPath]
	if !ok {
		return errors.New("docker cp: exit status 1: Error response from daemon: Could not find the file " + containerPath + " in container " + id)
	}
	name := path.Base(containerPath)
	tw := tar.NewWriter(w)
	switch {
	case e.socket:
		return nil
	case e.link != "":
		if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeSymlink, Name: name, Linkname: e.link, Mode: 0777}); err != nil {
			return err
		}
		if err := f.writeNames(tw, containerPath, name, e); err != nil {
			return err
		}
	case e.dir && len(e.names) > 0:
		if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: name + "/", Mode: 0755}); err != nil {
			return err
		}
		if err := f.writeNames(tw, containerPath, name, e); err != nil {
			return err
		}
	case e.fifo:
		if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeFifo, Name: name, Mode: 0644}); err != nil {
			return err
		}
	case e.dir:
		// a write that fails after the first header means the reader went away
		refused := func(err error) error {
			if f.tarStopped == nil {
				f.tarStopped = map[string]bool{}
				f.tarCancelled = map[string]bool{}
			}
			f.tarStopped[containerPath] = true
			f.tarCancelled[containerPath] = ctx.Err() != nil
			return err
		}
		if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: name + "/", Mode: 0755}); err != nil {
			return err
		}
		// what is in the directory: more than the pipe holds, so the writer blocks until the
		// reader goes away
		const size = 8 << 20
		if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: name + "/big", Mode: 0644, Size: size}); err != nil {
			return refused(err)
		}
		chunk := make([]byte, 64<<10)
		for n := 0; n < size; n += len(chunk) {
			if _, err := tw.Write(chunk); err != nil {
				return refused(err)
			}
		}
	case e.partial:
		if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: name, Mode: 0644, Size: 10}); err != nil {
			return err
		}
		if _, err := tw.Write([]byte("abc")); err != nil {
			return err
		}
		return errors.New("connection lost")
	default:
		mode := e.mode
		if mode == 0 && !e.zero {
			mode = 0644
		}
		if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: name, Mode: int64(mode), Size: int64(len(e.data))}); err != nil {
			return err
		}
		if _, err := tw.Write([]byte(e.data)); err != nil {
			return err
		}
	}
	return tw.Close()
}

// writeNames writes the entries of e.names, below the name of the path in the tar.
func (f *fakeDocker) writeNames(tw *tar.Writer, containerPath, name string, e entry) error {
	for _, n := range e.names {
		c, ok := f.files[path.Join(containerPath, n)]
		if !ok {
			continue
		}
		h := &tar.Header{Name: path.Join(name, n), Mode: 0644}
		switch {
		case c.link != "":
			h.Typeflag, h.Linkname = tar.TypeSymlink, c.link
		case c.dir:
			h.Typeflag, h.Name, h.Mode = tar.TypeDir, h.Name+"/", 0755
		default:
			h.Typeflag, h.Size = tar.TypeReg, int64(len(c.data))
		}
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		if h.Typeflag == tar.TypeReg {
			if _, err := tw.Write([]byte(c.data)); err != nil {
				return err
			}
		}
	}
	return nil
}

func (f *fakeDocker) LogsTail(ctx context.Context, id string, lines int) ([]byte, error) {
	f.tailLines = append(f.tailLines, lines)
	all := strings.Split(strings.TrimRight(f.logs, "\n"), "\n")
	if len(all) > lines {
		all = all[len(all)-lines:]
	}
	return []byte(strings.Join(all, "\n")), nil
}

func (f *fakeDocker) IPAddress(ctx context.Context, id string) (string, error) {
	return f.ip, nil
}

type fakeClock struct {
	t      time.Time
	sleeps int
}

func (c *fakeClock) now() time.Time { return c.t }

func (c *fakeClock) sleep(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.t = c.t.Add(d)
	c.sleeps++
	return nil
}

type fakeProber struct {
	urls []string
	// hosts are the Host values that came with each question ("" when none).
	hosts []string
	// limits are the time left that the context of each question had.
	limits []time.Duration
	// reply, when set, gives the status and the body of the answer to a url.
	reply func(url string) (int, string)
}

func (p *fakeProber) Get(ctx context.Context, url, host string) (int, []byte, error) {
	p.urls = append(p.urls, url)
	p.hosts = append(p.hosts, host)
	if dl, ok := ctx.Deadline(); ok {
		p.limits = append(p.limits, time.Until(dl))
	}
	if p.reply != nil {
		status, body := p.reply(url)
		return status, []byte(body), nil
	}
	return 200, nil, nil
}

type scene struct {
	d     *fakeDocker
	clock *fakeClock
	probe *fakeProber
	o     Options
	start time.Time
	tmp   string
}

func newScene(t *testing.T) *scene {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	clock := &fakeClock{t: start}
	probe := &fakeProber{}
	d := &fakeDocker{t: t}
	d.cfg = &docker.ImageConfig{ID: "sha256:abc", Entrypoint: []string{"/entry.sh"}, Cmd: []string{"--serve"}, WorkingDir: "/app", Env: []string{"PATH=/usr/bin", "HOME=/root"}, OS: "linux"}
	d.traceTxt = sceneTrace
	d.files = map[string]entry{}
	d.files["/etc/app.conf"] = entry{data: "port=80\n"}
	d.files["/lib/libc.so"] = entry{link: "libc.so.6"}
	d.files["/lib/libc.so.6"] = entry{data: "libc", mode: 0755}
	d.files["/app/rel.txt"] = entry{data: "relative"}
	d.files["/usr/bin/app"] = entry{data: "#!/bin/sh\necho hi\n", mode: 0755}
	d.files["/var/log/app.log"] = entry{link: "/dev/stderr"}
	d.files["/bin/sh"] = entry{data: "shell", mode: 0755}
	d.files["/only/the/script"] = entry{data: "must not be copied"}
	d.exec = map[string]string{}
	d.exec["cat /proc/net/tcp"] = tcpHeader
	d.exec["cat /proc/net/tcp6"] = tcpHeader
	d.exec["cat /proc/11/cmdline"] = "app\x00--serve\x00"
	d.exec["cat /proc/11/environ"] = "A=1\x00HOSTNAME=abc\x00PATH=/usr/bin\x00_=/x\x00"
	d.exec["readlink /proc/11/cwd"] = "/srv\n"
	d.exec["readlink /proc/11/exe"] = "/usr/bin/app\n"
	d.exec["cat /proc/11/status"] = statusText(999, 999)
	d.ip = "172.17.0.2"
	o := Options{Image: "img:1", Pull: true, Probe: probe, now: clock.now, sleep: clock.sleep}
	return &scene{d: d, clock: clock, probe: probe, o: o, start: start, tmp: tmp}
}

func (s *scene) observe(t *testing.T, ctx context.Context) (*Result, error) {
	t.Helper()
	return Observe(ctx, s.d, s.o)
}

// tree lists the files and links under dir, as slash paths relative to it.
func tree(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !e.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return out
}

func equal(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\n got %#v\nwant %#v", what, got, want)
	}
}

func TestObserveSuccess(t *testing.T) {
	s := newScene(t)
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}

	equal(t, "pulled", s.d.pulled, []string{"img:1", trace.StraceImage})

	// the traced container, exactly
	if len(s.d.creates) != 2 {
		t.Fatalf("created %d containers, want 2", len(s.d.creates))
	}
	equal(t, "tracer container image", s.d.creates[0].Image, trace.StraceImage)
	equal(t, "tracer container cmd", s.d.creates[0].Cmd[:2], []string{"sh", "-c"})
	wrapped := []string{
		"/.ops-trace/out/" + loader, "--library-path", "/.ops-trace/out", "/.ops-trace/out/strace",
		"-f", "-q", "-s", "131072", "-e", "trace=" + trace.TraceSet, "-e", "signal=none",
		"-o", "/.ops-trace/files", "--",
		"/entry.sh", "--serve",
	}
	if !containerName.MatchString(s.d.creates[1].Name) || s.d.creates[0].Name == s.d.creates[1].Name {
		t.Errorf("container names %q and %q", s.d.creates[0].Name, s.d.creates[1].Name)
	}
	equal(t, "tracer container labels", s.d.creates[0].Labels, []string{"dock2nano=1"})
	want := docker.CreateOptions{
		Name:        s.d.creates[1].Name,
		Labels:      []string{"dock2nano=1"},
		Image:       "img:1",
		Entrypoint:  &wrapped,
		User:        "0",
		Binds:       []string{s.d.bindDir + ":/.ops-trace", s.d.bindDir + "/out:/.ops-trace/out:ro"},
		CapAdd:      []string{"SYS_PTRACE"},
		SecurityOpt: []string{"seccomp=unconfined"},
	}
	equal(t, "traced container options", s.d.creates[1], want)
	if s.d.bindDir == "" {
		t.Fatal("the traced container was never started")
	}

	// the tracer directory as the program sees it
	equal(t, "tracer dir mode", s.d.dirMode, fs.FileMode(0700))
	equal(t, "trace file mode", s.d.listMode, fs.FileMode(0600))
	equal(t, "trace file size at start", s.d.listSizeAtStart, int64(0))
	if _, err := os.Stat(s.d.bindDir); !os.IsNotExist(err) {
		t.Errorf("the tracer directory is still there: %v", err)
	}

	// both containers are removed, the traced one stopped first, with a context that was alive
	equal(t, "started", s.d.started, []string{tracerID, appID})
	equal(t, "stopped", s.d.stopped, []string{appID})
	equal(t, "removed", s.d.removed, []string{tracerID, appID})

	// only the files of the trace after the final program started, plus the interpreter
	equal(t, "copied", s.d.copied, []string{
		"/app/rel.txt", "/etc/app.conf", "/lib/libc.so", "/usr/bin/app", "/var/log/app.log",
		"/app", "/etc", "/lib", "/usr", "/usr/bin", "/var", "/var/log", "/lib/libc.so.6",
		"/bin/sh", "/bin",
	})
	equal(t, "sysroot files", tree(t, res.Sysroot), []string{
		"app/rel.txt", "bin/sh", "etc/app.conf", "etc/hostname", "etc/hosts", "lib/libc.so", "lib/libc.so.6", "usr/bin/app", "var/log/app.log",
	})
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(res.Sysroot, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	equal(t, "a relative link reads as its target", read("lib/libc.so"), "libc")
	equal(t, "console link is empty", read("var/log/app.log"), "")
	equal(t, "relative path read against the start directory of the container", read("app/rel.txt"), "relative")
	// a relative link stays a link, with the text it had: its target is found beside the file it
	// really is
	if text, err := os.Readlink(filepath.Join(res.Sysroot, "lib/libc.so")); err != nil || text != "libc.so.6" {
		t.Errorf("lib/libc.so is not a link to libc.so.6: %q %v", text, err)
	}
	// an absolute link is not kept: it names a path of the machine that builds the image
	if st, err := os.Lstat(filepath.Join(res.Sysroot, "var/log/app.log")); err != nil || st.Mode()&os.ModeSymlink != 0 {
		t.Errorf("var/log/app.log is a link: %v %v", st, err)
	}
	// the package has a machine name of its own: the default one, as no service name was given
	equal(t, "hostname made", res.HostnameMade, "dock2nano")
	equal(t, "etc/hostname", read("etc/hostname"), "dock2nano\n")

	// the program and its command line come from /proc
	equal(t, "program", res.Program, "/usr/bin/app")
	equal(t, "argv", res.Argv, []string{"app", "--serve"})
	equal(t, "env", res.Env, []string{"A=1", "PATH=/usr/bin"})
	equal(t, "created at run time", res.CreatedAtRuntime, []string(nil))
	equal(t, "children", res.Children, 0)
	equal(t, "child calls", res.ChildCalls, []string(nil))
	// every read of /proc and of the tables is made as root
	for _, u := range s.d.users {
		if u != "root" {
			t.Errorf("exec as %q, want root", u)
		}
	}
	if len(s.d.users) == 0 {
		t.Error("nothing was read through exec")
	}
	// the modes of the carried files: exec bits stay, owner read and write are added
	for name, want := range map[string]fs.FileMode{"usr/bin/app": 0755, "lib/libc.so.6": 0755, "etc/app.conf": 0644} {
		st, err := os.Stat(filepath.Join(res.Sysroot, name))
		if err != nil {
			t.Fatal(err)
		}
		equal(t, "mode of "+name, st.Mode().Perm(), want)
	}
	// /proc says /srv, where the program is when it is read; it started in /app, the directory of the image
	equal(t, "working dir", res.WorkingDir, "/app")
	equal(t, "configuration files", res.ConfigurationFiles, []string{"/etc/app.conf"})
	equal(t, "image", res.Image, s.d.cfg)
	equal(t, "exposed ports", res.ExposedPorts, []int(nil))
	equal(t, "warnings", res.Warnings, []string(nil))

	// the sysroot is the only thing left in the temporary directory
	entries, _ := os.ReadDir(s.tmp)
	if len(entries) != 1 || filepath.Join(s.tmp, entries[0].Name()) != res.Sysroot {
		t.Errorf("temporary directory holds %v, want only the sysroot %s", entries, res.Sysroot)
	}
}

func TestObserveProgramFromProcExe(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt += `11 openat(AT_FDCWD, "/usr/bin/app-real", O_RDONLY) = 8` + "\n"
	s.d.files["/usr/bin/app-real"] = entry{data: "real", mode: 0755}
	s.d.exec["readlink /proc/11/exe"] = "/usr/bin/app-real\n"
	s.d.exec["cat /proc/11/cmdline"] = "app\x00-v\x00"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// the file is the one /proc says, the command line the one execve was given
	equal(t, "program", res.Program, "/usr/bin/app-real")
	equal(t, "argv", res.Argv, []string{"app", "--serve"})
	equal(t, "warnings", res.Warnings, []string{
		`the command line in /proc ["app" "-v"] differs from the one execve was given ["app" "--serve"]: the one execve was given is used`,
	})
}

// A message quotes at most a part of a long command line: an argument can be close to 128 KB.
func TestMessagesShortenALongCommandLine(t *testing.T) {
	long := strings.Repeat("a", 100000)
	check := func(t *testing.T, warnings []string, said string) {
		t.Helper()
		if len(warnings) != 1 || !strings.Contains(warnings[0], said) {
			t.Fatalf("warnings: %d, want one that says %q", len(warnings), said)
		}
		if n := len(warnings[0]); n > 6000 || !strings.Contains(warnings[0], "bytes in all)") {
			t.Errorf("the warning has %d bytes", n)
		}
	}
	t.Run("differs", func(t *testing.T) {
		s := newScene(t)
		s.d.exec["cat /proc/11/cmdline"] = "app\x00" + long + "\x00"
		res, err := s.observe(t, context.Background())
		if err != nil {
			t.Fatal(err)
		}
		check(t, res.Warnings, "differs from the one execve was given")
	})
	t.Run("shebang", func(t *testing.T) {
		s := newScene(t)
		s.d.traceTxt = strings.Replace(sceneTrace, `"/usr/bin/app", ["app", "--serve"]`, `"/usr/local/bin/tool", ["tool", "`+long+`"]`, 1)
		s.d.files["/usr/local/bin/tool"] = entry{data: "#!/usr/bin/python3\n", mode: 0755}
		s.d.files["/usr/bin/python3"] = entry{data: "py", mode: 0755}
		s.d.exec["cat /proc/11/cmdline"] = "/usr/bin/python3\x00/usr/local/bin/tool\x00" + long + "\x00"
		res, err := s.observe(t, context.Background())
		if err != nil {
			t.Fatal(err)
		}
		check(t, res.Warnings, "started through a shebang")
		equal(t, "argv", res.Argv, []string{"/usr/bin/python3", "/usr/local/bin/tool", long})
	})
	t.Run("own title", func(t *testing.T) {
		s := newScene(t)
		s.d.traceTxt = strings.Replace(sceneTrace, `"/usr/bin/app", ["app", "--serve"]`, `"/usr/local/bundle/bin/puma", ["puma", "`+long+`"]`, 1)
		s.d.files["/usr/local/bundle/bin/puma"] = entry{data: "#!/usr/local/bin/ruby\n", mode: 0755}
		s.d.files["/usr/local/bin/ruby"] = entry{data: "rb", mode: 0755}
		s.d.exec["readlink /proc/11/exe"] = "/usr/local/bin/ruby\n"
		s.d.exec["cat /proc/11/cmdline"] = "puma 6.4.0\x00\x00"
		s.d.exec["head -c 256 /usr/local/bundle/bin/puma"] = "#!/usr/local/bin/ruby\n"
		res, err := s.observe(t, context.Background())
		if err != nil {
			t.Fatal(err)
		}
		check(t, res.Warnings, "sets its own process title")
	})
}

func TestShortTextCutsOnARune(t *testing.T) {
	short := strings.Repeat("a", 2000)
	equal(t, "short", ShortText(short), short)
	equal(t, "long", ShortText("a"+strings.Repeat("\u00e9", 1500)), "a"+strings.Repeat("\u00e9", 999)+" ... (3001 bytes in all)")
}

func TestObserveShebangUsesTheCommandLineOfProc(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt = strings.Replace(sceneTrace, `"/usr/bin/app", ["app", "--serve"]`, `"/usr/local/bin/gunicorn", ["gunicorn", "-k", "w", "app.main:app"]`, 1)
	s.d.files["/usr/local/bin/gunicorn"] = entry{data: "#!/usr/local/bin/python3.9\n", mode: 0755}
	s.d.files["/usr/local/bin/python3.9"] = entry{data: "py", mode: 0755}
	s.d.exec["readlink /proc/11/exe"] = "/usr/local/bin/python3.9\n"
	s.d.exec["cat /proc/11/cmdline"] = "/usr/local/bin/python3.9\x00/usr/local/bin/gunicorn\x00-k\x00w\x00app.main:app\x00"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "program", res.Program, "/usr/local/bin/python3.9")
	equal(t, "argv", res.Argv, []string{"/usr/local/bin/python3.9", "/usr/local/bin/gunicorn", "-k", "w", "app.main:app"})
	equal(t, "warnings", res.Warnings, []string{
		`the program was started through a shebang: the command line of /proc ["/usr/local/bin/python3.9" "/usr/local/bin/gunicorn" "-k" "w" "app.main:app"] is used, not the one execve was given ["gunicorn" "-k" "w" "app.main:app"]`,
	})
}

func TestObserveShebangNeedsTheScriptToBeArgvZero(t *testing.T) {
	s := newScene(t)
	// same shape as a shebang, but the element after the leading one is not the script of argv[0]
	s.d.exec["cat /proc/11/cmdline"] = "/usr/bin/other\x00helper\x00--serve\x00"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "argv", res.Argv, []string{"app", "--serve"})
	equal(t, "warnings", res.Warnings, []string{
		`the command line in /proc ["/usr/bin/other" "helper" "--serve"] differs from the one execve was given ["app" "--serve"]: the one execve was given is used`,
	})
}

func TestObserveShebangWithAnInterpreterArgument(t *testing.T) {
	s := newScene(t)
	// #!/usr/bin/python3 -u: the kernel puts the interpreter, its argument, then the script
	s.d.traceTxt = strings.Replace(sceneTrace, `"/usr/bin/app", ["app", "--serve"]`, `"/usr/local/bin/tool", ["tool", "--x"]`, 1)
	s.d.files["/usr/local/bin/tool"] = entry{data: "#!/usr/bin/python3 -u\n", mode: 0755}
	s.d.files["/usr/bin/python3"] = entry{data: "py", mode: 0755}
	s.d.exec["cat /proc/11/cmdline"] = "/usr/bin/python3\x00-u\x00/usr/local/bin/tool\x00--x\x00"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "argv", res.Argv, []string{"/usr/bin/python3", "-u", "/usr/local/bin/tool", "--x"})
}

func TestObserveShebangScriptIsTheFileOfExecveNotArgvZero(t *testing.T) {
	s := newScene(t)
	// execve("/app/run.sh", ["myapp", "--x"]): the kernel writes /app/run.sh, not myapp
	s.d.traceTxt = strings.Replace(sceneTrace, `"/usr/bin/app", ["app", "--serve"]`, `"/app/run.sh", ["myapp", "--x"]`, 1)
	s.d.files["/app/run.sh"] = entry{data: "#!/bin/sh\n", mode: 0755}
	s.d.files["/bin/sh"] = entry{data: "sh", mode: 0755}
	s.d.exec["cat /proc/11/cmdline"] = "/bin/sh\x00/app/run.sh\x00--x\x00"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "argv", res.Argv, []string{"/bin/sh", "/app/run.sh", "--x"})
}

// scriptWithChild is the scene where the program of the first choice is a script and a process it
// started runs java
func scriptWithChild(s *scene, script, proc string) {
	s.d.traceTxt = strings.Replace(sceneTrace, `"/usr/bin/app", ["app", "--serve"]`, `"`+script+`", ["`+script+`", "--x"]`, 1)
	s.d.traceTxt += "11 clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD, child_tidptr=0x7f00) = 12\n"
	s.d.traceTxt += `12 execve("/usr/bin/java", ["java", "-jar", "x.jar"], 0x7ffd /* 3 vars */) = 0` + "\n"
	s.d.files[script] = entry{data: "#!" + strings.SplitN(proc, "\x00", 2)[0] + "\n", mode: 0755}
	s.d.files["/usr/bin/java"] = entry{data: "java", mode: 0755}
	s.d.exec["cat /proc/11/cmdline"] = proc
	s.d.exec["cat /proc/12/cmdline"] = "java\x00-jar\x00x.jar\x00"
	s.d.exec["cat /proc/12/environ"] = "A=1\x00"
	s.d.exec["readlink /proc/12/cwd"] = "/srv\n"
	s.d.exec["readlink /proc/12/exe"] = "/usr/bin/java\n"
	s.d.exec["cat /proc/12/status"] = statusText(999, 999)
}

func TestObserveShellScriptProgramIsReplacedByItsChild(t *testing.T) {
	s := newScene(t)
	scriptWithChild(s, "/app/run.sh", "/bin/bash\x00/app/run.sh\x00--x\x00")
	s.d.files["/bin/bash"] = entry{data: "bash", mode: 0755}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "program", res.Program, "/usr/bin/java")
	equal(t, "argv", res.Argv, []string{"java", "-jar", "x.jar"})
	note := "the program started was the shell script /app/run.sh (interpreter /bin/bash); the process it ran, /usr/bin/java, is taken instead; what the script ran besides it is not run"
	if !slices.Contains(res.Warnings, note) {
		t.Errorf("warnings %q lack %q", res.Warnings, note)
	}
	// the script is replaced: the shebang warning about it would be stale
	for _, w := range res.Warnings {
		if strings.Contains(w, "the program was started through a shebang") {
			t.Errorf("stale shebang warning for the replaced script: %q", w)
		}
	}
}

func TestObserveShebangPythonScriptIsNotReplacedByItsChild(t *testing.T) {
	s := newScene(t)
	scriptWithChild(s, "/usr/local/bin/tool", "/usr/local/bin/python3.9\x00/usr/local/bin/tool\x00--x\x00")
	s.d.files["/usr/local/bin/python3.9"] = entry{data: "py", mode: 0755}
	s.d.exec["readlink /proc/11/exe"] = "/usr/local/bin/python3.9\n"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "program", res.Program, "/usr/local/bin/python3.9")
	for _, w := range res.Warnings {
		if strings.Contains(w, "the program started was the shell script") {
			t.Errorf("a python script was taken for a shell script: %q", w)
		}
	}
	// the program is kept: its shebang warning stays
	shebang := `the program was started through a shebang: the command line of /proc ["/usr/local/bin/python3.9" "/usr/local/bin/tool" "--x"] is used, not the one execve was given ["/usr/local/bin/tool" "--x"]`
	if !slices.Contains(res.Warnings, shebang) {
		t.Errorf("warnings %q lack %q", res.Warnings, shebang)
	}
}

func TestObserveTrailingEmptyArgumentIsNotADifference(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt = strings.Replace(sceneTrace, `"/usr/bin/app", ["app", "--serve"]`, `"/usr/bin/app", ["app", "--serve", ""]`, 1)
	s.d.exec["cat /proc/11/cmdline"] = "app\x00--serve\x00\x00"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "warnings", res.Warnings, []string(nil))
}

func TestObserveNginxRewritesItsCommandLine(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt = strings.Replace(sceneTrace, `"/usr/bin/app", ["app", "--serve"]`, `"/usr/sbin/nginx", ["nginx", "-g", "daemon off;"]`, 1)
	s.d.files["/usr/sbin/nginx"] = entry{data: "nginx", mode: 0755}
	s.d.exec["cat /proc/11/cmdline"] = "nginx: master process nginx -g daemon off;\x00\x00\x00"
	s.d.exec["readlink /proc/11/exe"] = "/usr/sbin/nginx\n"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "program", res.Program, "/usr/sbin/nginx")
	equal(t, "argv", res.Argv, []string{"nginx", "-g", "daemon off;"})
	equal(t, "warnings", res.Warnings, []string{
		`the command line in /proc ["nginx: master process nginx -g daemon off;"] differs from the one execve was given ["nginx" "-g" "daemon off;"]: the one execve was given is used`,
	})
}

func TestObserveUserOfTheImageRunsTheProgram(t *testing.T) {
	for _, tc := range []struct {
		user string
		want []string
	}{
		{"app:staff", []string{"-u", "app", "--"}},
		{"app", []string{"-u", "app", "--"}},
		{"", []string{"--"}},
		{"root", []string{"--"}},
		{"0", []string{"--"}},
		{"0:0", []string{"--"}},
	} {
		s := newScene(t)
		s.d.cfg.User = tc.user
		if _, err := s.observe(t, context.Background()); err != nil {
			t.Fatal(err)
		}
		wrapped := trace.WrapCommandAs(trace.TraceMount, loader, strings.Split(tc.user, ":")[0], []string{"/entry.sh", "--serve"})
		if tc.want[0] == "--" {
			wrapped = trace.WrapCommandAs(trace.TraceMount, loader, "", []string{"/entry.sh", "--serve"})
		}
		got := s.d.creates[len(s.d.creates)-1]
		equal(t, "entrypoint for user "+tc.user, *got.Entrypoint, wrapped)
		equal(t, "container user for "+tc.user, got.User, "0")
		if tc.want[0] == "-u" && !strings.Contains(strings.Join(*got.Entrypoint, " "), " -u app -- ") {
			t.Errorf("user %q: no -u app in %q", tc.user, *got.Entrypoint)
		}
		if tc.want[0] == "--" && slices.Contains(*got.Entrypoint, "-u") {
			t.Errorf("user %q: -u in %q", tc.user, *got.Entrypoint)
		}
	}
}

func TestObserveTargetExecutableAndArgs(t *testing.T) {
	s := newScene(t)
	s.o.TargetExecutable = "/usr/bin/app"
	s.o.Args = []string{"-x", "1"}
	s.o.Env = []string{"K=V"}
	s.o.WorkingDir = "/w"
	if _, err := s.observe(t, context.Background()); err != nil {
		t.Fatal(err)
	}
	got := *s.d.creates[1].Entrypoint
	equal(t, "wrapped program", got[len(got)-3:], []string{"/usr/bin/app", "-x", "1"})
	equal(t, "env", s.d.creates[1].Env, []string{"K=V"})
	equal(t, "working dir", s.d.creates[1].WorkingDir, "/w")
}

// wrappedArgv returns the program argv inside the entrypoint of the traced container.
func wrappedArgv(t *testing.T, s *scene, argv []string) []string {
	t.Helper()
	return trace.WrapCommandAs(trace.TraceMount, loader, "", argv)
}

func TestObserveCommandOverrides(t *testing.T) {
	empty := []string{}
	for _, tc := range []struct {
		name       string
		entrypoint *[]string
		cmd        []string
		args       []string
		want       []string
	}{
		{"image entrypoint and cmd", nil, nil, nil, []string{"/entry.sh", "--serve"}},
		{"entrypoint replaces and drops the image cmd", &[]string{"/usr/bin/app"}, nil, nil, []string{"/usr/bin/app"}},
		{"empty entrypoint clears it and drops the image cmd", &empty, []string{"/usr/bin/app", "-x"}, nil, []string{"/usr/bin/app", "-x"}},
		{"cmd replaces the image cmd, entrypoint kept", nil, []string{"--other"}, nil, []string{"/entry.sh", "--other"}},
		{"entrypoint and cmd both set", &[]string{"/usr/bin/app", "-a"}, []string{"-b"}, nil, []string{"/usr/bin/app", "-a", "-b"}},
		{"args last", &[]string{"/usr/bin/app"}, []string{"-b"}, []string{"-z"}, []string{"/usr/bin/app", "-b", "-z"}},
		{"args last after the image command", nil, nil, []string{"-z"}, []string{"/entry.sh", "--serve", "-z"}},
	} {
		s := newScene(t)
		s.o.Entrypoint = tc.entrypoint
		s.o.Cmd = tc.cmd
		s.o.Args = tc.args
		_, err := s.observe(t, context.Background())
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		equal(t, tc.name+": traced entrypoint", *s.d.creates[1].Entrypoint, wrappedArgv(t, s, tc.want))
	}
}

func TestObserveEmptyEntrypointWithoutCmdStartsNothing(t *testing.T) {
	s := newScene(t)
	s.o.Entrypoint = &[]string{}
	if _, err := s.observe(t, context.Background()); err == nil || !strings.Contains(err.Error(), "starts nothing") {
		t.Fatalf("err = %v, want it to say the image starts nothing", err)
	}
}

func TestObserveEnvReplacesTheVariableOfTheImage(t *testing.T) {
	got := mergeEnv([]string{"PATH=/usr/bin", "HOME=/root"}, []string{"HOME=/h", "NEW=1"})
	equal(t, "merged env", got, []string{"PATH=/usr/bin", "HOME=/h", "NEW=1"})

	s := newScene(t)
	s.o.Env = []string{"HOME=/h", "NEW=1"}
	if _, err := s.observe(t, context.Background()); err != nil {
		t.Fatal(err)
	}
	// docker create applies the same rule: it is given only the entries of the options
	equal(t, "env given to create", s.d.creates[1].Env, []string{"HOME=/h", "NEW=1"})
}

func TestObserveTimeoutEndsTheWatch(t *testing.T) {
	s := newScene(t)
	s.o.Seconds = 7
	if _, err := s.observe(t, context.Background()); err != nil {
		t.Fatal(err)
	}
	// polls at 0, 2, 4, 6 seconds; at 8 the time is up
	equal(t, "sleeps", s.clock.sleeps, 4)
	equal(t, "clock", s.clock.t, s.start.Add(8*time.Second))
}

func TestObserveDefaultSeconds(t *testing.T) {
	s := newScene(t)
	if _, err := s.observe(t, context.Background()); err != nil {
		t.Fatal(err)
	}
	equal(t, "clock", s.clock.t, s.start.Add(30*time.Second))
}

func TestObserveProbesEveryPortOnceAndStopsEarly(t *testing.T) {
	s := newScene(t)
	s.d.cfg.ExposedPorts = []string{"80/tcp", "53/udp", "8080/tcp"}
	// 0x1F90 is 8080: listening, and also exposed, so asked once
	s.d.exec["cat /proc/net/tcp"] = tcpHeader + "   0: 00000000:1F90 00000000:0000 0A 00000000:00000000\n" +
		"   1: 00000000:0016 00000000:0000 01 00000000:00000000\n"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "urls", s.probe.urls, []string{"http://172.17.0.2:8080/", "http://172.17.0.2:80/"})
	equal(t, "exposed ports", res.ExposedPorts, []int{80, 8080})
	// asked at 0s, the list stopped growing at 0s: the watch ends at the first poll after 10s
	equal(t, "clock", s.clock.t, s.start.Add(12*time.Second))
}

func TestObserveWithoutAddressWarns(t *testing.T) {
	s := newScene(t)
	s.d.cfg.ExposedPorts = []string{"80/tcp"}
	s.o.Seconds = 3
	s.d.ip = ""
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "urls", s.probe.urls, []string(nil))
	equal(t, "warnings", len(res.Warnings), 2)
	if !strings.Contains(res.Warnings[0], "no address") {
		t.Errorf("warnings = %q", res.Warnings)
	}
	equal(t, "port warning", res.Warnings[1], "port 80 could not be asked for /: no address for the container")
}

func TestObserveStartFailureRemovesBoth(t *testing.T) {
	s := newScene(t)
	s.d.startErr = map[string]error{appID: errors.New("boom")}
	res, err := s.observe(t, context.Background())
	if err == nil || res != nil {
		t.Fatalf("res = %v, err = %v", res, err)
	}
	if !strings.Contains(err.Error(), "starting the traced container") || !strings.Contains(err.Error(), "boom") {
		t.Errorf("error = %v", err)
	}
	equal(t, "removed", s.d.removed, []string{tracerID, appID})
	equal(t, "stopped", s.d.stopped, []string{appID})
	entries, _ := os.ReadDir(s.tmp)
	if len(entries) != 0 {
		t.Errorf("temporary directory still holds %v", entries)
	}
}

func TestObserveTracerStartFailure(t *testing.T) {
	s := newScene(t)
	s.d.startErr = map[string]error{tracerID: errors.New("no strace")}
	_, err := s.observe(t, context.Background())
	if err == nil || !strings.Contains(err.Error(), "starting the strace container") {
		t.Fatalf("err = %v", err)
	}
	equal(t, "removed", s.d.removed, []string{tracerID})
	entries, _ := os.ReadDir(s.tmp)
	if len(entries) != 0 {
		t.Errorf("temporary directory still holds %v", entries)
	}
}

func TestObserveCancelledContextCleansUpWithFreshContext(t *testing.T) {
	s := newScene(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.d.onStart = cancel
	res, err := s.observe(t, ctx)
	if res != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("res = %v, err = %v", res, err)
	}
	if !strings.Contains(err.Error(), "watching the traced container") {
		t.Errorf("error does not name the step: %v", err)
	}
	equal(t, "removed", s.d.removed, []string{tracerID, appID})
	// ctx was cancelled, the contexts used for removal were not
	equal(t, "context errors at removal", s.d.removeCtx, []error{nil, nil})
	equal(t, "stopped", s.d.stopped, []string{appID})
	entries, _ := os.ReadDir(s.tmp)
	if len(entries) != 0 {
		t.Errorf("temporary directory still holds %v", entries)
	}
}

func TestObserveNoProgramStarted(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt = ""
	s.d.logs = "exec format error"
	_, err := s.observe(t, context.Background())
	if err == nil || !strings.Contains(err.Error(), "started no program") || !strings.Contains(err.Error(), "exec format error") {
		t.Fatalf("err = %v", err)
	}
	equal(t, "removed", s.d.removed, []string{tracerID, appID})
}

func TestObserveCleanupErrorIsAWarning(t *testing.T) {
	s := newScene(t)
	s.d.rmErr = map[string]error{appID: errors.New("busy")}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "removing container app-1") || !strings.Contains(res.Warnings[0], "busy") {
		t.Errorf("warnings = %q", res.Warnings)
	}
}

func TestObserveCleanupErrorJoinsTheError(t *testing.T) {
	s := newScene(t)
	s.d.startErr = map[string]error{appID: errors.New("boom")}
	s.d.rmErr = map[string]error{appID: errors.New("busy")}
	_, err := s.observe(t, context.Background())
	if err == nil || !strings.Contains(err.Error(), "boom") || !strings.Contains(err.Error(), "busy") {
		t.Fatalf("err = %v", err)
	}
}

func TestObserveMissingFileIsAWarning(t *testing.T) {
	s := newScene(t)
	delete(s.d.files, "/app/rel.txt")
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) != 1 || !strings.HasPrefix(res.Warnings[0], "not carried /app/rel.txt") {
		t.Errorf("warnings = %q", res.Warnings)
	}
}

func TestObserveImageMissingWithoutPull(t *testing.T) {
	s := newScene(t)
	s.o.Pull = false
	_, err := s.observe(t, context.Background())
	if err == nil || !strings.Contains(err.Error(), "pulling is off") {
		t.Fatalf("err = %v", err)
	}
	equal(t, "pulled", s.d.pulled, []string(nil))
	equal(t, "created", len(s.d.creates), 0)
}

func TestObserveNothingIsPulledWhenNothingIsMissing(t *testing.T) {
	s := newScene(t)
	s.d.hasImage = true
	s.o.Pull = false
	if _, err := s.observe(t, context.Background()); err != nil {
		t.Fatal(err)
	}
	equal(t, "pulled", s.d.pulled, []string(nil))
}

func TestObserveImageOnThisMachineIsNotPulled(t *testing.T) {
	s := newScene(t)
	s.d.hasImage = true
	if _, err := s.observe(t, context.Background()); err != nil {
		t.Fatal(err)
	}
	equal(t, "pulled", s.d.pulled, []string{trace.StraceImage})
}

func TestObserveRefusesOtherSystems(t *testing.T) {
	s := newScene(t)
	s.d.cfg.OS = "windows"
	_, err := s.observe(t, context.Background())
	if err == nil || !strings.Contains(err.Error(), "windows") {
		t.Fatalf("err = %v", err)
	}
	equal(t, "created", len(s.d.creates), 0)
}

func TestObserveImageStartsNothing(t *testing.T) {
	s := newScene(t)
	s.d.cfg.Entrypoint = nil
	s.d.cfg.Cmd = nil
	_, err := s.observe(t, context.Background())
	if err == nil || !strings.Contains(err.Error(), "starts nothing") {
		t.Fatalf("err = %v", err)
	}
}

func (s *scene) sysrootNow(t *testing.T) string {
	t.Helper()
	m, _ := filepath.Glob(filepath.Join(s.tmp, "dock2nano-sysroot-*"))
	if len(m) != 1 {
		// not Fatalf: this runs in the goroutine that streams the tar
		t.Errorf("sysroots in the temporary directory: %v", m)
		return ""
	}
	return m[0]
}

func TestObserveCreatedAtRuntimeIsReported(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt += `11 openat(AT_FDCWD, "/etc/generated.conf", O_WRONLY|O_CREAT|O_TRUNC, 0644) = 8` + "\n"
	s.d.files["/etc/generated.conf"] = entry{data: "made"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "created", res.CreatedAtRuntime, []string{"/etc/generated.conf"})
	equal(t, "warnings", res.Warnings, []string{
		"the program created these files while it ran; they are carried as they were at the end of the observation, and a fresh start may not make them: /etc/generated.conf",
	})
	equal(t, "carried", slices.Contains(tree(t, res.Sysroot), "etc/generated.conf"), true)
}

func TestObserveCreatedAndGoneIsCountedNotWarned(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt += `11 openat(AT_FDCWD, "/tmp/x.pyc.123", O_WRONLY|O_CREAT|O_EXCL, 0644) = 8` + "\n" +
		`11 openat(AT_FDCWD, "/tmp/y.pyc.456", O_WRONLY|O_CREAT|O_EXCL, 0644) = 9` + "\n"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "vanished", res.Vanished, 2)
	equal(t, "created", res.CreatedAtRuntime, []string(nil))
	equal(t, "warnings", res.Warnings, []string(nil))
}

func TestObserveGoneButNotCreatedStillWarns(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt += `11 openat(AT_FDCWD, "/tmp/read.txt", O_RDONLY) = 8` + "\n"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "vanished", res.Vanished, 0)
	if len(res.Warnings) != 1 || !strings.HasPrefix(res.Warnings[0], "not carried /tmp/read.txt") {
		t.Errorf("warnings = %q", res.Warnings)
	}
}

func TestObserveOtherCopyErrorOfCreatedFileStillWarns(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt += `11 openat(AT_FDCWD, "/tmp/z.log", O_WRONLY|O_CREAT, 0644) = 8` + "\n"
	s.d.files["/tmp/z.log"] = entry{data: "x"}
	s.d.cpErr = map[string]error{"/tmp/z.log": errors.New("docker cp: exit status 1: permission denied")}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "vanished", res.Vanished, 0)
	equal(t, "warnings", res.Warnings, []string{
		"not carried /tmp/z.log: docker cp: exit status 1: permission denied",
		"the program created these files while it ran; they are carried as they were at the end of the observation, and a fresh start may not make them: /tmp/z.log",
	})
}

func TestObserveNotCarriedWarningsAreAggregated(t *testing.T) {
	s := newScene(t)
	for i := 0; i < 25; i++ {
		s.d.traceTxt += fmt.Sprintf(`11 openat(AT_FDCWD, "/gone/f%02d", O_RDONLY) = 8`+"\n", i)
	}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) != 11 {
		t.Fatalf("got %d warnings: %q", len(res.Warnings), res.Warnings)
	}
	for i := 0; i < 10; i++ {
		if !strings.HasPrefix(res.Warnings[i], fmt.Sprintf("not carried /gone/f%02d: ", i)) {
			t.Errorf("warning %d = %q", i, res.Warnings[i])
		}
	}
	equal(t, "last", res.Warnings[10], "and 15 more paths were not carried")
}

func TestObserveCreatedWarningListsTenPaths(t *testing.T) {
	s := newScene(t)
	var want []string
	for i := 0; i < 12; i++ {
		p := fmt.Sprintf("/var/c%02d", i)
		want = append(want, p)
		s.d.traceTxt += fmt.Sprintf(`11 openat(AT_FDCWD, "%s", O_WRONLY|O_CREAT, 0644) = 8`+"\n", p)
		s.d.files[p] = entry{data: "x"}
	}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "created", res.CreatedAtRuntime, want)
	equal(t, "warnings", res.Warnings, []string{
		"the program created these files while it ran; they are carried as they were at the end of the observation, and a fresh start may not make them: " + strings.Join(want[:10], ", ") + " and 2 more",
	})
}

func TestObserveCountsChildProcesses(t *testing.T) {
	s := newScene(t)
	// two forks, a vfork and a clone3 that makes a process, one that makes a thread and a fork that
	// failed; a fork of the entrypoint script (process 10) comes before the program and is not
	// the program's
	s.d.traceTxt = strings.Replace(sceneTrace, "11 execve(", "10 fork() = 20\n11 execve(", 1) +
		"11 fork() = 12\n" +
		"11 fork( <unfinished ...>\n" +
		"11 <... fork resumed>) = 13\n" +
		"11 clone3({flags=CLONE_VM|CLONE_THREAD, exit_signal=0}, 88) = 14\n" +
		"11 fork() = -1 EAGAIN (Resource temporarily unavailable)\n" +
		"12 vfork() = 15\n" +
		"11 clone3({flags=CLONE_VM|CLONE_VFORK, exit_signal=SIGCHLD}, 88) = 16\n"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "children", res.Children, 4)
	equal(t, "child calls", res.ChildCalls, []string{"fork", "vfork", "clone3"})
	equal(t, "warnings", res.Warnings, []string(nil))
}

func TestObserveKeepTrace(t *testing.T) {
	s := newScene(t)
	s.o.KeepTrace = filepath.Join(t.TempDir(), "trace.txt")
	if _, err := s.observe(t, context.Background()); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(s.o.KeepTrace)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "kept trace", string(got), sceneTrace)

	s = newScene(t)
	s.o.KeepTrace = filepath.Join(t.TempDir(), "no", "such", "dir", "trace.txt")
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) != 1 || !strings.HasPrefix(res.Warnings[0], "could not keep the trace in "+s.o.KeepTrace+": ") {
		t.Errorf("warnings = %q", res.Warnings)
	}
}

func TestObserveKeepTraceReplacesWhatIsThere(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.txt")
	if err := os.WriteFile(target, []byte("untouched"), 0644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.txt")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(dir, "old.txt")
	if err := os.WriteFile(old, []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{link, old} {
		s := newScene(t)
		s.o.KeepTrace = name
		if _, err := s.observe(t, context.Background()); err != nil {
			t.Fatal(err)
		}
		info, err := os.Lstat(name)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
			t.Errorf("%s: %v, %v: want a regular file of mode 0600", name, info, err)
		}
		got, _ := os.ReadFile(name)
		equal(t, "kept trace of "+filepath.Base(name), string(got), sceneTrace)
	}
	got, _ := os.ReadFile(target)
	equal(t, "target of the link", string(got), "untouched")
}

func TestObserveSocketIsNotCarried(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt += `11 openat(AT_FDCWD, "/run/x.sock", O_RDONLY) = 8` + "\n"
	s.d.files["/run/x.sock"] = entry{socket: true}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "warnings", res.Warnings, []string{"not carried /run/x.sock: docker cp made nothing of it (a socket, for one)"})
}

func TestObserveOtherEntryIsNotCarried(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt += `11 openat(AT_FDCWD, "/data/pipe", O_RDONLY) = 8` + "\n"
	s.d.files["/data/pipe"] = entry{fifo: true}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "warnings", res.Warnings, []string{"not carried /data/pipe: it is not a file, a directory or a link"})
}

func TestObserveDirectoryStopsTheStream(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt += `11 openat(AT_FDCWD, "/var/lib/dir", O_RDONLY|O_DIRECTORY) = 8` + "\n"
	s.d.files["/var/lib/dir"] = entry{dir: true}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(filepath.Join(res.Sysroot, "var/lib/dir"))
	if err != nil || !st.IsDir() {
		t.Fatalf("the directory is not in the sysroot: %v", err)
	}
	if entries, _ := os.ReadDir(filepath.Join(res.Sysroot, "var/lib/dir")); len(entries) != 0 {
		t.Errorf("the directory is not empty: %v", entries)
	}
	// the writer of the tar was stopped, and its context was cancelled by then
	equal(t, "stopped", s.d.tarStopped, map[string]bool{"/var/lib/dir": true})
	equal(t, "cancelled", s.d.tarCancelled, map[string]bool{"/var/lib/dir": true})
	equal(t, "warnings", res.Warnings, []string(nil))
}

func TestObserveModes(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt += `11 openat(AT_FDCWD, "/etc/locked", O_RDONLY) = 8` + "\n"
	s.d.files["/etc/locked"] = entry{data: "secret", zero: true}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(filepath.Join(res.Sysroot, "etc/locked"))
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "mode of a 0000 file", st.Mode().Perm(), fs.FileMode(0600))
}

func TestObserveLinkToRootIsSkipped(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt += `11 openat(AT_FDCWD, "/lnk", O_RDONLY) = 8` + "\n"
	s.d.files["/lnk"] = entry{link: "/"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(s.d.copied, "/") {
		t.Errorf("/ was asked for: %v", s.d.copied)
	}
	equal(t, "warnings", res.Warnings, []string(nil))
}

func TestObserveHalfWrittenFileIsRemoved(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt += `11 openat(AT_FDCWD, "/etc/half", O_RDONLY) = 8` + "\n"
	s.d.files["/etc/half"] = entry{partial: true}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "warnings", res.Warnings, []string{"not carried /etc/half: connection lost"})
	if _, err := os.Lstat(filepath.Join(res.Sysroot, "etc/half")); !os.IsNotExist(err) {
		t.Errorf("the half-written file is still there: %v", err)
	}
}

func TestObserveHostFailureIsAnError(t *testing.T) {
	s := newScene(t)
	s.d.onTar = func(p string) {
		if p == "/etc/app.conf" {
			// a file where the directory has to go
			if err := os.WriteFile(filepath.Join(s.sysrootNow(t), "etc"), nil, 0600); err != nil {
				t.Error(err)
			}
		}
	}
	res, err := s.observe(t, context.Background())
	if err == nil || res != nil {
		t.Fatalf("res = %v, err = %v", res, err)
	}
	if !strings.Contains(err.Error(), "copying /etc/app.conf out of the container: making the directory of /etc/app.conf") {
		t.Errorf("err = %v", err)
	}
	equal(t, "removed", s.d.removed, []string{tracerID, appID})
	entries, _ := os.ReadDir(s.tmp)
	if len(entries) != 0 {
		t.Errorf("temporary directory still holds %v", entries)
	}
}

func TestObserveCancelWhileCopying(t *testing.T) {
	s := newScene(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.d.onTar = func(p string) {
		if p == "/etc/app.conf" {
			cancel()
		}
	}
	res, err := s.observe(t, ctx)
	if res != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("res = %v, err = %v", res, err)
	}
	if !strings.Contains(err.Error(), "copying /etc/app.conf out of the container") {
		t.Errorf("err = %v", err)
	}
	equal(t, "removed", s.d.removed, []string{tracerID, appID})
	entries, _ := os.ReadDir(s.tmp)
	if len(entries) != 0 {
		t.Errorf("temporary directory still holds %v", entries)
	}
}

func TestObserveStoppedBeforeProcCouldBeRead(t *testing.T) {
	s := newScene(t)
	s.d.notRunning = true
	s.d.files["/app/rel.txt"] = entry{data: "relative"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "sleeps", s.clock.sleeps, 0)
	equal(t, "warnings", res.Warnings, []string{
		"the container stopped with status 0 before the end of the observation; the program chosen is the last one it started, not necessarily a server",
		"the program had stopped before /proc could be read: the command line, environment and directory are those of the image",
	})
	equal(t, "program", res.Program, "/usr/bin/app")
	equal(t, "argv", res.Argv, []string{"app", "--serve"})
	equal(t, "working dir", res.WorkingDir, "/app")
	equal(t, "env", res.Env, []string{"PATH=/usr/bin", "HOME=/root"})
	equal(t, "users", s.d.users, []string(nil))
}

func statusText(uid, gid int) string {
	return fmt.Sprintf("Name:\tmysqld\nUmask:\t0022\nState:\tS (sleeping)\nPid:\t11\nUid:\t%d\t%d\t%d\t%d\nGid:\t%d\t%d\t%d\t%d\nGroups:\t\n", uid, uid, uid, uid, gid, gid, gid, gid)
}

func TestObserveUserAndGroup(t *testing.T) {
	s := newScene(t)
	s.d.files["/app/rel.txt"] = entry{data: "relative"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "uid", res.UID, 999)
	equal(t, "gid", res.GID, 999)
	equal(t, "warnings", res.Warnings, []string(nil))
}

func TestObserveUserIsEffectiveColumn(t *testing.T) {
	s := newScene(t)
	s.d.exec["cat /proc/11/status"] = "Name:\tx\nUid:\t1\t2\t3\t4\nGid:\t5\t6\t7\t8\n"
	s.d.files["/app/rel.txt"] = entry{data: "relative"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "uid", res.UID, 2)
	equal(t, "gid", res.GID, 6)
}

func TestObserveUserRoot(t *testing.T) {
	s := newScene(t)
	s.d.exec["cat /proc/11/status"] = statusText(0, 0)
	s.d.files["/app/rel.txt"] = entry{data: "relative"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "uid", res.UID, 0)
	equal(t, "gid", res.GID, 0)
}

func TestObserveUserUnparsable(t *testing.T) {
	s := newScene(t)
	s.d.exec["cat /proc/11/status"] = "Name:\tx\nUid:\tabc\tdef\nGid:\t1\t1\t1\t1\n"
	s.d.files["/app/rel.txt"] = entry{data: "relative"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "uid", res.UID, -1)
	equal(t, "gid", res.GID, -1)
	equal(t, "warnings", res.Warnings, []string{"could not read the user and group of the program from /proc: they are not known"})
}

func TestObserveUserUnreadable(t *testing.T) {
	s := newScene(t)
	delete(s.d.exec, "cat /proc/11/status")
	s.d.files["/app/rel.txt"] = entry{data: "relative"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "uid", res.UID, -1)
	equal(t, "gid", res.GID, -1)
	equal(t, "warnings", res.Warnings, []string{"could not read the user and group of the program: fake exec: no answer for cat /proc/11/status"})
}

func TestObserveUserProgramGone(t *testing.T) {
	s := newScene(t)
	s.d.notRunning = true
	s.d.files["/app/rel.txt"] = entry{data: "relative"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "uid", res.UID, -1)
	equal(t, "gid", res.GID, -1)
}

func TestObserveProcReadFailuresAreWarnings(t *testing.T) {
	s := newScene(t)
	for _, k := range []string{"cat /proc/11/cmdline", "cat /proc/11/environ", "readlink /proc/11/cwd", "readlink /proc/11/exe"} {
		delete(s.d.exec, k)
	}
	s.d.files["/app/rel.txt"] = entry{data: "relative"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "warnings", res.Warnings, []string{
		"could not read the command line of the program: fake exec: no answer for cat /proc/11/cmdline",
		"could not read the environment of the program: fake exec: no answer for cat /proc/11/environ",
		"could not read the working directory of the program: fake exec: no answer for readlink /proc/11/cwd",
		"could not read the executable of the program: fake exec: no answer for readlink /proc/11/exe",
	})
	equal(t, "argv", res.Argv, []string{"app", "--serve"})
	equal(t, "working dir", res.WorkingDir, "/app")
	equal(t, "env", res.Env, []string{"PATH=/usr/bin", "HOME=/root"})
}

func TestObservePrepareTracerFailures(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(d *fakeDocker)
		want  string
	}{
		{"exit code", func(d *fakeDocker) { d.waitCode = 3; d.logs = "apk: no network" }, "getting strace out of alpine:3.20 stopped with 3: apk: no network"},
		{"no loader", func(d *fakeDocker) { d.noLoader = true }, "no musl loader came with strace"},
		{"no strace", func(d *fakeDocker) { d.noStrace = true }, "strace did not come out of alpine:3.20"},
	} {
		s := newScene(t)
		tc.setup(s.d)
		res, err := s.observe(t, context.Background())
		if err == nil || res != nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: res = %v, err = %v, want %q", tc.name, res, err, tc.want)
		}
		equal(t, tc.name+": removed", s.d.removed, []string{tracerID})
		equal(t, tc.name+": created", len(s.d.creates), 1)
		entries, _ := os.ReadDir(s.tmp)
		if len(entries) != 0 {
			t.Errorf("%s: temporary directory still holds %v", tc.name, entries)
		}
	}
}

func TestObserveSecretsStayOutOfErrorsAndLogs(t *testing.T) {
	s := newScene(t)
	s.o.Env = []string{"TOKEN=s3cret"}
	s.o.Verbose = true
	var logged strings.Builder
	s.o.Log = func(format string, args ...any) { logged.WriteString(fmt.Sprintf(format, args...)) }
	s.d.traceTxt = ""
	s.d.logs = "leak s3cret leak"
	_, err := s.observe(t, context.Background())
	if err == nil || !strings.Contains(err.Error(), "started no program") {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "s3cret") || !strings.Contains(err.Error(), "leak *** leak") {
		t.Errorf("err = %v", err)
	}
	if strings.Contains(logged.String(), "s3cret") {
		t.Errorf("log = %q", logged.String())
	}
	if !strings.Contains(logged.String(), "environment variables given: TOKEN") {
		t.Errorf("the names are not logged: %q", logged.String())
	}
}

func TestObserveLogTailIsTheLast2KiB(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt = ""
	s.d.logs = strings.Repeat("a", 5000) + "END"
	_, err := s.observe(t, context.Background())
	if err == nil {
		t.Fatal("no error")
	}
	if !strings.Contains(err.Error(), ": ..."+strings.Repeat("a", 2045)+"END") || strings.Contains(err.Error(), strings.Repeat("a", 2046)) {
		t.Errorf("tail is not 2048 bytes: %d bytes of error", len(err.Error()))
	}
}

func TestHTTPProberFollowsARedirectToHTTPSOnTheSameHost(t *testing.T) {
	hits := 0
	secure := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits++ }))
	defer secure.Close()
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, secure.URL+"/", http.StatusFound)
	}))
	defer plain.Close()
	if _, _, err := (httpProber{}).Get(context.Background(), plain.URL+"/", ""); err != nil {
		t.Fatal(err)
	}
	equal(t, "requests that reached the https server", hits, 1)

	// a closed port is the only failure
	closed := httptest.NewServer(http.NotFoundHandler())
	url := closed.URL + "/"
	closed.Close()
	if _, _, err := (httpProber{}).Get(context.Background(), url, ""); err == nil {
		t.Error("a closed port was not an error")
	}
}

func TestObserveBindsFollowTheTracerBinds(t *testing.T) {
	s := newScene(t)
	s.o.Binds = []string{"/srv/site/app.conf:/etc/app.conf:ro", "/srv/site/www:/www"}
	if _, err := s.observe(t, context.Background()); err != nil {
		t.Fatal(err)
	}
	equal(t, "binds", s.d.creates[1].Binds, []string{
		s.d.bindDir + ":/.ops-trace", s.d.bindDir + "/out:/.ops-trace/out:ro",
		"/srv/site/app.conf:/etc/app.conf:ro", "/srv/site/www:/www",
	})
}

func TestObserveBindUnderTheTracerIsAnError(t *testing.T) {
	for _, b := range []string{
		"/h:/.ops-trace", "/h:/.ops-trace/out", "/h:/.ops-trace/../.ops-trace/x:ro",
		"h:/x", "/h:x", "h", "/h:/x:zz", "/h:/x:ro:more",
	} {
		s := newScene(t)
		s.o.Binds = []string{b}
		if _, err := s.observe(t, context.Background()); err == nil {
			t.Errorf("bind %q: no error", b)
		}
		equal(t, "created for "+b, len(s.d.creates), 0)
		equal(t, "pulled for "+b, s.d.pulled, []string(nil))
	}
}

func TestObserveBindMountedFileAndDirectoryAreCarried(t *testing.T) {
	s := newScene(t)
	s.o.Binds = []string{"/srv/site/app.conf:/etc/mine.conf:ro", "/srv/site/www:/www"}
	s.d.traceTxt += `11 openat(AT_FDCWD, "/etc/mine.conf", O_RDONLY) = 8` + "\n" +
		`11 openat(AT_FDCWD, "/www/index.html", O_RDONLY) = 9` + "\n" +
		`11 openat(AT_FDCWD, "/www/sub", O_RDONLY|O_DIRECTORY) = 10` + "\n"
	// docker cp reads through a bind mount like any other path
	s.d.files["/etc/mine.conf"] = entry{data: "mine\n"}
	s.d.files["/www/index.html"] = entry{data: "<p>hi</p>"}
	s.d.files["/www/sub"] = entry{dir: true}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"etc/mine.conf": "mine\n", "www/index.html": "<p>hi</p>"} {
		b, err := os.ReadFile(filepath.Join(res.Sysroot, name))
		if err != nil || string(b) != want {
			t.Errorf("%s = %q, %v; want %q", name, b, err, want)
		}
	}
	if st, err := os.Stat(filepath.Join(res.Sysroot, "www/sub")); err != nil || !st.IsDir() {
		t.Errorf("the bind-mounted directory is not in the sysroot: %v", err)
	}
	equal(t, "stopped", s.d.tarStopped, map[string]bool{"/www/sub": true})
	equal(t, "warnings", res.Warnings, []string(nil))
}

// An image without cat and readlink (distroless) cannot be asked for /proc/PID/exe. The program is
// then the end of the links met on the way: java of such an image is /usr/bin/java ->
// /etc/alternatives/java -> /usr/lib/jvm/x/bin/java, and the JVM finds libjli.so beside the last
// (hapi-fhir, run 45641448524: "error while loading shared libraries: libjli.so").
func TestObserveProgramThatIsALinkIsTheFileItLeadsToWhenProcCannotBeRead(t *testing.T) {
	s := newScene(t)
	s.d.files["/usr/bin/app"] = entry{link: "/etc/alternatives/app"}
	s.d.files["/etc/alternatives/app"] = entry{link: "../../usr/lib/app/bin/app"}
	s.d.files["/usr/lib/app/bin/app"] = entry{data: "real", mode: 0755}
	delete(s.d.exec, "readlink /proc/11/exe")
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "program", res.Program, "/usr/lib/app/bin/app")
	equal(t, "argv", res.Argv, []string{"app", "--serve"})
}

func TestObserveProgramWithoutASlashIsFoundOnThePath(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt = strings.Replace(sceneTrace, `"/usr/bin/app", ["app", "--serve"]`, `"app", ["app", "--serve"]`, 1)
	s.d.traceTxt += `11 openat(AT_FDCWD, "/opt/bin/app", O_RDONLY) = 8` + "\n"
	s.d.files["/opt/bin/app"] = entry{data: "real", mode: 0755}
	s.d.exec["cat /proc/11/environ"] = "A=1\x00PATH=/opt/bin:/usr/bin\x00"
	// no answer for the executable: only the PATH of the program can tell where it is
	delete(s.d.exec, "readlink /proc/11/exe")
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "program", res.Program, "/opt/bin/app")
	equal(t, "argv", res.Argv, []string{"app", "--serve"})
}

func TestObserveProgramNotOpenedIsAnError(t *testing.T) {
	s := newScene(t)
	delete(s.d.files, "/usr/bin/app")
	_, err := s.observe(t, context.Background())
	want := "observe: img:1 did not open /usr/bin/app: say it with --file"
	if err == nil || err.Error() != want {
		t.Fatalf("error = %v, want %q", err, want)
	}
}

func TestObserveProbesInTheOrderOfThePorts(t *testing.T) {
	s := newScene(t)
	s.d.cfg.ExposedPorts = []string{"8080/tcp", "443/tcp", "80/tcp"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "urls", s.probe.urls, []string{"http://172.17.0.2:80/", "http://172.17.0.2:443/", "http://172.17.0.2:8080/"})
	equal(t, "exposed ports", res.ExposedPorts, []int{80, 443, 8080})
}

func TestHTTPProberSendsTheHostItIsGiven(t *testing.T) {
	hosts := make(chan string, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hosts <- r.Host
	}))
	defer srv.Close()
	if _, _, err := (httpProber{}).Get(context.Background(), srv.URL+"/", "localhost"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := (httpProber{}).Get(context.Background(), srv.URL+"/", ""); err != nil {
		t.Fatal(err)
	}
	equal(t, "hosts", []string{<-hosts, <-hosts}, []string{"localhost", strings.TrimPrefix(srv.URL, "http://")})
}

func TestHTTPProberDoesNotFollowARedirectToAnotherHost(t *testing.T) {
	var other atomic.Int32
	l, err := net.Listen("tcp", "127.0.0.2:0")
	if err != nil {
		t.Skipf("no second loopback address: %v", err)
	}
	far := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { other.Add(1) }))
	far.Listener.Close()
	far.Listener = l
	far.Start()
	defer far.Close()
	var first atomic.Int32
	near := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		first.Add(1)
		http.Redirect(w, r, far.URL+"/", http.StatusFound)
	}))
	defer near.Close()
	if _, _, err := (httpProber{}).Get(context.Background(), near.URL+"/", ""); err != nil {
		t.Fatal(err)
	}
	equal(t, "requests to the first server", first.Load(), int32(1))
	equal(t, "requests to the other host", other.Load(), int32(0))
}

func TestValidHost(t *testing.T) {
	for _, h := range []string{"localhost", "localhost:8000", "[::1]:8000", "app.test", "10.0.0.1:80"} {
		if !ValidHost(h) {
			t.Errorf("%q was refused", h)
		}
	}
	for _, h := range []string{"", "app.test/x", "a b", "user@host", "a?b", "a#b", "a\tb"} {
		if ValidHost(h) {
			t.Errorf("%q was accepted", h)
		}
	}
}

func TestHTTPProberReturnsAnErrorForAnInvalidHostAndSendsNothing(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
	}))
	defer srv.Close()
	for _, h := range []string{"a b", "app.test/x", "user@host"} {
		if _, _, err := (httpProber{}).Get(context.Background(), srv.URL+"/", h); err == nil {
			t.Errorf("host %q: no error", h)
		}
	}
	equal(t, "requests that reached the server", hits.Load(), int32(0))
}

func TestHTTPProberFollowsARedirectToTheHostItWasGiven(t *testing.T) {
	type seen struct{ path, host string }
	got := make(chan seen, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got <- seen{r.URL.Path, r.Host}
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "http://app.test:9999/next", http.StatusFound)
		}
	}))
	defer srv.Close()
	if _, _, err := (httpProber{}).Get(context.Background(), srv.URL+"/start", "app.test:9999"); err != nil {
		t.Fatal(err)
	}
	equal(t, "first request", <-got, seen{"/start", "app.test:9999"})
	select {
	case second := <-got:
		equal(t, "second request", second, seen{"/next", "app.test:9999"})
	default:
		t.Fatal("the redirect to the host that was given was not followed")
	}
}

func TestHTTPProberDoesNotFollowARedirectToADifferentNameWhenAHostIsGiven(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Redirect(w, r, "http://other.test/next", http.StatusFound)
	}))
	defer srv.Close()
	if _, _, err := (httpProber{}).Get(context.Background(), srv.URL+"/start", "app.test"); err != nil {
		t.Fatal(err)
	}
	equal(t, "requests", hits.Load(), int32(1))
}

func TestHTTPProberStopsAtTenRequests(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) < 50 {
			http.Redirect(w, r, "/again", http.StatusFound)
		}
	}))
	defer srv.Close()
	if _, _, err := (httpProber{}).Get(context.Background(), srv.URL+"/", ""); err != nil {
		t.Fatal(err)
	}
	equal(t, "requests made to a server that always redirects to itself", hits.Load(), int32(10))
}

func TestObserveTraceStartsInTheDirectoryOfTheContainer(t *testing.T) {
	s := newScene(t)
	s.d.cfg.WorkingDir = "/srv"
	s.d.traceTxt = `10 execve("/entry.sh", ["/entry.sh"], 0x7ffd /* 5 vars */) = 0
10 chdir("sub") = 0
11 execve("/usr/bin/app", ["app"], 0x7ffd /* 4 vars */) = 0
11 openat(AT_FDCWD, "data.txt", O_RDONLY) = 3
`
	// where the program ended up, which is not where it started
	s.d.exec["readlink /proc/11/cwd"] = "/srv/sub\n"
	s.d.files["/srv/sub/data.txt"] = entry{data: "data"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(s.d.copied, "/srv/sub/data.txt") {
		t.Errorf("copied = %v, want /srv/sub/data.txt in it", s.d.copied)
	}
	if got, err := os.ReadFile(filepath.Join(res.Sysroot, "srv/sub/data.txt")); err != nil || string(got) != "data" {
		t.Errorf("srv/sub/data.txt = %q, %v", got, err)
	}
	equal(t, "working dir", res.WorkingDir, "/srv/sub")
}

func TestObserveWorkingDirectoryExistsInTheSysroot(t *testing.T) {
	for _, tc := range []struct {
		name string
		cwd  string
		want string
	}{
		{"from a chdir before the execve", "/srv/app", "srv/app"},
		{"from the image", "", "app"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newScene(t)
			chdir := ""
			if tc.cwd != "" {
				chdir = "11 chdir(\"" + tc.cwd + "\") = 0\n"
			}
			s.d.traceTxt = chdir + `11 execve("/usr/bin/x", ["x"], 0x7ffd /* 4 vars */) = 0
11 openat(AT_FDCWD, "/usr/bin/x", O_RDONLY) = 3
`
			s.d.files["/usr/bin/x"] = entry{data: "x", mode: 0755}
			s.d.exec["readlink /proc/11/exe"] = "/usr/bin/x\n"
			// /proc is not what the directory comes from now: it says where the program ended
			delete(s.d.exec, "readlink /proc/11/cwd")
			res, err := s.observe(t, context.Background())
			if err != nil {
				t.Fatal(err)
			}
			st, err := os.Stat(filepath.Join(res.Sysroot, tc.want))
			if err != nil || !st.IsDir() {
				t.Errorf("%s in the sysroot: %v", tc.want, err)
			}
		})
	}
}

func TestObserveNamesTheMachineAfterTheService(t *testing.T) {
	s := newScene(t)
	s.o.Hostname = "web"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "hostname made", res.HostnameMade, "web-host")
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(res.Sysroot, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	equal(t, "etc/hostname", read("etc/hostname"), "web-host\n")
	if hosts := read("etc/hosts"); !strings.Contains(hosts, "127.0.0.1\tweb-host\n") {
		t.Errorf("etc/hosts = %q", hosts)
	}
}

func TestObserveNetworkFilesOfTheRuntimeAreNotCarried(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt = `11 execve("/usr/bin/app", ["app"], 0x7ffd /* 4 vars */) = 0
11 openat(AT_FDCWD, "/etc/resolv.conf", O_RDONLY) = 3
11 openat(AT_FDCWD, "/etc/hosts", O_RDONLY) = 3
11 openat(AT_FDCWD, "/etc/hostname", O_RDONLY) = 3
11 openat(AT_FDCWD, "/etc/app.conf", O_RDONLY) = 3
`
	s.d.files["/etc/resolv.conf"] = entry{data: "nameserver 127.0.0.11\n"}
	s.d.files["/etc/hosts"] = entry{data: "172.18.0.2 abc\n"}
	s.d.files["/etc/hostname"] = entry{data: "abc\n"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(res.Sysroot, "etc", "resolv.conf")); err == nil {
		t.Errorf("etc/resolv.conf is in the sysroot")
	}
	// the hostname file of the container is not carried either: the package has one of its own, with
	// the name that was asked for (none here, so the default), not the one of the container
	if b, err := os.ReadFile(filepath.Join(res.Sysroot, "etc", "hostname")); err != nil || strings.Contains(string(b), "abc") || strings.TrimSpace(string(b)) != "dock2nano" {
		t.Errorf("etc/hostname = %q, %v", b, err)
	}
	// the hosts file of the container is not carried: the package has one of its own
	if b, err := os.ReadFile(filepath.Join(res.Sysroot, "etc", "hosts")); err != nil || strings.Contains(string(b), "abc") || !strings.Contains(string(b), "localhost") {
		t.Errorf("etc/hosts = %q, %v", b, err)
	}
	equal(t, "configuration files", res.ConfigurationFiles, []string{"/etc/app.conf"})
	if slices.ContainsFunc(res.Warnings, func(w string) bool { return strings.Contains(w, "resolv.conf") }) {
		t.Errorf("warnings = %q", res.Warnings)
	}
}

func TestObserveRelativePathWithoutAWorkingDirIsReadAgainstRoot(t *testing.T) {
	s := newScene(t)
	s.d.cfg.WorkingDir = ""
	delete(s.d.exec, "readlink /proc/11/cwd")
	delete(s.d.files, "/app/rel.txt")
	s.d.files["/rel.txt"] = entry{data: "relative"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(s.d.copied, "/rel.txt") {
		t.Errorf("copied = %v, want /rel.txt in it", s.d.copied)
	}
	if _, err := os.Stat(filepath.Join(res.Sysroot, "rel.txt")); err != nil {
		t.Error(err)
	}
}

func TestObserveUserIsResolvedThroughPasswd(t *testing.T) {
	passwd := "root:x:0:0:root:/root:/bin/sh\n# comment:x:9:9\ngrafana:x:472:0:g:/h:/sbin/nologin\napp:x:1000:1000::/home/app:/bin/sh\nweb:x:1001:1001::/home/web:/bin/sh\n"
	for _, tc := range []struct {
		name      string
		imageUser string
		optUser   string
		noPasswd  bool
		want      string
		warn      string
		read      bool
	}{
		{"uid", "472", "", false, "grafana", "", true},
		{"uid and gid", "472:0", "", false, "grafana", "", true},
		{"uid without a name", "65532:65532", "", false, "", "the image runs as uid 65532, which has no name in /etc/passwd; it was observed as root", true},
		{"uid and no passwd", "472", "", true, "", "the image runs as uid 472, which has no name in /etc/passwd; it was observed as root (/etc/passwd could not be read: ", true},
		{"name", "app", "", false, "app", "", true},
		{"name and group", "app:staff", "", false, "app", "", true},
		{"root", "root", "", false, "", "", false},
		{"zero", "0", "", false, "", "", false},
		{"zero and group", "0:0", "", false, "", "", false},
		{"empty", "", "", false, "", "", false},
		{"option replaces a name", "app", "472", false, "grafana", "", true},
		{"option replaces a uid", "472", "web", false, "web", "", true},
		{"option root over a uid", "472", "root", false, "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newScene(t)
			s.d.cfg.User = tc.imageUser
			s.o.User = tc.optUser
			if !tc.noPasswd {
				s.d.files["/etc/passwd"] = entry{data: passwd}
			}
			res, err := s.observe(t, context.Background())
			if err != nil {
				t.Fatal(err)
			}
			traced := s.d.creates[len(s.d.creates)-1]
			if traced.Image != "img:1" || traced.User != "0" {
				t.Fatalf("last container = %+v", traced)
			}
			got := ""
			if i := slices.Index(*traced.Entrypoint, "-u"); i >= 0 {
				got = (*traced.Entrypoint)[i+1]
			}
			equal(t, "strace -u", got, tc.want)
			equal(t, "passwd read", slices.Contains(s.d.copied, "/etc/passwd"), tc.read)
			if tc.read {
				probe := s.d.creates[len(s.d.creates)-2]
				if !containerName.MatchString(probe.Name) || probe.Name == traced.Name || !slices.Equal(probe.Labels, []string{"dock2nano=1"}) {
					t.Errorf("probe container = %+v", probe)
				}
				if !slices.Contains(s.d.removed, probeID) || slices.Contains(s.d.started, probeID) {
					t.Errorf("probe container: removed %v, started %v", s.d.removed, s.d.started)
				}
			}
			var userWarnings []string
			for _, w := range res.Warnings {
				if strings.Contains(w, "the image runs as") {
					userWarnings = append(userWarnings, w)
				}
			}
			if tc.warn == "" {
				equal(t, "user warnings", userWarnings, []string(nil))
			} else if len(userWarnings) != 1 || !strings.HasPrefix(userWarnings[0], tc.warn) {
				t.Errorf("user warnings = %q, want one starting with %q", userWarnings, tc.warn)
			}
		})
	}
}

func TestObserveStoppedEarlyIsReported(t *testing.T) {
	s := newScene(t)
	s.o.Env = []string{"PASSWORD=s3cret-pw"}
	s.d.notRunning = true
	s.d.tracedCode = 3
	s.d.logs = "first\nsecond\nthird\nfourth s3cret-pw\n"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !res.StoppedEarly || res.ExitCode != 3 {
		t.Errorf("StoppedEarly = %v, ExitCode = %d", res.StoppedEarly, res.ExitCode)
	}
	equal(t, "stopped log", res.StoppedLog, "first\nsecond\nthird\nfourth ***")
	equal(t, "log lines asked for", s.d.tailLines, []int{100})
	want := "the container stopped with status 3 before the end of the observation; the program chosen is the last one it started, not necessarily a server: first | second | third | fourth ***"
	if len(res.Warnings) == 0 || res.Warnings[0] != want {
		t.Errorf("warnings = %q, want the first to be %q", res.Warnings, want)
	}
	// the stop is data too, so that a report can leave out exactly this warning
	if res.StopWarning != want || res.StopStatus != "3" || res.StoppedUsage {
		t.Errorf("StopWarning = %q, StopStatus = %q, StoppedUsage = %v", res.StopWarning, res.StopStatus, res.StoppedUsage)
	}
}

func TestObserveStoppedLogIsTheLastKiB(t *testing.T) {
	s := newScene(t)
	s.d.notRunning = true
	s.d.logs = strings.Repeat(strings.Repeat("x", 99)+"\n", 30)
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.StoppedLog) > 2048 || len(res.StoppedLog) < 1900 || strings.HasPrefix(res.StoppedLog, "\n") {
		t.Errorf("stopped log has %d bytes", len(res.StoppedLog))
	}
	if strings.Trim(res.StoppedLog, "x\n") != "" {
		t.Errorf("stopped log = %q", res.StoppedLog)
	}
}

func TestObserveRunningUntilTheEndIsNotStoppedEarly(t *testing.T) {
	s := newScene(t)
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.StoppedEarly || res.ExitCode != 0 || res.StoppedLog != "" {
		t.Errorf("StoppedEarly = %v, ExitCode = %d, StoppedLog = %q", res.StoppedEarly, res.ExitCode, res.StoppedLog)
	}
	equal(t, "log lines asked for", s.d.tailLines, []int(nil))
}

type failProber struct{}

func (failProber) Get(ctx context.Context, url, host string) (int, []byte, error) {
	return 0, nil, errors.New("connection refused")
}

func TestObserveProbeFailureWarnsOncePerPort(t *testing.T) {
	s := newScene(t)
	s.o.Probe = failProber{}
	s.o.Seconds = 6
	s.d.cfg.ExposedPorts = []string{"8080/tcp"}
	s.d.exec["cat /proc/net/tcp"] = tcpHeader + "   0: 00000000:1F90 00000000:0000 0A 00000000:00000000\n"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "warnings", res.Warnings, []string{"port 8080 could not be asked for /: connection refused"})
}

func TestObserveRedactLeavesShortAndImageValuesAlone(t *testing.T) {
	s := newScene(t)
	s.d.cfg.Env = append(s.d.cfg.Env, "LANG_AUTH=en_US.UTF-8")
	s.o.Env = []string{"DEBUG_KEY=1", "LANG_AUTH=en_US.UTF-8", "TOKEN=secret-token"}
	s.d.traceTxt = ""
	s.d.logs = "/lib/x1.so en_US.UTF-8 secret-token"
	_, err := s.observe(t, context.Background())
	if err == nil || !strings.Contains(err.Error(), ": /lib/x1.so en_US.UTF-8 ***") {
		t.Fatalf("err = %v", err)
	}
}

func TestObserveLogTailAsksForHundredLines(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt = ""
	s.d.logs = "a\nb"
	if _, err := s.observe(t, context.Background()); err == nil {
		t.Fatal("no error")
	}
	equal(t, "log lines asked for", s.d.tailLines, []int{100})
}

func TestObserveFailedCreateIsRemovedByName(t *testing.T) {
	for _, tc := range []struct {
		name  string
		image string
		want  func(name string) []string
	}{
		{"strace container", trace.StraceImage, func(name string) []string { return []string{name} }},
		{"traced container", "img:1", func(name string) []string { return []string{tracerID, name} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newScene(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			s.d.createErr = func(o docker.CreateOptions) error {
				if o.Image == tc.image {
					cancel()
					return context.Canceled
				}
				return nil
			}
			res, err := s.observe(t, ctx)
			if res != nil || !errors.Is(err, context.Canceled) {
				t.Fatalf("res = %v, err = %v", res, err)
			}
			name := s.d.creates[len(s.d.creates)-1].Name
			if !containerName.MatchString(name) {
				t.Fatalf("name = %q", name)
			}
			equal(t, "removed", s.d.removed, tc.want(name))
			equal(t, "context errors at removal", s.d.removeCtx[len(s.d.removeCtx)-1], error(nil))
		})
	}
}

func TestObserveTraceFileThatIsALinkIsNotRead(t *testing.T) {
	s := newScene(t)
	var logged strings.Builder
	s.o.Log = func(format string, args ...any) { logged.WriteString(fmt.Sprintf(format, args...)) }
	s.d.onStart = func() {
		real := filepath.Join(s.tmp, "elsewhere")
		if err := os.WriteFile(real, []byte(sceneTrace), 0600); err != nil {
			t.Fatal(err)
		}
		list := filepath.Join(s.d.bindDir, "files")
		os.Remove(list)
		if err := os.Symlink(real, list); err != nil {
			t.Fatal(err)
		}
	}
	_, err := s.observe(t, context.Background())
	if err == nil || !strings.Contains(err.Error(), "started no program") {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(logged.String(), "the trace file is not a regular file") {
		t.Errorf("log = %q", logged.String())
	}
}

func TestFetchRefusesARelativePath(t *testing.T) {
	s := newScene(t)
	s.d.files["etc/x"] = entry{data: "x"}
	r := &run{d: s.d}
	if _, err := r.fetch(context.Background(), appID, t.TempDir(), "etc/x"); err == nil {
		t.Error("no error")
	}
	equal(t, "copied", s.d.copied, []string(nil))
}

func TestHTTPProberReadsAtMostOneMiBOfTheBody(t *testing.T) {
	var failed atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chunk := make([]byte, 1<<20)
		for i := 0; i < 64; i++ {
			if _, err := w.Write(chunk); err != nil {
				failed.Store(true)
				return
			}
		}
	}))
	if _, _, err := (httpProber{}).Get(context.Background(), srv.URL+"/", ""); err != nil {
		t.Fatal(err)
	}
	srv.Close()
	if !failed.Load() {
		t.Error("the whole body was read")
	}
}

func TestObserveAliasOfAPathThatWasNotCarriedIsAWarning(t *testing.T) {
	s := newScene(t)
	// /aa-sock is asked for first and Docker makes nothing of it; /zz is a link to it
	s.d.traceTxt += `11 openat(AT_FDCWD, "/aa-sock", O_RDONLY) = 8` + "\n" + `11 openat(AT_FDCWD, "/zz", O_RDONLY) = 9` + "\n"
	s.d.files["/aa-sock"] = entry{socket: true}
	s.d.files["/zz"] = entry{link: "/aa-sock"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, w := range res.Warnings {
		if w == "not carried /zz: it leads to /aa-sock, which was not carried" {
			found = true
		}
	}
	if !found {
		t.Errorf("warnings = %q", res.Warnings)
	}
}

// startFake is the part of Docker that Start uses; the other methods panic.
type startFake struct {
	Docker
	cfg     *docker.ImageConfig
	have    bool
	ip      string
	logs    string
	creates []docker.CreateOptions
	started []string
	stopped []string
	removed []string
	pulled  []string
	// exitAt, when not zero, is the time from which Running answers false.
	exitAt time.Time
	clock  *fakeClock
	// startErr fails Start of the container.
	startErr error
	// tcp and tcp6 give the text of /proc/net/tcp and /proc/net/tcp6 of the container.
	tcp  func() string
	tcp6 func() string
	// execs are the commands ExecUser was given, with the user.
	execs []string
	// stopCtxErr and removeCtxErr are the errors of the contexts Stop and Remove were given.
	stopCtxErr   []error
	removeCtxErr []error
}

func (f *startFake) HasImage(ctx context.Context, image string) (bool, error) { return f.have, nil }

func (f *startFake) Pull(ctx context.Context, image string) error {
	f.pulled = append(f.pulled, image)
	return nil
}

func (f *startFake) Inspect(ctx context.Context, image string) (*docker.ImageConfig, error) {
	return f.cfg, nil
}

func (f *startFake) Create(ctx context.Context, o docker.CreateOptions) (string, error) {
	f.creates = append(f.creates, o)
	return "dep-1", nil
}

func (f *startFake) Start(ctx context.Context, id string) error {
	f.started = append(f.started, id)
	return f.startErr
}

func (f *startFake) Stop(ctx context.Context, id string, seconds int) error {
	f.stopped = append(f.stopped, id)
	f.stopCtxErr = append(f.stopCtxErr, ctx.Err())
	return errors.New("stop failed")
}

func (f *startFake) Remove(ctx context.Context, id string, force bool) error {
	f.removed = append(f.removed, id)
	f.removeCtxErr = append(f.removeCtxErr, ctx.Err())
	return nil
}

func (f *startFake) Running(ctx context.Context, id string) (bool, error) {
	return f.exitAt.IsZero() || f.clock.now().Before(f.exitAt), nil
}

func (f *startFake) LogsTail(ctx context.Context, id string, lines int) ([]byte, error) {
	return []byte(f.logs), nil
}

func (f *startFake) IPAddress(ctx context.Context, id string) (string, error) { return f.ip, nil }

func (f *startFake) ExecUser(ctx context.Context, id, user string, cmd []string) ([]byte, error) {
	f.execs = append(f.execs, user+" "+strings.Join(cmd, " "))
	switch strings.Join(cmd, " ") {
	case "cat /proc/net/tcp":
		return []byte(f.tcp()), nil
	case "cat /proc/net/tcp6":
		return []byte(f.tcp6()), nil
	}
	return nil, errors.New("fake exec: no answer for " + strings.Join(cmd, " "))
}

// tcpTable is the text of /proc/net/tcp with a socket in the listening state per port, and one
// established connection that is not a server.
func tcpTable(ports ...int) string {
	text := "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n"
	for i, p := range ports {
		text += fmt.Sprintf("  %d: 00000000:%04X 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 1 1 0\n", i, p)
	}
	return text + "  9: 0100007F:9999 0100007F:0050 01 00000000:00000000 00:00000000 00000000     0        0 2 1 0\n"
}

type startScene struct {
	d     *startFake
	clock *fakeClock
	// listening are the ports the container listens on at the moment
	listening func() []int
	o         StartOptions
}

func newStartScene() *startScene {
	clock := &fakeClock{t: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	s := &startScene{clock: clock}
	s.d = &startFake{clock: clock, have: true, ip: "172.18.0.2", cfg: &docker.ImageConfig{OS: "linux", ExposedPorts: []string{"3306/tcp", "33060/tcp", "53/udp"}}}
	s.listening = func() []int { return []int{3306, 33060} }
	s.d.tcp = func() string { return tcpTable(s.listening()...) }
	s.d.tcp6 = func() string { return tcpTable() }
	s.o = StartOptions{Image: "db:1", now: clock.now, sleep: clock.sleep}
	return s
}

func TestStartCreateOptions(t *testing.T) {
	s := newStartScene()
	ep := []string{"/entry.sh"}
	s.o.Entrypoint = &ep
	s.o.Cmd = []string{"mysqld"}
	s.o.Env = []string{"A=1"}
	s.o.WorkingDir = "/srv"
	s.o.User = "999"
	s.o.Binds = []string{"/h:/c:ro"}
	s.o.Network = "dock2nano-0a0a0a0a"
	s.o.NetworkAliases = []string{"db"}
	if _, err := Start(context.Background(), s.d, s.o); err != nil {
		t.Fatal(err)
	}
	if len(s.d.creates) != 1 {
		t.Fatalf("%d creates", len(s.d.creates))
	}
	got := s.d.creates[0]
	if !containerName.MatchString(got.Name) {
		t.Errorf("name %q", got.Name)
	}
	got.Name = ""
	want := docker.CreateOptions{
		Image: "db:1", Entrypoint: &ep, Cmd: []string{"mysqld"}, Env: []string{"A=1"}, WorkingDir: "/srv", User: "999",
		Labels: []string{"dock2nano=1"}, Binds: []string{"/h:/c:ro"}, Network: "dock2nano-0a0a0a0a", NetworkAliases: []string{"db"},
	}
	equal(t, "create options", got, want)
	equal(t, "started", s.d.started, []string{"dep-1"})
}

func TestStartReadyWhenAPortListens(t *testing.T) {
	s := newStartScene()
	// nothing listens for 3 seconds, then the server opens 3306 only
	s.listening = func() []int {
		if s.clock.now().Sub(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)) >= 3*time.Second {
			return []int{3306}
		}
		return nil
	}
	r, err := Start(context.Background(), s.d, s.o)
	if err != nil {
		t.Fatal(err)
	}
	// 3306 opens at 3 seconds; 33060 never does: the grace of 10 seconds ends the wait
	if s.clock.sleeps != 13 {
		t.Errorf("slept %d times, want 13", s.clock.sleeps)
	}
	if !slices.Contains(s.d.execs, "root cat /proc/net/tcp") {
		t.Errorf("execs = %q", s.d.execs)
	}
	equal(t, "notes", r.Notes, []string{"the container listens on 3306 but not on 33060, which the image or the file declares"})
	equal(t, "removed before Stop", s.d.removed, []string(nil))
	_ = r.Stop(context.Background())
	equal(t, "removed after Stop", s.d.removed, []string{"dep-1"})
}

func TestStartAnExposedPortThatNeverListensEndsTheWaitWithANote(t *testing.T) {
	s := newStartScene()
	// rabbitmq: 5671 listens only with TLS, 5672 listens
	s.d.cfg.ExposedPorts = []string{"5671/tcp", "5672/tcp"}
	s.listening = func() []int { return []int{5672} }
	r, err := Start(context.Background(), s.d, s.o)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "slept", s.clock.sleeps, 10)
	equal(t, "notes", r.Notes, []string{"the container listens on 5672 but not on 5671, which the image or the file declares"})
}

func TestStartWaitsForEveryExposedPort(t *testing.T) {
	s := newStartScene()
	// mysqld opens its X port (33060) first and 3306 five seconds later: a client
	// that connects when only 33060 listens is refused
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s.listening = func() []int {
		d := s.clock.now().Sub(start)
		switch {
		case d >= 5*time.Second:
			return []int{3306, 33060}
		case d >= 2*time.Second:
			return []int{33060}
		}
		return nil
	}
	if _, err := Start(context.Background(), s.d, s.o); err != nil {
		t.Fatal(err)
	}
	equal(t, "slept", s.clock.sleeps, 5)
}

func TestStartAPortOfAnotherNumberThanTheExposedOneIsReady(t *testing.T) {
	s := newStartScene()
	// nginx with a user configuration on 8080 never opens the exposed 80
	s.d.cfg.ExposedPorts = []string{"80/tcp"}
	s.listening = func() []int { return []int{8080} }
	r, err := Start(context.Background(), s.d, s.o)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "notes", r.Notes, []string{"the container listens on 8080 but not on 80, which the image or the file declares"})
	equal(t, "slept", s.clock.sleeps, 10)
}

func TestStartListeningOnTcp6IsReady(t *testing.T) {
	s := newStartScene()
	s.listening = func() []int { return nil }
	s.d.cfg.ExposedPorts = []string{"3306/tcp"}
	s.d.tcp6 = func() string { return tcpTable(3306) }
	if _, err := Start(context.Background(), s.d, s.o); err != nil {
		t.Fatal(err)
	}
	equal(t, "slept", s.clock.sleeps, 0)
}

func TestStartDeadlineOfARunningContainerKeepsIt(t *testing.T) {
	s := newStartScene()
	s.listening = func() []int { return nil }
	s.o.Wait = 5 * time.Second
	r, err := Start(context.Background(), s.d, s.o)
	if err != nil || r == nil {
		t.Fatalf("r = %v, err = %v", r, err)
	}
	equal(t, "notes", r.Notes, []string{"the container was running but listens on no port after 5 seconds"})
	equal(t, "slept", s.clock.sleeps, 5)
	equal(t, "removed", s.d.removed, []string(nil))
	equal(t, "stopped", s.d.stopped, []string(nil))
}

func TestStartNoPortImageNotUpWithinWait(t *testing.T) {
	s := newStartScene()
	s.listening = func() []int { return nil }
	s.d.logs = "booting\n"
	s.d.cfg.ExposedPorts = nil
	// an image without ports that cannot stay up for 3 seconds within a wait of 2
	s.o.Wait = 2 * time.Second
	r, err := Start(context.Background(), s.d, s.o)
	if err == nil || r != nil {
		t.Fatalf("r = %v, err = %v", r, err)
	}
	if !strings.Contains(err.Error(), "did not stay up within 2s") || !strings.Contains(err.Error(), "booting") {
		t.Errorf("err = %v", err)
	}
	equal(t, "removed", s.d.removed, []string{"dep-1"})
}

func TestStartExitsBeforeReady(t *testing.T) {
	s := newStartScene()
	s.listening = func() []int { return nil }
	s.d.exitAt = s.clock.now().Add(2 * time.Second)
	s.o.Env = []string{"PASSWORD=s3cret-pw"}
	s.d.logs = strings.Repeat("old line\n", 200) + "last s3cret-pw\n"
	r, err := Start(context.Background(), s.d, s.o)
	if err == nil || r != nil {
		t.Fatalf("r = %v, err = %v", r, err)
	}
	msg := err.Error()
	if !strings.Contains(msg, "stopped before it was ready") || !strings.Contains(msg, "last ***") || strings.Contains(msg, "s3cret-pw") {
		t.Errorf("err = %q", msg)
	}
	_, tail, _ := strings.Cut(msg, "ready: ")
	// the error of stopping the container is joined after the log
	tail, _, _ = strings.Cut(tail, "\nstopping container")
	if len(tail) > 1024 {
		t.Errorf("log in the error has %d bytes, it starts %q and ends %q", len(tail), tail[:60], tail[len(tail)-60:])
	}
	equal(t, "removed", s.d.removed, []string{"dep-1"})
	equal(t, "stopped", s.d.stopped, []string{"dep-1"})
}

func TestStartImageWithoutPortsStaysUpThreeSeconds(t *testing.T) {
	s := newStartScene()
	s.d.cfg.ExposedPorts = nil
	if _, err := Start(context.Background(), s.d, s.o); err != nil {
		t.Fatal(err)
	}
	if got := s.clock.now().Sub(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); got != 3*time.Second {
		t.Errorf("waited %s, want 3s", got)
	}
	// the sockets are not asked for: only the 3 seconds count
	equal(t, "execs", s.d.execs, []string(nil))

	s = newStartScene()
	s.d.cfg.ExposedPorts = []string{"53/udp"}
	s.d.exitAt = s.clock.now().Add(2 * time.Second)
	if r, err := Start(context.Background(), s.d, s.o); err == nil || r != nil {
		t.Fatalf("a container that stops at 2s was ready: %v", err)
	}
	equal(t, "removed", s.d.removed, []string{"dep-1"})
}

func TestStartCancelRemovesTheContainer(t *testing.T) {
	s := newStartScene()
	s.listening = func() []int { return nil }
	ctx, cancel := context.WithCancel(context.Background())
	s.o.sleep = func(ctx context.Context, d time.Duration) error {
		cancel()
		return ctx.Err()
	}
	r, err := Start(ctx, s.d, s.o)
	if r != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("r = %v, err = %v", r, err)
	}
	equal(t, "removed", s.d.removed, []string{"dep-1"})
}

func TestRunningStopRemovesEvenWhenStopFails(t *testing.T) {
	s := newStartScene()
	r, err := Start(context.Background(), s.d, s.o)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := r.Stop(ctx); err == nil || !strings.Contains(err.Error(), "stop failed") {
		t.Errorf("err = %v", err)
	}
	equal(t, "removed", s.d.removed, []string{"dep-1"})
	// the context given to Stop was cancelled, the ones used for the calls were not
	equal(t, "context errors at stop", s.d.stopCtxErr, []error{nil})
	equal(t, "context errors at removal", s.d.removeCtxErr, []error{nil})
	if err := r.Stop(context.Background()); err != nil {
		t.Errorf("second Stop: %v", err)
	}
	equal(t, "removed once", s.d.removed, []string{"dep-1"})
}

func TestStartImageMissingWithoutPull(t *testing.T) {
	s := newStartScene()
	s.d.have = false
	if _, err := Start(context.Background(), s.d, s.o); err == nil {
		t.Fatal("no error")
	}
	s.o.Pull = true
	if _, err := Start(context.Background(), s.d, s.o); err != nil {
		t.Fatal(err)
	}
	equal(t, "pulled", s.d.pulled, []string{"db:1"})
}

func TestObservePassesTheNetworkToTheTracedContainer(t *testing.T) {
	s := newScene(t)
	s.o.Network = "dock2nano-0a0a0a0a"
	s.o.NetworkAliases = []string{"app"}
	if _, err := s.observe(t, context.Background()); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, c := range s.d.creates {
		if c.User == "0" {
			n++
			equal(t, "network", c.Network, "dock2nano-0a0a0a0a")
			equal(t, "aliases", c.NetworkAliases, []string{"app"})
		} else if c.Network != "" || c.NetworkAliases != nil {
			t.Errorf("a helper container got the network: %+v", c)
		}
	}
	if n != 1 {
		t.Errorf("%d traced containers", n)
	}
}

func TestObserveRedactOnlyValuesOfSecretNames(t *testing.T) {
	s := newScene(t)
	s.o.Env = []string{"DB_NAME=petclinic", "DB_PASSWORD=hunter22", "API_KEY=abcdef123", "PETCLINIC=zzzzzzzz"}
	r := &run{o: s.o}
	got := r.redact("/opt/applications/petclinic/WEB-INF hunter22 abcdef123 zzzzzzzz")
	want := "/opt/applications/petclinic/WEB-INF *** *** zzzzzzzz"
	if got != want {
		t.Errorf("redact = %q, want %q", got, want)
	}
}

func TestObserveRedactHidesValuesFromSixBytes(t *testing.T) {
	r := &run{o: Options{Env: []string{"API_KEY=abcde", "DB_PASSWORD=fghijk"}}}
	equal(t, "redacted", r.redact("abcde fghijk"), "abcde ***")
}

func TestObserveRedactSecretsByNameAndByShape(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  string
		text string
		want string
	}{
		{"url with a user", "DATABASE_URL=postgres://app:s3cr3tpw@db/app", "connect postgres://app:s3cr3tpw@db/app failed", "connect postgres://***@db/app failed"},
		{"jdbc url with a user", "JDBC_URL=jdbc:mysql://app:s3cr3tpw@db/x", "bad jdbc:mysql://app:s3cr3tpw@db/x", "bad jdbc:mysql://***@db/x"},
		{"password with a hash", "DATABASE_URL=postgres://app:p#ss1234@db/x", "see postgres://app:p#ss1234@db/x end", "see postgres://***@db/x end"},
		{"password with a bad escape", "DATABASE_URL=postgres://app:100%zz@db/x", "see postgres://app:100%zz@db/x", "see postgres://***@db/x"},
		{"password that starts with digits", "DATABASE_URL=postgres://app:2024/spring@db/x", "see postgres://app:2024/spring@db/x", "see postgres://***@db/x"},
		{"hash after digits", "DATABASE_URL=postgres://app:5#xyz12@db/x", "see postgres://app:5#xyz12@db/x", "see postgres://***@db/x"},
		{"an at sign in a path is not a user", "REGISTRY=https://registry.example/@scope/pkg", "https://registry.example/@scope/pkg", "https://registry.example/@scope/pkg"},
		{"a user without a password", "REPO=https://abcdef123456@git.example/x", "clone https://abcdef123456@git.example/x", "clone https://***@git.example/x"},
		{"a scope after a port is over-redacted", "REGISTRY=https://reg.example:443/@scope/pkg", "https://reg.example:443/@scope/pkg", "https://***@scope/pkg"},
		{"pwd name", "MYSQL_PWD=s3cr3tpw", "login with s3cr3tpw", "login with ***"},
		{"dsn name", "SENTRY_DSN=https://abcdef123456@o1.ingest.sentry.io/1", "to https://abcdef123456@o1.ingest.sentry.io/1 now", "to *** now"},
		{"password in a query", "JDBC_URL=jdbc:mysql://db/x?user=u&password=s3cr3tpw", "url jdbc:mysql://db/x?user=u&password=s3cr3tpw and s3cr3tpw", "url jdbc:mysql://db/x?user=u&password=*** and ***"},
		{"pwd in a semicolon string", "CONN=Server=db;Uid=u;Pwd=abc;Database=x", "Server=db;Uid=u;Pwd=abc;Database=x", "Server=db;Uid=u;Pwd=***;Database=x"},
		{"the variable PWD is a directory", "PWD=/srv/app", "in /srv/app", "in /srv/app"},
		{"OLDPWD is a directory", "OLDPWD=/srv/old", "in /srv/old", "in /srv/old"},
		{"a name is left alone", "DB_NAME=petclinic", "database petclinic", "database petclinic"},
		{"a url without a user", "URL=http://db:8080/x", "http://db:8080/x", "http://db:8080/x"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &run{o: Options{Env: []string{tc.env}}}
			equal(t, "redacted", r.redact(tc.text), tc.want)
		})
	}
}

func TestPasswdNameSkipsCommentLines(t *testing.T) {
	data := []byte("#ghost:x:472:0:comment:/h:/bin/false\nreal:x:472:0:r:/h:/bin/sh\n")
	equal(t, "name", passwdName(data, 472), "real")
	equal(t, "only a comment", passwdName([]byte("#ghost:x:472:0\n"), 472), "")
}

func TestResolveUserWithTooManyDigitsIsObservedAsRoot(t *testing.T) {
	r := &run{once: map[string]bool{}}
	for _, who := range []string{"99999999999", "4294967296:5"} {
		got, home, err := r.resolveUser(context.Background(), "img:1", who, nil)
		if err != nil || got != "" || home != "" {
			t.Errorf("user %q: got %q, %q, %v, want root", who, got, home, err)
		}
	}
	equal(t, "warnings", r.warn, []string{
		`the image runs as "99999999999", which is not a uid; it was observed as root`,
		`the image runs as "4294967296", which is not a uid; it was observed as root`,
	})

	// a name that holds digits is a name; it has no entry in /etc/passwd of the scene, which is said
	s := newScene(t)
	s.d.cfg.User = "12ab"
	s.d.cfg.Env = []string{"PATH=/usr/bin"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	traced := s.d.creates[len(s.d.creates)-1]
	if i := slices.Index(*traced.Entrypoint, "-u"); i < 0 || (*traced.Entrypoint)[i+1] != "12ab" {
		t.Errorf("entrypoint = %q, want -u 12ab", *traced.Entrypoint)
	}
	var said []string
	for _, w := range res.Warnings {
		if strings.Contains(w, "the image runs as") {
			said = append(said, w)
		}
	}
	if len(said) != 1 || !strings.Contains(said[0], "12ab, whose home directory is not known") {
		t.Errorf("warnings = %q, want one about the home of 12ab", said)
	}
}

// a user that /etc/passwd of the image does not give a home, or cannot be read: said, never silent
func TestObserveSaysWhenTheHomeOfTheUserIsNotKnown(t *testing.T) {
	for _, tc := range []struct {
		name     string
		noPasswd bool
		passwd   string
		env      []string
		options  []string
		why      string // empty: no warning
	}{
		{"no entry", false, "root:x:0:0:root:/root:/bin/sh\n", []string{"PATH=/usr/bin"}, nil, "has no entry with an absolute home"},
		{"a relative home", false, "node:x:1000:1000::home:/bin/sh\n", []string{"PATH=/usr/bin"}, nil, "has no entry with an absolute home"},
		{"no /etc/passwd", true, "", []string{"PATH=/usr/bin"}, nil, "could not be read"},
		{"the image sets HOME: no warning", true, "", []string{"PATH=/usr/bin", "HOME=/app"}, nil, ""},
		{"the options set HOME: no warning", false, "root:x:0:0:root:/root:/bin/sh\n", []string{"PATH=/usr/bin"}, []string{"HOME=/srv"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newScene(t)
			s.d.cfg.User = "node"
			s.d.cfg.Env = tc.env
			s.o.Env = tc.options
			if !tc.noPasswd {
				s.d.files["/etc/passwd"] = entry{data: tc.passwd}
			}
			res, err := s.observe(t, context.Background())
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, w := range res.Warnings {
				if strings.Contains(w, "node, whose home directory is not known") {
					found = true
					if tc.why == "" || !strings.Contains(w, tc.why) {
						t.Errorf("warning %q, want %q", w, tc.why)
					}
				}
			}
			if tc.why != "" && !found {
				t.Errorf("warnings = %q, want one that says the home of node is not known (%s)", res.Warnings, tc.why)
			}
		})
	}
}

func TestPasswdHome(t *testing.T) {
	data := []byte("root:x:0:0:root:/root:/bin/sh\n#node:x:1:1::/commented:/bin/sh\nnode:x:1000:1000::/home/node:/bin/sh\nnobody:x:65534:65534::/nonexistent:/sbin/nologin\nrel:x:5:5::home:/bin/sh\nshort:x:6:6\n")
	equal(t, "node", passwdHome(data, "node"), "/home/node")
	equal(t, "root", passwdHome(data, "root"), "/root")
	equal(t, "relative home", passwdHome(data, "rel"), "")
	equal(t, "short line", passwdHome(data, "short"), "")
	equal(t, "absent", passwdHome(data, "ghost"), "")
	equal(t, "empty name", passwdHome(data, ""), "")
}

// A program that runs as the user of the image is given the home of that user: the container
// starts as root and docker sets HOME=/root, where the user cannot write (pm2 of directus).
func TestObserveGivesTheProgramTheHomeOfItsUser(t *testing.T) {
	passwd := "root:x:0:0:root:/root:/bin/sh\nnode:x:1000:1000::/home/node:/bin/sh\n"
	for _, tc := range []struct {
		name  string
		user  string
		env   []string
		extra []string
		want  string
	}{
		{"a name", "node", []string{"PATH=/usr/bin"}, nil, "HOME=/home/node"},
		{"a uid", "1000:1000", []string{"PATH=/usr/bin"}, nil, "HOME=/home/node"},
		{"guard, passes without the change: the image sets HOME", "node", []string{"PATH=/usr/bin", "HOME=/app"}, nil, ""},
		{"guard, passes without the change: the options set HOME", "node", []string{"PATH=/usr/bin"}, []string{"HOME=/srv"}, ""},
		{"guard, passes without the change: root", "", []string{"PATH=/usr/bin"}, nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newScene(t)
			s.d.cfg.User = tc.user
			s.d.cfg.Env = tc.env
			s.o.Env = tc.extra
			s.d.files["/etc/passwd"] = entry{data: passwd}
			if _, err := s.observe(t, context.Background()); err != nil {
				t.Fatal(err)
			}
			traced := s.d.creates[len(s.d.creates)-1]
			var homes []string
			for _, e := range traced.Env {
				if strings.HasPrefix(e, "HOME=") {
					homes = append(homes, e)
				}
			}
			if tc.want == "" {
				if len(homes) != len(tc.extra) {
					t.Errorf("HOME in the env of the traced container = %q, want none added", homes)
				}
				return
			}
			equal(t, "HOME of the traced container", homes, []string{tc.want})
		})
	}
}

// noIDDocker makes a container without giving its id.
type noIDDocker struct {
	Docker
	removed []string
}

func (d *noIDDocker) Create(ctx context.Context, o docker.CreateOptions) (string, error) {
	return "", nil
}

func (d *noIDDocker) Remove(ctx context.Context, id string, force bool) error {
	d.removed = append(d.removed, id)
	return nil
}

func TestCreateWithoutAnIDIsAnErrorAndIsRemovedByName(t *testing.T) {
	d := &noIDDocker{}
	r := &run{d: d}
	id, err := r.create(context.Background(), docker.CreateOptions{Image: "img:1"})
	if id != "" || err == nil || err.Error() != "Docker gave no container id" {
		t.Fatalf("id = %q, err = %v", id, err)
	}
	if len(d.removed) != 1 || !containerName.MatchString(d.removed[0]) {
		t.Errorf("removed = %q, want the name of the container", d.removed)
	}
}

func TestObserveStoppedLogIsCutAtAWholeLine(t *testing.T) {
	s := newScene(t)
	s.d.notRunning = true
	var lines, want []string
	for i := 0; i < 30; i++ {
		line := fmt.Sprintf("L%02d", i) + strings.Repeat("x", 96)
		lines = append(lines, line)
		if i >= 10 {
			want = append(want, line)
		}
	}
	// 2999 bytes once trimmed: the last 2048 start inside line 9, which is dropped
	s.d.logs = strings.Join(lines, "\n") + "\n"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "stopped log", res.StoppedLog, strings.Join(want, "\n"))
}

func TestObserveStoppedLogDropsABrokenCharacter(t *testing.T) {
	s := newScene(t)
	s.d.notRunning = true
	// 3001 bytes: the last 2048 start in the middle of a two-byte character
	s.d.logs = strings.Repeat("\u00e9", 1500) + "b"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "stopped log", res.StoppedLog, strings.Repeat("\u00e9", 1023)+"b")
}

func TestStartLogTailDropsABrokenCharacter(t *testing.T) {
	s := newStartScene()
	s.listening = func() []int { return nil }
	s.d.exitAt = s.clock.now().Add(2 * time.Second)
	s.d.logs = strings.Repeat("\u00e9", 1500) + "b"
	r, err := Start(context.Background(), s.d, s.o)
	if err == nil || r != nil {
		t.Fatalf("r = %v, err = %v", r, err)
	}
	want := "stopped before it was ready: " + strings.Repeat("\u00e9", 511) + "b\n"
	if !strings.Contains(err.Error(), want) {
		t.Errorf("err = %q, want it to hold the end of the log without the broken character", err)
	}
}

// flakyProber fails its first request and answers the others.
type flakyProber struct {
	urls []string
}

func (p *flakyProber) Get(ctx context.Context, url, host string) (int, []byte, error) {
	p.urls = append(p.urls, url)
	if len(p.urls) == 1 {
		return 0, nil, errors.New("connection refused")
	}
	return 200, nil, nil
}

func TestObserveAPortThatFailedAndWasAskedLaterDoesNotWarn(t *testing.T) {
	s := newScene(t)
	p := &flakyProber{}
	s.o.Probe = p
	s.o.Seconds = 6
	s.d.cfg.ExposedPorts = []string{"8080/tcp"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "urls", p.urls, []string{"http://172.17.0.2:8080/", "http://172.17.0.2:8080/"})
	equal(t, "warnings", res.Warnings, []string(nil))
}

func TestObserveARepeatedWarningIsGivenOnce(t *testing.T) {
	s := newScene(t)
	s.o.Seconds = 6
	// the table is asked for at every poll, and every poll fails
	delete(s.d.exec, "cat /proc/net/tcp")
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "polls", s.clock.sleeps, 3)
	equal(t, "warnings", res.Warnings, []string{"could not read /proc/net/tcp: fake exec: no answer for cat /proc/net/tcp"})
}

func TestStartFailureOfTheContainerRemovesIt(t *testing.T) {
	s := newStartScene()
	s.d.startErr = errors.New("cannot start")
	r, err := Start(context.Background(), s.d, s.o)
	if r != nil || err == nil || !strings.Contains(err.Error(), "observe: start: starting the container: cannot start") {
		t.Fatalf("r = %v, err = %v", r, err)
	}
	equal(t, "stopped", s.d.stopped, []string{"dep-1"})
	equal(t, "removed", s.d.removed, []string{"dep-1"})
}

// noAddress is a Docker that cannot give the address of a container.
type noAddress struct {
	Docker
}

func TestStartWithoutAnAddresserIsReady(t *testing.T) {
	s := newStartScene()
	r, err := Start(context.Background(), noAddress{s.d}, s.o)
	if err != nil || r == nil {
		t.Fatalf("r = %v, err = %v", r, err)
	}
	equal(t, "notes", r.Notes, []string(nil))
	equal(t, "removed", s.d.removed, []string(nil))
}

func TestStartWithoutAnAddresserAndNothingListeningKeepsTheContainerWithANote(t *testing.T) {
	s := newStartScene()
	s.listening = func() []int { return nil }
	s.o.Wait = 3 * time.Second
	r, err := Start(context.Background(), noAddress{s.d}, s.o)
	if err != nil || r == nil {
		t.Fatalf("r = %v, err = %v", r, err)
	}
	equal(t, "notes", r.Notes, []string{"the container was running but listens on no port after 3 seconds"})
}

func TestStartDeadlineOfAContainerThatExitedIsAnError(t *testing.T) {
	s := newStartScene()
	s.listening = func() []int { return nil }
	s.o.Wait = 5 * time.Second
	// it exits at the moment of the deadline
	s.d.exitAt = s.clock.now().Add(5 * time.Second)
	s.d.logs = "crashed\n"
	r, err := Start(context.Background(), s.d, s.o)
	if r != nil || err == nil || !strings.Contains(err.Error(), "stopped before it was ready: crashed") {
		t.Fatalf("r = %v, err = %v", r, err)
	}
	equal(t, "removed", s.d.removed, []string{"dep-1"})
}

func TestStartWithoutAWayToReadTheSocketsIsReadyByStayingUpAndSaysSo(t *testing.T) {
	s := newStartScene()
	// an image without cat: every docker exec fails
	s.d.tcp = func() string { panic("not used") }
	d := &noCat{startFake: s.d}
	r, err := Start(context.Background(), d, s.o)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Notes) != 1 || !strings.Contains(r.Notes[0], "could not read /proc/net/tcp6") || strings.Contains(r.Notes[0], "listens on no port") || !strings.Contains(r.Notes[0], "stayed up for 3 seconds") {
		t.Errorf("notes = %q", r.Notes)
	}
	equal(t, "slept", s.clock.sleeps, 3)
}

// noCat is a startFake whose exec cannot run cat.
type noCat struct{ *startFake }

func (n *noCat) ExecUser(ctx context.Context, id, user string, cmd []string) ([]byte, error) {
	return nil, errors.New("exec: \"cat\": executable file not found in $PATH")
}

func TestStartGraceEndsAtTheDeadlineWithTheMissingPorts(t *testing.T) {
	s := newStartScene()
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	// 33060 listens at 55 seconds, 3306 never: the deadline of 60 seconds comes before the grace
	s.listening = func() []int {
		if s.clock.now().Sub(start) >= 55*time.Second {
			return []int{33060}
		}
		return nil
	}
	r, err := Start(context.Background(), s.d, s.o)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "notes", r.Notes, []string{"the container listens on 33060 but not on 3306, which the image or the file declares"})
}

func TestStartWaitsForThePortsOfTheFileToo(t *testing.T) {
	s := newStartScene()
	// an image that exposes nothing; the file says the service listens on 8080, which opens at 4 s
	s.d.cfg.ExposedPorts = nil
	s.o.Ports = []int{8080}
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s.listening = func() []int {
		if s.clock.now().Sub(start) >= 4*time.Second {
			return []int{8080}
		}
		return nil
	}
	r, err := Start(context.Background(), s.d, s.o)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "slept", s.clock.sleeps, 4)
	equal(t, "notes", r.Notes, []string(nil))
}

func TestStartWithoutAnImageIsAnError(t *testing.T) {
	s := newStartScene()
	s.o.Image = ""
	r, err := Start(context.Background(), s.d, s.o)
	if r != nil || err == nil || err.Error() != "observe: start: no image given" {
		t.Fatalf("r = %v, err = %v", r, err)
	}
	equal(t, "created", len(s.d.creates), 0)
}

func TestObserveForksBeforeTheProgramStartedAreNotChildren(t *testing.T) {
	s := newScene(t)
	// the process that is the program forks first and executes the program afterwards
	s.d.traceTxt = strings.Replace(sceneTrace, "11 execve(", "11 fork() = 20\n11 execve(", 1)
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "children", res.Children, 0)
	equal(t, "child calls", res.ChildCalls, []string(nil))
}

func TestObservePassesOverALauncherAndNamesTheCommands(t *testing.T) {
	s := newScene(t)
	// the shell form of CMD forks for its first command and executes its last, with a secret in the
	// arguments: only names come out
	s.o.Env = []string{"API_KEY=supersecretvalue"}
	tr := strings.Replace(sceneTrace, `"/usr/bin/app", ["app", "--serve"]`, `"/bin/sh", ["sh", "-c", "npm run migrate && npm start --key supersecretvalue"]`, 1)
	s.d.traceTxt = tr + "11 clone(child_stack=NULL, flags=CLONE_VM|SIGCHLD) = 12\n" + `12 execve("/usr/local/bin/node", ["node", "/usr/local/bin/npm", "run", "migrate"], 0x7ffd /* 4 vars */) = 0` + "\n" +
		"12 +++ exited with 0 +++\n" +
		`11 execve("/usr/local/bin/node", ["node", "/usr/local/bin/npm", "start", "--key", "supersecretvalue"], 0x7ffd /* 4 vars */) = 0` + "\n" +
		"11 clone(child_stack=NULL, flags=CLONE_VM|SIGCHLD) = 13\n" + `13 execve("/bin/sh", ["sh", "-c", "node server.js --token abc123"], 0x7ffd /* 4 vars */) = 0` + "\n" +
		"13 clone(child_stack=NULL, flags=CLONE_VM|SIGCHLD) = 14\n" + `14 execve("/usr/bin/app", ["app", "--serve"], 0x7ffd /* 4 vars */) = 0` + "\n"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "program", res.Program, "/usr/bin/app")
	equal(t, "passed over", res.PassedOver, []string{"sh -c", `npm (script "start")`, "sh -c"})
	equal(t, "not run", res.NotRun, []string{`npm (script "migrate")`})
}

func TestObserveScriptThatRunsNpmNamesTheLauncherChild(t *testing.T) {
	s := newScene(t)
	tr := strings.Replace(sceneTrace, `"/usr/bin/app", ["app", "--serve"]`, `"/usr/bin/app", ["app", "--serve"]`, 1)
	s.d.traceTxt = tr + "11 clone(child_stack=NULL, flags=CLONE_VM|SIGCHLD) = 12\n" + `12 execve("/usr/local/bin/node", ["node", "/usr/local/bin/npm", "start"], 0x7ffd /* 4 vars */) = 0` + "\n"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "program", res.Program, "/usr/bin/app")
	equal(t, "child launchers", res.ChildLaunchers, []string{`npm (script "start")`})
	equal(t, "passed over", res.PassedOver, []string(nil))
}

func TestObserveAliasOfACarriedPathIsACopy(t *testing.T) {
	s := newScene(t)
	// the paths are asked for in order: the file first, then the link that leads to it
	s.d.traceTxt += `11 openat(AT_FDCWD, "/aa-file", O_RDONLY) = 8` + "\n" + `11 openat(AT_FDCWD, "/zz-link", O_RDONLY) = 9` + "\n"
	s.d.files["/aa-file"] = entry{data: "target"}
	s.d.files["/zz-link"] = entry{link: "/aa-file"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(res.Sysroot, "zz-link"))
	if err != nil || string(got) != "target" {
		t.Errorf("zz-link = %q, %v", got, err)
	}
	equal(t, "warnings", res.Warnings, []string(nil))
}

func TestParseStatusIDs(t *testing.T) {
	for _, tc := range []struct {
		name     string
		text     string
		uid, gid int
		ok       bool
	}{
		{"both", "Uid:\t1\t2\t3\t4\nGid:\t5\t6\t7\t8\n", 2, 6, true},
		{"root", "Uid:\t0\t0\t0\t0\nGid:\t0\t0\t0\t0\n", 0, 0, true},
		{"no gid line", "Uid:\t1\t2\t3\t4\n", -1, -1, false},
		{"no uid line", "Gid:\t1\t2\t3\t4\n", -1, -1, false},
		{"negative", "Uid:\t1\t-2\t3\t4\nGid:\t5\t6\t7\t8\n", -1, -1, false},
		{"one field", "Uid:\t1\nGid:\t5\t6\n", -1, -1, false},
		{"not a number", "Uid:\ta\tb\nGid:\t1\t1\n", -1, -1, false},
		{"empty", "", -1, -1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			uid, gid, ok := parseStatusIDs(tc.text)
			if uid != tc.uid || gid != tc.gid || ok != tc.ok {
				t.Errorf("got %d %d %v, want %d %d %v", uid, gid, ok, tc.uid, tc.gid, tc.ok)
			}
		})
	}
}

func TestObserveProbeIsBoundedByTheEndOfTheObservation(t *testing.T) {
	s := newScene(t)
	s.d.cfg.ExposedPorts = []string{"80/tcp"}
	if _, err := s.observe(t, context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(s.probe.urls) == 0 || len(s.probe.limits) != len(s.probe.urls) {
		t.Fatalf("urls %v, limits %v", s.probe.urls, s.probe.limits)
	}
	for _, l := range s.probe.limits {
		if l <= 0 || l > 5*time.Minute {
			t.Errorf("a question was given %v", l)
		}
	}
}

func TestStartCancelledWhileSocketsCannotBeReadIsAnError(t *testing.T) {
	s := newStartScene()
	ctx, cancel := context.WithCancel(context.Background())
	// the exec fails and the context ends at the poll after 3 seconds, when the container
	// would be taken as ready
	d := &cancelOnExec{startFake: s.d, cancel: cancel, clock: s.clock, at: time.Date(2026, 1, 1, 0, 0, 3, 0, time.UTC)}
	if r, err := Start(ctx, d, s.o); err == nil || r != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("r = %v, err = %v", r, err)
	}
}

// cancelOnExec fails every exec, and cancels the context from the time at.
type cancelOnExec struct {
	*startFake
	cancel context.CancelFunc
	clock  *fakeClock
	at     time.Time
}

func (c *cancelOnExec) ExecUser(ctx context.Context, id, user string, cmd []string) ([]byte, error) {
	if !c.clock.now().Before(c.at) {
		c.cancel()
		return nil, context.Canceled
	}
	return nil, errors.New("exec failed")
}

func TestStartServerForTheSetUpThatEndsDoesNotUseUpTheGrace(t *testing.T) {
	s := newStartScene()
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	// a temporary server on 3306 from 2 s to 4 s, then the real one: 3306 at 20 s, 33060 at 22 s
	s.listening = func() []int {
		d := s.clock.now().Sub(start)
		switch {
		case d >= 22*time.Second:
			return []int{3306, 33060}
		case d >= 20*time.Second:
			return []int{3306}
		case d >= 2*time.Second && d < 4*time.Second:
			return []int{3306}
		}
		return nil
	}
	r, err := Start(context.Background(), s.d, s.o)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "notes", r.Notes, []string(nil))
	equal(t, "slept", s.clock.sleeps, 22)
}

func TestStartOneFailedReadDoesNotSkipTheWaitForTheOtherPorts(t *testing.T) {
	s := newStartScene()
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s.listening = func() []int {
		if s.clock.now().Sub(start) >= 4*time.Second {
			return []int{3306, 33060}
		}
		return []int{3306}
	}
	// the exec fails once, at 3 seconds (when the container would be taken as ready), after 3306 was seen
	d := &failOnceAt{startFake: s.d, clock: s.clock, at: start.Add(3 * time.Second)}
	r, err := Start(context.Background(), d, s.o)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "notes", r.Notes, []string(nil))
}

// failOnceAt fails every exec of one poll: the first ones at or after the time at.
type failOnceAt struct {
	*startFake
	clock  *fakeClock
	at     time.Time
	failed int
}

func (f *failOnceAt) ExecUser(ctx context.Context, id, user string, cmd []string) ([]byte, error) {
	if f.failed < 2 && !f.clock.now().Before(f.at) {
		f.failed++
		return nil, errors.New("exec failed")
	}
	return f.startFake.ExecUser(ctx, id, user, cmd)
}

func TestObserveTracerDirectoryThatStaysIsReported(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root removes any directory")
	}
	s := newScene(t)
	var locked string
	s.d.createErr = func(o docker.CreateOptions) error {
		if o.Image == "img:1" && len(o.Binds) > 0 && locked == "" {
			dir, _, _ := strings.Cut(o.Binds[0], ":")
			locked = filepath.Join(dir, "locked")
			if err := os.MkdirAll(locked, 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(locked, "f"), []byte("x"), 0o644); err != nil {
				return err
			}
			return os.Chmod(locked, 0o500)
		}
		return nil
	}
	t.Cleanup(func() {
		if locked != "" {
			os.Chmod(locked, 0o755)
			os.RemoveAll(filepath.Dir(locked))
		}
	})
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, w := range res.Warnings {
		if strings.Contains(w, "cleanup: the directory of the tracer") {
			found = true
		}
	}
	if !found {
		t.Errorf("warnings %q", res.Warnings)
	}
}

func TestStartDeadlineAfterAFailedReadKeepsTheOtherPortsNote(t *testing.T) {
	s := newStartScene()
	s.o.Wait = 20 * time.Second
	// 33060 listens from 18 seconds and 3306 never; the reads fail from 19 seconds on, so the
	// grace is not over when the deadline comes
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s.listening = func() []int {
		if s.clock.now().Sub(start) >= 18*time.Second {
			return []int{33060}
		}
		return nil
	}
	d := &failFrom{startFake: s.d, clock: s.clock, from: start.Add(19 * time.Second)}
	s.o.Ports = []int{3306}
	s.d.cfg.ExposedPorts = nil
	r, err := Start(context.Background(), d, s.o)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "notes", r.Notes, []string{"the container listens on 33060 but not on 3306, which the image or the file declares"})
}

// failFrom fails every exec from the time from.
type failFrom struct {
	*startFake
	clock *fakeClock
	from  time.Time
}

func (f *failFrom) ExecUser(ctx context.Context, id, user string, cmd []string) ([]byte, error) {
	if !f.clock.now().Before(f.from) {
		return nil, errors.New("exec failed")
	}
	return f.startFake.ExecUser(ctx, id, user, cmd)
}

func TestObserveGivesThePackageAHostsFileWithLocalhost(t *testing.T) {
	s := newScene(t)
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(res.Sysroot, "etc", "hosts"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "127.0.0.1\tlocalhost") || !strings.Contains(string(b), "::1\tlocalhost") {
		t.Errorf("/etc/hosts = %q", b)
	}
	if !res.LocalNames {
		t.Error("LocalNames is false")
	}
	equal(t, "warnings", res.Warnings, []string(nil))
}

func TestWriteLocalNamesKeepsAFileThatIsThere(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "etc", "hosts"), []byte("10.0.0.1 db\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := &run{once: map[string]bool{}}
	r.writeLocalNames(dir)
	b, _ := os.ReadFile(filepath.Join(dir, "etc", "hosts"))
	if string(b) != "10.0.0.1 db\n" {
		t.Errorf("/etc/hosts = %q", b)
	}
	if r.localNames {
		t.Error("localNames is set for a file that was there")
	}
}

func hostnameScene(t *testing.T, hostname string, files map[string]string) (*run, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, "etc", name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return hostnameRun(dir, hostname), dir
}

// hostnameRun runs writeLocalNames and writeHostname on dir.
func hostnameRun(dir, hostname string) *run {
	r := &run{once: map[string]bool{}, o: Options{Hostname: hostname}}
	r.writeLocalNames(dir)
	r.writeHostname(dir)
	return r
}

func readEtc(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "etc", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// skipUnlessDenied skips the test when path can be written although the test made it
// read-only: a directory gets a sentinel file, any other path is opened for writing. Root,
// CAP_DAC_OVERRIDE and filesystems that ignore the modes get there.
func skipUnlessDenied(t *testing.T, path string) {
	t.Helper()
	if fi, err := os.Stat(path); err == nil && fi.IsDir() {
		sentinel := filepath.Join(path, ".probe")
		if f, err := os.Create(sentinel); err == nil {
			f.Close()
			os.Remove(sentinel)
			t.Skip("the mode of the directory is not enforced here")
		}
		return
	}
	if f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0); err == nil {
		f.Close()
		t.Skip("the mode of the file is not enforced here")
	}
}

func TestWriteHostnameMakesBothFilesWhenTheSysrootHasNone(t *testing.T) {
	r, dir := hostnameScene(t, "web", nil)
	if got := readEtc(t, dir, "hostname"); got != "web-host\n" {
		t.Errorf("/etc/hostname = %q", got)
	}
	hosts := readEtc(t, dir, "hosts")
	if !strings.Contains(hosts, "127.0.0.1\tlocalhost") || !strings.Contains(hosts, "127.0.0.1\tweb-host\n") || strings.Contains(hosts, "::1\tweb-host") {
		t.Errorf("/etc/hosts = %q", hosts)
	}
	if r.hostnameMade != "web-host" {
		t.Errorf("hostnameMade = %q", r.hostnameMade)
	}
	equal(t, "warnings", r.warn, []string(nil))
	// the temporary file of the write of /etc/hostname does not stay
	entries, err := os.ReadDir(filepath.Join(dir, "etc"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	slices.Sort(names)
	equal(t, "files of /etc", names, []string{"hostname", "hosts"})
}

func TestWriteHostnameNeverMapsTheServiceNameToLoopback(t *testing.T) {
	for _, files := range []map[string]string{nil, {"hosts": "10.0.0.1 db\n"}} {
		_, dir := hostnameScene(t, "web", files)
		for _, line := range strings.Split(readEtc(t, dir, "hosts"), "\n") {
			fields := strings.Fields(line)
			if len(fields) > 1 && slices.Contains(fields[1:], "web") {
				t.Errorf("the service name is a host name of the line %q", line)
			}
		}
		if !strings.Contains(readEtc(t, dir, "hosts"), "127.0.0.1\tweb-host\n") {
			t.Errorf("/etc/hosts = %q", readEtc(t, dir, "hosts"))
		}
	}
}

func TestWriteHostnameAppendsToAHostsFileThatLacksTheName(t *testing.T) {
	// no newline at the end: one is added before the lines
	r, dir := hostnameScene(t, "web", map[string]string{"hosts": "10.0.0.1 db"})
	if got := readEtc(t, dir, "hosts"); got != "10.0.0.1 db\n127.0.0.1\tweb-host\n" {
		t.Errorf("/etc/hosts = %q", got)
	}
	if r.hostnameMade != "web-host" {
		t.Errorf("hostnameMade = %q", r.hostnameMade)
	}
	// a name that is already a name of a line on 127.0.0.1, in any case (and one in a comment is not)
	r, dir = hostnameScene(t, "web", map[string]string{"hosts": "# web-host\n127.0.0.1 db Web-Host\n"})
	if got := readEtc(t, dir, "hosts"); got != "# web-host\n127.0.0.1 db Web-Host\n" {
		t.Errorf("/etc/hosts = %q", got)
	}
	// the hostname file was written, so the claim stands
	if r.hostnameMade != "web-host" {
		t.Errorf("hostnameMade = %q", r.hostnameMade)
	}
	_, dir = hostnameScene(t, "web", map[string]string{"hosts": "# web-host\n10.0.0.1 db\n"})
	if got := readEtc(t, dir, "hosts"); got != "# web-host\n10.0.0.1 db\n127.0.0.1\tweb-host\n" {
		t.Errorf("/etc/hosts = %q", got)
	}
	// the name on another address is not the name on 127.0.0.1
	_, dir = hostnameScene(t, "web", map[string]string{"hosts": "10.0.0.1 web-host\n"})
	if got := readEtc(t, dir, "hosts"); got != "10.0.0.1 web-host\n127.0.0.1\tweb-host\n" {
		t.Errorf("/etc/hosts = %q", got)
	}
	// the name in the address column only is not a name of the line
	_, dir = hostnameScene(t, "web", map[string]string{"hosts": "web-host db\n"})
	if got := readEtc(t, dir, "hosts"); got != "web-host db\n127.0.0.1\tweb-host\n" {
		t.Errorf("/etc/hosts = %q", got)
	}
	// a name after a comment sign on a line of 127.0.0.1 is a comment, not a name of the line
	_, dir = hostnameScene(t, "web", map[string]string{"hosts": "127.0.0.1 db # web-host\n"})
	if got := readEtc(t, dir, "hosts"); got != "127.0.0.1 db # web-host\n127.0.0.1\tweb-host\n" {
		t.Errorf("/etc/hosts = %q", got)
	}
}

func TestWriteHostnameReplacesARegularHostnameFile(t *testing.T) {
	for _, content := range []string{"mine\n", "", "two words\n", "web-host\n"} {
		r, dir := hostnameScene(t, "web", map[string]string{"hostname": content, "hosts": "10.0.0.1 db\n"})
		if got := readEtc(t, dir, "hostname"); got != "web-host\n" {
			t.Errorf("%q: /etc/hostname = %q", content, got)
		}
		if got := readEtc(t, dir, "hosts"); got != "10.0.0.1 db\n127.0.0.1\tweb-host\n" {
			t.Errorf("%q: /etc/hosts = %q", content, got)
		}
		if r.hostnameMade != "web-host" {
			t.Errorf("%q: hostnameMade = %q", content, r.hostnameMade)
		}
		equal(t, "warnings", r.warn, []string(nil))
	}
}

func TestWriteHostnameDoesNotTouchAFileThatIsNotARegularFile(t *testing.T) {
	check := func(t *testing.T, r *run) {
		t.Helper()
		if r.hostnameMade != "" {
			t.Errorf("hostnameMade = %q", r.hostnameMade)
		}
		if len(r.warn) != 1 || !strings.HasPrefix(r.warn[0], NoteHostname) {
			t.Errorf("warnings = %q", r.warn)
		}
	}
	t.Run("hostname is a link", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "etc"), 0o755); err != nil {
			t.Fatal(err)
		}
		// the target is a file that can be written: only the test of the kind of file keeps the
		// name out of it (also when the test runs as root)
		target := filepath.Join(dir, "elsewhere")
		const before = "keep\n"
		if err := os.WriteFile(target, []byte(before), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(dir, "etc", "hostname")); err != nil {
			t.Fatal(err)
		}
		r := hostnameRun(dir, "web")
		check(t, r)
		if b, err := os.ReadFile(target); err != nil || string(b) != before {
			t.Errorf("the target of the link = %q, %v", b, err)
		}
		if _, err := os.Stat(filepath.Join(dir, "etc", "hosts")); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(readEtc(t, dir, "hosts"), "web-host") {
			t.Errorf("/etc/hosts = %q", readEtc(t, dir, "hosts"))
		}
	})
	t.Run("hostname is a directory", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "etc", "hostname"), 0o755); err != nil {
			t.Fatal(err)
		}
		r := hostnameRun(dir, "web")
		check(t, r)
		if strings.Contains(readEtc(t, dir, "hosts"), "web-host") {
			t.Errorf("/etc/hosts = %q", readEtc(t, dir, "hosts"))
		}
	})
	t.Run("hosts is a link", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "etc"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(dir, "elsewhere"), filepath.Join(dir, "etc", "hosts")); err != nil {
			t.Fatal(err)
		}
		r := hostnameRun(dir, "web")
		check(t, r)
		if _, err := os.Lstat(filepath.Join(dir, "elsewhere")); err == nil {
			t.Error("the link was written through")
		}
	})
	t.Run("hosts is a link to a file that can be read", func(t *testing.T) {
		// only this case tells a link that is refused from a file that cannot be read: the read of
		// the target works, so only the test of the kind of file keeps the lines out of the target
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "etc"), 0o755); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(dir, "elsewhere")
		const before = "127.0.0.1\tlocalhost\n"
		if err := os.WriteFile(target, []byte(before), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(dir, "etc", "hosts")); err != nil {
			t.Fatal(err)
		}
		r := hostnameRun(dir, "web")
		check(t, r)
		if b, err := os.ReadFile(target); err != nil || string(b) != before {
			t.Errorf("the target of the link = %q, %v", b, err)
		}
	})
	t.Run("hosts is a directory", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "etc", "hosts"), 0o755); err != nil {
			t.Fatal(err)
		}
		check(t, hostnameRun(dir, "web"))
	})
}

func TestWriteHostnameWritesNothingWhenTheHostsFileIsNotUsable(t *testing.T) {
	// no /etc/hosts at all (writeLocalNames is not run): no /etc/hostname either
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := &run{once: map[string]bool{}, o: Options{Hostname: "web"}}
	r.writeHostname(dir)
	if _, err := os.Lstat(filepath.Join(dir, "etc", "hostname")); err == nil {
		t.Error("/etc/hostname was written")
	}
	if r.hostnameMade != "" {
		t.Errorf("hostnameMade = %q", r.hostnameMade)
	}
	if len(r.warn) != 1 || !strings.HasPrefix(r.warn[0], NoteHostname) || !strings.Contains(r.warn[0], "the /etc/hosts of the package does not exist") || strings.Contains(r.warn[0], dir) {
		t.Errorf("warnings = %q", r.warn)
	}
	// /etc/hosts is a directory
	dir = t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "etc", "hosts"), 0o755); err != nil {
		t.Fatal(err)
	}
	r = hostnameRun(dir, "web")
	if _, err := os.Lstat(filepath.Join(dir, "etc", "hostname")); err == nil {
		t.Error("/etc/hostname was written next to a hosts directory")
	}
	if len(r.warn) != 1 || !strings.Contains(r.warn[0], "the /etc/hosts of the package could not be used: it is not a regular file") {
		t.Errorf("warnings = %q", r.warn)
	}
}

func TestWriteHostnameClaimsNothingWhenTheAppendFails(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "etc", "hosts"), []byte("10.0.0.1 db\n"), 0o444); err != nil {
		t.Fatal(err)
	}
	skipUnlessDenied(t, filepath.Join(dir, "etc", "hosts"))
	r := hostnameRun(dir, "web")
	if r.hostnameMade != "" {
		t.Errorf("hostnameMade = %q", r.hostnameMade)
	}
	if len(r.warn) != 1 || !strings.HasPrefix(r.warn[0], NoteHostname) || strings.Contains(r.warn[0], dir) {
		t.Errorf("warnings = %q", r.warn)
	}
	if got := readEtc(t, dir, "hosts"); got != "10.0.0.1 db\n" {
		t.Errorf("/etc/hosts = %q", got)
	}
	if _, err := os.Lstat(filepath.Join(dir, "etc", "hostname")); err == nil {
		t.Error("/etc/hostname was written although the append failed")
	}
}

func TestWriteHostnameClaimsNothingWhenTheHostnameWriteFails(t *testing.T) {
	// /etc cannot get a new file, while /etc/hosts can be appended to: the append works and the
	// write of /etc/hostname fails
	dir := t.TempDir()
	etc := filepath.Join(dir, "etc")
	if err := os.MkdirAll(etc, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(etc, "hosts"), []byte("10.0.0.1 db\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(etc, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(etc, 0o755) })
	skipUnlessDenied(t, etc)
	r := hostnameRun(dir, "web")
	if r.hostnameMade != "" {
		t.Errorf("hostnameMade = %q", r.hostnameMade)
	}
	if len(r.warn) != 1 || !strings.HasPrefix(r.warn[0], NoteHostname) || !strings.Contains(r.warn[0], "only gained a loopback line") || strings.Contains(r.warn[0], dir) {
		t.Errorf("warnings = %q", r.warn)
	}
	if got := readEtc(t, dir, "hosts"); got != "10.0.0.1 db\n127.0.0.1\tweb-host\n" {
		t.Errorf("/etc/hosts = %q", got)
	}
	if _, err := os.Lstat(filepath.Join(etc, "hostname")); err == nil {
		t.Error("/etc/hostname exists")
	}
}

func TestWriteHostnameSaysTheHostsFileIsUnchangedWhenNothingWasAppended(t *testing.T) {
	// the hosts file has the name already, so nothing is appended; the directory cannot get the
	// temporary file, so the write of /etc/hostname fails
	dir := t.TempDir()
	etc := filepath.Join(dir, "etc")
	if err := os.MkdirAll(etc, 0o755); err != nil {
		t.Fatal(err)
	}
	hosts := "127.0.0.1\tweb-host\n"
	if err := os.WriteFile(filepath.Join(etc, "hosts"), []byte(hosts), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(etc, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(etc, 0o755) })
	skipUnlessDenied(t, etc)
	r := hostnameRun(dir, "web")
	if r.hostnameMade != "" {
		t.Errorf("hostnameMade = %q", r.hostnameMade)
	}
	if len(r.warn) != 1 || !strings.Contains(r.warn[0], "/etc/hosts is unchanged") || strings.Contains(r.warn[0], "gained") {
		t.Errorf("warnings = %q", r.warn)
	}
	if got := readEtc(t, dir, "hosts"); got != hosts {
		t.Errorf("/etc/hosts = %q", got)
	}
}

func TestWriteHostnameKeepsTheOldHostnameWhenTheWriteFails(t *testing.T) {
	dir := t.TempDir()
	etc := filepath.Join(dir, "etc")
	if err := os.MkdirAll(etc, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]string{"hosts": "127.0.0.1\tweb-host\n", "hostname": "mine\n"} {
		if err := os.WriteFile(filepath.Join(etc, name), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(etc, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(etc, 0o755) })
	skipUnlessDenied(t, etc)
	r := hostnameRun(dir, "web")
	if r.hostnameMade != "" {
		t.Errorf("hostnameMade = %q", r.hostnameMade)
	}
	if got := readEtc(t, dir, "hostname"); got != "mine\n" {
		t.Errorf("/etc/hostname = %q", got)
	}
}

func TestWriteHostnameWarningsHaveNoPathOfThisMachine(t *testing.T) {
	// etc is a file: nothing can be made under it
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "etc"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := hostnameRun(dir, "web")
	if r.hostnameMade != "" {
		t.Errorf("hostnameMade = %q", r.hostnameMade)
	}
	if len(r.warn) == 0 {
		t.Fatal("no warning")
	}
	for _, w := range r.warn {
		if strings.Contains(w, dir) {
			t.Errorf("the warning has the path of this machine: %q", w)
		}
	}
}

func TestSanitizePart(t *testing.T) {
	for _, c := range []struct {
		in    string
		limit int
		want  string
	}{
		{"web", 63, "web"},
		{"My_App.Svc", 63, "my-app-svc"},
		{"", 63, ""},
		{"___", 63, ""},
		{"-a-", 63, "a"},
		{strings.Repeat("a", 70), 63, strings.Repeat("a", 63)},
		{strings.Repeat("a", 62) + "_x", 63, strings.Repeat("a", 62)},
		{"abc-def", 4, "abc"},
		{"a__b", 63, "a-b"},
		{"a_-_b", 63, "a-b"},
		{"a  b", 63, "a-b"},
	} {
		if got := sanitizePart(c.in, c.limit); got != c.want {
			t.Errorf("sanitizePart(%q, %d) = %q, want %q", c.in, c.limit, got, c.want)
		}
	}
}

func TestMachineName(t *testing.T) {
	for _, c := range []struct {
		in    string
		taken []string
		want  string
	}{
		{"web", nil, "web-host"},
		{"My_App.Svc", nil, "my-app-svc-host"},
		{"", nil, "dock2nano"},
		{"___", nil, "dock2nano"},
		{"a__b", nil, "a-b-host"},
		{"dock2nano", nil, "dock2nano-host"},
		{strings.Repeat("a", 70), nil, strings.Repeat("a", 58) + "-host"},
		{strings.Repeat("a", 57) + "_x", nil, strings.Repeat("a", 57) + "-host"},
		// a name of a peer is not taken as the name of the machine
		{"web", []string{"web", "web-host"}, "web-host2"},
		{"web", []string{"web-host", "WEB-HOST2"}, "web-host3"},
		{"web", []string{"web", "db"}, "web-host"},
		{"", []string{"dock2nano"}, "dock2nano-host"},
		{"", []string{"dock2nano", "dock2nano-host"}, "dock2nano-host2"},
		{strings.Repeat("a", 70), []string{strings.Repeat("a", 58) + "-host"}, strings.Repeat("a", 57) + "-host2"},
	} {
		got := machineName(c.in, c.taken)
		if got != c.want || len(got) > 63 {
			t.Errorf("machineName(%q, %v) = %q, want %q", c.in, c.taken, got, c.want)
		}
	}
	_, dir := hostnameScene(t, "Web_1", nil)
	if got := readEtc(t, dir, "hostname"); got != "web-1-host\n" {
		t.Errorf("/etc/hostname = %q", got)
	}
}

func TestWriteHostnameDoesNotShadowAPeer(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := &run{once: map[string]bool{}, o: Options{Hostname: "web", TakenNames: []string{"web", "web-host"}}}
	r.writeLocalNames(dir)
	r.writeHostname(dir)
	if got := readEtc(t, dir, "hostname"); got != "web-host2\n" {
		t.Errorf("/etc/hostname = %q", got)
	}
	hosts := readEtc(t, dir, "hosts")
	if !strings.Contains(hosts, "127.0.0.1\tweb-host2\n") || strings.Contains(hosts, "web-host\n") {
		t.Errorf("/etc/hosts = %q", hosts)
	}
	if r.hostnameMade != "web-host2" {
		t.Errorf("hostnameMade = %q", r.hostnameMade)
	}
}

func TestCheckBindsAcceptsAnAnonymousVolumeButNotUnderTheTracer(t *testing.T) {
	if err := checkBinds([]string{"/usr/src/app/node_modules"}); err != nil {
		t.Errorf("anonymous volume: %v", err)
	}
	if err := checkBinds([]string{trace.TraceMount + "/x"}); err == nil {
		t.Errorf("a volume under the tracer was accepted")
	}
	if err := checkBinds([]string{"relative"}); err == nil {
		t.Errorf("a relative path was accepted")
	}
}

func TestObserveExerciseAsksOnceTheProgramIsUp(t *testing.T) {
	s := newScene(t)
	s.d.cfg.ExposedPorts = []string{"8080/tcp"}
	s.d.exec["cat /proc/net/tcp"] = tcpHeader + "   0: 00000000:1F90 00000000:0000 0A 00000000:00000000\n"
	s.o.Exercise = []string{"/health", "http://container:9000/ping", "/status"}
	if _, err := s.observe(t, context.Background()); err != nil {
		t.Fatal(err)
	}
	equal(t, "urls", s.probe.urls, []string{
		"http://172.17.0.2:8080/",
		"http://172.17.0.2:8080/health", "http://172.17.0.2:9000/ping", "http://172.17.0.2:8080/status",
	})
}

func TestObserveExerciseHostIsSentOnlyWithTheExerciseRequests(t *testing.T) {
	s := newScene(t)
	s.d.cfg.ExposedPorts = []string{"8080/tcp"}
	s.d.exec["cat /proc/net/tcp"] = tcpHeader + "   0: 00000000:1F90 00000000:0000 0A 00000000:00000000\n"
	s.o.Exercise = []string{"/health", "/status"}
	s.o.ExerciseHost = "localhost"
	if _, err := s.observe(t, context.Background()); err != nil {
		t.Fatal(err)
	}
	equal(t, "urls", s.probe.urls, []string{
		"http://172.17.0.2:8080/", "http://172.17.0.2:8080/health", "http://172.17.0.2:8080/status",
	})
	// the front page request keeps the address of the container
	equal(t, "hosts", s.probe.hosts, []string{"", "localhost", "localhost"})
}

func TestObserveExerciseWaitsForTheProgramAndMovesTheEnd(t *testing.T) {
	// nothing is asked of a program that no port answered, and asking resets the quiet time
	s := newScene(t)
	s.o.Exercise = []string{"/health"}
	s.d.cfg.ExposedPorts = []string{"80/tcp"}
	if _, err := s.observe(t, context.Background()); err != nil {
		t.Fatal(err)
	}
	// asked at 0s, exercised at 0s: the watch ends at the first poll after 10s, as without it
	equal(t, "clock", s.clock.t, s.start.Add(12*time.Second))
	equal(t, "urls", s.probe.urls, []string{"http://172.17.0.2:80/", "http://172.17.0.2:80/health"})
}

func TestObserveExerciseFailuresAreWarnings(t *testing.T) {
	s := newScene(t)
	s.d.cfg.ExposedPorts = []string{"80/tcp"}
	s.o.Exercise = []string{"ftp://container/x", "http://elsewhere/x", "nonsense"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) != 3 {
		t.Fatalf("warnings = %q", res.Warnings)
	}
	for _, w := range res.Warnings {
		if !strings.HasPrefix(w, "exercise: ") {
			t.Errorf("warning %q", w)
		}
	}
}

func TestObserveExerciseCommandSeesTheAddress(t *testing.T) {
	s := newScene(t)
	s.d.cfg.ExposedPorts = []string{"6379/tcp"}
	var gotCmd string
	var gotEnv []string
	s.o.ExerciseCmd = "redis-cli -h $DOCK2NANO_HOST -p $DOCK2NANO_PORT ping"
	s.o.RunCommand = func(ctx context.Context, command string, env []string) ([]byte, error) {
		gotCmd, gotEnv = command, env
		return []byte("PONG\n"), nil
	}
	if _, err := s.observe(t, context.Background()); err != nil {
		t.Fatal(err)
	}
	equal(t, "command", gotCmd, s.o.ExerciseCmd)
	has := func(want string) bool {
		for _, e := range gotEnv {
			if e == want {
				return true
			}
		}
		return false
	}
	if !has("DOCK2NANO_HOST=172.17.0.2") || !has("DOCK2NANO_PORT=6379") {
		t.Errorf("env has no address: %v", gotEnv)
	}
}

func TestObserveExerciseCommandFailureIsAWarning(t *testing.T) {
	s := newScene(t)
	s.d.cfg.ExposedPorts = []string{"80/tcp"}
	s.o.ExerciseCmd = "false"
	s.o.RunCommand = func(context.Context, string, []string) ([]byte, error) { return nil, errors.New("exit status 1") }
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "warnings", res.Warnings, []string{"exercise: running the command: exit status 1"})
}

func TestObserveWithoutExerciseAsksOnlyTheFrontPage(t *testing.T) {
	s := newScene(t)
	s.d.cfg.ExposedPorts = []string{"80/tcp"}
	if _, err := s.observe(t, context.Background()); err != nil {
		t.Fatal(err)
	}
	equal(t, "urls", s.probe.urls, []string{"http://172.17.0.2:80/"})
}

func TestObserveCarriesWhatTheEntrypointMadeBeforeTheProgram(t *testing.T) {
	s := newScene(t)
	// the entrypoint makes a file and a temporary one, then the program starts
	s.d.traceTxt = `9 execve("/entry.sh", ["/entry.sh"], 0x7ffd /* 5 vars */) = 0
9 openat(AT_FDCWD, "/var/lib/db/example/db.opt", O_WRONLY|O_CREAT|O_TRUNC, 0644) = 3
9 openat(AT_FDCWD, "/tmp/scratch", O_WRONLY|O_CREAT|O_TRUNC, 0644) = 4
9 execve("/usr/bin/app", ["app", "--serve"], 0x7ffd /* 5 vars */) = 0
9 openat(AT_FDCWD, "/etc/app.conf", O_RDONLY) = 5
`
	s.d.files["/var/lib/db/example/db.opt"] = entry{data: "default-character-set=utf8\n"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(res.Sysroot, "var/lib/db/example/db.opt"))
	if err != nil || string(b) != "default-character-set=utf8\n" {
		t.Fatalf("db.opt = %q, %v", b, err)
	}
	// the temporary one is gone at the end: not carried and not warned about
	if _, err := os.Lstat(filepath.Join(res.Sysroot, "tmp/scratch")); err == nil {
		t.Errorf("a file that was gone was carried")
	}
	found := false
	for _, w := range res.Warnings {
		if strings.Contains(w, "the entrypoint made 1 files before the program started") && strings.Contains(w, "/var/lib/db/example/db.opt") {
			found = true
		}
		if strings.Contains(w, "/tmp/scratch") {
			t.Errorf("warning about the temporary file: %q", w)
		}
	}
	if !found {
		t.Errorf("warnings = %q", res.Warnings)
	}
}

func TestObserveWithoutAnEntrypointMakesNoEarlyFiles(t *testing.T) {
	s := newScene(t)
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range res.Warnings {
		if strings.Contains(w, "the entrypoint made") {
			t.Errorf("warning %q", w)
		}
	}
}

func TestUpWithAnErrorSaysSoAndTakesTheContainerToBeRunning(t *testing.T) {
	var logged []string
	r := &Running{d: &fakeDocker{t: t, runningErr: errors.New("daemon gone")}, id: "c1", log: func(f string, a ...any) { logged = append(logged, fmt.Sprintf(f, a...)) }}
	if !r.Up(context.Background()) {
		t.Errorf("a container that cannot be asked about is taken to be running")
	}
	if len(logged) != 1 || !strings.Contains(logged[0], "daemon gone") {
		t.Errorf("logged %q", logged)
	}
}

// exerciseScene is a scene whose program listens on 8080 and is asked for the paths of the
// requests, each answered as reply says.
func exerciseScene(t *testing.T, paths []string, reply func(path string) (int, string)) *scene {
	t.Helper()
	s := newScene(t)
	s.d.cfg.ExposedPorts = []string{"8080/tcp"}
	s.d.exec["cat /proc/net/tcp"] = tcpHeader + "   0: 00000000:1F90 00000000:0000 0A 00000000:00000000\n"
	s.o.Exercise = paths
	s.o.ServiceName = "web"
	s.probe.reply = func(url string) (int, string) {
		path := strings.TrimPrefix(url, "http://172.17.0.2:8080")
		if path == "/" {
			// the front page is asked as before and its answer is not used
			return 500, "DisallowedHost"
		}
		return reply(path)
	}
	return s
}

func TestObserveExerciseWarnsForAStatusOfAnError(t *testing.T) {
	s := exerciseScene(t, []string{"/a", "/b"}, func(path string) (int, string) { return 500, "Traceback: secret-token" })
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "warnings", res.Warnings, []string{
		"exercise: the request for /a was answered with status 500",
		"exercise: the request for /b was answered with status 500",
	})
	for _, w := range res.Warnings {
		if strings.Contains(w, "secret-token") || strings.Contains(w, "--exercise-host") {
			t.Errorf("warning %q", w)
		}
	}
}

func TestObserveExerciseNamesTheOptionWhenTheHostIsRejected(t *testing.T) {
	for _, c := range []struct {
		name   string
		status int
		body   string
	}{
		{"django DisallowedHost", 400, "<h1>DisallowedHost at /</h1>"},
		{"django message", 400, "Invalid HTTP_HOST header: '172.17.0.2:8080'. You may need to add '172.17.0.2' to ALLOWED_HOSTS."},
		{"webpack and vite", 403, "Invalid Host header"},
		{"rails host", 403, "Blocked host: 172.17.0.2"},
		{"rails hosts", 403, "Blocked hosts: 172.17.0.2"},
		{"vite", 403, "Blocked request. This host (\"172.17.0.2\") is not allowed."},
	} {
		s := exerciseScene(t, []string{"/admin/"}, func(path string) (int, string) { return c.status, c.body })
		res, err := s.observe(t, context.Background())
		if err != nil {
			t.Fatal(err)
		}
		want := fmt.Sprintf("exercise: the program rejected the Host header of the request for /admin/ (status %d): code that is loaded only to answer a valid request may be missing from the package; run again with --exercise-host web=localhost (or the host name the program accepts)", c.status)
		equal(t, c.name+": warnings", res.Warnings, []string{want})
		if strings.Contains(strings.Join(res.Warnings, "\n"), "ALLOWED_HOSTS") {
			t.Errorf("%s: the body was printed", c.name)
		}
	}
}

func TestObserveExerciseHostRejectionNeedsStatus400Or403(t *testing.T) {
	// the same body with another status is the plain warning; a 400 without the text is the plain one too
	for _, c := range []struct {
		status int
		body   string
		want   string
	}{
		{500, "DisallowedHost", "exercise: the request for /x was answered with status 500"},
		{404, "Invalid Host header", "exercise: the request for /x was answered with status 404"},
		{400, "bad request", "exercise: the request for /x was answered with status 400"},
		{403, "forbidden", "exercise: the request for /x was answered with status 403"},
	} {
		s := exerciseScene(t, []string{"/x"}, func(path string) (int, string) { return c.status, c.body })
		res, err := s.observe(t, context.Background())
		if err != nil {
			t.Fatal(err)
		}
		equal(t, fmt.Sprintf("%d %q", c.status, c.body), res.Warnings, []string{c.want})
	}
}

func TestObserveExerciseHostGivenAndRejected(t *testing.T) {
	s := exerciseScene(t, []string{"/x"}, func(path string) (int, string) { return 400, "DisallowedHost at /" })
	s.o.ExerciseHost = "example.test"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) != 1 {
		t.Fatalf("warnings = %q", res.Warnings)
	}
	w := res.Warnings[0]
	if !strings.Contains(w, "the Host example.test given with --exercise-host was rejected; give a name the program accepts (for Django one in ALLOWED_HOSTS)") || strings.Contains(w, "run again with --exercise-host") {
		t.Errorf("warning = %q", w)
	}
}

func TestObserveExerciseGenericBadRequestHintsAtTheHost(t *testing.T) {
	body := "<!doctype html><title>Bad Request (400)</title><h1>Bad Request (400)</h1>"
	s := exerciseScene(t, []string{"/x"}, func(path string) (int, string) { return 400, body })
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "warnings", res.Warnings, []string{"exercise: the request for /x was answered with status 400; if the program checks the Host header, try --exercise-host web=localhost"})
	// with a Host given the warning says it may have been rejected; another status keeps the plain one
	s = exerciseScene(t, []string{"/x"}, func(path string) (int, string) { return 400, body })
	s.o.ExerciseHost = "example.test"
	res, err = s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "warnings with a host", res.Warnings, []string{"exercise: the request for /x was answered with status 400; the Host example.test given with --exercise-host may have been rejected"})
	s = exerciseScene(t, []string{"/x"}, func(path string) (int, string) { return 500, body })
	res, err = s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "warnings of 500", res.Warnings, []string{"exercise: the request for /x was answered with status 500"})
}

func TestObserveExerciseNoWarningForSuccessAndRedirects(t *testing.T) {
	for _, status := range []int{200, 204, 301, 302, 399} {
		s := exerciseScene(t, []string{"/x"}, func(path string) (int, string) { return status, "DisallowedHost" })
		res, err := s.observe(t, context.Background())
		if err != nil {
			t.Fatal(err)
		}
		equal(t, fmt.Sprintf("status %d: warnings", status), res.Warnings, []string(nil))
	}
}

func TestObserveExerciseSameRejectionIsWarnedOnce(t *testing.T) {
	s := exerciseScene(t, []string{"/x", "/x", "/y"}, func(path string) (int, string) { return 400, "DisallowedHost" })
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) != 2 || !strings.Contains(res.Warnings[0], "request for /x ") || !strings.Contains(res.Warnings[1], "request for /y ") {
		t.Errorf("warnings = %q", res.Warnings)
	}
}

func TestObserveExerciseRejectionWithoutAServiceNameWritesSVC(t *testing.T) {
	s := exerciseScene(t, []string{"/x"}, func(path string) (int, string) { return 400, "DisallowedHost" })
	s.o.ServiceName = ""
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "--exercise-host SVC=localhost") {
		t.Errorf("warnings = %q", res.Warnings)
	}
}

// A server that goes on writing: the probe reads the head and a bounded rest, then returns.
func TestHTTPProberDrainIsBounded(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		chunk := []byte(strings.Repeat("a", 32<<10))
		for r.Context().Err() == nil {
			if _, err := w.Write(chunk); err != nil {
				return
			}
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
		}
	}))
	defer srv.Close()
	type result struct {
		status int
		body   []byte
		err    error
	}
	done := make(chan result, 1)
	start := time.Now()
	go func() {
		st, b, err := (httpProber{}).Get(context.Background(), srv.URL+"/", "")
		done <- result{st, b, err}
	}()
	select {
	case r := <-done:
		if r.err != nil {
			t.Fatal(r.err)
		}
		equal(t, "status", r.status, 400)
		equal(t, "head length", len(r.body), ProbeBodyHead)
		// the client timeout (15 s) would end an unbounded drain: the bound has to end it far sooner
		if d := time.Since(start); d > 3*time.Second {
			t.Errorf("the probe took %v for an endless body: the drain is not bounded", d)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the probe did not return for an endless body")
	}
}

func TestHTTPProberReturnsTheStatusAndTheStartOfTheBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		io.WriteString(w, strings.Repeat("a", ProbeBodyHead)+"tail")
	}))
	defer srv.Close()
	status, body, err := (httpProber{}).Get(context.Background(), srv.URL+"/", "")
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "status", status, 400)
	equal(t, "body", string(body), strings.Repeat("a", ProbeBodyHead))
	// a redirect that is not followed gives its own status
	red := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://other.invalid/", 302)
	}))
	defer red.Close()
	status, _, err = (httpProber{}).Get(context.Background(), red.URL+"/", "")
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "status of a redirect", status, 302)
}

// A file opened through a link to a directory (pnpm: node_modules/x is a link to the store) is
// carried beside the files of the directory the link leads to, and the link is kept: the program
// finds its other files (dist/b.js) through the link, as it does in the image.
func TestObserveFileOpenedThroughALinkedDirectoryKeepsTheLink(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt += `11 openat(AT_FDCWD, "/pkg/lib/a.js", O_RDONLY) = 8` + "\n" +
		`11 statx(AT_FDCWD, "/pkg/lib", AT_STATX_SYNC_AS_STAT|AT_SYMLINK_NOFOLLOW, STATX_ALL, {}) = 0` + "\n" +
		`11 openat(AT_FDCWD, "/store/lib/b.js", O_RDONLY) = 9` + "\n"
	s.d.files["/pkg/lib/a.js"] = entry{data: "a"}
	s.d.files["/pkg/lib"] = entry{link: "../store/lib"}
	s.d.files["/store/lib/b.js"] = entry{data: "b"}
	s.d.files["/store/lib"] = entry{dir: true}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got, err := os.Readlink(filepath.Join(res.Sysroot, "pkg/lib")); err != nil || got != "../store/lib" {
		t.Fatalf("/pkg/lib: readlink = %q, %v; want a link to ../store/lib", got, err)
	}
	for _, f := range []string{"pkg/lib/a.js", "pkg/lib/b.js", "store/lib/a.js", "store/lib/b.js"} {
		if _, err := os.Stat(filepath.Join(res.Sysroot, f)); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
}

// A link at the top of the image (/lib -> usr/lib, the merged /usr of Debian, Ubuntu and RHEL images)
// is not made in the package: ops reads a top-level entry that is a link to a directory as a file
// ("cannot read file .../sysroot/lib: is a directory": wildfly, aspnetapp and btcpay, runs
// 45623763472 and 45638309540). The directory is kept, with the files opened under its name.
func TestObserveALinkAtTheTopOfTheImageIsNotMade(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt += `11 openat(AT_FDCWD, "/lib/x86_64-linux-gnu/libc.so.6", O_RDONLY) = 8` + "\n" +
		`11 statx(AT_FDCWD, "/lib", AT_STATX_SYNC_AS_STAT|AT_SYMLINK_NOFOLLOW, STATX_ALL, {}) = 0` + "\n" +
		`11 openat(AT_FDCWD, "/usr/lib/x86_64-linux-gnu/libm.so.6", O_RDONLY) = 9` + "\n"
	s.d.files["/lib/x86_64-linux-gnu/libc.so.6"] = entry{data: "c"}
	s.d.files["/lib"] = entry{link: "usr/lib"}
	s.d.files["/usr/lib/x86_64-linux-gnu/libm.so.6"] = entry{data: "m"}
	s.d.files["/usr/lib"] = entry{dir: true}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(filepath.Join(res.Sysroot, "lib"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		t.Errorf("/lib is %v, want a directory: ops cannot read a link at the top of the package", info.Mode())
	}
	for _, f := range []string{"lib/x86_64-linux-gnu/libc.so.6", "usr/lib/x86_64-linux-gnu/libm.so.6"} {
		if _, err := os.Stat(filepath.Join(res.Sysroot, f)); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
}

// /lib is a directory of the image that only a stat touches, and the files that are opened are under
// /usr/lib: /lib is made as a directory, never as a link to usr/lib, and nothing is said about it.
func TestObserveALibDirectoryTouchedOnlyByAStatIsNotALink(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt += `11 statx(AT_FDCWD, "/lib", AT_STATX_SYNC_AS_STAT|AT_SYMLINK_NOFOLLOW, STATX_ALL, {}) = 0` + "\n" +
		`11 openat(AT_FDCWD, "/usr/lib/x86_64-linux-gnu/libm.so.6", O_RDONLY) = 9` + "\n"
	s.d.files["/lib"] = entry{dir: true}
	s.d.files["/usr/lib/x86_64-linux-gnu/libm.so.6"] = entry{data: "m"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(filepath.Join(res.Sysroot, "lib"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		t.Errorf("/lib is %v, want a real directory", info.Mode())
	}
	if _, err := os.Stat(filepath.Join(res.Sysroot, "usr/lib/x86_64-linux-gnu/libm.so.6")); err != nil {
		t.Error(err)
	}
	for _, w := range res.Warnings {
		if strings.Contains(w, NoteNotCarried) {
			t.Errorf("a warning about what was not carried: %s", w)
		}
	}
}

// When /proc cannot be read, the program is the end of the links on the way, also those of a
// directory of its path (/opt/jdk -> jdk-17), and a path that is not clean (/usr/bin//app) is read
// as the clean one.
func TestObserveProgramEndsAtTheLinksOfItsDirectoriesWhenProcCannotBeRead(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt = strings.Replace(sceneTrace, `"/usr/bin/app", ["app", "--serve"]`, `"/usr/bin//app", ["app", "--serve"]`, 1)
	s.d.traceTxt += `11 openat(AT_FDCWD, "/opt/jdk/bin/app", O_RDONLY) = 8` + "\n" +
		`11 statx(AT_FDCWD, "/opt/jdk", AT_STATX_SYNC_AS_STAT|AT_SYMLINK_NOFOLLOW, STATX_ALL, {}) = 0` + "\n" +
		`11 openat(AT_FDCWD, "/opt/jdk-17/bin/app", O_RDONLY) = 9` + "\n"
	s.d.files["/usr/bin/app"] = entry{link: "/opt/jdk/bin/app"}
	s.d.files["/opt/jdk/bin/app"] = entry{data: "real", mode: 0755}
	s.d.files["/opt/jdk"] = entry{link: "jdk-17"}
	s.d.files["/opt/jdk-17/bin/app"] = entry{data: "real", mode: 0755}
	delete(s.d.exec, "readlink /proc/11/exe")
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "program", res.Program, "/opt/jdk-17/bin/app")
}

// the package of any program gets an empty /tmp when the image files did not carry one: nanos has none
// (php -S, php-fpm and apache with mod_php stop at the lock file of OPcache without it)
func TestObserveGivesThePackageAnEmptyTmp(t *testing.T) {
	s := newScene(t)
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !res.TmpMade {
		t.Error("TmpMade is false")
	}
	if st, err := os.Stat(filepath.Join(res.Sysroot, "tmp")); err != nil || !st.IsDir() {
		t.Errorf("tmp: %v, %v", st, err)
	}
	// a /tmp that the program used is the one of the image
	s2 := newScene(t)
	s2.d.traceTxt += `11 openat(AT_FDCWD, "/tmp/x.sock", O_RDONLY) = 8` + "\n"
	s2.d.files["/tmp/x.sock"] = entry{data: "x"}
	res2, err := s2.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res2.TmpMade {
		t.Error("TmpMade is true for a package that carries /tmp from the image")
	}
}

// rr (shlink) starts in /etc/shlink and goes to the folder of its config: the package has to start
// it where it started, or it resolves its relative config path from the wrong place.
func TestObserveWorkingDirectoryIsWhereTheProgramStartedNotWhereItEnded(t *testing.T) {
	s := newScene(t)
	s.d.cfg.WorkingDir = "/etc/shlink"
	s.d.traceTxt = `10 execve("/entry.sh", ["/entry.sh"], 0x7ffd /* 5 vars */) = 0
10 execve("./bin/rr", ["./bin/rr", "serve", "-c", "config/roadrunner/.rr.yml"], 0x7ffd /* 4 vars */) = 0
10 chdir("/etc/shlink/config/roadrunner") = 0
10 openat(AT_FDCWD, ".rr.yml", O_RDONLY) = 3
`
	s.d.exec["cat /proc/10/cmdline"] = "./bin/rr\x00serve\x00-c\x00config/roadrunner/.rr.yml\x00"
	s.d.exec["cat /proc/10/environ"] = "A=1\x00"
	s.d.exec["readlink /proc/10/cwd"] = "/etc/shlink/config/roadrunner\n"
	s.d.exec["readlink /proc/10/exe"] = "/etc/shlink/bin/rr\n"
	s.d.exec["cat /proc/10/status"] = statusText(999, 999)
	s.d.files["/etc/shlink/bin/rr"] = entry{data: "rr", mode: 0755}
	s.d.files["/etc/shlink/config/roadrunner/.rr.yml"] = entry{data: "x"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "working dir", res.WorkingDir, "/etc/shlink")
}

// a directory that files opened through a link left cannot be merged into the one the link leads
// to when the second has a file where the first has a directory: kept, and said
func TestObserveSaysWhenALinkedDirectoryCannotBeMerged(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt += `11 openat(AT_FDCWD, "/pkg/lib/sub/a.js", O_RDONLY) = 8` + "\n" +
		`11 statx(AT_FDCWD, "/pkg/lib", AT_STATX_SYNC_AS_STAT|AT_SYMLINK_NOFOLLOW, STATX_ALL, {}) = 0` + "\n" +
		`11 openat(AT_FDCWD, "/store/lib/sub", O_RDONLY) = 9` + "\n"
	s.d.files["/pkg/lib/sub/a.js"] = entry{data: "a"}
	s.d.files["/pkg/lib"] = entry{link: "../store/lib"}
	s.d.files["/store/lib"] = entry{dir: true}
	s.d.files["/store/lib/sub"] = entry{data: "a file where the other has a directory"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, w := range res.Warnings {
		if strings.Contains(w, "pkg/lib") && strings.Contains(w, "disagree on what sub is") {
			found = true
		}
	}
	if !found {
		t.Errorf("warnings = %q, want one about /pkg/lib and sub", res.Warnings)
	}
	if _, err := os.Stat(filepath.Join(res.Sysroot, "pkg/lib/sub/a.js")); err != nil {
		t.Errorf("the directory was not kept: %v", err)
	}
}

// the program had stopped before /proc could be read: the trace still knows where it started
func TestObserveWorkingDirectoryFromTheTraceWhenTheProgramHadStopped(t *testing.T) {
	s := newScene(t)
	s.d.notRunning = true
	s.d.cfg.WorkingDir = "/etc/shlink"
	s.d.traceTxt = `10 execve("/entry.sh", ["/entry.sh"], 0x7ffd /* 5 vars */) = 0
10 chdir("/etc/shlink/bin") = 0
10 execve("/etc/shlink/bin/rr", ["rr", "serve"], 0x7ffd /* 4 vars */) = 0
`
	s.d.files["/etc/shlink/bin/rr"] = entry{data: "rr", mode: 0755}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "working dir", res.WorkingDir, "/etc/shlink/bin")
}

// an image link with more ".." than depth leads to this machine in the sysroot: it is not made, and a
// later path under its name is written inside the package, never on this machine
func TestObserveDoesNotWriteThroughALinkThatLeadsOutOfTheSysroot(t *testing.T) {
	s := newScene(t)
	host := filepath.Join(t.TempDir(), "host")
	if err := os.MkdirAll(host, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(host, "passwd"), []byte("host"), 0644); err != nil {
		t.Fatal(err)
	}
	imageHost := filepath.ToSlash(host)
	s.d.traceTxt += `11 openat(AT_FDCWD, "/a", O_RDONLY) = 8` + "\n" +
		`11 openat(AT_FDCWD, "/b", O_RDONLY) = 9` + "\n"
	s.d.files["/a"] = entry{link: strings.Repeat("../", 40) + strings.TrimPrefix(imageHost, "/")}
	s.d.files[imageHost] = entry{dir: true}
	s.d.files["/b"] = entry{link: "/a/passwd"}
	s.d.files["/a/passwd"] = entry{data: "image"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(host, "passwd")); err != nil || string(data) != "host" {
		t.Fatalf("the file of this machine is %q, %v", data, err)
	}
	found := false
	for _, w := range res.Warnings {
		if strings.Contains(w, "lead out of the package") {
			found = true
		}
	}
	if !found {
		t.Errorf("warnings = %q, want one that says the link leads out of the package", res.Warnings)
	}
}

// fetch never writes through a link of the sysroot that leads out of it
func TestFetchDoesNotWriteThroughALinkOutOfTheSysroot(t *testing.T) {
	parent := t.TempDir()
	sysroot := filepath.Join(parent, "sysroot")
	host := filepath.Join(parent, "host")
	for _, d := range []string{sysroot, host} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(host, "passwd"), []byte("host"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../host", filepath.Join(sysroot, "a")); err != nil {
		t.Fatal(err)
	}
	d := &fakeDocker{t: t, files: map[string]entry{"/a/passwd": {data: "image"}, "/a/dir": {dir: true}}}
	r := &run{d: d}
	for _, p := range []string{"/a/passwd", "/a/dir"} {
		if _, err := r.fetch(context.Background(), appID, sysroot, p); err == nil || !strings.Contains(err.Error(), "outside the package") {
			t.Errorf("fetch %s: err = %v, want one that says outside the package", p, err)
		}
	}
	if data, err := os.ReadFile(filepath.Join(host, "passwd")); err != nil || string(data) != "host" {
		t.Errorf("the file of this machine is %q, %v", data, err)
	}
	if _, err := os.Lstat(filepath.Join(host, "dir")); err == nil {
		t.Errorf("a directory was made on this machine")
	}
}

// the programs that ran beside the one chosen under a shell are carried to the report
func TestObserveCarriesTheProgramsBesideTheOneChosenUnderAShell(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt = `10 execve("/bin/sh", ["sh", "-c", "worker & app"], 0x7ffd /* 5 vars */) = 0
10 clone(child_stack=NULL, flags=CLONE_VM|SIGCHLD) = 12
12 execve("/usr/bin/worker", ["worker"], 0x7ffd /* 4 vars */) = 0
10 clone(child_stack=NULL, flags=CLONE_VM|SIGCHLD) = 11
11 execve("/usr/bin/app", ["app", "--serve"], 0x7ffd /* 4 vars */) = 0
`
	s.d.files["/usr/bin/worker"] = entry{data: "w", mode: 0755}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "program", res.Program, "/usr/bin/app")
	equal(t, "beside", res.Beside, []string{"worker"})
	// two programs at the same distance: the program may be the reader of a pipeline
	equal(t, "beside near", res.BesideNear, true)
}

// the shell ran a tail as its last command in its own process: the program is the wait, and what
// ran under it is carried to the report
func TestObserveCarriesWhatRanUnderAWaiterThatIsTheProgram(t *testing.T) {
	s := newScene(t)
	s.d.notRunning = true
	s.d.traceTxt = `10 execve("/bin/sh", ["sh", "-c", "app & tail -f /dev/null"], 0x7ffd /* 5 vars */) = 0
10 clone(child_stack=NULL, flags=CLONE_VM|SIGCHLD) = 12
12 execve("/usr/bin/app", ["app"], 0x7ffd /* 4 vars */) = 0
10 execve("/usr/bin/tail", ["tail", "-f", "/dev/null"], 0x7ffd /* 4 vars */) = 0
`
	s.d.files["/usr/bin/tail"] = entry{data: "t", mode: 0755}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "program", res.Program, "/usr/bin/tail")
	equal(t, "before the waiter", res.BeforeWaiter, []string{"app"})
}

// docker cp of a file gives the file whatever links lie on its way, so a directory of the path that
// is a link is only seen when it is asked for (payara, run 46155589628: /usr/lib/jvm/zulu21 is a
// link to zulu21-ca-amd64, and the JVM finds libjli.so through the real name).
func TestObserveDirectoryThatIsALinkIsKeptAsALink(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt += `11 openat(AT_FDCWD, "/usr/lib/jvm/app/bin/prog", O_RDONLY) = 8` + "\n" +
		`11 openat(AT_FDCWD, "/usr/lib/jvm/app-real/lib/libx.so", O_RDONLY) = 9` + "\n"
	s.d.files["/usr/lib/jvm/app"] = entry{link: "app-real"}
	s.d.files["/usr/lib/jvm/app-real"] = entry{dir: true}
	s.d.files["/usr/lib/jvm/app/bin"] = entry{dir: true}
	s.d.files["/usr/lib/jvm/app/bin/prog"] = entry{data: "prog", mode: 0755}
	s.d.files["/usr/lib/jvm/app-real/lib/libx.so"] = entry{data: "libx"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(res.Sysroot, "usr/lib/jvm/app")
	if text, err := os.Readlink(link); err != nil || text != "app-real" {
		t.Errorf("usr/lib/jvm/app is not a link to app-real: %q %v", text, err)
	}
	for _, name := range []string{"usr/lib/jvm/app-real/lib/libx.so", "usr/lib/jvm/app-real/bin/prog", "usr/lib/jvm/app/bin/prog"} {
		if _, err := os.Stat(filepath.Join(res.Sysroot, name)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	// the directories that were asked for to find the link are not warnings
	equal(t, "warnings", res.Warnings, []string(nil))
}

// A link of a directory that leads out of the package is not made, as before: the directory stays
// as the files opened through it left it, and the link is said.
func TestObserveDirectoryLinkOutOfThePackageIsNotMade(t *testing.T) {
	// the sysroot is made in the temporary directory of the scene, and the link goes four levels up, to a directory that is there
	// beside the sysroot: only the check that the target is inside the package refuses it
	s := newScene(t)
	if err := os.Mkdir(filepath.Join(s.tmp, "outside"), 0755); err != nil {
		t.Fatal(err)
	}
	s.d.traceTxt += `11 openat(AT_FDCWD, "/usr/lib/jvm/app/bin/prog", O_RDONLY) = 8` + "\n"
	s.d.files["/usr/lib/jvm/app"] = entry{link: "../../../../outside"}
	s.d.files["/outside"] = entry{dir: true}
	s.d.files["/usr/lib/jvm/app/bin"] = entry{dir: true}
	s.d.files["/usr/lib/jvm/app/bin/prog"] = entry{data: "prog", mode: 0755}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Lstat(filepath.Join(res.Sysroot, "usr/lib/jvm/app"))
	if err != nil || st.Mode()&os.ModeSymlink != 0 || !st.IsDir() {
		t.Errorf("usr/lib/jvm/app should stay a directory: %v %v", st, err)
	}
	if _, err := os.Stat(filepath.Join(res.Sysroot, "usr/lib/jvm/app/bin/prog")); err != nil {
		t.Errorf("prog: %v", err)
	}
	said := false
	for _, w := range res.Warnings {
		if strings.Contains(w, "usr/lib/jvm/app") && strings.Contains(w, NoteNotCarried) {
			said = true
		}
	}
	if !said {
		t.Errorf("no warning about the link: %q", res.Warnings)
	}
}

func TestObserveStoppedWithItsUsageSaysToGiveTheCommand(t *testing.T) {
	// dubbo-admin: the program prints its usage and stops
	s := newScene(t)
	s.d.notRunning = true
	s.d.tracedCode = 0
	s.d.logs = "Universal Admin for Dubbo Application\n\nUsage:\n  dubbo-admin [command]\n"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if n := stoppedWarnings(res.Warnings, "Usage: | dubbo-admin [command]. The program printed its usage and stopped"); n != 1 || stoppedWarnings(res.Warnings, "--command SERVICE=ARGS") != 1 {
		t.Errorf("warnings = %q", res.Warnings)
	}
	// the word in the middle of a line is not a usage text
	s = newScene(t)
	s.d.notRunning = true
	s.d.logs = "started\nmemory usage: 12 percent\nfatal: no config\n"
	res, err = s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stoppedWarnings(res.Warnings, "the container stopped with status 0") != 1 || stoppedWarnings(res.Warnings, "printed its usage") != 0 {
		t.Errorf("warnings = %q", res.Warnings)
	}
	// the error of a program that was not opened carries the same note
	s = newScene(t)
	s.d.notRunning = true
	s.d.logs = "Usage:\n  app [command]\n"
	delete(s.d.files, "/usr/bin/app")
	_, err = s.observe(t, context.Background())
	if err == nil || !strings.Contains(err.Error(), "did not open /usr/bin/app: say it with --file. The program printed its usage") {
		t.Fatalf("error = %v", err)
	}
}

func TestObserveUserOfTheImageCarriesPasswdAndGroup(t *testing.T) {
	// nginx-hello-nonroot: USER nginx, so the program never looked "nginx" up while it was observed
	passwd := "root:x:0:0:root:/root:/bin/sh\nnginx:x:101:101::/nonexistent:/bin/false\n"
	s := newScene(t)
	s.d.cfg.User = "nginx"
	s.d.files["/etc/passwd"] = entry{data: passwd}
	s.d.files["/etc/group"] = entry{data: "root:x:0:\nnginx:x:101:\n"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"etc/passwd", "etc/group"} {
		data, err := os.ReadFile(filepath.Join(res.Sysroot, f))
		if err != nil {
			t.Fatalf("%s is not in the sysroot: %v", f, err)
		}
		if !strings.Contains(string(data), "nginx:x:101") {
			t.Errorf("%s = %q", f, data)
		}
	}
	// an image that runs as root carries what the program opened and no more
	s = newScene(t)
	s.d.files["/etc/passwd"] = entry{data: passwd}
	s.d.files["/etc/group"] = entry{data: "root:x:0:\n"}
	res, err = s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"etc/passwd", "etc/group"} {
		if _, err := os.Stat(filepath.Join(res.Sysroot, f)); err == nil {
			t.Errorf("%s was carried for an image that runs as root", f)
		}
	}
}

// an image with USER and an /etc/passwd but no /etc/group (a scratch image that copies only
// /etc/passwd) runs under docker; the program never opened /etc/group, so nothing is said of it.
func TestObserveNoGroupFileIsNotWarned(t *testing.T) {
	s := newScene(t)
	s.d.cfg.User = "app"
	s.d.files["/etc/passwd"] = entry{data: "root:x:0:0:root:/root:/bin/sh\napp:x:1000:1000::/home/app:/bin/sh\n"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range res.Warnings {
		if strings.Contains(w, "/etc/group") {
			t.Errorf("a warning about a file the tool added itself: %q", w)
		}
	}
	// the file is carried when the image has it, and /etc/passwd was carried either way
	if _, err := os.Stat(filepath.Join(res.Sysroot, "etc/passwd")); err != nil {
		t.Errorf("etc/passwd is not in the sysroot: %v", err)
	}
	// a file that the program opened itself, and that is not there, is still said
	s = newScene(t)
	s.d.cfg.User = "app"
	s.d.files["/etc/passwd"] = entry{data: "app:x:1000:1000::/home/app:/bin/sh\n"}
	delete(s.d.files, "/etc/app.conf")
	res, err = s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stoppedWarnings(res.Warnings, "/etc/app.conf") == 0 {
		t.Errorf("no warning about a file the program opened: %q", res.Warnings)
	}
}

// a path that is the target of a bind mount holds the file the user mounted: it is not added
// for the user of the image, and that is said.
func TestObserveUserFilesOfABindTargetAreNotAdded(t *testing.T) {
	s := newScene(t)
	s.d.cfg.User = "nginx"
	s.o.Binds = []string{"/srv/site/passwd:/etc/passwd:ro"}
	s.d.files["/etc/passwd"] = entry{data: "root:x:0:0:root:/root:/bin/sh\nnginx:x:101:101::/nonexistent:/bin/false\n"}
	s.d.files["/etc/group"] = entry{data: "root:x:0:\nnginx:x:101:\n"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stoppedWarnings(res.Warnings, "/etc/passwd is the target of a bind mount") != 1 {
		t.Errorf("warnings = %q", res.Warnings)
	}
	if _, err := os.Stat(filepath.Join(res.Sysroot, "etc/passwd")); err == nil {
		t.Errorf("etc/passwd of a bind mount was carried")
	}
	if _, err := os.Stat(filepath.Join(res.Sysroot, "etc/group")); err != nil {
		t.Errorf("etc/group is not carried: %v", err)
	}
}

// a bind of a whole directory above /etc/passwd holds the file the user mounted too
func TestObserveUserFilesUnderABindedDirectoryAreNotAdded(t *testing.T) {
	s := newScene(t)
	s.d.cfg.User = "nginx"
	s.o.Binds = []string{"/srv/site/etc:/etc"}
	s.d.files["/etc/passwd"] = entry{data: "root:x:0:0:root:/root:/bin/sh\nnginx:x:101:101::/nonexistent:/bin/false\n"}
	s.d.files["/etc/group"] = entry{data: "root:x:0:\nnginx:x:101:\n"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stoppedWarnings(res.Warnings, "/etc/passwd is under the bind mount of /etc") != 1 {
		t.Errorf("warnings = %q", res.Warnings)
	}
	for _, f := range []string{"etc/passwd", "etc/group"} {
		if _, err := os.Stat(filepath.Join(res.Sysroot, f)); err == nil {
			t.Errorf("%s under a bind mount was carried", f)
		}
	}
	// a bind of a sibling directory (/etc2) does not cover /etc/passwd
	s = newScene(t)
	s.d.cfg.User = "nginx"
	s.o.Binds = []string{"/srv/site/etc:/etc2"}
	s.d.files["/etc/passwd"] = entry{data: "root:x:0:0:root:/root:/bin/sh\nnginx:x:101:101::/nonexistent:/bin/false\n"}
	res, err = s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(res.Sysroot, "etc/passwd")); err != nil {
		t.Errorf("etc/passwd is not carried when only /etc2 is bound: %v", err)
	}
}

// a usage text longer than the kept tail of the log (cobra with its flags)
func TestObserveLongUsageTextIsSeen(t *testing.T) {
	s := newScene(t)
	s.d.notRunning = true
	var b strings.Builder
	b.WriteString("Usage:\n  app [command]\n\nFlags:\n")
	for i := 0; i < 40; i++ {
		fmt.Fprintf(&b, "  --flag-%02d string   what the flag number %02d does\n", i, i)
	}
	s.d.logs = b.String()
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stoppedWarnings(res.Warnings, "printed its usage") != 1 {
		t.Errorf("warnings = %q", res.Warnings)
	}
	// the same when the program is not found in the sysroot: the error carries the note
	s = newScene(t)
	s.d.notRunning = true
	s.d.logs = b.String()
	delete(s.d.files, "/usr/bin/app")
	_, err = s.observe(t, context.Background())
	if err == nil || !strings.Contains(err.Error(), "The program printed its usage") {
		t.Errorf("error = %v", err)
	}
}

// the output of the program is not trusted: control characters do not reach the warning
func TestObserveStoppedLogHasNoControlCharacters(t *testing.T) {
	s := newScene(t)
	s.d.notRunning = true
	s.d.logs = "\x1b[2Jfatal:\x07 no config\r\nUsage: app\n"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range res.Warnings {
		if strings.ContainsAny(w, "\x1b\x07\r") {
			t.Errorf("a control character in the warning %q", w)
		}
	}
	if strings.ContainsAny(res.StoppedLog, "\x1b\x07\r") {
		t.Errorf("a control character in StoppedLog %q", res.StoppedLog)
	}
	if stoppedWarnings(res.Warnings, "printed its usage") != 1 {
		t.Errorf("warnings = %q", res.Warnings)
	}
}

// bidirectional and other format characters, and the line separators, do not reach the warning
func TestObserveStoppedLogHasNoFormatCharacters(t *testing.T) {
	s := newScene(t)
	s.d.notRunning = true
	s.d.logs = "fatal: \u202eevil\u2066x\u2069 a\u2028b\u2029c\u200bd\nUsage: app\n"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	const bad = "\u202e\u2066\u2067\u2068\u2069\u2028\u2029\u200b"
	for _, w := range res.Warnings {
		if strings.ContainsAny(w, bad) {
			t.Errorf("a format character in the warning %q", w)
		}
	}
	if strings.ContainsAny(res.StoppedLog, bad) {
		t.Errorf("a format character in StoppedLog %q", res.StoppedLog)
	}
	if !strings.Contains(res.StoppedLog, "evil") {
		t.Errorf("the text around them is lost: %q", res.StoppedLog)
	}
}

// the note is said when the compose command is set and wrong too: it does not claim that nothing gives one
func TestObserveUsageNoteIsTrueWhenACommandIsGiven(t *testing.T) {
	if strings.Contains(UsageNote, "neither the image nor the compose file") {
		t.Errorf("UsageNote = %q", UsageNote)
	}
	if !strings.Contains(UsageNote, "a command given is not the one the program needs") {
		t.Errorf("UsageNote = %q", UsageNote)
	}
}

// "usage:" in the middle of a line, with or without a prefix in front of it, is a log line (a
// memory usage), not the usage text of a program
func TestObserveMemoryUsageLogLineWithPrefixIsNotUsage(t *testing.T) {
	for _, log := range []string{
		"[metrics] usage: heap 312 MB of 512 MB\nfatal: cannot bind :80",
		"2026/11/30 20:03:51.483 INFO [Main] [main] memory usage: 12 percent",
	} {
		if printsUsage(log) {
			t.Errorf("a log line about memory was taken for a usage text: %q", log)
		}
	}
	if !printsUsage("started\nUSAGE: app <cmd>\n") {
		t.Error("a Usage: line in any case is a usage text")
	}
}

// stoppedWarnings counts the warnings that hold sub.
func stoppedWarnings(ws []string, sub string) int {
	n := 0
	for _, w := range ws {
		if strings.Contains(w, sub) {
			n++
		}
	}
	return n
}

// Made has the files that anything opened to create, for --volumes
func TestObserveMade(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt += `11 openat(AT_FDCWD, "/var/lib/db/new", O_WRONLY|O_CREAT|O_TRUNC, 0644) = 8` + "\n"
	s.d.files["/var/lib/db/new"] = entry{data: "made"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "made", res.Made, []string{"/var/lib/db/new"})
}
