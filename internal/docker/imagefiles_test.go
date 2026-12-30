package docker

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
)

type tarFile struct {
	name string
	typ  byte
	body string
}

func makeTar(t *testing.T, files ...tarFile) string {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, f := range files {
		h := &tar.Header{Name: f.name, Typeflag: f.typ, Mode: 0o644, Size: int64(len(f.body))}
		if f.typ == tar.TypeDir {
			h.Mode, h.Size = 0o755, 0
		}
		if f.typ == tar.TypeSymlink {
			h.Linkname, h.Size = "elsewhere", 0
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Size > 0 {
			tw.Write([]byte(f.body))
		}
	}
	tw.Close()
	return buf.String()
}

func openFake(t *testing.T, replies ...reply) (*ImageFiles, *fake) {
	t.Helper()
	all := append([]reply{{stdout: "cid1\n"}}, replies...)
	c, f := newFake(all...)
	img, err := c.OpenImage(context.Background(), "app:1")
	if err != nil {
		t.Fatal(err)
	}
	return img, f
}

func TestImageFilesReadFile(t *testing.T) {
	img, f := openFake(t, reply{stdout: makeTar(t, tarFile{"alpine-release", tar.TypeReg, "3.19.1\n"})})
	data, found, err := img.ReadFile(context.Background(), "/etc/alpine-release", 100)
	if err != nil || !found || string(data) != "3.19.1\n" {
		t.Fatalf("data %q found %v err %v", data, found, err)
	}
	if !reflect.DeepEqual(f.calls[1], []string{"cp", "cid1:/etc/alpine-release", "-"}) {
		t.Errorf("calls %v", f.calls)
	}
	// the size is capped
	img, _ = openFake(t, reply{stdout: makeTar(t, tarFile{"passwd", tar.TypeReg, "0123456789"})})
	data, _, _ = img.ReadFile(context.Background(), "/etc/passwd", 4)
	if string(data) != "0123" {
		t.Errorf("data %q, want the first 4 bytes", data)
	}
}

func TestImageFilesNotFound(t *testing.T) {
	img, _ := openFake(t, reply{stderr: "Error response from daemon: Could not find the file /x in container cid1", err: &ExitError{Code: 1, Stderr: "Could not find the file /x in container cid1"}})
	data, found, err := img.ReadFile(context.Background(), "/x", 10)
	if err != nil || found || data != nil {
		t.Fatalf("data %q found %v err %v", data, found, err)
	}
	img, _ = openFake(t, reply{stderr: "Error: No such container:path: cid1:/y", err: &ExitError{Code: 1, Stderr: "Error: No such container:path: cid1:/y"}})
	found, err = img.Walk(context.Background(), "/y", func(FileEntry) error { return nil })
	if err != nil || found {
		t.Fatalf("found %v err %v", found, err)
	}
	// another failure is an error
	img, _ = openFake(t, reply{stderr: "Cannot connect to the Docker daemon", err: &ExitError{Code: 1, Stderr: "Cannot connect to the Docker daemon"}})
	_, err = img.Walk(context.Background(), "/y", func(FileEntry) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "Cannot connect") {
		t.Fatalf("err = %v", err)
	}
}

func TestImageFilesWalk(t *testing.T) {
	elf := "\x7fELF" + strings.Repeat("A", 100)
	img, _ := openFake(t, reply{stdout: makeTar(t,
		tarFile{"app/", tar.TypeDir, ""},
		tarFile{"app/run.jar", tar.TypeReg, "PK\x03\x04zip"},
		tarFile{"app/bin/tool", tar.TypeReg, elf},
		tarFile{"app/lib", tar.TypeSymlink, ""},
		tarFile{"app/tiny", tar.TypeReg, "ab"},
	)})
	var got []FileEntry
	found, err := img.Walk(context.Background(), "/opt/app", func(e FileEntry) error { got = append(got, e); return nil })
	if err != nil || !found {
		t.Fatalf("found %v err %v", found, err)
	}
	want := []FileEntry{
		{Name: "/opt/app", Dir: true},
		{Name: "/opt/app/run.jar", Regular: true},
		{Name: "/opt/app/bin/tool", Regular: true, Head: []byte(elf)},
		{Name: "/opt/app/lib", Link: "elsewhere"},
		{Name: "/opt/app/tiny", Regular: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestImageFilesWalkStopsOnError(t *testing.T) {
	img, _ := openFake(t, reply{stdout: makeTar(t, tarFile{"a/", tar.TypeDir, ""}, tarFile{"a/b", tar.TypeReg, "x"})})
	boom := errors.New("boom")
	n := 0
	_, err := img.Walk(context.Background(), "/a", func(FileEntry) error { n++; return boom })
	if !errors.Is(err, boom) || n != 1 {
		t.Fatalf("err %v after %d entries", err, n)
	}
}

func TestImageFilesClose(t *testing.T) {
	img, f := openFake(t)
	if err := img.Close(); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(f.calls[1], []string{"rm", "--force", "--volumes", "cid1"}) {
		t.Errorf("calls %v", f.calls)
	}
}

// An error of fn is returned as it is, also when its text reads as docker's "not found".
func TestImageFilesTarFnError(t *testing.T) {
	img, _ := openFake(t, reply{stdout: makeTar(t, tarFile{"a", tar.TypeReg, "x"})})
	boom := errors.New("open /tmp/x: no such file or directory")
	found, err := img.Tar(context.Background(), "/a", func(*tar.Header, io.Reader) (bool, error) { return false, boom })
	if !errors.Is(err, boom) || !found {
		t.Fatalf("found %v err %v", found, err)
	}
}
