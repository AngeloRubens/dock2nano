package observe

import (
	"archive/tar"
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/AngeloRubens/dock2nano/internal/trace"
)

const (
	quarkusRunner      = "quarkus-run.jar"
	quarkusMarker      = "quarkus/quarkus-application.dat"
	maxQuarkusJars     = 1024
	maxQuarkusJarBytes = 256 << 20
	maxQuarkusTarBytes = 512 << 20
	quarkusCopyTimeout = 30 * time.Second
)

func quarkusDir(program, cwd string, argv []string) string {
	if path.Base(program) != "java" || len(argv) < 3 {
		return ""
	}
	for i := 1; i < len(argv)-1; i++ {
		switch a := argv[i]; {
		case a == "-jar":
			jar := argv[i+1]
			if path.Base(jar) != quarkusRunner {
				return ""
			}
			if !path.IsAbs(jar) {
				jar = path.Join(cwd, jar)
			}
			dir := path.Dir(path.Clean(jar))
			if path.IsAbs(dir) && dir != "/" && !trace.NotCarried(dir) {
				return dir
			}
			return ""
		case a == "-cp", a == "-classpath", a == "--class-path", a == "-p",
			a == "--module-path", a == "--upgrade-module-path", a == "--add-modules",
			a == "--limit-modules", a == "--add-reads", a == "--add-exports",
			a == "--add-opens", a == "--patch-module", a == "--enable-native-access":
			i++ // these launcher options have a separate operand
		case a == "-m", a == "--module", strings.HasPrefix(a, "--module="), !strings.HasPrefix(a, "-"):
			return ""
		}
	}
	return ""
}

func (r *run) carryQuarkusJars(ctx context.Context, id, sysroot, program, cwd string, argv, volumes []string) error {
	dir := quarkusDir(program, cwd, argv)
	if dir == "" {
		return nil
	}
	note := func(format string, args ...any) {
		r.warnOnce(r.redact(fmt.Sprintf("Quarkus fast-jar at %+q: ", dir) + fmt.Sprintf(format, args...)))
	}
	if r.endOfLinks(dir) != dir {
		note("dependency scan skipped because the application directory is reached through a link")
		return nil
	}
	bound := bindTargets(r.o.Binds)
	for _, volume := range volumes {
		bound[path.Clean(volume)] = true
	}
	for target := range bound {
		if bindCovering(bound, dir) != "" || strings.HasPrefix(target, dir+"/") {
			note("dependency scan skipped because a mount overlaps the application directory")
			return nil
		}
	}

	root, err := os.OpenRoot(sysroot)
	if err != nil {
		return fmt.Errorf("observe: opening the sysroot for Quarkus dependencies: %w", err)
	}
	defer root.Close()
	stage, err := os.MkdirTemp(sysroot, ".quarkus-")
	if err != nil {
		return fmt.Errorf("observe: preparing Quarkus dependency files: %w", err)
	}
	defer os.RemoveAll(stage)

	cctx, cancel := context.WithTimeout(ctx, quarkusCopyTimeout)
	defer cancel()
	pr, pw := io.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		pw.CloseWithError(r.d.CopyTar(cctx, id, dir, pw))
	}()
	stop := context.AfterFunc(cctx, func() { pr.CloseWithError(cctx.Err()) })
	jars, scanErr := stageQuarkusJars(pr, root, filepath.Base(stage), dir)
	stop()
	cancel()
	pr.CloseWithError(errStopped)
	<-done
	if ctx.Err() != nil {
		return fmt.Errorf("observe: scanning Quarkus dependencies at %+q: %w", dir, ctx.Err())
	}
	if scanErr != nil {
		note("dependency scan skipped (%+q)", errReason(scanErr))
		return nil
	}

	added := 0
	skipped := 0
	for _, jar := range jars {
		parent := filepath.Dir(jar.target)
		if !quarkusSafeParent(root, parent) {
			skipped++
			continue
		}
		if err := root.MkdirAll(parent, 0755); err != nil {
			return fmt.Errorf("observe: making Quarkus dependency directory %+q: %s", parent, errReason(err))
		}
		if _, err := root.Lstat(jar.target); !os.IsNotExist(err) {
			skipped++
			continue
		}
		if err := root.Rename(jar.staged, jar.target); err != nil {
			return fmt.Errorf("observe: adding Quarkus dependency %+q: %s", jar.target, errReason(err))
		}
		added++
	}
	if added > 0 {
		note("added %d application JARs outside the trace for code paths that may run later", added)
	}
	if skipped > 0 {
		note("skipped %d application JARs whose package path is linked or occupied", skipped)
	}
	return nil
}

