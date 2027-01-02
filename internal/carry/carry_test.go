package carry

import (
	"archive/tar"
	"context"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

// fakeImage holds the paths of an image: a text that ends with "/" is a directory, "->x" a
// symbolic link, "=>x" a hard link, anything else the content of a file.
type fakeImage map[string]string

func (f fakeImage) Tar(_ context.Context, p string, fn func(*tar.Header, io.Reader) (bool, error)) (bool, error) {
	var names []string
	for n := range f {
		if n == p || strings.HasPrefix(n, p+"/") {
			names = append(names, n)
		}
	}
	if _, ok := f[p]; !ok {
		return false, nil
	}
	sort.Strings(names)
	for _, n := range names {
		v := f[n]
		h := &tar.Header{Name: strings.TrimPrefix(n, strings.TrimSuffix(path.Dir(p), "/")+"/"), Mode: 0644, Typeflag: tar.TypeReg}
		body := v
		switch {
		case v == "/":
			h.Typeflag, h.Mode, body = tar.TypeDir, 0755, ""
			h.Name += "/"
		case strings.HasPrefix(v, "->"):
			h.Typeflag, h.Linkname, body = tar.TypeSymlink, v[2:], ""
		case strings.HasPrefix(v, "=>"):
			h.Typeflag, body = tar.TypeLink, ""
			h.Linkname = strings.TrimPrefix(v[2:], strings.TrimSuffix(path.Dir(p), "/")+"/")
		}
		h.Size = int64(len(body))
		more, err := fn(h, strings.NewReader(body))
		if err != nil || !more {
			return true, err
		}
	}
	return true, nil
}

func put(t *testing.T, root, name, content string) {
	t.Helper()
	p := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// tree lists the files and links of a directory with their content.
func tree(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		if d.Type()&os.ModeSymlink != 0 {
			to, err := os.Readlink(p)
			out = append(out, rel+"->"+to)
			return err
		}
		b, err := os.ReadFile(p)
		out = append(out, rel+"="+string(b))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func dest(t *testing.T, c *Carrier, p string, names []string) Result {
	t.Helper()
	res, err := c.Dest(context.Background(), p, names)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Judge(context.Background(), &res); err != nil {
		t.Fatal(err)
	}
	return res
}

func TestCarryDirectory(t *testing.T) {
	img := fakeImage{
		"/app": "/", "/app/a": "seen-in-image", "/app/lazy/": "", "/app/lazy": "/", "/app/lazy/b": "bee",
		"/app/zhard": "=>/app/lazy/b", "/app/rel": "->lazy/b", "/app/abs": "->/etc/passwd", "/app/out": "->../etc/passwd",
		"/app/dots": "->lazy/../a", "/app/empty": "/", "/app/vol": "/", "/app/vol/x": "x",
	}
	delete(img, "/app/lazy/")
	sys := t.TempDir()
	put(t, sys, "app/a", "from-observation")
	c := &Carrier{Source: img, Sysroot: sys, Mounted: func(p string) string {
		if p == "/app/vol" || strings.HasPrefix(p, "/app/vol/") {
			return "mounted"
		}
		return ""
	}}
	res := dest(t, c, "/app", nil)
	want := []string{"app/a=from-observation", "app/lazy/b=bee", "app/rel->lazy/b", "app/zhard=bee"}
	if got := tree(t, sys); !slices.Equal(got, want) {
		t.Errorf("tree %q, want %q", got, want)
	}
	if len(res.Added) != 3 || res.Present != 1 {
		t.Errorf("added %v present %d", res.Added, res.Present)
	}
	why := strings.Join(res.Why, "; ")
	for _, w := range []string{"3 links", "2 entries under a mount"} {
		if !strings.Contains(why, w) {
			t.Errorf("why %q lacks %q", why, w)
		}
	}
	if fi, err := os.Stat(filepath.Join(sys, "app/empty")); err != nil || !fi.IsDir() {
		t.Errorf("empty directory: %v", err)
	}
}

func TestCarrySystemDirectory(t *testing.T) {
	img := fakeImage{"/usr": "/", "/usr/local": "/", "/usr/local/bin": "/", "/usr/local/bin/base": "base", "/usr/local/bin/mine": "mine", "/usr/local/bin/d": "/"}
	sys := t.TempDir()
	c := &Carrier{Source: img, Sysroot: sys}
	res := dest(t, c, "/usr/local/bin", nil)
	if got := tree(t, sys); len(got) != 0 || len(res.Why) != 1 || !res.Shared {
		t.Fatalf("without names: tree %q why %q", got, res.Why)
	}
	res = dest(t, c, "/usr/local/bin", []string{"mine", "gone", "d", "../../etc"})
	if got := tree(t, sys); !slices.Equal(got, []string{"usr/local/bin/mine=mine"}) {
		t.Errorf("tree %q", got)
	}
	if len(res.Why) != 2 {
		t.Errorf("why %q, want one for gone and one for d", res.Why)
	}
	for _, p := range []string{"/", "/usr", "/etc", "/bin", "/lib", "/usr/lib/python3", "/usr/local/tomcat/webapps", "/app", "/usr/share/nginx/html"} {
		want := p == "/" || p == "/usr" || p == "/etc" || p == "/bin" || p == "/lib" || p == "/usr/lib/python3"
		if Shared(p) != want {
			t.Errorf("Shared(%q) = %v", p, !want)
		}
	}
}

func TestCarryRefused(t *testing.T) {
	img := fakeImage{"/proc": "/", "/proc/x": "x", "/link": "->/app", "/app": "/", "/app/f": "f", "/m": "/", "/m/f": "f", "/lnk": "/", "/lnk/f": "f"}
	sys := t.TempDir()
	if err := os.MkdirAll(filepath.Join(sys, "elsewhere"), 0o755); err != nil {
		t.Fatal(err)
	}
	// the sysroot reaches /lnk through a link: nothing is written through it
	if err := os.Symlink("elsewhere", filepath.Join(sys, "lnk")); err != nil {
		t.Fatal(err)
	}
	c := &Carrier{Source: img, Sysroot: sys, Mounted: func(p string) string {
		if p == "/m" {
			return "mounted"
		}
		return ""
	}}
	for _, p := range []string{"/proc/x", "/dev", "/sys/a", "/link", "/link/f", "/m", "/lnk"} {
		res := dest(t, c, p, nil)
		if len(res.Added) != 0 || len(res.Why) == 0 {
			t.Errorf("%s: added %v why %q", p, res.Added, res.Why)
		}
	}
	if res := dest(t, c, "/not/there", nil); !res.Absent {
		t.Errorf("absent: %+v", res)
	}
	if got := tree(t, sys); !slices.Equal(got, []string{"lnk->elsewhere"}) {
		t.Errorf("tree %q", got)
	}
}

func TestCarryLimits(t *testing.T) {
	img := fakeImage{"/a": "/", "/a/1": "1234", "/a/2": "1234", "/b": "/", "/b/1": "12"}
	for _, tc := range []struct {
		files int
		bytes int64
	}{{files: 1}, {bytes: 6}} {
		sys := t.TempDir()
		c := &Carrier{Source: img, Sysroot: sys, MaxFiles: tc.files, MaxBytes: tc.bytes}
		res := dest(t, c, "/a", nil)
		if got := tree(t, sys); len(got) != 0 || len(res.Why) != 1 || !strings.Contains(res.Why[0], "limit") {
			t.Errorf("%+v: tree %q why %q", tc, got, res.Why)
		}
		// a destination that fits is still carried
		if res := dest(t, c, "/b", nil); len(res.Added) != 1 {
			t.Errorf("%+v: %+v", tc, res)
		}
	}
	// the limits are for the service, not for one destination
	sys := t.TempDir()
	c := &Carrier{Source: img, Sysroot: sys, MaxFiles: 2}
	dest(t, c, "/a", nil)
	if res := dest(t, c, "/b", nil); len(res.Added) != 0 || len(res.Why) != 1 {
		t.Errorf("second destination: %+v", res)
	}
}

// brokenImage has /app with one file whose stream dies in the middle, as when docker cp is killed
// by the time limit of the destination.
type brokenImage struct{}

func (brokenImage) Tar(_ context.Context, _ string, fn func(*tar.Header, io.Reader) (bool, error)) (bool, error) {
	more, err := fn(&tar.Header{Name: "app/", Typeflag: tar.TypeDir, Mode: 0755}, strings.NewReader(""))
	if err != nil || !more {
		return true, err
	}
	r := io.MultiReader(strings.NewReader("abc"), iotest.ErrReader(io.ErrUnexpectedEOF))
	_, err = fn(&tar.Header{Name: "app/f", Typeflag: tar.TypeReg, Mode: 0644, Size: 10}, r)
	return true, err
}

func TestCarryImageReadError(t *testing.T) {
	sys := t.TempDir()
	c := &Carrier{Source: brokenImage{}, Sysroot: sys}
	res, err := c.Dest(context.Background(), "/app", nil)
	if err != nil {
		t.Fatalf("an error of the image stops the run: %v", err)
	}
	if len(res.Why) != 1 || len(tree(t, sys)) != 0 {
		t.Errorf("why %q, tree %q", res.Why, tree(t, sys))
	}
}

// hangImage answers nothing until the time is over.
type hangImage struct{ calls *int }

func (h hangImage) Tar(ctx context.Context, _ string, _ func(*tar.Header, io.Reader) (bool, error)) (bool, error) {
	*h.calls++
	select {
	case <-ctx.Done():
		return false, ctx.Err()
	case <-time.After(10 * time.Second):
		return false, nil
	}
}

func TestCarryTimeLimits(t *testing.T) {
	calls := 0
	c := &Carrier{Source: hangImage{&calls}, Sysroot: t.TempDir(), DestTimeout: 20 * time.Millisecond}
	if res := dest(t, c, "/app", nil); len(res.Why) != 1 || !strings.Contains(res.Why[0], "took longer than 20ms") {
		t.Errorf("destination: %q", res.Why)
	}
	calls = 0
	c = &Carrier{Source: hangImage{&calls}, Sysroot: t.TempDir(), MaxTime: 20 * time.Millisecond}
	for _, p := range []string{"/app", "/other"} {
		if res := dest(t, c, p, nil); len(res.Why) != 1 || !strings.Contains(res.Why[0], "time limit for the service") {
			t.Errorf("%s: %q", p, res.Why)
		}
	}
	if calls != 1 {
		t.Errorf("%d reads after the limit of the service", calls)
	}
}

func TestCarryNoLookupAfterLimit(t *testing.T) {
	img := fakeImage{"/etc": "/", "/etc/a": "1", "/etc/b": "2", "/etc/c": "3", "/app": "/", "/app/x": "x"}
	sys := t.TempDir()
	c := &Carrier{Source: img, Sysroot: sys, MaxFiles: 1}
	res := dest(t, c, "/etc", []string{"a", "b", "c"})
	if len(res.Added) != 1 || len(res.Why) != 1 || !strings.Contains(res.Why[0], "2 named files were not looked at") {
		t.Errorf("added %v why %q", res.Added, res.Why)
	}
	if res := dest(t, c, "/app", nil); len(res.Why) != 1 || !strings.Contains(res.Why[0], "not looked at") {
		t.Errorf("the next destination: %q", res.Why)
	}
}

// After a named file that does not fit, the ones that follow are not looked up.
func TestCarryNoLookupAfterOver(t *testing.T) {
	img := fakeImage{"/etc": "/", "/etc/a": "1", "/etc/b": "22", "/etc/c": "3"}
	sys := t.TempDir()
	res := dest(t, &Carrier{Source: img, Sysroot: sys, MaxBytes: 2}, "/etc", []string{"a", "b", "c"})
	if len(res.Added) != 1 || len(res.Why) != 2 || !strings.Contains(res.Why[1], "1 named files were not looked at") {
		t.Errorf("added %v why %q", res.Added, res.Why)
	}
}

func TestCarryArchiveLimits(t *testing.T) {
	img := fakeImage{"/app": "/", "/app/a": "1234", "/app/b": "5678"}
	for name, c := range map[string]*Carrier{"stream": {MaxStream: 6}, "entries": {MaxEntries: 2}} {
		c.Source, c.Sysroot = img, t.TempDir()
		res := dest(t, c, "/app", nil)
		if len(res.Why) != 1 || !strings.Contains(res.Why[0], "nothing of it is added") || len(tree(t, c.Sysroot)) != 0 {
			t.Errorf("%s: why %q, tree %q", name, res.Why, tree(t, c.Sysroot))
		}
	}
}

func TestSharedDirectories(t *testing.T) {
	for p, want := range map[string]bool{
		"/home": true, "/home/node": true, "/home/node/app": false, "/root": true, "/root/app": false,
		"/etc/ssl": true, "/etc/ssl/certs": true, "/etc/ssl/private/x": true, "/etc/nginx": false,
		"/opt/venv/lib/python3.12/site-packages": true, "/usr/lib/python3/dist-packages": true, "/opt/venv/lib/python3.12/site-packages/flask": false,
	} {
		if Shared(p) != want {
			t.Errorf("Shared(%q) = %v", p, !want)
		}
	}
}

// The limit of files is for files and links.
func TestCarryLinksCountForTheLimit(t *testing.T) {
	img := fakeImage{"/a": "/", "/a/f": "x", "/a/l1": "->f", "/a/l2": "->f", "/a/l3": "->f"}
	sys := t.TempDir()
	res := dest(t, &Carrier{Source: img, Sysroot: sys, MaxFiles: 2}, "/a", nil)
	if got := tree(t, sys); len(got) != 0 || len(res.Why) != 1 || !strings.Contains(res.Why[0], "limit") {
		t.Errorf("tree %q why %q", got, res.Why)
	}
}

// A link whose target is not carried is named; one that reaches a file, also through a slash at
// the end or a mount, is not.
func TestCarryDanglingLinks(t *testing.T) {
	img := fakeImage{"/a": "/", "/a/abs": "->/etc/x", "/a/l": "->abs", "/a/d": "/", "/a/d/f": "f", "/a/lazy": "->d/", "/a/m": "/", "/a/m/f": "m", "/a/tom": "->m/f", "/etc": "/", "/etc/x": "x"}
	sys := t.TempDir()
	res := dest(t, &Carrier{Source: img, Sysroot: sys, Mounted: func(p string) string {
		if p == "/a/m" || strings.HasPrefix(p, "/a/m/") {
			return "mounted"
		}
		return ""
	}}, "/a", nil)
	if got := tree(t, sys); !slices.Equal(got, []string{"a/d/f=f", "a/l->abs", "a/lazy->d/", "a/tom->m/f"}) {
		t.Errorf("tree %q", got)
	}
	why := strings.Join(res.Why, "; ")
	for _, w := range []string{`1 targets of links: the links are in the package and lead to nothing there (such as "/a/l")`, `not written as a plain path (such as "/a/abs")`, `entries under a mount of the service (such as "/a/m", "/a/m/f")`} {
		if !strings.Contains(why, w) {
			t.Errorf("why %q lacks %q", why, w)
		}
	}
}

// A link that leads to nothing in the image either is a note; one whose target another
// destination brings is neither.
func TestCarryJudge(t *testing.T) {
	img := fakeImage{"/a": "/", "/a/gone": "->nowhere", "/a/chain": "->gone", "/a/l": "->seen", "/a/seen": "->/b/x", "/b": "/", "/b/x": "x"}
	sys := t.TempDir()
	// the observation saw the absolute link, not its target
	if err := os.MkdirAll(filepath.Join(sys, "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/b/x", filepath.Join(sys, "a/seen")); err != nil {
		t.Fatal(err)
	}
	c := &Carrier{Source: img, Sysroot: sys}
	res, err := c.Dest(t.Context(), "/a", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Dest(t.Context(), "/b", nil); err != nil {
		t.Fatal(err)
	}
	if err := c.Judge(t.Context(), &res); err != nil {
		t.Fatal(err)
	}
	want := `2 links that lead to nothing in the built image either (such as "/a/chain", "/a/gone")`
	if len(res.Why) != 0 || len(res.Notes) != 1 || res.Notes[0] != want {
		t.Errorf("why %q notes %q", res.Why, res.Notes)
	}
}

// Only a few of the entries that are left out are named.
func TestCarryNamesAFew(t *testing.T) {
	img := fakeImage{"/a": "/", "/a/1": "->/x", "/a/2": "->/x", "/a/3": "->/x", "/a/4": "->/x"}
	res := dest(t, &Carrier{Source: img, Sysroot: t.TempDir()}, "/a", nil)
	if len(res.Why) != 1 || !strings.HasPrefix(res.Why[0], "4 links") || !strings.HasSuffix(res.Why[0], `(such as "/a/1", "/a/2", "/a/3")`) {
		t.Errorf("%q", res.Why)
	}
}

// Empty directories are listed, and none is made through a link of the sysroot.
func TestCarryEmptyDirectories(t *testing.T) {
	img := fakeImage{"/a": "/", "/a/logs": "/", "/a/lnk": "/", "/a/lnk/e": "/"}
	sys := t.TempDir()
	for _, d := range []string{"a", "elsewhere"} {
		if err := os.MkdirAll(filepath.Join(sys, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("../elsewhere", filepath.Join(sys, "a/lnk")); err != nil {
		t.Fatal(err)
	}
	res := dest(t, &Carrier{Source: img, Sysroot: sys}, "/a", nil)
	if !slices.Equal(res.Dirs, []string{"/a/logs"}) {
		t.Errorf("dirs %q", res.Dirs)
	}
	if _, err := os.Lstat(filepath.Join(sys, "elsewhere/e")); err == nil {
		t.Errorf("a directory is made through a link")
	}
}

// A hard link to a file that is in the package already takes its content from there.
func TestCarryHardLinkToPresent(t *testing.T) {
	img := fakeImage{"/a": "/", "/a/f": "image", "/a/h": "=>/a/f"}
	sys := t.TempDir()
	put(t, sys, "a/f", "observed")
	res := dest(t, &Carrier{Source: img, Sysroot: sys}, "/a", nil)
	if got := tree(t, sys); !slices.Equal(got, []string{"a/f=observed", "a/h=observed"}) || len(res.Why) != 0 {
		t.Errorf("tree %q why %q", got, res.Why)
	}
}

// A kernel path that is an entry of a directory is not carried. No directory that is carried whole
// holds one today, so copy is called on one that Dest would not copy.
func TestCarryKernelPathInside(t *testing.T) {
	img := fakeImage{"/etc": "/", "/etc/hosts": "h", "/etc/mine": "m"}
	sys := t.TempDir()
	res, err := (&Carrier{Source: img, Sysroot: sys}).copy(context.Background(), context.Background(), "/etc", tar.TypeDir)
	if err != nil {
		t.Fatal(err)
	}
	if got := tree(t, sys); !slices.Equal(got, []string{"etc/mine=m"}) || len(res.Why) != 1 {
		t.Errorf("tree %q why %q", got, res.Why)
	}
}

// lostStage removes the staging directory before the entry is written, so that this machine fails.
type lostStage struct {
	fakeImage
	sys string
}

func (s lostStage) Tar(ctx context.Context, p string, fn func(*tar.Header, io.Reader) (bool, error)) (bool, error) {
	return s.fakeImage.Tar(ctx, p, func(h *tar.Header, r io.Reader) (bool, error) {
		if h.Typeflag == tar.TypeReg {
			dirs, _ := filepath.Glob(filepath.Join(s.sys, ".carry-*"))
			for _, d := range dirs {
				os.RemoveAll(d)
			}
		}
		return fn(h, r)
	})
}

// A failure of this machine stops the run; it is not told as one of the image.
func TestCarryHostError(t *testing.T) {
	sys := t.TempDir()
	c := &Carrier{Source: lostStage{fakeImage{"/a": "/", "/a/f": "x"}, sys}, Sysroot: sys}
	res, err := c.Dest(context.Background(), "/a", nil)
	if err == nil || !strings.Contains(err.Error(), "writing the files") {
		t.Errorf("err %v, why %q", err, res.Why)
	}
}

// slowFirst hangs on one path until the time is over.
type slowFirst struct{ fakeImage }

func (s slowFirst) Tar(ctx context.Context, p string, fn func(*tar.Header, io.Reader) (bool, error)) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if p == "/etc/a" {
		<-ctx.Done()
		return false, ctx.Err()
	}
	return s.fakeImage.Tar(ctx, p, fn)
}

// Each named file of a directory of the system has its own time.
func TestCarryTimePerNamedFile(t *testing.T) {
	sys := t.TempDir()
	c := &Carrier{Source: slowFirst{fakeImage{"/etc": "/", "/etc/a": "a", "/etc/b": "b"}}, Sysroot: sys, DestTimeout: 200 * time.Millisecond}
	res := dest(t, c, "/etc", []string{"a", "b"})
	if got := tree(t, sys); !slices.Equal(got, []string{"etc/b=b"}) || len(res.Why) != 1 {
		t.Errorf("tree %q why %q", got, res.Why)
	}
}
