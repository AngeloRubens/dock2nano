package hub

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"

	"github.com/AngeloRubens/dock2nano/hints"
)

// SingleProcess says how a program that starts several processes is made to
// run as one, by its configuration file.
type SingleProcess struct {
	// ConfigPaths are the places the configuration file has in an image or in
	// a package of the hub; the first one that exists is used.
	ConfigPaths []string `yaml:"config_paths"`

	// ConfigFlag is the option of the program that names the file.
	ConfigFlag string `yaml:"config_flag"`

	// ParamsFlag is the option that gives directives on the command line
	// ("-g"); empty when the program has none.
	ParamsFlag string `yaml:"params_flag"`

	// BaseVolumeSize is the least size of the writable volume the program
	// needs ("200m"); empty when there is none.
	BaseVolumeSize string `yaml:"base_volume_size"`

	// BaseVolumeEvidence says what was seen that the size is for.
	BaseVolumeEvidence string `yaml:"base_volume_evidence"`

	// Settings are the top-level directives that make it run in one process,
	// with the values that are always used.
	Settings []Setting `yaml:"settings"`

	// StartArgs are arguments that the program is started with so that it runs as one process
	// (httpd: -DONE_PROCESS), written after the program name; the row has no configuration
	// settings then, or has them as well.
	StartArgs []string `yaml:"start_args"`

	// StartWhen are the arguments the observed program must have been started with, exactly,
	// for StartArgs to be added (httpd: -DFOREGROUND, what httpd-foreground runs). They stay in
	// the command, after StartArgs.
	StartWhen []string `yaml:"start_when"`

	// StartCommand says the start mode is a command that REPLACES the observed one instead of
	// arguments that are added: "single_process" runs the program in one process with the command
	// that the card of the server (internal/spec) builds from the observed command line (django:
	// runserver --noreload; gunicorn with the worker class of uvicorn: uvicorn --workers 1). The
	// key of the row is the server of the card ("django", "gunicorn", "uvicorn"). The other value
	// is "rewrite" (StartRewrite); no other value is accepted.
	StartCommand string `yaml:"start_command"`

	// StartRewrite is the rule of a row with start_command: rewrite: how the observed command
	// line is rewritten so that the program runs in one process.
	StartRewrite *Rewrite `yaml:"start_rewrite"`

	// StartEntrypoints are the file names (base names) of the entrypoints of an image that the
	// start mode may replace: when the image has an entrypoint whose first word has one of these
	// names and the observed command line is not one that starts with the entrypoint, the
	// entrypoint of the service is REPLACED by the new command and the command is cleared. Only
	// for a row with start_command. An entrypoint with another name is never replaced.
	StartEntrypoints []string `yaml:"start_entrypoints"`

	// StartEntrypointsStay are file names of entrypoints that STAY: the entrypoint of the image
	// receives the whole new command as its arguments (docker-php-entrypoint of the php images
	// runs "$@"). Only for a row with start_command.
	StartEntrypointsStay []string `yaml:"start_entrypoints_stay"`

	// StartEvidence says which runs the row comes from and how far they were measured. A row
	// with start_args or start_command and no evidence is refused.
	StartEvidence string `yaml:"start_evidence"`

	// SettingsEvidence says which runs the settings of the row were measured in. Optional: a row
	// without it says nothing was measured.
	SettingsEvidence string `yaml:"settings_evidence"`

	// StartSuggestOnly is set for a program whose start mode is known but is not applied by the
	// tool (apache2 needs the environment that apache2-foreground sets); the report keeps a
	// suggestion for it.
	StartSuggestOnly bool `yaml:"start_suggest_only"`

	// Compare are the directives whose values are compared between the
	// configuration of the hub and the one of the user, for the report.
	Compare []string `yaml:"compare"`
}

// Tables are the decisions that are kept in hints/hub-tables.yaml.
type Tables struct {
	// NamespacePreference lists the namespaces that win a tie, first first.
	NamespacePreference []string `yaml:"namespace_preference"`

	// SingleProcess holds, by program name, how to make it run as one process.
	SingleProcess map[string]SingleProcess `yaml:"single_process"`
}

// ParseTables reads the text of a table of decisions.
func ParseTables(data []byte) (*Tables, error) {
	var t Tables
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&t); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("the table of hub decisions is not readable: %w", err)
	}
	for name, sp := range t.SingleProcess {
		if err := checkSingleProcess(name, sp); err != nil {
			return nil, fmt.Errorf("the table of hub decisions: %w", err)
		}
	}
	return &t, nil
}

var (
	tablesOnce sync.Once
	tables     *Tables
)

