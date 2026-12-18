package cmd

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path"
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
	// walkErr fails the walk of a path, readErr the read of a file
	walkErr map[string]error
	readErr map[string]error
	closed  int
	// links are the paths that are symbolic links in every image: path -> target
	links map[string]string
	// openErrs fails the opening of the named images; baseReadErr the read of a file of a base (eclipse-temurin:*); closeErr the Close of a reader
	openErrs    map[string]error
	baseReadErr map[string]error
	closeErr    error
	// onClose is called with the image of a reader that is closed
	onClose func(image string)
}

// baseFiles is what the glibc base has of the system that the tests look for.
func baseFiles() map[string]string {
	return map[string]string{"/bin/sh": "dash", "/usr/bin/env": "env", "/etc/debian_version": "12"}
}

func (f *fakeFiles) OpenImage(ctx context.Context, image string) (ImageReader, error) {
	f.opened = append(f.opened, image)
	if f.openErr != nil {
		return nil, f.openErr
	}
	if err := f.openErrs[image]; err != nil {
		return nil, err
	}
	files := f.images[image]
	if files == nil && strings.HasPrefix(image, "eclipse-temurin:") {
		files = baseFiles()
	}
	return &fakeReader{f: f, files: files, image: image}, nil
}

type fakeReader struct {
	f     *fakeFiles
	files map[string]string
	image string
}

func (r *fakeReader) Close() error {
	r.f.closed++
	if r.f.onClose != nil {
		r.f.onClose(r.image)
	}
	return r.f.closeErr
}

// ID is the container that the real reader makes.
func (r *fakeReader) ID() string {
	return "helper-" + strings.NewReplacer("/", "_", ":", "_").Replace(r.image)
}

// inLinkedDir gives the place of a path that lies below a link, the way the daemon resolves the directories of a path:
// ("", "") when no link is above it, else the real path and the written prefix that the first link replaces. The links
// are taken from the root down (the shortest prefix first, in the order of their names) and the result is resolved
// again until no link is above it, so that links in links work; a cycle (more than 40 steps) gives ("", "").
func (r *fakeReader) inLinkedDir(p string) (real, prefix string) {
	var names []string
	for lk := range r.f.links {
		names = append(names, lk)
	}
	sort.Slice(names, func(i, j int) bool {
		if len(names[i]) != len(names[j]) {
			return len(names[i]) < len(names[j])
		}
		return names[i] < names[j]
	})
	cur := p
	for i := 0; i < 40; i++ {
		moved := false
		for _, lk := range names {
			if !strings.HasPrefix(cur, lk+"/") {
				continue
			}
			t := r.f.links[lk]
			if !strings.HasPrefix(t, "/") {
				t = path.Join(path.Dir(lk), t)
			}
			if prefix == "" {
				prefix = lk
			}
			cur = path.Clean(t + cur[len(lk):])
			moved = true
			break
		}
		if !moved {
			if cur == p {
				return "", ""
			}
			return cur, prefix
		}
	}
	return "", ""
}

