package jvmswap

import (
	"reflect"
	"testing"
)

func TestMajor(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want int
		ok   bool
	}{
		{"jdk-21.0.13.1+2", 21, true},
		{"jdk-21+35", 21, true},
		{"17.0.2", 17, true},
		{"1.8.0_402", 8, true},
		{"jdk8u402-b06", 8, true},
		{"11.0.x", 11, true},
		{"jdk-11.0.22+7", 11, true},
		{"\"17.0.9\"", 17, true},
		{"25", 25, true},
		{"", 0, false},
		{"latest", 0, false},
		{"7.0.1", 0, false},
		{"1.7.0_80", 0, false},
		{"jdk-", 0, false},
	} {
		got, ok := Major(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("Major(%q) = %d, %v; want %d, %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestIsJava(t *testing.T) {
	for _, tc := range []struct {
		name         string
		env, ep, cmd []string
		want         bool
	}{
		{"JAVA_HOME", []string{"PATH=/bin", "JAVA_HOME=/opt/java"}, nil, nil, true},
		{"JAVA_VERSION", []string{"JAVA_VERSION=jdk-21"}, nil, nil, true},
		{"JAVA_OPTS alone is not a mark", []string{"JAVA_OPTS=-Xmx1g"}, []string{"/app/run"}, nil, false},
		{"exec form", nil, []string{"java", "-jar", "/app.jar"}, nil, true},
		{"path to java", nil, []string{"/opt/java/openjdk/bin/java", "-jar", "x.jar"}, nil, true},
		{"sh -c exec java", nil, []string{"sh", "-c", "exec java $JAVA_OPTS -jar /a.jar"}, nil, true},
		{"command only", nil, nil, []string{"java", "-version"}, true},
		{"sh -c with a path", nil, []string{"sh", "-c", "cd /x && /usr/lib/jvm/jre/bin/java -jar a.jar"}, nil, true},
		{"javac is not java", nil, []string{"javac", "A.java"}, nil, false},
		{"a word that contains java", nil, []string{"/usr/bin/javascript-server"}, nil, false},
		{"python", []string{"PYTHON_VERSION=3.12"}, []string{"python", "app.py"}, nil, false},
		{"nothing", nil, nil, nil, false},
	} {
		if got := IsJava(tc.env, tc.ep, tc.cmd); got != tc.want {
			t.Errorf("%s: IsJava = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestBaseImage(t *testing.T) {
	if got := BaseImage(21, false); got != "eclipse-temurin:21-jre" {
		t.Errorf("got %s", got)
	}
	if got := BaseImage(8, true); got != "eclipse-temurin:8-jdk" {
		t.Errorf("got %s", got)
	}
}

func TestCandidates(t *testing.T) {
	take, skip := Candidates("/opt/camelbee",
		[]string{"sh", "-c", "exec java $JAVA_OPTS -Dquarkus.http.host=0.0.0.0 -jar /opt/camelbee/app/quarkus-run.jar"},
		[]string{"--config=/etc/app/app.conf", "/data/in"},
		[]string{"PATH=/opt/java/openjdk/bin:/usr/local/bin:/opt/camelbee/bin", "JAVA_HOME=/opt/java/openjdk", "JAVA_OPTS=-Xmx512m",
			"CAMELBEE_M2=/opt/camelbee/m2", "ORIGINS=http://localhost:8090", "WORKSPACE=/tmp/camelbee-generator", "LIBS=/usr/lib/x:/lib/y"},
		"/opt/java/openjdk")
	want := []Candidate{
		{"/opt/camelbee", "WORKDIR"},
		{"/opt/camelbee/app/quarkus-run.jar", "ENTRYPOINT"},
		{"/data/in", "CMD"},
		{"/opt/camelbee/bin", "ENV PATH"},
		{"/opt/camelbee/m2", "ENV CAMELBEE_M2"},
		{"/tmp/camelbee-generator", "ENV WORKSPACE"},
	}
	if !reflect.DeepEqual(take, want) {
		t.Errorf("take = %+v\nwant   %+v", take, want)
	}
	reasons := map[string]string{}
	for _, s := range skip {
		reasons[s.Path] = s.Reason
	}
	for _, w := range [][2]string{
		{"/etc/app/app.conf", "a system directory (/etc)"},
		{"/usr/lib/x", "a system directory (/usr)"},
		{"/lib/y", "a system directory (/lib)"},
	} {
		if reasons[w[0]] != w[1] {
			t.Errorf("skipped %s: %q, want %q (all: %v)", w[0], reasons[w[0]], w[1], reasons)
		}
	}
	if len(reasons) != 3 {
		t.Errorf("skipped %v", reasons)
	}
}

func TestCandidatesUrlAndRootAreNotPaths(t *testing.T) {
	take, skip := Candidates("/", []string{"java", "-Durl=http://host:80/x/y", "-Dpath=/"}, nil, nil, "")
	if len(take) != 0 {
		t.Errorf("take = %+v", take)
	}
	for _, s := range skip {
		if s.Path != "/" {
			t.Errorf("skipped %+v", s)
		}
	}
}

func TestOutermost(t *testing.T) {
	got := Outermost([]string{"/opt/a/b", "/opt/a", "/opt/ab", "/tmp/x", "/opt/a/b/c"})
	want := []string{"/opt/a", "/opt/ab", "/tmp/x"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// R5 of the review: a path above JAVA_HOME copies the musl JVM of the original over the
// glibc JVM of the base (both /opt/java/openjdk for eclipse-temurin alpine).
func TestAncestorOfJavaHomeIsNotCopied(t *testing.T) {
	for _, wd := range []string{"/opt", "/opt/java"} {
		take, skip := Candidates(wd, nil, nil, nil, "/opt/java/openjdk")
		for _, c := range take {
			if under("/opt/java/openjdk", c.Path) {
				t.Errorf("WORKDIR %s: %s is copied and holds JAVA_HOME", wd, c.Path)
			}
		}
		if len(skip) != 1 || skip[0].Path != wd || !skip[0].Blocks || skip[0].Reason != HoldsJavaHome {
			t.Errorf("WORKDIR %s: skipped %+v, want it named and blocking", wd, skip)
		}
	}
	// a sibling of JAVA_HOME is copied
	take, skip := Candidates("/opt/java/app", nil, nil, nil, "/opt/java/openjdk")
	if len(take) != 1 || len(skip) != 0 {
		t.Errorf("take %+v, skip %+v", take, skip)
	}
}

func TestWorkDirWithACharacterOutsideTheClassIsNotACandidate(t *testing.T) {
	take, skip := Candidates("/app\v/etc", nil, nil, nil, "")
	if len(take) != 0 || len(skip) != 1 || skip[0].Blocks {
		t.Errorf("take %+v, skip %+v", take, skip)
	}
}

func TestStartTargets(t *testing.T) {
	got := StartTargets([]string{"/usr/local/bin/start.sh"}, []string{"-cp", "/usr/share/a/lib.jar:/opt/b.jar", "-jar", "/usr/local/app/x.jar"})
	want := []string{"/usr/local/bin/start.sh", "/usr/share/a/lib.jar", "/opt/b.jar", "/usr/local/app/x.jar"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	got = StartTargets([]string{"sh", "-c", "exec java -jar /usr/share/app/a.jar --x"}, nil)
	if want := []string{"/usr/share/app/a.jar"}; !reflect.DeepEqual(got, want) {
		t.Errorf("sh -c: got %v, want %v", got, want)
	}
	if got := StartTargets([]string{"start.sh"}, nil); len(got) != 0 {
		t.Errorf("a relative program is returned: %v", got)
	}
	if Program(nil, []string{"x", "y"}) != "x" || Program([]string{"e"}, []string{"x"}) != "e" || Program(nil, nil) != "" {
		t.Error("Program")
	}
}

func TestCopyableSystem(t *testing.T) {
	for p, want := range map[string]bool{"/usr/local/bin/x": true, "/usr/share/app": true, "/usr/local": true, "/usr/bin/java": false, "/usr/lib/x": false, "/usr/localx": false, "/etc/a": false} {
		if CopyableSystem(p) != want {
			t.Errorf("CopyableSystem(%s) = %v", p, !want)
		}
	}
}

func TestMuslJava(t *testing.T) {
	if m, k := MuslJava([]byte("#!/bin/sh\n")); m || k {
		t.Errorf("a script: %v %v", m, k)
	}
	if m, k := MuslJava(nil); m || k {
		t.Errorf("nothing: %v %v", m, k)
	}
	if m, k := MuslJava(elf64("/lib/ld-musl-x86_64.so.1")); !m || !k {
		t.Errorf("a musl java: %v %v", m, k)
	}
	if m, k := MuslJava(elf64("/lib64/ld-linux-x86-64.so.2")); m || !k {
		t.Errorf("a glibc java: %v %v", m, k)
	}
	if m, k := MuslJava(elf64("/usr/glibc-compat/lib/ld-linux-x86-64.so.2")); m || !k {
		t.Errorf("a glibc java of a shim: %v %v", m, k)
	}
}

func TestTheJavaProgramIsNotACandidateWithoutJavaHome(t *testing.T) {
	take, skip := Candidates("/app", []string{"/opt/jdk/bin/java", "-jar", "/app/a.jar"}, nil, nil, "")
	if len(take) != 2 || take[0].Path != "/app" || take[1].Path != "/app/a.jar" || len(skip) != 1 || skip[0].Path != "/opt/jdk/bin/java" {
		t.Errorf("take %+v, skip %+v", take, skip)
	}
}
