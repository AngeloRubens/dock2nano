package diagnose

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fixture reads a console that was copied (and trimmed) from a real run; see the names of the
// files in testdata.
func fixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// lineOf returns the n-th line (from 1) of the text, as it is.
func lineOf(text string, n int) string {
	return strings.Split(text, "\n")[n-1]
}

func TestRulesOnRealConsoles(t *testing.T) {
	cases := []struct {
		file, kind, path string
		line             int
		repairable       bool
	}{
		{"sharedlib_payara.txt", KindSharedLib, "libjli.so", 1, true},
		{"missingfile_keycloak.txt", KindMissingFile, "/opt/keycloak/lib/lib/main/io.micrometer.micrometer-commons-1.17.1.jar", 11, true},
		{"jdklib_halo.txt", KindJDKLib, "/opt/java/openjdk/lib/libextnet.so", 21, true},
		{"noprocess_sonarqube.txt", KindNoProcess, "", 16, false},
		{"noprocess_glassfish.txt", KindNoProcess, "", 18, false},
		{"kernelcrash_wildfly.txt", KindKernelCrash, "", 4, false},
		{"signal11_aspnet.txt", KindSignal11, "", 2, false},
		{"dotnetmemory_n9.txt", KindDotnetMem, "", 1, false},
		{"hostname_wildfly.txt", KindHostname, "192-168-33-228", 5, false},
		{"noboot_ops.txt", KindNoBoot, "", 4, false},
		{"noprocess_httpbin.txt", KindNoProcess, "", 17, false},
		{"gofork_syncthing.txt", KindGoFork, "/bin/syncthing", 1, false},
		{"gofork_shlink.txt", KindGoFork, "/usr/local/bin/php", 4, false},
		{"configmissing_glance.txt", KindConfigMissing, "/app/config/glance.yml", 1, true},
		{"envinvalid_reactiveresume.txt", KindEnvInvalid, "APP_URL,DATABASE_URL,AUTH_SECRET", 1, false},
		{"noboot_mac_gitea.txt", KindNoBoot, "", 9, false},
	}
	for _, c := range cases {
		t.Run(c.kind+"/"+c.file, func(t *testing.T) {
			text := fixture(t, c.file)
			got := Analyze(text)
			if len(got) != 1 {
				t.Fatalf("%d findings, want 1: %+v", len(got), got)
			}
			f := got[0]
			if f.Kind != c.kind || f.Path != c.path || f.Line != c.line || f.Repairable != c.repairable {
				t.Errorf("finding %s path %q line %d repairable %v, want %s %q %d %v", f.Kind, f.Path, f.Line, f.Repairable, c.kind, c.path, c.line, c.repairable)
			}
			if f.Evidence != lineOf(text, c.line) {
				t.Errorf("evidence %q, want the line %d of the console, %q", f.Evidence, c.line, lineOf(text, c.line))
			}
			if f.Meaning == "" || f.Advice == "" {
				t.Errorf("meaning %q and advice %q must both be set", f.Meaning, f.Advice)
			}
		})
	}
}

func TestHealthyConsolesGiveNoFinding(t *testing.T) {
	for _, name := range []string{"healthy_keycloak.txt", "healthy_openliberty.txt", "healthy_aspnet.txt", "healthy_jenkins.txt", "healthy_openliberty_kc.txt"} {
		if got := Analyze(fixture(t, name)); len(got) != 0 {
			t.Errorf("%s: %d findings, want 0: %+v", name, len(got), got)
		}
	}
	if got := Analyze(""); len(got) != 0 {
		t.Errorf("empty console: %+v", got)
	}
}

func TestSharedLibName(t *testing.T) {
	got := Analyze("/usr/bin/foo: error while loading shared libraries: libz.so.1: cannot open shared object file: No such file or directory\n")
	if len(got) != 1 || got[0].Path != "libz.so.1" {
		t.Fatalf("%+v", got)
	}
	// another error of the loader is not this one
	got = Analyze("error while loading shared libraries: libz.so.1: wrong ELF class: ELFCLASS32\n")
	if len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}

func TestMissingFileSecondWording(t *testing.T) {
	line := "Caused by: java.io.FileNotFoundException: /etc/app/app.conf (No such file or directory)"
	got := Analyze("start\n" + line + "\n")
	if len(got) != 1 || got[0].Kind != KindMissingFile || got[0].Path != "/etc/app/app.conf" || got[0].Evidence != line || got[0].Line != 2 {
		t.Fatalf("%+v", got)
	}
	// a path that is not absolute is not carried by a path of the image
	if got := Analyze("java.nio.file.NoSuchFileException: conf/app.yml\n"); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}

