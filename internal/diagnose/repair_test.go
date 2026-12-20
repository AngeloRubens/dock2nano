package diagnose

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/AngeloRubens/dock2nano/internal/docker"
)

// imgEntry is one path of the fake image: a file, a link or a directory.
type imgEntry struct {
	data string
	link string
	dir  bool
}

// fakeImage implements Docker over a map of paths. It answers find the way find does for the
// calls the repair makes, and docker cp with a tar of the first entry.
type fakeImage struct {
	files map[string]imgEntry

	creates []docker.CreateOptions
	removed []string
	// copies is every path asked of docker cp, in order.
	copies []string
	// searchOut, when set, is what the search container prints, in place of the answer of find.
	searchOut *string
	searchErr error
	createErr error
}

func (f *fakeImage) Create(ctx context.Context, o docker.CreateOptions) (string, error) {
	if f.createErr != nil {
		return "", f.createErr
	}
	f.creates = append(f.creates, o)
	return fmt.Sprintf("c%d", len(f.creates)), nil
}

func (f *fakeImage) Start(ctx context.Context, id string) error { return f.searchErr }

func (f *fakeImage) Wait(ctx context.Context, id string) (int, error) { return 1, nil }

func (f *fakeImage) Logs(ctx context.Context, id string) ([]byte, error) {
	if f.searchOut != nil {
		return []byte(*f.searchOut), nil
	}
	o := f.creates[0]
	for _, c := range f.creates {
		if c.Entrypoint != nil {
			o = c
		}
	}
	name := o.Cmd[len(o.Cmd)-1]
	var b strings.Builder
	// find says so on stderr, which the logs hold too
	b.WriteString("find: '/lib': No such file or directory\n")
	var names []string
	for p := range f.files {
		names = append(names, p)
	}
	sort.Strings(names)
	for _, p := range names {
		if path.Base(p) != name {
			continue
		}
		under := false
		for _, d := range searchDirs {
			if strings.HasPrefix(p, d+"/") {
				under = true
			}
		}
		if under && !f.files[p].dir {
			b.WriteString(p + "\n")
		}
	}
	return []byte(b.String()), nil
}

func (f *fakeImage) Remove(ctx context.Context, id string, force bool) error {
	f.removed = append(f.removed, id)
	return nil
}

func (f *fakeImage) CopyTar(ctx context.Context, id, p string, w io.Writer) error {
	f.copies = append(f.copies, p)
	e, ok := f.files[p]
	if !ok {
		return errors.New("docker cp: Error response from daemon: Could not find the file " + p + " in container " + id)
	}
	tw := tar.NewWriter(w)
	h := &tar.Header{Name: path.Base(p), Mode: 0755}
	switch {
	case e.link != "":
		h.Typeflag = tar.TypeSymlink
		h.Linkname = e.link
	case e.dir:
		h.Typeflag = tar.TypeDir
		h.Name += "/"
	default:
		h.Typeflag = tar.TypeReg
		h.Size = int64(len(e.data))
	}
	if err := tw.WriteHeader(h); err != nil {
		return err
	}
	if h.Typeflag == tar.TypeReg {
		if _, err := io.Copy(tw, strings.NewReader(e.data)); err != nil {
			return err
		}
	}
	return tw.Close()
}

// newPackage makes a package folder with an empty sysroot.
func newPackage(t *testing.T) (pkg, sysroot string) {
	t.Helper()
	pkg = t.TempDir()
	sysroot = filepath.Join(pkg, "sysroot")
	if err := os.Mkdir(sysroot, 0755); err != nil {
		t.Fatal(err)
	}
	return pkg, sysroot
}

func missing(p string) Finding {
	return Finding{Kind: KindMissingFile, Path: p, Repairable: true}
}

