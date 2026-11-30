package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/dockerfile"
)

// runPrebuild writes the files in a new context, parses df and runs the checks.
func runPrebuild(t *testing.T, df string, files map[string]string, mut func(*prebuildInput)) []string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f, err := dockerfile.Parse(strings.NewReader(df))
	if err != nil {
		t.Fatal(err)
	}
	in := prebuildInput{File: f, ContextDir: dir, Single: true}
	if mut != nil {
		mut(&in)
	}
	return prebuildChecks(in)
}

// count returns how many warnings contain sub.
func count(ws []string, sub string) int {
	n := 0
	for _, w := range ws {
		if strings.Contains(w, sub) {
			n++
		}
	}
	return n
}

func TestPrebuildArgs(t *testing.T) {
	rows := []struct {
		name string
		df   string
		mut  func(*prebuildInput)
		want []string // names of the ARGs that are warned about
	}{
		{"global used in FROM", "ARG V\nFROM alpine:${V}\n", nil, []string{"V"}},
		{"global used in FROM without braces", "ARG V\nFROM alpine:$V\n", nil, []string{"V"}},
		{"global not used in FROM", "ARG V\nFROM alpine\n", nil, nil},
		{"global that is only part of a word", "ARG V\nFROM alpine:$VERSION\n", nil, nil},
		{"inline default with :-", "ARG V\nFROM alpine:${V:-3.19}\n", nil, nil},
		{"inline default with -", "ARG V\nFROM alpine:${V-3.19}\n", nil, nil},
		{"empty inline default with :-", "ARG V\nFROM alpine${V:-}\n", nil, nil},
		{"empty inline default with -", "ARG V\nFROM alpine${V-}\n", nil, nil},
		{"alternative with :+", "ARG V\nFROM alpine${V:+x}\n", nil, nil},
		{"alternative with +", "ARG V\nFROM alpine${V+x}\n", nil, nil},
		{"required with :?", "ARG V\nFROM alpine:${V:?needed}\n", nil, []string{"V"}},
		{"global with default", "ARG V=3\nFROM alpine:${V}\n", nil, nil},
		{"global with empty default", "ARG V=\nFROM alpine:${V}\n", nil, nil},
		{"stage without default", "FROM alpine\nARG VERSION\nRUN echo $VERSION\n", nil, []string{"VERSION"}},
		{"stage with default", "FROM alpine\nARG VERSION=1\n", nil, nil},
		{"stage redeclares a global default", "ARG VERSION=1\nFROM alpine\nARG VERSION\nRUN echo $VERSION\n", nil, nil},
		{"stage redeclares a global without default", "ARG VERSION\nFROM alpine\nARG VERSION\nRUN echo $VERSION\n", nil, []string{"VERSION"}},
		{"given", "FROM alpine\nARG VERSION\nRUN echo $VERSION\n", func(in *prebuildInput) { in.Args = map[string]string{"VERSION": "1"} }, nil},
		{"given empty", "FROM alpine\nARG VERSION\nRUN echo $VERSION\n", func(in *prebuildInput) { in.Args = map[string]string{"VERSION": ""} }, nil},
		{"predefined", "FROM alpine\nARG TARGETARCH\nARG http_proxy\nARG HTTPS_PROXY\nRUN echo $TARGETARCH $http_proxy $HTTPS_PROXY\n", nil, nil},
		{"predefined of buildkit", "FROM alpine\nARG BUILDKIT_INLINE_CACHE\nARG SOURCE_DATE_EPOCH\nRUN echo $BUILDKIT_INLINE_CACHE $SOURCE_DATE_EPOCH\n", nil, nil},
		{"lower case is not predefined", "FROM alpine\nARG targetarch\nRUN echo $targetarch\n", nil, []string{"targetarch"}},
		{"twice is one warning", "FROM alpine AS a\nARG X\nRUN echo $X\nFROM alpine\nARG X\nRUN echo $X\nCOPY --from=a /a /a\n", nil, []string{"X"}},
		{"stage that is not built", "FROM alpine AS a\nARG X\nRUN echo $X\nFROM alpine AS b\nARG Y\nRUN echo $Y\n", func(in *prebuildInput) { in.Target = "b" }, []string{"Y"}},
		{"stage copied from is built", "FROM alpine AS a\nARG X\nRUN echo $X\nFROM alpine AS b\nCOPY --from=a /a /a\n", func(in *prebuildInput) { in.Target = "b" }, []string{"X"}},
		{"earlier declaration without default, later one with", "FROM alpine\nARG V\nARG V=${V:-x}\nRUN echo $V\n", nil, nil},
		{"only read with :-", "FROM alpine\nARG U\nRUN U=${U:-http://example.com}; echo $U\n", nil, nil},
		{"default form and a plain read after it, no assignment", "FROM alpine\nARG V\nRUN echo \"${V:-dev}\" && curl -fLO https://x/v$V/app.tgz\n", nil, []string{"V"}},
		{"assignment then plain read", "FROM alpine\nARG V\nRUN V=${V:-dev}; echo $V\n", nil, nil},
		{"export then plain read", "FROM alpine\nARG V\nRUN export V=${V:-dev} && echo $V\n", nil, nil},
		{"plain read in the value of the assignment", "FROM alpine\nARG V\nRUN W=$V; V=x; echo $V\n", nil, []string{"V"}},
		{"assigning expansion then plain read", "FROM alpine\nARG V\nRUN echo ${V:=x} $V\n", nil, nil},
		{"assigning expansion is not a read", "FROM alpine\nARG V\nRUN echo ${V:=x}\n", nil, nil},
		{"single quoted is not a read", "FROM alpine\nARG V\nRUN echo '$V'\n", nil, nil},
		{"double quoted is a read", "FROM alpine\nARG V\nRUN echo \"$V\"\n", nil, []string{"V"}},
		{"escaped is not a read", "FROM alpine\nARG V\nRUN echo \\$V\n", nil, nil},
		{"two dollars is not a read", "FROM alpine\nARG V\nRUN echo $$V\n", nil, nil},
		{"read in WORKDIR after an ENV default", "FROM alpine\nARG H\nENV H=${H:-/app}\nWORKDIR $H\n", nil, nil},
		{"read in WORKDIR", "FROM alpine\nARG H\nWORKDIR $H\n", nil, []string{"H"}},
		{"read in an earlier WORKDIR when the last one has no reference", "FROM alpine\nARG H\nWORKDIR $H\nWORKDIR /x\n", nil, []string{"H"}},
		{"read in USER", "FROM alpine\nARG U\nUSER $U\n", nil, []string{"U"}},
		{"read in LABEL", "FROM alpine\nARG L\nLABEL a=$L\n", nil, []string{"L"}},
		{"LABEL after an ENV of the name", "FROM alpine\nARG L\nENV L=${L:-x}\nLABEL a=$L\n", nil, nil},
		{"read in EXPOSE", "FROM alpine\nARG P\nEXPOSE $P\n", nil, []string{"P"}},
		{"read in VOLUME", "FROM alpine\nARG P\nVOLUME $P\n", nil, []string{"P"}},
		{"read in STOPSIGNAL", "FROM alpine\nARG P\nSTOPSIGNAL $P\n", nil, []string{"P"}},
		{"CMD and ENTRYPOINT are runtime reads", "FROM alpine\nARG V\nCMD echo $V\nENTRYPOINT echo $V\nHEALTHCHECK CMD echo $V\n", nil, nil},
		{"read before a later default", "FROM alpine\nARG V\nRUN echo $V\nARG V=x\n", nil, []string{"V"}},
		{"read after a later default", "FROM alpine\nARG V\nARG V=x\nRUN echo $V\n", nil, nil},
		{"read on the line of the ARG after it", "FROM alpine\nARG V W=$V\n", nil, []string{"V"}},
		{"read in a stage that builds on this one", "FROM alpine AS a\nARG V\nFROM a\nRUN echo $V\n", nil, []string{"V"}},
		{"read two stages below", "FROM alpine AS a\nARG V\nFROM a AS b\nFROM b\nRUN echo $V\n", nil, []string{"V"}},
		{"stage below declares the name again", "FROM alpine AS a\nARG V\nFROM a\nARG V=1\nRUN echo $V\n", nil, nil},
		{"stage below replaces the ARG by an ENV", "FROM alpine AS a\nARG V\nFROM a\nENV V=1\nRUN echo $V\n", nil, nil},
		{"stage below is not built", "FROM alpine AS a\nARG V\nFROM a AS b\nRUN echo $V\nFROM alpine AS c\nCOPY --from=a /x /x\n", func(in *prebuildInput) { in.Target = "c" }, nil},
		{"read only on the line of a RUN heredoc", "FROM alpine\nARG V\nRUN sh -s -- \"$V\" <<'EOF'\necho $1\nEOF\n", nil, []string{"V"}},
		{"read only on the line of a COPY heredoc", "FROM alpine\nARG V\nCOPY <<EOF /etc/app-$V.conf\nx\nEOF\n", nil, []string{"V"}},
		{"read in an unquoted COPY heredoc", "FROM alpine\nARG V\nCOPY <<EOF /app.conf\nv=$V\nEOF\n", nil, []string{"V"}},
		{"quoted COPY heredoc is not expanded", "FROM alpine\nARG V\nCOPY <<'EOF' /app.conf\nv=$V\nEOF\n", nil, nil},
		{"quoted ADD heredoc is not expanded", "FROM alpine\nARG V\nADD <<'EOF' /app.conf\nv=$V\nEOF\n", nil, nil},
		{"assignment in COPY heredoc content is no assignment", "FROM alpine\nARG V\nCOPY <<EOF /f\nV=x\necho $V\nEOF\n", nil, []string{"V"}},
		{"quoted RUN heredoc is still a shell script", "FROM alpine\nARG V\nRUN <<'EOF'\necho $V\nEOF\n", nil, []string{"V"}},
		{"escaped in a RUN heredoc", "FROM alpine\nARG V\nRUN <<EOF\necho \\$V\nEOF\n", nil, nil},
		{"single quoted in a RUN heredoc", "FROM alpine\nARG V\nRUN <<EOF\necho '$V'\nEOF\n", nil, nil},
		{"assignment in a RUN heredoc", "FROM alpine\nARG V\nRUN <<EOF\nV=${V:-x}\necho $V\nEOF\n", nil, nil},
		{"ENV before the ARG wins", "FROM alpine\nENV V=1\nARG V\nRUN echo $V\n", nil, nil},
		{"ENV of the stage it builds on before the ARG wins", "FROM alpine AS a\nENV V=1\nFROM a\nARG V\nRUN echo $V\n", nil, nil},
		{"read in the stage below before its own ARG", "FROM alpine AS a\nARG V\nFROM a\nRUN echo $V\nARG V=1\n", nil, []string{"V"}},
		{"assignment in front of a command is not one", "FROM alpine\nARG V\nRUN V=x make && echo $V\n", nil, []string{"V"}},
		{"assignment as an argument is not one", "FROM alpine\nARG V\nRUN make V=1; echo $V\n", nil, []string{"V"}},
		{"assignment in quotes is not one", "FROM alpine\nARG V\nRUN echo 'a V=1'; echo $V\n", nil, []string{"V"}},
		{"assignment in parentheses is not one", "FROM alpine\nARG V\nRUN (V=x); echo $V\n", nil, []string{"V"}},
		{"export then plain read after a semicolon", "FROM alpine\nARG V\nRUN export V=x; echo $V\n", nil, nil},
		{"two assignments then plain read", "FROM alpine\nARG V\nRUN W=y V=x; echo $V\n", nil, nil},
		{"assignment in the middle of a chain", "FROM alpine\nARG V\nRUN make && V=x && echo $V\n", nil, nil},
		{"assignment with a command substitution", "FROM alpine\nARG V\nRUN V=${V:-$(a; b | c)} && echo $V\n", nil, nil},
		{"escaped dollar alone in COPY", "FROM alpine\nARG V\nCOPY \\$V /x\n", nil, nil},
		{"escaped dollar in the destination", "FROM alpine\nARG V\nCOPY . /d/\\$V\n", nil, nil},
		{"dollar in the destination", "FROM alpine\nARG V\nCOPY . /d/$V\n", nil, []string{"V"}},
		{"escaped dollar next to a reference", "FROM alpine\nARG V\nCOPY . \\$V-$W\n", nil, nil},
		{"reference next to an escaped dollar", "FROM alpine\nARG W\nCOPY . \\$V-$W\n", nil, []string{"W"}},
		{"RUN mount option", "FROM alpine\nARG V\nRUN --mount=type=cache,id=$V,target=/c echo hi\n", nil, []string{"V"}},
		{"ADD checksum option", "FROM alpine\nARG V\nADD --checksum=$V https://example.com/y /y\n", nil, []string{"V"}},
		{"COPY option", "FROM alpine\nARG V\nCOPY --exclude=$V . /a\n", nil, []string{"V"}},
		{"RUN heredoc for another command, assignment in the body is no assignment", "FROM alpine\nARG V\nRUN cat <<EOF > /f\nV=x\necho $V\nEOF\n", nil, []string{"V"}},
		{"RUN heredoc with options only is a script", "FROM alpine\nARG V\nRUN --mount=type=cache,target=/c <<EOF\nV=${V:-x}\necho $V\nEOF\n", nil, nil},
		{"RUN heredoc for another command, quoted delimiter", "FROM alpine\nARG V\nRUN cat <<'EOF'\n$V\nEOF\n", nil, nil},
		{"RUN heredoc for another command, backslash delimiter", "FROM alpine\nARG V\nRUN cat <<\\EOF\n$V\nEOF\n", nil, nil},
		{"RUN heredoc for another command, escaped dollar", "FROM alpine\nARG V\nRUN cat <<EOF\necho \\$V\nEOF\n", nil, nil},
		{"RUN heredoc for another command, apostrophe in the text", "FROM alpine\nARG V\nRUN cat <<EOF\nit's $V\nEOF\n", nil, []string{"V"}},
		{"RUN heredoc for another command with a redirection after the word", "FROM alpine\nARG V\nRUN cat <<EOF>/f\n$V\nEOF\n", nil, []string{"V"}},
		{"COPY heredoc, escaped dollar", "FROM alpine\nARG V\nCOPY <<EOF /f\n\\$V\nEOF\n", nil, nil},
		{"COPY heredoc, apostrophe in the text", "FROM alpine\nARG V\nCOPY <<EOF /f\nit's $V\nEOF\n", nil, []string{"V"}},
		{"assignment with a command substitution in backticks", "FROM alpine\nARG V\nRUN x=`a; V=1`; echo $V\n", nil, []string{"V"}},
		{"assignment in front of a command with a redirection", "FROM alpine\nARG V\nRUN V=x 2>&1 make; echo $V\n", nil, []string{"V"}},
		{"assignment with a redirection", "FROM alpine\nARG V\nRUN V=x >/dev/null; echo $V\n", nil, nil},
		{"assignment with a redirection and a target word", "FROM alpine\nARG V\nRUN V=x > /dev/null; echo $V\n", nil, nil},
		{"read sets the name", "FROM alpine\nARG V\nRUN read V; echo $V\n", nil, nil},
		{"read of another name", "FROM alpine\nARG V\nRUN read W; echo $V\n", nil, []string{"V"}},
		{"for sets the name", "FROM alpine\nARG V\nRUN for V in a b; do echo $V; done\n", nil, nil},
		{"read in the body of a heredoc", "FROM alpine\nARG V\nRUN <<EOF\necho $V\nEOF\n", nil, []string{"V"}},
		{"heredoc without the name", "FROM alpine\nARG V\nRUN <<EOF\necho hi\nEOF\n", nil, nil},
		{"plain and default in the same RUN, then plain in another", "FROM alpine\nARG U\nRUN U=${U:-x}; echo $U\nRUN echo $U\n", nil, []string{"U"}},
		{"only read with -", "FROM alpine\nARG U\nRUN echo ${U-x}\n", nil, nil},
		{"only read with :+", "FROM alpine\nARG U\nRUN echo ${U:+x}\n", nil, nil},
		{"only read with +", "FROM alpine\nARG U\nRUN echo ${U+x}\n", nil, nil},
		{"read with a default and plain", "FROM alpine\nARG U\nRUN echo ${U:-x}\nRUN echo $U\n", nil, []string{"U"}},
		{"default form in ENV, then ENV replaces the ARG", "FROM alpine\nARG T\nENV T=${T:-Asia}\nRUN ln -sf /z/${T} /l\n", nil, nil},
		{"never referenced", "FROM alpine\nARG B\nRUN date\n", nil, nil},
		{"referenced before the declaration only", "FROM alpine\nRUN echo $B\nARG B\n", nil, nil},
		{"read in a COPY", "FROM alpine\nARG V\nCOPY /app-$V.tar.gz /\n", nil, []string{"V"}},
		{"read in a later ARG default", "FROM alpine\nARG V\nARG W=$V\n", nil, []string{"V"}},
		{"stage it builds on is built", "FROM alpine AS a\nARG X\nRUN echo $X\nFROM a AS b\n", func(in *prebuildInput) { in.Target = "b" }, []string{"X"}},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			ws := runPrebuild(t, r.df, nil, r.mut)
			if count(ws, "without a default") != len(r.want) || len(ws) != len(r.want) {
				t.Fatalf("warnings %q, want ARGs %v", ws, r.want)
			}
			for i, n := range r.want {
				if !strings.Contains(ws[i], "ARG "+n+" ") || !strings.Contains(ws[i], "--build-arg "+n+"=VALUE") || !strings.Contains(ws[i], "build.args") {
					t.Errorf("warning %q does not name ARG %s and how to give it", ws[i], n)
				}
			}
		})
	}
}

