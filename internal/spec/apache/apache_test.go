package apache

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/hub"
	"github.com/AngeloRubens/dock2nano/internal/observe"
	"github.com/AngeloRubens/dock2nano/internal/spec"
	"github.com/AngeloRubens/dock2nano/internal/trace"
)

const apacheCommand = "env APACHE_RUN_USER=www-data APACHE_RUN_GROUP=www-data APACHE_PID_FILE=/var/run/apache2/apache2.pid APACHE_RUN_DIR=/var/run/apache2 APACHE_LOCK_DIR=/var/lock/apache2 APACHE_LOG_DIR=/var/log/apache2 apache2 -DONE_PROCESS -DFOREGROUND"

// tableCatalog is the rows of the start modes, as the registry asks for them.
type tableCatalog struct{}

func (tableCatalog) Has(key string) bool {
	name, ok := strings.CutPrefix(key, "single_process.")
	if !ok {
		return false
	}
	_, ok = hub.RowFor(name).Start()
	return ok
}

// every row that the card names is in the table, and a plan of the card names one of them
func TestCardRowsAreInTheTable(t *testing.T) {
	r, err := spec.NewRegistry(tableCatalog{}, Card())
	if err != nil {
		t.Fatal(err)
	}
	c, ok := r.Card(ID)
	if !ok || c.Family != spec.Server || !slices.Equal(c.Applies.Programs, []string{"httpd", "apache2"}) {
		t.Fatalf("card = %+v, %v", c, ok)
	}
	planners := spec.Implementing[spec.StartPlanner](r.Cards())
	if len(planners) != 1 {
		t.Fatalf("planners = %d", len(planners))
	}
	for _, program := range c.Applies.Programs {
		p, ok := planners[0].PlanStart(spec.Subject{Obs: &observe.Result{Program: "/usr/sbin/" + program, Argv: []string{program, "-DFOREGROUND"}}})
		if !ok || p.Row != "single_process."+program {
			t.Errorf("%s: plan = %+v, %v", program, p, ok)
		}
		if err := c.CheckMatch(spec.Match{Card: ID, Row: p.Row}); err != nil {
			t.Error(err)
		}
	}
	if p, ok := planners[0].PlanStart(spec.Subject{}); ok {
		t.Errorf("plan with no observation: %+v", p)
	}
}

func TestSuggestApache2SuggestsTheEnvironmentForm(t *testing.T) {
	p, ok := Suggest("/usr/sbin/apache2", []string{"apache2", "-DFOREGROUND"})
	if !ok || p.Program != "apache2" || p.Kind != spec.Rewrite || p.Skipped != "" {
		t.Fatalf("plan = %+v, %v", p, ok)
	}
	if got := strings.Join(p.Words, " "); got != apacheCommand {
		t.Errorf("command = %q", got)
	}
	if p.Requires != "apache2-foreground" || p.Assumed == "" || p.Caveat != ApacheCaveat || !strings.Contains(p.Caveat, "php:7.2-apache") || !strings.Contains(p.Caveat, "nextcloud") || !strings.Contains(p.Caveat, "cause is not known") {
		t.Errorf("plan = %+v", p)
	}
	if !strings.Contains(p.Reason, "several processes") || !slices.Equal(p.Entry.Stay, []string{"docker-php-entrypoint"}) {
		t.Errorf("plan = %+v", p)
	}
}

// the arguments of apache2 are not repeated: only their number is told, and no command is given
func TestSuggestApache2NeverEchoesArguments(t *testing.T) {
	p, ok := Suggest("/usr/sbin/apache2", []string{"apache2", "-DFOREGROUND", "-c", "Include /secret/token-XYZ"})
	if !ok || p.Skipped == "" || len(p.Words) != 0 || p.Requires != "" || p.Assumed != "" || p.Caveat != "" {
		t.Fatalf("plan = %+v, %v", p, ok)
	}
	if p.Skipped != trace.WithheldWith("arguments other than -DFOREGROUND") {
		t.Errorf("skipped = %q", p.Skipped)
	}
	if !strings.Contains(p.Reason, "3 arguments") || strings.Contains(p.Reason+p.Skipped, "XYZ") || strings.Contains(p.Reason, "-c") {
		t.Errorf("plan = %+v", p)
	}
}