func readSys(t *testing.T, sysroot, p string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(sysroot, filepath.FromSlash(p)))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestRepairMissingFile(t *testing.T) {
	pkg, sys := newPackage(t)
	img := &fakeImage{files: map[string]imgEntry{"/opt/keycloak/lib/lib/main/a.jar": {data: "jar bytes"}}}
	res := Repair(context.Background(), img, "kc:1", pkg, []Finding{missing("/opt/keycloak/lib/lib/main/a.jar")})
	if len(res) != 1 || !res[0].Repaired {
		t.Fatalf("%+v", res)
	}
	if got := readSys(t, sys, "/opt/keycloak/lib/lib/main/a.jar"); got != "jar bytes" {
		t.Errorf("content %q", got)
	}
	fi, err := os.Stat(filepath.Join(sys, "opt/keycloak/lib/lib/main/a.jar"))
	if err != nil || fi.Mode().Perm()&0600 != 0600 {
		t.Errorf("mode %v %v", fi, err)
	}
	if len(img.creates) != 1 || img.creates[0].Image != "kc:1" {
		t.Errorf("creates %+v", img.creates)
	}
	if !strings.Contains(res[0].Detail, "copied /opt/keycloak/lib/lib/main/a.jar") {
		t.Errorf("detail %q", res[0].Detail)
	}
	entries, _ := os.ReadDir(filepath.Join(sys, "opt/keycloak/lib/lib/main"))
	if len(entries) != 1 {
		t.Errorf("a file other than the copy was left: %v", entries)
	}
}

func TestRepairRemovesItsContainers(t *testing.T) {
	pkg, _ := newPackage(t)
	img := &fakeImage{files: map[string]imgEntry{"/opt/x": {data: "x"}, "/usr/lib/libjli.so": {data: "so"}}}
	f := Finding{Kind: KindSharedLib, Path: "libjli.so", Repairable: true}
	res := Repair(context.Background(), img, "i", pkg, []Finding{missing("/opt/x"), f})
	if len(res) != 2 || !res[0].Repaired || !res[1].Repaired {
		t.Fatalf("%+v", res)
	}
	if len(img.creates) != 2 || len(img.removed) != 2 {
		t.Errorf("created %d containers, removed %d", len(img.creates), len(img.removed))
	}
}

func TestRepairJDKLibFromTheConsole(t *testing.T) {
	pkg, sys := newPackage(t)
	found := Analyze(fixture(t, "jdklib_halo.txt"))
	img := &fakeImage{files: map[string]imgEntry{"/opt/java/openjdk/lib/libextnet.so": {data: "ELF"}}}
	res := Repair(context.Background(), img, "halo", pkg, found)
	if len(res) != 1 || !res[0].Repaired {
		t.Fatalf("%+v", res)
	}
	if readSys(t, sys, "/opt/java/openjdk/lib/libextnet.so") != "ELF" {
		t.Error("the library is not in the package")
	}
}

func TestRepairSharedLibSearchesTheImage(t *testing.T) {
	pkg, sys := newPackage(t)
	found := Analyze(fixture(t, "sharedlib_payara.txt"))
	img := &fakeImage{files: map[string]imgEntry{}}
	img.files["/usr/lib/jvm/zulu21-ca-amd64/lib/libjli.so"] = imgEntry{data: "so"}
	img.files["/usr/lib/jvm/zulu21-ca-amd64/lib/libjli.a"] = imgEntry{data: "decoy"}
	img.files["/srv/libjli.so"] = imgEntry{data: "outside the searched directories"}
	res := Repair(context.Background(), img, "payara", pkg, found)
	if len(res) != 1 || !res[0].Repaired {
		t.Fatalf("%+v", res)
	}
	if readSys(t, sys, "/usr/lib/jvm/zulu21-ca-amd64/lib/libjli.so") != "so" {
		t.Error("the library is not at its own path")
	}
	if _, err := os.Stat(filepath.Join(sys, "srv")); err == nil {
		t.Error("a library outside /lib /usr/lib /opt was copied")
	}
	// the search is bounded: the directories and the depth are in the command
	var find docker.CreateOptions
	for _, c := range img.creates {
		if c.Entrypoint != nil {
			find = c
		}
	}
	cmd := strings.Join(find.Cmd, " ")
	if (*find.Entrypoint)[0] != "find" || !strings.HasPrefix(cmd, "/lib /usr/lib /opt -maxdepth 8 ") || !strings.HasSuffix(cmd, "-name libjli.so") {
		t.Errorf("the search is %v %s", *find.Entrypoint, cmd)
	}
}

