package observe

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const jdkHome = "/usr/lib/jvm/app-real"

// javaScene is a scene whose program is the java of a JDK that is reached through a link
// (/usr/lib/jvm/app -> app-real, as /usr/lib/jvm/zulu21 is a link to zulu21-ca-amd64). The
// observation opened libjava.so of it, and the lib directory of the image has more.
func javaScene(t *testing.T) *scene {
	t.Helper()
	s := newScene(t)
	s.d.traceTxt = strings.Replace(sceneTrace, `"/usr/bin/app", ["app", "--serve"]`, `"/usr/lib/jvm/app/bin/java", ["java", "-jar", "x.jar"]`, 1)
	s.d.traceTxt += `11 openat(AT_FDCWD, "/usr/lib/jvm/app-real/lib/libjava.so", O_RDONLY) = 8` + "\n"
	s.d.exec["readlink /proc/11/exe"] = "/usr/lib/jvm/app/bin/java\n"
	s.d.exec["cat /proc/11/cmdline"] = "java\x00-jar\x00x.jar\x00"
	s.d.files["/usr/lib/jvm/app"] = entry{link: "app-real"}
	s.d.files[jdkHome] = entry{dir: true}
	s.d.files["/usr/lib/jvm/app/bin"] = entry{dir: true}
	s.d.files["/usr/lib/jvm/app/bin/java"] = entry{data: "java", mode: 0755}
	s.d.files[jdkHome+"/lib"] = entry{dir: true, names: []string{"libextnet.so", "libjava.so", "liblink.so", "jvm.cfg", "modules", "server", "server/libjvm.so", "server/classes.jsa", "sub", "sub/libdeep.so"}}
	s.d.files[jdkHome+"/lib/libextnet.so"] = entry{data: "extnet"}
	s.d.files[jdkHome+"/lib/libjava.so"] = entry{data: "java"}
	s.d.files[jdkHome+"/lib/liblink.so"] = entry{link: "libjava.so"}
	s.d.files[jdkHome+"/lib/jvm.cfg"] = entry{data: "cfg"}
	s.d.files[jdkHome+"/lib/modules"] = entry{data: "modules"}
	s.d.files[jdkHome+"/lib/server"] = entry{dir: true}
	s.d.files[jdkHome+"/lib/server/libjvm.so"] = entry{data: "jvm"}
	s.d.files[jdkHome+"/lib/server/classes.jsa"] = entry{data: "jsa"}
	s.d.files[jdkHome+"/lib/sub"] = entry{dir: true}
	s.d.files[jdkHome+"/lib/sub/libdeep.so"] = entry{data: "deep"}
	return s
}

func carriedFile(t *testing.T, sysroot, name string) bool {
	t.Helper()
	_, err := os.Lstat(filepath.Join(sysroot, filepath.FromSlash(name)))
	return err == nil
}

// The observation of Halo opened some of the .so files of the JDK, and a code path that did not run
// under docker loads another one on nanos (libextnet.so, run 46173647170). Every regular .so file
// of lib and lib/server is carried, whatever the link the home of the JDK is reached through; the
// rest of the JDK, a link, a file that is not a .so and a deeper directory are not.
func TestObserveJavaUnderALinkCarriesTheSoFilesOfTheJDK(t *testing.T) {
	s := javaScene(t)
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// the program is named through the link, as the observation was given it
	equal(t, "program", res.Program, "/usr/lib/jvm/app/bin/java")
	for _, name := range []string{"libextnet.so", "libjava.so", "server/libjvm.so"} {
		if !carriedFile(t, res.Sysroot, "usr/lib/jvm/app-real/lib/"+name) {
			t.Errorf("%s is not carried", name)
		}
	}
	for _, name := range []string{"liblink.so", "jvm.cfg", "modules", "server/classes.jsa", "sub/libdeep.so"} {
		if carriedFile(t, res.Sysroot, "usr/lib/jvm/app-real/lib/"+name) {
			t.Errorf("%s is carried", name)
		}
	}
	equal(t, "directory", res.JDKLibDir, jdkHome+"/lib")
	equal(t, "files", res.JDKLibs, 3)
	equal(t, "warnings", res.Warnings, []string(nil))
}

// A program that is not a java carries nothing of the directory it is in.
func TestObserveProgramThatIsNotJavaCarriesNoExtraLibraries(t *testing.T) {
	s := javaScene(t)
	s.d.traceTxt = strings.Replace(s.d.traceTxt, "/usr/lib/jvm/app/bin/java", "/usr/lib/jvm/app/bin/prog", 1)
	s.d.exec["readlink /proc/11/exe"] = "/usr/lib/jvm/app/bin/prog\n"
	s.d.files["/usr/lib/jvm/app/bin/prog"] = entry{data: "prog", mode: 0755}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if carriedFile(t, res.Sysroot, "usr/lib/jvm/app-real/lib/libextnet.so") {
		t.Errorf("libextnet.so is carried")
	}
	equal(t, "files", res.JDKLibs, 0)
	equal(t, "directory", res.JDKLibDir, "")
}

// A java that is not in a directory called bin is not the launcher of a JDK.
func TestObserveJavaOutsideABinDirectoryCarriesNoExtraLibraries(t *testing.T) {
	s := javaScene(t)
	s.d.traceTxt = strings.Replace(s.d.traceTxt, "/usr/lib/jvm/app/bin/java", "/usr/lib/jvm/app/sbin/java", 1)
	s.d.exec["readlink /proc/11/exe"] = "/usr/lib/jvm/app/sbin/java\n"
	s.d.files["/usr/lib/jvm/app/sbin"] = entry{dir: true}
	s.d.files["/usr/lib/jvm/app/sbin/java"] = entry{data: "java", mode: 0755}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if carriedFile(t, res.Sysroot, "usr/lib/jvm/app-real/lib/libextnet.so") {
		t.Errorf("libextnet.so is carried")
	}
	equal(t, "files", res.JDKLibs, 0)
}

