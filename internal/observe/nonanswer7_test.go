package observe

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/AngeloRubens/dock2nano/internal/textclean"
)

// waitErrDocker is the fake whose wait for the traced container fails.
type waitErrDocker struct {
	*fakeDocker
	err error
}

func (w waitErrDocker) Wait(ctx context.Context, id string) (int, error) {
	if id == tracerID {
		return w.fakeDocker.Wait(ctx, id)
	}
	return 0, w.err
}

// The stop of a program that printed its usage is data in Result: gen drops the warning (which
// holds UsageNote) and says UsageNote only when StoppedUsage is true.
func TestResultCarriesStoppedUsage(t *testing.T) {
	s := newScene(t)
	s.d.notRunning = true
	s.d.tracedCode = 0
	s.d.logs = "Universal Admin for Dubbo Application\n\nUsage:\n  dubbo-admin [command]\n"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !res.StoppedUsage || !strings.Contains(res.StopWarning, UsageNote) {
		t.Errorf("StoppedUsage = %v, StopWarning = %q", res.StoppedUsage, res.StopWarning)
	}
}

// docker wait fails: StopStatus says why there is no number, as the warning does.
func TestUnknownStatusIsData(t *testing.T) {
	s := newScene(t)
	s.d.notRunning = true
	s.d.logs = "starting\nfatal: no config\n"
	res, err := Observe(context.Background(), waitErrDocker{s.d, errors.New("unexpected EOF")}, s.o)
	if err != nil {
		t.Fatal(err)
	}
	if res.ExitCode != -1 || res.StopStatus != "unknown (unexpected EOF)" || !strings.Contains(res.StopWarning, "status unknown (unexpected EOF)") {
		t.Errorf("ExitCode = %d, StopStatus = %q, StopWarning = %q", res.ExitCode, res.StopStatus, res.StopWarning)
	}
	n := 0
	for _, w := range res.Warnings {
		if w == res.StopWarning {
			n++
		}
	}
	if n != 1 {
		t.Errorf("StopWarning is %d times in Warnings: %q", n, res.Warnings)
	}
}

// shapes beyond those of TestDigestSupersetRandomized: zero-width and control characters, invalid
// UTF-8, multi-byte runes, a single huge line, blank-looking lines.
func nonans7Gens(rng *rand.Rand) []func() string {
	pick := func(xs ...string) string { return xs[rng.Intn(len(xs))] }
	return []func() string{
		func() string { return fmt.Sprintf("\tat com.example.S%d.run(S.java:%d)", rng.Intn(9), rng.Intn(900)) },
		func() string { return fmt.Sprintf("\t... %d more", rng.Intn(40)) },
		func() string { return "Caused by: java.io.IOException: missing /etc/app.conf" },
		func() string { return "goroutine 1 [running]:" },
		func() string { return fmt.Sprintf("main.f%d(0x%x)", rng.Intn(9), rng.Intn(4096)) },
		func() string {
			return fmt.Sprintf("\t%s/main.go:%d +0x%x", pick("", "/src"), rng.Intn(300), rng.Intn(256))
		},
		func() string {
			return fmt.Sprintf("    at Object.<anonymous> (/app/s%d.js:%d:%d)", rng.Intn(9), rng.Intn(99), rng.Intn(40))
		},
		func() string { return "\u200b\u200b" },
		func() string { return "\ufeff" + pick("BOM line", "") },
		func() string { return "zero\u200bwidth\u2060joined\u2028sep" },
		func() string { return "bell\x07 nul\x00 esc\x1b[0m del\x7f" },
		func() string { return "invalid \xff\xfe bytes \xe6\x97 cut rune" },
		func() string { return strings.Repeat("日本語", 50+rng.Intn(400)) },
		func() string { return strings.Repeat("é", rng.Intn(800)) + "x" },
		func() string { return "huge " + strings.Repeat("y", 1000+rng.Intn(6000)) },
		func() string { return "\u00a0\u0085\u3000" },
		func() string { return "" },
		func() string { return strings.Repeat(" ", rng.Intn(40)) + "\t" },
		func() string { return "progress 10%\rprogress 100%" },
		func() string { return fmt.Sprintf("filler %d", rng.Intn(100000)) },
		func() string { return "ERROR could not bind :8080" },
		func() string { return "Description:" },
	}
}