func TestRepairSharedLibCopiesEachMatch(t *testing.T) {
	pkg, sys := newPackage(t)
	img := &fakeImage{files: map[string]imgEntry{}}
	img.files["/usr/lib/a/libz.so"] = imgEntry{data: "a"}
	img.files["/opt/b/libz.so"] = imgEntry{data: "b"}
	res := Repair(context.Background(), img, "i", pkg, []Finding{{Kind: KindSharedLib, Path: "libz.so", Repairable: true}})
	if len(res) != 1 || !res[0].Repaired {
		t.Fatalf("%+v", res)
	}
	if readSys(t, sys, "/usr/lib/a/libz.so") != "a" || readSys(t, sys, "/opt/b/libz.so") != "b" {
		t.Error("a match was not copied")
	}
}

func TestRepairSharedLibAlreadyInThePackage(t *testing.T) {
	pkg, sys := newPackage(t)
	img := &fakeImage{files: map[string]imgEntry{}}
	img.files["/usr/lib/a/libz.so"] = imgEntry{data: "a"}
	img.files["/opt/b/libz.so"] = imgEntry{data: "b"}
	f := Finding{Kind: KindSharedLib, Path: "libz.so", Repairable: true}
	// one match is in the package already: the other is written, so it is a repair
	if err := os.MkdirAll(filepath.Join(sys, "usr/lib/a"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sys, "usr/lib/a/libz.so"), []byte("a"), 0644); err != nil {
		t.Fatal(err)
	}
	res := Repair(context.Background(), img, "i", pkg, []Finding{f})
	if len(res) != 1 || !res[0].Repaired || res[0].Present || !strings.Contains(res[0].Detail, "copied /opt/b/libz.so; already in the package: /usr/lib/a/libz.so") {
		t.Fatalf("%+v", res)
	}
	// every match is there now: nothing is written, nothing is repaired
	res = Repair(context.Background(), img, "i", pkg, []Finding{f})
	if len(res) != 1 || res[0].Repaired || !res[0].Present || strings.Contains(res[0].Detail, "copied") || !strings.Contains(res[0].Detail, "already in the package: ") {
		t.Fatalf("%+v", res)
	}
}

func TestRepairSharedLibNotFoundOrTooMany(t *testing.T) {
	pkg, sys := newPackage(t)
	img := &fakeImage{files: map[string]imgEntry{"/usr/lib/other.so": {data: "x"}}}
	res := Repair(context.Background(), img, "i", pkg, []Finding{{Kind: KindSharedLib, Path: "libgone.so", Repairable: true}})
	if len(res) != 1 || res[0].Repaired || !strings.Contains(res[0].Detail, "not repaired: libgone.so was not found") {
		t.Fatalf("%+v", res)
	}
	files := map[string]imgEntry{}
	for i := 0; i <= maxMatches; i++ {
		files[fmt.Sprintf("/usr/lib/d%d/libz.so", i)] = imgEntry{data: "x"}
	}
	img = &fakeImage{files: files}
	res = Repair(context.Background(), img, "i", pkg, []Finding{{Kind: KindSharedLib, Path: "libz.so", Repairable: true}})
	if len(res) != 1 || res[0].Repaired || !strings.Contains(res[0].Detail, "more than the 8") {
		t.Fatalf("%+v", res)
	}
	if len(img.copies) != 0 {
		t.Errorf("copied %v", img.copies)
	}
	if _, err := os.Stat(filepath.Join(sys, "usr")); err == nil {
		t.Error("something was written")
	}
}

