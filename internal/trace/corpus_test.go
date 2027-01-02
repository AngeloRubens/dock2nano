package trace

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// corpusRow is one real trace and the program the choice must give for it. The traces in
// testdata/corpus are what strace wrote in the observation of a real image (see
// testdata/corpus/README.md and docs/corpus.md), reduced by scripts/reduce-trace.py to the lines the
// choice reads. The expected values come from the package.manifest and the report of the CI row, not
// from what the code returns: the README names the evidence of each row.
type corpusRow struct {
	// name is the row and the name of the file in testdata/corpus, without ".strace"
	name string

	// pid, path and argv0 are the process, the path execve was given and the argv[0] of the program
	pid, path, argv0 string

	// scripts are the shell scripts that the choice is made again below, in the order of the rounds
	// of observe: the first is what FinalExecScripts gives, and each one is replaced by what runs
	// below it. The list is empty for a row whose first choice is the program.
	scripts []string
}

var corpus = []corpusRow{
	// the shell script of WildFly starts the JVM as a child: the script is replaced by it
	{name: "wildfly-ja", pid: "92", path: "/opt/java/openjdk/bin/java", argv0: "/opt/java/openjdk/bin/java", scripts: []string{"/opt/jboss/wildfly/bin/standalone.sh"}},
	{name: "wildfly-wf", pid: "92", path: "/opt/java/openjdk/bin/java", argv0: "/opt/java/openjdk/bin/java", scripts: []string{"/opt/jboss/wildfly/bin/standalone.sh"}},
	// no script in front of the JVM: the first choice is the program
	{name: "wildfly-a5", pid: "9", path: "/opt/java/openjdk/bin/java", argv0: "/opt/java/openjdk/bin/java"},
	{name: "wildfly-hn-a", pid: "9", path: "/opt/java/openjdk/bin/java", argv0: "/opt/java/openjdk/bin/java"},
	{name: "wildfly-bm-a", pid: "8", path: "/opt/java/openjdk/bin/java", argv0: "/opt/java/openjdk/bin/java"},
	// the command line client of GlassFish starts the server as a second JVM: the second one
	{name: "glassfish-a", pid: "49", path: "/opt/java/openjdk/bin/java", argv0: "/opt/java/openjdk/bin/java"},
	{name: "glassfish-b", pid: "47", path: "/opt/java/openjdk/bin/java", argv0: "/opt/java/openjdk/bin/java"},
	// tini, then a shell script, then the JVM
	{name: "payara-a", pid: "15", path: "/usr/lib/jvm/zulu21/bin/java", argv0: "/usr/lib/jvm/zulu21/bin/java", scripts: []string{"/opt/payara/scripts/entrypoint.sh"}},
	{name: "payara-b", pid: "15", path: "/usr/lib/jvm/zulu21/bin/java", argv0: "/usr/lib/jvm/zulu21/bin/java", scripts: []string{"/opt/payara/scripts/entrypoint.sh"}},
	// the script that stopped before it started the server
	{name: "activemq", pid: "9", path: "/usr/local/bin/entrypoint.sh", argv0: "/usr/local/bin/entrypoint.sh"},
	{name: "keycloak", pid: "9", path: "/usr/bin/java", argv0: "java"},
	{name: "keycloak-b", pid: "9", path: "/usr/bin/java", argv0: "java"},
	{name: "halo-a", pid: "9", path: "/opt/java/openjdk/bin/java", argv0: "java"},
	{name: "halo", pid: "9", path: "/opt/java/openjdk/bin/java", argv0: "java"},
	{name: "openliberty-ja", pid: "9", path: "/opt/java/openjdk/bin/java", argv0: "/opt/java/openjdk/bin/java"},
	{name: "openliberty-a", pid: "9", path: "/opt/java/openjdk/bin/java", argv0: "/opt/java/openjdk/bin/java"},
	{name: "openliberty-kc", pid: "9", path: "/opt/java/openjdk/bin/java", argv0: "/opt/java/openjdk/bin/java"},
	{name: "tomee-a", pid: "9", path: "/opt/java/openjdk/bin/java", argv0: "/opt/java/openjdk/bin/java"},
	{name: "tomee-b", pid: "9", path: "/opt/java/openjdk/bin/java", argv0: "/opt/java/openjdk/bin/java"},
	{name: "tomcat", pid: "9", path: "/opt/java/openjdk/bin/java", argv0: "/opt/java/openjdk/bin/java"},
	// tini, then the script of the image, which executed the JVM in its own process
	{name: "jenkins", pid: "10", path: "/opt/java/openjdk/bin/java", argv0: "java"},
	{name: "helidon-se", pid: "9", path: "/usr/java/jdk-21/bin/java", argv0: "java"},
	{name: "helidon-t", pid: "10", path: "/usr/java/jdk-21/bin/java", argv0: "java"},
	{name: "petclinic-t", pid: "9", path: "/opt/java/openjdk/bin/java", argv0: "java"},
	{name: "hapi-fhir", pid: "9", path: "/usr/bin/java", argv0: "java"},
	// the application JVM starts other JVMs (Elasticsearch) and is not passed over
	{name: "sonarqube-ja", pid: "10", path: "/opt/java/openjdk/bin/java", argv0: "/opt/java/openjdk/bin/java"},
	{name: "sonarqube-a", pid: "9", path: "/opt/java/openjdk/bin/java", argv0: "/opt/java/openjdk/bin/java"},
	// the path is what execve was given: a relative one, which observe resolves against the directory
	{name: "aspnet-dll-a", pid: "9", path: "./AspNetCoreRazorApp", argv0: "./AspNetCoreRazorApp"},
	{name: "aspnet-hn-b", pid: "9", path: "./AspNetCoreRazorApp", argv0: "./AspNetCoreRazorApp"},
	{name: "aspnet-hn-a-x2", pid: "9", path: "./AspNetCoreRazorApp", argv0: "./AspNetCoreRazorApp"},
	{name: "aspnet-gc-a", pid: "9", path: "./AspNetCoreRazorApp", argv0: "./AspNetCoreRazorApp"},
	{name: "aspnet-allof-a", pid: "10", path: "./AspNetCoreRazorApp", argv0: "./AspNetCoreRazorApp"},
	{name: "btcpay-allof", pid: "9", path: "/usr/bin/dotnet", argv0: "dotnet"},
	{name: "nop-wx0", pid: "9", path: "/usr/bin/dotnet", argv0: "dotnet"},
	{name: "eshop-wx0", pid: "9", path: "/usr/bin/dotnet", argv0: "dotnet"},
}

