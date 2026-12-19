package observe

import (
	"fmt"
	"math/rand"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/AngeloRubens/dock2nano/internal/textclean"
)

// oracleClean is the text noteStopped works on: trimmed, control characters removed, trimmed.
func oracleClean(raw string) string {
	return strings.TrimSpace(textclean.Clean(strings.TrimSpace(raw), true))
}

// oracleRefTail is an independent reference of the end of the output that the first version showed
// the head of (e87c3b7): the last 1024 bytes, without the bytes up to and including the first
// newline when one is there and is not the last byte; invalid bytes dropped.
func oracleRefTail(text string) string {
	start := 0
	if len(text) > 1024 {
		start = len(text) - 1024
		for j := start; j < len(text); j++ {
			if text[j] == '\n' {
				if j != len(text)-1 {
					start = j + 1
				}
				break
			}
		}
	}
	b := []byte(text[start:])
	var out []byte
	for len(b) > 0 {
		r, n := utf8.DecodeRune(b)
		if r == utf8.RuneError && n == 1 {
			b = b[1:]
			continue
		}
		out = append(out, b[:n]...)
		b = b[n:]
	}
	return string(out)
}

func oracleLines(s string) []string {
	var ls []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimFunc(l, unicode.IsSpace); l != "" {
			ls = append(ls, l)
		}
	}
	return ls
}

var oracleGap = regexp.MustCompile(`^\((\d+) lines? not shown\)$`)

// oracleCheck is the property on one cleaned text: the head of the first version is in the digest as
// three consecutive items, at the place of those lines in the kept log, and headBytes stays within
// the kept log and points at the same bytes as in the text.
func oracleCheck(text string) string {
	hb := HeadBytes(text)
	log := keptLog(text)
	d := LogDigest(log, hb)
	refTail := oracleRefTail(text)
	head := oracleLines(refTail)
	if len(head) > 3 {
		head = head[:3]
	}
	if hb < 0 || hb > stoppedLogBytes {
		return fmt.Sprintf("headBytes %d", hb)
	}
	// headBytes points at the same bytes in the kept log as in the text
	if hb <= len(log) {
		if log[len(log)-hb:] != text[len(text)-hb:] {
			return fmt.Sprintf("the last %d bytes of the kept log are not those of the text", hb)
		}
	} else if strings.TrimSpace(text[len(text)-hb:]) != log {
		return fmt.Sprintf("headBytes %d > kept log %d and the log is not the trimmed end", hb, len(log))
	}
	if len(d) > digestBytes || !utf8.ValidString(d) || !utf8.ValidString(log) || len(log) > stoppedKeptBytes {
		return fmt.Sprintf("caps: digest %d, log %d", len(d), len(log))
	}
	if len(head) == 0 {
		if text != "" && d == "" {
			return "empty digest for a text that is not blank"
		}
		return ""
	}
	join := strings.Join(head, " | ")
	// the number of lines of the kept log before the head
	before := len(oracleLines(log)) - len(oracleLines(refTail))
	if before < 0 {
		before = 0
	}
	for from := 0; ; {
		k := strings.Index(d[from:], join)
		if k < 0 {
			return fmt.Sprintf("head %q not at its place in the digest %q (lines before %d)", head, d, before)
		}
		k += from
		at := k == 0 || strings.HasSuffix(d[:k], " | ")
		end := k+len(join) == len(d) || strings.HasPrefix(d[k+len(join):], " | ")
		if at && end {
			n := 0
			if k > 0 {
				for _, item := range strings.Split(d[:k-3], " | ") {
					if m := oracleGap.FindStringSubmatch(item); m != nil {
						v, _ := strconv.Atoi(m[1])
						n += v
					} else {
						n++
					}
				}
			}
			if n == before {
				return ""
			}
		}
		from = k + 1
	}
}

var oracleFills = []string{
	"abcdefghij klmnopqrstuvwxyz 0123456789\n",
	"\tat com.x.Y.m(Y.java:12)\n",
	"goroutine 1 [running]:\nmain.main()\n\t/src/main.go:8 +0x17\n",
	"日本語テキスト\r\n",
	"  leading blank\n\n   \n",
	"nul\x00here\x07\x1b[0m\n",
	strings.Repeat("x", 1023) + "\n",
	strings.Repeat("y", 1024) + "\n",
	strings.Repeat("é", 600) + "\n",
	"Caused by: boom\n\t... 3 more\n",
	"z",
	"​​\n",
	"    at Object.<anonymous> (/app/s.js:1:2)\n",
	"ERROR one\nDescription:\nthe cause\n",
}

// oracleText is a raw output of total bytes of the fill, rotated by phase, with a newline forced at
// each of nl (when in range), a rune put across cut when rune is set, and a last byte that is not a
// blank.
func oracleText(fill string, total, phase int, nl []int, runeAt int) string {
	if total <= 0 {
		return ""
	}
	b := make([]byte, total)
	for i := range b {
		b[i] = fill[(i+phase)%len(fill)]
	}
	if runeAt >= 1 && runeAt+2 < total {
		copy(b[runeAt-1:], "日")
	}
	for _, p := range nl {
		if p >= 0 && p < total {
			b[p] = '\n'
		}
	}
	b[total-1] = 'q'
	return string(b)
}

