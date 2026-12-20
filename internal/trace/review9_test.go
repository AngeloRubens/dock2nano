package trace

import (
	"slices"
	"testing"
)

// A read setting (bind, chdir) written as a value that is safe and is not a text (a sum of texts,
// an environment lookup, a tuple) is dropped from the result without being named. gunicorn reads
// it: checked with the Config of gunicorn 23.0.0 under CPython, bind = "0.0.0.0:" +
// os.environ.get("APP_PORT", "9000") and bind = "0.0.0.0:9000", (a tuple) both bind 0.0.0.0:9000.
// The command then binds the assumed 0.0.0.0:8000 and says that no bind was found in the file.
func TestGunicornConfReadSettingThatIsNotATextIsNamed(t *testing.T) {
	for _, src := range []string{
		"import os\nbind = \"0.0.0.0:\" + os.environ.get(\"APP_PORT\", \"9000\")\n",
		"bind = \"0.0.0.0:9000\",\n",
		"bind = (\"0.0.0.0:9000\",)\n",
		"import os\nchdir = os.environ.get(\"APP_DIR\", \"/srv/app\")\n",
	} {
		if _, unknown := ReadGunicornConf(src); len(unknown) == 0 {
			t.Errorf("a read setting that is not a text is not named: %q", src)
		}
	}
	files := map[string]string{"/app/gunicorn.conf.py": "import os\nbind = \"0.0.0.0:\" + os.environ.get(\"APP_PORT\", \"9000\")\nworker_class = \"uvicorn.workers.UvicornWorker\"\n"}
	read := func(p string) ([]byte, bool) {
		d, ok := files[p]
		if !ok {
			return nil, false
		}
		return []byte(d), true
	}
	adv, _ := SingleProcessIn("/usr/local/bin/python3", []string{"gunicorn", "-c", "gunicorn.conf.py", "app:app"}, "/app", read)
	if slices.Contains(adv.Command, "8000") {
		t.Errorf("gunicorn binds 0.0.0.0:9000 from the file, and the command binds 8000: %q", adv.Command)
	}
}
