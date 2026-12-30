package observe

import (
	"context"
	"testing"
	"time"
)

// dnsOfDocker is the listener of the DNS server of docker in a container of a user network, on
// port 39157, as a line of /proc/net/tcp.
const dnsOfDocker = "  8: 0B00007F:98F5 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 3 1 0\n"

func TestStartTheDNSOfDockerIsNotAPortOfTheProgram(t *testing.T) {
	s := newStartScene()
	// the database opens its ports after 15 seconds, later than the grace of 10 seconds that
	// starts with the first port
	start := s.clock.now()
	s.d.tcp = func() string {
		if s.clock.now().Sub(start) < 15*time.Second {
			return tcpTable() + dnsOfDocker
		}
		return tcpTable(3306, 33060) + dnsOfDocker
	}
	r, err := Start(context.Background(), s.d, s.o)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "slept", s.clock.sleeps, 15)
	equal(t, "notes", r.Notes, []string(nil))
}

func TestStartOnlyTheDNSOfDockerListensOnNoPort(t *testing.T) {
	s := newStartScene()
	s.d.tcp = func() string { return tcpTable() + dnsOfDocker }
	r, err := Start(context.Background(), s.d, s.o)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "slept", s.clock.sleeps, 60)
	equal(t, "notes", r.Notes, []string{"the container was running but listens on no port after 60 seconds"})
}

func TestObserveDoesNotAskTheDNSOfDocker(t *testing.T) {
	s := newScene(t)
	s.d.cfg.ExposedPorts = []string{"80/tcp"}
	s.d.exec["cat /proc/net/tcp"] = tcpHeader + dnsOfDocker
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "urls", s.probe.urls, []string{"http://172.17.0.2:80/"})
	equal(t, "answered ports", res.AnsweredPorts, []int{80})
}
