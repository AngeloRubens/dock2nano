package observe

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The tests that lower maxQuarkusTarBytes or quarkusCopyTimeout change package-level variables,
// so no test of this file may call t.Parallel.
const quarkusTestDir = "/deployments"

func quarkusScene(t *testing.T) *scene {
	t.Helper()
	s := javaScene(t)
	s.o.NoJDKLibs = true
	s.d.traceTxt = strings.Replace(s.d.traceTxt, `"x.jar"`, `"quarkus-run.jar"`, 1)
	s.d.traceTxt += `11 openat(AT_FDCWD, "/deployments/quarkus-run.jar", O_RDONLY) = 9` + "\n"
	s.d.traceTxt += `11 openat(AT_FDCWD, "/deployments/lib/main/startup.jar", O_RDONLY) = 10` + "\n"
	s.d.cfg.WorkingDir = quarkusTestDir
	s.d.exec["readlink /proc/11/cwd"] = quarkusTestDir + "\n"
	s.d.exec["cat /proc/11/cmdline"] = "java\x00-jar\x00quarkus-run.jar\x00"
	jdkFiles(s, quarkusTestDir, "quarkus-run.jar", "quarkus/", "quarkus/quarkus-application.dat",
		"quarkus/generated-bytecode.jar", "lib/", "lib/main/", "lib/main/startup.jar",
		"lib/main/lazy.jar", "lib/boot/", "lib/boot/bootstrap.jar", "app/", "app/endpoint.jar",
		"lib/main/deep/", "lib/main/deep/nested.jar", "lib/main/linked.jar", "lib/main/token.txt",
		"beside.jar")
	s.d.files[quarkusTestDir+"/lib/main/linked.jar"] = entry{link: "/elsewhere.jar"}
	s.d.files["/elsewhere.jar"] = entry{data: "would leak through the link"}
	return s
}

func TestObserveQuarkusFastJarIncludesLateDependencies(t *testing.T) {
	s := quarkusScene(t)
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"lib/main/startup.jar", "lib/main/lazy.jar", "lib/boot/bootstrap.jar", "app/endpoint.jar", "quarkus/generated-bytecode.jar"} {
		got, err := os.ReadFile(filepath.Join(res.Sysroot, "deployments", filepath.FromSlash(name)))
		if err != nil {
			t.Error(err)
			continue
		}
		equal(t, name, string(got), name)
	}
	for _, name := range []string{"lib/main/deep/nested.jar", "lib/main/linked.jar", "lib/main/token.txt", "beside.jar", "quarkus/quarkus-application.dat"} {
		if carriedFile(t, res.Sysroot, "deployments/"+name) {
			t.Errorf("%s was carried", name)
		}
	}
	if carriedFile(t, res.Sysroot, "elsewhere.jar") {
		t.Error("the link target was carried")
	}
	if !slices.Contains(res.Warnings, `Quarkus fast-jar at "/deployments": added 4 application JARs outside the trace for code paths that may run later`) {
		t.Errorf("no approximation note in %q", res.Warnings)
	}
}

func TestObserveQuarkusFastJarSkipsUnverifiedLayout(t *testing.T) {
	s := quarkusScene(t)
	delete(s.d.files, quarkusTestDir+"/quarkus/quarkus-application.dat")
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if carriedFile(t, res.Sysroot, "deployments/lib/main/lazy.jar") {
		t.Error("a dependency was added without the metadata marker")
	}
	if !slices.ContainsFunc(res.Warnings, func(w string) bool { return strings.Contains(w, "required regular launcher and application metadata") }) {
		t.Errorf("no layout warning in %q", res.Warnings)
	}
}