func TestOneFindingForARepeatedFailure(t *testing.T) {
	line := "java.lang.UnsatisfiedLinkError: no extnet in system library path: /opt/java/openjdk/lib"
	got := Analyze(line + "\nx\n" + line + "\n")
	if len(got) != 1 || got[0].Line != 1 {
		t.Fatalf("%+v", got)
	}
	// two different paths are two findings, in the order of their lines
	got = Analyze("java.nio.file.NoSuchFileException: /b\njava.nio.file.NoSuchFileException: /a\n")
	if len(got) != 2 || got[0].Path != "/b" || got[1].Path != "/a" {
		t.Fatalf("%+v", got)
	}
}

func TestJDKLibPath(t *testing.T) {
	got := Analyze("java.lang.UnsatisfiedLinkError: no net in system library path: /usr/lib/jvm/x/lib/\n")
	if len(got) != 1 || got[0].Path != "/usr/lib/jvm/x/lib/libnet.so" {
		t.Fatalf("%+v", got)
	}
	if !strings.Contains(got[0].Advice, "halo") {
		t.Errorf("the advice does not point to the halo section: %s", got[0].Advice)
	}
}

func TestNoProcessWordings(t *testing.T) {
	for _, l := range []string{
		"OSError: [Errno 38] Function not implemented",
		"java.io.IOException: Cannot run program \"/bin/x\": error=2",
		"posix_spawn failed, error: 38 (Function not implemented)",
	} {
		got := Analyze("a\n" + l + "\n")
		if len(got) != 1 || got[0].Kind != KindNoProcess || got[0].Evidence != l || got[0].Line != 2 {
			t.Errorf("%q: %+v", l, got)
		}
	}
	if got := Analyze("OSError: [Errno 2] No such file or directory\n"); len(got) != 0 {
		t.Errorf("%+v", got)
	}
}

func TestNoProcessAdviceNamesWhatTheToolKnows(t *testing.T) {
	got := Analyze(fixture(t, "noprocess_sonarqube.txt"))
	if len(got) != 1 {
		t.Fatal(got)
	}
	for _, w := range []string{"--command", "gunicorn", "jvm passed over", "SonarQube", "GlassFish"} {
		if !strings.Contains(got[0].Advice+got[0].Meaning, w) {
			t.Errorf("advice and meaning do not mention %q", w)
		}
	}
}

func TestKernelCrashNeedsTheWholePicture(t *testing.T) {
	text := fixture(t, "kernelcrash_wildfly.txt")
	// a page fault of a thread is not this crash
	if got := Analyze(strings.Replace(text, "(General protection fault)", "(Page fault)", 1)); len(got) != 0 {
		t.Errorf("%+v", got)
	}
	// without the line "no fault handler"
	if got := Analyze(strings.Replace(text, "no fault handler", "fault handler", 1)); len(got) != 0 {
		t.Errorf("%+v", got)
	}
	// without "type: kernel"
	if got := Analyze(strings.Replace(text, "type: kernel", "type: thread", 1)); len(got) != 0 {
		t.Errorf("%+v", got)
	}
	got := Analyze(text)
	if len(got) != 1 || !strings.Contains(got[0].Advice, "A program that is a shell script") || !strings.Contains(got[0].Advice, "launcher passed over") {
		t.Errorf("%+v", got)
	}
}

func TestSignal11(t *testing.T) {
	text := fixture(t, "signal11_aspnet.txt")
	// a program that printed "Now listening" and went on is not this failure
	if got := Analyze(text + "      Now listening on: http://[::]:8080\n"); len(got) != 0 {
		t.Errorf("%+v", got)
	}
	// signal 11 with no page fault
	if got := Analyze(strings.Replace(text, "(Page fault)", "(Other)", 1)); len(got) != 0 {
		t.Errorf("%+v", got)
	}
	got := Analyze(text)
	if len(got) != 1 || !strings.Contains(got[0].Advice, ".NET program stops with signal 11") {
		t.Errorf("%+v", got)
	}
}

func TestDotnetMemoryNeedsTheMessage(t *testing.T) {
	text := fixture(t, "dotnetmemory_n9.txt")
	// without the memory message the failure of the runtime is the coreclr finding, not dotnetmemory
	if got := Analyze(strings.Replace(text, "Out Of Memory", "Bad image", 1)); len(got) != 1 || got[0].Kind != KindCoreCLR {
		t.Errorf("%+v", got)
	}
	got := Analyze(text)
	if len(got) != 1 || got[0].Kind != KindDotnetMem || !strings.Contains(got[0].Advice, "memory") {
		t.Errorf("%+v", got)
	}
}

