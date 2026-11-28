The real traces of the choice of the program

These files are the strace output of the observation of real images (the top30 and java rows on
the CI of the fork), reduced by scripts/reduce-trace.py to the lines the choice of the program reads:
execve calls (finished, cut in two, or changed to another pid), clone, clone3, fork and vfork calls,
their "resumed" parts, and the "+++ exited", "+++ killed" and "+++ superseded" lines. The reduced
file gives the same choice as the full one: that is checked by reading what execveLine, forkLine,
exitedLine, supersededLine, pidPrefix and callLine of internal/trace match, which is what the script
keeps. The file calls that TouchedPaths and CreatedPaths read are not kept, so the files are not for
them. The line numbers are not those of the full trace.

internal/trace/corpus_test.go makes the choice on each file as internal/observe does: FinalExecScripts,
then for each shell script of the row FinalExecBelow with the script added to the map. It compares the
pid, the path execve was given and argv[0] with the table below. How to add a row is in docs/corpus.md.

What the table means:

- The expected program comes from the package.manifest and the report of the CI row, never from what
  the code returns. Program in the manifest is the executable that /proc says (a link is followed:
  /usr/bin/java may be /usr/lib/jvm/.../bin/java there), and a relative path of execve is made absolute
  with the directory of the program; the test compares the path as execve was given it, so the
  columns can differ in that way only. Args[0] is the same in both.
