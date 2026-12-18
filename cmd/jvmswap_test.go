package cmd

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/docker"
)

// fakeFiles is the files of some images: image -> absolute path -> content. A
// directory is a path that is the start of another one.
type fakeFiles struct {
	images  map[string]map[string]string
	opened  []string
	openErr error
	// walkErr fails the walk of a path
	walkErr map[string]error
	closed  int
}

func (f *fakeFiles) OpenImage(ctx context.Context, image string) (ImageReader, error) {
	f.opened = append(f.opened, image)
	if f.openErr != nil {
		return nil, f.openErr
	}
	return &fakeReader{f: f, files: f.images[image]}, nil
}

type fakeReader struct {
	f     *fakeFiles
	files map[string]string
}

func (r *fakeReader) Close() error { r.f.closed++; return nil }

func (r *fakeReader) ReadFile(ctx context.Context, p string, max int64) ([]byte, bool, error) {
	if c, ok := r.files[p]; ok {
		if int64(len(c)) > max {
			c = c[:max]
		}
		return []byte(c), true, nil
	}
	for k := range r.files {
		if strings.HasPrefix(k, p+"/") {
			return nil, true, nil
		}
	}
	return nil, false, nil
}

func (r *fakeReader) Walk(ctx context.Context, p string, fn func(docker.FileEntry) error) (bool, error) {
	if err := r.f.walkErr[p]; err != nil {
		return false, err
	}
	var keys []string
	for k := range r.files {
		if k == p || strings.HasPrefix(k, p+"/") {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return false, nil
	}
	sort.Strings(keys)
	if keys[0] != p {
		if err := fn(docker.FileEntry{Name: p, Dir: true}); err != nil {
			return true, err
		}
	}
	for _, k := range keys {
		e := docker.FileEntry{Name: k, Regular: true}
		if strings.HasPrefix(r.files[k], "\x7fELF") {
			e.Head = []byte(r.files[k])
		}
		if err := fn(e); err != nil {
			return true, err
		}
	}
	return true, nil
}

// muslELF is the start of an ELF64 file whose interpreter is the musl loader.
func muslELF(interp string) string {
	b := make([]byte, 512)
	copy(b, []byte{0x7f, 'E', 'L', 'F', 2, 1, 1})
	le := binary.LittleEndian
	le.PutUint16(b[16:], 3)
	le.PutUint16(b[18:], 62)
	le.PutUint32(b[20:], 1)
	le.PutUint64(b[32:], 64)
	le.PutUint16(b[52:], 64)
	le.PutUint16(b[54:], 56)
	le.PutUint16(b[56:], 1)
	le.PutUint32(b[64:], 3)
	le.PutUint64(b[72:], 120)
	le.PutUint64(b[96:], uint64(len(interp)+1))
	le.PutUint64(b[104:], uint64(len(interp)+1))
	copy(b[120:], interp)
	return string(b)
}

const (
	camelImage = "camelbee/camelbee-generator:4.2.1"
	camelID    = "sha256:abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"
	camelTag   = "dock2nano/jvm/web:abcdef012345"
)

const camelEntry = "exec java $JAVA_OPTS -Dquarkus.http.host=0.0.0.0 -jar /opt/camelbee/app/quarkus-run.jar"

func camelConfig() *docker.ImageConfig {
	c := &docker.ImageConfig{ID: camelID}
	c.Env = []string{
		"PATH=/opt/java/openjdk/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
		"JAVA_HOME=/opt/java/openjdk",
		"JAVA_VERSION=jdk-21.0.13.1+2",
		"JAVA_OPTS=-Xms128m -Xmx512m",
		"CAMELBEE_M2=/opt/camelbee/m2",
		"CAMELBEE_GENERATOR_WORKSPACE_DIR=/tmp/camelbee-generator",
	}
	c.Entrypoint = []string{"sh", "-c", camelEntry}
	c.WorkingDir = "/opt/camelbee"
	c.User = "camelbee"
	c.ExposedPorts = []string{"8090/tcp"}
	return c
}

func camelFiles() map[string]string {
	m := map[string]string{}
	m["/etc/alpine-release"] = "3.19.1\n"
	m["/etc/passwd"] = "root:x:0:0:root:/root:/bin/ash\ncamelbee:x:10001:65533:Linux User,,,:/home/camelbee:/sbin/nologin\n"
	m["/etc/group"] = "root:x:0:root\nnogroup:x:65533:\n"
	m["/opt/java/openjdk/bin/java"] = muslELF("/lib/ld-musl-x86_64.so.1")
	m["/opt/java/openjdk/release"] = "JAVA_VERSION=\"21.0.13\"\n"
	m["/opt/camelbee/app/quarkus-run.jar"] = "PK"
	m["/opt/camelbee/lib/main/lib.jar"] = "PK"
	m["/opt/camelbee/bin/native"] = muslELF("/lib/ld-musl-x86_64.so.1")
	m["/opt/camelbee/bin/glibc-tool"] = muslELF("/lib64/ld-linux-x86-64.so.2")
	return m
}

// camelHarness is a harness with the camelbee image on Alpine and no twin.
func camelHarness(t *testing.T) (*harness, *fakeFiles) {
	t.Helper()
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: "+camelImage+"\n")
	h.dock.have[camelImage] = true
	h.dock.images[camelImage] = camelConfig()
	h.dock.manifests = map[string]bool{"eclipse-temurin:21-jre": true}
	h.dock.images[camelTag] = &docker.ImageConfig{Env: []string{"JAVA_HOME=/opt/java/openjdk", "JAVA_VERSION=jdk-21.0.14+7"}}
	ff := &fakeFiles{images: map[string]map[string]string{camelImage: camelFiles()}}
	h.app.Files = ff
	return h, ff
}

const camelDockerfile = `FROM eclipse-temurin:21-jre
RUN set -e; \
    for n in "$(getent passwd 10001 | cut -d: -f1)" camelbee; do if [ -n "$n" ] && getent passwd "$n" >/dev/null; then userdel "$n"; fi; done; \
    n="$(getent group 65533 | cut -d: -f1)"; if [ -n "$n" ] && [ "$n" != nogroup ]; then groupdel "$n" || true; fi; \
    if getent group nogroup >/dev/null; then groupmod -o -g 65533 nogroup; else groupadd -o -g 65533 nogroup; fi; \
    useradd -u 10001 -g 65533 -d /home/camelbee -m -s /usr/sbin/nologin camelbee
COPY --from=camelbee/camelbee-generator:4.2.1 --chown=10001:65533 /opt/camelbee /opt/camelbee
ENV JAVA_OPTS="-Xms128m -Xmx512m"
ENV CAMELBEE_M2="/opt/camelbee/m2"
ENV CAMELBEE_GENERATOR_WORKSPACE_DIR="/tmp/camelbee-generator"
WORKDIR /opt/camelbee
USER camelbee
EXPOSE 8090/tcp
ENTRYPOINT ["sh","-c","exec java $JAVA_OPTS -Dquarkus.http.host=0.0.0.0 -jar /opt/camelbee/app/quarkus-run.jar"]
`

func TestJvmSwapCamelbee(t *testing.T) {
	h, ff := camelHarness(t)
	var df string
	var built docker.BuildOptions
	h.dock.onBuild = func(o docker.BuildOptions) {
		built = o
		b, err := os.ReadFile(o.Dockerfile)
		if err != nil {
			t.Errorf("the Dockerfile of the build: %v", err)
		}
		df = string(b)
	}
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelTag}) {
		t.Fatalf("observed %v, want the derived image", got)
	}
	if df != camelDockerfile {
		t.Errorf("Dockerfile:\n%s\nwant:\n%s", df, camelDockerfile)
	}
	if built.Tag != camelTag || built.Context == "" || built.Dockerfile == "" {
		t.Errorf("build options %+v", built)
	}
	if !reflect.DeepEqual(ff.opened, []string{camelImage}) || ff.closed != 1 {
		t.Errorf("opened %v, closed %d", ff.opened, ff.closed)
	}
	for _, out := range []string{h.stderr.String(), h.stdout.String()} {
		for _, want := range []string{
			"image camelbee/camelbee-generator:4.2.1 is a Java program on an Alpine (musl) JVM and has no glibc twin; its JVM was replaced by eclipse-temurin:21-jre (glibc), in the derived image dock2nano/jvm/web:abcdef012345",
			"This is an approximation, to be reviewed",
			"(JAVA_VERSION of the original jdk-21.0.13.1+2, of the base jdk-21.0.14+7)",
			"paths copied from the original: /opt/camelbee\n",
			"paths named by the image that are not in it, so not copied: /tmp/camelbee-generator\n",
			"environment kept: JAVA_OPTS, CAMELBEE_M2, CAMELBEE_GENERATOR_WORKSPACE_DIR; left out, the base sets them: PATH, JAVA_HOME, JAVA_VERSION;",
			"user camelbee (uid 10001) and group nogroup (gid 65533) of the original are created\n",
			"1 copied files are linked to musl and will not load on glibc: /opt/camelbee/bin/native (interpreter /lib/ld-musl-x86_64.so.1)\n",
			"--no-jvm-swap keeps the original",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("missing %q in:\n%s", want, out)
			}
		}
	}
	if !strings.Contains(h.stderr.String(), "service web: warning: image camelbee") {
		t.Errorf("the notes are not warnings of the service:\n%s", h.stderr)
	}
	if strings.Contains(h.stdout.String(), "glibc-tool") {
		t.Errorf("a glibc program is listed as musl:\n%s", h.stdout)
	}
	wantCalls := []string{"has " + camelImage, "inspect " + camelImage, "has eclipse-temurin:21-jre", "manifest eclipse-temurin:21-jre", "build " + camelTag, "inspect " + camelTag}
	if !reflect.DeepEqual(h.dock.calls, wantCalls) {
		t.Errorf("calls %v\nwant  %v", h.dock.calls, wantCalls)
	}
}

