#!/usr/bin/env python3
# reduce-trace.py keeps of a strace file only the lines that the choice of the program reads
# (internal/trace FinalExec, FinalExecScripts, FinalExecBelow and ChildProcesses), so that the
# reduced file gives the same choice as the full one:
#
#   execve calls, whole, cut in two ("<unfinished ...>") or changed to another pid, and the
#   "<... execve resumed>" lines that finish them (execveLine, the resumed case of finalExec)
#   clone, clone3, fork and vfork calls and their "<... clone resumed>" parts (forkLine, callLine)
#   "+++ exited", "+++ killed" and "+++ superseded by execve in pid N +++" (exitedLine, supersededLine)
#
# Every one of these starts with the pid of the process: "[pid 9] " or "9  ". The order of the
# lines is kept, so the order of the calls of each process and of the processes is the same.
# The lines are copied as they are. Nothing else is read by the choice: the file calls that
# TouchedPaths and CreatedPaths read are not kept, so the reduced file is not for them.
#
# Run it with the isolated mode, so that no module of the directory is loaded:
#
#   python3 -I scripts/reduce-trace.py full.strace > internal/trace/testdata/corpus/row.strace
import re
import sys

KEEP = re.compile(
    r"^(?:\[pid +\d+\] +|\d+ +)"
    r"(?:execve\("
    r"|<\.\.\. execve resumed>"
    r"|(?:clone3?|fork|vfork)\("
    r"|<\.\.\. (?:clone3?|fork|vfork) resumed>"
    r"|\+\+\+ (?:exited|killed|superseded))"
)


def main(argv):
    if len(argv) != 2:
        sys.stderr.write("usage: python3 -I reduce-trace.py trace.strace > reduced.strace\n")
        return 2
    with open(argv[1], "rb") as f:
        out = sys.stdout.buffer
        for line in f:
            text = line.decode("utf-8", "replace")
            if KEEP.match(text):
                out.write(line if line.endswith(b"\n") else line + b"\n")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