// The head of the first version (independent reference) is in the digest, at its place, for every
// boundary: outputs around 1 KiB, 2 KiB and 3 KiB (3 bytes either side of each), newlines at every
// offset within 3 bytes of the cut of 1 KiB and of the cut of 2 KiB (each varied with the other
// absent or at the cut), runes across the cut, CRLF, NUL, leading blanks, frames only, one huge
// line, lines of 1024 bytes. The grid is a subset of the one the reviewer ran (about 505000 texts,
// 80 s of CI): totals within 3 (not 6) bytes of the cuts, 2 phases (not 4), and the two newlines
// varied one against the other absent or at its cut (not the full 8 x 8 product); every offset of
// each cut is still there.
func TestHeadOracleBoundaries(t *testing.T) {
	var totals []int
	for _, c := range []int{1024, 2048, 3072} {
		for d := -3; d <= 3; d++ {
			totals = append(totals, c+d)
		}
	}
	totals = append(totals, 1, 2, 3, 500, 1500, 2500, 4096, 6000)
	// offsets of a newline from its cut; -4 is no newline
	type pair struct{ o1, o2 int }
	var pairs []pair
	for o := -4; o <= 3; o++ {
		pairs = append(pairs, pair{o, -4}, pair{-4, o})
		if o != -4 {
			pairs = append(pairs, pair{o, 0}, pair{0, o})
		}
	}
	fails := 0
	n := 0
	for _, fill := range oracleFills {
		for _, total := range totals {
			for phase := 0; phase < 2; phase++ {
				for _, pr := range pairs {
					for _, rn := range []int{-1, 0, 1} {
						nl := []int{}
						if pr.o1 > -4 {
							nl = append(nl, total-1024+pr.o1)
						}
						if pr.o2 > -4 {
							nl = append(nl, total-2048+pr.o2)
						}
						runeAt := -1
						if rn >= 0 {
							runeAt = total - 1024 + rn
						}
						raw := oracleText(fill, total, phase, nl, runeAt)
						n++
						if msg := oracleCheck(oracleClean(raw)); msg != "" {
							fails++
							if fails <= 5 {
								t.Errorf("fill %q total %d phase %d o1 %d o2 %d rune %d: %s\nraw %q", fill[:min(len(fill), 20)], total, phase, pr.o1, pr.o2, rn, msg, raw)
							}
						}
					}
				}
			}
		}
	}
	if fails > 0 {
		t.Errorf("%d of %d texts fail", fails, n)
	}
	t.Logf("%d texts", n)
}

// The same oracle on a large deterministic corpus of mixed lines.
func TestHeadOracleCorpus(t *testing.T) {
	rng := rand.New(rand.NewSource(2323))
	gens := nonans7Gens(rng)
	fails := 0
	for i := 0; i < 60000; i++ {
		var raw string
		if i%3 == 0 {
			raw = nonans7Log(rng, gens)
		} else {
			// mixed fills, cut anywhere
			var b strings.Builder
			for b.Len() < 200+rng.Intn(5000) {
				f := oracleFills[rng.Intn(len(oracleFills))]
				if rng.Intn(4) == 0 {
					f = f[:rng.Intn(len(f))+1]
				}
				b.WriteString(f)
			}
			raw = b.String()
		}
		raw = strings.ReplaceAll(raw, "|", "!")
		if msg := oracleCheck(oracleClean(raw)); msg != "" {
			fails++
			if fails <= 5 {
				t.Errorf("text %d: %s\nraw %q", i, msg, raw)
			}
		}
	}
	if fails > 0 {
		t.Errorf("%d texts fail", fails)
	}
}

// The real path (noteStopped through Observe) on the boundaries: the head of the reference is in
// the digest of the Result and in the warning, as three consecutive items.
func TestHeadOracleThroughObserve(t *testing.T) {
	fails := 0
	for _, fill := range []string{oracleFills[0], oracleFills[1], oracleFills[3], oracleFills[4], oracleFills[6], oracleFills[10]} {
		for _, total := range []int{1022, 1023, 1024, 1025, 1026, 2046, 2047, 2048, 2049, 2050} {
			for o1 := -3; o1 <= 3; o1++ {
				raw := oracleText(fill, total, 0, []int{total - 1024 + o1}, -1)
				res := stoppedResultOf(t, raw)
				head := oracleLines(oracleRefTail(oracleClean(logsOut(raw))))
				if len(head) > 3 {
					head = head[:3]
				}
				join := strings.Join(head, " | ")
				d := LogDigest(res.StoppedLog, res.StoppedHeadBytes)
				if !containsItems(d, join) || !strings.Contains(res.StopWarning, join) {
					fails++
					if fails <= 5 {
						t.Errorf("fill %q total %d o1 %d: head %q, digest %q", fill[:min(len(fill), 20)], total, o1, head, d)
					}
				}
			}
		}
	}
}

// A Result built without StoppedHeadBytes (0): no panic, and the digest is not empty.
func TestZeroHeadBytes(t *testing.T) {
	log := "one\ntwo\nthree\nfour\nfive"
	if d := LogDigest(log, 0); d == "" {
		t.Errorf("empty digest")
	}
	for _, hb := range []int{-5, 0, 1, 3, len(log), len(log) + 10, 5000} {
		_ = LogDigest(log, hb)
		_ = LogDigest("", hb)
		_ = LogDigest("日本", hb)
		_ = LogDigest("日本", 1)
	}
}