func TestHostname(t *testing.T) {
	got := Analyze(fixture(t, "hostname_wildfly.txt"))
	if len(got) != 1 || !strings.Contains(got[0].Advice, "/etc/hostname") || !strings.Contains(got[0].Advice, "\"hostname\"") {
		t.Fatalf("%+v", got)
	}
	// the name of another host
	l := "java.net.UnknownHostException: db.service: Temporary failure in name resolution"
	got = Analyze(l + "\n")
	if len(got) != 1 || got[0].Path != "db.service" || !strings.Contains(got[0].Advice, "<package>.service") {
		t.Fatalf("%+v", got)
	}
	l = "socket.gaierror: redis: Temporary failure in name resolution"
	got = Analyze(l + "\n")
	if len(got) != 1 || got[0].Path != "redis" || got[0].Evidence != l {
		t.Fatalf("%+v", got)
	}
	// no host name in the line: nothing to say
	if got := Analyze("Temporary failure in name resolution\n"); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}

func TestNoBootNeedsAnEmptyConsole(t *testing.T) {
	// ops printed "ip timeout" and the guest printed something: the guest's lines are read
	if got := Analyze(fixture(t, "noboot_ops.txt") + "some line of the guest\n"); len(got) != 0 {
		t.Errorf("%+v", got)
	}
	if got := Analyze("spawning instance..\n"); len(got) != 0 {
		t.Errorf("%+v", got)
	}
	got := Analyze(fixture(t, "noboot_ops.txt"))
	if len(got) != 1 || !strings.Contains(got[0].Advice, "kvm") || !strings.Contains(got[0].Advice, "nanos") {
		t.Errorf("%+v", got)
	}
	// the ip timeout of the releases is a bug of ops: the advice names them
	if len(got) == 1 && (!strings.Contains(got[0].Advice, "0.1.47 and earlier") || !strings.Contains(got[0].Advice, "an octet after the first with a leading zero")) {
		t.Errorf("advice %q", got[0].Advice)
	}
	// the file holds only lines of ops: the rule must not claim that the guest printed nothing
	if strings.Contains(got[0].Meaning, "printed nothing") || !strings.Contains(got[0].Meaning, "only lines of ops") || !strings.Contains(got[0].Advice, "ops instance logs") {
		t.Errorf("meaning %q, advice %q", got[0].Meaning, got[0].Advice)
	}
}

func TestCRLFConsole(t *testing.T) {
	got := Analyze(strings.ReplaceAll(fixture(t, "sharedlib_payara.txt"), "\n", "\r\n"))
	if len(got) != 1 || strings.Contains(got[0].Evidence, "\r") {
		t.Errorf("%+v", got)
	}
}

func TestFindingsAreInLineOrder(t *testing.T) {
	got := Analyze("Cannot run program \"x\"\njava.nio.file.NoSuchFileException: /a\n")
	if len(got) != 2 || got[0].Kind != KindNoProcess || got[1].Kind != KindMissingFile {
		t.Fatalf("%+v", got)
	}
}

func TestGunicornNoteInNoProcess(t *testing.T) {
	text := fixture(t, "noprocess_httpbin.txt")
	got := Analyze(text)
	if len(got) != 1 || !strings.Contains(got[0].Advice, "Observed in this console: gunicorn started with the worker class gevent") {
		t.Fatalf("%+v", got)
	}
	// without the banner of gunicorn the console is not about gunicorn
	got = Analyze(strings.Replace(text, "Starting gunicorn", "Starting server", 1))
	if len(got) != 1 || strings.Contains(got[0].Advice, "Observed in this console") {
		t.Errorf("%+v", got)
	}
	// the other consoles of this kind have no such note
	got = Analyze(fixture(t, "noprocess_sonarqube.txt"))
	if len(got) != 1 || strings.Contains(got[0].Advice, "Observed in this console") {
		t.Errorf("%+v", got)
	}
	// a banner and no worker class line: the note does not name a class
	got = Analyze(strings.Replace(text, "Using worker: gevent", "Using nothing", 1))
	if len(got) != 1 || !strings.Contains(got[0].Advice, "Observed in this console: gunicorn started, and") {
		t.Errorf("%+v", got)
	}
}

