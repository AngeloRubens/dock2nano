package jvmswap

import (
	"reflect"
	"strings"
	"testing"
)

func TestEnvPlanCamelbee(t *testing.T) {
	env := []string{
		"PATH=/opt/java/openjdk/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
		"JAVA_HOME=/opt/java/openjdk",
		"JAVA_VERSION=jdk-21.0.13.1+2",
		"LANG=C.UTF-8",
		"JAVA_OPTS=-Xms128m -Xmx512m",
		"CAMELBEE_GENERATOR_CORS_ORIGINS=http://localhost:8090",
		"LD_LIBRARY_PATH=/opt/java/openjdk/lib/server:/opt/java/openjdk/lib:/usr/local/lib:/usr/lib:/lib",
	}
	r, err := EnvPlan(env, "/opt/java/openjdk")
	if err != nil {
		t.Fatal(err)
	}
	wantKeep := []EnvVar{
		{"LANG", "C.UTF-8"},
		{"JAVA_OPTS", "-Xms128m -Xmx512m"},
		{"CAMELBEE_GENERATOR_CORS_ORIGINS", "http://localhost:8090"},
	}
	if !reflect.DeepEqual(r.Keep, wantKeep) {
		t.Errorf("keep = %+v", r.Keep)
	}
	if want := []string{"PATH", "JAVA_HOME", "JAVA_VERSION", "LD_LIBRARY_PATH"}; !reflect.DeepEqual(r.Dropped, want) {
		t.Errorf("dropped = %v, want %v", r.Dropped, want)
	}
	if len(r.Changed) != 0 {
		t.Errorf("changed = %v", r.Changed)
	}
}

func TestEnvPlanPathAndLibraryPathOfTheApp(t *testing.T) {
	r, err := EnvPlan([]string{
		"PATH=/opt/app/bin:/opt/java/openjdk/bin:/usr/bin:/bin",
		"LD_LIBRARY_PATH=/opt/app/lib:/opt/java/openjdk/lib:/usr/lib",
	}, "/opt/java/openjdk")
	if err != nil {
		t.Fatal(err)
	}
	want := []EnvVar{{"PATH", "/opt/app/bin:${PATH}"}, {"LD_LIBRARY_PATH", "/opt/app/lib"}}
	if !reflect.DeepEqual(r.Keep, want) {
		t.Errorf("keep = %+v", r.Keep)
	}
	if len(r.Changed) != 2 || !strings.HasPrefix(r.Changed[0], "PATH (") || !strings.HasPrefix(r.Changed[1], "LD_LIBRARY_PATH (") {
		t.Errorf("changed = %v", r.Changed)
	}
}

func TestEnvPlanEscapes(t *testing.T) {
	r, err := EnvPlan([]string{`A=say "hi" $HOME \n`, "B=", "EMPTYNAME"}, "")
	if err != nil {
		t.Fatal(err)
	}
	want := []EnvVar{{"A", `say \"hi\" \$HOME \\n`}, {"B", ""}}
	if !reflect.DeepEqual(r.Keep, want) {
		t.Errorf("keep = %+v", r.Keep)
	}
}

func TestEnvPlanRefusesALineBreak(t *testing.T) {
	r, err := EnvPlan([]string{"A=one\ntwo", "B=ok"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Keep) != 1 || r.Keep[0].Name != "B" || len(r.Refused) != 1 || !strings.HasPrefix(r.Refused[0], "A (") {
		t.Errorf("keep %+v, refused %v", r.Keep, r.Refused)
	}
}

func TestEnvPlanRefusesControlAndUnicodeSpaces(t *testing.T) {
	for _, v := range []string{"a\tb", "a\vb", "a\fb", "a\u00a0b", "a\u2028b", "a\u0085b", "a\x00b", "a\rb"} {
		r, _ := EnvPlan([]string{"A=" + v}, "")
		if len(r.Keep) != 0 || len(r.Refused) != 1 {
			t.Errorf("value %q: keep %+v, refused %v", v, r.Keep, r.Refused)
		}
	}
	r, _ := EnvPlan([]string{"JAVA_OPTS=-Xms1g -Xmx2g"}, "")
	if len(r.Keep) != 1 || len(r.Refused) != 0 {
		t.Errorf("a plain space was refused: %+v %v", r.Keep, r.Refused)
	}
}

func TestEnvPlanNames(t *testing.T) {
	for _, n := range []string{"A.B", "a-b", "_X", "X1"} {
		r, _ := EnvPlan([]string{n + "=v"}, "")
		if len(r.Keep) != 1 {
			t.Errorf("name %q was refused: %v", n, r.Refused)
		}
	}
	for _, n := range []string{"1A", "A B", "A\vB", "A\nB", "A\"B", "A$B", "A\\B", "A:B", "A\u00a0B"} {
		r, _ := EnvPlan([]string{n + "=v"}, "")
		if len(r.Keep) != 0 || len(r.Refused) != 1 {
			t.Errorf("name %q: keep %+v, refused %v", n, r.Keep, r.Refused)
		}
	}
}

// the instructions of the Dockerfile are not made from the environment: the text and the name that EnvPlan
// refuses are refused by Dockerfile too, if they are given to it.
func TestDockerfileRefusesAnEnvNameAndValueOfItsOwn(t *testing.T) {
	for _, e := range []EnvVar{{"A\vB", "x"}, {"A", "x\vy"}, {"A B", "x"}, {"A", "x\u2028y"}} {
		if _, err := Dockerfile(Spec{Base: "b:1", Original: "o:1", Copies: []string{"/a"}, Env: []EnvVar{e}}); err == nil {
			t.Errorf("%+v was written", e)
		}
	}
}

// R1 of the review: a name of the environment with a line break (and \v, which the
// Dockerfile parser takes as a blank) adds instructions to the Dockerfile.
func TestEnvNameWithLineBreakAddsNoInstruction(t *testing.T) {
	env := []string{"X\v1\nADD\vhttp://example.invalid/s\v/s\nRUN\vsh</s\n#=v"}
	r, err := EnvPlan(env, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Keep) != 0 || len(r.Refused) != 1 {
		t.Errorf("keep %+v, refused %v", r.Keep, r.Refused)
	}
	text, err := Dockerfile(Spec{Base: "eclipse-temurin:21-jre", Original: "o:1", Copies: []string{"/app"}, Env: r.Keep})
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(text, "\n") {
		if strings.HasPrefix(l, "ADD") || strings.HasPrefix(l, "RUN") {
			t.Errorf("an instruction came from the environment: %q in\n%s", l, text)
		}
	}
}
