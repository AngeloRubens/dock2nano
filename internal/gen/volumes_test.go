package gen

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/compose"
	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/observe"
	"github.com/AngeloRubens/dock2nano/internal/plan"
)

func put(t *testing.T, root, name string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// volumeInput is a service db with the named volume dbdata at /var/lib/mysql, whose
// observation made a file there, and --volumes set.
func volumeInput(t *testing.T) (Input, *compose.Service, *observe.Result) {
	t.Helper()
	db := svc("db")
	db.Volumes = []compose.Volume{{Type: "volume", Source: "dbdata", Target: "/var/lib/mysql/"}}
	in := newInput(&fake{}, db)
	in.KeepVolumes = true
	obs := in.Services["db"].Observed
	obs.Sysroot = t.TempDir()
	put(t, obs.Sysroot, "var/lib/mysql/ibdata1")
	obs.Made = []string{"/var/lib/mysql/ibdata1"}
	return in, db, obs
}

func TestKeptVolume(t *testing.T) {
	in, db, _ := volumeInput(t)
	db.Volumes[0].ReadOnly = true
	si := in.Services["db"]
	si.Image = &docker.ImageConfig{Volumes: []string{"/var/lib/mysql"}}
	in.Services["db"] = si
	p := mustGen(t, in)
	s := p.Services[0]
	name := opsVolumeName("proj", "dbdata")
	if want := map[string]string{name: "/var/lib/mysql"}; !reflect.DeepEqual(s.Manifest.Mounts, want) {
		t.Fatalf("Mounts = %v, want %v", s.Manifest.Mounts, want)
	}
	if want := []plan.Volume{{Name: name, Target: "/var/lib/mysql", Size: "1025m"}}; !reflect.DeepEqual(s.Volumes, want) {
		t.Errorf("Volumes = %+v, want %+v", s.Volumes, want)
	}
	if !p.KeepVolumes {
		t.Error("the plan does not say KeepVolumes")
	}
	want1(t, p, "db", plan.Approximated, "volumes[0]", "kept in the ops volume "+name)
	want1(t, p, "db", plan.Approximated, "volumes[0]", "read-only, which is not enforced")
	want1(t, p, "", plan.Note, "kept volumes", "a new conversion does not update it")
	wantNone(t, p, "db", plan.Note, "volumes (image)")

	// the same input without the option keeps nothing and says what it always said
	in.KeepVolumes = false
	p = mustGen(t, in)
	if p.Services[0].Manifest.Mounts != nil || p.Services[0].Volumes != nil || p.KeepVolumes {
		t.Errorf("without the option: %+v", p.Services[0])
	}
	want1(t, p, "db", plan.Unsupported, "volumes[0]", "nanos has no volumes")
	want1(t, p, "db", plan.Note, "volumes (image)", "/var/lib/mysql")
}

func TestKeptVolumeName(t *testing.T) {
	long := opsVolumeName("A very long project name of somebody", "data")
	for _, n := range []string{long, opsVolumeName("_", ".."), opsVolumeName("-x", "y")} {
		if len(n) > 31 || n == "" || strings.ContainsAny(n, ":./ %") || strings.HasPrefix(n, "-") {
			t.Errorf("name %q is not valid", n)
		}
	}
	if !strings.HasPrefix(opsVolumeName("demo", "dbdata"), "demo_dbdata-") {
		t.Errorf("name = %q", opsVolumeName("demo", "dbdata"))
	}
	if opsVolumeName("a_b", "c") == opsVolumeName("a", "b_c") {
		t.Error("two volumes of different projects have one name")
	}
	if long == opsVolumeName("A very long project name of somebody", "logs") {
		t.Error("two cut names are the same")
	}
}

func TestVolumeNotKept(t *testing.T) {
	type edit func(t *testing.T, in *Input, db *compose.Service, obs *observe.Result)
	whole := func(program string) edit {
		return func(t *testing.T, in *Input, db *compose.Service, obs *observe.Result) {
			obs.Program = program
			si := in.Services["db"]
			si.HubWhole = true
			in.Services["db"] = si
		}
	}
	other := func(v compose.Volume) edit {
		return func(t *testing.T, in *Input, db *compose.Service, obs *observe.Result) {
			o := svc("backup")
			o.Profiles = []string{"tools"}
			o.Volumes = []compose.Volume{v}
			in.Project.Services = append(in.Project.Services, o)
		}
	}
	mount := func(v compose.Volume) edit {
		return func(t *testing.T, in *Input, db *compose.Service, obs *observe.Result) {
			db.Volumes = append(db.Volumes, v)
		}
	}
	for name, c := range map[string]struct {
		edit edit
		why  string
	}{
		"shared":     {other(compose.Volume{Type: "volume", Source: "dbdata", Target: "/b"}), "mounted more than once (db, backup)"},
		"unresolved": {other(compose.Volume{Type: "unresolved", Source: "${V}", Target: "/b"}), "has a variable in its source"},
		"volumes_from": {func(t *testing.T, in *Input, db *compose.Service, obs *observe.Result) {
			db.Unknown = []string{"volumes_from"}
		}, "volumes_from"},
		"variable": {func(t *testing.T, in *Input, db *compose.Service, obs *observe.Result) {
			in.VariableSources = map[string]map[int]bool{"db": {0: true}}
		}, "holds a variable"},
		"external": {func(t *testing.T, in *Input, db *compose.Service, obs *observe.Result) {
			in.Project.Unknown = []string{"volumes.dbdata.external"}
		}, "has external"},
		"nocopy": {func(t *testing.T, in *Input, db *compose.Service, obs *observe.Result) {
			db.Volumes[0].Options = "z,nocopy"
		}, "nocopy"},
		"hub":      {whole("/usr/bin/nginx"), "used whole"},
		"postgres": {whole("/usr/bin/postgres"), "postmaster.pid"},
		"root":     {func(t *testing.T, in *Input, db *compose.Service, obs *observe.Result) { db.Volumes[0].Target = "/" }, "not a directory that ops can mount on"},
		"under":    {mount(compose.Volume{Type: "tmpfs", Target: "/var/lib/mysql/tmp"}), "at or under it"},
		"program": {func(t *testing.T, in *Input, db *compose.Service, obs *observe.Result) {
			obs.Program = "/var/lib/mysql/bin"
		}, "the program is in it"},
		"nothing carried": {func(t *testing.T, in *Input, db *compose.Service, obs *observe.Result) {
			db.Volumes[0].Target = "/data"
		}, "carried no file"},
		"nothing made": {func(t *testing.T, in *Input, db *compose.Service, obs *observe.Result) {
			obs.Made = []string{"/var/lib/mysql/gone", "/var/lib/mysql-files/x"}
		}, "seen making a file"},
		"link": {func(t *testing.T, in *Input, db *compose.Service, obs *observe.Result) {
			db.Volumes[0].Target = "/link/mysql"
			if err := os.Symlink(filepath.Join(obs.Sysroot, "var", "lib"), filepath.Join(obs.Sysroot, "link")); err != nil {
				t.Fatal(err)
			}
		}, "a link or a file"},
	} {
		t.Run(name, func(t *testing.T) {
			in, db, obs := volumeInput(t)
			c.edit(t, &in, db, obs)
			p := mustGen(t, in)
			if p.Services[0].Manifest.Mounts != nil || len(p.Services[0].Volumes) != 0 {
				t.Fatalf("a volume is mounted: %v", p.Services[0].Manifest.Mounts)
			}
			want1(t, p, "db", plan.Unsupported, "volumes[0]", "it is not kept, no volume is mounted: ")
			want1(t, p, "db", plan.Unsupported, "volumes[0]", c.why)
		})
	}
}

// the files the program itself made while it ran count as those of the entrypoint do
func TestKeptVolumeOfFilesMadeAtRunTime(t *testing.T) {
	in, _, obs := volumeInput(t)
	obs.Made, obs.CreatedAtRuntime = nil, []string{"/var/lib/mysql/ibdata1"}
	p := mustGen(t, in)
	if len(p.Services[0].Manifest.Mounts) != 1 {
		t.Fatalf("Mounts = %v", p.Services[0].Manifest.Mounts)
	}
}

func TestAnonymousVolumeWithTheOption(t *testing.T) {
	in, db, _ := volumeInput(t)
	db.Volumes = []compose.Volume{{Type: "volume", Target: "/var/lib/mysql"}}
	p := mustGen(t, in)
	want1(t, p, "db", plan.Unsupported, "volumes[0]", "--volumes keeps named volumes only")
}

func TestVolumeNotKeptOfTheComposeFile(t *testing.T) {
	const plain = "    volumes: [dbdata:/var/lib/mysql]\n"
	for name, c := range map[string]struct {
		service, more, why string
	}{
		"nocopy long":   {service: "    volumes:\n      - type: volume\n        source: dbdata\n        target: /var/lib/mysql\n        volume:\n          nocopy: true\n", why: "nocopy"},
		"tmpfs key":     {service: plain + "    tmpfs: /var/lib/mysql/tmp\n", why: "at or under it"},
		"tmpfs list":    {service: plain + "    tmpfs: [\"/var/lib/mysql:size=1m\"]\n", why: "at or under it"},
		"tmpfs unknown": {service: plain + "    tmpfs: ${T}\n", why: "a tmpfs of the service has a variable"},
		"extends":       {service: plain, more: "  other:\n    extends:\n      service: db\n", why: "has extends"},
		"include":       {service: plain, more: "include: [other.yaml]\n", why: "has include"},
		"plugin driver": {service: plain, more: "volumes:\n  dbdata:\n    driver: rexray/ebs\n", why: "has the driver rexray/ebs"},
	} {
		t.Run(name, func(t *testing.T) {
			p, err := compose.Parse([]byte("name: proj\nservices:\n  db:\n    image: db:1\n" + c.service + c.more))
			if err != nil {
				t.Fatal(err)
			}
			in, _, _ := volumeInput(t)
			in.Project = p
			got := mustGen(t, in)
			if m := got.Services[0].Manifest.Mounts; len(m) != 0 {
				t.Fatalf("it is kept: %v", m)
			}
			want1(t, got, "db", plan.Unsupported, "volumes[0]", c.why)
		})
	}
}

func TestKeptVolumeOfTheLocalDriver(t *testing.T) {
	p, err := compose.Parse([]byte("name: proj\nservices:\n  db:\n    image: db:1\n    volumes: [dbdata:/var/lib/mysql]\nvolumes:\n  dbdata:\n    driver: local\n"))
	if err != nil {
		t.Fatal(err)
	}
	if p.VolumeDrivers["dbdata"] != "local" {
		t.Errorf("VolumeDrivers = %v", p.VolumeDrivers)
	}
	in, _, _ := volumeInput(t)
	in.Project = p
	if m := mustGen(t, in).Services[0].Manifest.Mounts; len(m) != 1 {
		t.Errorf("Mounts = %v", m)
	}
}

func TestVolumeNotKeptOfTheProgram(t *testing.T) {
	for name, c := range map[string]struct {
		argv []string
		cwd  string
	}{
		"script":          {argv: []string{"node", "/var/lib/mysql/server.js"}},
		"relative script": {argv: []string{"node", "server.js"}, cwd: "/var/lib/mysql"},
		"relative path":   {argv: []string{"node", "mysql/server.js"}, cwd: "/var/lib"},
		"value of a flag": {argv: []string{"app", "--config=/var/lib/mysql/server.js"}},
	} {
		t.Run(name, func(t *testing.T) {
			in, _, obs := volumeInput(t)
			obs.Argv, obs.WorkingDir = c.argv, c.cwd
			put(t, obs.Sysroot, "var/lib/mysql/server.js")
			p := mustGen(t, in)
			if m := p.Services[0].Manifest.Mounts; len(m) != 0 {
				t.Fatalf("it is kept: %v", m)
			}
			want1(t, p, "db", plan.Unsupported, "volumes[0]", "started with a file that is in it (/var/lib/mysql/server.js)")
		})
	}
}

// a file that the program made is data, also when an argument names it
func TestKeptVolumeOfADataFileInTheArguments(t *testing.T) {
	in, _, obs := volumeInput(t)
	obs.Argv = []string{"app", "--data", "/var/lib/mysql/ibdata1", "/var/lib/mysql/absent"}
	if m := mustGen(t, in).Services[0].Manifest.Mounts; len(m) != 1 {
		t.Errorf("Mounts = %v", m)
	}
}

func TestVolumeInEtcNotKept(t *testing.T) {
	for _, target := range []string{"/etc", "/etc/app"} {
		in, db, obs := volumeInput(t)
		db.Volumes[0].Target = target
		put(t, obs.Sysroot, strings.TrimPrefix(target, "/")+"/made")
		obs.Made = []string{target + "/made"}
		p := mustGen(t, in)
		if m := p.Services[0].Manifest.Mounts; len(m) != 0 {
			t.Fatalf("%s is kept: %v", target, m)
		}
		want1(t, p, "db", plan.Unsupported, "volumes[0]", "it is in /etc")
	}
}

func TestVolumeReportOfTheProjectName(t *testing.T) {
	in, _, _ := volumeInput(t)
	in.ProjectNameFrom = "name: of the compose file"
	want1(t, mustGen(t, in), "", plan.Note, "kept volumes", "the project name proj (from name: of the compose file")
	want1(t, mustGen(t, in), "", plan.Note, "kept volumes", "the -p, --env-file and --project-directory options of docker compose")

	in.VolumeRefusal = "no name for it"
	p := mustGen(t, in)
	if m := p.Services[0].Manifest.Mounts; len(m) != 0 {
		t.Fatalf("it is kept: %v", m)
	}
	want1(t, p, "db", plan.Unsupported, "volumes[0]", "no name for it")
}

func TestKeptVolumeOfPostgresWarns(t *testing.T) {
	in, _, obs := volumeInput(t)
	obs.Program = "/usr/lib/postgresql/16/bin/postgres"
	p := mustGen(t, in)
	want1(t, p, "db", plan.Approximated, "volumes[0]", "postmaster.pid")
}

// a later conversion would not update these files of the program, so they are not data
func TestVolumeWithAFileNamedInAListOrAfterAShortOptionNotKept(t *testing.T) {
	for name, argv := range map[string][]string{
		"class path": {"java", "-cp", "/usr/lib/a.jar:/var/lib/mysql/b.jar", "Main"},
		"joined":     {"app", "-c/var/lib/mysql/b.jar"},
		"agent":      {"java", "-javaagent:/var/lib/mysql/b.jar", "Main"},
	} {
		t.Run(name, func(t *testing.T) {
			in, _, obs := volumeInput(t)
			obs.Argv = argv
			put(t, obs.Sysroot, "var/lib/mysql/b.jar")
			if m := mustGen(t, in).Services[0].Manifest.Mounts; len(m) != 0 {
				t.Errorf("kept: %v", m)
			}
		})
	}
}

// a class path dir/* names the files of dir
func TestVolumeNotKeptWithAClassPathWildcard(t *testing.T) {
	for label, c := range map[string]struct {
		wd, cp string
		jar    bool
		kept   bool
	}{
		"a jar in it":        {cp: "/var/lib/mysql/*", jar: true},
		"in a list":          {cp: "/app:/var/lib/mysql/*", jar: true},
		"relative":           {wd: "/var/lib/mysql", cp: "*", jar: true},
		"only what was made": {cp: "/var/lib/mysql/*", kept: true},
		"another directory":  {cp: "/var/lib/*", jar: true, kept: true},
	} {
		t.Run(label, func(t *testing.T) {
			in, _, obs := volumeInput(t)
			obs.Argv = []string{"java", "-cp", c.cp, "Main"}
			obs.WorkingDir = c.wd
			if c.jar {
				put(t, obs.Sysroot, "var/lib/mysql/b.jar")
			}
			if m := mustGen(t, in).Services[0].Manifest.Mounts; (len(m) != 0) != c.kept {
				t.Errorf("mounts = %v, want kept %v", m, c.kept)
			}
		})
	}
}
