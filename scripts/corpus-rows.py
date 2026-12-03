#!/usr/bin/env python3
"""Turn testdata/official/rows.tsv into matrix `include` lines in the format of
.github/workflows/top30.yml, so they can be pasted into a workflow.

Usage:
  python3 scripts/corpus-rows.py [--tsv FILE] [--category C]... [--name N]...
                                 [--shard I/N] [--skip-note TEXT]...
                                 [--with-compose] [--limit K]

Rows without a Dockerfile (dockerfile "-") are compose samples: they are skipped unless
--with-compose is given, because the matrix of top30.yml has no compose field; with the flag they
are printed as a comment line only. Python 3 standard library only.
"""
import argparse
import csv
import sys

COLUMNS = ["name", "repo", "sha", "dockerfile", "context", "compose", "port", "probe", "category", "note"]


EXTRA_COLUMNS = ["name", "prepare", "build_args", "command"]


def read_extra(path):
    """name -> {prepare, build_args, command} from testdata/official/extra.tsv; "-" is empty."""
    out = {}
    try:
        f = open(path, newline="", encoding="utf-8")
    except FileNotFoundError:
        return out
    with f:
        for n, rec in enumerate(csv.reader(f, delimiter="\t", quoting=csv.QUOTE_NONE), 1):
            if not rec or rec[0].startswith("#") or rec[0] == "name":
                continue
            if len(rec) != len(EXTRA_COLUMNS):
                sys.exit("%s:%d: %d columns, want %d" % (path, n, len(rec), len(EXTRA_COLUMNS)))
            d = dict(zip(EXTRA_COLUMNS, rec))
            out[d["name"]] = {k: ("" if v == "-" else v) for k, v in d.items() if k != "name"}
    return out


def q(s):
    return '"' + s.replace("\\", "\\\\").replace('"', '\\"') + '"'


def read_rows(path):
    rows = []
    with open(path, newline="", encoding="utf-8") as f:
        for n, rec in enumerate(csv.reader(f, delimiter="\t"), 1):
            if not rec or rec[0].startswith("#") or rec[0] == "name":
                continue
            if len(rec) != len(COLUMNS):
                sys.exit("%s:%d: %d columns, want %d" % (path, n, len(rec), len(COLUMNS)))
            rows.append(dict(zip(COLUMNS, rec)))
    return rows


def line(r):
    # same keys and order as the entries of top30.yml: name, repo, sha, dockerfile, context, port, probe
    return ("          - {name: %s, repo: %s, sha: %s, dockerfile: %s, context: %s, port: %s, probe: %s}"
            % (r["name"], r["repo"], r["sha"], r["dockerfile"], q(r["context"]), q(r["port"]), r["probe"]))


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--tsv", default="testdata/official/rows.tsv")
    ap.add_argument("--category", action="append", default=[])
    ap.add_argument("--name", action="append", default=[])
    ap.add_argument("--shard", help="I/N: keep every row whose index modulo N is I (I from 0)")
    ap.add_argument("--skip-note", action="append", default=[], help="drop rows whose note contains this text, for example 'needs mvn package'")
    ap.add_argument("--with-compose", action="store_true")
    ap.add_argument("--limit", type=int, default=0)
    a = ap.parse_args()
    rows = read_rows(a.tsv)
    seen = set()
    for r in rows:
        if r["name"] in seen:
            sys.exit("duplicate name " + r["name"])
        seen.add(r["name"])
        if not r["port"].isdigit() or r["probe"] not in ("http", "tcp"):
            sys.exit("bad port or probe in row " + r["name"])
    if a.category:
        rows = [r for r in rows if r["category"] in a.category]
    if a.name:
        rows = [r for r in rows if r["name"] in a.name]
    for t in a.skip_note:
        rows = [r for r in rows if t not in r["note"]]
    if a.shard:
        i, n = (int(x) for x in a.shard.split("/"))
        rows = [r for k, r in enumerate(rows) if k % n == i]
    out = []
    for r in rows:
        if r["dockerfile"] == "-":
            if a.with_compose:
                out.append("          # compose only: %s %s@%s %s (no Dockerfile row)" % (r["name"], r["repo"], r["sha"], r["compose"]))
            continue
        out.append(line(r))
    if a.limit:
        out = out[: a.limit]
    print("\n".join(out))


if __name__ == "__main__":
    main()
