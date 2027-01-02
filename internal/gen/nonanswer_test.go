package gen

import (
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/plan"
)

// devfile-springboot of the corpus (run 48882784184): EXPOSE 8080, 8081 and 8443, "Tomcat started on
// port(s): 8081" on the console, only 8081 answered while the image was observed.
func TestAnsweredPortThatIsNotTheWholeExposeIsSaid(t *testing.T) {
	in := newInput(&fake{}, svc("web"))
	o := in.Services["web"].Observed
	o.ExposedPorts = []int{8080, 8081, 8443}
	o.AnsweredPorts = []int{8081}
	p := mustGen(t, in)
	want1(t, p, "web", plan.Note, "listening", "answered on port 8081; the image says EXPOSE 8080, 8081, 8443, and 8080, 8443 did not answer")
	it := itemsOf(p, "web", plan.Note, "listening")[0]
	if !strings.Contains(it.Message, "The ports are not changed") {
		t.Errorf("message = %q", it.Message)
	}
}

func TestAnsweredPortsSaidInThePlural(t *testing.T) {
	in := newInput(&fake{}, svc("web"))
	o := in.Services["web"].Observed
	o.ExposedPorts = []int{80}
	o.AnsweredPorts = []int{80, 8080}
	p := mustGen(t, in)
	want1(t, p, "web", plan.Note, "listening", "answered on the ports 80, 8080; the image says EXPOSE 80")
	if strings.Contains(itemsOf(p, "web", plan.Note, "listening")[0].Message, "did not answer") {
		t.Errorf("every exposed port answered: %q", itemsOf(p, "web", plan.Note, "listening")[0].Message)
	}
}

func TestAnsweredPortWithoutExposeIsSaid(t *testing.T) {
	in := newInput(&fake{}, svc("web"))
	o := in.Services["web"].Observed
	o.AnsweredPorts = []int{9000}
	p := mustGen(t, in)
	want1(t, p, "web", plan.Note, "listening", "answered on port 9000; the image names no port with EXPOSE")
}

// The same ports as EXPOSE, or no port that answered, give no note.
func TestAnsweredPortsThatAgreeWithExposeAreNotSaid(t *testing.T) {
	for _, c := range []struct{ exposed, answered []int }{
		{[]int{80, 8080}, []int{80, 8080}},
		{[]int{8080}, nil},
		{nil, nil},
	} {
		in := newInput(&fake{}, svc("web"))
		o := in.Services["web"].Observed
		o.ExposedPorts, o.AnsweredPorts = c.exposed, c.answered
		wantNone(t, mustGen(t, in), "web", plan.Note, "listening")
	}
}

// Ports that the observation did not get to ask are not said to have stayed silent.
func TestPortsNotAskedAreNotSaidToHaveNotAnswered(t *testing.T) {
	in := newInput(&fake{}, svc("web"))
	o := in.Services["web"].Observed
	o.ExposedPorts = []int{8080, 8081, 8443}
	o.AnsweredPorts = []int{8081}
	o.NotAskedPorts = []int{8443}
	p := mustGen(t, in)
	want1(t, p, "web", plan.Note, "listening", "and 8080 did not answer, and not asked: 8443 (the time of the observation was up, raise --seconds)")
	if strings.Contains(itemsOf(p, "web", plan.Note, "listening")[0].Message, "8080, 8443 did not answer") {
		t.Errorf("message = %q", itemsOf(p, "web", plan.Note, "listening")[0].Message)
	}
}