func TestPrebuildSources(t *testing.T) {
	rows := []struct {
		name   string
		df     string
		files  map[string]string
		target string
		want   []string // sources reported as missing
	}{
		{"present", "FROM alpine\nCOPY app /app\n", map[string]string{"app": "x"}, "", nil},
		{"missing", "FROM alpine\nCOPY app /app\n", nil, "", []string{"app"}},
		{"missing add", "FROM alpine\nADD tool.tar /t\n", nil, "", []string{"tool.tar"}},
		{"directory present", "FROM alpine\nCOPY dist/ /app\n", map[string]string{"dist/a": "x"}, "", nil},
		{"context root", "FROM alpine\nCOPY . /app\n", nil, "", nil},
		{"leading slash is the context", "FROM alpine\nCOPY /app /app\n", map[string]string{"app": "x"}, "", nil},
		{"glob that matches", "FROM alpine\nCOPY bin/* /app\n", map[string]string{"bin/a": "x"}, "", nil},
		{"glob without match", "FROM alpine\nCOPY bin/* /app\n", map[string]string{"other/a": "x"}, "", []string{"bin/*"}},
		{"from stage", "FROM alpine AS a\nFROM alpine\nCOPY --from=a /nope /app\n", nil, "", nil},
		{"url", "FROM alpine\nADD https://example.com/x.tgz /x\n", nil, "", nil},
		{"variable", "FROM alpine\nCOPY bin/$T/app /app\n", map[string]string{"bin/x": "x"}, "", nil},
		{"outside the context", "FROM alpine\nCOPY ../x /x\n", nil, "", nil},
		{"two sources one missing", "FROM alpine\nCOPY a b /d/\n", map[string]string{"a": "x"}, "", []string{"b"}},
		{"same source twice", "FROM alpine\nCOPY a /1\nCOPY a /2\n", nil, "", []string{"a"}},
		{"stage not built", "FROM alpine AS a\nCOPY gone /g\nFROM alpine AS b\n", nil, "b", nil},
		{"double star is not checked", "FROM alpine\nCOPY **/x /x\n", nil, "", nil},
		{"two dots", "FROM alpine\nCOPY .. /x\n", nil, "", nil},
		{"leaves the context after cleaning", "FROM alpine\nCOPY a/../../x /x\n", nil, "", nil},
		{"ARG default", "FROM alpine\nARG DEP=target/dependency\nCOPY ${DEP}/x /x\n", nil, "", []string{"target/dependency/x"}},
		{"ARG default NOT_SET", "FROM alpine\nARG activemq_dist=NOT_SET\nADD $activemq_dist /opt/\n", nil, "", []string{"NOT_SET"}},
		{"ARG default, file present", "FROM alpine\nARG DEP=target/dependency\nCOPY ${DEP}/x /x\n", map[string]string{"target/dependency/x": "x"}, "", nil},
		{"ARG without a default", "FROM alpine\nARG DEP\nCOPY ${DEP}/x /x\n", nil, "", nil},
		{"ENV", "FROM alpine\nENV V=1.22\nCOPY $V/root/ /\n", nil, "", []string{"1.22/root/"}},
		{"ENV after the COPY", "FROM alpine\nCOPY $V/root/ /\nENV V=1.22\n", nil, "", nil},
		{"ARG after the COPY", "FROM alpine\nCOPY ${V}/x /\nARG V=a\n", nil, "", nil},
		{"ARG with a default, ENV, ARG without a default: the ENV stays", "FROM alpine\nARG V=2\nENV V=1\nARG V\nCOPY $V/x /\n", nil, "", []string{"1/x"}},
		{"ENV of the base stage wins over the ARG it inherits", "FROM alpine AS a\nENV V=1\nARG V=2\nFROM a\nCOPY $V/x /\n", nil, "", []string{"1/x"}},
		{"ARG with a default after the ENV wins", "FROM alpine\nENV V=env\nARG V=arg\nCOPY $V/x /\n", nil, "", []string{"arg/x"}},
		{"ARG without a value after the ENV does not replace it", "FROM alpine\nENV V=env\nARG V\nCOPY $V/x /\n", nil, "", []string{"env/x"}},
		{"ARG with a default after the ENV of the stage it builds on wins", "FROM alpine AS a\nENV V=env\nFROM a\nARG V=arg\nCOPY $V/x /\n", nil, "", []string{"arg/x"}},
		{"ENV beats ARG", "FROM alpine\nARG V=arg\nENV V=env\nCOPY $V/x /\n", nil, "", []string{"env/x"}},
		{"ENV of the stage it builds on", "FROM alpine AS a\nENV V=base\nFROM a\nCOPY $V/x /\n", nil, "", []string{"base/x"}},
		{"ARG of the stage it builds on is inherited", "FROM alpine AS a\nARG V=base\nFROM a\nCOPY $V/x /\n", nil, "", []string{"base/x"}},
		{"ARG two stages below is inherited", "FROM alpine AS a\nARG V=base\nFROM a AS b\nFROM b\nCOPY $V/x /\n", nil, "", []string{"base/x"}},
		{"ARG of the stage it builds on without a default", "FROM alpine AS a\nARG V\nFROM a\nCOPY $V/x /\n", nil, "", nil},
		{"own ARG wins over the one it builds on", "FROM alpine AS a\nARG V=base\nFROM a\nARG V=own\nCOPY $V/x /\n", nil, "", []string{"own/x"}},
		{"ARG of a stage that is not its base is not seen", "FROM alpine AS a\nARG V=base\nFROM alpine\nCOPY $V/x /\n", nil, "", nil},
		{"platform ARG with a default is not known", "FROM alpine\nARG TARGETARCH=amd64\nCOPY bin/$TARGETARCH /\n", map[string]string{"bin/x": "x"}, "", nil},
		{"BUILDPLATFORM ARG with a default is not known", "FROM alpine\nARG BUILDOS=linux\nCOPY bin/${BUILDOS}/x /\n", map[string]string{"bin/y": "x"}, "", nil},
		{"escaped dollar is a character of the name", "FROM alpine\nARG V=a\nCOPY \\$V/x /x\n", nil, "", nil},
		{"single quoted dollar is a character of the name", "FROM alpine\nARG V=a\nCOPY '$V/x' /x\n", nil, "", nil},
		{"expanded source with a dollar left in a value", "FROM alpine\nARG A=$B\nCOPY ${A}/x /x\n", nil, "", nil},
		{"global ARG redeclared in the stage", "ARG OS=\"linux\"\nARG ARCH=\"amd64\"\nFROM alpine\nARG OS\nARG ARCH\nCOPY .build/${OS}-${ARCH}/tool /bin/tool\n", nil, "", []string{".build/linux-amd64/tool"}},
		{"global ARG not redeclared", "ARG OS=linux\nFROM alpine\nCOPY .build/${OS}/tool /bin/tool\n", map[string]string{".build/y": "x"}, "", nil},
		{"default form with a default word", "FROM alpine\nARG D=\nCOPY ${D:-dist}/x /x\n", nil, "", []string{"dist/x"}},
		{"default form with a value", "FROM alpine\nARG D=out\nCOPY ${D:-dist}/x /x\n", nil, "", []string{"out/x"}},
		{"alternative form", "FROM alpine\nARG D=y\nCOPY ${D:+alt}/x /x\n", nil, "", []string{"alt/x"}},
		{"alternative form with an empty value", "FROM alpine\nARG D=\nCOPY a${D:+alt}/x /x\n", nil, "", []string{"a/x"}},
		{"form that is not expanded", "FROM alpine\nARG D=abc\nCOPY ${D#a}/x /x\n", nil, "", nil},
		{"value that holds a reference", "FROM alpine\nARG A=b\nARG D=$A\nCOPY ${D}/x /x\n", nil, "", nil},
		{"same missing source in two stages", "FROM alpine AS a\nCOPY gone /g\nFROM alpine AS b\nCOPY --from=a /g /g\nCOPY gone /h\n", nil, "", []string{"gone"}},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			ws := runPrebuild(t, r.df, r.files, func(in *prebuildInput) { in.Target = r.target })
			if got := count(ws, "is not in the build context"); got != len(r.want) {
				t.Fatalf("warnings %q, want missing %v", ws, r.want)
			}
			for i, n := range r.want {
				if !strings.HasPrefix(ws[i], "COPY source "+`"`+n+`"`) && !strings.HasPrefix(ws[i], "ADD source "+`"`+n+`"`) {
					t.Errorf("warning %q does not name %q", ws[i], n)
				}
				if !strings.Contains(ws[i], ".dockerignore is not checked") {
					t.Errorf("warning %q does not say that .dockerignore is not checked", ws[i])
				}
			}
		})
	}
}

