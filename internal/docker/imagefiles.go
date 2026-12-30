package docker

import (
	"archive/tar"
	"context"
	"errors"
	"io"
	"path"
	"strings"
	"time"
)

// FileEntry is one entry of a tar stream that docker cp wrote.
type FileEntry struct {
	// Name is the absolute path of the entry in the image.
	Name string
	// Dir and Regular say what the entry is; a link is neither.
	Dir, Regular bool
	// Head is the start of a regular file that begins with the ELF magic, up
	// to headSize bytes; nil for any other entry.
	Head []byte
	// Link is the target of a symbolic link, as the image stores it ("" for any other entry).
	Link string
}

// elfHeadSize is how much of an ELF file Walk keeps.
const elfHeadSize = 64 << 10

// ImageFiles reads the files of an image through a container that is created
// and never started.
type ImageFiles struct {
	c  *Client
	id string
}

// OpenImage creates a container of the image, only to read its files with
// docker cp. Close removes it.
func (c *Client) OpenImage(ctx context.Context, image string) (*ImageFiles, error) {
	id, err := c.Create(ctx, CreateOptions{Image: image})
	if err != nil {
		return nil, err
	}
	return &ImageFiles{c: c, id: id}, nil
}

// ID is the ID of the helper container, for the message of a Close that failed.
func (f *ImageFiles) ID() string { return f.id }

// Close removes the container. It does not depend on the context of the run,
// so that an interrupted run leaves nothing behind.
func (f *ImageFiles) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return f.c.Remove(ctx, f.id, true)
}

// notFound reports whether docker cp said that the path is not in the image.
func notFound(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "could not find the file") || strings.Contains(s, "no such container:path") || strings.Contains(s, "no such file")
}

// errStop ends a walk early; it is not a failure.
var errStop = errors.New("walk stopped")

// tarWalk copies p out of the image and calls fn for each entry. found is
// false when the path is not in the image. An error of fn stops the copy and
// is returned.
func (f *ImageFiles) tarWalk(ctx context.Context, p string, fn func(h *tar.Header, r io.Reader) error) (found bool, err error) {
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := f.c.CopyTar(ctx, f.id, p, pw)
		pw.CloseWithError(err)
		done <- err
	}()
	tr := tar.NewReader(pr)
	var walkErr error
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			walkErr = err
			break
		}
		found = true
		if err := fn(h, tr); err != nil {
			walkErr = err
			break
		}
	}
	if walkErr == nil {
		// the end blocks of the tar may not have been read
		io.Copy(io.Discard, pr)
	}
	// let the copy end: closing the read side fails its writes
	pr.CloseWithError(errStop)
	cpErr := <-done
	switch {
	case walkErr != nil && errors.Is(walkErr, errStop):
		return found, nil
	case walkErr != nil && notFound(walkErr):
		return false, nil
	case walkErr != nil:
		return found, walkErr
	case cpErr != nil && notFound(cpErr):
		return false, nil
	}
	return found, cpErr
}

// Tar copies p out of the image and calls fn for each entry of the tar stream
// that docker cp writes, with the content of the entry; the first entry is p
// itself. fn returns false to stop the copy. found is false when the path is
// not in the image. An error of fn stops the copy and is returned as it is.
func (f *ImageFiles) Tar(ctx context.Context, p string, fn func(h *tar.Header, r io.Reader) (more bool, err error)) (found bool, err error) {
	var fnErr error
	found, err = f.tarWalk(ctx, p, func(h *tar.Header, r io.Reader) error {
		more, e := fn(h, r)
		if e != nil {
			return e
		}
		if !more {
			return errStop
		}
		return nil
	})
	// the error of fn is not one of docker: its text is not read as "not found"
	if fnErr != nil {
		return found, fnErr
	}
	return found, err
}

// ReadFile reads up to max bytes of a file of the image. found is false when
// the path is not in the image; data is empty for a path that is not a regular
// file.
func (f *ImageFiles) ReadFile(ctx context.Context, p string, max int64) (data []byte, found bool, err error) {
	found, err = f.tarWalk(ctx, p, func(h *tar.Header, r io.Reader) error {
		if h.Typeflag == tar.TypeReg {
			data, _ = io.ReadAll(io.LimitReader(r, max))
		}
		return errStop
	})
	return data, found, err
}

// Walk calls fn for every entry of the path and of what is below it, in tar
// order; the first entry is the path itself. found is false when the path is
// not in the image. An error of fn stops the walk and is returned.
func (f *ImageFiles) Walk(ctx context.Context, p string, fn func(FileEntry) error) (found bool, err error) {
	base := path.Dir(p)
	return f.tarWalk(ctx, p, func(h *tar.Header, r io.Reader) error {
		e := FileEntry{Name: path.Join(base, h.Name), Dir: h.Typeflag == tar.TypeDir, Regular: h.Typeflag == tar.TypeReg}
		if h.Typeflag == tar.TypeSymlink {
			e.Link = h.Linkname
		}
		if e.Regular && h.Size >= 4 {
			head := make([]byte, 4)
			if _, err := io.ReadFull(r, head); err == nil && head[0] == 0x7f && head[1] == 'E' && head[2] == 'L' && head[3] == 'F' {
				rest, _ := io.ReadAll(io.LimitReader(r, elfHeadSize-4))
				e.Head = append(head, rest...)
			}
		}
		return fn(e)
	})
}
