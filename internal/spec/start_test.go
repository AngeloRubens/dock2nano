package spec

import (
	"slices"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/compose"
	"github.com/AngeloRubens/dock2nano/internal/docker"
)

// quote is a stand-in for trace.QuoteWords: the words joined, false for a word with a dollar.
func quote(words []string) (string, bool) {
	for _, w := range words {
		if strings.Contains(w, "$") {
			return "", false
		}
	}
	return strings.Join(words, " "), true
}

func refused(string) string { return "the script does more than start the program" }

func notCalled(t *testing.T) func(string) string {
	return func(string) string {
		t.Helper()
		t.Error("Replaceable was called")
		return ""
	}
}

func deps(t *testing.T) StartDeps {
	return StartDeps{Quote: quote, Replaceable: notCalled(t)}
}

func imgOf(entry ...string) *docker.ImageConfig { return &docker.ImageConfig{Entrypoint: entry} }

func mkPlan(kind Kind, words ...string) *StartPlan {
	return &StartPlan{Program: "prog", Kind: kind, Words: words}
}

func TestApplyStartNoEntrypointSetsTheCommand(t *testing.T) {
	sv := &compose.Service{}
	p := mkPlan(Replace, "prog", "-x")
	if !ApplyStart(sv, imgOf(), p, 2, deps(t)) {
		t.Fatalf("not applied: %q", p.Skipped)
	}
	if !sv.Command.IsSet() || sv.Command.Shell != "prog -x" || sv.Entrypoint.IsSet() {
		t.Errorf("command %+v entrypoint %+v", sv.Command, sv.Entrypoint)
	}
	if p.Skipped != "" || p.EntrypointWas != nil {
		t.Errorf("plan %+v", p)
	}
}

func TestApplyStartNilImageIsNoEntrypoint(t *testing.T) {
	sv := &compose.Service{}
	p := mkPlan(Replace, "prog")
	if !ApplyStart(sv, nil, p, 1, deps(t)) || sv.Command.Shell != "prog" {
		t.Errorf("command %+v skipped %q", sv.Command, p.Skipped)
	}
}

func TestApplyStartAddedKindIsAppliedWithNoEntrypoint(t *testing.T) {
	sv := &compose.Service{}
	p := mkPlan(Added, "httpd", "-DONE_PROCESS", "-DFOREGROUND")
	if !ApplyStart(sv, imgOf(), p, 3, deps(t)) || sv.Command.Shell != "httpd -DONE_PROCESS -DFOREGROUND" {
		t.Errorf("command %+v skipped %q", sv.Command, p.Skipped)
	}
}

func TestApplyStartEntrypointThatTheCommandStartsWithStays(t *testing.T) {
	sv := &compose.Service{}
	p := mkPlan(Replace, "python3", "manage.py", "runserver")
	if !ApplyStart(sv, imgOf("/usr/bin/python3"), p, 2, deps(t)) {
		t.Fatalf("not applied: %q", p.Skipped)
	}
	if sv.Command.Shell != "manage.py runserver" || sv.Entrypoint.IsSet() {
		t.Errorf("command %+v entrypoint %+v", sv.Command, sv.Entrypoint)
	}
	// the report tells the whole command
	if !slices.Equal(p.Words, []string{"python3", "manage.py", "runserver"}) {
		t.Errorf("Words changed: %q", p.Words)
	}
}

func TestApplyStartEntrypointOfTwoWords(t *testing.T) {
	sv := &compose.Service{}
	p := mkPlan(Replace, "python3", "manage.py", "runserver")
	if !ApplyStart(sv, imgOf("python3", "manage.py"), p, 2, deps(t)) || sv.Command.Shell != "runserver" {
		t.Errorf("command %+v skipped %q", sv.Command, p.Skipped)
	}
}

func TestApplyStartEntrypointThatTheCommandDoesNotFullyStartWithIsSkipped(t *testing.T) {
	sv := &compose.Service{}
	p := mkPlan(Replace, "python3", "manage.py", "runserver")
	p.Entry = EntryPolicy{Stay: []string{"s"}, Replace: []string{"r"}}
	if ApplyStart(sv, imgOf("python3", "-u"), p, 2, deps(t)) {
		t.Fatal("applied")
	}
	for _, want := range []string{"python3 -u", "does not start with it", "replaces (r)", "keeps (s)"} {
		if !strings.Contains(p.Skipped, want) {
			t.Errorf("Skipped lacks %q: %q", want, p.Skipped)
		}
	}
	if sv.Command.IsSet() || sv.Entrypoint.IsSet() {
		t.Errorf("the service changed: %+v", sv)
	}
}