func nonans7Log(rng *rand.Rand, gens []func() string) string {
	switch rng.Intn(20) {
	case 0:
		// one huge line, no newline at all
		return strings.Repeat("z", 1+rng.Intn(9000))
	case 1:
		// only blanks once cleaned
		return strings.Repeat(" \u200b\x07\t\x00\ufeff\n", 1+rng.Intn(50))
	}
	lines := 1 + rng.Intn(250)
	size := 64 + rng.Intn(8*1024)
	var b strings.Builder
	for i := 0; i < lines && b.Len() < size; i++ {
		b.WriteString(gens[rng.Intn(len(gens))]())
		b.WriteString([]string{"\n", "\n", "\r\n", "\n\n"}[rng.Intn(4)])
	}
	logs := b.String()
	switch rng.Intn(5) {
	case 0:
		logs += strings.Repeat(" ", rng.Intn(300)) + "\x07"
	case 1:
		logs += "\x00\u200b"
	case 2:
		logs += "\xff"
	}
	return logs
}

func nonans7Run(t *testing.T, seed int64, n int) {
	rng := rand.New(rand.NewSource(seed))
	gens := nonans7Gens(rng)
	for i := 0; i < n; i++ {
		logs := nonans7Log(rng, gens)
		name := fmt.Sprintf("seed %d log %d", seed, i)
		if strings.TrimSpace(textclean.Clean(logsOut(logs), true)) == "" {
			res := stoppedResultOf(t, logs)
			if res.StoppedLog != "" || LogDigest(res.StoppedLog, res.StoppedHeadBytes) != "" {
				t.Errorf("%s: blank log gives %q", name, res.StoppedLog)
			}
			continue
		}
		checkDigest(t, name, logs)
		if t.Failed() {
			return
		}
	}
}

func TestDigestSupersetMoreSeeds(t *testing.T) {
	nonans7Run(t, 22, 2000)
	for _, seed := range []int64{1, 2, 3, 1234567} {
		nonans7Run(t, seed, 400)
	}
}

// keptLog on its own, cheap enough for many inputs: the caps, UTF-8, never blank, trimmed, and the
// first three lines of the last KiB are the same in the kept text as in the input.
func TestKeptLogProperties(t *testing.T) {
	rng := rand.New(rand.NewSource(2222))
	gens := nonans7Gens(rng)
	untrimmed := 0
	for i := 0; i < 20000; i++ {
		text := strings.TrimSpace(textclean.Clean(nonans7Log(rng, gens), true))
		if text == "" {
			continue
		}
		got := keptLog(text)
		if len(got) > stoppedKeptBytes || !utf8.ValidString(got) || strings.TrimSpace(got) == "" {
			t.Fatalf("log %d: keptLog = %d bytes, valid %v, input %q", i, len(got), utf8.ValidString(got), text)
		}
		if got != strings.TrimSpace(got) {
			untrimmed++
		}
		// the head is read where HeadBytes says, not from the length of the kept text
		want, have := firstVersionHead(text), headAt(got, HeadBytes(text))
		if strings.Join(want, "\n") != strings.Join(have, "\n") {
			t.Fatalf("log %d: head %q, kept head %q", i, want, have)
		}
	}
	if untrimmed > 0 {
		t.Errorf("keptLog returned %d texts that are not trimmed", untrimmed)
	}
}

// Result.StoppedLog is documented as trimmed: a frame removed at the start of the text before the
// last KiB leaves the blank line after it at the start.
func TestStoppedLogIsTrimmed(t *testing.T) {
	logs := "\tat com.example.Boot.run(Boot.java:1)\n\nstarting the server\n" + strings.Repeat("filler line of the log, text text\n", 40) + "fatal: no config"
	res := stoppedResultOf(t, logs)
	if res.StoppedLog != strings.TrimSpace(res.StoppedLog) {
		t.Errorf("StoppedLog starts with %q", res.StoppedLog[:10])
	}
}

