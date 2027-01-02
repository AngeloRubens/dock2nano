package diagnose

import (
	"strings"
	"testing"
)

// The consoles in testdata for these cases are the console-final.txt of the rows of the runs of
// corpus.yml named below (docs/corpus-results-v3.md), copied as they are (the cassandra one is cut
// to its first six lines).
func TestRulesOnCorpusV3Consoles(t *testing.T) {
	cases := []struct {
		file, run, kind, path string
		line                  int
		repairable            bool
	}{
		{"pagefill_cassandra.txt", "48811556533 cassandra-5", KindPageFill, "", 1, false},
		{"coreclr_devfile_dotnet60.txt", "48811542412 devfile-dotnet60", KindCoreCLR, "0x80004005", 1, false},
		{"jvmerror_tomcat9.txt", "48811556533 tomcat-9-jre8", KindJVMError, "java.lang.AssertionError: Platform not recognized", 2, false},
		{"jvmerror_ofbiz.txt", "48811572399 ofbiz", KindJVMError, "java.lang.NoClassDefFoundError: org/apache/xerces/parsers/DOMParser", 3, false},
		{"erlchild_rabbitmq.txt", "48811587334 rabbitmq-management", KindErlChild, "32", 4, false},
		{"baduser_httpd.txt", "48811542412 sclorg-httpd-c9s", KindUserMissing, "default", 1, false},
		{"openfailed_nginx_unprivileged.txt", "48811556533 nginx-unprivileged-alpine", KindOpenFailed, "/var/log/nginx/error.log", 1, false},
		{"nofeatures_openliberty_kernel.txt", "48811542412 openliberty-kernel-ubi17", KindNoFeatures, "", 10, false},
		{"configmissing_quay.txt", "48811542412 quay-web", KindConfigMissing, "/quay-registry/conf/stack/config.yaml", 1, true},
		{"kernelassert_influxdb3.txt", "48811587334 influxdb3-core", KindKernelAssert, "/home/circleci/project/src/unix/exec.c:484", 11, false},
	}
	for _, c := range cases {
		t.Run(c.kind+"/"+c.file, func(t *testing.T) {
			text := fixture(t, c.file)
			got := Analyze(text)
			if len(got) != 1 {
				t.Fatalf("%d findings, want 1 (run %s): %+v", len(got), c.run, got)
			}
			f := got[0]
			if f.Kind != c.kind || f.Path != c.path || f.Line != c.line || f.Repairable != c.repairable {
				t.Errorf("finding %s path %q line %d repairable %v, want %s %q %d %v", f.Kind, f.Path, f.Line, f.Repairable, c.kind, c.path, c.line, c.repairable)
			}
			if want := strings.TrimRight(lineOf(text, c.line), "\r"); f.Evidence != want {
				t.Errorf("evidence %q, want %q", f.Evidence, want)
			}
			if f.Meaning == "" || f.Advice == "" {
				t.Errorf("meaning %q and advice %q must both be set", f.Meaning, f.Advice)
			}
		})
	}
}

// The advice of jvmerror depends on the class: a missing class says to run with --exercise, another error does not.
func TestJVMErrorAdviceByClass(t *testing.T) {
	ofbiz := Analyze(fixture(t, "jvmerror_ofbiz.txt"))
	tomcat := Analyze(fixture(t, "jvmerror_tomcat9.txt"))
	if len(ofbiz) != 1 || len(tomcat) != 1 {
		t.Fatalf("%+v %+v", ofbiz, tomcat)
	}
	if !strings.Contains(ofbiz[0].Advice, "--exercise") || strings.Contains(tomcat[0].Advice, "--exercise") || !strings.Contains(tomcat[0].Advice, "Platform not recognized") {
		t.Errorf("ofbiz advice %q, tomcat advice %q", ofbiz[0].Advice, tomcat[0].Advice)
	}
	if !strings.Contains(tomcat[0].Advice, `"uname": {"sysname": "Linux"}`) {
		t.Errorf("tomcat advice does not name the setting: %q", tomcat[0].Advice)
	}
}

// The ofbiz row was a class path cut at 4096 bytes: the advice says so and does not present it as
// a jar that was never loaded.
func TestJVMErrorAdviceSaysTheOfbizClassPathWasCut(t *testing.T) {
	got := Analyze(fixture(t, "jvmerror_ofbiz.txt"))
	if len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	if !strings.Contains(got[0].Advice, "cut at 4096 bytes") || strings.Contains(got[0].Advice, "Seen in the ofbiz row") {
		t.Errorf("advice %q", got[0].Advice)
	}
}

// A JDK 8 that fails in a static initializer prints the AssertionError as the cause.
func TestJVMErrorPlatformAsCauseOfInitializerError(t *testing.T) {
	head := "Exception in thread \"main\" java.lang.ExceptionInInitializerError\n\tat A.main(A.java:1)\n"
	cause := "Caused by: java.lang.AssertionError: Platform not recognized\n\tat B.f(B.java:2)\n"
	got := Analyze(head + cause)
	if len(got) != 1 || !strings.Contains(got[0].Advice, `"uname": {"sysname": "Linux"}`) {
		t.Errorf("%+v", got)
	}
	// the cause of another thread's exception is not taken
	other := head + "Exception in thread \"t2\" java.lang.RuntimeException\n" + cause
	for _, f := range Analyze(other) {
		if strings.Contains(f.Advice, "uname") {
			t.Errorf("cause of another exception: %+v", f)
		}
	}
}

// spring-petclinic-angular, run 48811572399: the first line is the open of the error log, the second
// the lookup of the user: two findings.
func TestNginxLogAndUserAreTwoFindings(t *testing.T) {
	got := Analyze(fixture(t, "nginx_getpwnam_petclinic.txt"))
	if len(got) != 2 || got[0].Kind != KindOpenFailed || got[0].Line != 1 || got[1].Kind != KindUserMissing || got[1].Path != "nginx" || got[1].Line != 2 {
		t.Errorf("%+v", got)
	}
}

// The failed memory of the .NET runtime stays dotnetmemory: coreclr does not add a second finding.
func TestCoreCLRDoesNotRepeatDotnetMemory(t *testing.T) {
	got := Analyze(fixture(t, "dotnetmemory_n9.txt"))
	if len(got) != 1 || got[0].Kind != KindDotnetMem {
		t.Errorf("%+v", got)
	}
}

// Consoles that only show a program that started, or the lines of the guest, give no finding.
func TestCorpusV3ConsolesWithoutFailure(t *testing.T) {
	for _, name := range []string{"networkonly_mosquitto.txt", "output_wordpress_apache.txt"} {
		if got := Analyze(fixture(t, name)); len(got) != 0 {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestClassify(t *testing.T) {
	for _, c := range []struct{ name, text, want string }{
		{"empty text", "", ConsoleEmpty},
		{"white space", "\n  \r\n\t\n", ConsoleEmpty},
		// mosquitto-alpine, run 48811542412: the two network lines of the guest and nothing else
		{"network only", fixture(t, "networkonly_mosquitto.txt"), ConsoleNetwork},
		// wordpress-apache, run 48811587334: a line of apache besides the network lines
		{"output", fixture(t, "output_wordpress_apache.txt"), ConsoleOutput},
		{"output of a failure", fixture(t, "baduser_httpd.txt"), ConsoleOutput},
	} {
		if got := Classify(c.text); got != c.want {
			t.Errorf("%s: Classify = %q, want %q", c.name, got, c.want)
		}
	}
}
