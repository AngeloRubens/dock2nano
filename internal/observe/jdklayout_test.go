package observe

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// The layout of a JDK 8 (and of its jre/bin/java): the .so files are in lib/amd64 and
// lib/amd64/server. They are carried like the .so files of lib and lib/server of a newer JDK. A
// directory under lib that has no server/libjvm.so is not an arch directory, and its files are
// not carried.
func TestJDK8LayoutCarriesTheSoFiles(t *testing.T) {
	s := javaScene(t)
	lib := jdkHome + "/lib"
	s.d.files[lib] = entry{dir: true, names: []string{"libjava.so", "amd64", "amd64/libnet.so", "amd64/libnio.so", "amd64/server", "amd64/server/libjvm.so", "rt.jar", "ext", "ext/libother.so"}}
	s.d.files[lib+"/amd64"] = entry{dir: true}
	s.d.files[lib+"/amd64/libnet.so"] = entry{data: "net"}
	s.d.files[lib+"/amd64/libnio.so"] = entry{data: "nio"}
	s.d.files[lib+"/amd64/server"] = entry{dir: true}
	s.d.files[lib+"/amd64/server/libjvm.so"] = entry{data: "jvm"}
	s.d.files[lib+"/rt.jar"] = entry{data: "jar"}
	s.d.files[lib+"/ext"] = entry{dir: true}
	s.d.files[lib+"/ext/libother.so"] = entry{data: "other"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"amd64/libnet.so", "amd64/libnio.so", "amd64/server/libjvm.so"} {
		if !carriedFile(t, res.Sysroot, "usr/lib/jvm/app-real/lib/"+name) {
			t.Errorf("%s of a JDK 8 layout is not carried", name)
		}
	}
	for _, name := range []string{"ext/libother.so", "rt.jar"} {
		if carriedFile(t, res.Sysroot, "usr/lib/jvm/app-real/lib/"+name) {
			t.Errorf("%s is carried", name)
		}
	}
}

// jdkFiles registers a directory of the image with the files below it (data is the name of each).
func jdkFiles(s *scene, dir string, names ...string) {
	var listed []string
	for _, n := range names {
		listed = append(listed, n)
		if strings.HasSuffix(n, "/") {
			s.d.files[dir+"/"+strings.TrimSuffix(n, "/")] = entry{dir: true}
			continue
		}
		s.d.files[dir+"/"+n] = entry{data: n}
	}
	s.d.files[dir] = entry{dir: true, names: listed}
}

// A JDK 8 (eclipse-temurin:8-jdk) has its program at <jdk>/bin/java and the libraries of its JRE
// in <jdk>/jre/lib/<arch> and <jdk>/jre/lib/<arch>/server. They are carried by the same rule as
// the layout of a JRE 8. The libjli.so of lib/<arch>/jli is not (it is opened at the start of the
// launcher), a directory of the arch that is not server is not, and a directory of jre/lib that is
// not an arch is not.
func TestJDK8JreLibLayoutCarriesTheSoFiles(t *testing.T) {
	s := javaScene(t)
	jre := jdkHome + "/jre/lib"
	s.d.files[jdkHome+"/jre"] = entry{dir: true}
	jdkFiles(s, jre, "amd64/", "amd64/libnet.so", "amd64/server/", "amd64/server/libjvm.so", "amd64/jli/", "amd64/jli/libjli.so", "amd64/other/", "amd64/other/x.so", "ext/", "ext/libother.so", "rt.jar")
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"amd64/libnet.so", "amd64/server/libjvm.so"} {
		if !carriedFile(t, res.Sysroot, "usr/lib/jvm/app-real/jre/lib/"+name) {
			t.Errorf("%s of the jre of a JDK 8 is not carried", name)
		}
	}
	for _, name := range []string{"amd64/jli/libjli.so", "amd64/other/x.so", "ext/libother.so", "rt.jar"} {
		if carriedFile(t, res.Sysroot, "usr/lib/jvm/app-real/jre/lib/"+name) {
			t.Errorf("%s is carried", name)
		}
	}
	// the three of lib and the two of jre/lib
	equal(t, "files", res.JDKLibs, 5)
	// the directories the files came from: lib (3 files) and jre/lib (2 files)
	equal(t, "directory", res.JDKLibDir, jdkHome+"/lib and "+jdkHome+"/jre/lib")
	equal(t, "warnings", res.Warnings, []string(nil))
}