// the row of apache2 keeps -f and the suggestion does not
func TestSuggestIsStricterThanTheRowOfApache2(t *testing.T) {
	p, ok := Suggest("/usr/sbin/apache2", []string{"apache2", "-DFOREGROUND", "-f", "/etc/apache2/apache2.conf"})
	if !ok || p.Skipped == "" || len(p.Words) != 0 {
		t.Errorf("plan = %+v, %v", p, ok)
	}
}

func TestSuggestHttpd(t *testing.T) {
	p, ok := Suggest("/usr/local/apache2/bin/httpd", []string{"httpd", "-DFOREGROUND"})
	if !ok || p.Program != "httpd" || p.Kind != spec.Added || p.Skipped != "" || p.Assumed != "" || p.Requires != "httpd-foreground" || !slices.Equal(p.Words, []string{"httpd", "-DONE_PROCESS", "-DFOREGROUND"}) {
		t.Fatalf("plan = %+v, %v", p, ok)
	}
	if p.Caveat != HttpdCaveat || !strings.Contains(p.Caveat, "48347603892") || !strings.Contains(p.Caveat, "one image") {
		t.Errorf("caveat = %q", p.Caveat)
	}
	// the entrypoint that stays is the one of the row of apache2
	if !slices.Equal(p.Entry.Stay, []string{"docker-php-entrypoint"}) {
		t.Errorf("stay = %q", p.Entry.Stay)
	}
	// any other argument: no command, and the arguments are not repeated
	p, ok = Suggest("/usr/local/apache2/bin/httpd", []string{"httpd", "-DFOREGROUND", "-c", "SetEnv P hunter2"})
	if !ok || p.Skipped == "" || len(p.Words) != 0 || strings.Contains(p.Reason+p.Skipped, "hunter2") || !strings.Contains(p.Reason, "with 3 arguments") {
		t.Errorf("plan = %+v, %v", p, ok)
	}
}

// a plan is a copy: what the caller changes does not change the table
func TestSuggestDoesNotShareTheSlicesOfTheTable(t *testing.T) {
	for _, program := range []string{"apache2", "httpd"} {
		argv := []string{program, "-DFOREGROUND"}
		p, ok := Suggest("/usr/sbin/"+program, argv)
		if !ok {
			t.Fatalf("%s: no plan", program)
		}
		words, stay := slices.Clone(p.Words), slices.Clone(p.Entry.Stay)
		for i := range p.Words {
			p.Words[i] = "x"
		}
		for i := range p.Entry.Stay {
			p.Entry.Stay[i] = "x"
		}
		again, _ := Suggest("/usr/sbin/"+program, argv)
		if !slices.Equal(again.Words, words) || !slices.Equal(again.Entry.Stay, stay) {
			t.Errorf("%s: plan changed to %+v", program, again)
		}
	}
}

func TestSuggestAlreadyInOneProcess(t *testing.T) {
	for _, argv := range [][]string{
		{"apache2", "-DONE_PROCESS", "-DFOREGROUND"},
		{"apache2", "-X"},
		{"httpd", "-DONE_PROCESS"},
	} {
		if p, ok := Suggest("/usr/sbin/"+argv[0], argv); ok {
			t.Errorf("%v: plan %+v", argv, p)
		}
	}
	if p, ok := Suggest("/usr/sbin/apache2", nil); ok {
		t.Errorf("no command line: plan %+v", p)
	}
}

// busybox runs httpd as an applet: it has no -DONE_PROCESS, and was given no advice before
func TestSuggestIsNotBusyboxHttpd(t *testing.T) {
	for _, program := range []string{"/bin/busybox-extras", "/bin/busybox", "/usr/sbin/busybox"} {
		if p, ok := Suggest(program, []string{"httpd", "-f", "-p", "8081"}); ok {
			t.Errorf("%s: plan %+v", program, p)
		}
	}
	if _, ok := Suggest("/usr/sbin/httpd", []string{"httpd", "-f", "-p", "8081"}); !ok {
		t.Errorf("the httpd program itself is not read as apache")
	}
}

func TestSuggestCountsArgumentsInTheSingular(t *testing.T) {
	for argv, want := range map[string]string{"apache2": "without arguments", "apache2 -k": "with 1 argument that", "apache2 -k start": "with 2 arguments"} {
		p, ok := Suggest("/usr/sbin/apache2", strings.Fields(argv))
		if !ok || p.Skipped == "" || !strings.Contains(p.Reason, want) {
			t.Errorf("%q: %+v %v", argv, p, ok)
		}
	}
}

