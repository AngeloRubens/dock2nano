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
	if _, err := EnvPlan([]string{"A=one\ntwo"}, ""); err == nil {
		t.Error("a value with a line break was accepted")
	}
}
