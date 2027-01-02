package hub

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// downloads counts the tarballs that the fake hub has sent.
func (f *fakeHub) downloads() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, p := range f.paths {
		if strings.HasPrefix(p, "/blob/") {
			n++
		}
	}
	return n
}

// keeping is a client of the fake hub that keeps what it downloads in dir.
func (f *fakeHub) keeping(t *testing.T, dir string) *Client {
	t.Helper()
	c := f.client(t)
	c.CacheDir = dir
	return c
}

func keptFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(dir, "tarballs"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestTarballIsKeptAndNotDownloadedAgain(t *testing.T) {
	f := newFakeHub(t)
	p := f.add(pkg("eyberg", "nginx", "1.28.3", "x86_64"), nginxTarball(t))
	dir := t.TempDir()
	if _, err := f.keeping(t, dir).FetchRecipe(context.Background(), p, nil); err != nil {
		t.Fatal(err)
	}
	if got := keptFiles(t, dir); len(got) != 1 || got[0] != p.SHA256+".tar.gz" {
		t.Fatalf("kept: %v", got)
	}
	// another run, and the hub is down: both kinds of fetch use the kept file
	f.status = 502
	c := f.keeping(t, dir)
	upper := p
	upper.SHA256 = strings.ToUpper(p.SHA256)
	if _, err := c.FetchRecipe(context.Background(), upper, nil); err != nil {
		t.Errorf("recipe from the kept file: %v", err)
	}
	dest := t.TempDir()
	if _, err := c.FetchWhole(context.Background(), p, dest); err != nil {
		t.Errorf("whole package from the kept file: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "etc", "nginx", "nginx.conf")); err != nil {
		t.Errorf("the files were not written: %v", err)
	}
	if n := f.downloads(); n != 1 {
		t.Errorf("%d downloads", n)
	}
}

func TestKeptTarballThatIsCorruptIsDownloadedAgain(t *testing.T) {
	f := newFakeHub(t)
	tgz := nginxTarball(t)
	p := f.add(pkg("eyberg", "nginx", "1.28.3", "x86_64"), tgz)
	dir := t.TempDir()
	name := filepath.Join(dir, "tarballs", p.SHA256+".tar.gz")
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, tgz[:len(tgz)/2], 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := f.keeping(t, dir).FetchRecipe(context.Background(), p, nil); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(name); err != nil || sumOf(data) != p.SHA256 {
		t.Errorf("the kept file was not replaced: %v", err)
	}
	if n := f.downloads(); n != 1 {
		t.Errorf("%d downloads", n)
	}
}

func TestOnlyACheckedTarballIsKept(t *testing.T) {
	f := newFakeHub(t)
	good := f.add(pkg("eyberg", "nginx", "1.28.3", "x86_64"), nginxTarball(t))
	liar := f.add(pkg("eyberg", "liar", "1.0", "x86_64"), nginxTarball(t))
	liar.SHA256 = sumOf([]byte("something else"))
	dir := t.TempDir()
	c := f.keeping(t, dir)
	if _, err := c.FetchRecipe(context.Background(), liar, nil); err == nil {
		t.Error("a tarball with another digest was read")
	}
	if got := keptFiles(t, dir); len(got) != 0 {
		t.Errorf("kept after a wrong digest: %v", got)
	}
	if _, err := c.FetchRecipe(context.Background(), good, nil); err != nil {
		t.Fatal(err)
	}
	if got := keptFiles(t, dir); len(got) != 1 {
		t.Errorf("kept: %v", got)
	}
	// a cache folder that cannot be made does not stop the fetch
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := f.keeping(t, file).FetchRecipe(context.Background(), good, nil); err != nil {
		t.Errorf("with a cache folder that cannot be written: %v", err)
	}
}
