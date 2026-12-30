package cmd

import (
	"archive/tar"
	"context"
	"io"
	"strings"
)

type r2Links struct{ carryReader }

func (r r2Links) Tar(ctx context.Context, p string, fn func(*tar.Header, io.Reader) (bool, error)) (bool, error) {
	return r.carryReader.Tar(ctx, p, func(h *tar.Header, b io.Reader) (bool, error) {
		if h.Typeflag == tar.TypeReg {
			data, _ := io.ReadAll(b)
			if to, ok := strings.CutPrefix(string(data), "->"); ok {
				h.Typeflag, h.Linkname, h.Size = tar.TypeSymlink, to, 0
			}
			b = strings.NewReader(string(data))
		}
		return fn(h, b)
	})
}
