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

// realPath is p with its links followed; what is not there stays as it is written, under the
// folder that is.
func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	if d := filepath.Dir(p); d != p {
		return filepath.Join(realPath(d), filepath.Base(p))
	}
	return p
}

// within is p relative to dir, with slashes, when p is dir or inside it, links followed.
func within(dir, p string) (string, bool) {
	rel, err := filepath.Rel(realPath(dir), realPath(p))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// noteBuildContexts says, once for each .dockerignore, that what the run wrote beside
// composePath is part of a build context: when a COPY or ADD takes it, what docker builds
// changes with each conversion. written is the list of the writer. No file is edited.
func (a *App) noteBuildContexts(composePath string, written []string, ordered []*compose.Service, rs *runState) {
	outDir := filepath.Dir(composePath)
	files := []string{composePath}
	var scripts []string
	for _, w := range written {
		if w != composePath && filepath.Dir(w) == outDir {
			files = append(files, w)
			scripts = append(scripts, filepath.Base(w))
		}
	}
	var said []string
	for _, s := range ordered {
		built, ok := rs.built[s.Name]
		if !ok {
			continue
		}
		var rels []string
		for _, f := range files {
			if rel, ok := within(built.context, f); ok {
				rels = append(rels, rel)
			}
		}
		if len(rels) == 0 {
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
		if ignored, known := contextIgnore(built.context, built.dockerfile); !known {
			unknown = " (it could not be told whether that file excludes it already)"
		} else if rels = slices.DeleteFunc(rels, ignored.match); len(rels) == 0 {
			continue
		}
		said = append(said, file)
		// the folder, or the files alone when the folder is the context itself
		add := path.Dir(rels[0]) + "/"
		if add == "./" {
			add = strings.Join(rels, ", ")
		}
		what := composePath
		if len(scripts) > 0 {
			what += " (and " + strings.Join(scripts, ", ") + " beside it)"
		}
		fmt.Fprintf(a.Stderr, "note: %s is inside the docker build context %s: if a COPY or ADD takes it, what docker builds changes with each conversion; add %s to %s, or give -o a directory outside the context; the tool does not edit that file%s\n", what, built.context, add, file, unknown)
	}
}

// contextIgnore is what the .dockerignore of a build leaves out; false when it cannot be told.
func contextIgnore(context, dockerfile string) (ignoreList, bool) {
	root, err := os.OpenRoot(context)
	if err != nil {
		return nil, false
	}
	defer root.Close()
	return readIgnore(dockerfile, root.FS())
}

// ownFiles are the files of dir, relative to the build context, that the tool wrote there and
// that the build takes: the compose file of ops and the scripts with its header, without what
// .dockerignore excludes. None when what it excludes cannot be told.
func ownFiles(context, dockerfile, dir string) []string {
	ignored, known := contextIgnore(context, dockerfile)
	entries, err := os.ReadDir(dir)
	_ = known
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		n, p := e.Name(), filepath.Join(dir, e.Name())
		own := n == "compose.yaml" && compose.IsOpsFile(p) ||
			n == plan.VolumeScriptName && output.HasHeader(p, plan.VolumeScriptHeader) ||
			strings.HasPrefix(n, "post-up-") && strings.HasSuffix(n, ".sh") && output.HasHeader(p, plan.PostUpHeader)
		if rel, ok := within(context, p); ok && own && !ignored.match(rel) {
			out = append(out, rel)
		}
	}
	return out
}