// TestCorpus makes the choice of the program on the real traces as observe does for a shell script
// that it replaced: FinalExecScripts, then for each script FinalExecBelow with the script added to
// the map. A change of a rule that changes the choice on another real image fails the row of it.
func TestCorpus(t *testing.T) {
	for _, row := range corpus {
		t.Run(row.name, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("testdata", "corpus", row.name+".strace"))
			if err != nil {
				t.Fatal(err)
			}
			final, found := FinalExecScripts(raw, nil)
			if !found {
				t.Fatal("no program found in the trace")
			}
			shellScripts := map[string]bool{}
			for round, script := range row.scripts {
				if final.Path != script {
					t.Fatalf("round %d: the choice is %s (pid %s, argv %q), the script %s was expected", round, final.Path, final.Pid, final.Argv, script)
				}
				shellScripts[script] = true
				next, replaced := FinalExecBelow(raw, final.Pid, shellScripts, len(final.PassedOver) > 0)
				if !replaced {
					t.Fatalf("round %d: nothing runs below the script %s (pid %s), the choice would keep it", round, script, final.Pid)
				}
				// observe merges what the earlier choice passed over into the next one (its lines
				// "what the first choice passed over and left beside the program stays so"), and
				// asks the next round with the merged list: the same is done here
				next.PassedOver = append(slices.Clone(final.PassedOver), next.PassedOver...)
				final = next
			}
			var argv0 string
			if len(final.Argv) > 0 {
				argv0 = final.Argv[0]
			}
			if final.Pid != row.pid || final.Path != row.path || argv0 != row.argv0 {
				t.Errorf("the choice is pid %s, path %s, argv[0] %q (argv %q); expected pid %s, path %s, argv[0] %q", final.Pid, final.Path, argv0, final.Argv, row.pid, row.path, row.argv0)
			}
		})
	}
}

// TestCorpusFilesAndRowsAgree fails on a trace in testdata/corpus that has no row in the table
// and on a row that has no trace, so that a file added or removed is not left out of TestCorpus
// in silence. The README of the directory counts 35.
func TestCorpusFilesAndRowsAgree(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "corpus", "*.strace"))
	if err != nil {
		t.Fatal(err)
	}
	onDisk := map[string]bool{}
	for _, f := range files {
		onDisk[strings.TrimSuffix(filepath.Base(f), ".strace")] = true
	}
	inTable := map[string]bool{}
	for _, row := range corpus {
		if inTable[row.name] {
			t.Errorf("the row %s is twice in the table", row.name)
		}
		inTable[row.name] = true
		if !onDisk[row.name] {
			t.Errorf("the row %s has no file %s.strace", row.name, row.name)
		}
	}
	for name := range onDisk {
		if !inTable[name] {
			t.Errorf("the trace %s.strace has no row in the table", name)
		}
	}
}