func TestApplyStartEntrypointOfTheListStayReceivesTheWholeCommand(t *testing.T) {
	sv := &compose.Service{}
	p := mkPlan(Rewrite, "apache2", "-DONE_PROCESS")
	p.Entry = EntryPolicy{Stay: []string{"docker-php-entrypoint"}}
	if !ApplyStart(sv, imgOf("/usr/local/bin/docker-php-entrypoint"), p, 5, deps(t)) {
		t.Fatalf("not applied: %q", p.Skipped)
	}
	if sv.Command.Shell != "apache2 -DONE_PROCESS" || sv.Entrypoint.IsSet() || p.EntrypointWas != nil {
		t.Errorf("command %+v entrypoint %+v was %q", sv.Command, sv.Entrypoint, p.EntrypointWas)
	}
}

func TestApplyStartEntrypointOfTheListReplaceIsReplaced(t *testing.T) {
	sv := &compose.Service{}
	p := mkPlan(Rewrite, "haproxy", "-db", "-f", "/c.cfg")
	p.Entry = EntryPolicy{Replace: []string{"docker-entrypoint.sh"}}
	var asked string
	d := StartDeps{Quote: quote, Replaceable: func(program string) string { asked = program; return "" }}
	if !ApplyStart(sv, imgOf("docker-entrypoint.sh"), p, 0, d) {
		t.Fatalf("not applied: %q", p.Skipped)
	}
	if asked != "prog" {
		t.Errorf("Replaceable was asked about %q", asked)
	}
	if sv.Entrypoint.Shell != "haproxy -db -f /c.cfg" || !sv.Entrypoint.Set || sv.Command.IsSet() {
		t.Errorf("command %+v entrypoint %+v", sv.Command, sv.Entrypoint)
	}
	if !slices.Equal(p.EntrypointWas, []string{"docker-entrypoint.sh"}) {
		t.Errorf("EntrypointWas %q", p.EntrypointWas)
	}
}

func TestApplyStartEntrypointNotReplaceableKeepsTheReason(t *testing.T) {
	sv := &compose.Service{}
	p := mkPlan(Rewrite, "haproxy", "-db")
	p.Entry = EntryPolicy{Replace: []string{"docker-entrypoint.sh"}}
	d := StartDeps{Quote: quote, Replaceable: refused}
	if ApplyStart(sv, imgOf("docker-entrypoint.sh"), p, 0, d) {
		t.Fatal("applied")
	}
	if p.Skipped != "the script does more than start the program" || p.EntrypointWas != nil {
		t.Errorf("plan %+v", p)
	}
	if sv.Command.IsSet() || sv.Entrypoint.IsSet() {
		t.Errorf("the service changed: %+v", sv)
	}
}

func TestApplyStartAddedKindWithAnEntrypointIsNotMeasured(t *testing.T) {
	sv := &compose.Service{}
	p := mkPlan(Added, "httpd", "-DONE_PROCESS", "-DFOREGROUND")
	p.Entry = EntryPolicy{Stay: []string{"entry.sh"}, Replace: []string{"entry.sh"}}
	if ApplyStart(sv, imgOf("entry.sh"), p, 3, deps(t)) {
		t.Fatal("applied")
	}
	if !strings.Contains(p.Skipped, "has an entrypoint, which would receive the command, and that was not measured") {
		t.Errorf("Skipped %q", p.Skipped)
	}
}

func TestApplyStartCommandOfTheUserWins(t *testing.T) {
	for _, entry := range [][]string{nil, {"python3"}} {
		sv := &compose.Service{Command: compose.Command{Shell: "mine", Set: true}}
		p := mkPlan(Replace, "python3", "manage.py")
		if ApplyStart(sv, imgOf(entry...), p, 2, deps(t)) {
			t.Fatalf("applied with the entrypoint %q", entry)
		}
		if p.Skipped != "the service has a command (--command or command: of the file)" {
			t.Errorf("entrypoint %q: Skipped %q", entry, p.Skipped)
		}
		if sv.Command.Shell != "mine" || sv.Entrypoint.IsSet() {
			t.Errorf("the service changed: %+v", sv)
		}
	}
}

