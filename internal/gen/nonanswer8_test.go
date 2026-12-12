package gen

import (
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/compose"
)

func portFormsService(t *testing.T) *compose.Service {
	t.Helper()
	p, err := compose.Parse([]byte(`services:
  web:
    image: x
    ports:
      - "9090:9090/udp"
      - "127.0.0.1:9091:9091/udp"
      - "9089/udp"
      - "8000-8002:8000-8002"
      - "127.0.0.1:8100-8102:8200-8202"
      - target: 9092
        protocol: udp
      - target: 9098
        protocol: sctp
    expose:
      - "9093/udp"
      - "9094-9096"
      - "9097/tcp"
      - "9010-9001"
      - "99999999999999999999"
      - "7000-99999999999999999999"
`))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range p.Services {
		if s.Name == "web" {
			return s
		}
	}
	t.Fatal("no service web")
	return nil
}

func TestPortForms(t *testing.T) {
	no := []int{9090, 9091, 9089, 9092, 9098, 9093, 9005, 8100, 8101, 7000, 7001}
	for _, p := range no {
		m := nonans7Note(t, portFormsService(t), nil, []int{8080}, []int{p})
		if strings.Contains(m, "--seconds") {
			t.Errorf("port %d gets advice: %q", p, m)
		}
	}
	yes := []int{8000, 8001, 8002, 8200, 8202, 9094, 9095, 9096, 9097}
	for _, p := range yes {
		m := nonans7Note(t, portFormsService(t), nil, []int{8080}, []int{p})
		if !strings.Contains(m, "raise --seconds") {
			t.Errorf("port %d gets no advice: %q", p, m)
		}
	}
	// a mix: only the qualifying ones are named
	m := nonans7Note(t, portFormsService(t), nil, []int{8080}, []int{8001, 9090})
	if !strings.Contains(m, "for 8001 raise --seconds") {
		t.Errorf("mix: %q", m)
	}
}
