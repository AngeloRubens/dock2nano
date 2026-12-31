package cmd

// The folder of -o: what is refused before anything is built, what the tool says when it is part
// of a build context, and which files of it are the tool's own.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/AngeloRubens/dock2nano/internal/compose"
	"github.com/AngeloRubens/dock2nano/internal/output"
	"github.com/AngeloRubens/dock2nano/internal/plan"
)

// checkOutDir says why compose.yaml cannot go into dir: it, or the nearest of its parents that
// is there, is not a folder or is a link that leads nowhere.
func checkOutDir(dir string) error {
	for d := dir; ; d = filepath.Dir(d) {
		fi, err := os.Lstat(d)
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
			if filepath.Dir(d) != d {
				continue
			}
			return nil
		}
		if err != nil {
			// the write says what is wrong
			return nil
		}
		if fi.Mode()&fs.ModeSymlink != 0 {
			if fi, err = os.Stat(d); err != nil {
				return fmt.Errorf("compose.yaml goes into %s, but the link %s cannot be followed (%w): give another directory with -o", dir, d, err)
			}
		}
		if !fi.IsDir() {
			return fmt.Errorf("compose.yaml goes into %s, but %s is not a directory: give another one with -o", dir, d)
		}
		return nil
	}
}

// checkOutputCompose says why the file at composePath must not be replaced, with --force either:
// it is not one that the tool, or ops, would write.
func checkOutputCompose(composePath string) error {
	if _, err := os.Lstat(composePath); err != nil || compose.IsOpsFile(composePath) {
		return nil
	}
	return fmt.Errorf("%s exists and is not a compose file of ops (packages: and no services:), so it is not replaced, with --force either: move it away or give another directory with -o", composePath)
}

// within is p relative to dir, with slashes, when p is dir or inside it.
func within(dir, p string) (string, bool) {
	rel, err := filepath.Rel(dir, p)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// noteBuildContexts says, once for each .dockerignore, that the folder of composePath is part of
// a build context: what docker builds then changes with each conversion. No file is edited.
func (a *App) noteBuildContexts(composePath string, ordered []*compose.Service, rs *runState) {
	var said []string
	for _, s := range ordered {
		built, ok := rs.built[s.Name]
		if !ok {
			continue
		}
		rel, ok := within(built.context, composePath)
		if !ok {
			continue
		}
		file := built.dockerfile + ".dockerignore"
		if _, err := os.Stat(file); err != nil {
			file = filepath.Join(built.context, ".dockerignore")
		}
		if slices.Contains(said, file) {
			continue
		}
		unknown := ""
		if root, err := os.OpenRoot(built.context); err == nil {
			ignored, known := readIgnore(built.dockerfile, root.FS())
			root.Close()
			if known && ignored.match(rel) {
				continue
			}
			if !known {
				unknown = " (it could not be told whether that file excludes it already)"
			}
		}
		said = append(said, file)
		// the folder, or the file alone when the folder is the context itself
		add := path.Dir(rel) + "/"
		if add == "./" {
			add = rel
		}
		fmt.Fprintf(a.Stderr, "note: %s is inside the docker build context %s, so what docker builds changes with each conversion: add %s to %s, or give -o a directory outside the context; the tool does not edit that file%s\n", composePath, built.context, add, file, unknown)
	}
}

// ownFiles are the files of dir, relative to the build context, that the tool wrote there: the
// compose file of ops and the scripts with its header.
func ownFiles(context, dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		n, p := e.Name(), filepath.Join(dir, e.Name())
		own := n == "compose.yaml" && compose.IsOpsFile(p) ||
			n == plan.VolumeScriptName && output.HasHeader(p, plan.VolumeScriptHeader) ||
			strings.HasPrefix(n, "post-up-") && strings.HasSuffix(n, ".sh") && output.HasHeader(p, plan.PostUpHeader)
		if rel, ok := within(context, p); ok && own {
			out = append(out, rel)
		}
	}
	return out
}
