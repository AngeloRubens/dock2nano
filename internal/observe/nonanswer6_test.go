package observe

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/AngeloRubens/dock2nano/internal/textclean"
)

// logsOut is what the fake docker gives back for logs (the last logLines lines).
func logsOut(logs string) string {
	all := strings.Split(strings.TrimRight(logs, "\n"), "\n")
	if len(all) > logLines {
		all = all[len(all)-logLines:]
	}
	return strings.Join(all, "\n")
}

// firstVersionHead is the head of the first version: the first three non-empty lines of the last KiB
// of the output, trimmed, with the control characters removed.
func firstVersionHead(out string) []string {
	text := strings.TrimSpace(textclean.Clean(strings.TrimSpace(out), true))
	tail := text
	if len(tail) > stoppedLogBytes {
		tail = tail[len(tail)-stoppedLogBytes:]
		if i := strings.Index(tail, "\n"); i >= 0 && i < len(tail)-1 {
			tail = tail[i+1:]
		}
		tail = strings.ToValidUTF8(tail, "")
	}
	var head []string
	for _, l := range strings.Split(tail, "\n") {
		if l = strings.TrimSpace(l); l != "" && len(head) < 3 {
			head = append(head, l)
		}
	}
	return head
}

// containsItems says whether join (items joined by " | ") is a run of whole items of the digest d.
func containsItems(d, join string) bool {
	for from := 0; from <= len(d); {
		k := strings.Index(d[from:], join)
		if k < 0 {
			return false
		}
		k += from
		if (k == 0 || strings.HasSuffix(d[:k], " | ")) && (k+len(join) == len(d) || strings.HasPrefix(d[k+len(join):], " | ")) {
			return true
		}
		from = k + 1
	}
	return false
}

func checkDigest(t *testing.T, name, logs string) {
	t.Helper()
	res := stoppedResultOf(t, logs)
	w := ""
	for _, x := range res.Warnings {
		if strings.HasPrefix(x, "the container stopped with status 1") {
			w = x
		}
	}
	if w == "" {
		t.Fatalf("%s: no stopped warning: %q", name, res.Warnings)
	}
	d := LogDigest(res.StoppedLog, res.StoppedHeadBytes)
	// the three lines are three consecutive items of the digest, in order, not three places
	head := firstVersionHead(logsOut(logs))
	if join := strings.Join(head, " | "); len(head) > 0 {
		if !containsItems(d, join) {
			t.Errorf("%s: the head %q is not consecutive items of the digest %q\nlog %q", name, head, d, logs)
		}
		if !strings.Contains(w, join) {
			t.Errorf("%s: the head %q is not consecutive in the warning %q", name, head, w)
		}
	}
	if len(d) > digestBytes {
		t.Errorf("%s: digest of %d bytes", name, len(d))
	}
	if len(res.StoppedLog) > stoppedKeptBytes {
		t.Errorf("%s: StoppedLog of %d bytes", name, len(res.StoppedLog))
	}
	if !utf8.ValidString(d) || !utf8.ValidString(w) || !utf8.ValidString(res.StoppedLog) {
		t.Errorf("%s: not valid UTF-8: %q", name, d)
	}
}