func TestRepairSharedLibNameIsChecked(t *testing.T) {
	pkg, _ := newPackage(t)
	for _, name := range []string{"-delete", "a b", "../libz.so", "lib*.so", ""} {
		img := &fakeImage{files: map[string]imgEntry{}}
		res := Repair(context.Background(), img, "i", pkg, []Finding{{Kind: KindSharedLib, Path: name, Repairable: true}})
		if len(res) != 1 || res[0].Repaired || !strings.Contains(res[0].Detail, "not a library name") {
			t.Errorf("%q: %+v", name, res)
		}
		if len(img.creates) != 0 {
			t.Errorf("%q: a container was made", name)
		}
	}
}

func TestRepairSearchFailure(t *testing.T) {
	pkg, _ := newPackage(t)
	img := &fakeImage{searchErr: errors.New("the image has no find")}
	res := Repair(context.Background(), img, "i", pkg, []Finding{{Kind: KindSharedLib, Path: "libz.so", Repairable: true}})
	if len(res) != 1 || res[0].Repaired || !strings.Contains(res[0].Detail, "the image has no find") {
		t.Fatalf("%+v", res)
	}
	if len(img.removed) != 1 {
		t.Errorf("the search container was not removed: %v", img.removed)
	}
	// the output of the search holds lines that are not paths of the library: they are not used
	out := "find: warning\n/usr/lib/other.so\n/etc/libz.so\n"
	img = &fakeImage{searchOut: &out, files: map[string]imgEntry{"/etc/libz.so": {data: "x"}}}
	res = Repair(context.Background(), img, "i", pkg, []Finding{{Kind: KindSharedLib, Path: "libz.so", Repairable: true}})
	if len(res) != 1 || res[0].Repaired {
		t.Fatalf("%+v", res)
	}
}

func TestRepairCreateFailure(t *testing.T) {
	pkg, _ := newPackage(t)
	img := &fakeImage{createErr: errors.New("no such image")}
	res := Repair(context.Background(), img, "nope", pkg, []Finding{missing("/opt/x")})
	if len(res) != 1 || res[0].Repaired || !strings.Contains(res[0].Detail, "no such image") {
		t.Fatalf("%+v", res)
	}
}

func TestRepairRefusesWhatMustNotBeWritten(t *testing.T) {
	pkg, sys := newPackage(t)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(sys, "lib")); err != nil {
		t.Skip("no symbolic links here: " + err.Error())
	}
	img := &fakeImage{files: map[string]imgEntry{}}
	for _, p := range []string{
		"/opt/../etc/x", "/../../outside.txt", "/proc/self/environ", "/proc", "/sys/kernel/x", "/dev/null",
		"/etc/hosts", "/etc/hostname", "/etc/resolv.conf", "opt/x", "x", "", "/", "/lib/libx.so",
	} {
		img.files[p] = imgEntry{data: "secret"}
	}
	for _, c := range []struct{ name, path string }{
		{"dotdot-inside", "/opt/../etc/x"},
		{"dotdot-escape", "/../../outside.txt"},
		{"proc", "/proc/self/environ"},
		{"proc-itself", "/proc"},
		{"sys", "/sys/kernel/x"},
		{"dev", "/dev/null"},
		{"hosts", "/etc/hosts"},
		{"hostname", "/etc/hostname"},
		{"resolv", "/etc/resolv.conf"},
		{"relative", "opt/x"},
		{"bare", "x"},
		{"empty", ""},
		{"root", "/"},
		{"link-escape", "/lib/libx.so"},
	} {
		t.Run(c.name, func(t *testing.T) {
			before := len(img.copies)
			res := Repair(context.Background(), img, "i", pkg, []Finding{missing(c.path)})
			if len(res) != 1 || res[0].Repaired || !strings.HasPrefix(res[0].Detail, "not repaired: ") {
				t.Fatalf("%+v", res)
			}
			if len(img.copies) != before {
				t.Errorf("docker cp was asked for it: %v", img.copies[before:])
			}
		})
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Errorf("a file went out of the package through a link: %v", entries)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(pkg), "outside.txt")); err == nil {
		t.Error("a file went out of the package through ..")
	}
	var written []string
	filepath.Walk(sys, func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() && p != filepath.Join(sys, "lib") {
			written = append(written, p)
		}
		return nil
	})
	if len(written) != 0 {
		t.Errorf("written in the sysroot: %v", written)
	}
}