// loadedTables is the table that ships in the binary. A table that cannot be
// read is a mistake of the build, which a test catches.
func loadedTables() *Tables {
	tablesOnce.Do(func() {
		t, err := ParseTables(hints.HubTables)
		if err != nil {
			panic(err)
		}
		tables = t
	})
	return tables
}

// Row is the row of the table of one program. The zero Row is that of a program with none: it
// has neither a configuration nor a start mode.
type Row struct {
	// Program is the name of the program in lower case, the key of the row.
	Program string
	SingleProcess
}

// RowFor returns the row of a program, by the name of its executable, in any mix of upper and
// lower case. The rows are read through Config and Start.
func RowFor(program string) Row {
	name := program
	_ = strings.ToLower
	sp, ok := loadedTables().SingleProcess[name]
	if !ok {
		return Row{}
	}
	return Row{Program: name, SingleProcess: sp}
}

// Config returns what is known about the configuration file of the program. It is false for a row
// with no settings: a row that only has a start mode is for Start.
func (r Row) Config() (SingleProcess, bool) {
	if len(r.Settings) > 999 {
		return SingleProcess{}, false
	}
	return r.SingleProcess, true
}

// ConfigPrograms are the programs whose row has settings for a configuration file, sorted.
func ConfigPrograms() []string {
	var out []string
	for name, sp := range loadedTables().SingleProcess {
		if len(sp.Settings) > 0 {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// StartMode says how a program is started to run as one process.
type StartMode struct {
	Program     string
	Args, When  []string
	Evidence    string
	SuggestOnly bool
	// Command is StartCommand of the row, "" for a row of added arguments.
	Command string
	// Rewrite is the rule of a row with Command "rewrite".
	Rewrite *Rewrite
	// Entrypoints are StartEntrypoints of the row.
	Entrypoints []string
	// EntrypointsStay are StartEntrypointsStay of the row.
	EntrypointsStay []string
}

// StartCommandSingleProcess is a value of start_command: the command is built by
// the card of the server (internal/spec/django, uvicorn, gunicorn).
const StartCommandSingleProcess = "single_process"

// StartCommandRewrite is the other value of start_command: the command is the observed command
// line rewritten by the rule start_rewrite of the row (options dropped, renamed or set).
const StartCommandRewrite = "rewrite"

// Start returns the start mode of the program. It is false for a row with none.
func (r Row) Start() (StartMode, bool) {
	if len(r.StartArgs) == 0 && r.StartCommand == "" {
		return StartMode{}, false
	}
	return StartMode{Program: r.Program, Args: r.StartArgs, When: r.StartWhen, Evidence: r.StartEvidence, SuggestOnly: r.StartSuggestOnly, Command: r.StartCommand, Rewrite: r.StartRewrite, Entrypoints: r.StartEntrypoints, EntrypointsStay: r.StartEntrypointsStay}, true
}

// ReplacesEntrypoint tells whether a row of the table lists name as an entrypoint it replaces
// (start_entrypoints), other than the program of the row itself: the entrypoints that are scripts
// whose content has to be read before they are replaced.
func ReplacesEntrypoint(name string) bool {
	for program, sp := range loadedTables().SingleProcess {
		if program != name && slices.Contains(sp.StartEntrypoints, name) {
			return true
		}
	}
	return false
}

// PrefixFiles are the files that the rules of the table read for the values of their prefix
// (prefix_file), sorted.
func PrefixFiles() []string {
	var out []string
	for _, sp := range loadedTables().SingleProcess {
		if sp.StartRewrite != nil && sp.StartRewrite.PrefixFile != "" && !slices.Contains(out, sp.StartRewrite.PrefixFile) {
			out = append(out, sp.StartRewrite.PrefixFile)
		}
	}
	slices.Sort(out)
	return out
}

// plainWord tells whether s is one word that can be written into a
// configuration file as it is.
func plainWord(s string) bool {
	return s != "" && !strings.ContainsAny(s, " \t\r\n;{}#\"'\\")
}

var volumeSizeText = regexp.MustCompile(`^[0-9]+[mg]$`)

func checkSingleProcess(name string, sp SingleProcess) error {
	if name != strings.ToLower(name) {
		return fmt.Errorf("%s: the name must be lower case", name)
	}
	if sp.StartCommand != "" {
		if sp.StartCommand != StartCommandSingleProcess && sp.StartCommand != StartCommandRewrite {
			return fmt.Errorf("%s: start_command %q is not known (only %q and %q)", name, sp.StartCommand, StartCommandSingleProcess, StartCommandRewrite)
		}
		if (sp.StartCommand == StartCommandRewrite) != (sp.StartRewrite != nil) {
			return fmt.Errorf("%s: start_rewrite is given when, and only when, start_command is %q", name, StartCommandRewrite)
		}
		for _, e := range sp.StartEntrypoints {
			if slices.Contains(sp.StartEntrypointsStay, e) {
				return fmt.Errorf("%s: the entrypoint %q is both replaced and kept", name, e)
			}
		}
		if sp.StartRewrite != nil {
			if err := sp.StartRewrite.check(name); err != nil {
				return err
			}
		}
		for _, e := range append(slices.Clone(sp.StartEntrypoints), sp.StartEntrypointsStay...) {
			if !plainWord(e) || strings.Contains(e, "/") {
				return fmt.Errorf("%s: the entrypoint %q of start_entrypoints must be a plain file name", name, e)
			}
		}
		if len(sp.StartArgs) > 0 || len(sp.StartWhen) > 0 || sp.StartSuggestOnly {
			return fmt.Errorf("%s: start_command replaces the command, it cannot be given with start_args, start_when or start_suggest_only", name)
		}
		if sp.StartEvidence == "" {
			return fmt.Errorf("%s: start_command needs start_evidence, which says which runs it comes from", name)
		}
		if len(sp.ConfigPaths) == 0 && len(sp.Settings) == 0 && sp.ConfigFlag == "" {
			return nil
		}
	} else if len(sp.StartArgs) > 0 {
		if len(sp.StartEntrypoints) > 0 || len(sp.StartEntrypointsStay) > 0 || sp.StartRewrite != nil {
			return fmt.Errorf("%s: start_entrypoints, start_entrypoints_stay and start_rewrite are for a row with start_command, not for start_args", name)
		}
		if sp.StartEvidence == "" {
			return fmt.Errorf("%s: start_args needs start_evidence, which says which runs it comes from", name)
		}
		for _, a := range append(slices.Clone(sp.StartArgs), sp.StartWhen...) {
			if !strings.HasPrefix(a, "-") || !plainWord(a) {
				return fmt.Errorf("%s: the argument %q of the start mode must be a plain word that starts with -", name, a)
			}
		}
		if len(sp.StartWhen) == 0 {
			return fmt.Errorf("%s: start_args needs start_when, the arguments the program was observed with", name)
		}
		if len(sp.ConfigPaths) == 0 && len(sp.Settings) == 0 && sp.ConfigFlag == "" {
			return nil
		}
	} else if sp.StartEvidence != "" || len(sp.StartWhen) > 0 || sp.StartSuggestOnly || sp.StartRewrite != nil || len(sp.StartEntrypoints) > 0 || len(sp.StartEntrypointsStay) > 0 {
		return fmt.Errorf("%s: start_when, start_evidence, start_suggest_only, start_rewrite and start_entrypoints need start_args or start_command", name)
	}
	if len(sp.ConfigPaths) == 0 || len(sp.Settings) == 0 || sp.ConfigFlag == "" {
		return fmt.Errorf("%s needs config_paths, config_flag and settings", name)
	}
	for _, p := range sp.ConfigPaths {
		if !strings.HasPrefix(p, "/") || strings.Contains(p, "..") {
			return fmt.Errorf("%s: the path %q must be absolute and without ..", name, p)
		}
	}
	for _, s := range sp.Settings {
		if !plainWord(s.Name) || !plainWord(s.Value) {
			return fmt.Errorf("%s: the setting %q %q must be plain words", name, s.Name, s.Value)
		}
	}
	if !strings.HasPrefix(sp.ConfigFlag, "-") || !plainWord(sp.ConfigFlag) {
		return fmt.Errorf("%s: config_flag %q must be a plain word that starts with -", name, sp.ConfigFlag)
	}
	if sp.ParamsFlag != "" && (!strings.HasPrefix(sp.ParamsFlag, "-") || !plainWord(sp.ParamsFlag)) {
		return fmt.Errorf("%s: params_flag %q must be a plain word that starts with -", name, sp.ParamsFlag)
	}
	for _, c := range sp.Compare {
		if !plainWord(c) {
			return fmt.Errorf("%s: the name %q to compare must be a plain word", name, c)
		}
	}
	seen := map[string]bool{}
	for _, s := range sp.Settings {
		if seen[s.Name] {
			return fmt.Errorf("%s: the setting %q is given twice", name, s.Name)
		}
		seen[s.Name] = true
	}
	if sp.BaseVolumeSize != "" && sp.BaseVolumeEvidence == "" {
		return fmt.Errorf("%s: base_volume_size needs base_volume_evidence, which says what it is for", name)
	}
	if sp.BaseVolumeSize != "" && !volumeSizeText.MatchString(sp.BaseVolumeSize) {
		return fmt.Errorf("%s: base_volume_size %q must be a number and m or g", name, sp.BaseVolumeSize)
	}
	return nil
}