func TestObserveQuarkusFastJarSkipsOverlappingMount(t *testing.T) {
	s := quarkusScene(t)
	s.o.Binds = []string{"/host:/deployments/app:ro"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if carriedFile(t, res.Sysroot, "deployments/app/endpoint.jar") {
		t.Error("file from an overlapping bind was carried")
	}
	if !slices.Contains(res.Warnings, `Quarkus fast-jar at "/deployments": dependency scan skipped because a mount overlaps the application directory`) {
		t.Errorf("no mount warning in %q", res.Warnings)
	}
}

func TestObserveQuarkusFastJarReportsCountLimit(t *testing.T) {
	s := quarkusScene(t)
	dir := s.d.files[quarkusTestDir]
	for i := 0; i <= 1024; i++ {
		name := fmt.Sprintf("lib/main/dependency-%04d.jar", i)
		dir.names = append(dir.names, name)
		s.d.files[quarkusTestDir+"/"+name] = entry{data: name}
	}
	s.d.files[quarkusTestDir] = dir
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if carriedFile(t, res.Sysroot, "deployments/lib/main/lazy.jar") {
		t.Error("an over-limit scan added a dependency")
	}
	if !slices.ContainsFunc(res.Warnings, func(w string) bool { return strings.Contains(w, "exceed the limit of 1024 files") }) {
		t.Errorf("no limit warning in %q", res.Warnings)
	}
}

type quarkusLateCopyError struct{ Docker }

func (d quarkusLateCopyError) CopyTar(ctx context.Context, id, name string, w io.Writer) error {
	err := d.Docker.CopyTar(ctx, id, name, w)
	if name == quarkusTestDir && err == nil {
		if _, err := w.Write(make([]byte, 512)); err != nil {
			return err
		}
		return errors.New("docker copy failed after the tar")
	}
	return err
}

func TestObserveQuarkusFastJarRequiresSuccessfulDockerCopy(t *testing.T) {
	s := quarkusScene(t)
	res, err := Observe(context.Background(), quarkusLateCopyError{s.d}, s.o)
	if err != nil {
		t.Fatal(err)
	}
	if carriedFile(t, res.Sysroot, "deployments/lib/main/lazy.jar") {
		t.Error("added a JAR from a failed Docker copy")
	}
	if !slices.ContainsFunc(res.Warnings, func(w string) bool { return strings.Contains(w, "docker copy failed after the tar") }) {
		t.Errorf("no Docker copy warning in %q", res.Warnings)
	}
}

func TestObserveQuarkusFastJarIgnoresModuleArguments(t *testing.T) {
	s := quarkusScene(t)
	s.d.traceTxt = strings.Replace(s.d.traceTxt, `"java", "-jar"`, `"java", "--module=example/com.example.Main", "-jar"`, 1)
	s.d.exec["cat /proc/11/cmdline"] = "java\x00--module=example/com.example.Main\x00-jar\x00quarkus-run.jar\x00"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if carriedFile(t, res.Sysroot, "deployments/lib/main/lazy.jar") {
		t.Error("treated a Java module's arguments as the Java launcher mode")
	}
}

func TestObserveQuarkusFastJarSkipsImageVolume(t *testing.T) {
	s := quarkusScene(t)
	s.d.cfg.Volumes = []string{"/deployments/app"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if carriedFile(t, res.Sysroot, "deployments/app/endpoint.jar") {
		t.Error("added a JAR from an image volume")
	}
	if !slices.Contains(res.Warnings, `Quarkus fast-jar at "/deployments": dependency scan skipped because a mount overlaps the application directory`) {
		t.Errorf("no mount warning in %q", res.Warnings)
	}
}

// qEntry is one member of a hand-made Docker archive of the application directory.
type qEntry struct {
	name string
	typ  byte
	data string
	link string
}

func qDir(name string) qEntry          { return qEntry{name: name + "/", typ: tar.TypeDir} }
func qFile(name, data string) qEntry   { return qEntry{name: name, typ: tar.TypeReg, data: data} }
func qHard(name, target string) qEntry { return qEntry{name: name, typ: tar.TypeLink, link: target} }

func quarkusArchive(t *testing.T, entries []qEntry) []byte {
	t.Helper()
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	for _, e := range entries {
		h := &tar.Header{Name: e.name, Typeflag: e.typ, Mode: 0644, Linkname: e.link}
		if e.typ == tar.TypeDir {
			h.Mode = 0755
		}
		if e.typ == tar.TypeReg {
			h.Size = int64(len(e.data))
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if e.typ == tar.TypeReg {
			if _, err := tw.Write([]byte(e.data)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// quarkusBase is a valid fast-jar layout under /deployments, followed by more members.
func quarkusBase(more ...qEntry) []qEntry {
	return append([]qEntry{
		qDir("deployments"), qFile("deployments/quarkus-run.jar", "run"),
		qDir("deployments/quarkus"), qFile("deployments/quarkus/quarkus-application.dat", "dat"),
		qDir("deployments/lib"), qDir("deployments/lib/main"), qDir("deployments/app"),
	}, more...)
}

type staging struct {
	sysroot string
	jars    []quarkusJar
	skipped int
	err     error
}

func stageArchive(t *testing.T, archive []byte) staging {
	t.Helper()
	return stageArchiveWith(t, archive, nil)
}

// stageArchiveWith stages the archive into a sysroot that prepare filled first (the files the
// trace carried).
func stageArchiveWith(t *testing.T, archive []byte, prepare func(sysroot string)) staging {
	t.Helper()
	sysroot := t.TempDir()
	if prepare != nil {
		prepare(sysroot)
	}
	root, err := os.OpenRoot(sysroot)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	if err := root.Mkdir(".stage", 0700); err != nil {
		t.Fatal(err)
	}
	jars, skipped, err := stageQuarkusJars(bytes.NewReader(archive), root, ".stage", quarkusTestDir)
	return staging{sysroot: sysroot, jars: jars, skipped: skipped, err: err}
}

// targets are the paths below /deployments that would be published, sorted.
func (s staging) targets() []string {
	var names []string
	for _, jar := range s.jars {
		names = append(names, strings.TrimPrefix(filepath.ToSlash(jar.target), "deployments/"))
	}
	slices.Sort(names)
	return names
}

func (s staging) content(t *testing.T, name string) string {
	t.Helper()
	for _, jar := range s.jars {
		if strings.TrimPrefix(filepath.ToSlash(jar.target), "deployments/") == name {
			got, err := os.ReadFile(filepath.Join(s.sysroot, jar.staged))
			if err != nil {
				t.Fatal(err)
			}
			return string(got)
		}
	}
	t.Fatalf("%s was not staged", name)
	return ""
}

func TestStageQuarkusAcceptsAHardLinkedLauncherOrMarker(t *testing.T) {
	for _, tc := range []struct {
		name    string
		entries []qEntry
		ok      bool
	}{
		{"launcher linked to a regular member seen before", []qEntry{
			qDir("deployments"), qDir("deployments/lib"), qDir("deployments/lib/main"),
			qFile("deployments/lib/main/app.jar", "app"),
			qHard("deployments/quarkus-run.jar", "deployments/lib/main/app.jar"),
			qDir("deployments/quarkus"), qFile("deployments/quarkus/quarkus-application.dat", "dat")}, true},
		{"marker linked to a regular member seen before", []qEntry{
			qDir("deployments"), qDir("deployments/lib"), qDir("deployments/lib/main"),
			qFile("deployments/lib/main/app.jar", "app"), qFile("deployments/quarkus-run.jar", "run"),
			qDir("deployments/quarkus"),
			qHard("deployments/quarkus/quarkus-application.dat", "deployments/lib/main/app.jar")}, true},
		{"launcher linked to a member that is not in the archive", []qEntry{
			qDir("deployments"), qDir("deployments/quarkus"),
			qFile("deployments/quarkus/quarkus-application.dat", "dat"),
			qHard("deployments/quarkus-run.jar", "deployments/missing.jar")}, false},
		{"launcher linked to a regular member that is not a candidate", []qEntry{
			qDir("deployments"), qDir("deployments/lib"), qFile("deployments/lib/x.jar", "x"),
			qDir("deployments/quarkus"), qFile("deployments/quarkus/quarkus-application.dat", "dat"),
			qHard("deployments/quarkus-run.jar", "deployments/lib/x.jar")}, false},
		{"launcher linked to a member that comes later", []qEntry{
			qDir("deployments"), qDir("deployments/quarkus"),
			qFile("deployments/quarkus/quarkus-application.dat", "dat"),
			qHard("deployments/quarkus-run.jar", "deployments/later.jar"),
			qFile("deployments/later.jar", "later")}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := stageArchive(t, quarkusArchive(t, tc.entries))
			if tc.ok && got.err != nil {
				t.Fatalf("a hard-linked launcher or marker was rejected: %v", got.err)
			}
			if !tc.ok && (got.err == nil || !strings.Contains(got.err.Error(), "required regular launcher")) {
				t.Fatalf("got %v, want the layout error", got.err)
			}
		})
	}
}

func TestStageQuarkusCopiesAHardLinkedJar(t *testing.T) {
	got := stageArchive(t, quarkusArchive(t, quarkusBase(
		qFile("deployments/lib/main/a.jar", "AAA"),
		qHard("deployments/lib/main/b.jar", "deployments/lib/main/a.jar"),
		qHard("deployments/lib/main/c.jar", "deployments/nothing.jar"),
		qHard("deployments/app/d.jar", "deployments/quarkus-run.jar"))))
	if got.err != nil {
		t.Fatal(got.err)
	}
	equal(t, "staged", got.targets(), []string{"lib/main/a.jar", "lib/main/b.jar"})
	equal(t, "copy of the link", got.content(t, "lib/main/b.jar"), "AAA")
	equal(t, "skipped hard links", got.skipped, 2)
}

func TestStageQuarkusCopiesAHardLinkToAJarTheTraceCarried(t *testing.T) {
	archive := quarkusArchive(t, quarkusBase(
		qFile("deployments/lib/main/a.jar", "from the archive"),
		qHard("deployments/lib/main/b.jar", "deployments/lib/main/a.jar")))
	got := stageArchiveWith(t, archive, func(sysroot string) {
		dir := filepath.Join(sysroot, "deployments", "lib", "main")
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "a.jar"), []byte("carried by the trace"), 0644); err != nil {
			t.Fatal(err)
		}
	})
	if got.err != nil {
		t.Fatal(got.err)
	}
	equal(t, "staged", got.targets(), []string{"lib/main/b.jar"})
	equal(t, "copy of the carried file", got.content(t, "lib/main/b.jar"), "carried by the trace")
	equal(t, "skipped hard links", got.skipped, 0)
}

func TestStageQuarkusLinksToTracedFilesNeedARegularFileAndRegularEntry(t *testing.T) {
	t.Run("a traced path that is a symlink is no source", func(t *testing.T) {
		archive := quarkusArchive(t, quarkusBase(
			qFile("deployments/lib/main/a.jar", "from the archive"),
			qHard("deployments/lib/main/b.jar", "deployments/lib/main/a.jar")))
		got := stageArchiveWith(t, archive, func(sysroot string) {
			dir := filepath.Join(sysroot, "deployments", "lib", "main")
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(sysroot, "other.jar"), []byte("elsewhere"), 0644); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("../../../other.jar", filepath.Join(dir, "a.jar")); err != nil {
				t.Fatal(err)
			}
		})
		if got.err != nil {
			t.Fatal(got.err)
		}
		equal(t, "staged", got.targets(), []string(nil))
		equal(t, "skipped hard links", got.skipped, 1)
	})
	t.Run("a traced path whose archive entry is itself a link is no source", func(t *testing.T) {
		archive := quarkusArchive(t, quarkusBase(
			qFile("deployments/lib/main/c.jar", "c"),
			qHard("deployments/lib/main/a.jar", "deployments/lib/main/c.jar"),
			qHard("deployments/lib/main/d.jar", "deployments/lib/main/a.jar")))
		got := stageArchiveWith(t, archive, func(sysroot string) {
			dir := filepath.Join(sysroot, "deployments", "lib", "main")
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "a.jar"), []byte("carried"), 0644); err != nil {
				t.Fatal(err)
			}
		})
		if got.err != nil {
			t.Fatal(got.err)
		}
		equal(t, "staged", got.targets(), []string{"lib/main/c.jar"})
		equal(t, "skipped hard links", got.skipped, 1)
	})
}

// archiveDocker answers the copy of the application directory with a fixed archive, or blocks.
type archiveDocker struct {
	Docker
	archive []byte
	block   bool
}

func (d archiveDocker) CopyTar(ctx context.Context, id, name string, w io.Writer) error {
	if d.block {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Second):
			return errors.New("the copy was not interrupted by the timeout")
		}
	}
	_, err := w.Write(d.archive)
	return err
}