func TestRepairIsIdempotent(t *testing.T) {
	pkg, sys := newPackage(t)
	img := &fakeImage{files: map[string]imgEntry{"/opt/x/a": {data: "v1"}}}
	f := missing("/opt/x/a")
	first := Repair(context.Background(), img, "i", pkg, []Finding{f})
	if len(first) != 1 || !first[0].Repaired || len(img.copies) != 1 {
		t.Fatalf("%+v %v", first, img.copies)
	}
	// the image changed: a file that is in the package already is left as it is
	img.files["/opt/x/a"] = imgEntry{data: "v2"}
	second := Repair(context.Background(), img, "i", pkg, []Finding{f})
	// nothing is written the second time, so the finding is not counted as repaired
	if len(second) != 1 || second[0].Repaired || !second[0].Present || !strings.Contains(second[0].Detail, "already in the package") || strings.Contains(second[0].Detail, "copied") {
		t.Fatalf("%+v", second)
	}
	if len(img.copies) != 1 {
		t.Errorf("docker cp was asked again: %v", img.copies)
	}
	if readSys(t, sys, "/opt/x/a") != "v1" {
		t.Error("the file of the package was replaced")
	}
}

func TestRepairFileNotInTheImage(t *testing.T) {
	pkg, sys := newPackage(t)
	img := &fakeImage{files: map[string]imgEntry{}}
	res := Repair(context.Background(), img, "i", pkg, []Finding{missing("/opt/gone/a.jar")})
	if len(res) != 1 || res[0].Repaired {
		t.Fatalf("%+v", res)
	}
	if !strings.HasPrefix(res[0].Detail, "not repaired: /opt/gone/a.jar: ") || !strings.Contains(res[0].Detail, "Could not find the file") {
		t.Errorf("detail %q", res[0].Detail)
	}
	if _, err := os.Stat(filepath.Join(sys, "opt/gone/a.jar")); err == nil {
		t.Error("a file was made")
	}
	if entries, _ := os.ReadDir(filepath.Join(sys, "opt/gone")); len(entries) != 0 {
		t.Errorf("a temporary file was left: %v", entries)
	}
}

func TestRepairFollowsALinkOfTheImage(t *testing.T) {
	pkg, sys := newPackage(t)
	img := &fakeImage{files: map[string]imgEntry{}}
	img.files["/usr/lib/libz.so"] = imgEntry{link: "libz.so.1"}
	img.files["/usr/lib/libz.so.1"] = imgEntry{data: "real"}
	res := Repair(context.Background(), img, "i", pkg, []Finding{missing("/usr/lib/libz.so")})
	if len(res) != 1 || !res[0].Repaired {
		t.Fatalf("%+v", res)
	}
	fi, err := os.Lstat(filepath.Join(sys, "usr/lib/libz.so"))
	if err != nil || !fi.Mode().IsRegular() || readSys(t, sys, "/usr/lib/libz.so") != "real" {
		t.Errorf("the file is not a copy of what the link leads to: %v %v", fi, err)
	}
	// a link that never ends
	img = &fakeImage{files: map[string]imgEntry{"/opt/a": {link: "b"}, "/opt/b": {link: "a"}}}
	res = Repair(context.Background(), img, "i", pkg, []Finding{missing("/opt/a")})
	if len(res) != 1 || res[0].Repaired || !strings.Contains(res[0].Detail, "too many links") {
		t.Fatalf("%+v", res)
	}
}

func TestRepairDirectoryOfTheImage(t *testing.T) {
	pkg, _ := newPackage(t)
	img := &fakeImage{files: map[string]imgEntry{"/opt/d": {dir: true}}}
	res := Repair(context.Background(), img, "i", pkg, []Finding{missing("/opt/d")})
	if len(res) != 1 || res[0].Repaired || !strings.Contains(res[0].Detail, "directory") {
		t.Fatalf("%+v", res)
	}
}

