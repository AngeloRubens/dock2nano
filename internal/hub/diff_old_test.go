package hub

import (
	"math/rand"
	"reflect"
	"testing"
)

func TestOldAndNewAccessorsAreTheSame(t *testing.T) {
	shipped := loadedTables()
	names := []string{"", "nginx", "NGINX", "Nginx", "httpd", "apache2", "gunicorn", "uvicorn", "django", "haproxy", "uwsgi", "puma", "celery", "memcached", "postgres", "x", "nginx ", "İ", "K"}
	var found [2]int
	check := func() {
		for _, n := range names {
			a, aok := SingleProcessFor(n)
			b, bok := RowFor(n).Config()
			if aok != bok || !reflect.DeepEqual(a, b) {
				t.Fatalf("Config(%q): %v %+v / %v %+v", n, aok, a, bok, b)
			}
			c, cok := StartModeFor(n)
			d, dok := RowFor(n).Start()
			if cok != dok || !reflect.DeepEqual(c, d) {
				t.Fatalf("Start(%q): %v %+v / %v %+v", n, cok, c, dok, d)
			}
			if aok {
				found[0]++
			}
			if cok {
				found[1]++
			}
		}
	}
	for n := range shipped.SingleProcess {
		names = append(names, n)
	}
	check()
	r := rand.New(rand.NewSource(1))
	some := func() []string {
		switch r.Intn(3) {
		case 0:
			return nil
		case 1:
			return []string{}
		}
		return []string{names[r.Intn(len(names))]}
	}
	word := func() string { return []string{"", "single_process", "rewrite", "y"}[r.Intn(4)] }
	for i := 0; i < 100000; i++ {
		tb := &Tables{SingleProcess: map[string]SingleProcess{}}
		for k := r.Intn(8); k > 0; k-- {
			sp := SingleProcess{ConfigPaths: some(), ConfigFlag: word(), BaseVolumeSize: word(), StartArgs: some(), StartWhen: some(), StartCommand: word(), StartEvidence: word(), StartEntrypoints: some(), StartEntrypointsStay: some(), StartSuggestOnly: r.Intn(2) == 0, Compare: some()}
			if r.Intn(2) == 0 {
				sp.Settings = make([]Setting, r.Intn(3))
			}
			if r.Intn(3) == 0 {
				sp.StartRewrite = &Rewrite{}
			}
			tb.SingleProcess[names[r.Intn(len(names))]] = sp
		}
		tables = tb
		check()
	}
	tables = shipped
	t.Logf("DIFF accessors: no difference; configs %d, start modes %d", found[0], found[1])
}
