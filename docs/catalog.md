# Catalog of programs

Purpose: hints/programs.yaml holds the names (and patterns of names) that the decisions per program
use, so that a name is written in one place with the group it belongs to. internal/catalog reads it
(embedded in the binary by hints/hints.go as hints.Programs) and answers the questions of the code.
The plan is to move the lists of names that are written in the code into this file one at a time,
each with a test that fails when its content changes; the first is the group below.

Rule of this step: no behaviour changes. Two groups moved so far: the interpreters that run a script
with a row of its own (puma run by ruby, celery by python), read by cmd/convert.go
(isScriptRunner), and interpreters.shells (sh, bash, dash, ash, zsh, ksh, mksh), read by
internal/trace/launcher.go (ShellCommand and Label, through isShell). Other lists that look the same
(the shells of internal/trace/trace.go and internal/gen/gen.go, the interpreters and the script
languages of launcher.go) are different sets and stay where they are until each is moved on its own.

Label and ShellCommand were moved together because they were the same set of shells in the same file
(launcher.go). The seven shells are still in two places: the group interpreters.shells and the local
map interpreters of launcher.go (node, nodejs and the shells); launcherRaw takes every interpreter
other than node and nodejs for a shell. TestShellsOfTheInterpreterMapAreTheGroup keeps the two equal,
and the map can be derived from the group in a later step.

## Format

    interpreters:
      script_runners: {pattern: '^(ruby[0-9.]*|perl|python[0-9.]*)$'}
      some_names: [node, nodejs]

- The top-level keys are sections; the only one so far is interpreters.
- A group is a list of names or a map with the single key pattern (a Go regular expression, which
  must compile; it is not anchored for you).
- Refused when the file is read: an unknown section, an unknown key in a group, a repeated section or
  group, an empty group name or one with a dot, an empty list, an empty, repeated or dotted name, a
  name or pattern that is not a string, an empty pattern, a pattern that does not compile, a second
  YAML document.
- The key of a group is dotted: interpreters.script_runners.
- internal/trace imports internal/catalog. The check that Catalog is a spec.Catalog is in an external
  test package (internal/catalog/spec_test.go): spec imports observe, which imports trace, which
  imports catalog, so an internal test file of catalog importing spec would be an import cycle.

## Use

- Catalog.Has(key) says whether a group or a section exists (it is a spec.Catalog).
- Names(key) gives a copy of a list, Pattern(key) a pattern; each is false for a group of the other
  kind or one that is not there. MustNames and MustPattern panic instead: a missing group is a mistake
  of the build.
- catalog.Default() is the catalog of the binary (always the same pointer). A file that cannot be
  read panics at every call; TestShippedScriptRunners reads it, so CI catches a bad file.

## Adding a group

1. Add it to hints/programs.yaml, copied as it is in the code that has it today.
2. Add its key to the list in TestShippedGroupsAreKnown, and a test that compares it with the old
   literal (copy the literal into the test) while the literal still exists.
3. Make the code read the group, and add a test of the code that uses it that fails when a name is
   taken out or added (see cmd/scriptrunners_test.go and internal/trace/shells_test.go).
4. A new section needs a field in the file type of internal/catalog/catalog.go and its name in Parse.