func TestPrebuildHints(t *testing.T) {
	const df = "FROM alpine\nCOPY app /app\n"
	const mk = "VERSION=1\nbuild: deps\n\tgo build -o app\nbuild-all:\n\techo\nclean:\n\trm app\nFLAGS := -x\n"
	const wf = "jobs:\n  b:\n    steps:\n      - uses: actions/checkout@v4\n      - run: make release\n      - run: echo hi\n"
	rows := []struct {
		name  string
		files map[string]string
		want  []string // substrings of the lines, in order
	}{
		{"nothing", map[string]string{"README": "x"}, nil},
		{"makefile", map[string]string{"Makefile": mk}, []string{`found in Makefile: target "build" (make build)`, `target "build-all"`}},
		{"makefile without a build target", map[string]string{"Makefile": "FLAGS := -x\nclean:\n\trm app\n"}, nil},
		{"taskfile", map[string]string{"Taskfile.yml": "version: '3'\ntasks:\n  build:\n    cmds:\n      - go build\n  test:\n    cmds: []\n"}, []string{`found in Taskfile.yml: task "build" (task build)`}},
		{"goreleaser yaml", map[string]string{".goreleaser.yaml": "builds: []\n"}, []string{"found in .goreleaser.yaml:"}},
		{"goreleaser yml", map[string]string{".goreleaser.yml": "builds: []\n"}, []string{"found in .goreleaser.yml:"}},
		{"package json", map[string]string{"package.json": `{"scripts":{"build":"vite build","test":"x"}}`}, []string{`found in package.json: script "build": vite build`}},
		{"package json without build", map[string]string{"package.json": `{"scripts":{"test":"x"}}`}, nil},
		{"package json that is not json", map[string]string{"package.json": `{`}, nil},
		{"taskfile with four spaces", map[string]string{"Taskfile.yml": "version: '3'\ntasks:\n    build:\n        cmds:\n            - go build\n    build:docker:\n        cmds: []\n"}, []string{`task "build" (task build)`, `task "build:docker"`}},
		{"taskfile build outside tasks", map[string]string{"Taskfile.yml": "vars:\n  build:\n    sh: x\ntasks:\n  test:\n    cmds: []\n"}, nil},
		{"taskfile build below the tasks", map[string]string{"Taskfile.yml": "tasks:\n  test:\n    cmds: []\n    build:\n      x: 1\n"}, nil},
		{"taskfile with a comment after tasks", map[string]string{"Taskfile.yml": "tasks: # all\n  build:\n    cmds: []\n"}, []string{`task "build"`}},
		{"workflow block with an indentation indicator", map[string]string{".github/workflows/ci.yml": "steps:\n  - run: |2-\n      make release\n"}, []string{"run: make release"}},
		{"workflow block with a comment", map[string]string{".github/workflows/ci.yml": "steps:\n  - run: | # build it\n      make release\n"}, []string{"run: make release"}},
		{"workflow block", map[string]string{".github/workflows/ci.yml": "jobs:\n  b:\n    steps:\n      - run: |\n          go test ./...\n\n          make release\n      - run: echo hi\n"}, []string{"found in .github/workflows/ci.yml: run: make release"}},
		{"workflow folded block", map[string]string{".github/workflows/ci.yaml": "steps:\n  - name: b\n    run: >-\n      goreleaser build\n"}, []string{"found in .github/workflows/ci.yaml: run: goreleaser build"}},
		{"workflow block ends at the next key", map[string]string{".github/workflows/ci.yml": "steps:\n  - run: |\n      echo hi\n  - name: make it\n    uses: x\n"}, nil},
		{"workflow", map[string]string{".github/workflows/ci.yml": wf}, []string{"found in .github/workflows/ci.yml: run: make release"}},
		{"pom.xml", map[string]string{"pom.xml": "<project/>"}, []string{`found in pom.xml: build file of the project (mvn package)`}},
		{"build.gradle", map[string]string{"build.gradle": "x"}, []string{`found in build.gradle: build file of the project (gradle build)`}},
		{"build.gradle.kts", map[string]string{"build.gradle.kts": "x"}, []string{`found in build.gradle.kts: build file of the project (gradle build)`}},
		{"Cargo.toml", map[string]string{"Cargo.toml": "x"}, []string{`found in Cargo.toml: build file of the project (cargo build)`}},
		{"gradlew", map[string]string{"build.gradle": "x", "gradlew": "x"}, []string{`found in build.gradle: build file of the project (./gradlew build)`}},
		{"gradlew with the kotlin file", map[string]string{"build.gradle.kts": "x", "gradlew": "x"}, []string{`found in build.gradle.kts: build file of the project (./gradlew build)`}},
		{"at most three, in the order of the table", map[string]string{
			"Makefile": mk, "Taskfile.yml": "tasks:\n  build:\n", ".goreleaser.yaml": "x: 1\n", "package.json": `{"scripts":{"build":"x"}}`, ".github/workflows/ci.yml": wf,
		}, []string{"found in Makefile", "found in Makefile", "found in Taskfile.yml"}},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			ws := runPrebuild(t, df, r.files, nil)
			var hint string
			for _, w := range ws {
				if strings.Contains(w, "candidates for the step") {
					hint = w
				}
			}
			if len(r.want) == 0 {
				if hint != "" || len(ws) != 1 {
					t.Fatalf("no hint expected: %q", ws)
				}
				return
			}
			if hint == "" || !strings.Contains(hint, "not run by this tool") {
				t.Fatalf("hint missing or without the note that it is not run: %q", ws)
			}
			lines := strings.Split(hint, "\n")[1:]
			if len(lines) != len(r.want) || len(lines) > 3 {
				t.Fatalf("lines %q, want %d", lines, len(r.want))
			}
			for i, w := range r.want {
				if !strings.Contains(lines[i], w) {
					t.Errorf("line %d is %q, want it to contain %q", i, lines[i], w)
				}
			}
		})
	}
	// no hint when nothing is missing
	ws := runPrebuild(t, df, map[string]string{"app": "x", "Makefile": mk}, nil)
	if len(ws) != 0 {
		t.Errorf("nothing is missing, got %q", ws)
	}
}

