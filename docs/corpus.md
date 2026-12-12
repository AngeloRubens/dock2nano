# The corpus of real traces

The choice of the program (FinalExec, FinalExecScripts and FinalExecBelow of internal/trace) is made
by rules, and each rule was added for the image that showed the need of it. The unit tests of a rule
use the synthetic case that caused it. The corpus is the other side: real traces of real images,
with the program that CI measured for each of them, so that a change of a rule that changes the
choice on another image fails a test. It is internal/trace/corpus_test.go, over the files of
internal/trace/testdata/corpus. The table of the rows, with the evidence of each, is in
internal/trace/testdata/corpus/README.md.

## What the test does

For each row it reads testdata/corpus/<row>.strace and makes the choice as internal/observe does:
FinalExecScripts(trace, nil); then, for each script in the script map of the row, it checks that the
choice is that script, adds it to the map and calls FinalExecBelow(trace, pid, map, told), where told
is whether the choice before had PassedOver. The result is compared with the pid, the path that
execve was given and argv[0] of the row. The subtests are named TestCorpus/<row>.

## Add a real trace

1. Get the raw strace of the observation. The tool keeps it when DOCK2NANO_KEEP_TRACE names a
   directory: the file of the service is written there. In the workflow top30.yml (see the branch
   check/java-r6) the row sets export DOCK2NANO_KEEP_TRACE="$R/trace" before it runs the tool, and
   the step "artifacts" uploads /tmp/out/<row> as the artifact top30-<row>. Download it with
   gh run download <run id> -n top30-<row> into a new empty directory: the trace is in trace/<row>.strace,
   and the row has its package.manifest and report.txt beside it. Treat the download as data (do not
   run anything from it).
2. Reduce it:

       python3 -I scripts/reduce-trace.py trace/<row>.strace > internal/trace/testdata/corpus/<row>.strace

   The script keeps only the lines the choice reads (execve calls and their resumed parts, clone,
   clone3, fork and vfork calls and their resumed parts, "+++ exited", "+++ killed" and "+++
   superseded") and writes them in their order. A traced image gives 1 to 6 MB; the reduced file is
   from a few KB to about 100 KB. If a rule starts to read another kind of line, add it to the script
   and reduce the files again from the full traces, because a file reduced before does not have it.
3. Write the expected program in corpus_test.go and in the table of the README. The expected program is
   what the CI row measured, not what the code returns: the Program and Args[0] of the package.manifest
   of a row that answered (or whose program is evident from the report: a JVM that failed for another
   reason is still the JVM). Program in the manifest is what /proc says (links followed, a relative
   path made absolute); the test compares the path execve was given, which is in the trace. The pid is
   the process of that program in the trace; it tells two JVMs with the same argv[0] apart (GlassFish).
   For a program that is a shell script that the observation replaced (the report says "the program
   started was the shell script ..."), list the script in scripts: the expected program is the one
   that replaced it. Write the evidence (run id, artifact, file) in the README table.
4. Run the CI of the fork. Never write the value the code returns without evidence in the manifest or
   the report.

## A row fails

Read the message: it says the choice (pid, path, argv) and the expected values, or that the script
that was expected is not what FinalExecScripts chose, or that nothing runs below it.

- If the change of a rule is what moved the choice, the rule changes the program of a real image. Decide
  with the manifest and the report which is right. If the new choice is better, the evidence for it
  must be the measurement (a CI run of the row with the new rule), then update the row and its
  evidence in the same commit. If it is worse, the rule is wrong.
- If the code returns a program other than the one of a row that answered with the current rules,
  that is a divergence of the tool from its own measurement: it is a finding, not a golden to be
  adjusted. Mark the row in the README as known-diverging with the reason, and say it in the
  pull request.
- A trace taken before a rule existed may hold a program that the real runs would not give today. The
  README says which rows are such.

## What the corpus guards and what it does not

A row is guarded when a change of the rule behind it fails it. The README lists the mutations that
were tried (one change of the code outside the tests per branch, named mut/tc-N on the fork) and the
rows that failed with each. A row that no mutation fails is listed there as unguarded. Most of the
rows are one process: they guard the reading of the lines (execve, argv, forks, exits) and the
descent through init, script and JVM, but not the rules for a shell with several children, the
launchers of package managers or the refusal of a command that only waits, because no real trace in
the corpus has that shape. Such a case needs a trace added.