func TestApplyStartEntrypointOfTheUserIsNotMeasured(t *testing.T) {
	sv := &compose.Service{Entrypoint: compose.Command{Shell: "mine", Set: true}}
	p := mkPlan(Replace, "python3", "manage.py")
	if ApplyStart(sv, imgOf(), p, 2, deps(t)) {
		t.Fatal("applied")
	}
	if !strings.Contains(p.Skipped, "has an entrypoint, which would receive the command, and that was not measured") {
		t.Errorf("Skipped %q", p.Skipped)
	}
	if sv.Command.IsSet() {
		t.Errorf("the command was set: %+v", sv.Command)
	}
}

func TestApplyStartEntrypointOfTheUserHidesTheEntrypointOfTheImage(t *testing.T) {
	// the policy of the entrypoint of the image is not run when the user gave one: Replaceable is not called
	sv := &compose.Service{Entrypoint: compose.Command{Shell: "mine", Set: true}}
	p := mkPlan(Rewrite, "haproxy", "-db")
	p.Entry = EntryPolicy{Replace: []string{"docker-entrypoint.sh"}}
	if ApplyStart(sv, imgOf("docker-entrypoint.sh"), p, 0, deps(t)) {
		t.Fatal("applied")
	}
	if sv.Entrypoint.Shell != "mine" {
		t.Errorf("entrypoint %+v", sv.Entrypoint)
	}
}

func TestApplyStartAPlanThatCameSkippedKeepsItsReason(t *testing.T) {
	sv := &compose.Service{}
	p := mkPlan(Replace, "gunicorn", "-b", "x")
	p.Skipped = "no command can be built"
	p.Entry = EntryPolicy{Replace: []string{"entry.sh"}}
	if ApplyStart(sv, imgOf("entry.sh"), p, 2, deps(t)) {
		t.Fatal("applied")
	}
	if p.Skipped != "no command can be built" || p.EntrypointWas != nil || sv.Command.IsSet() || sv.Entrypoint.IsSet() {
		t.Errorf("plan %+v service %+v", p, sv)
	}
}

func TestApplyStartCommandThatCannotBeQuotedIsSkipped(t *testing.T) {
	sv := &compose.Service{}
	p := mkPlan(Rewrite, "haproxy", "-f", "/c$g.cfg")
	if ApplyStart(sv, imgOf(), p, 0, deps(t)) {
		t.Fatal("applied")
	}
	if p.Skipped != "the command cannot be written safely" || sv.Command.IsSet() {
		t.Errorf("plan %+v service %+v", p, sv)
	}
}

func TestApplyStartQuotesWhatIsLeftAfterTheEntrypoint(t *testing.T) {
	// the quoting is of the words that follow the entrypoint, not of all of them
	sv := &compose.Service{}
	p := mkPlan(Replace, "python3", "a$b")
	if ApplyStart(sv, imgOf("python3"), p, 2, deps(t)) || p.Skipped != "the command cannot be written safely" {
		t.Errorf("Skipped %q", p.Skipped)
	}
	sv = &compose.Service{}
	p = mkPlan(Replace, "x$y", "ok")
	if !ApplyStart(sv, imgOf("x$y"), p, 2, deps(t)) || sv.Command.Shell != "ok" {
		t.Errorf("command %+v skipped %q", sv.Command, p.Skipped)
	}
}

func TestApplyStartByOptionIsKeptOnlyWithNoChild(t *testing.T) {
	for _, tc := range []struct {
		children int
		want     bool
	}{{0, true}, {3, false}} {
		p := mkPlan(Rewrite, "haproxy", "-db")
		p.ByOption = true
		sv := &compose.Service{}
		if !ApplyStart(sv, imgOf(), p, tc.children, deps(t)) {
			t.Fatalf("children %d: not applied", tc.children)
		}
		if p.ByOption != tc.want {
			t.Errorf("children %d: ByOption %v, want %v", tc.children, p.ByOption, tc.want)
		}
	}
	// also for a plan that is skipped
	p := mkPlan(Rewrite, "haproxy")
	p.ByOption, p.Skipped = true, "why"
	if ApplyStart(&compose.Service{}, imgOf(), p, 2, deps(t)) || p.ByOption {
		t.Errorf("ByOption %v skipped %q", p.ByOption, p.Skipped)
	}
}