func TestPrebuildEntrypointOnly(t *testing.T) {
	rows := []struct {
		name string
		df   string
		mut  func(*prebuildInput)
		want bool
	}{
		{"bare binary", "FROM alpine\nENTRYPOINT [\"ntfy\"]\n", nil, true},
		{"absolute path", "FROM alpine\nENTRYPOINT [\"/usr/bin/ntfy\"]\n", nil, true},
		{"with cmd", "FROM alpine\nENTRYPOINT [\"ntfy\"]\nCMD [\"serve\"]\n", nil, false},
		{"with arguments", "FROM alpine\nENTRYPOINT [\"ntfy\", \"serve\"]\n", nil, false},
		{"shell form", "FROM alpine\nENTRYPOINT ntfy\n", nil, false},
		{"script", "FROM alpine\nENTRYPOINT [\"/entrypoint.sh\"]\n", nil, false},
		{"no entrypoint", "FROM alpine\n", nil, false},
		{"more than one service", "FROM alpine\nENTRYPOINT [\"ntfy\"]\n", func(in *prebuildInput) { in.Single = false }, false},
		{"command given", "FROM alpine\nENTRYPOINT [\"ntfy\"]\n", func(in *prebuildInput) { in.CommandSet = true }, false},
		{"entrypoint of an earlier stage", "FROM alpine AS a\nENTRYPOINT [\"ntfy\"]\nFROM alpine\n", nil, false},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			ws := runPrebuild(t, r.df, nil, r.mut)
			got := count(ws, "and no CMD") == 1
			if got != r.want || len(ws) > 1 {
				t.Fatalf("warnings %q, want note %v", ws, r.want)
			}
			if got && (!strings.Contains(ws[0], "line 2") || !strings.Contains(ws[0], "--command SERVICE=ARGS")) {
				t.Errorf("note %q", ws[0])
			}
		})
	}
}