func TestObserveNoJDKLibsCarriesOnlyTheOpenedOnes(t *testing.T) {
	s := javaScene(t)
	s.o.NoJDKLibs = true
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if carriedFile(t, res.Sysroot, "usr/lib/jvm/app-real/lib/libextnet.so") {
		t.Errorf("libextnet.so is carried")
	}
	if !carriedFile(t, res.Sysroot, "usr/lib/jvm/app-real/lib/libjava.so") {
		t.Errorf("libjava.so, which was opened, is not carried")
	}
	equal(t, "files", res.JDKLibs, 0)
	for _, c := range s.d.copied {
		if strings.HasPrefix(c, jdkHome+"/lib/") && c != jdkHome+"/lib/libjava.so" {
			t.Errorf("docker cp of %s", c)
		}
	}
}

// A lib that is a link is not followed, even to a directory that is there.
func TestObserveJDKLibDirectoryThatIsALinkIsNotFollowed(t *testing.T) {
	s := javaScene(t)
	old := s.d.files[jdkHome+"/lib"]
	s.d.files[jdkHome+"/lib"] = entry{link: "../../../../outside", names: old.names}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if carriedFile(t, res.Sysroot, "usr/lib/jvm/app-real/lib/libextnet.so") {
		t.Errorf("libextnet.so is carried")
	}
	equal(t, "files", res.JDKLibs, 0)
}

// A JDK whose lib has no .so file carries nothing and says nothing.
func TestObserveJDKWithoutSoFilesCarriesNothing(t *testing.T) {
	s := javaScene(t)
	s.d.files[jdkHome+"/lib"] = entry{dir: true, names: []string{"jvm.cfg", "modules"}}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "files", res.JDKLibs, 0)
	equal(t, "directory", res.JDKLibDir, "")
	equal(t, "warnings", res.Warnings, []string(nil))
}

// When the observation opened every .so file there is nothing to add, and nothing is said.
func TestObserveJDKWhoseSoFilesWereAllOpenedSaysNothing(t *testing.T) {
	s := javaScene(t)
	s.d.files[jdkHome+"/lib"] = entry{dir: true, names: []string{"libjava.so"}}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "files", res.JDKLibs, 0)
	equal(t, "directory", res.JDKLibDir, "")
}

// An image with no lib directory beside java (a JDK that was cut down) is no failure and no warning.
func TestObserveJDKWithNoLibDirectoryIsNotAWarning(t *testing.T) {
	s := javaScene(t)
	delete(s.d.files, jdkHome+"/lib")
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "files", res.JDKLibs, 0)
	equal(t, "warnings", res.Warnings, []string(nil))
}

// A directory that docker cp cannot give is a warning, and the program is still carried.
func TestObserveJDKLibDirectoryThatCannotBeListedIsAWarning(t *testing.T) {
	s := javaScene(t)
	s.d.cpErr = map[string]error{jdkHome + "/lib": fmt.Errorf("docker cp: exit status 1: the daemon is busy")}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "files", res.JDKLibs, 0)
	said := false
	for _, w := range res.Warnings {
		if strings.Contains(w, jdkHome+"/lib") && strings.Contains(w, "the .so files of the JDK could not be listed") {
			said = true
		}
	}
	if !said {
		t.Errorf("no warning: %q", res.Warnings)
	}
}

// /usr and / are not the home of a JDK: lib of them is the library directory of the system.
func TestObserveJavaOfTheSystemDirectoriesCarriesNoExtraLibraries(t *testing.T) {
	for _, c := range []struct{ java, lib string }{{"/usr/bin/java", "/usr/lib"}, {"/bin/java", "/lib"}} {
		s := newScene(t)
		s.d.traceTxt = strings.Replace(sceneTrace, `"/usr/bin/app", ["app", "--serve"]`, fmt.Sprintf(`"%s", ["java"]`, c.java), 1)
		s.d.exec["readlink /proc/11/exe"] = c.java + "\n"
		s.d.files[c.java] = entry{data: "java", mode: 0755}
		s.d.files[c.lib] = entry{dir: true, names: []string{"libz.so"}}
		s.d.files[c.lib+"/libz.so"] = entry{data: "z"}
		res, err := s.observe(t, context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if carriedFile(t, res.Sysroot, c.lib+"/libz.so") {
			t.Errorf("%s: libz.so is carried", c.java)
		}
		equal(t, c.java+" files", res.JDKLibs, 0)
	}
}

// A directory with more .so files than the cap carries the cap and says so.
func TestObserveJDKLibsAreCapped(t *testing.T) {
	s := javaScene(t)
	var names []string
	for i := 0; i < maxJDKLibs+5; i++ {
		n := fmt.Sprintf("lib%03d.so", i)
		names = append(names, n)
		s.d.files[jdkHome+"/lib/"+n] = entry{data: n}
	}
	s.d.files[jdkHome+"/lib"] = entry{dir: true, names: names}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, f := range tree(t, res.Sysroot) {
		// libjava.so was opened, and is carried whatever the cap
		if strings.HasPrefix(f, "usr/lib/jvm/app-real/lib/lib") && f != "usr/lib/jvm/app-real/lib/libjava.so" {
			n++
		}
	}
	equal(t, "carried", n, maxJDKLibs)
	equal(t, "files", res.JDKLibs, maxJDKLibs)
	if !slices.ContainsFunc(res.Warnings, func(w string) bool { return strings.Contains(w, "5 more .so files than the 200") }) {
		t.Errorf("no warning of the cap: %q", res.Warnings)
	}
}
