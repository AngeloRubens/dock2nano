package diagnose

import "testing"

const rvhUp = "info: Microsoft.Hosting.Lifetime[14]\n      Now listening on: http://[::]:8080\n"

// A peer named in upper case is still a .service peer: DNS names are not case sensitive.
func TestRVHUpperCaseServicePeerIsReported(t *testing.T) {
	got := Analyze(rvhUp + "java.net.UnknownHostException: POSTGRES.SERVICE\n")
	if len(got) != 1 || got[0].Path != "POSTGRES.SERVICE" {
		t.Errorf("the peer POSTGRES.SERVICE is not reported: %+v", got)
	}
}

// The .NET form of a failed lookup of a peer (HttpRequestException with host:port in brackets):
// the captured name is the class of the exception, a dotted name, so the marker drops the finding.
func TestRVHDotnetHttpRequestLookupOfAPeerIsReported(t *testing.T) {
	got := Analyze(rvhUp + "      System.Net.Http.HttpRequestException: Temporary failure in name resolution (db:5432)\n")
	if len(got) != 1 || got[0].Path != "db" {
		t.Errorf("the peer db is not reported: %+v", got)
	}
}

// Netty prints the name in quotes after "Failed to resolve": the rule takes "Failed" as the name,
// which counts as a peer, so an up console reports a lookup of the outside.
func TestRVHNettyLookupOfTheOutsideIsNotAPeer(t *testing.T) {
	got := Analyze(rvhUp + "io.netty.resolver.dns.DnsResolveContext$SearchDomainUnknownHostException: Failed to resolve 'updates.jenkins.io' and search domain query for configured domains failed\n")
	if len(got) != 0 {
		t.Errorf("a lookup of the outside is reported in an up console: %+v", got)
	}
}

// libpq names the host in quotes and the rule takes the word before the colon, "address".
func TestRVHLibpqLookupNamesTheHost(t *testing.T) {
	got := Analyze(rvhUp + `psycopg2.OperationalError: could not translate host name "db" to address: Temporary failure in name resolution` + "\n")
	if len(got) != 1 || got[0].Path != "db" {
		t.Errorf("the peer db is not the path: %+v", got)
	}
}

// A compose network alias may be dotted (db.internal): a peer that is up-silenced.
func TestRVHDottedPeerAliasIsReported(t *testing.T) {
	got := Analyze(rvhUp + "java.net.UnknownHostException: db.internal: Name or service not known\n")
	if len(got) != 1 || got[0].Path != "db.internal" {
		t.Errorf("the dotted peer db.internal is not reported: %+v", got)
	}
}