func TestJvmSwapTriggerMatrix(t *testing.T) {
	for _, tc := range []struct {
		name  string
		args  []string
		cfg   func(c *docker.ImageConfig)
		files func(m map[string]string)
		open  bool
		swap  bool
		warn  bool
	}{
		{name: "java on alpine without twin", open: true, swap: true},
		{name: "java on alpine, flag off", args: []string{"--no-jvm-swap"}},
		{name: "java on alpine, libc flag off", args: []string{"--no-libc-swap"}},
		{name: "java on glibc", open: true, files: func(m map[string]string) { delete(m, "/etc/alpine-release") }},
		{name: "not java on alpine", cfg: func(c *docker.ImageConfig) {
			c.Env = []string{"PATH=/bin"}
			c.Entrypoint = []string{"/opt/camelbee/bin/native"}
		}},
		{name: "java by the entrypoint only, no version to read", cfg: func(c *docker.ImageConfig) {
			c.Env = []string{"PATH=/bin"}
			c.Entrypoint = []string{"java", "-jar", "/opt/camelbee/app/quarkus-run.jar"}
		}, open: true, warn: true},
		{name: "java by the command only, no version to read", cfg: func(c *docker.ImageConfig) {
			c.Env = []string{"PATH=/bin"}
			c.Entrypoint = nil
			c.Cmd = []string{"/opt/java/openjdk/bin/java", "-jar", "/opt/camelbee/app/quarkus-run.jar"}
		}, open: true, warn: true},
		{name: "musl found by the loader only", open: true, swap: true, files: func(m map[string]string) {
			delete(m, "/etc/alpine-release")
			m["/lib/ld-musl-x86_64.so.1"] = "x"
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, ff := camelHarness(t)
			if tc.cfg != nil {
				tc.cfg(h.dock.images[camelImage])
			}
			if tc.files != nil {
				tc.files(ff.images[camelImage])
			}
			h.mustRun(0, append([]string{"convert"}, tc.args...)...)
			if (len(ff.opened) > 0) != tc.open {
				t.Errorf("image opened: %v, want %v", ff.opened, tc.open)
			}
			want := camelImage
			if tc.swap {
				want = camelTag
			}
			if got := h.names(); !reflect.DeepEqual(got, []string{want}) {
				t.Errorf("observed %v, want %s", got, want)
			}
			if (len(h.dock.builds) > 0) != tc.swap {
				t.Errorf("builds %v, swap wanted %v", h.dock.builds, tc.swap)
			}
			if got := strings.Contains(h.stderr.String(), "JVM"); got != (tc.swap || tc.warn) {
				t.Errorf("a note about the JVM: %v, want %v\n%s", got, tc.swap || tc.warn, h.stderr)
			}
		})
	}
}