// a row of apache2 that is not a rewrite stops with a message that says which row and what it needs
func TestRewriteRuleRefusesARowWithoutOne(t *testing.T) {
	defer func() {
		msg := fmt.Sprint(recover())
		if !strings.Contains(msg, "single_process.apache2 has no start_rewrite") {
			t.Errorf("panic = %q", msg)
		}
	}()
	rewriteRule(hub.StartMode{Program: "apache2", Args: []string{"-DONE_PROCESS"}, When: []string{"-DFOREGROUND"}})
}

// The words of the suggestion are the ones of the rows of the table: for apache2 those the rule of
// the row gives for the same command line. The shipped table and words written in the code give the
// same result, so the test also changes the rows (a new keep option, a new set_values, another
// value for every other word): what Row.Start returns shares its slices and its rule with the
// loaded table. The table is put back at the end; the test must not run in parallel with others.
func TestSuggestTakesItsWordsFromTheTable(t *testing.T) {
	argv := []string{"apache2", "-DFOREGROUND"}
	check := func(t *testing.T) {
		httpd, ok := hub.RowFor("httpd").Start()
		apache2, ok2 := hub.RowFor("apache2").Start()
		if !ok || !ok2 || apache2.Rewrite == nil {
			t.Fatal("no rows of httpd and apache2")
		}
		ruled, ok := apache2.Rewrite.Words(argv)
		if !ok {
			t.Fatalf("the row does not take %q", argv)
		}
		for _, c := range []struct{ argv, words []string }{
			{append([]string{"httpd"}, httpd.When...), slices.Concat([]string{"httpd"}, httpd.Args, httpd.When)},
			{argv, ruled},
		} {
			program := c.argv[0]
			p, ok := Suggest("/usr/sbin/"+program, c.argv)
			if !ok || p.Skipped != "" || !slices.Equal(p.Words, c.words) {
				t.Errorf("%s: words = %q, skipped = %q, want %q", program, p.Words, p.Skipped, c.words)
			}
			if !slices.Equal(p.Entry.Stay, apache2.EntrypointsStay) {
				t.Errorf("%s: stay = %q, want %q", program, p.Entry.Stay, apache2.EntrypointsStay)
			}
		}
	}
	t.Run("shipped table", check)

	httpd, _ := hub.RowFor("httpd").Start()
	apache2, _ := hub.RowFor("apache2").Start()
	rule := apache2.Rewrite
	if rule == nil {
		t.Fatal("no rule of apache2")
	}
	for _, words := range [][]string{httpd.Args, httpd.When, rule.Prefix, rule.Set, apache2.EntrypointsStay} {
		old := slices.Clone(words)
		t.Cleanup(func() { copy(words, old) })
		for i := range words {
			words[i] += "-changed"
		}
	}
	keep, setValues := rule.Keep, rule.SetValues
	t.Cleanup(func() { rule.Keep, rule.SetValues = keep, setValues })
	rule.Keep = append(slices.Clone(keep), "-DEXTRA")
	rule.SetValues = append(slices.Clone(setValues), hub.Setting{Name: "-C", Value: "added"})
	t.Run("changed table", check)
	t.Run("set_values and the strict gate", func(t *testing.T) {
		p, ok := Suggest("/usr/sbin/apache2", argv)
		if !ok || !strings.HasSuffix(strings.Join(p.Words, " "), " -DFOREGROUND -C added") {
			t.Errorf("words = %q, skipped = %q", p.Words, p.Skipped)
		}
		// an option that the row lets through is still not one the card suggests with
		p, ok = Suggest("/usr/sbin/apache2", append(slices.Clone(argv), "-DEXTRA"))
		if !ok || p.Skipped == "" || len(p.Words) != 0 {
			t.Errorf("-DEXTRA: words = %q, skipped = %q", p.Words, p.Skipped)
		}
	})
}

// a row that no longer lets -DFOREGROUND through gives no command, and says so
func TestSuggestWithARowThatDoesNotKeepForeground(t *testing.T) {
	m, ok := hub.RowFor("apache2").Start()
	if !ok || m.Rewrite == nil {
		t.Fatal("no rule of apache2")
	}
	keep := m.Rewrite.Keep
	t.Cleanup(func() { m.Rewrite.Keep = keep })
	m.Rewrite.Keep = nil
	p, ok := Suggest("/usr/sbin/apache2", []string{"apache2", "-DFOREGROUND"})
	if !ok || p.Skipped == "" || len(p.Words) != 0 {
		t.Errorf("words = %q, skipped = %q", p.Words, p.Skipped)
	}
}
