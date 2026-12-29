package nginx

import (
	"slices"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/hub"
	"github.com/AngeloRubens/dock2nano/internal/spec"
)

type tableCatalog struct{}

func (tableCatalog) Has(key string) bool { return key == "single_process.nginx" }

func TestCardGivesTheRowToTheHubStepOfNginxOnly(t *testing.T) {
	r, err := spec.NewRegistry(tableCatalog{}, Card())
	if err != nil {
		t.Fatal(err)
	}
	hubbers := spec.Implementing[spec.Hubber](r.Cards())
	if len(hubbers) != 1 {
		t.Fatalf("hubbers = %d", len(hubbers))
	}
	sp, ok := hub.SingleProcessFor("nginx")
	if !ok {
		t.Fatal("no row")
	}
	for _, program := range []string{"nginx", "NGINX"} {
		out, ok := hubbers[0].HubStep(spec.Subject{}, spec.HubCase{Program: program})
		if !ok || !slices.Equal(out.ConfigFiles, sp.ConfigPaths) || out.MinVolume != sp.BaseVolumeSize || out.MinVolumeEvidence != sp.BaseVolumeEvidence || out.MinVolume == "" || out.PasswordFile != "" {
			t.Errorf("%s: %+v, %v", program, out, ok)
		}
	}
	for _, program := range []string{"caddy", "haproxy", "nginx-debug", ""} {
		if out, ok := hubbers[0].HubStep(spec.Subject{}, spec.HubCase{Program: program}); ok {
			t.Errorf("%q: %+v", program, out)
		}
	}
}