func (r *fakeReader) ReadFile(ctx context.Context, p string, max int64) ([]byte, bool, error) {
	if _, ok := r.f.links[p]; !ok {
		if real, _ := r.inLinkedDir(p); real != "" {
			return r.ReadFile(ctx, real, max)
		}
	}
	if err := r.f.readErr[p]; err != nil {
		return nil, false, err
	}
	if err := r.f.baseReadErr[p]; err != nil && strings.HasPrefix(r.image, "eclipse-temurin:") {
		return nil, false, err
	}
	if _, ok := r.f.links[p]; ok {
		// a link is found and has no bytes
		return nil, true, nil
	}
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
	if _, ok := r.f.links[p]; !ok {
		if real, _ := r.inLinkedDir(p); real != "" {
			// the names are those of the written path
			return r.Walk(ctx, real, func(e docker.FileEntry) error {
				e.Name = p + e.Name[len(real):]
				return fn(e)
			})
		}
	}
	if err := r.f.walkErr[p]; err != nil {
		return false, err
	}
	if t, ok := r.f.links[p]; ok {
		return true, fn(docker.FileEntry{Name: p, Link: t})
	}
	var keys []string
	for k := range r.files {
		if k == p || strings.HasPrefix(k, p+"/") {
			keys = append(keys, k)
		}
	}
	// the links below the path are entries of the walk too
	for k := range r.f.links {
		if strings.HasPrefix(k, p+"/") {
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
		if t, ok := r.f.links[k]; ok {
			if err := fn(docker.FileEntry{Name: k, Link: t}); err != nil {
				return true, err
			}
			continue
		}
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
	camelRun   = "t1"
	camelSrc   = "dock2nano/jvm-src/web:abcdef012345-t1"
)

const camelEntry = "exec java $JAVA_OPTS -Dquarkus.http.host=0.0.0.0 -jar /opt/camelbee/app/quarkus-run.jar"

func camelConfig() *docker.ImageConfig {
	c := &docker.ImageConfig{ID: camelID, RepoTags: []string{camelImage, camelSrc}}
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
	m["/bin/sh"] = "busybox"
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
	files := camelFiles()
	// the files are read by the ID of the image, as they are copied by it
	ff := &fakeFiles{images: map[string]map[string]string{camelImage: files, camelID: files}}
	h.app.Files = ff
	old := jvmRunSuffix
	jvmRunSuffix = func() string { return camelRun }
	t.Cleanup(func() { jvmRunSuffix = old })
	return h, ff
}

const camelDockerfile = `FROM eclipse-temurin:21-jre
RUN set -e; \
    for n in "$(getent passwd 10001 | cut -d: -f1)" camelbee; do if [ -n "$n" ] && getent passwd "$n" >/dev/null; then userdel "$n"; fi; done; \
    n="$(getent group 65533 | cut -d: -f1)"; if [ -n "$n" ] && [ "$n" != nogroup ]; then if getent group nogroup >/dev/null; then groupdel "$n"; else groupmod -n nogroup "$n"; fi; fi; \
    if getent group nogroup >/dev/null; then groupmod -o -g 65533 nogroup; else groupadd -o -g 65533 nogroup; fi; \
    useradd -u 10001 -g 65533 -d /home/camelbee -m -s /usr/sbin/nologin camelbee
COPY --from=dock2nano/jvm-src/web:abcdef012345-t1 --chown=10001:65533 /opt/camelbee /opt/camelbee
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
	// the image by its ID, and the base for the program sh of the start
	if !reflect.DeepEqual(ff.opened, []string{camelID, "eclipse-temurin:21-jre"}) || ff.closed != 2 {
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
			"1 copied file is linked to musl and will not load on glibc: /opt/camelbee/bin/native (interpreter /lib/ld-musl-x86_64.so.1)\n",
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
	wantCalls := []string{"has " + camelImage, "inspect " + camelImage, "has eclipse-temurin:21-jre", "manifest eclipse-temurin:21-jre", "tag " + camelID + " " + camelSrc, "build " + camelTag, "inspect " + camelTag, "inspect " + camelID, "rmi " + camelSrc}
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
		{name: "java on glibc", open: true, files: func(m map[string]string) {
			delete(m, "/etc/alpine-release")
			m["/opt/java/openjdk/bin/java"] = muslELF("/lib64/ld-linux-x86-64.so.2")
		}},
		{name: "glibc java on alpine", open: true, files: func(m map[string]string) {
			m["/opt/java/openjdk/bin/java"] = muslELF("/usr/glibc-compat/lib/ld-linux-x86-64.so.2")
		}},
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
		{name: "musl found by the loader only, no java file to read", open: true, swap: true, files: func(m map[string]string) {
			delete(m, "/etc/alpine-release")
			delete(m, "/opt/java/openjdk/bin/java")
			m["/lib/ld-musl-x86_64.so.1"] = "x"
		}},
		{name: "musl found by the java file only", open: true, swap: true, files: func(m map[string]string) {
			delete(m, "/etc/alpine-release")
		}},
		{name: "java file is not readable and no mark of musl", open: true, files: func(m map[string]string) {
			delete(m, "/etc/alpine-release")
			delete(m, "/opt/java/openjdk/bin/java")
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
		"COPY --from=" + camelSrc + " --chown=10001:65533 /app /app",
		"COPY --from=" + camelSrc + " --chown=10001:65533 /srv/app.jar /srv/app.jar",
		"COPY --from=" + camelSrc + " --chown=10001:65533 /data/in /data/in",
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
		{"workdir with a vertical tab", func(h *harness, ff *fakeFiles) {
			h.dock.images[camelImage].WorkingDir = "/opt/camelbee\v/etc"
			ff.images[camelImage]["/opt/camelbee\v/etc"] = "x"
		}, "WORKDIR \"/opt/camelbee\\v/etc\" has the character U+000B"},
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
			if ff.closed != len(ff.opened) {
				t.Errorf("%d images opened, %d closed", len(ff.opened), ff.closed)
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
	ff := &fakeFiles{images: map[string]map[string]string{tag: files, camelID: files}}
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

// derivedRemoved are the images removed other than the private tag of the original.
func derivedRemoved(h *harness) []string {
	var out []string
	for _, i := range h.dock.rmi {
		if i != camelSrc {
			out = append(out, i)
		}
	}
	return out
}

// builtDockerfile makes the harness keep the Dockerfile of the derived image.
func builtDockerfile(h *harness) *string {
	df := new(string)
	h.dock.onBuild = func(o docker.BuildOptions) {
		b, _ := os.ReadFile(o.Dockerfile)
		*df = string(b)
	}
	return df
}

// R6 of the review: the program of the entrypoint is a script under /usr/local/bin (a
// system directory for the rule): it is not copied, yet the swap is said to
// be done and the derived image is observed without it.
func TestEntrypointProgramUnderUsrLocalIsNotLost(t *testing.T) {
	for _, ep := range []string{"/usr/local/bin/start.sh", "docker-entrypoint.sh"} {
		t.Run(ep, func(t *testing.T) {
			h, ff := camelHarness(t)
			c := h.dock.images[camelImage]
			c.Entrypoint = []string{ep}
			name := ep
			if !strings.HasPrefix(name, "/") {
				name = "/usr/local/bin/" + name
			}
			ff.images[camelImage][name] = "#!/bin/sh\nexec java -jar /opt/camelbee/app/quarkus-run.jar\n"
			df := builtDockerfile(h)
			h.mustRun(0, "convert")
			if got := h.names(); !reflect.DeepEqual(got, []string{camelTag}) {
				t.Fatalf("observed %v, want the derived image", got)
			}
			if !strings.Contains(*df, " "+name+" "+name+"\n") {
				t.Errorf("the derived image is used and has no %s:\n%s", name, *df)
			}
		})
	}
}

func TestJarUnderUsrShareIsCopiedAndAProgramThatIsNotInTheImageFailsTheSwap(t *testing.T) {
	h, ff := camelHarness(t)
	c := h.dock.images[camelImage]
	c.Entrypoint = []string{"java", "-jar", "/usr/share/app/a.jar"}
	ff.images[camelImage]["/usr/share/app/a.jar"] = "PK"
	df := builtDockerfile(h)
	h.mustRun(0, "convert")
	if !strings.Contains(*df, " /usr/share/app/a.jar /usr/share/app/a.jar\n") {
		t.Errorf("the jar is not copied:\n%s", *df)
	}

	// the program is named, and the image does not have it: the swap fails, the original is kept
	h, _ = camelHarness(t)
	h.dock.images[camelImage].Entrypoint = []string{"/usr/local/bin/gone.sh"}
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelImage}) || len(h.dock.builds) != 0 {
		t.Errorf("observed %v, builds %v", got, h.dock.builds)
	}
	if !strings.Contains(h.stderr.String(), "the program /usr/local/bin/gone.sh of the start (/usr/local/bin/gone.sh) is not among the copied paths") {
		t.Errorf("stderr:\n%s", h.stderr)
	}

	// a relative program that is in no directory of the PATH of the image
	h, _ = camelHarness(t)
	h.dock.images[camelImage].Entrypoint = []string{"nowhere.sh"}
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelImage}) || !strings.Contains(h.stderr.String(), "the program nowhere.sh of the start was not found in the PATH of the image") {
		t.Errorf("observed %v\n%s", got, h.stderr)
	}
}

// R7 of the review: an Alpine image whose JVM is linked to glibc (a glibc shim, as the older
// AdoptOpenJDK alpine images) is swapped although its JVM is not musl.
func TestGlibcJvmOnAlpineIsNotSwapped(t *testing.T) {
	h, ff := camelHarness(t)
	ff.images[camelImage]["/opt/java/openjdk/bin/java"] = muslELF("/usr/glibc-compat/lib/ld-linux-x86-64.so.2")
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelImage}) {
		t.Errorf("observed %v, the JVM of the image is glibc", got)
	}
	if len(h.dock.builds) != 0 {
		t.Errorf("builds %v", h.dock.builds)
	}
}

// R8 of the review: the paths of the service in the compose file (command, working_dir) are
// not read: the jar that the command of the service runs is not copied.
func TestPathsOfTheComposeServiceAreCopied(t *testing.T) {
	h, ff := camelHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: "+camelImage+"\n    command: [\"java\", \"-jar\", \"/srv/app.jar\"]\n    working_dir: /w\n    environment:\n      DATA: /var/data\n")
	c := h.dock.images[camelImage]
	c.Entrypoint = nil
	c.Cmd = []string{"jshell"}
	ff.images[camelImage]["/srv/app.jar"] = "PK"
	ff.images[camelImage]["/w/x"] = "1"
	ff.images[camelImage]["/var/data/y"] = "1"
	df := builtDockerfile(h)
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelTag}) {
		t.Fatalf("observed %v", got)
	}
	for _, want := range []string{" /srv/app.jar /srv/app.jar\n", " /w /w\n", " /var/data /var/data\n"} {
		if !strings.Contains(*df, want) {
			t.Errorf("the derived image lacks%s%s", want, *df)
		}
	}
}

func TestComposeCommandThatIsJavaMakesTheServiceJava(t *testing.T) {
	// the image has no mark of Java; the compose command runs java on an Alpine JVM
	h, ff := camelHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: "+camelImage+"\n    entrypoint: [\"/opt/java/openjdk/bin/java\", \"-jar\", \"/opt/camelbee/app/quarkus-run.jar\"]\n")
	c := h.dock.images[camelImage]
	c.Env = []string{"PATH=/bin"}
	c.Entrypoint = []string{"/opt/camelbee/bin/native"}
	c.Cmd = nil
	ff.images[camelImage]["/usr/lib/jvm/default-jvm/release"] = "JAVA_VERSION=\"21.0.13\"\n"
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelTag}) {
		t.Errorf("observed %v, the entrypoint of the service runs java", got)
	}
}

func TestJvmSwapRefusesAnAncestorOfJavaHome(t *testing.T) {
	h, ff := camelHarness(t)
	h.dock.images[camelImage].WorkingDir = "/opt"
	ff.images[camelImage]["/opt/x"] = "1"
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelImage}) || len(h.dock.builds) != 0 {
		t.Errorf("observed %v, builds %v", got, h.dock.builds)
	}
	if !strings.Contains(h.stderr.String(), "the path /opt is named by the image and it holds JAVA_HOME") {
		t.Errorf("stderr:\n%s", h.stderr)
	}
}

func TestJvmSwapEnvironmentThatCannotBeWrittenIsLeftOutAndSaid(t *testing.T) {
	h, _ := camelHarness(t)
	c := h.dock.images[camelImage]
	c.Env = append(c.Env, "BAD=a\nb", "X\vADD=1")
	df := builtDockerfile(h)
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelTag}) {
		t.Fatalf("observed %v", got)
	}
	if strings.Contains(*df, "BAD") || strings.Contains(*df, "ADD") {
		t.Errorf("a refused variable is in the Dockerfile:\n%s", *df)
	}
	out := h.stdout.String()
	if !strings.Contains(out, "refused, not written in the derived image: BAD (the value has the character U+000A") || !strings.Contains(out, `"X\vADD" (the name has a character`) {
		t.Errorf("report:\n%s", out)
	}
}

func TestJvmSwapReportSaysWhatIsNotCarried(t *testing.T) {
	h, _ := camelHarness(t)
	h.dock.images[camelImage].Volumes = []string{"/var/lib/x"}
	h.write("compose.yaml", "services:\n  web:\n    image: "+camelImage+"\n    user: \"1234\"\n")
	h.mustRun(0, "convert")
	out := h.stdout.String()
	for _, want := range []string{
		"not carried to the derived image: the certificates that the image imported into its own truststore (/etc/ssl of Alpine, the cacerts of its JAVA_HOME)",
		"the HEALTHCHECK, the STOPSIGNAL and the labels of the image config",
		"the VOLUME paths /var/lib/x (they are still named in the notes of the service)",
		"the user 1234 of the compose file is not created in the derived image",
		"every copied file was given to 10001:65533 (uid:gid of the USER of the image) with --chown: files that belonged to root in the original are now owned by the user of the application",
		"The base tag eclipse-temurin:21-jre is a floating tag",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

// the VOLUME paths of the original are not in the derived image: gen still names them
func TestJvmSwapKeepsTheVolumesOfTheOriginalForTheNotes(t *testing.T) {
	h, _ := camelHarness(t)
	h.dock.images[camelImage].Volumes = []string{"/var/lib/x"}
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelTag}) {
		t.Fatalf("observed %v", got)
	}
	si := h.genIn[0].Services["web"]
	if si.Image == nil || !reflect.DeepEqual(si.Image.Volumes, []string{"/var/lib/x"}) {
		t.Fatalf("image of the service: %+v", si.Image)
	}
	if all := h.stdout.String() + h.stderr.String(); !strings.Contains(all, "are not kept as volumes") {
		t.Errorf("the note of the volumes of the image is gone:\n%s", all)
	}
}

func TestJvmSwapTwinWording(t *testing.T) {
	for _, tc := range []struct {
		name  string
		image string
		mut   func(h *harness)
		want  string
		not   string
	}{
		{"no twin to look for", camelImage, nil, "and has no glibc twin; its JVM was replaced", ""},
		{"the lookup failed", "acme/app:1.0-alpine", func(h *harness) {
			h.dock.manifestErrs = map[string]error{"acme/app:1.0": &docker.LookupError{Attempts: 3, Err: errors.New("deadline exceeded")}}
		}, "and may have a glibc twin, but the lookup failed (3 attempts, last error: deadline exceeded), so none was used; its JVM was replaced", "and has no glibc twin"},
		{"the twin does not exist", "acme/app:1.0-alpine", nil, "and has no glibc twin (tried acme/app:1.0, acme/app:1.0-bookworm, acme/app:1.0-slim, acme/app:1.0-bookworm-slim); its JVM was replaced", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, ff := camelHarness(t)
			h.write("compose.yaml", "services:\n  web:\n    image: "+tc.image+"\n")
			h.dock.have[tc.image] = true
			h.dock.images[tc.image] = h.dock.images[camelImage]
			ff.images[tc.image] = ff.images[camelImage]
			if tc.mut != nil {
				tc.mut(h)
			}
			h.mustRun(0, "convert")
			out := h.stdout.String()
			if !strings.Contains(out, tc.want) || (tc.not != "" && strings.Contains(out, tc.not)) {
				t.Errorf("missing %q in:\n%s", tc.want, out)
			}
			if got := h.names(); !reflect.DeepEqual(got, []string{camelTag}) {
				t.Errorf("observed %v", got)
			}
		})
	}
}

// the stage that was kept for apk is not "no twin"
func TestJvmSwapTwinWordingOfAKeptStageAndOfTheLookupThatFailed(t *testing.T) {
	h, _ := camelHarness(t)
	rs := &runState{twinNotes: map[string][]string{}}
	rs.setTwinWhy("web", "kept an Alpine stage of its Dockerfile: alpine stage kept (FROM x at line 1)")
	h.app.jvmSwapNotes(rs, "web", jvmReport{Image: "i", Base: "b:1", Tag: "t", TwinWhy: rs.twinWhy["web"]})
	got := strings.Join(rs.twinNotes["web"], "\n")
	if !strings.Contains(got, "and kept an Alpine stage of its Dockerfile: alpine stage kept (FROM x at line 1); its JVM was replaced") || strings.Contains(got, "has no glibc twin") {
		t.Errorf("notes:\n%s", got)
	}
}

// every step of the swap that can fail: the original is kept, a warning says which step, and
// nothing stays behind (the temporary directory is checked by the harness)
func TestJvmSwapStepsThatFailKeepTheOriginalWithAWarning(t *testing.T) {
	boom := errors.New("boom")
	for _, tc := range []struct {
		name string
		mut  func(h *harness, ff *fakeFiles)
		want string
		// removed is the derived image that must be removed
		removed bool
	}{
		{"read of the java file", func(h *harness, ff *fakeFiles) {
			ff.readErr = map[string]error{"/opt/java/openjdk/bin/java": boom}
		}, "its files could not be read to see whether its JVM is musl (boom); the image is kept", false},
		{"read of /etc/alpine-release", func(h *harness, ff *fakeFiles) {
			delete(ff.images[camelImage], "/opt/java/openjdk/bin/java")
			ff.readErr = map[string]error{"/etc/alpine-release": boom}
		}, "its files could not be read to see whether its JVM is musl (boom); the image is kept", false},
		{"read of the release file", func(h *harness, ff *fakeFiles) {
			c := h.dock.images[camelImage]
			c.Env = []string{"JAVA_HOME=/opt/java/openjdk"}
			ff.readErr = map[string]error{"/opt/java/openjdk/release": boom}
		}, "reading /opt/java/openjdk/release failed (boom)", false},
		{"read of javac", func(h *harness, ff *fakeFiles) {
			ff.readErr = map[string]error{"/opt/java/openjdk/bin/javac": boom}
		}, "reading the JDK failed (boom)", false},
		{"read of /etc/passwd", func(h *harness, ff *fakeFiles) {
			ff.readErr = map[string]error{"/etc/passwd": boom}
		}, "reading /etc/passwd failed (boom)", false},
		{"read of /etc/group", func(h *harness, ff *fakeFiles) {
			ff.readErr = map[string]error{"/etc/group": boom}
		}, "reading /etc/group failed (boom)", false},
		{"look for the program", func(h *harness, ff *fakeFiles) {
			ff.walkErr = map[string]error{"/opt/java/openjdk/bin/sh": boom}
		}, "looking for the program sh failed (boom)", false},
		{"temporary directory", func(h *harness, ff *fakeFiles) {
			jvmMkdirTemp = func(string, string) (string, error) { return "", boom }
		}, "boom; the Alpine image is kept", false},
		{"Dockerfile", func(h *harness, ff *fakeFiles) {
			jvmWriteFile = func(string, []byte, os.FileMode) error { return boom }
		}, "boom; the Alpine image is kept", false},
		{"inspect of the derived image", func(h *harness, ff *fakeFiles) {
			h.dock.inspectErr = map[string]error{camelTag: boom}
		}, "reading the derived image " + camelTag + " failed (boom); the derived image " + camelTag + " that was built is removed", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			oldMkdir, oldWrite := jvmMkdirTemp, jvmWriteFile
			t.Cleanup(func() { jvmMkdirTemp, jvmWriteFile = oldMkdir, oldWrite })
			h, ff := camelHarness(t)
			tc.mut(h, ff)
			h.mustRun(0, "convert")
			if got := h.names(); !reflect.DeepEqual(got, []string{camelImage}) {
				t.Errorf("observed %v, want the original", got)
			}
			if !strings.Contains(h.stderr.String(), tc.want) || !strings.Contains(h.stderr.String(), "warning") {
				t.Errorf("missing %q in:\n%s", tc.want, h.stderr)
			}
			if got := derivedRemoved(h); tc.removed != reflect.DeepEqual(got, []string{camelTag}) {
				t.Errorf("derived images removed %v, want removal %v", got, tc.removed)
			}
			if ff.closed != len(ff.opened) {
				t.Errorf("%d images opened, %d closed", len(ff.opened), ff.closed)
			}
		})
	}
}

func TestJvmSwapDerivedImageThatCannotBeRemovedIsSaid(t *testing.T) {
	h, _ := camelHarness(t)
	h.dock.inspectErr = map[string]error{camelTag: errors.New("boom")}
	h.dock.rmiErr = errors.New("conflict")
	h.mustRun(0, "convert")
	if !strings.Contains(h.stderr.String(), "the derived image "+camelTag+" that was built could not be removed (conflict)") {
		t.Errorf("stderr:\n%s", h.stderr)
	}
}

// a run that is interrupted at any step of the swap stops with an error: no swap, no build left, nothing observed
func TestJvmSwapInterruptedAtEachStep(t *testing.T) {
	cancelled := fmt.Errorf("step: %w", context.Canceled)
	for _, tc := range []struct {
		name string
		mut  func(h *harness, ff *fakeFiles)
		want string
	}{
		{"open", func(h *harness, ff *fakeFiles) { ff.openErr = cancelled }, "interrupted while reading the Java image"},
		{"java file", func(h *harness, ff *fakeFiles) {
			ff.readErr = map[string]error{"/opt/java/openjdk/bin/java": cancelled}
		}, "interrupted while reading the Java image"},
		{"alpine-release", func(h *harness, ff *fakeFiles) {
			delete(ff.images[camelImage], "/opt/java/openjdk/bin/java")
			ff.readErr = map[string]error{"/etc/alpine-release": cancelled}
		}, "interrupted while reading the Java image"},
		{"release", func(h *harness, ff *fakeFiles) {
			h.dock.images[camelImage].Env = []string{"JAVA_HOME=/opt/java/openjdk"}
			ff.readErr = map[string]error{"/opt/java/openjdk/release": cancelled}
		}, "interrupted while replacing the JVM"},
		{"javac", func(h *harness, ff *fakeFiles) {
			ff.readErr = map[string]error{"/opt/java/openjdk/bin/javac": cancelled}
		}, "interrupted while replacing the JVM"},
		{"lookup of the base", func(h *harness, ff *fakeFiles) { h.dock.manifestErr = cancelled }, "interrupted while looking up eclipse-temurin:21-jre"},
		{"passwd", func(h *harness, ff *fakeFiles) { ff.readErr = map[string]error{"/etc/passwd": cancelled} }, "interrupted while replacing the JVM"},
		{"program", func(h *harness, ff *fakeFiles) {
			ff.walkErr = map[string]error{"/opt/java/openjdk/bin/sh": cancelled}
		}, "interrupted while replacing the JVM"},
		{"opening the base", func(h *harness, ff *fakeFiles) {
			ff.openErrs = map[string]error{"eclipse-temurin:21-jre": cancelled}
		}, "interrupted while replacing the JVM"},
		{"reading the base", func(h *harness, ff *fakeFiles) {
			ff.baseReadErr = map[string]error{"/bin/sh": cancelled}
		}, "interrupted while replacing the JVM"},
		{"walk", func(h *harness, ff *fakeFiles) {
			ff.walkErr = map[string]error{"/opt/camelbee": cancelled}
		}, "interrupted while replacing the JVM"},
		{"tag", func(h *harness, ff *fakeFiles) { h.dock.tagErr = cancelled }, "interrupted while replacing the JVM"},
		{"build", func(h *harness, ff *fakeFiles) { h.dock.buildErr = cancelled }, "interrupted while building the image with eclipse-temurin:21-jre"},
		{"inspect", func(h *harness, ff *fakeFiles) {
			h.dock.inspectErr = map[string]error{camelTag: cancelled}
		}, "interrupted while replacing the JVM"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, ff := camelHarness(t)
			tc.mut(h, ff)
			if got := h.run("convert"); got == 0 {
				t.Fatalf("exit status 0, want an error\n%s", h.stderr)
			}
			if !strings.Contains(h.stderr.String(), tc.want) {
				t.Errorf("missing %q in:\n%s", tc.want, h.stderr)
			}
			if len(h.observed) != 0 {
				t.Errorf("observed %v after an interruption", h.names())
			}
			if got := derivedRemoved(h); tc.name == "inspect" && !reflect.DeepEqual(got, []string{camelTag}) {
				t.Errorf("the derived image was not removed: %v", h.dock.rmi)
			}
		})
	}
}

// the second observation of a service (after a stop with an error, with the others running) is of
// the swapped image of the first one: the files of the image are not read again, nothing is built again
func TestJvmSwapSecondObservationReusesTheSwappedImage(t *testing.T) {
	h, ff := camelHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: "+camelImage+"\n  db:\n    image: d\n")
	h.haveAll("d")
	h.dock.images[camelImage].Volumes = []string{"/var/lib/x"}
	failsUnless(h, camelTag, "d")
	h.mustRun(0, "convert")
	if got, want := h.names(), []string{camelTag, "d", camelTag}; !reflect.DeepEqual(got, want) {
		t.Fatalf("observed %v, want %v", got, want)
	}
	if len(h.dock.builds) != 1 || !reflect.DeepEqual(ff.opened, []string{camelID, "eclipse-temurin:21-jre"}) {
		t.Errorf("builds %v, opened %v: the swap was done again", h.dock.builds, ff.opened)
	}
	in := h.genIn[0].Services["web"]
	if in.Image == nil || !reflect.DeepEqual(in.Image.Volumes, []string{"/var/lib/x"}) {
		t.Errorf("the volumes of the original are not in the second observation: %+v", in.Image)
	}
	n := 0
	for _, c := range h.dock.calls {
		if c == "manifest eclipse-temurin:21-jre" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("the base was looked up %d times", n)
	}
}

func TestJvmSwapOpenjdkPackageOfAlpineWithoutJavaHome(t *testing.T) {
	h, ff := camelHarness(t)
	c := h.dock.images[camelImage]
	c.Env = []string{"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"}
	c.Entrypoint = []string{"java", "-jar", "/opt/camelbee/app/quarkus-run.jar"}
	files := ff.images[camelImage]
	delete(files, "/opt/java/openjdk/bin/java")
	delete(files, "/opt/java/openjdk/release")
	files["/usr/bin/java"] = ""
	files["/usr/lib/jvm/default-jvm/bin/java"] = muslELF("/lib/ld-musl-x86_64.so.1")
	files["/usr/lib/jvm/default-jvm/release"] = "JAVA_VERSION=\"17.0.9\"\n"
	h.dock.manifests = map[string]bool{"eclipse-temurin:17-jre": true}
	h.dock.images[camelTag] = &docker.ImageConfig{Env: []string{"JAVA_VERSION=17.0.9"}}
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelTag}) {
		t.Errorf("observed %v\n%s", got, h.stderr)
	}

	// without a release file the version is not known: the swap is said not to be supported
	h, ff = camelHarness(t)
	c = h.dock.images[camelImage]
	c.Env = []string{"PATH=/usr/bin:/bin"}
	c.Entrypoint = []string{"java", "-jar", "/opt/camelbee/app/quarkus-run.jar"}
	delete(ff.images[camelImage], "/opt/java/openjdk/bin/java")
	ff.images[camelImage]["/usr/bin/java"] = ""
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelImage}) || !strings.Contains(h.stderr.String(), "the JVM of this image is not supported") {
		t.Errorf("observed %v\n%s", got, h.stderr)
	}
}

// the files are copied from the ID of the image that was read, through a private tag: docker build
// cannot name an image by its ID in COPY --from (run 50262599369: pull access denied for sha256:...)
func TestJvmSwapCopiesFromAPrivateTagOfTheImageID(t *testing.T) {
	h, _ := camelHarness(t)
	df := builtDockerfile(h)
	h.mustRun(0, "convert")
	if want := []string{camelID + " " + camelSrc}; !reflect.DeepEqual(h.dock.tagged, want) {
		t.Errorf("tagged %v, want %v", h.dock.tagged, want)
	}
	if !strings.Contains(*df, "COPY --from="+camelSrc+" ") || strings.Contains(*df, camelImage) {
		t.Errorf("the copies are not from the private tag:\n%s", *df)
	}
	if !reflect.DeepEqual(h.dock.rmi, []string{camelSrc}) {
		t.Errorf("the private tag was not removed: %v", h.dock.rmi)
	}
}

func TestJvmSwapTagFailureKeepsTheOriginal(t *testing.T) {
	h, _ := camelHarness(t)
	h.dock.tagErr = errors.New("boom")
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{camelImage}) || len(h.dock.builds) != 0 {
		t.Errorf("observed %v, builds %v", got, h.dock.builds)
	}
	if !strings.Contains(h.stderr.String(), "tagging the original image "+camelID+" as "+camelSrc+" failed (boom)") {
		t.Errorf("stderr:\n%s", h.stderr)
	}
}