func TestGoFork(t *testing.T) {
	text := fixture(t, "gofork_syncthing.txt")
	// syncthing repeats the line every 20 seconds: one finding, at the first line
	got := Analyze(text + "x\n" + text)
	if len(got) != 1 || got[0].Line != 1 || got[0].Path != "/bin/syncthing" {
		t.Fatalf("%+v", got)
	}
	// two programs are two findings
	got = Analyze("fork/exec /bin/a: function not implemented\nfork/exec /bin/b: function not implemented\n")
	if len(got) != 2 || got[0].Path != "/bin/a" || got[1].Path != "/bin/b" {
		t.Fatalf("%+v", got)
	}
	// another error of exec is not this one: the program is missing, the guest has a fork
	if got := Analyze("fork/exec /bin/a: no such file or directory\n"); len(got) != 0 {
		t.Errorf("%+v", got)
	}
	// the Go wording needs the program
	if got := Analyze("fork/exec : function not implemented\n"); len(got) != 0 {
		t.Errorf("%+v", got)
	}
	got = Analyze(fixture(t, "gofork_shlink.txt"))
	if len(got) != 1 || !strings.Contains(got[0].Advice, "single_process") || !strings.Contains(got[0].Meaning, "No fork") {
		t.Errorf("%+v", got)
	}
}

// the advice does not say that no single-process setting of syncthing was tried: STNORESTART=1 and
// --no-restart were, and did not work (docs/limits.md)
func TestGoForkAdviceSaysWhatWasTriedForSyncthing(t *testing.T) {
	got := Analyze(fixture(t, "gofork_syncthing.txt"))
	if len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	a := got[0].Advice
	if !strings.Contains(a, "STNORESTART=1") || !strings.Contains(a, "--no-restart") || strings.Contains(a, "of syncthing or of the RoadRunner of shlink was tried") {
		t.Errorf("%s", a)
	}
}

func TestConfigMissing(t *testing.T) {
	text := fixture(t, "configmissing_glance.txt")
	got := Analyze(text)
	if len(got) != 1 || !strings.Contains(got[0].Advice, "bind mount") || !strings.Contains(got[0].Advice, "volumes[N]") || !strings.Contains(got[0].Advice, "-f") {
		t.Fatalf("%+v", got)
	}
	// a line that only says open: the guest prints it for its own log file in a console that works
	if got := Analyze("\x1b[31mopen /tmp/coredns.log: no such file or directory\x1b[0m\n"); len(got) != 0 {
		t.Errorf("%+v", got)
	}
	// a path that is not absolute is not a path of the image
	if got := Analyze("parsing config: open config/app.yml: no such file or directory\n"); len(got) != 0 {
		t.Errorf("%+v", got)
	}
	// another error of open
	if got := Analyze(strings.Replace(text, "no such file or directory", "permission denied", 1)); len(got) != 0 {
		t.Errorf("%+v", got)
	}
	// the same path twice is one finding, another path is another
	got = Analyze(text + "x: open /b: no such file or directory\n" + text)
	if len(got) != 2 || got[0].Path != "/app/config/glance.yml" || got[1].Path != "/b" {
		t.Errorf("%+v", got)
	}
}

func TestEnvInvalid(t *testing.T) {
	text := fixture(t, "envinvalid_reactiveresume.txt")
	got := Analyze(text)
	if len(got) != 1 || !strings.Contains(got[0].Meaning, "(APP_URL, DATABASE_URL, AUTH_SECRET)") || !strings.Contains(got[0].Advice, "-f") {
		t.Fatalf("%+v", got)
	}
	// the lines after the list are not names of the list
	got = Analyze(text + "  path: [ 'LATER' ]\n")
	if len(got) != 1 || got[0].Path != "APP_URL,DATABASE_URL,AUTH_SECRET" {
		t.Errorf("%+v", got)
	}
	// the Error line alone, with no list, is not read
	if got := Analyze("Error: Invalid environment variables\n"); len(got) != 0 {
		t.Errorf("%+v", got)
	}
	// a list with no name is still reported, with no name
	got = Analyze("Invalid environment variables: [\n]\n")
	if len(got) != 1 || got[0].Path != "" || strings.Contains(got[0].Meaning, "()") {
		t.Errorf("%+v", got)
	}
}

func TestNoBootWithMacLines(t *testing.T) {
	text := fixture(t, "noboot_mac_gitea.txt")
	// the lines about the mac are lines of ops: the file is a noboot at the ip timeout
	if got := Analyze(text); len(got) != 1 || got[0].Kind != KindNoBoot || got[0].Line != 9 {
		t.Errorf("%+v", got)
	}
	// a line of the guest: its lines are read
	if got := Analyze(text + "some line of the guest\n"); len(got) != 0 {
		t.Errorf("%+v", got)
	}
	// the lines about the address alone, with no ip timeout, are not a failure
	if got := Analyze(strings.Replace(text, "ip timeout", "", 1)); len(got) != 0 {
		t.Errorf("%+v", got)
	}
	// without the two lines about the mac the console has lines that are not ops noise
	if got := Analyze(strings.ReplaceAll(text, "mac is an empty string", "the guest says hello")); len(got) != 0 {
		t.Errorf("%+v", got)
	}
}