// A jre/lib that cannot be listed is a warning that names it, and lib is carried all the same.
func TestJDK8JreLibThatCannotBeListedIsAWarning(t *testing.T) {
	s := javaScene(t)
	s.d.cpErr = map[string]error{jdkHome + "/jre/lib": fmt.Errorf("docker cp: exit status 1: the daemon is busy")}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "files", res.JDKLibs, 3)
	if !slices.ContainsFunc(res.Warnings, func(w string) bool {
		return strings.Contains(w, jdkHome+"/jre/lib") && strings.Contains(w, "could not be listed")
	}) {
		t.Errorf("no warning: %q", res.Warnings)
	}
}

// A directory called server under lib is not an arch (lib/server/server/libjvm.so does not make
// lib/server one), and a directory below server or below an arch other than server is not carried.
func TestJDKLibGuardsOfTheDeeperDirectories(t *testing.T) {
	s := javaScene(t)
	lib := jdkHome + "/lib"
	jdkFiles(s, lib, "server/", "server/libjvm.so", "server/server/", "server/server/libjvm.so", "server/server/a.so", "server/x/", "server/x/y.so",
		"amd64/", "amd64/server/", "amd64/server/libjvm.so", "amd64/libnet.so", "amd64/other/", "amd64/other/z.so", "amd64/server/sub/", "amd64/server/sub/w.so")
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"server/libjvm.so", "amd64/libnet.so", "amd64/server/libjvm.so"} {
		if !carriedFile(t, res.Sysroot, "usr/lib/jvm/app-real/lib/"+name) {
			t.Errorf("%s is not carried", name)
		}
	}
	for _, name := range []string{"server/server/libjvm.so", "server/server/a.so", "server/x/y.so", "amd64/other/z.so", "amd64/server/sub/w.so"} {
		if carriedFile(t, res.Sysroot, "usr/lib/jvm/app-real/lib/"+name) {
			t.Errorf("%s is carried", name)
		}
	}
}

// Many deep .so files of a directory that is not an arch (more than a buffer of a directory
// holds) do not take the place of the files of the arch that come after them: the two files of
// amd64 are under the cap of 200 and are carried, and no warning says that there are more. This
// replaces a test that expected the warning "has 2 more .so files than the 200", which was false:
// no file of ext is carried, and 0 files were over the cap.
func TestJDKLibArchFilesAreCarriedAfterManyNonArchDeepFiles(t *testing.T) {
	s := javaScene(t)
	lib := jdkHome + "/lib"
	names := []string{"ext/"}
	for i := 0; i < maxJDKDirFiles+5; i++ {
		names = append(names, fmt.Sprintf("ext/lib%04d.so", i))
	}
	names = append(names, "amd64/", "amd64/libnet.so", "amd64/server/", "amd64/server/libjvm.so")
	jdkFiles(s, lib, names...)
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !carriedFile(t, res.Sysroot, "usr/lib/jvm/app-real/lib/amd64/libnet.so") {
		t.Errorf("amd64/libnet.so is not carried although fewer than %d files are carried (JDKLibs %d)", maxJDKLibs, res.JDKLibs)
	}
	if carriedFile(t, res.Sysroot, "usr/lib/jvm/app-real/lib/ext/lib0000.so") {
		t.Errorf("a file of ext, which is not an arch, is carried")
	}
	if slices.ContainsFunc(res.Warnings, func(w string) bool { return strings.Contains(w, "more .so files") }) {
		t.Errorf("a warning says there are more files while %d are carried: %q", res.JDKLibs, res.Warnings)
	}
}