- The pid is read by hand from the trace (the process that the manifest's command line belongs to) and
  is there because two JVMs of GlassFish have the same argv[0].
- "script map" is the list of shell scripts that the choice is made again below (the shebang rounds of
  observe). "-" means that the first choice is the program.
- Answered means that the body of the instance is in the artifact (body.txt not empty). The status
  code of a row is in the log of the CI run, not in the artifact, and where it is known the run id of
  docs/top30.md or docs/limits.md is given.
- The artifacts were downloaded into directories of the work area of the author (named in the
  evidence column as dir/row); the traces here are copies of their reduced form.

| row | trace file | expected program | script map | evidence |
| --- | --- | --- | --- | --- |
| wildfly-ja | wildfly-ja.strace | pid 92 /opt/java/openjdk/bin/java | /opt/jboss/wildfly/bin/standalone.sh | trace of ja/art/top30-wildfly: the manifest of that run has the script as the program (the old choice, a failure); the choice after the replacement is java: docs/limits.md and docs/top30.md, runs 46166550047 and 46168547965 (wildfly-a 200, "the program started was the shell script /opt/jboss/wildfly/bin/standalone.sh, java taken instead"); the java process is pid 92, the only child of the script in the trace |
| wildfly-wf | wildfly-wf.strace | pid 92 /opt/java/openjdk/bin/java | /opt/jboss/wildfly/bin/standalone.sh | art-wf/package.manifest: Program java, Args[0] /opt/java/openjdk/bin/java; body.txt answered (1391 bytes); same shape of trace as wildfly-ja |
| wildfly-a5 | wildfly-a5.strace | pid 9 /opt/java/openjdk/bin/java | - | a5/top30-wildfly/package.manifest: Program java, Args[0] /opt/java/openjdk/bin/java; the console of that row shows WFLYSRV0050 started |
| wildfly-hn-a | wildfly-hn-a.strace | pid 9 /opt/java/openjdk/bin/java | - | hr/art/top30-wildfly-hn-a: manifest java; body.txt answered; run 46148940246 (200) |
| wildfly-bm-a | wildfly-bm-a.strace | pid 8 /opt/java/openjdk/bin/java | - | art2/top30-wildfly-bm-a: manifest java; console shows WFLYSRV0050 started |
| glassfish-a | glassfish-a.strace | pid 49 /opt/java/openjdk/bin/java | - | je/art/top30-glassfish-a trace: the first JVM (pid 9, appserver-cli.jar) starts the server JVM (pid 49, made by the thread 20) as its only running child; docs/limits.md says the second JVM is pid 49; with the table of launchers runs 46166550047 and 46168547965 answer 200 with the note "jvm passed over" |
| glassfish-b | glassfish-b.strace | pid 47 /opt/java/openjdk/bin/java | - | je/art/top30-glassfish-b trace: the same shape (server JVM pid 47 of thread 19); docs/top30.md: runs 46166550047 and 46168547965 answer 200 |
| payara-a | payara-a.strace | pid 15 /usr/lib/jvm/zulu21/bin/java | /opt/payara/scripts/entrypoint.sh | je/art/top30-payara-a: manifest Program /usr/lib/jvm/zulu21/bin/java; tini (pid 9) starts the script (pid 10) which starts java (pid 15); docs/top30.md: runs 46166550047 and 46168547965 answer 200, "the program started was the shell script /opt/payara/scripts/entrypoint.sh (interpreter /bin/bash), java taken instead" |
| payara-b | payara-b.strace | pid 15 /usr/lib/jvm/zulu21/bin/java | /opt/payara/scripts/entrypoint.sh | as payara-a (je/art/top30-payara-b) |
| activemq | activemq.strace | pid 9 /usr/local/bin/entrypoint.sh | - | jc/art/top30-activemq: manifest Program /usr/local/bin/entrypoint.sh. This is the first measurement of the row: the archive was not unpacked and docker run printed "activemq: command not found" (docs/limits.md), so the script stopped before it started a JVM and the script is the only program in the trace. The trace of the later runs (java below the script, 46166550047 and 46168547965) is not kept in the download area, so the replacement of the script of activemq is not in the corpus |
| keycloak | keycloak.strace | pid 9 /usr/bin/java, argv[0] java | - | jc/art/top30-keycloak: manifest Program a java under /usr/lib/jvm, Args[0] java; keycloak-a answers 200 in runs 46166550047 and 46168547965 (docs/top30.md); this download is of a run where the row started with no answer |
| keycloak-b | keycloak-b.strace | pid 9 /usr/bin/java, argv[0] java | - | jc/art/top30-keycloak-b: manifest as above; body.txt answered (2401 bytes) |
| halo-a | halo-a.strace | pid 9 /opt/java/openjdk/bin/java, argv[0] java | - | art/h/package.manifest: Program java, Args java -XX:SharedArchiveFile=application.jsa -jar application.jar. No answer (UnsatisfiedLinkError extnet, docs/limits.md), but the program is the JVM of the application |
| halo | halo.strace | pid 9 /opt/java/openjdk/bin/java, argv[0] java | - | jx/art/top30-halo: same manifest, same failure cause; the program is evident |
| openliberty-ja | openliberty-ja.strace | pid 9 /opt/java/openjdk/bin/java | - | ja/art/top30-openliberty: manifest Program java; body.txt answered (18106 bytes), console "defaultServer server started" |
| openliberty-a | openliberty-a.strace | pid 9 /opt/java/openjdk/bin/java | - | jx/art/top30-openliberty-a: manifest as above; body.txt answered; run 46155342940 (200, docs/top30.md) |
| openliberty-kc | openliberty-kc.strace | pid 9 /opt/java/openjdk/bin/java | - | a6/top30-openliberty-kc: manifest as above; body.txt answered |
| tomee-a | tomee-a.strace | pid 9 /opt/java/openjdk/bin/java | - | je/art/top30-tomee-a: manifest Program java; body.txt answered (11455 bytes); run 46155589628 (200, docs/top30.md) |
| tomee-b | tomee-b.strace | pid 9 /opt/java/openjdk/bin/java | - | je/art/top30-tomee-b: as tomee-a |
| tomcat | tomcat.strace | pid 9 /opt/java/openjdk/bin/java | - | ja/art/top30-tomcat: manifest Program java; body.txt is the 404 page of Tomcat (answered, 404 in 60 of 60, docs/top30.md) |
| jenkins | jenkins.strace | pid 10 /opt/java/openjdk/bin/java, argv[0] java | - | jx/art/top30-jenkins: manifest Program java, Args java -Duser.home=/var/jenkins_home ...; body.txt is the login page of the server (403, docs/top30.md, not a green by the strict probe); tini (pid 9) starts the script of the image, which ended as java (pid 10) |
| helidon-se | helidon-se.strace | pid 9 /usr/java/jdk-21/bin/java, argv[0] java | - | a4/top30-helidon-se: manifest Program java, Args java -jar helidon-quickstart-se.jar; body.txt {"message":"Hello World!"} |
| helidon-t | helidon-t.strace | pid 10 /usr/java/jdk-21/bin/java, argv[0] java | - | a6/top30-helidon-t: same manifest; body.txt {"message":"Hello World!"} |
| petclinic-t | petclinic-t.strace | pid 9 /opt/java/openjdk/bin/java, argv[0] java | - | a6/top30-petclinic-t: manifest Program java -jar /app/spring-petclinic-kotlin.jar; body.txt is the home page (3879 bytes) |
| hapi-fhir | hapi-fhir.strace | pid 9 /usr/bin/java, argv[0] java | - | a4/top30-hapi-fhir: manifest Program java, Args java --class-path /app/main.war ...; no answer (a JDBC driver exception in the console), the program is evident |
| sonarqube-ja | sonarqube-ja.strace | pid 10 /opt/java/openjdk/bin/java | - | ja/art/top30-sonarqube: manifest java -jar lib/sonarqube.jar: the application JVM, which starts Elasticsearch and other JVMs below it and is not passed over (docs/limits.md); the row does not answer (posix_spawn error 38 on nanos) |
| sonarqube-a | sonarqube-a.strace | pid 9 /opt/java/openjdk/bin/java | - | a-son/package.manifest: the same; the trace holds three more JVMs and a bash below pid 9 |
| aspnet-dll-a | aspnet-dll-a.strace | pid 9 ./AspNetCoreRazorApp | - | art/top30-aspnet-dll-a: manifest Program /app/AspNetCoreRazorApp, Args[0] ./AspNetCoreRazorApp; body.txt answered (8809 bytes) |
| aspnet-hn-b | aspnet-hn-b.strace | pid 9 ./AspNetCoreRazorApp | - | hr/art/top30-aspnet-hn-b: same manifest; body.txt answered; run 46148940246 (aspnet-hn-b 200) |
| aspnet-hn-a-x2 | aspnet-hn-a-x2.strace | pid 9 ./AspNetCoreRazorApp | - | art-x2/top30-aspnet-hn-a: same manifest; body.txt answered (9200 bytes) |
| aspnet-gc-a | aspnet-gc-a.strace | pid 9 ./AspNetCoreRazorApp | - | hr/art2/top30-aspnet-gc-a: same manifest; body.txt answered; run 46149673710 (gc-a 200) |
| aspnet-allof-a | aspnet-allof-a.strace | pid 10 ./AspNetCoreRazorApp | - | a5/top30-aspnet-allof-a: same manifest; the row did not answer (body.txt empty, "no sysroot in package" in up.log), the program is evident |
| btcpay-allof | btcpay-allof.strace | pid 9 /usr/bin/dotnet, argv[0] dotnet | - | a5/top30-btcpay-allof: manifest Program /usr/share/dotnet/dotnet (the link /usr/bin/dotnet followed), Args dotnet BTCPayServer.dll; ip timeout, the program is evident |
| nop-wx0 | nop-wx0.strace | pid 9 /usr/bin/dotnet, argv[0] dotnet | - | a4/top30-nop-wx0: manifest Program /usr/share/dotnet/dotnet, Args dotnet Nop.Web.dll; the instance crashed in the kernel, the program is evident |
| eshop-wx0 | eshop-wx0.strace | pid 9 /usr/bin/dotnet, argv[0] dotnet | - | a4/top30-eshop-wx0: manifest Program /usr/share/dotnet/dotnet, Args dotnet Web.dll; as nop-wx0 |

Rows that are known to diverge from the real CI result, rows not guarded by any mutation, and the
state of the last run of the test are below.

Known divergences: none found yet.

Unguarded rows: not measured yet.