func TestRepairNeedsASysroot(t *testing.T) {
	img := &fakeImage{files: map[string]imgEntry{"/opt/x": {data: "x"}}}
	res := Repair(context.Background(), img, "i", t.TempDir(), []Finding{missing("/opt/x")})
	if len(res) != 1 || res[0].Repaired || !strings.Contains(res[0].Detail, "no sysroot directory") {
		t.Fatalf("%+v", res)
	}
	if len(img.creates) != 0 {
		t.Error("docker was used")
	}
}

func TestRepairSkipsWhatIsNotRepairable(t *testing.T) {
	pkg, _ := newPackage(t)
	img := &fakeImage{files: map[string]imgEntry{}}
	findings := Analyze(fixture(t, "kernelcrash_wildfly.txt"))
	if res := Repair(context.Background(), img, "i", pkg, findings); len(res) != 0 {
		t.Errorf("%+v", res)
	}
	if len(img.creates) != 0 {
		t.Error("docker was used")
	}
}

func TestRepairBigFileIsRefused(t *testing.T) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	tw.WriteHeader(&tar.Header{Name: "big", Mode: 0644, Size: maxFile + 1, Typeflag: tar.TypeReg})
	// the header says more than the limit; no data follows and the writer is not closed
	pkg, sys := newPackage(t)
	d := &headerOnly{raw: buf.Bytes()}
	res := Repair(context.Background(), d, "i", pkg, []Finding{missing("/opt/big")})
	if len(res) != 1 || res[0].Repaired || !strings.Contains(res[0].Detail, "larger than") {
		t.Fatalf("%+v", res)
	}
	if _, err := os.Stat(filepath.Join(sys, "opt/big")); err == nil {
		t.Error("a file was made")
	}
}

// headerOnly answers every docker cp with the bytes it holds.
type headerOnly struct {
	fakeImage
	raw []byte
}

func (h *headerOnly) CopyTar(ctx context.Context, id, p string, w io.Writer) error {
	_, err := w.Write(h.raw)
	return err
}

func TestRepairConfigMissing(t *testing.T) {
	found := Analyze(fixture(t, "configmissing_glance.txt"))
	if len(found) != 1 || found[0].Kind != KindConfigMissing {
		t.Fatalf("%+v", found)
	}
	// the image has the file: it is copied
	pkg, sys := newPackage(t)
	img := &fakeImage{files: map[string]imgEntry{"/app/config/glance.yml": {data: "pages: []"}}}
	res := Repair(context.Background(), img, "glance:1", pkg, found)
	if len(res) != 1 || !res[0].Repaired {
		t.Fatalf("%+v", res)
	}
	if got := readSys(t, sys, "/app/config/glance.yml"); got != "pages: []" {
		t.Errorf("content %q", got)
	}
	// the image does not have it (a bind mount of the compose file): nothing is copied and the
	// finding stays
	pkg, sys = newPackage(t)
	res = Repair(context.Background(), &fakeImage{files: map[string]imgEntry{}}, "glance:1", pkg, found)
	if len(res) != 1 || res[0].Repaired || !strings.Contains(res[0].Detail, "not repaired") {
		t.Fatalf("%+v", res)
	}
	if _, err := os.Stat(filepath.Join(sys, "app/config/glance.yml")); err == nil {
		t.Error("a file was written")
	}
}

