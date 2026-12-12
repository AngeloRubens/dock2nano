package observe

import (
	"context"
	"strings"
	"testing"
	"time"
)

type review19BlockingProber struct{ clock *fakeClock }

func (p review19BlockingProber) Get(ctx context.Context, url, host string) (int, []byte, error) {
	<-ctx.Done()
	p.clock.t = p.clock.t.Add(time.Hour)
	return 0, nil, ctx.Err()
}

// The only port is cut short by the end of the observation and nothing answered: the port must be
// named somewhere (the base warned "port 8080 could not be asked for /: context deadline exceeded").
func TestReview19PortCutShortIsNotSilent(t *testing.T) {
	s := newScene(t)
	s.o.Probe = review19BlockingProber{clock: s.clock}
	s.o.Seconds = 1
	s.d.cfg.ExposedPorts = []string{"8080/tcp"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range res.Warnings {
		if strings.Contains(w, "8080") {
			return
		}
	}
	t.Errorf("port 8080 is in no warning: %q", res.Warnings)
}
