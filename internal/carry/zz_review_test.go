package carry

import (
	"archive/tar"
	"context"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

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

func TestReviewImageReadError(t *testing.T) {
	c := &Carrier{Source: brokenImage{}, Sysroot: t.TempDir()}
	res, err := c.Dest(context.Background(), "/app", nil)
	if err != nil {
		t.Fatalf("an error of the image stops the run: %v", err)
	}
	if len(res.Why) != 1 {
		t.Errorf("why %q", res.Why)
	}
}
