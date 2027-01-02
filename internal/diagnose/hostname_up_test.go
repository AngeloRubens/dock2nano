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
	// the same with the marker of ASP.NET and the wording of the HttpRequestException (from the
	// source of the library, not from a CI console). The real lookup failure of .NET on disk
	// (System.Net.Sockets.SocketException (00000001, 11): Resource temporarily unavailable, in the
	// console of aspnet-dll-a) carries no name, and is therefore NOT covered by the rule.
	text = "info: Microsoft.Hosting.Lifetime[14]\n      Now listening on: http://[::]:8080\n" +
		"      System.Net.Http.HttpRequestException: Temporary failure in name resolution (db:5432)\n"
	got = Analyze(text)
	if len(got) != 1 || got[0].Kind != KindHostname || got[0].Path != "db" {
		t.Errorf("the failed lookup of the peer db is not reported: %+v", got)
	}
}

// Each readiness marker alone on its line silences the lookup of the machine's own name and of a
// host of the outside, and none of them silences the lookup of a peer: a name ending in .service
// is a peer, a dotted name that does not end in .service is not.
func TestEachUpMarkerSilencesOnlyTheNamesThatAreNotPeers(t *testing.T) {
	markers := []string{
		"Jenkins is fully up and running",
		"CWWKF0011I: ready",
		"The server is ready to run a smarter planet.",
		"Now listening on: http://[::]:8080",
	}
	for _, m := range markers {
		own := m + "\njava.net.UnknownHostException: 192-168-33-167: Name or service not known\n"
		if got := Analyze(own); len(got) != 0 {
			t.Errorf("marker %q: the own name is reported: %+v", m, got)
		}
		out := m + "\njava.net.UnknownHostException: updates.jenkins.io\n"
		if got := Analyze(out); len(got) != 0 {
			t.Errorf("marker %q: the name of the outside is reported: %+v", m, got)
		}
		svc := m + "\njava.net.UnknownHostException: postgres.service\n"
		got := Analyze(svc)
		if len(got) != 1 || got[0].Kind != KindHostname || got[0].Path != "postgres.service" {
			t.Errorf("marker %q: the peer postgres.service is not reported: %+v", m, got)
		}
	}
	// without a marker the dotted name of the outside is still reported
	got := Analyze("java.net.UnknownHostException: updates.jenkins.io\n")
	if len(got) != 1 || got[0].Path != "updates.jenkins.io" {
		t.Errorf("without a marker: %+v", got)
	}
}
