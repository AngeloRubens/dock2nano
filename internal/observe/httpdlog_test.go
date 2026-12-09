package observe

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestRewriteApacheLogs(t *testing.T) {
	tests := []struct {
		name  string
		in    string
		want  string
		moved []ApacheLog
		warn  string
	}{
		{"proc fd 2", "ErrorLog /proc/self/fd/2\n", "ErrorLog \"logs/error_log\"\n",
			[]ApacheLog{{"f", "ErrorLog", "/proc/self/fd/2", "logs/error_log"}}, ""},
		{"proc fd 1 custom log with format", "CustomLog /proc/self/fd/1 common\n", "CustomLog \"logs/access_log\" common\n",
			[]ApacheLog{{"f", "CustomLog", "/proc/self/fd/1", "logs/access_log"}}, ""},
		{"dev stdout and stderr", "ErrorLog /dev/stderr\nCustomLog /dev/stdout combined\n", "ErrorLog \"logs/error_log\"\nCustomLog \"logs/access_log\" combined\n",
			[]ApacheLog{{"f", "ErrorLog", "/dev/stderr", "logs/error_log"}, {"f", "CustomLog", "/dev/stdout", "logs/access_log"}}, ""},
		{"dev fd", "ErrorLog /dev/fd/2\n", "ErrorLog \"logs/error_log\"\n",
			[]ApacheLog{{"f", "ErrorLog", "/dev/fd/2", "logs/error_log"}}, ""},
		{"quoted path, indentation and case kept", "  <VirtualHost *:80>\n    errorlog \"/dev/stderr\"\n  </VirtualHost>\n", "  <VirtualHost *:80>\n    errorlog \"logs/error_log\"\n  </VirtualHost>\n",
			[]ApacheLog{{"f", "errorlog", "/dev/stderr", "logs/error_log"}}, ""},
		{"single quotes and a format with spaces", "CustomLog '/proc/self/fd/1' \"%h %l\"\n", "CustomLog \"logs/access_log\" \"%h %l\"\n",
			[]ApacheLog{{"f", "CustomLog", "/proc/self/fd/1", "logs/access_log"}}, ""},
		{"crlf", "ErrorLog /dev/stderr\r\n", "ErrorLog \"logs/error_log\"\r\n",
			[]ApacheLog{{"f", "ErrorLog", "/dev/stderr", "logs/error_log"}}, ""},
		{"comment is left", "#ErrorLog /proc/self/fd/2\n  # CustomLog /dev/stdout common\n", "#ErrorLog /proc/self/fd/2\n  # CustomLog /dev/stdout common\n", nil, ""},
		{"real files are left", "ErrorLog logs/error_log\nCustomLog \"/var/log/apache2/access.log\" common\nErrorLog ${APACHE_LOG_DIR}/error.log\nErrorLog syslog:local1\n", "ErrorLog logs/error_log\nCustomLog \"/var/log/apache2/access.log\" common\nErrorLog ${APACHE_LOG_DIR}/error.log\nErrorLog syslog:local1\n", nil, ""},
		{"a name that only starts like the directive is left", "ErrorLogFormat \"[%t] %M\"\nLogLevel /dev/stderr\n", "ErrorLogFormat \"[%t] %M\"\nLogLevel /dev/stderr\n", nil, ""},
		{"dev null is left without a warning", "ErrorLog /dev/null\n", "ErrorLog /dev/null\n", nil, ""},
		{"pipe is left and warned, its text is not repeated", "ErrorLog \"|/usr/bin/rotatelogs -p secret123 x 86400\"\n", "ErrorLog \"|/usr/bin/rotatelogs -p secret123 x 86400\"\n", nil, "f line 1: ErrorLog is a pipe"},
		{"bare pipe", "CustomLog |/bin/cat common\n", "CustomLog |/bin/cat common\n", nil, "f line 1: CustomLog is a pipe"},
		{"other device is warned", "ErrorLog /dev/tty\nCustomLog /proc/self/fdinfo/1 common\n", "ErrorLog /dev/tty\nCustomLog /proc/self/fdinfo/1 common\n", nil, "CustomLog is a device or /proc path"},
		{"no final newline", "ErrorLog /dev/stderr", "ErrorLog \"logs/error_log\"", []ApacheLog{{"f", "ErrorLog", "/dev/stderr", "logs/error_log"}}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, moved, warns := rewriteApacheLogs("f", tt.in)
			if got != tt.want {
				t.Errorf("text = %q, want %q", got, tt.want)
			}
			if !reflect.DeepEqual(moved, tt.moved) {
				t.Errorf("changes = %+v, want %+v", moved, tt.moved)
			}
			if tt.warn == "" && len(warns) != 0 {
				t.Errorf("warnings = %q", warns)
			}
			if tt.name == "other device is warned" && len(warns) != 2 {
				t.Errorf("warnings = %q, want 2", warns)
			}
			if tt.warn != "" && (len(warns) == 0 || !strings.Contains(warns[len(warns)-1], tt.warn)) {
				t.Errorf("warnings = %q, want %q", warns, tt.warn)
			}
			for _, w := range warns {
				if strings.Contains(w, "secret123") {
					t.Errorf("warning repeats the pipe: %q", w)
				}
			}
			// idempotence: a second pass changes nothing
			again, moved2, _ := rewriteApacheLogs("f", got)
			if again != got || len(moved2) != 0 {
				t.Errorf("second pass changed %q to %q (%v)", got, again, moved2)
			}
		})
	}
}