func TestJvmSwapAfterTheTwin(t *testing.T) {
	// the twin rule finds the glibc image: the JVM swap sees that it is not musl
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: eclipse-temurin:21-jdk-alpine\n")
	h.dock.manifests = map[string]bool{"eclipse-temurin:21-jdk": true}
	cfg := &docker.ImageConfig{Env: []string{"JAVA_HOME=/opt/java/openjdk", "JAVA_VERSION=jdk-21.0.14+7"}, Cmd: []string{"jshell"}}
	h.dock.images["eclipse-temurin:21-jdk"] = cfg
	ff := &fakeFiles{images: map[string]map[string]string{"eclipse-temurin:21-jdk-alpine": {"/etc/alpine-release": "3"}, "eclipse-temurin:21-jdk": {"/etc/debian_version": "12"}}}
	h.app.Files = ff
	h.mustRun(0, "convert", "--pull")
	if got := h.names(); !reflect.DeepEqual(got, []string{"eclipse-temurin:21-jdk"}) {
		t.Fatalf("observed %v", got)
	}
	if !reflect.DeepEqual(ff.opened, []string{"eclipse-temurin:21-jdk"}) || len(h.dock.builds) != 0 {
		t.Errorf("opened %v, builds %v", ff.opened, h.dock.builds)
	}
}

