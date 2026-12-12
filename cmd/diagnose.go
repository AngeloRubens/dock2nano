package cmd

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/AngeloRubens/dock2nano/internal/diagnose"
)

// maxConsole is the most that diagnose reads of a console.
const maxConsole = 64 << 20

// diagOptions are the flags of diagnose.
type diagOptions struct {
	console string
	pkg     string
	image   string
	repair  bool
}

// parseDiagnose reads the flags of diagnose and checks that they fit together. Its errors are
// usage errors.
func (a *App) parseDiagnose(args []string) (*diagOptions, error) {
	o := &diagOptions{}
	set := flag.NewFlagSet(ToolName+" diagnose", flag.ContinueOnError)
	set.SetOutput(io.Discard)
	set.StringVar(&o.console, "console", "", "")
	set.StringVar(&o.pkg, "package", "", "")
	set.StringVar(&o.image, "image", "", "")
	set.BoolVar(&o.repair, "repair", false, "")
	if err := set.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			a.usage(a.Stdout)
			return nil, err
		}
		return nil, fmt.Errorf("%v (see \"%s help\")", err, ToolName)
	}
	if set.NArg() > 0 {
		return nil, fmt.Errorf("unexpected argument %q (see \"%s help\")", set.Arg(0), ToolName)
	}
	if o.console == "" {
		return nil, errors.New("--console is required (a file, or - for the standard input)")
	}
	if o.repair && (o.pkg == "" || o.image == "") {
		return nil, errors.New("--repair needs --package and --image")
	}
	if !o.repair && (o.pkg != "" || o.image != "") {
		return nil, errors.New("--package and --image go with --repair")
	}
	return o, nil
}

// diagnoseCmd runs diagnose and returns the exit status: 0 when nothing is left to do, 1 when a
// finding remains or the console cannot be read, 2 for a usage error.
func (a *App) diagnoseCmd(ctx context.Context, args []string) int {
	o, err := a.parseDiagnose(args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		fmt.Fprintf(a.Stderr, "%s: %v\n", ToolName, err)
		return 2
	}
	text, err := a.readConsole(o.console)
	if err != nil {
		fmt.Fprintf(a.Stderr, "%s: %v\n", ToolName, err)
		return 1
	}
	findings := diagnose.Analyze(text)
	var results []diagnose.Result
	if o.repair && len(findings) > 0 {
		results = diagnose.Repair(ctx, a.Images, o.image, o.pkg, findings)
	}
	return a.printDiagnosis(findings, results, diagnose.Classify(text))
}

// readConsole reads the console from a file, or from the standard input for "-".
func (a *App) readConsole(name string) (string, error) {
	var data []byte
	var err error
	if name == "-" {
		if a.Stdin == nil {
			return "", errors.New("no standard input")
		}
		data, err = io.ReadAll(io.LimitReader(a.Stdin, maxConsole+1))
	} else {
		// the file is read through a limit, so that a file larger than maxConsole is never held whole
		var f io.ReadCloser
		if a.OpenFile == nil {
			return "", errors.New("no way to open a file")
		}
		f, err = a.OpenFile(name)
		if err == nil {
			data, err = io.ReadAll(io.LimitReader(f, maxConsole+1))
			f.Close()
		}
	}
	if err != nil {
		return "", fmt.Errorf("reading the console: %w", err)
	}
	if len(data) > maxConsole {
		return "", fmt.Errorf("the console is larger than %d bytes", maxConsole)
	}
	return string(data), nil
}

// printDiagnosis writes one block per finding and the final line, and returns the exit status.
func (a *App) printDiagnosis(findings []diagnose.Finding, results []diagnose.Result, console string) int {
	key := func(f diagnose.Finding) string { return fmt.Sprintf("%d %s %s", f.Line, f.Kind, f.Path) }
	byFinding := map[string]diagnose.Result{}
	for _, r := range results {
		byFinding[key(r.Finding)] = r
	}
	var repaired []string
	remaining := 0
	var b strings.Builder
	for i, f := range findings {
		fmt.Fprintf(&b, "finding %d: %s\n", i+1, f.Kind)
		fmt.Fprintf(&b, "  evidence (line %d): %s\n", f.Line, f.Evidence)
		if f.Path != "" {
			fmt.Fprintf(&b, "  path: %s\n", f.Path)
		}
		fmt.Fprintf(&b, "  meaning: %s\n", f.Meaning)
		fmt.Fprintf(&b, "  advice: %s\n", f.Advice)
		r, tried := byFinding[key(f)]
		switch {
		case tried:
			fmt.Fprintf(&b, "  repair: %s\n", r.Detail)
			if r.Repaired {
				repaired = append(repaired, f.Kind+" "+f.Path)
			} else {
				remaining++
			}
		case f.Repairable:
			fmt.Fprintf(&b, "  repair: not tried (give --repair with --package and --image)\n")
			remaining++
		default:
			remaining++
		}
		b.WriteString("\n")
	}
	switch {
	case len(findings) == 0:
		switch console {
		case diagnose.ConsoleEmpty:
			b.WriteString("console empty: the file has no text, so no failure can be recognised (the program printed nothing, or the console was not saved)\n")
		case diagnose.ConsoleNetwork:
			b.WriteString("console has only the network lines of the guest (\"assigned\"), no output of the program: no known failure found (the program printed nothing, or did not start)\n")
		default:
			b.WriteString("console has output but no known pattern: no known failure found in the console\n")
		}
	default:
		noun := "findings"
		if len(findings) == 1 {
			noun = "finding"
		}
		fmt.Fprintf(&b, "%d %s, %d repaired", len(findings), noun, len(repaired))
		if len(repaired) > 0 {
			fmt.Fprintf(&b, " (%s)", strings.Join(repaired, ", "))
		}
		fmt.Fprintf(&b, ", %d remaining\n", remaining)
		if len(repaired) > 0 {
			fmt.Fprintf(&b, "%s did not run ops: run ops again to see whether the repair is enough.\n", ToolName)
		}
	}
	io.WriteString(a.Stdout, b.String())
	if remaining > 0 {
		return 1
	}
	return 0
}
