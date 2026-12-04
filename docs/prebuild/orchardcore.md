orchardcore (OrchardCMS/OrchardCore d4071e015b9df9a53e1a0355eea825bccff07a45, Dockerfile, context ".", port 80)

What failed
docker build of the Dockerfile stops at "dotnet publish" with (log of run 46183985211, job 141099670472):
"OrchardCore.Cms.Web.csproj : error NU1102: Unable to find package OrchardCore.Translations.All with version
(= 4.0.0-preview-20103)", "Found 16 version(s) in nuget.org [ Nearest version: 3.0.0 ]", "Failed to restore".
The SDK and the net11.0 framework are not the problem: the image mcr.microsoft.com/dotnet/sdk:11.0 pulls and the
restore runs.
Cause: Directory.Packages.props line 71 pins OrchardCore.Translations.All "[4.0.0-preview-20103]", a preview that is
not on nuget.org. The repository has a NuGet.config at its root (source "OrchardCoreTranslations" =
https://nuget.cloudsmith.io/orchardcore/preview/v3/index.json, with package source mapping) but the Dockerfile copies
only ./src, Directory.Build.props and Directory.Packages.props (lines 9-11), not NuGet.config, so inside the image the
restore sees only nuget.org.

Steps that fixed the build (as run in CI)
Field pre: "cp NuGet.config src/NuGet.config", run in the repository before docker build. NuGet looks for NuGet.config
in the directory of the project and every parent, and the Dockerfile copies ./src, so the file arrives in the image.
The project does not document this step: it is a workaround found from the log and the files. .dockerignore at the
pinned commit does not exclude it.

CI result
Attempt 1, run 46189234803, job 141116021441: pre-build exit 0, docker_build=ok seconds=179, convert_exit=0, then
compose_up=failed attempts 1, 2 and 3 ("ip timeout"), started=no, probe=not-run.
Attempt 2, run 46190709706, job 141120608066: pre-build exit 0, docker_build=ok seconds=138, convert_exit=0,
compose_up=failed in 3 of 3 tries ("ip timeout"), started=no.
Console of the instance (all tries): "*** signal 11 received by tid 2 ... lastvector: 000000000000000e (Page fault)",
the CLR fault already documented in docs/usage.md section 9 (the note "dotnet" of the report: of 9 measured .NET rows 3
started the server, 5 stopped with signal 11). Under docker the same image prints "Now listening on: http://[::]:80".
The row converts, and the package is made; it does not start on nanos in 2 attempts of 3 tries each. The diagnose
repair step was not reached because the workflow runs it only after a started instance without an answer.

Not known
Whether a start succeeds in some try (the .NET start is described as unreliable). Which environment variables or
which libraries would avoid the fault for this program: not measured here. The site setup of Orchard (first run shows a
setup page) is not part of the probe.