func TestJvmSwapBaseChoice(t *testing.T) {
	for _, tc := range []struct {
		name    string
		version string
		javac   bool
		release string
		want    string
	}{
		{"jre of 21", "jdk-21.0.13.1+2", false, "", "eclipse-temurin:21-jre"},
		{"jdk when javac is there", "jdk-21.0.13.1+2", true, "", "eclipse-temurin:21-jdk"},
		{"17.0.2", "17.0.2", false, "", "eclipse-temurin:17-jre"},
		{"1.8.0_402", "1.8.0_402", false, "", "eclipse-temurin:8-jre"},
		{"11.0.x", "11.0.22", true, "", "eclipse-temurin:11-jdk"},
		{"no JAVA_VERSION, the release file", "", false, "JAVA_VERSION=\"17.0.9\"\n", "eclipse-temurin:17-jre"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, ff := camelHarness(t)
			c := h.dock.images[camelImage]
			var env []string
			for _, e := range c.Env {
				if strings.HasPrefix(e, "JAVA_VERSION=") {
					if tc.version == "" {
						continue
					}
					e = "JAVA_VERSION=" + tc.version
				}
				env = append(env, e)
			}
			c.Env = env
			files := ff.images[camelImage]
			if tc.javac {
				files["/opt/java/openjdk/bin/javac"] = "x"
			}
			if tc.release != "" {
				files["/opt/java/openjdk/release"] = tc.release
			}
			h.dock.manifests = map[string]bool{tc.want: true}
			df := ""
			h.dock.onBuild = func(o docker.BuildOptions) {
				b, _ := os.ReadFile(o.Dockerfile)
				df = string(b)
			}
			h.mustRun(0, "convert")
			if !strings.HasPrefix(df, "FROM "+tc.want+"\n") {
				t.Errorf("Dockerfile starts with %q, want FROM %s", strings.SplitN(df, "\n", 2)[0], tc.want)
			}
		})
	}
}

