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
)

// The limit of the Docker archive and the time allowed for the copy are variables so that a test
// can lower them.
var (
	maxQuarkusTarBytes int64 = 512 << 20
	quarkusCopyTimeout       = 30 * time.Second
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
	overlap := bindCovering(bound, dir) != ""
	for target := range bound {
		overlap = overlap || strings.HasPrefix(target, dir+"/")
	}
	if overlap {
		note("dependency scan skipped because a mount overlaps the application directory")
		return nil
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
	jars, linkSkipped, scanErr := stageQuarkusJars(pr, root, filepath.Base(stage), dir)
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
	if linkSkipped > 0 {
		note("skipped %d application JARs that are hard links to a file the scan did not keep", linkSkipped)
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
//
// A hard link (tar.TypeLink) counts as a regular file when it names a regular member that the
// archive already delivered. The assumption that Docker writes the later names of a hard-linked
// file this way, with the archive base in Linkname, comes from the tar format and is not
// verified against a real docker cp archive. Only the launcher, the metadata marker and the JAR
// candidates are remembered for this. A hard-linked JAR is staged as a copy of that member: of
// its staged copy, or of the file the trace already carried to the same place. A hard link to
// anything else is not carried; the count of the JARs this skipped is the second result. A
// launcher or marker that is a hard link to any other member (a JAR directly in lib, say) is not
// a regular file for this check, so the layout is rejected and the scan is skipped.
func stageQuarkusJars(src io.Reader, root *os.Root, stage, dir string) ([]quarkusJar, int, error) {
	limited := &io.LimitedReader{R: src, N: maxQuarkusTarBytes + 1}
	tr := tar.NewReader(limited)
	first, err := tr.Next()
	if err != nil {
		return nil, 0, err
	}
	base := path.Base(dir)
	if first.Typeflag != tar.TypeDir || strings.TrimSuffix(first.Name, "/") != base {
		return nil, 0, fmt.Errorf("the application directory is not a regular directory in the Docker archive")
	}
	directories := map[string]int{"lib": 0, "lib/main": 0, "lib/boot": 0, "app": 0, "quarkus": 0}
	runner, marker := 0, 0
	totalBytes := int64(0)
	linkSkipped := 0
	// regular holds the launcher, the marker and the JAR candidates seen so far as regular files,
	// with a path below root to copy from ("" when the scan keeps no copy).
	regular := map[string]string{}
	var jars []quarkusJar
	for {
		hdr, err := tr.Next()
		if limited.N == 0 {
			return nil, 0, fmt.Errorf("the Docker archive exceeds %d MiB", maxQuarkusTarBytes>>20)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, 0, err
		}

		rel, ok := strings.CutPrefix(strings.TrimSuffix(hdr.Name, "/"), base+"/")
		if !ok || path.Clean(rel) != rel {
			continue
		}
		isRegular := hdr.Typeflag == tar.TypeReg
		linked := ""
		if hdr.Typeflag == tar.TypeLink {
			if name, ok := strings.CutPrefix(path.Clean(hdr.Linkname), base+"/"); ok {
				if _, seen := regular[name]; seen {
					isRegular, linked = true, name
				}
			}
		}
		candidate := rel == quarkusRunner || rel == quarkusMarker
		if p := path.Dir(rel); !candidate && strings.HasSuffix(rel, ".jar") && p != "lib" {
			_, candidate = directories[p]
		}
		if hdr.Typeflag == tar.TypeReg && candidate {
			if _, seen := regular[rel]; !seen {
				regular[rel] = ""
			}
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
			runner = quarkusMarkerStatus(runner, isRegular)
		case quarkusMarker:
			marker = quarkusMarkerStatus(marker, isRegular)
		}
		parent := path.Dir(rel)
		if _, known := directories[parent]; !known || parent == "lib" ||
			(hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeLink) || !strings.HasSuffix(rel, ".jar") {
			continue
		}

		// Localize rejects names that could change meaning on the host filesystem.
		target, err := filepath.Localize(path.Join(strings.TrimPrefix(dir, "/"), rel))
		if err != nil || strings.ContainsAny(rel, "\\:") {
			continue
		}
		if info, err := root.Lstat(target); !os.IsNotExist(err) {
			// The trace carried this file already; a hard link to it can be copied from there.
			if err == nil && info.Mode().IsRegular() && hdr.Typeflag == tar.TypeReg {
				regular[rel] = target
			}
			continue
		}
		size := hdr.Size
		original := ""
		if hdr.Typeflag == tar.TypeLink {
			if linked == "" || regular[linked] == "" {
				linkSkipped++
				continue
			}
			original = regular[linked]
			info, err := root.Stat(original)
			if err != nil {
				return nil, 0, err
			}
			size = info.Size()
		}
		if len(jars) == maxQuarkusJars || size > maxQuarkusJarBytes-totalBytes {
			return nil, 0, fmt.Errorf("additional JARs exceed the limit of %d files or %d MiB", maxQuarkusJars, maxQuarkusJarBytes>>20)
		}
		staged := filepath.Join(stage, fmt.Sprintf("%d", len(jars)))
		f, err := root.OpenFile(staged, os.O_WRONLY|os.O_CREATE|os.O_EXCL, hdr.FileInfo().Mode().Perm()|0600)
		if err != nil {
			return nil, 0, err
		}
		var readErr error
		if original == "" {
			_, readErr = io.CopyN(f, tr, size)
		} else {
			readErr = copyStaged(f, root, original, size)
		}
		closeErr := f.Close()
		if readErr != nil {
			return nil, 0, readErr
		}
		if closeErr != nil {
			return nil, 0, closeErr
		}
		totalBytes += size
		if hdr.Typeflag == tar.TypeReg {
			regular[rel] = staged
		}
		jars = append(jars, quarkusJar{target: target, staged: staged})
	}
	// A Docker copy can fail after delivering the last tar entry. Read through
	// the tar padding to the end of the bounded stream before publishing files.
	_, err = io.Copy(io.Discard, limited)
	if limited.N == 0 {
		return nil, 0, fmt.Errorf("the Docker archive exceeds %d MiB", maxQuarkusTarBytes>>20)
	}
	if err != nil {
		return nil, 0, err
	}
	if runner != 1 || marker != 1 || directories["quarkus"] != 1 {
		return nil, 0, fmt.Errorf("the required regular launcher and application metadata were not found in the archive")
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
	return kept, linkSkipped, nil
}

// copyStaged copies a file already staged below root into f.
func copyStaged(f *os.File, root *os.Root, name string, size int64) error {
	from, err := root.Open(name)
	if err != nil {
		return err
	}
	defer from.Close()
	_, err = io.CopyN(f, from, size)
	return err
}

func quarkusMarkerStatus(current int, regular bool) int {
	if current != 0 || !regular {
		return -1
	}
	return 1
}