func TestPrebuildLoopback(t *testing.T) {
	rows := []struct {
		name string
		df   string
		want string // the flag that is reported, "" for none
	}{
		{"cmd flag and value", "FROM alpine\nCMD [\"app\", \"--host\", \"127.0.0.1\"]\n", "--host 127.0.0.1"},
		{"cmd flag=value", "FROM alpine\nCMD [\"app\", \"--bind=127.0.0.1:8000\"]\n", "--bind=127.0.0.1:8000"},
		{"short flag with port", "FROM alpine\nCMD [\"gunicorn\", \"-b\", \"localhost:8000\"]\n", "-b localhost:8000"},
		{"shell form", "FROM alpine\nCMD app -h 127.0.0.1 -p 80\n", "-h 127.0.0.1"},
		{"entrypoint", "FROM alpine\nENTRYPOINT [\"app\", \"--listen=localhost:80\"]\n", "--listen=localhost:80"},
		{"ipv6", "FROM alpine\nCMD [\"app\", \"--addr\", \"[::1]:80\"]\n", "--addr [::1]:80"},
		{"all addresses", "FROM alpine\nCMD [\"app\", \"--host\", \"0.0.0.0\"]\n", ""},
		{"hostname is not a bind flag", "FROM alpine\nCMD [\"kc\", \"--hostname=localhost\"]\n", ""},
		{"address is not a bind flag", "FROM alpine\nCMD [\"app\", \"--address\", \"127.0.0.1\"]\n", ""},
		{"flag that is not a bind flag", "FROM alpine\nCMD [\"app\", \"--redis\", \"127.0.0.1:6379\"]\n", ""},
		{"loopback as an argument without a flag", "FROM alpine\nCMD [\"app\", \"127.0.0.1\"]\n", ""},
		{"flag as the last word", "FROM alpine\nCMD [\"app\", \"--host\"]\n", ""},
		{"no command", "FROM alpine\n", ""},
		{"earlier stage", "FROM alpine AS a\nCMD [\"app\", \"--host\", \"127.0.0.1\"]\nFROM alpine\n", ""},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			ws := runPrebuild(t, r.df, nil, nil)
			if r.want == "" {
				if len(ws) != 0 {
					t.Fatalf("warnings %q, want none", ws)
				}
				return
			}
			if len(ws) != 1 || !strings.Contains(ws[0], `"`+r.want+`"`) || !strings.Contains(ws[0], "0.0.0.0") || !strings.Contains(ws[0], "may listen") {
				t.Fatalf("warnings %q, want one with %q", ws, r.want)
			}
		})
	}
}