func TestJvmSwapCopiedPaths(t *testing.T) {
	h, ff := camelHarness(t)
	c := h.dock.images[camelImage]
	c.WorkingDir = "/app"
	c.Entrypoint = []string{"java", "-Dconf=/etc/app/a.conf", "-jar", "/srv/app.jar", "--data=/data/in"}
	c.Env = append(c.Env, "EXTRA_HOME=/opt/java/openjdk/lib", "LIBS=/usr/lib/app", "TMPFILES=/srv/app.jar:/app/conf", "GONE=/nowhere/x")
	files := ff.images[camelImage]
	files["/app/run.sh"] = "#!/bin/sh"
	files["/app/conf/a.yml"] = "a"
	files["/srv/app.jar"] = "PK"
	files["/data/in/x"] = "1"
	files["/usr/lib/app/lib.so"] = "x"
	files["/etc/app/a.conf"] = "x"
	var df string
	h.dock.onBuild = func(o docker.BuildOptions) {
		b, _ := os.ReadFile(o.Dockerfile)
		df = string(b)
	}
	h.mustRun(0, "convert")
	var copies []string
	for _, l := range strings.Split(df, "\n") {
		if strings.HasPrefix(l, "COPY ") {
			copies = append(copies, l)
		}
	}
	want := []string{
		"COPY --from=" + camelImage + " --chown=10001:65533 /app /app",
		"COPY --from=" + camelImage + " --chown=10001:65533 /srv/app.jar /srv/app.jar",
		"COPY --from=" + camelImage + " --chown=10001:65533 /data/in /data/in",
	}
	if !reflect.DeepEqual(copies, want) {
		t.Errorf("copies:\n%s\nwant:\n%s", strings.Join(copies, "\n"), strings.Join(want, "\n"))
	}
	out := h.stdout.String()
	for _, w := range []string{
		"paths copied from the original: /app, /srv/app.jar, /data/in\n",
		"not in it, so not copied: /opt/camelbee/m2, /tmp/camelbee-generator, /nowhere/x\n",
		"/etc/app/a.conf (a system directory (/etc))",
		"/opt/java/openjdk/lib (JAVA_HOME)",
		"/usr/lib/app (a system directory (/usr))",
	} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in:\n%s", w, out)
		}
	}
}

func TestJvmSwapUser(t *testing.T) {
	for _, tc := range []struct {
		name, user string
		passwd     string
		group      string
		wantRun    string
		wantUser   string
		noRun      bool
	}{
		{name: "name, uid and gid kept", user: "app", passwd: "app:x:2000:3000::/srv/home:/bin/sh\n", group: "grp:x:3000:\n",
			wantRun: "useradd -u 2000 -g 3000 -d /srv/home -m -s /bin/sh app", wantUser: "USER app\n"},
		{name: "uid and gid", user: "2000:3000", passwd: "app:x:2000:3000::/:/bin/sh\n", group: "grp:x:3000:\n",
			wantRun: "groupadd -o -g 3000 grp", wantUser: "USER 2000:3000\n"},
		{name: "root", user: "root", noRun: true, wantUser: "USER root\n"},
		{name: "no user", user: "", noRun: true},
		{name: "a number without a line", user: "20000", passwd: "x:x:1:1::/:/bin/sh\n", noRun: true, wantUser: "USER 20000\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, ff := camelHarness(t)
			h.dock.images[camelImage].User = tc.user
			files := ff.images[camelImage]
			files["/etc/passwd"], files["/etc/group"] = tc.passwd, tc.group
			var df string
			h.dock.onBuild = func(o docker.BuildOptions) {
				b, _ := os.ReadFile(o.Dockerfile)
				df = string(b)
			}
			h.mustRun(0, "convert")
			if got := strings.Contains(df, "\nRUN "); got == tc.noRun {
				t.Errorf("RUN line: %v\n%s", got, df)
			}
			if tc.noRun && strings.Contains(df, "--chown") {
				t.Errorf("a chown without a created user:\n%s", df)
			}
			if tc.wantRun != "" && !strings.Contains(df, tc.wantRun) {
				t.Errorf("missing %q in\n%s", tc.wantRun, df)
			}
			if tc.wantUser == "" && strings.Contains(df, "\nUSER ") || tc.wantUser != "" && !strings.Contains(df, "\n"+tc.wantUser) {
				t.Errorf("USER line, want %q:\n%s", tc.wantUser, df)
			}
		})
	}
}

