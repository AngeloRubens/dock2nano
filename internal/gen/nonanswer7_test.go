package gen

import (
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/compose"
	"github.com/AngeloRubens/dock2nano/internal/plan"
)

func nonans7Note(t *testing.T, sv *compose.Service, exposed, answered, notAsked []int) string {
	t.Helper()
	in := newInput(&fake{}, sv)
	o := in.Services[sv.Name].Observed
	o.ExposedPorts, o.AnsweredPorts, o.NotAskedPorts = exposed, answered, notAsked
	items := itemsOf(mustGen(t, in), sv.Name, plan.Note, "listening")
	if len(items) != 1 {
		t.Fatalf("%d listening notes", len(items))
	}
	return items[0].Message
}

// ports: "9090:9090/udp" asks for udp; the tcp port 9090 that was seen listening is not the one
// the compose file names, and "raise --seconds" is not advice for it.
func TestUdpComposePortGetsNoTCPAdvice(t *testing.T) {
	sv := svc("web")
	sv.Ports = []compose.Port{{Published: "9090", Target: "9090", Protocol: "udp"}}
	m := nonans7Note(t, sv, nil, []int{8080}, []int{9090})
	if strings.Contains(m, "--seconds") {
		t.Errorf("udp port taken for the tcp one: %q", m)
	}
}

// A range of ports: of the compose file, or expose: "9000-9010", names 9005.
func TestRangeComposePortGetsTheAdvice(t *testing.T) {
	sv := svc("web")
	sv.Ports = []compose.Port{{Published: "9000-9010", Target: "9000-9010", Protocol: "tcp"}}
	if m := nonans7Note(t, sv, nil, []int{8080}, []int{9005}); !strings.Contains(m, "9005 (the time of the observation was up, raise --seconds)") {
		t.Errorf("ports: range: %q", m)
	}
	sv = svc("web")
	sv.Expose = []string{"9000-9010"}
	if m := nonans7Note(t, sv, nil, []int{8080}, []int{9005}); !strings.Contains(m, "9005 (the time of the observation was up, raise --seconds)") {
		t.Errorf("expose: range: %q", m)
	}
}

// The note names a port as seen listening (or of EXPOSE and not asked) and then says that a
// client that names another port than the answered ones finds nothing: for those ports that is
// not known, the note contradicts itself.
func TestNotAskedPortIsNotSaidToFindNothing(t *testing.T) {
	cases := []struct {
		name                       string
		exposed, answered, unasked []int
	}{
		{"listening, not in EXPOSE", []int{80}, []int{8080}, []int{9090}},
		{"listening, no EXPOSE", nil, []int{8080}, []int{9090}},
		{"EXPOSE, not asked", []int{8080, 8443}, []int{8080}, []int{8443}},
	}
	for _, c := range cases {
		m := nonans7Note(t, svc("web"), c.exposed, c.answered, c.unasked)
		if strings.Contains(m, "names another one finds nothing") {
			t.Errorf("%s: %q", c.name, m)
		}
	}
}

// Nothing answered, two ports not asked: 8080 is of EXPOSE and 9090 is not; the advice is for 8080
// only, not for the whole list.
func TestAdviceIsPerPortWhenNothingAnswered(t *testing.T) {
	m := nonans7Note(t, svc("web"), []int{8080}, nil, []int{8080, 9090})
	if !strings.Contains(m, "not asked: 8080, 9090 (the time of the observation was up, for 8080 raise --seconds)") {
		t.Errorf("advice for the list: %q", m)
	}
	// all of them qualify: the plain advice
	m = nonans7Note(t, svc("web"), []int{8080, 9090}, nil, []int{8080, 9090})
	if !strings.Contains(m, "(the time of the observation was up, raise --seconds)") {
		t.Errorf("all qualify: %q", m)
	}
}

// A port of EXPOSE that was asked and did not answer is said to find nothing, by name.
func TestSilentPortIsNamedAsFindingNothing(t *testing.T) {
	m := nonans7Note(t, svc("web"), []int{80, 8080}, []int{8080}, nil)
	if !strings.Contains(m, "that names 80 finds nothing") {
		t.Errorf("silent port: %q", m)
	}
}