// A line of more than a KiB that ends just before the last KiB: the cut of keptLog at 2 KiB drops it
// and the kept text is the last KiB, exactly stoppedLogBytes long. LogDigest then does not drop the
// first line of it, as the first version did, and its head is shifted by one line: the third line
// of the first version is not in the digest.
func TestLongLineEndingAtTheKiBKeepsTheHead(t *testing.T) {
	head := "first line\nsecond line\nthird line\nfourth line\n"
	last := "end a\nend b"
	var fill strings.Builder
	for n := 1024 - len(head) - len(last); n > 0; {
		k := min(n, 40)
		fill.WriteString(strings.Repeat("f", k-1) + "\n")
		n -= k
	}
	tail := head + fill.String() + last
	if len(tail) != stoppedLogBytes {
		t.Fatalf("tail of %d bytes", len(tail))
	}
	logs := "start\n" + strings.Repeat("y", 1500) + "\n" + tail
	checkDigest(t, "boundary", logs)
}

// The lines before the last KiB are all frames and the KiB starts at a line: keptLog removes the
// frames, the kept text is the last KiB alone, and LogDigest does not drop its first line as the
// first version did.
func TestFramesBeforeTheKiBKeepTheHead(t *testing.T) {
	head := "first line\nsecond line\nthird line\nfourth line\n"
	last := "end a\nend b"
	var fill strings.Builder
	for n := 1024 - len(head) - len(last); n > 0; {
		k := min(n, 40)
		fill.WriteString(strings.Repeat("f", k-1) + "\n")
		n -= k
	}
	tail := head + fill.String() + last
	if len(tail) != stoppedLogBytes {
		t.Fatalf("tail of %d bytes", len(tail))
	}
	logs := strings.Repeat("\tat com.example.Boot.run(Boot.java:1)\n", 20) + tail
	checkDigest(t, "frames", logs)
}

// digestOf is the digest of a whole output as noteStopped has it (trimmed), with the head measured
// on it.
func digestOf(log string) string {
	log = strings.TrimSpace(log)
	return LogDigest(log, HeadBytes(log))
}

// headAt is the first three non-empty lines of the last n bytes of log.
func headAt(log string, n int) []string {
	tail := strings.ToValidUTF8(log[max(0, len(log)-n):], "")
	var head []string
	for _, l := range strings.Split(tail, "\n") {
		if l = strings.TrimSpace(l); l != "" && len(head) < 3 {
			head = append(head, l)
		}
	}
	return head
}

// linesOf is n bytes (n >= 2) of lines of distinct text that end with a newline.
func linesOf(prefix string, n int) string {
	if n < 12 {
		return strings.Repeat("a", n-1) + "\n"
	}
	var b strings.Builder
	for i := 0; b.Len() < n; i++ {
		size := 30
		if rem := n - b.Len(); rem < 42 {
			size = rem
		}
		label := fmt.Sprintf("%s%03d ", prefix, i)
		b.WriteString(label + strings.Repeat("x", size-1-len(label)) + "\n")
	}
	return b.String()
}

// The boundary of the last KiB and of the 2 KiB, with lines that start or end exactly at the cut:
// the head of the digest is the first version's, whatever the length of the output is.
func TestHeadBoundaries(t *testing.T) {
	for _, total := range []int{1023, 1024, 1025, 2047, 2048, 2049} {
		for d := -2; d <= 2; d++ {
			// a newline ends the byte at pos-1: the last KiB starts at a line (d = 0) or d bytes away
			pos := total - 1024 + d
			var text string
			if pos > 1 {
				text = linesOf("a", pos) + linesOf("b", total-pos-1) + "z"
			} else {
				text = linesOf("b", total-1) + "z"
			}
			if len(text) != total {
				t.Fatalf("total %d d %d: built %d bytes", total, d, len(text))
			}
			name := fmt.Sprintf("total %d d %d", total, d)
			checkDigest(t, name, text)
			res := stoppedResultOf(t, text)
			if res.StoppedHeadBytes != HeadBytes(strings.TrimSpace(textclean.Clean(text, true))) || res.StoppedHeadBytes > stoppedLogBytes {
				t.Errorf("%s: StoppedHeadBytes = %d", name, res.StoppedHeadBytes)
			}
			if got, want := headAt(res.StoppedLog, res.StoppedHeadBytes), firstVersionHead(text); strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Errorf("%s: kept head %q, want %q", name, got, want)
			}
		}
	}
}