// The superset property on many logs of realistic shapes, with a fixed seed.
func TestDigestSupersetRandomized(t *testing.T) {
	rng := rand.New(rand.NewSource(21))
	pick := func(xs ...string) string { return xs[rng.Intn(len(xs))] }
	gens := []func() string{
		func() string {
			return fmt.Sprintf("\tat com.example.svc%d.Service.run(Service.java:%d)", rng.Intn(9), rng.Intn(900))
		},
		func() string {
			return fmt.Sprintf("\t... %d more", rng.Intn(40))
		},
		func() string {
			return "Caused by: java.io.IOException: /etc/app" + fmt.Sprint(rng.Intn(9)) + ".conf"
		},
		func() string {
			return "Exception in thread \"main\" java.lang.IllegalStateException: no config"
		},
		func() string {
			return fmt.Sprintf("    at Module._compile (node:internal/modules/cjs/loader:%d:14)", rng.Intn(2000))
		},
		func() string {
			return fmt.Sprintf("    at Object.<anonymous> (/app/server%d.js:%d:%d)", rng.Intn(9), rng.Intn(99), rng.Intn(40))
		},
		func() string {
			return "Error: Cannot find module 'express'"
		},
		func() string {
			return "Traceback (most recent call last):"
		},
		func() string {
			return fmt.Sprintf("  File \"/usr/lib/python3/app%d.py\", line %d, in main", rng.Intn(9), rng.Intn(500))
		},
		func() string {
			return "ModuleNotFoundError: No module named 'flask'"
		},
		func() string {
			return "goroutine 1 [running]:"
		},
		func() string {
			return "goroutine 1 gp=0xc000002380 m=0 mp=0x1e8a0a0 [running]:"
		},
		func() string {
			return fmt.Sprintf("main.f%d(0x%x)", rng.Intn(9), rng.Intn(4096))
		},
		func() string {
			return fmt.Sprintf("\t%s/main.go:%d +0x%x", pick("", "/src", "github.com/x/y"), rng.Intn(300), rng.Intn(256))
		},
		func() string {
			return "panic: runtime error: invalid memory address or nil pointer dereference"
		},
		func() string {
			return fmt.Sprintf("\tfrom /gems/rack-%d/lib/x.rb:%d:in `call'", rng.Intn(9), rng.Intn(300))
		},
		func() string {
			return "/app/boot.rb:3:in `require': cannot load such file -- pg (LoadError)"
		},
		func() string {
			return fmt.Sprintf("2026/12/12 10:00:%02d [emerg] 1#1: bind() to 0.0.0.0:80 failed (13: Permission denied)", rng.Intn(60))
		},
		func() string {
			return fmt.Sprintf("2026/12/12 10:00:%02d [notice] 1#1: start worker process %d", rng.Intn(60), rng.Intn(99))
		},
		func() string {
			return "/docker-entrypoint.sh: Configuration complete; ready for start up"
		},
		func() string {
			return "+ exec /usr/local/bin/app --config /etc/app.yml"
		},
		func() string {
			return "sh: 1: java: not found"
		},
		func() string {
			return ""
		},
		func() string {
			return strings.Repeat(" ", rng.Intn(6)) + "\t"
		},
		func() string {
			return "\x1b[32mINFO\x1b[0m server listening on :8080\r"
		},
		func() string {
			return "progress 10%\rprogress 50%\rprogress 100%"
		},
		func() string {
			return "café crème: démarrage du service 日本語のログ " + strings.Repeat("é", rng.Intn(30))
		},
		func() string {
			return "very long " + strings.Repeat("x", 600+rng.Intn(3000))
		},
		func() string {
			return "at least one data directory is required (/var/lib/app is not writable)"
		},
		func() string {
			return fmt.Sprintf("at org.app.Config%d(missing /etc/app.yml)", rng.Intn(9))
		},
		func() string {
			return fmt.Sprintf("filler line %d of the log of a program", rng.Intn(10000))
		},
	}
	for n := 0; n < 400; n++ {
		lines := 1 + rng.Intn(200)
		size := 512 + rng.Intn(5*1024-512)
		var b strings.Builder
		for i := 0; i < lines && b.Len() < size; i++ {
			b.WriteString(gens[rng.Intn(len(gens))]())
			b.WriteString(pick("\n", "\n", "\n", "\r\n"))
		}
		logs := b.String()
		switch rng.Intn(6) {
		case 0:
			logs += strings.Repeat(" ", rng.Intn(200)) + "\x07"
		case 1:
			logs += "\x00"
		}
		if strings.TrimSpace(textclean.Clean(logs, true)) == "" {
			continue
		}
		checkDigest(t, fmt.Sprintf("log %d", n), logs)
	}
}

// The output ends with spaces and a control character (a bell, a NUL): TrimSpace runs before Clean,
// so the text that keptLog cuts ends with whitespace, its last KiB as it is starts earlier than
// the last KiB that LogDigest reads once it trims, and the lines between were the frames that
// keptLog removed.
func TestTrailingWhitespaceAfterCleanKeepsTheHead(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 30; i++ {
		fmt.Fprintf(&b, "filler line number %02d of the program log\n", i)
	}
	for i := 0; i < 8; i++ {
		fmt.Fprintf(&b, "\tat com.example.Boot.start%d(Boot.java:%d)\n", i, 100+i)
	}
	for i := 0; i < 24; i++ {
		fmt.Fprintf(&b, "tail line number %02d of the log, text\n", i)
	}
	b.WriteString(strings.Repeat(" ", 300) + "\x07")
	checkDigest(t, "trailing", b.String())
}

// A last line longer than the cut is not dropped to nothing: its tail is kept, and the text is
// never blank when the log is not.
func TestKeptLogOfOneLongLineIsNotBlank(t *testing.T) {
	long := strings.Repeat("a", 3000)
	for _, text := range []string{long, "head\n" + long, long + "\n" + strings.Repeat(" ", 100)} {
		got := keptLog(text)
		if strings.TrimSpace(got) == "" || got != strings.TrimSpace(got) || len(got) > stoppedKeptBytes {
			t.Errorf("keptLog of %d bytes = %d bytes, blank = %v", len(text), len(got), strings.TrimSpace(got) == "")
		}
	}
	// a long first line followed by a short one that is a cut line: the short line is kept
	got := keptLog(long + "\nlast line")
	if !strings.HasSuffix(got, "last line") {
		t.Errorf("tail = %q", got[len(got)-20:])
	}
}

// containsItems finds a run of whole items, not a text that is spread over items or inside one.
func TestContainsItems(t *testing.T) {
	for _, c := range []struct {
		d, join string
		want    bool
	}{
		{"a | b | c", "a | b", true},
		{"x | a | b", "a | b", true},
		{"a | b", "a | b", true},
		{"a | (1 line not shown) | b", "a | b", false},
		{"a | x | b", "a | b", false},
		{"xa | b", "a | b", false},
		{"a | bx", "a | b", false},
		{"b | a", "a | b", false},
		{"a | b", "a | b | c", false},
		{"xa | b | a | b", "a | b", true},
	} {
		if got := containsItems(c.d, c.join); got != c.want {
			t.Errorf("containsItems(%q, %q) = %v", c.d, c.join, got)
		}
	}
}
