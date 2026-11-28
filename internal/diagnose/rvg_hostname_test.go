package diagnose

import "testing"

// A program that is up (Open Liberty printed CWWKF0011I) and then cannot resolve the name of a
// peer service of the compose file (its database): the lookup of the peer is a real failure, and
// the advice of the hostname rule (peers are reached as <package>.service) is the one the user
// needs. The marker of readiness must not hide it.
func TestHostnameOfAPeerAfterTheProgramIsUp(t *testing.T) {
	text := "[AUDIT   ] CWWKF0011I: The defaultServer server is ready to run a smarter planet.\n" +
		"[ERROR   ] java.net.UnknownHostException: postgres: Name or service not known\n"
	got := Analyze(text)
	if len(got) != 1 || got[0].Kind != KindHostname || got[0].Path != "postgres" {
		t.Errorf("the failed lookup of the peer postgres is not reported: %+v", got)
	}
	// the same with the marker of ASP.NET and the wording of glibc
	text = "info: Microsoft.Hosting.Lifetime[14]\n      Now listening on: http://[::]:8080\n" +
		"fail: db: Temporary failure in name resolution\n"
	got = Analyze(text)
	if len(got) != 1 || got[0].Kind != KindHostname || got[0].Path != "db" {
		t.Errorf("the failed lookup of the peer db is not reported: %+v", got)
	}
}