// The files of an arch directory that do not fit in the buffer of it are counted in the warning:
// 805 files of amd64 (its libjvm.so first), 800 kept, 5 lost, and 600 of the kept are over the cap
// of 200.
func TestJDKLibArchFilesPastTheBufferAreCounted(t *testing.T) {
	s := javaScene(t)
	names := []string{"amd64/", "amd64/server/", "amd64/server/libjvm.so"}
	for i := 0; i < maxJDKDirFiles+4; i++ {
		names = append(names, fmt.Sprintf("amd64/libj%04d.so", i))
	}
	jdkFiles(s, jdkHome+"/lib", names...)
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "files", res.JDKLibs, maxJDKLibs)
	if !slices.ContainsFunc(res.Warnings, func(w string) bool {
		return strings.Contains(w, "has 605 more .so files than the 200 that are carried: the rest are not")
	}) {
		t.Errorf("no warning of 605 more: %q", res.Warnings)
	}
}

// An arch directory that comes after more candidate directories than get a buffer is not kept, and
// its files are counted as not carried.
func TestJDKLibArchPastTheCandidateDirectoriesIsCounted(t *testing.T) {
	s := javaScene(t)
	var names []string
	for i := 0; i < maxJDKCandidateDirs+6; i++ {
		names = append(names, fmt.Sprintf("d%02d/", i), fmt.Sprintf("d%02d/a.so", i))
	}
	names = append(names, "zz/", "zz/libnet.so", "zz/server/", "zz/server/libjvm.so")
	jdkFiles(s, jdkHome+"/lib", names...)
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if carriedFile(t, res.Sysroot, "usr/lib/jvm/app-real/lib/zz/libnet.so") {
		t.Errorf("a file of a directory past the candidates is carried")
	}
	if !slices.ContainsFunc(res.Warnings, func(w string) bool { return strings.Contains(w, "has 2 more .so files than the 200") }) {
		t.Errorf("the two files of zz are not counted: %q", res.Warnings)
	}
}

// Deep files that do not fit under the cap of the carried files are counted too.
func TestJDKLibDeepFilesOverTheCapAreCounted(t *testing.T) {
	s := javaScene(t)
	lib := jdkHome + "/lib"
	names := []string{"amd64/", "amd64/server/"}
	for i := 0; i < maxJDKLibs-1; i++ {
		names = append(names, fmt.Sprintf("lib%03d.so", i))
	}
	names = append(names, "amd64/libnet.so", "amd64/libnio.so", "amd64/server/libjvm.so")
	jdkFiles(s, lib, names...)
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// one warning for the whole, with the total (the same wording whatever directory the files are in)
	if !slices.ContainsFunc(res.Warnings, func(w string) bool {
		return strings.Contains(w, "has 2 more .so files than the 200 that are carried: the rest are not")
	}) {
		t.Errorf("no warning of two more: %q", res.Warnings)
	}
	equal(t, "files", res.JDKLibs, maxJDKLibs)
}

// The cap of 200 files is for lib and jre/lib together: each listing is under it, and the sum is
// cut with a warning that says by how many.
func TestJDK8LibAndJreLibShareTheCap(t *testing.T) {
	s := javaScene(t)
	var top []string
	for i := 0; i < 150; i++ {
		top = append(top, fmt.Sprintf("lib%03d.so", i))
	}
	jdkFiles(s, jdkHome+"/lib", top...)
	deep := []string{"amd64/", "amd64/server/", "amd64/server/libjvm.so"}
	for i := 0; i < 99; i++ {
		deep = append(deep, fmt.Sprintf("amd64/libj%03d.so", i))
	}
	s.d.files[jdkHome+"/jre"] = entry{dir: true}
	jdkFiles(s, jdkHome+"/jre/lib", deep...)
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "files", res.JDKLibs, maxJDKLibs)
	if !slices.ContainsFunc(res.Warnings, func(w string) bool {
		return strings.Contains(w, "50 more .so files than the 200 that are carried: the rest are not")
	}) {
		t.Errorf("no warning of the shared cap: %q", res.Warnings)
	}
}

