homarr (ajnart/homarr c5873c6e481144cd18a70139ef23ac04ca8ab158, Dockerfile, context ".", port 7575)

What failed
The Dockerfile copies the output of a build made outside the image: COPY .next/standalone ./ (line 17) and
COPY .next/static ./.next/static (line 18). The repository has no .next directory, so the first-round error is
"/.next/static": not found.

What the project documents
.github/workflows/docker.yml at the pinned commit builds first and then builds the image (lines 63 and 65):
"yarn install" and "yarn turbo build" (package.json line 12: "build": "NEXTAUTH_SECRET=WILL_BE_OVERWRITTEN next build").
Neither CONTRIBUTING.md nor the README gives these steps for a user; the workflow is the only place.

Steps tried in CI
Field pre: "yarn install && yarn turbo build", run in the context directory before docker build.

CI result
Attempt 1, run 46189234803, job 141116021677: pre-build ended with an error (artifact prebuild.log, last lines):
"YN0035: fily-publish-gridstack@npm:0.0.13: The remote server failed to provide the requested resource, Response Code:
404 (Not Found), Request URL: https://registry.yarnpkg.com/fily-publish-gridstack/-/fily-publish-gridstack-0.0.13.tgz",
then "YN0000: Failed with errors in 54s". The result line: docker_build=not-run converted=no started=no
probe=not-run (the job stops when the pre step fails: the workflow ran in bash -e).
The dependency is required by package.json line 89 ("fily-publish-gridstack": "^0.0.13") and locked in yarn.lock
(lines 6872-6877, version 0.0.13). The npm registry document of that package, read with curl on 2026-11-28, has no
versions and carries "unpublished": {"time": "2026-09-14T21:02:57.652Z", versions 0.0.1 to 0.0.13}. So the package was
removed from npm by its author and the project at this commit cannot be installed from the registry any more.

Not solved. No second attempt: the missing package is not fixable with the steps the project documents (a different
version of the dependency or a vendored copy would be a change to the project, which is not done here).

Not known
Whether the build, the image and the start on nanos work once the dependency is available (not reached). Whether a
newer commit of the project has dropped the dependency.
