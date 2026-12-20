# Official and vendor corpus

rows.tsv lists real Dockerfiles and docker compose samples taken from official or vendor
repositories (IBM, Red Hat, Eclipse, nginx, Apache, Payara, OmniFish, Spring, Quarkus, Helidon and
single binary servers). docs/corpus-official.md is the same table for reading, with the counts and
the verification record. The rows are candidates: none of them has been converted or run yet.

The file is tab separated, UTF-8, one header line, one line per candidate, ten columns:

  name       short unique id, lowercase, letters digits and dashes; it becomes the matrix name
  repo       owner/name on GitHub
  sha        full 40 character commit sha of the default branch HEAD at collection time (2026-11-29);
             never a branch name
  dockerfile path of the Dockerfile inside the repo at that sha, or "-" for a compose-only row
  context    build context directory relative to the repo root ("." is the root)
  compose    path of a compose file in the repo at that sha, or "-"
  port       the port the server is expected to listen on: the first EXPOSE of the Dockerfile
             unless the note says otherwise
  probe      http (2xx or 3xx counts as green) or tcp (an open port counts as green)
  category   source category: IBM, RedHat, Eclipse, nginx, Apache, Payara, OmniFish, Spring,
             Quarkus, Helidon, Redis, Memcached, Messaging, Proxy, Storage, Observability,
             Registry, Apps
  note       one line, free text: language and how it starts, and the known traps. Phrases used:
             "needs mvn package first" (the Dockerfile copies files that a build step makes, so
             docker build from a plain checkout fails), "ARG without default: X" (docker build
             needs --build-arg), "FROM uses a variable", "EXPOSE says N" (the port column differs
             from the Dockerfile), "compose services (n): a,b" (read from the compose file),
             "fork" and "archived" (taken from the GitHub metadata)

Every path in dockerfile, context and compose was checked with
gh api repos/OWNER/REPO/contents/PATH?ref=SHA on 2026-11-29; the result is in docs/corpus-official.md.
Ports marked in the notes as a guess were not read from a Dockerfile.

scripts/corpus-rows.py turns the rows into matrix include lines with the keys of
.github/workflows/top30.yml (name, repo, sha, dockerfile, context, port, probe):

  python3 scripts/corpus-rows.py --category Apache --skip-note "needs mvn package" --shard 0/4

Compose-only rows (dockerfile "-") are not printed unless --with-compose is given, and then only
as comment lines, because the matrix of top30.yml has no compose field.