func TestPrebuildNoStageOrTarget(t *testing.T) {
	if ws := prebuildChecks(prebuildInput{}); ws != nil {
		t.Errorf("no file: %q", ws)
	}
	if ws := prebuildChecks(prebuildInput{File: &dockerfile.File{}}); ws != nil {
		t.Errorf("no stage: %q", ws)
	}
	ws := runPrebuild(t, "FROM alpine\nCOPY gone /g\n", nil, func(in *prebuildInput) { in.Target = "nope" })
	if ws != nil {
		t.Errorf("unknown target: %q", ws)
	}
}

func TestPrebuildLoopbackOverrides(t *testing.T) {
	const both = "FROM alpine\nENTRYPOINT [\"app\", \"--host=127.0.0.1\"]\nCMD [\"--bind\", \"localhost:80\"]\n"
	rows := []struct {
		name string
		mut  func(*prebuildInput)
		want []string // names of the instructions that are warned about
		sub  string   // text of the advice of the first one
	}{
		{"nothing given", nil, []string{"ENTRYPOINT", "CMD"}, "entrypoint: in the compose file"},
		{"command given", func(in *prebuildInput) { in.CommandSet = true }, []string{"ENTRYPOINT"}, "entrypoint: in the compose file"},
		{"entrypoint given", func(in *prebuildInput) { in.EntrypointSet = true }, nil, ""},
		{"both given", func(in *prebuildInput) { in.CommandSet, in.EntrypointSet = true, true }, nil, ""},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			ws := runPrebuild(t, both, nil, r.mut)
			if len(ws) != len(r.want) {
				t.Fatalf("warnings %q, want %v", ws, r.want)
			}
			for i, n := range r.want {
				if !strings.HasPrefix(ws[i], "the "+n+" of the Dockerfile") {
					t.Errorf("warning %d is %q, want %s", i, ws[i], n)
				}
			}
			if r.sub != "" && !strings.Contains(ws[0], r.sub) {
				t.Errorf("advice %q does not contain %q", ws[0], r.sub)
			}
		})
	}
	// the advice of the entrypoint does not send to --command, which does not replace it
	ws := runPrebuild(t, both, nil, func(in *prebuildInput) { in.CommandSet = true })
	if len(ws) != 1 || strings.Contains(ws[0], "--command SERVICE=CMD") {
		t.Errorf("warnings %q", ws)
	}
}

func TestPrebuildEntrypointOnlyNeedsNoEntrypointOfTheFile(t *testing.T) {
	ws := runPrebuild(t, "FROM alpine\nENTRYPOINT [\"ntfy\"]\n", nil, func(in *prebuildInput) { in.EntrypointSet = true })
	if len(ws) != 0 {
		t.Errorf("warnings %q", ws)
	}
}

func TestShorten(t *testing.T) {
	rows := []struct {
		name, in, want string
	}{
		{"short", "make build", "make build"},
		{"spaces are trimmed", "  make  ", "make"},
		{"sixty two-byte characters are not cut", strings.Repeat("\u00e9", 60), strings.Repeat("\u00e9", 60)},
		{"exactly one hundred characters", strings.Repeat("a", 100), strings.Repeat("a", 100)},
		{"one hundred and one characters", strings.Repeat("a", 101), strings.Repeat("a", 100) + "..."},
		{"long, cut between characters", strings.Repeat("\u00e9", 150), strings.Repeat("\u00e9", 100) + "..."},
		{"control characters are removed", "vite\x1b[31m build\x00\r\x7f", "vite[31m build"},
		{"C1 control", "a\u009bb", "ab"},
		{"bidi override", "a\u202eb\u2066c\u2069d", "abcd"},
		{"zero width and direction marks", "a\u200bb\u200ec\u200fd\u061ce\u2060f\ufeffg", "abcdefg"},
		{"a tab stays", "a\tb", "a\tb"},
	}
	for _, r := range rows {
		if got := shorten(r.in); got != r.want {
			t.Errorf("%s: got %q, want %q", r.name, got, r.want)
		}
	}
}

func TestPrebuildHintTextHasNoControlCharacters(t *testing.T) {
	ws := runPrebuild(t, "FROM alpine\nCOPY app /app\n", map[string]string{"package.json": `{"scripts":{"build":"vite\u001b[2J build"}}`}, nil)
	if len(ws) != 2 || strings.ContainsRune(ws[1], 0x1b) || !strings.Contains(ws[1], "vite[2J build") {
		t.Errorf("warnings %q", ws)
	}
}

func TestPrebuildHintsReadAtMostOneMebibyte(t *testing.T) {
	filler := strings.Repeat("# filler line\n", (maxHintFile/len("# filler line\n"))+10)
	ws := runPrebuild(t, "FROM alpine\nCOPY app /app\n", map[string]string{"Makefile": filler + "build:\n\ttrue\n"}, nil)
	if len(ws) != 1 {
		t.Errorf("a target after the first mebibyte was read: %q", ws)
	}
	ws = runPrebuild(t, "FROM alpine\nCOPY app /app\n", map[string]string{"Makefile": "build:\n\ttrue\n" + filler}, nil)
	if len(ws) != 2 || !strings.Contains(ws[1], `target "build"`) {
		t.Errorf("a target at the start was not read: %q", ws)
	}
}

func TestPrebuildHintsStopAtThree(t *testing.T) {
	mk := "build:\n\tx\nbuild-a:\n\tx\nbuild-b:\n\tx\nbuild-c:\n\tx\nbuild-d:\n\tx\n"
	ws := runPrebuild(t, "FROM alpine\nCOPY app /app\n", map[string]string{"Makefile": mk}, nil)
	if len(ws) != 2 || len(strings.Split(ws[1], "\n")) != 4 {
		t.Errorf("warnings %q", ws)
	}
}

func TestPrebuildReadsAtMostTwentyWorkflowFiles(t *testing.T) {
	files := map[string]string{}
	for i := 0; i < 25; i++ {
		body := "steps:\n  - run: echo hi\n"
		if i == 24 {
			body = "steps:\n  - run: make release\n"
		}
		files[fmt.Sprintf(".github/workflows/w%02d.yml", i)] = body
	}
	ws := runPrebuild(t, "FROM alpine\nCOPY app /app\n", files, nil)
	if len(ws) != 1 {
		t.Errorf("the twenty-fifth workflow was read: %q", ws)
	}
	delete(files, ".github/workflows/w24.yml")
	files[".github/workflows/w19.yml"] = "steps:\n  - run: make release\n"
	ws = runPrebuild(t, "FROM alpine\nCOPY app /app\n", files, nil)
	if len(ws) != 2 || !strings.Contains(ws[1], "w19.yml") {
		t.Errorf("the twentieth workflow was not read: %q", ws)
	}
}