// A temporary file that a killed run left in the directory of the destination would ship in the
// next image: the next write removes it when it is older than staleTempAge. A younger one (it may
// be the file of a repair that runs now), a directory, a link and a file of another name are left
// alone.
func TestRepairRemovesStaleTemporaryFiles(t *testing.T) {
	// the clock is an hour ahead, so the link, whose own time is the real now, counts as old too
	now := time.Now().Add(time.Hour)
	old := tempClock
	tempClock = func() time.Time { return now }
	t.Cleanup(func() { tempClock = old })
	pkg, sys := newPackage(t)
	dir := filepath.Join(sys, "opt/x")
	if err := os.MkdirAll(filepath.Join(dir, ".diagnose-9"), 0755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("keep"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, ".diagnose-55")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{".diagnose-123456", ".diagnose-777", ".diagnose-abc", ".diagnosed-1", "a.diagnose-1"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("old"), 0644); err != nil {
			t.Fatal(err)
		}
		age := time.Hour
		if name == ".diagnose-777" {
			age = staleTempAge / 2
		}
		if err := os.Chtimes(filepath.Join(dir, name), now.Add(-age), now.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	img := &fakeImage{files: map[string]imgEntry{"/opt/x/a": {data: "v1"}}}
	res := Repair(context.Background(), img, "i", pkg, []Finding{missing("/opt/x/a")})
	if len(res) != 1 || !res[0].Repaired {
		t.Fatalf("%+v", res)
	}
	if _, err := os.Lstat(filepath.Join(dir, ".diagnose-123456")); err == nil {
		t.Error("the stale temporary file is still there")
	}
	for _, name := range []string{".diagnose-777", ".diagnose-abc", ".diagnosed-1", "a.diagnose-1", ".diagnose-9", ".diagnose-55"} {
		if _, err := os.Lstat(filepath.Join(dir, name)); err != nil {
			t.Errorf("%s was removed: %v", name, err)
		}
	}
	if b, err := os.ReadFile(outside); err != nil || string(b) != "keep" {
		t.Errorf("the target of the link changed: %q %v", b, err)
	}
}

// A temporary file that is exactly staleTempAge old is stale (only a younger one is left alone).
func TestRepairRemovesATemporaryFileOfExactlyTheStaleAge(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	old := tempClock
	tempClock = func() time.Time { return now }
	t.Cleanup(func() { tempClock = old })
	pkg, sys := newPackage(t)
	dir := filepath.Join(sys, "opt/x")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(dir, ".diagnose-4242")
	if err := os.WriteFile(tmp, []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	at := now.Add(-staleTempAge)
	if err := os.Chtimes(tmp, at, at); err != nil {
		t.Fatal(err)
	}
	img := &fakeImage{files: map[string]imgEntry{"/opt/x/a": {data: "v1"}}}
	res := Repair(context.Background(), img, "i", pkg, []Finding{missing("/opt/x/a")})
	if len(res) != 1 || !res[0].Repaired {
		t.Fatalf("%+v", res)
	}
	if _, err := os.Lstat(tmp); err == nil {
		t.Error("a temporary file of exactly the stale age is still there")
	}
}

// Two findings that name the same file are written once and both are repaired: the second is not
// reported as already in the package, which would say that the cause is elsewhere.
func TestRepairTwoFindingsOfTheSameFileWriteItOnce(t *testing.T) {
	cfg := Finding{Kind: KindConfigMissing, Path: "/opt/x/a", Repairable: true}
	pkg, sys := newPackage(t)
	img := &fakeImage{files: map[string]imgEntry{"/opt/x/a": {data: "v1"}}}
	res := Repair(context.Background(), img, "i", pkg, []Finding{missing("/opt/x/a"), cfg})
	if len(res) != 2 || !res[0].Repaired || !res[1].Repaired || res[1].Present {
		t.Fatalf("%+v", res)
	}
	if len(img.copies) != 1 {
		t.Errorf("the file was fetched %d times: %q", len(img.copies), img.copies)
	}
	if b, err := os.ReadFile(filepath.Join(sys, "opt/x/a")); err != nil || string(b) != "v1" {
		t.Errorf("%q %v", b, err)
	}
	// a library found at the path that a missingfile names
	pkg, _ = newPackage(t)
	img = &fakeImage{files: map[string]imgEntry{"/usr/lib/libz.so": {data: "z"}}}
	lib := Finding{Kind: KindSharedLib, Path: "libz.so", Repairable: true}
	res = Repair(context.Background(), img, "i", pkg, []Finding{lib, missing("/usr/lib/libz.so")})
	if len(res) != 2 || !res[0].Repaired || !res[1].Repaired || res[1].Present {
		t.Fatalf("library and file: %+v", res)
	}
}