func carryArchive(t *testing.T, d Docker, links map[string]string, prepare func(sysroot string)) (*run, string, error) {
	t.Helper()
	sysroot := t.TempDir()
	if prepare != nil {
		prepare(sysroot)
	}
	r := &run{d: d, once: map[string]bool{}, links: links}
	err := r.carryQuarkusJars(context.Background(), "id", sysroot, "/usr/bin/java", quarkusTestDir,
		[]string{"java", "-jar", "quarkus-run.jar"}, nil)
	return r, sysroot, err
}

func hasWarning(r *run, part string) bool {
	return slices.ContainsFunc(r.warn, func(w string) bool { return strings.Contains(w, part) })
}

func TestCarryQuarkusWarnsAboutSkippedHardLinks(t *testing.T) {
	archive := quarkusArchive(t, quarkusBase(
		qFile("deployments/lib/main/a.jar", "AAA"),
		qHard("deployments/lib/main/b.jar", "deployments/lib/main/a.jar"),
		qHard("deployments/lib/main/c.jar", "deployments/nothing.jar")))
	r, sysroot, err := carryArchive(t, archiveDocker{archive: archive}, map[string]string{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"lib/main/a.jar", "lib/main/b.jar"} {
		if !carriedFile(t, sysroot, "deployments/"+name) {
			t.Errorf("%s was not carried", name)
		}
	}
	if carriedFile(t, sysroot, "deployments/lib/main/c.jar") {
		t.Error("a hard link to nothing was carried")
	}
	if !hasWarning(r, "skipped 1 application JARs that are hard links") {
		t.Errorf("no hard link warning in %q", r.warn)
	}
}

func TestStageQuarkusEnforcesTheArchiveLimitExactly(t *testing.T) {
	archive := quarkusArchive(t, quarkusBase(qFile("deployments/lib/main/a.jar", strings.Repeat("x", 3000))))
	old := maxQuarkusTarBytes
	t.Cleanup(func() { maxQuarkusTarBytes = old })

	maxQuarkusTarBytes = int64(len(archive))
	if got := stageArchive(t, archive); got.err != nil {
		t.Errorf("an archive of exactly the limit was rejected: %v", got.err)
	}
	maxQuarkusTarBytes = int64(len(archive)) - 1
	if got := stageArchive(t, archive); got.err == nil || !strings.Contains(got.err.Error(), "exceeds") {
		t.Errorf("an archive over the limit gave %v", got.err)
	}
}

func TestStageQuarkusDirectoryHeadersMustBeOneDirectoryEach(t *testing.T) {
	jars := []qEntry{qFile("deployments/lib/main/a.jar", "a"), qFile("deployments/app/b.jar", "b")}
	t.Run("a repeated directory header drops its JARs", func(t *testing.T) {
		got := stageArchive(t, quarkusArchive(t, quarkusBase(append(jars, qDir("deployments/app"))...)))
		if got.err != nil {
			t.Fatal(got.err)
		}
		equal(t, "staged", got.targets(), []string{"lib/main/a.jar"})
	})
	t.Run("a link in place of a directory drops its JARs", func(t *testing.T) {
		entries := []qEntry{
			qDir("deployments"), qFile("deployments/quarkus-run.jar", "run"),
			qDir("deployments/quarkus"), qFile("deployments/quarkus/quarkus-application.dat", "dat"),
			qDir("deployments/lib"), {name: "deployments/lib/main", typ: tar.TypeSymlink, link: "/elsewhere"},
			qDir("deployments/app")}
		got := stageArchive(t, quarkusArchive(t, append(entries, jars...)))
		if got.err != nil {
			t.Fatal(got.err)
		}
		equal(t, "staged", got.targets(), []string{"app/b.jar"})
	})
	t.Run("a repeated lib header drops the JARs below lib", func(t *testing.T) {
		got := stageArchive(t, quarkusArchive(t, quarkusBase(append(jars, qDir("deployments/lib"))...)))
		if got.err != nil {
			t.Fatal(got.err)
		}
		equal(t, "staged", got.targets(), []string{"app/b.jar"})
	})
}

func TestCarryQuarkusSkipsAnApplicationDirectoryReachedThroughALink(t *testing.T) {
	archive := quarkusArchive(t, quarkusBase(qFile("deployments/lib/main/a.jar", "a")))
	r, sysroot, err := carryArchive(t, archiveDocker{archive: archive}, map[string]string{}, nil)
	if err != nil || !carriedFile(t, sysroot, "deployments/lib/main/a.jar") {
		t.Fatalf("control without a link: err %v, warnings %q", err, r.warn)
	}
	r, sysroot, err = carryArchive(t, archiveDocker{archive: archive}, map[string]string{quarkusTestDir: "/real"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if carriedFile(t, sysroot, "deployments/lib/main/a.jar") {
		t.Error("a JAR was added below a directory that is a link")
	}
	if !hasWarning(r, "reached through a link") {
		t.Errorf("no link warning in %q", r.warn)
	}
}

func TestCarryQuarkusDoesNotWriteThroughALinkedPackagePath(t *testing.T) {
	archive := quarkusArchive(t, quarkusBase(qFile("deployments/lib/main/a.jar", "a"), qFile("deployments/app/b.jar", "b")))
	r, sysroot, err := carryArchive(t, archiveDocker{archive: archive}, map[string]string{}, func(sysroot string) {
		if err := os.MkdirAll(filepath.Join(sysroot, "deployments", "other"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("other", filepath.Join(sysroot, "deployments", "app")); err != nil {
			t.Fatal(err)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if carriedFile(t, sysroot, "deployments/other/b.jar") {
		t.Error("a JAR was written through a link of the sysroot")
	}
	if !carriedFile(t, sysroot, "deployments/lib/main/a.jar") {
		t.Error("the JAR in a plain directory was not carried")
	}
	if !hasWarning(r, "skipped 1 application JARs whose package path is linked or occupied") {
		t.Errorf("no skipped warning in %q", r.warn)
	}
}

func TestQuarkusSafeParent(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "real", "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real", filepath.Join(dir, "ln")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "file"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	for parent, want := range map[string]bool{
		"real/sub": true, "real/new/deeper": true, "new/deeper": true,
		"ln": false, "ln/sub": false, "file": false, "file/x": false,
	} {
		if got := quarkusSafeParent(root, parent); got != want {
			t.Errorf("quarkusSafeParent(%q) = %v, want %v", parent, got, want)
		}
	}
}

func TestCarryQuarkusStopsASlowCopyAtTheTimeout(t *testing.T) {
	old := quarkusCopyTimeout
	quarkusCopyTimeout = 50 * time.Millisecond
	t.Cleanup(func() { quarkusCopyTimeout = old })
	start := time.Now()
	r, sysroot, err := carryArchive(t, archiveDocker{block: true}, map[string]string{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if carriedFile(t, sysroot, "deployments/lib/main/a.jar") {
		t.Error("a JAR was carried from a copy that timed out")
	}
	if !hasWarning(r, "dependency scan skipped") || hasWarning(r, "not interrupted") || time.Since(start) > 3*time.Second {
		t.Errorf("the copy was not stopped by the timeout after %v: %q", time.Since(start), r.warn)
	}
}

func TestQuarkusDirSkipsTheOperandOfLauncherOptions(t *testing.T) {
	for _, tc := range []struct {
		name string
		argv []string
		want string
	}{
		{"classpath operand before -jar", []string{"java", "-cp", "x", "-jar", "quarkus-run.jar"}, "/deployments"},
		{"module path and modules before -jar", []string{"java", "-p", "mods", "--add-modules", "ALL", "-jar", "quarkus-run.jar"}, "/deployments"},
		{"the operand of -cp is not an option", []string{"java", "-cp", "-jar", "quarkus-run.jar"}, ""},
		{"another jar", []string{"java", "-jar", "other.jar"}, ""},
		{"a main class", []string{"java", "Main", "-jar", "quarkus-run.jar"}, ""},
		{"a module", []string{"java", "-m", "a/b", "-jar", "quarkus-run.jar"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			equal(t, "directory", quarkusDir("/usr/bin/java", "/deployments", tc.argv), tc.want)
		})
	}
}