func TestPrebuildGlobInAContextWithPatternCharacters(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a[b]*c")
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bin", "x"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := dockerfile.Parse(strings.NewReader("FROM alpine\nCOPY bin/* /a\nCOPY nope/* /b\n"))
	if err != nil {
		t.Fatal(err)
	}
	ws := prebuildChecks(prebuildInput{File: f, ContextDir: dir})
	if len(ws) != 1 || !strings.Contains(ws[0], `"nope/*"`) {
		t.Errorf("warnings %q", ws)
	}
}

func TestPrebuildHintTextOfC1AndBidiControls(t *testing.T) {
	files := map[string]string{
		"package.json":                   `{"scripts":{"build":"vite\u009b2J \u202ebuild"}}`,
		".github/workflows/ci\u202e.yml": "steps:\n  - run: make\u009b release\n",
	}
	ws := runPrebuild(t, "FROM alpine\nCOPY app /app\n", files, nil)
	if len(ws) != 2 {
		t.Fatalf("warnings %q", ws)
	}
	for _, bad := range []rune{0x9b, 0x202e} {
		if strings.ContainsRune(ws[1], bad) {
			t.Errorf("hint has U+%04X: %q", bad, ws[1])
		}
	}
	if !strings.Contains(ws[1], "vite2J build") || !strings.Contains(ws[1], ".github/workflows/ci.yml: run: make release") {
		t.Errorf("hint %q", ws[1])
	}
}

func TestPrebuildPackageJSONOverOneMebibyteIsSaid(t *testing.T) {
	big := `{"scripts":{"build":"x"},"pad":"` + strings.Repeat("a", maxHintFile) + `"}`
	ws := runPrebuild(t, "FROM alpine\nCOPY app /app\n", map[string]string{"package.json": big}, nil)
	if len(ws) != 2 || !strings.Contains(ws[1], "package.json is larger than 1 MiB, not read") || strings.Contains(ws[1], "found in package.json") {
		t.Errorf("warnings %q", ws)
	}
}

// each source of hints stops at maxHints lines by itself
func TestPrebuildEachSourceStopsAtThreeLines(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("Makefile", "build:\nbuild-a:\nbuild-b:\nbuild-c:\nbuild-d:\n")
	write("Taskfile.yml", "tasks:\n  build:\n  build-a:\n  build-b:\n  build-c:\n  build-d:\n")
	write(".github/workflows/ci.yml", "steps:\n  - run: make a\n  - run: make b\n  - run: make c\n  - run: make d\n  - run: make e\n")
	in := prebuildInput{ContextDir: dir, FS: osFS{}}
	for name, f := range map[string]func(prebuildInput) []string{"Makefile": hintMake, "Taskfile": hintTaskfile, "workflows": hintWorkflows} {
		if got := f(in); len(got) != maxHints {
			t.Errorf("%s: %d lines, want %d: %q", name, len(got), maxHints, got)
		}
	}
}

func TestPrebuildLargePackageJSONNoteOnlyWhenItWouldHaveBeenRead(t *testing.T) {
	big := `{"scripts":{"build":"x"},"pad":"` + strings.Repeat("a", maxHintFile) + `"}`
	const df = "FROM alpine\nCOPY app /app\n"
	// the three lines are found before package.json: it is not read
	ws := runPrebuild(t, df, map[string]string{"package.json": big, "Makefile": "build:\nbuild-a:\nbuild-b:\n"}, nil)
	if len(ws) != 2 || count(ws, "larger than 1 MiB") != 0 {
		t.Errorf("warnings %q", ws)
	}
	// nothing is missing: nothing is said
	ws = runPrebuild(t, df, map[string]string{"package.json": big, "app": "x"}, nil)
	if len(ws) != 0 {
		t.Errorf("warnings %q", ws)
	}
	// the note is a warning of its own, not a line of the candidates
	ws = runPrebuild(t, df, map[string]string{"package.json": big, "Makefile": "build:\n"}, nil)
	if len(ws) != 3 || strings.Contains(ws[1], "larger than 1 MiB") || ws[2] != "package.json is larger than 1 MiB, not read" {
		t.Errorf("warnings %q", ws)
	}
}

func TestPrebuildLongWorkflowNameIsCut(t *testing.T) {
	name := ".github/workflows/w" + strings.Repeat("a", 120) + ".yml"
	ws := runPrebuild(t, "FROM alpine\nCOPY app /app\n", map[string]string{name: "steps:\n  - run: make release\n"}, nil)
	if len(ws) != 2 || !strings.Contains(ws[1], "...: run: make release") || strings.Contains(ws[1], strings.Repeat("a", 110)) {
		t.Errorf("warnings %q", ws)
	}
}

func TestPrebuildSourceWithAMixedWord(t *testing.T) {
	// the literal $V is not expanded, the reference $W is: the source keeps a $ and is not checked
	ws := runPrebuild(t, "FROM alpine\nARG V=a\nARG W=b\nCOPY \\$V-$W /x\n", nil, nil)
	if len(ws) != 0 {
		t.Errorf("a source with a literal dollar was checked: %q", ws)
	}
	// the reference alone is expanded, so the missing file is named
	ws = runPrebuild(t, "FROM alpine\nARG W=b\nCOPY x-$W /x\n", nil, nil)
	if len(ws) != 1 || !strings.HasPrefix(ws[0], `COPY source "x-b"`) {
		t.Errorf("warnings %q", ws)
	}
}

func TestExpandWordsDefaultWordRespectsTheReferences(t *testing.T) {
	look := func(n string) (string, bool) { return "", n == "A" }
	// ${A:-\$B}: only the first $ is a reference, the $B of the default word is a character
	got, ok := expandWords("${A:-$B}", look, 0, func(pos int) bool { return pos == 0 })
	if !ok || got != "$B" {
		t.Errorf("expandWords = %q, %v", got, ok)
	}
	// every $ is a reference without the information: $B has no value
	if _, ok := expandWords("${A:-$B}", look, 0, nil); ok {
		t.Errorf("$B was expanded without a value")
	}
}

func TestExpandWordsOnlyAtTheReferences(t *testing.T) {
	look := func(n string) (string, bool) { return "v", n == "A" }
	got, ok := expandWords("$A-$A", look, 0, func(pos int) bool { return pos == 3 })
	if !ok || got != "$A-v" {
		t.Errorf("expandWords = %q, %v", got, ok)
	}
}

func TestPrebuildSourceExpandedWithTheArgGivenByTheUser(t *testing.T) {
	const df = "FROM alpine\nARG DEP=target/dependency\nCOPY ${DEP}/x /x\n"
	given := func(in *prebuildInput) { in.Args = map[string]string{"DEP": "other"} }
	ws := runPrebuild(t, df, map[string]string{"target/dependency/x": "x"}, given)
	if count(ws, "is not in the build context") != 1 || !strings.HasPrefix(ws[0], `COPY source "other/x"`) {
		t.Fatalf("the value given by the user was not used: %q", ws)
	}
	for _, w := range []string{"was given with build.args or --build-arg", "ARG DEP"} {
		if !strings.Contains(ws[0], w) {
			t.Errorf("warning %q lacks %q", ws[0], w)
		}
	}
	if strings.Contains(ws[0], "default of the Dockerfile") {
		t.Errorf("warning %q says the value is a default", ws[0])
	}
	ws = runPrebuild(t, df, map[string]string{"other/x": "x"}, given)
	if len(ws) != 0 {
		t.Fatalf("the file of the given value is there: %q", ws)
	}
	// an ARG without a default, given, declared after an ENV of the name, replaces it
	ws = runPrebuild(t, "FROM alpine\nENV V=env\nARG V\nCOPY $V/x /\n", nil, func(in *prebuildInput) { in.Args = map[string]string{"V": "g"} })
	if count(ws, "is not in the build context") != 1 || !strings.HasPrefix(ws[0], `COPY source "g/x"`) {
		t.Fatalf("the given ARG after an ENV was not used: %q", ws)
	}
	// the given ARG that the base stage declares after its ENV: the ENV is what the stage inherits
	ws = runPrebuild(t, "FROM alpine AS a\nENV V=1\nARG V\nFROM a\nCOPY $V/x /\n", nil, func(in *prebuildInput) { in.Args = map[string]string{"V": "7"} })
	if count(ws, "is not in the build context") != 1 || !strings.HasPrefix(ws[0], `COPY source "1/x"`) {
		t.Fatalf("the ENV of the base stage was not used: %q", ws)
	}
	// a platform ARG is known only when it is given
	const plat = "FROM alpine\nARG TARGETARCH=amd64\nCOPY bin/$TARGETARCH /\n"
	ws = runPrebuild(t, plat, nil, func(in *prebuildInput) { in.Args = map[string]string{"TARGETARCH": "arm64"} })
	if count(ws, "is not in the build context") != 1 || !strings.HasPrefix(ws[0], `COPY source "bin/arm64"`) {
		t.Fatalf("a platform ARG that is given was not used: %q", ws)
	}
}

func TestPrebuildExpandedSourceSaysHowItIsWrittenAndWhichArg(t *testing.T) {
	ws := runPrebuild(t, "FROM alpine\nARG DEP=target/dependency\nCOPY ${DEP}/x /x\n", nil, nil)
	if len(ws) != 1 {
		t.Fatalf("warnings %q", ws)
	}
	for _, w := range []string{`COPY source "target/dependency/x" (line 3)`, `written "${DEP}/x"`, "uses ARG DEP", "--build-arg NAME=VALUE"} {
		if !strings.Contains(ws[0], w) {
			t.Errorf("warning %q lacks %q", ws[0], w)
		}
	}
	ws = runPrebuild(t, "FROM alpine\nENV V=1.22\nCOPY $V/root/ /\n", nil, nil)
	if len(ws) != 1 || strings.Contains(ws[0], "uses ARG") || !strings.Contains(ws[0], `written "$V/root/"`) {
		t.Errorf("warning %q: an ENV value is not an ARG", ws)
	}
}

func TestExpandWords(t *testing.T) {
	vals := map[string]string{"A": "a", "E": "", "N": "$x"}
	look := func(n string) (string, bool) {
		v, ok := vals[n]
		return v, ok && !strings.Contains(v, "$")
	}
	rows := []struct {
		in, want string
		ok       bool
	}{
		{"x", "x", true},
		{"$A/b", "a/b", true},
		{"${A}b", "ab", true},
		{"$A_b", "", false},
		{"${E:-d}", "d", true},
		{"${E-d}", "", true},
		{"${A:-d}", "a", true},
		{"${E:+d}", "", true},
		{"${E+d}", "d", true},
		{"${A:+d}", "d", true},
		{"${U:-d}", "", false},
		{"${E:-${A}}", "a", true},
		{"${E:-${U}}", "", false},
		{"${A#a}", "", false},
		{"${A", "", false},
		{"$", "", false},
		{"$1", "", false},
		{"${}", "", false},
		{"$N", "", false},
	}
	for _, n := range []int{8, 9} {
		in := strings.Repeat("${E:-", n) + "x" + strings.Repeat("}", n)
		got, ok := expandWords(in, look, 0, nil)
		if n == 8 && (!ok || got != "x") || n == 9 && ok {
			t.Errorf("depth %d: expandWords = %q, %v", n, got, ok)
		}
	}
	for _, r := range rows {
		got, ok := expandWords(r.in, look, 0, nil)
		if ok != r.ok || got != r.want {
			t.Errorf("expandWords(%q) = %q, %v, want %q, %v", r.in, got, ok, r.want, r.ok)
		}
	}
}

func TestPrebuildSourceWithAVariableOfNoKnownValueChecksItsDirectory(t *testing.T) {
	// traefik: COPY ./dist/$TARGETPLATFORM/traefik, the platform names have no known value, dist is made by a build step
	const df = "FROM alpine\nARG TARGETPLATFORM\nCOPY ./dist/$TARGETPLATFORM/traefik /\n"
	ws := runPrebuild(t, df, nil, nil)
	if count(ws, "is not in the build context") != 1 || !strings.HasPrefix(ws[0], `COPY source "./dist/$TARGETPLATFORM/traefik"`) ||
		!strings.Contains(ws[0], `directory "dist"`) || !strings.Contains(ws[0], "whatever the value is") {
		t.Fatalf("the missing directory before the variable was not warned about: %q", ws)
	}
	// the directory is there: the value decides, and it is not known: no warning
	if ws := runPrebuild(t, df, map[string]string{"dist/x": "x"}, nil); len(ws) != 0 {
		t.Fatalf("the directory is in the context: %q", ws)
	}
	// ARG without a default in the middle of the path
	ws = runPrebuild(t, "FROM alpine\nARG V\nCOPY out/app-$V/bin /\n", nil, nil)
	if count(ws, "is not in the build context") != 1 || count(ws, `directory "out"`) != 1 {
		t.Fatalf("an ARG without a default: %q", ws)
	}
	// nothing before the variable, a pattern before it, a $ that is a character: not checked
	for _, d := range []string{"COPY $V/x /", "COPY a*/$V /", "COPY \\$V/x /x", "COPY ../$V /"} {
		if ws := runPrebuild(t, "FROM alpine\nARG V\n"+d+"\n", nil, nil); count(ws, "is not in the build context") != 0 {
			t.Errorf("%s: %q", d, ws)
		}
	}
	// the same directory twice is said once
	ws = runPrebuild(t, "FROM alpine\nARG V\nCOPY out/$V/a /\nCOPY out/$V/b /\n", nil, nil)
	if count(ws, "is not in the build context") != 1 {
		t.Fatalf("the same directory twice: %q", ws)
	}
}