func TestApplyStartAPlanWithNoWordsSetsNothingToReplace(t *testing.T) {
	// a Replace plan with no words (nothing could be built) never reaches the entrypoint policy
	sv := &compose.Service{}
	p := mkPlan(Replace)
	p.Skipped = "nothing"
	p.Entry = EntryPolicy{Replace: []string{"e"}}
	if ApplyStart(sv, imgOf("e"), p, 2, deps(t)) || p.EntrypointWas != nil {
		t.Errorf("plan %+v", p)
	}
}

func TestApplyStartCommandOfTheUserIsTheReasonWhateverTheEntrypoint(t *testing.T) {
	const want = "the service has a command (--command or command: of the file)"
	// an entrypoint that no list names: the reason is the command, not the entrypoint
	sv := &compose.Service{Command: compose.Command{Shell: "mine", Set: true}}
	p := mkPlan(Replace, "python3", "manage.py")
	if ApplyStart(sv, imgOf("python3", "-u"), p, 2, deps(t)) {
		t.Fatal("applied")
	}
	if p.Skipped != want || p.EntrypointWas != nil {
		t.Errorf("empty Entry: Skipped %q, EntrypointWas %q", p.Skipped, p.EntrypointWas)
	}
	// an entrypoint that the row replaces and that Replaceable refuses: the reason is still the command
	sv = &compose.Service{Command: compose.Command{Shell: "mine", Set: true}}
	p = mkPlan(Replace, "python3", "manage.py")
	p.Entry = EntryPolicy{Replace: []string{"entry.sh"}}
	d := StartDeps{Quote: quote, Replaceable: refused}
	if ApplyStart(sv, imgOf("entry.sh"), p, 2, d) {
		t.Fatal("applied")
	}
	if p.Skipped != want || p.EntrypointWas != nil {
		t.Errorf("Replace entry: Skipped %q, EntrypointWas %q", p.Skipped, p.EntrypointWas)
	}
}

func TestApplyStartCommandEqualToTheEntrypointIsNotAPrefix(t *testing.T) {
	sv := &compose.Service{}
	p := mkPlan(Replace, "python3")
	if ApplyStart(sv, imgOf("python3"), p, 2, deps(t)) {
		t.Fatal("applied")
	}
	if !strings.Contains(p.Skipped, "does not start with it") {
		t.Errorf("Skipped %q", p.Skipped)
	}
	if sv.Command.IsSet() || sv.Entrypoint.IsSet() {
		t.Errorf("the service changed: %+v", sv)
	}
}

func TestApplyStartPlanWithNoWordsAndNotSkippedDoesNotRunThePolicy(t *testing.T) {
	sv := &compose.Service{}
	p := mkPlan(Replace)
	p.Entry = EntryPolicy{Stay: []string{"e"}}
	if ApplyStart(sv, imgOf("e"), p, 2, deps(t)) {
		t.Fatal("applied")
	}
	if !strings.Contains(p.Skipped, "has an entrypoint, which would receive the command, and that was not measured") {
		t.Errorf("Skipped %q", p.Skipped)
	}
	if sv.Command.IsSet() || sv.Entrypoint.IsSet() {
		t.Errorf("the service changed: %+v", sv)
	}
}

func TestApplyStartWithoutQuoteOrReplaceableSaysSoAndAppliesNothing(t *testing.T) {
	for name, d := range map[string]StartDeps{
		"no Quote":       {Replaceable: refused},
		"no Replaceable": {Quote: quote},
		"neither":        {},
	} {
		sv := &compose.Service{}
		p := mkPlan(Replace, "prog", "-x")
		if ApplyStart(sv, imgOf(), p, 2, d) {
			t.Errorf("%s: applied", name)
		}
		if !strings.Contains(p.Skipped, "StartDeps") {
			t.Errorf("%s: Skipped %q", name, p.Skipped)
		}
		if sv.Command.IsSet() || sv.Entrypoint.IsSet() {
			t.Errorf("%s: the service changed: %+v", name, sv)
		}
	}
}