// quarkusSafeParent rejects existing directory links even if they lead inside the sysroot.
func quarkusSafeParent(root *os.Root, parent string) bool {
	for p := parent; p != "."; p = filepath.Dir(p) {
		fi, err := root.Lstat(p)
		if !os.IsNotExist(err) && (err != nil || !fi.IsDir()) {
			return false
		}
	}
	return true
}

type quarkusJar struct {
	target string
	staged string
}

// Stage only regular files in known fast-jar locations. Publish only after reading the
// bounded archive, so a link, duplicate directory header or missing layout marker can
// invalidate earlier entries. The application directory itself is never extracted.
func stageQuarkusJars(src io.Reader, root *os.Root, stage, dir string) ([]quarkusJar, error) {
	limited := &io.LimitedReader{R: src, N: maxQuarkusTarBytes + 1}
	tr := tar.NewReader(limited)
	first, err := tr.Next()
	if err != nil {
		return nil, err
	}
	base := path.Base(dir)
	if first.Typeflag != tar.TypeDir || strings.TrimSuffix(first.Name, "/") != base {
		return nil, fmt.Errorf("the application directory is not a regular directory in the Docker archive")
	}
	directories := map[string]int{"lib": 0, "lib/main": 0, "lib/boot": 0, "app": 0, "quarkus": 0}
	runner, marker := 0, 0
	totalBytes := int64(0)
	var jars []quarkusJar
	for {
		hdr, err := tr.Next()
		if limited.N == 0 {
			return nil, fmt.Errorf("the Docker archive exceeds %d MiB", maxQuarkusTarBytes>>20)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}

		rel, ok := strings.CutPrefix(strings.TrimSuffix(hdr.Name, "/"), base+"/")
		if !ok || path.Clean(rel) != rel {
			continue
		}
		if _, known := directories[rel]; known {
			if directories[rel] != 0 || hdr.Typeflag != tar.TypeDir {
				directories[rel] = -1
			} else {
				directories[rel] = 1
			}
		}
		switch rel {
		case quarkusRunner:
			runner = quarkusMarkerStatus(runner, hdr)
		case quarkusMarker:
			marker = quarkusMarkerStatus(marker, hdr)
		}
		parent := path.Dir(rel)
		if _, known := directories[parent]; !known || parent == "lib" ||
			hdr.Typeflag != tar.TypeReg || !strings.HasSuffix(rel, ".jar") {
			continue
		}

		// Localize rejects names that could change meaning on the host filesystem.
		target, err := filepath.Localize(path.Join(strings.TrimPrefix(dir, "/"), rel))
		if err != nil || strings.ContainsAny(rel, "\\:") {
			continue
		}
		if _, err := root.Lstat(target); !os.IsNotExist(err) {
			continue
		}
		if len(jars) == maxQuarkusJars || hdr.Size > maxQuarkusJarBytes-totalBytes {
			return nil, fmt.Errorf("additional JARs exceed the limit of %d files or %d MiB", maxQuarkusJars, maxQuarkusJarBytes>>20)
		}
		staged := filepath.Join(stage, fmt.Sprintf("%d", len(jars)))
		f, err := root.OpenFile(staged, os.O_WRONLY|os.O_CREATE|os.O_EXCL, hdr.FileInfo().Mode().Perm()|0600)
		if err != nil {
			return nil, err
		}
		_, readErr := io.Copy(f, tr)
		closeErr := f.Close()
		if readErr != nil {
			return nil, readErr
		}
		if closeErr != nil {
			return nil, closeErr
		}
		totalBytes += hdr.Size
		jars = append(jars, quarkusJar{target: target, staged: staged})
	}
	// A Docker copy can fail after delivering the last tar entry. Read through
	// the tar padding to the end of the bounded stream before publishing files.
	_, err = io.Copy(io.Discard, limited)
	if limited.N == 0 {
		return nil, fmt.Errorf("the Docker archive exceeds %d MiB", maxQuarkusTarBytes>>20)
	}
	if err != nil {
		return nil, err
	}
	if runner != 1 || marker != 1 || directories["quarkus"] != 1 {
		return nil, fmt.Errorf("the required regular launcher and application metadata were not found in the archive")
	}

	kept := jars[:0]
	for _, jar := range jars {
		rel := strings.TrimPrefix(filepath.ToSlash(jar.target), strings.TrimPrefix(dir, "/")+"/")
		parent := path.Dir(rel)
		if directories[parent] != 1 || (path.Dir(parent) == "lib" && directories["lib"] != 1) {
			continue
		}
		kept = append(kept, jar)
	}
	return kept, nil
}

func quarkusMarkerStatus(current int, hdr *tar.Header) int {
	if current != 0 || hdr.Typeflag != tar.TypeReg {
		return -1
	}
	return 1
}