// Over the cap the files that are kept are the first 200 in the order of their paths (sort.Strings),
// whatever directory they come from: lib has 150 files named z..., jre/lib has 100 named a..., and
// the 100 of jre/lib are kept with the first 100 of lib.
func TestJDKLibsOverTheCapKeepTheFirstInSortedOrder(t *testing.T) {
	s := javaScene(t)
	var top, jre []string
	for i := 0; i < 150; i++ {
		top = append(top, fmt.Sprintf("z%03d.so", i))
	}
	for i := 0; i < 100; i++ {
		jre = append(jre, fmt.Sprintf("a%03d.so", i))
	}
	jdkFiles(s, jdkHome+"/lib", top...)
	s.d.files[jdkHome+"/jre"] = entry{dir: true}
	jdkFiles(s, jdkHome+"/jre/lib", jre...)
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "files", res.JDKLibs, maxJDKLibs)
	for _, name := range []string{"jre/lib/a000.so", "jre/lib/a099.so", "lib/z000.so", "lib/z099.so"} {
		if !carriedFile(t, res.Sysroot, "usr/lib/jvm/app-real/"+name) {
			t.Errorf("%s is not carried, and it is among the first 200 in sorted order", name)
		}
	}
	for _, name := range []string{"lib/z100.so", "lib/z149.so"} {
		if carriedFile(t, res.Sysroot, "usr/lib/jvm/app-real/"+name) {
			t.Errorf("%s is carried, and it is past the first 200 in sorted order", name)
		}
	}
}

// A lib that cannot be listed does not stop the listing of jre/lib: its files are carried, and
// the note names jre/lib alone.
func TestJDK8LibThatCannotBeListedLeavesJreLib(t *testing.T) {
	s := javaScene(t)
	s.d.cpErr = map[string]error{jdkHome + "/lib": fmt.Errorf("docker cp: exit status 1: the daemon is busy")}
	s.d.files[jdkHome+"/jre"] = entry{dir: true}
	jdkFiles(s, jdkHome+"/jre/lib", "amd64/", "amd64/libnet.so", "amd64/server/", "amd64/server/libjvm.so")
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !carriedFile(t, res.Sysroot, "usr/lib/jvm/app-real/jre/lib/amd64/libnet.so") {
		t.Errorf("the files of jre/lib are not carried")
	}
	equal(t, "directory", res.JDKLibDir, jdkHome+"/jre/lib")
	equal(t, "files", res.JDKLibs, 2)
	if !slices.ContainsFunc(res.Warnings, func(w string) bool {
		return strings.Contains(w, jdkHome+"/lib") && strings.Contains(w, "could not be listed")
	}) {
		t.Errorf("no warning: %q", res.Warnings)
	}
}

// When <home>/jre is a link to ".", docker cp lists the same files under lib and under jre/lib: a
// file with the same path below the two is carried once, from lib, and the note names lib alone.
func TestJDKLibsListedTwiceAreCarriedOnce(t *testing.T) {
	s := javaScene(t)
	same := []string{"amd64/", "amd64/libnet.so", "amd64/server/", "amd64/server/libjvm.so"}
	jdkFiles(s, jdkHome+"/lib", same...)
	s.d.files[jdkHome+"/jre"] = entry{dir: true}
	jdkFiles(s, jdkHome+"/jre/lib", same...)
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "files", res.JDKLibs, 2)
	equal(t, "directory", res.JDKLibDir, jdkHome+"/lib")
	if carriedFile(t, res.Sysroot, "usr/lib/jvm/app-real/jre/lib/amd64/libnet.so") {
		t.Errorf("the same file is carried a second time from jre/lib")
	}
	equal(t, "warnings", res.Warnings, []string(nil))
}
