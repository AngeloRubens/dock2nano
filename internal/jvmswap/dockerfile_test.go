package jvmswap

import (
	"strings"
	"testing"
)

func camelSpec() Spec {
	var s Spec
	s.Base = "eclipse-temurin:21-jre"
	s.Original = "camelbee/camelbee-generator:4.2.1"
	s.Account = &Account{User: "camelbee", Group: "nogroup", UID: 10001, GID: 65533, Home: "/home/camelbee", Shell: "/usr/sbin/nologin"}
	s.Copies = []string{"/opt/camelbee"}
	s.Chown = "10001:65533"
	s.Env = []EnvVar{{"JAVA_OPTS", "-Xms128m -Xmx512m"}, {"PATH", "/opt/camelbee/bin:${PATH}"}}
	s.WorkDir = "/opt/camelbee"
	s.User = "camelbee"
	s.Expose = []string{"8090/tcp"}
	s.Entrypoint = []string{"sh", "-c", "exec java $JAVA_OPTS -Dquarkus.http.host=0.0.0.0 -jar /opt/camelbee/app/quarkus-run.jar"}
	return s
}

const camelGolden = `FROM eclipse-temurin:21-jre
RUN set -e; \
    for n in "$(getent passwd 10001 | cut -d: -f1)" camelbee; do if [ -n "$n" ] && getent passwd "$n" >/dev/null; then userdel "$n"; fi; done; \
    n="$(getent group 65533 | cut -d: -f1)"; if [ -n "$n" ] && [ "$n" != nogroup ]; then if getent group nogroup >/dev/null; then groupdel "$n"; else groupmod -n nogroup "$n"; fi; fi; \
    if getent group nogroup >/dev/null; then groupmod -o -g 65533 nogroup; else groupadd -o -g 65533 nogroup; fi; \
    useradd -u 10001 -g 65533 -d /home/camelbee -m -s /usr/sbin/nologin camelbee
COPY --from=camelbee/camelbee-generator:4.2.1 --chown=10001:65533 /opt/camelbee /opt/camelbee
ENV JAVA_OPTS="-Xms128m -Xmx512m"
ENV PATH="/opt/camelbee/bin:${PATH}"
WORKDIR /opt/camelbee
USER camelbee
EXPOSE 8090/tcp
ENTRYPOINT ["sh","-c","exec java $JAVA_OPTS -Dquarkus.http.host=0.0.0.0 -jar /opt/camelbee/app/quarkus-run.jar"]
`

func TestDockerfileGolden(t *testing.T) {
	got, err := Dockerfile(camelSpec())
	if err != nil {
		t.Fatal(err)
	}
	if got != camelGolden {
		t.Errorf("got:\n%s\nwant:\n%s", got, camelGolden)
	}
}

func TestDockerfileWithoutUserOrEntrypoint(t *testing.T) {
	got, err := Dockerfile(Spec{Base: "eclipse-temurin:17-jdk", Original: "app:1", Copies: []string{"/app", "/data"}, WorkDir: "/app"})
	if err != nil {
		t.Fatal(err)
	}
	want := "FROM eclipse-temurin:17-jdk\nCOPY --from=app:1 /app /app\nCOPY --from=app:1 /data /data\nWORKDIR /app\nENTRYPOINT []\nCMD []\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestDockerfileCmdOnlyAndNoHome(t *testing.T) {
	s := Spec{Base: "b:1", Original: "a:1", Copies: []string{"/x"}, Cmd: []string{"java", "-jar", "/x/a.jar"}, User: "5",
		Account: &Account{User: "svc", Group: "svc", UID: 5, GID: 5, Shell: "/bin/sh"}}
	got, err := Dockerfile(s)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "useradd -u 5 -g 5 -M -s /bin/sh svc\n") || !strings.HasSuffix(got, "USER 5\nENTRYPOINT []\nCMD [\"java\",\"-jar\",\"/x/a.jar\"]\n") || strings.Contains(got, "CMD []") {
		t.Errorf("got:\n%s", got)
	}
	if strings.Contains(got, "--chown") {
		t.Errorf("a chown without Chown:\n%s", got)
	}
}

func TestDockerfileEntrypointAloneEmptiesNothing(t *testing.T) {
	got, _ := Dockerfile(Spec{Base: "b:1", Original: "a:1", Copies: []string{"/x"}, Entrypoint: []string{"/x/run"}})
	if strings.Contains(got, "CMD") {
		t.Errorf("got:\n%s", got)
	}
}

func TestDockerfileRefuses(t *testing.T) {
	noBase := camelSpec()
	noBase.Base = ""
	blank := camelSpec()
	blank.WorkDir = "/opt/my app"
	newline := camelSpec()
	newline.Copies = []string{"/a\nRUN x"}
	envNewline := camelSpec()
	envNewline.Env = []EnvVar{{"A", "x\ny"}}
	for name, s := range map[string]Spec{"no base": noBase, "blank in workdir": blank, "newline in a copy": newline, "newline in env": envNewline} {
		if _, err := Dockerfile(s); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// R4 of the review: the base (eclipse-temurin) has ENTRYPOINT ["/__cacert_entrypoint.sh"];
// an original without an entrypoint must not get it.
func TestNoEntrypointClearsTheEntrypointOfTheBase(t *testing.T) {
	text, err := Dockerfile(Spec{Base: "eclipse-temurin:21-jre", Original: "o:1", Copies: []string{"/app"}, Cmd: []string{"java", "-jar", "/app/a.jar"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "\nENTRYPOINT []\nCMD [") {
		t.Errorf("the entrypoint of the base stays:\n%s", text)
	}
	text, _ = Dockerfile(Spec{Base: "b:1", Original: "o:1", Copies: []string{"/app"}, Entrypoint: []string{"/app/run"}})
	if strings.Contains(text, "ENTRYPOINT []") {
		t.Errorf("the entrypoint of the original is emptied:\n%s", text)
	}
}

// R2 of the review: a WORKDIR with \v passes a check for blanks and splits the COPY line into
// more sources (here the /etc of the original over the /etc of the base).
func TestWorkDirWithVerticalTabIsRefused(t *testing.T) {
	_, err := Dockerfile(Spec{Base: "b:1", Original: "o:1", Copies: []string{"/app\v/etc"}, WorkDir: "/app\v/etc"})
	if err == nil {
		t.Errorf("a value with \\v was written in the Dockerfile")
	}
}

func TestDockerfileRefusesUnsafeWords(t *testing.T) {
	for _, bad := range []string{"/a\vb", "/a\fb", "/a\u00a0b", "/a\u2028b", "/a\x00b", "/a$HOME", "/a*", "/a?", "/a[b", "/a\"b", "/a'b", "/a\\b"} {
		for name, mut := range map[string]func(s *Spec){
			"WORKDIR": func(s *Spec) { s.WorkDir = bad },
			"USER":    func(s *Spec) { s.User = bad },
			"EXPOSE":  func(s *Spec) { s.Expose = []string{bad} },
			"COPY":    func(s *Spec) { s.Copies = []string{bad} },
		} {
			s := camelSpec()
			mut(&s)
			if _, err := Dockerfile(s); err == nil {
				t.Errorf("%s %q was written", name, bad)
			}
		}
	}
}

func TestDockerfileRefusesAHomeThatTheShellReads(t *testing.T) {
	s := camelSpec()
	s.Account.Home = "/h>/etc/hostname"
	if _, err := Dockerfile(s); err == nil {
		t.Error("a home with a redirection was written")
	}
}