func TestJvmSwapMuslListIsCapped(t *testing.T) {
	h, ff := camelHarness(t)
	for i := 0; i < 25; i++ {
		ff.images[camelImage]["/opt/camelbee/bin/tool"+string(rune('a'+i))] = muslELF("/lib/ld-musl-x86_64.so.1")
	}
	ff.images[camelImage]["/opt/camelbee/lib/libnetty-linux-musl.so"] = muslELF("")
	h.mustRun(0, "convert")
	out := h.stdout.String()
	if !strings.Contains(out, "27 copied files are linked to musl") || !strings.Contains(out, "and 7 more") {
		t.Errorf("report:\n%s", out)
	}
}

func TestJvmSwapNameOfAMuslLibraryIsFlagged(t *testing.T) {
	h, ff := camelHarness(t)
	delete(ff.images[camelImage], "/opt/camelbee/bin/native")
	ff.images[camelImage]["/opt/camelbee/lib/libnetty-linux-musl.so"] = muslELF("")
	h.mustRun(0, "convert")
	if !strings.Contains(h.stdout.String(), "/opt/camelbee/lib/libnetty-linux-musl.so (the name says musl)") {
		t.Errorf("report:\n%s", h.stdout)
	}
}

func TestJvmSwapNoMuslFileNoLine(t *testing.T) {
	h, ff := camelHarness(t)
	delete(ff.images[camelImage], "/opt/camelbee/bin/native")
	h.mustRun(0, "convert")
	if strings.Contains(h.stdout.String(), "copied files are linked to musl") {
		t.Errorf("report:\n%s", h.stdout)
	}
}

func TestJvmSwapFailuresKeepTheOriginal(t *testing.T) {
	for _, tc := range []struct {
		name string
		mut  func(h *harness, ff *fakeFiles)
		want string
	}{
		{"tag does not exist", func(h *harness, ff *fakeFiles) { h.dock.manifests = nil },
			"the glibc image eclipse-temurin:21-jre does not exist"},
		{"lookup fails", func(h *harness, ff *fakeFiles) {
			h.dock.manifestErr = &docker.LookupError{Attempts: 3, Err: errors.New("deadline exceeded")}
		}, "the glibc image eclipse-temurin:21-jre could not be looked up (3 attempts, last error: deadline exceeded)"},
		{"copy fails", func(h *harness, ff *fakeFiles) {
			ff.walkErr = map[string]error{"/opt/camelbee": errors.New("disk full")}
		},
			"reading /opt/camelbee failed (disk full)"},
		{"build fails", func(h *harness, ff *fakeFiles) { h.dock.buildErr = errors.New("COPY failed") },
			"the build of the derived image on eclipse-temurin:21-jre failed (COPY failed)"},
		{"version unknown", func(h *harness, ff *fakeFiles) {
			c := h.dock.images[camelImage]
			c.Env = []string{"JAVA_HOME=/opt/java/openjdk"}
			delete(ff.images[camelImage], "/opt/java/openjdk/release")
		}, "the version of Java is not in JAVA_VERSION or in the release file"},
		{"user not in passwd", func(h *harness, ff *fakeFiles) { h.dock.images[camelImage].User = "ghost" },
			"the user ghost of the image is not in /etc/passwd of the original"},
		{"nothing to copy", func(h *harness, ff *fakeFiles) {
			c := h.dock.images[camelImage]
			c.WorkingDir = "/"
			c.Entrypoint = []string{"java", "-version"}
			c.Env = c.Env[:3]
		}, "no path of the application"},
		{"env with a line break", func(h *harness, ff *fakeFiles) {
			c := h.dock.images[camelImage]
			c.Env = append(c.Env, "BAD=a\nb")
		}, "the value of BAD has a line break"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, ff := camelHarness(t)
			tc.mut(h, ff)
			h.mustRun(0, "convert")
			if got := h.names(); !reflect.DeepEqual(got, []string{camelImage}) {
				t.Errorf("observed %v, want the original", got)
			}
			for _, out := range []string{h.stderr.String(), h.stdout.String()} {
				if !strings.Contains(out, tc.want) {
					t.Errorf("missing %q in:\n%s", tc.want, out)
				}
				if !strings.Contains(out, "its JVM could not be replaced by a glibc one") || !strings.Contains(out, "the Alpine image is kept, so the JVM may not start on nanos (docs/jvm-glibc.md)") {
					t.Errorf("the warning does not say that the image is kept:\n%s", out)
				}
			}
			if ff.closed != 1 {
				t.Errorf("the image was closed %d times", ff.closed)
			}
		})
	}
}

