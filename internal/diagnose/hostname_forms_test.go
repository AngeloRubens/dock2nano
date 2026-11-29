package diagnose

import (
	"os"
	"testing"
)

const upConsole = "info: Microsoft.Hosting.Lifetime[14]\n      Now listening on: http://[::]:8080\n"

// A peer named in upper case is still a .service peer: DNS names are not case sensitive.
func TestUpperCaseServicePeerIsReported(t *testing.T) {
	got := Analyze(upConsole + "java.net.UnknownHostException: POSTGRES.SERVICE\n")
	if len(got) != 1 || got[0].Path != "POSTGRES.SERVICE" {
		t.Errorf("the peer POSTGRES.SERVICE is not reported: %+v", got)
	}
}

// The .NET form of a failed lookup of a peer (HttpRequestException with host:port in brackets).
// The wording is from the source of the library, not from a CI console. The name is the host in
// the brackets, not the class of the exception (a dotted name, which the marker would drop).
func TestDotnetHttpRequestLookupOfAPeerIsReported(t *testing.T) {
	got := Analyze(upConsole + "      System.Net.Http.HttpRequestException: Temporary failure in name resolution (db:5432)\n")
	if len(got) != 1 || got[0].Path != "db" {
		t.Errorf("the peer db is not reported: %+v", got)
	}
}

// Netty prints the name in quotes after "Failed to resolve". The wording is from the source of
// Netty (DnsResolveContext), not from a CI console: the jenkins console on disk has only the
// UnknownHostException line. The name is dotted and of the outside, so an up console is silent;
// without the marker it is reported with its own name, not with the word "Failed".
func TestNettyLookupOfTheOutsideIsNotAPeer(t *testing.T) {
	line := "io.netty.resolver.dns.DnsResolveContext$SearchDomainUnknownHostException: Failed to resolve 'updates.jenkins.io' and search domain query for configured domains failed as well: [example.com]\n"
	if got := Analyze(upConsole + line); len(got) != 0 {
		t.Errorf("a lookup of the outside is reported in an up console: %+v", got)
	}
	got := Analyze(line)
	if len(got) != 1 || got[0].Path != "updates.jenkins.io" {
		t.Errorf("without a marker the name is not the host: %+v", got)
	}
}

// libpq names the host in quotes: the name is the host, not the word before the colon. The wording
// is from the documentation of the library, not from a CI console.
func TestLibpqLookupNamesTheHost(t *testing.T) {
	got := Analyze(upConsole + `psycopg2.OperationalError: could not translate host name "db" to address: Temporary failure in name resolution` + "\n")
	if len(got) != 1 || got[0].Path != "db" {
		t.Errorf("the peer db is not the path: %+v", got)
	}
}

// A peer reached by a dotted alias that does not end in .service (db.internal) is taken for a
// name of the outside: reported when the console is not up, dropped when it is (docs/diagnose.md).
func TestDottedPeerAliasIsDroppedWhenTheConsoleIsUp(t *testing.T) {
	line := "java.net.UnknownHostException: db.internal: Name or service not known\n"
	if got := Analyze(upConsole + line); len(got) != 0 {
		t.Errorf("the dotted alias is reported in an up console: %+v", got)
	}
	got := Analyze(line)
	if len(got) != 1 || got[0].Path != "db.internal" {
		t.Errorf("without a marker the dotted alias is not reported: %+v", got)
	}
}

// The real consoles on disk: jenkins and Open Liberty are up and stay silent, wildfly (the name
// of the machine, no marker) still reports.
func TestRealConsolesKeepTheirHostnameResult(t *testing.T) {
	for name, want := range map[string]int{"healthy_jenkins.txt": 0, "healthy_openliberty_kc.txt": 0, "hostname_wildfly.txt": 1} {
		b, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, f := range Analyze(string(b)) {
			if f.Kind == KindHostname {
				n++
			}
		}
		if n != want {
			t.Errorf("%s: %d hostname findings, want %d", name, n, want)
		}
	}
}