func apacheSysroot(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func readFile(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const httpdImageConf = "ServerRoot \"/usr/local/apache2\"\nListen 80\nErrorLog /proc/self/fd/2\nLogLevel warn\n<IfModule log_config_module>\nCustomLog /proc/self/fd/1 common\n</IfModule>\n"

func TestRewriteHttpdLogsRewritesTheCopyAndMakesTheLogsDirectory(t *testing.T) {
	dir := apacheSysroot(t, map[string]string{"usr/local/apache2/conf/httpd.conf": httpdImageConf})
	r := &run{once: map[string]bool{}}
	got := r.rewriteHttpdLogs(dir, "/usr/local/apache2/bin/httpd", []string{"httpd", "-DFOREGROUND"})
	want := []ApacheLog{
		{"/usr/local/apache2/conf/httpd.conf", "ErrorLog", "/proc/self/fd/2", "logs/error_log"},
		{"/usr/local/apache2/conf/httpd.conf", "CustomLog", "/proc/self/fd/1", "logs/access_log"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("changes = %+v, want %+v", got, want)
	}
	text := readFile(t, dir, "usr/local/apache2/conf/httpd.conf")
	if strings.Contains(text, "/proc/self/fd") || !strings.Contains(text, "ErrorLog \"logs/error_log\"") || !strings.Contains(text, "CustomLog \"logs/access_log\" common") {
		t.Errorf("httpd.conf = %q", text)
	}
	if fi, err := os.Stat(filepath.Join(dir, "usr/local/apache2/logs")); err != nil || !fi.IsDir() {
		t.Errorf("the logs directory was not made: %v", err)
	}
	if len(r.warn) != 0 {
		t.Errorf("warnings = %q", r.warn)
	}
	// run again: nothing is rewritten
	if again := r.rewriteHttpdLogs(dir, "/usr/local/apache2/bin/httpd", nil); len(again) != 0 {
		t.Errorf("second run changed %+v", again)
	}
}

func TestRewriteHttpdLogsFollowsIncludesAndRemovesConsoleLinks(t *testing.T) {
	dir := apacheSysroot(t, map[string]string{
		"usr/local/apache2/conf/httpd.conf":       "Include conf/extra/*.conf\nIncludeOptional conf/missing/*.conf\n",
		"usr/local/apache2/conf/extra/vhost.conf": "<VirtualHost *:80>\nErrorLog /dev/stderr\n</VirtualHost>\n",
		"usr/local/apache2/conf/extra/other.conf": "ErrorLog \"/var/log/mine.log\"\n",
	})
	logs := filepath.Join(dir, "usr/local/apache2/logs")
	if err := os.MkdirAll(logs, 0o755); err != nil {
		t.Fatal(err)
	}
	// the httpd image links its log files to the console
	if err := os.Symlink("/dev/stderr", filepath.Join(logs, "error_log")); err != nil {
		t.Fatal(err)
	}
	r := &run{once: map[string]bool{}}
	got := r.rewriteHttpdLogs(dir, "/usr/local/apache2/bin/httpd", nil)
	if len(got) != 1 || got[0].File != "/usr/local/apache2/conf/extra/vhost.conf" || got[0].New != "logs/error_log" {
		t.Fatalf("changes = %+v", got)
	}
	if text := readFile(t, dir, "usr/local/apache2/conf/extra/other.conf"); text != "ErrorLog \"/var/log/mine.log\"\n" {
		t.Errorf("a file with a real target was changed: %q", text)
	}
	if _, err := os.Lstat(filepath.Join(logs, "error_log")); err == nil {
		t.Errorf("the link logs/error_log to /dev/stderr is still there")
	}
}

func TestRewriteHttpdLogsLeavesOtherProgramsAndWarnsOnPipes(t *testing.T) {
	files := map[string]string{"usr/local/apache2/conf/httpd.conf": httpdImageConf}
	dir := apacheSysroot(t, files)
	r := &run{once: map[string]bool{}}
	if got := r.rewriteHttpdLogs(dir, "/usr/sbin/nginx", []string{"nginx"}); got != nil {
		t.Errorf("a program that is not apache: %+v", got)
	}
	if readFile(t, dir, "usr/local/apache2/conf/httpd.conf") != httpdImageConf {
		t.Errorf("a file of a service that is not apache was changed")
	}
	if _, err := os.Lstat(filepath.Join(dir, "usr/local/apache2/logs")); err == nil {
		t.Errorf("a logs directory was made for a program that is not apache")
	}

	dir = apacheSysroot(t, map[string]string{"usr/local/apache2/conf/httpd.conf": "ErrorLog \"|/bin/logger x\"\n"})
	r = &run{once: map[string]bool{}}
	if got := r.rewriteHttpdLogs(dir, "/usr/local/apache2/bin/httpd", nil); got != nil {
		t.Errorf("a pipe was rewritten: %+v", got)
	}
	if len(r.warn) != 1 || !strings.HasPrefix(r.warn[0], NoteApacheLogs) || !strings.Contains(r.warn[0], "is a pipe") {
		t.Errorf("warnings = %q", r.warn)
	}
	if _, err := os.Lstat(filepath.Join(dir, "usr/local/apache2/logs")); err == nil {
		t.Errorf("a logs directory was made though nothing was rewritten")
	}
}

func TestRewriteHttpdLogsReadsTheConfigGivenWithF(t *testing.T) {
	dir := apacheSysroot(t, map[string]string{
		"etc/my/httpd.conf":                 "ServerRoot /srv/web\nErrorLog /dev/stderr\n",
		"usr/local/apache2/conf/httpd.conf": "ErrorLog /dev/stderr\n",
	})
	if err := os.MkdirAll(filepath.Join(dir, "srv/web"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := &run{once: map[string]bool{}}
	got := r.rewriteHttpdLogs(dir, "/usr/local/apache2/bin/httpd", []string{"httpd", "-f", "/etc/my/httpd.conf"})
	if len(got) != 1 || got[0].File != "/etc/my/httpd.conf" {
		t.Fatalf("changes = %+v", got)
	}
	if fi, err := os.Stat(filepath.Join(dir, "srv/web/logs")); err != nil || !fi.IsDir() {
		t.Errorf("the logs directory of the ServerRoot of the file was not made: %v", err)
	}
	if readFile(t, dir, "usr/local/apache2/conf/httpd.conf") != "ErrorLog /dev/stderr\n" {
		t.Errorf("the default configuration was changed though -f named another")
	}
}

func TestRewriteHttpdLogsDoesNotFollowALinkOutOfTheSysroot(t *testing.T) {
	outside := t.TempDir()
	secret := filepath.Join(outside, "outside.conf")
	if err := os.WriteFile(secret, []byte("ErrorLog /dev/stderr\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := apacheSysroot(t, map[string]string{"usr/local/apache2/conf/httpd.conf": "Include " + secret + "\n"})
	r := &run{once: map[string]bool{}}
	if got := r.rewriteHttpdLogs(dir, "/usr/local/apache2/bin/httpd", nil); got != nil {
		t.Errorf("changes = %+v", got)
	}
	if b, _ := os.ReadFile(secret); string(b) != "ErrorLog /dev/stderr\n" {
		t.Errorf("a file outside the sysroot was changed: %q", b)
	}
}