func TestJvmSwapOpenFails(t *testing.T) {
	h, ff := camelHarness(t)
	ff.openErr = errors.New("docker create: no space left")
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelImage}) {
		t.Errorf("observed %v", got)
	}
	if !strings.Contains(h.stderr.String(), "could not be opened to see whether its JVM is musl (docker create: no space left); the image is kept") {
		t.Errorf("stderr:\n%s", h.stderr)
	}
}

func TestJvmSwapDockerfileBuild(t *testing.T) {
	// a service built from a Dockerfile: the image it builds is the one that is swapped
	h := newHarness(t)
	h.write("compose.yaml", "name: p\nservices:\n  web:\n    build: .\n")
	h.write("Dockerfile", "FROM scratch\n")
	tag := "dock2nano/p/web:latest"
	cfg := camelConfig()
	h.dock.images[tag] = cfg
	files := camelFiles()
	ff := &fakeFiles{images: map[string]map[string]string{tag: files}}
	h.app.Files = ff
	h.dock.manifests = map[string]bool{"eclipse-temurin:21-jre": true}
	derived := "dock2nano/jvm/web:abcdef012345"
	h.dock.images[derived] = &docker.ImageConfig{Env: []string{"JAVA_VERSION=jdk-21.0.14+7"}}
	var froms []string
	h.dock.onBuild = func(o docker.BuildOptions) {
		b, _ := os.ReadFile(o.Dockerfile)
		froms = append(froms, strings.SplitN(string(b), "\n", 2)[0])
	}
	h.mustRun(0, "convert")
	if !reflect.DeepEqual(froms, []string{"FROM scratch", "FROM eclipse-temurin:21-jre"}) {
		t.Errorf("builds %v", froms)
	}
	if got := h.names(); !reflect.DeepEqual(got, []string{derived}) {
		t.Errorf("observed %v", got)
	}
	if h.dock.builds[1].Tag != derived || !strings.Contains(h.dock.builds[1].Dockerfile, "dock2nano-jvm-") {
		t.Errorf("second build %+v", h.dock.builds[1])
	}
}

func TestJvmSwapNoJvmSwapFlagIsParsed(t *testing.T) {
	h := newHarness(t)
	o, err := h.app.parseConvert([]string{"--no-jvm-swap"})
	if err != nil || !o.noJvmSwap || o.noLibcSwap {
		t.Fatalf("options %+v, err %v", o, err)
	}
}

func TestJvmSwapTagOfTheDerivedImage(t *testing.T) {
	for _, tc := range []struct{ service, id, want string }{
		{"web", "sha256:abcdef0123456789", "dock2nano/jvm/web:abcdef012345"},
		{"Web_App", "abc", "dock2nano/jvm/web_app:abc"},
		{"web", "", "dock2nano/jvm/web:latest"},
	} {
		if got := jvmTag(tc.service, tc.id); got != tc.want {
			t.Errorf("jvmTag(%q, %q) = %q, want %q", tc.service, tc.id, got, tc.want)
		}
	}
}

func TestJvmSwapOldJavaHomeNamedByTheStartIsWarned(t *testing.T) {
	h, ff := camelHarness(t)
	c := h.dock.images[camelImage]
	c.Env[0] = "PATH=/usr/lib/jvm/java-17-openjdk/bin:/usr/bin"
	c.Env[1] = "JAVA_HOME=/usr/lib/jvm/java-17-openjdk"
	c.Entrypoint = []string{"/usr/lib/jvm/java-17-openjdk/bin/java", "-jar", "/opt/camelbee/app/quarkus-run.jar"}
	delete(ff.images[camelImage], "/opt/java/openjdk/release")
	h.mustRun(0, "convert")
	if !strings.Contains(h.stdout.String(), "its JAVA_HOME was /usr/lib/jvm/java-17-openjdk and the base has /opt/java/openjdk") {
		t.Errorf("report:\n%s", h.stdout)
	}
}