func TestPrebuildCopyFromANameThatIsNotAStage(t *testing.T) {
	// banyandb: COPY --from=reporoot, a named build context, not a stage
	const df = "FROM alpine AS build\nCOPY --from=reporoot go.mod go.sum /src/\nCOPY --from=reporoot /x /y\nFROM alpine\nCOPY --from=build /src /src\n"
	ws := runPrebuild(t, df, nil, nil)
	if count(ws, "--from=reporoot (line 2)") != 1 || count(ws, "is not a stage of the Dockerfile") != 1 || count(ws, "--build-context reporoot=DIR") != 1 {
		t.Fatalf("the name that is not a stage was not noted once: %q", ws)
	}
	if count(ws, "is not in the build context") != 0 {
		t.Fatalf("a --from name was called a missing source: %q", ws)
	}
	// stages by name (in any case) and by index, images with a tag or a registry, variables: not noted
	for _, from := range []string{"build", "BUILD", "0", "busybox:1.36", "ghcr.io/x/y", "$IMG"} {
		ws := runPrebuild(t, "FROM alpine AS build\nFROM alpine\nCOPY --from="+from+" /a /a\n", nil, nil)
		if count(ws, "is not a stage") != 0 {
			t.Errorf("--from=%s: %q", from, ws)
		}
	}
	// a stage that is not built is not looked at
	ws = runPrebuild(t, "FROM alpine AS a\nCOPY --from=ctx /a /a\nFROM alpine AS b\n", nil, func(in *prebuildInput) { in.Target = "b" })
	if len(ws) != 0 {
		t.Fatalf("a stage that is not built: %q", ws)
	}
}
