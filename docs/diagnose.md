# dock2nano diagnose

Reads the console of an instance, as "ops instance logs NAME" prints it (the output of "ops compose up" has only lines of ops), and recognises the failures that are known. For each one it prints the line of the console, what it means and what to do. With --repair it copies the files that the program could not find from the image into the package.

The command never runs ops. It reads a text file and, with --repair, asks docker for files of an image (docker create, docker cp, and one docker run of find for a library that is named without a path). After a repair the user runs ops again; the command does not know whether the repair is enough.

## Usage

    dock2nano diagnose --console FILE [--package DIR --image IMAGE --repair]

- --console FILE: the text of the console. A single - reads the standard input. Required. At most 64 MiB are read; a larger console is an error (the file is read through that limit, not whole).
- --package DIR: a package folder made by convert (the one that holds sysroot/). Only with --repair.
- --image IMAGE: the image the files are copied from. Only with --repair.
- --repair: copy the missing files. It needs --package and --image; --package and --image without --repair are a usage error, so that nothing is ignored in silence.

Output is plain text: one block per finding (kind, the line of the console exactly as it is, the path it names, the meaning, the advice and, for a kind that can be repaired, the result of the repair), and a final line with the number of findings, how many were repaired and how many remain. A failure that the console shows many times is one finding, at its first line.

Exit status: 0 when no known failure was found or every finding was repaired (a file that was in the package already is not a repair); 1 when something remains (a finding that cannot be repaired, a repair that did not work, or a repairable finding with no --repair) or when the console cannot be read; 2 for a usage error.

## What --repair does and does not do

It copies a regular file of the image to the same path of pkg/sysroot. A link of the image is followed (at most 8 links) and the file it leads to is written under the name asked for. A path is refused, with the reason printed, when it is not absolute, has a .. element, is under /proc, /sys or /dev, is /etc/hosts, /etc/hostname or /etc/resolv.conf (the runtime writes them; the conversion writes its own), or leads out of the sysroot through a link of the sysroot. These are the checks that the observation uses for the same purpose (the guards of internal/trace).

A file that is in the package already is left as it is. Nothing was written, so the finding is not repaired: the output says "already in the package: <path>; if this console comes from a run made after the file was put there, the failure is not a missing file and the cause is elsewhere" and the exit status is 1. The wording is conditional because diagnose cannot tell when the console was made: running diagnose --repair a second time on the same console before running ops again shows it too, and then the file is simply the one the first run copied. On a console made after a repair it means the failure is still there (for a library under a directory that is a link see limits.md, "A directory that is a link"). When a library has several matches, the finding is repaired when at least one match was written and none failed. A file is written to a temporary file of its directory and renamed, so a failed copy leaves nothing half written. A temporary file (.diagnose- and digits) that a run killed in the middle left in the directory of the destination is removed by the next write there if it is older than 10 minutes (a younger one may belong to a repair that runs now), so that it does not ship in the next image. Run one repair at a time on a package. Two findings that name the same file (for example missingfile and configmissing) write it once and are both reported as repaired. A file larger than 1 GiB is not copied.

A shared library is named in the console without a path. The command runs find in a container of the image under /lib, /usr/lib and /opt, down to depth 8, for a file or link of that exact name; each match (at most 8) is copied to its own path. With no match, or more than 8, nothing is copied and the finding stays. The image needs a find command.

It does not decide which copy a program reads, does not run the program, and does not change the manifest or the configuration of the package.

## Catalog

| kind | what the console shows | repairable | where it is described |
| --- | --- | --- | --- |
| sharedlib | "error while loading shared libraries: NAME: cannot open shared object file: No such file or directory" | yes, when the image has the library under /lib, /usr/lib or /opt | limits.md, "A directory that is a link" |
| missingfile | java.nio.file.NoSuchFileException: /path, or java.io.FileNotFoundException: /path (No such file or directory) | yes, when the image has the path | limits.md, "Code never run during the observation" |
| jdklib | java.lang.UnsatisfiedLinkError: no NAME in system library path: DIR (the file is DIR/libNAME.so) | yes, when the image has the file | limits.md, "A page of the JDK library that is loaded late (halo)" |
| noprocess | "posix_spawn failed, error: 38 (Function not implemented)", "OSError: [Errno 38] Function not implemented", or "Cannot run program" | no | limits.md, "No fork", "SonarQube starts a child process", "A JVM that only starts the program" |
| kernelcrash | "no fault handler", "lastvector: 000000000000000d (General protection fault)" and "type: kernel", close together | no | limits.md, "A program that is a shell script" |
| signal11 | "*** signal 11 received" with "(Page fault)" and no "Now listening" anywhere in the console | no | limits.md, ".NET program stops with signal 11" |
| dotnetmemory | "Failed to load System.Private.CoreLib.dll" followed by "Out Of Memory" | no | limits.md, ".NET program stops with signal 11" |
| hostname | java.net.UnknownHostException: HOST, "HOST: Temporary failure in name resolution", Netty "Failed to resolve 'HOST'", libpq 'could not translate host name "HOST" to address', or .NET "Temporary failure in name resolution (HOST:PORT)" | no | limits.md, "The name of the machine", "ops-dns answers only .service names" |
| noboot | the "ip timeout" line of ops and nothing else but other lines of ops (spawning instance.., ip link show ..., no sysroot in package, "couldn't find mac", "mac is an empty string"); it says the file holds only ops lines, not that the guest printed nothing | no | limits.md, "ip timeout from ops" |
| gofork | Go: "fork/exec PROGRAM: function not implemented" (syncthing starting itself, a RoadRunner plugin of shlink starting php) | no | limits.md, "No fork" |
| configmissing | Go: "...: open /abs/path: no such file or directory", wrapped by the caller (a bare "open /path: no such file or directory" line is not read) | yes, when the image has the path; if it has not, the file is probably a bind mount or a volume of the compose file | limits.md, "Volumes", "Programs that need a config file, variables or another service" |
| envinvalid | "Invalid environment variables: [" followed by the list with path: [ 'NAME' ] | no | limits.md, "Programs that need a config file, variables or another service" |
| pagefill | "page fill failed with (result:out of memory)" (the kernel of the guest) | no | corpus-results-v3.md, cassandra-5 |
| coreclr | "Failed to create CoreCLR, HRESULT: 0x..." without "Out Of Memory" near it (with it the finding is dotnetmemory); the cause is not known | no | limits.md, ".NET program stops with signal 11" |
| jvmerror | the first line "Exception in thread "T" CLASS: MESSAGE"; for NoClassDefFoundError and ClassNotFoundException the advice is a jar missing from the package (the ofbiz row was instead a class path cut at 4096 bytes, which converting again with this version fixes); for an AssertionError "Platform not recognized", also as the "Caused by:" of an ExceptionInInitializerError, the advice is uname.sysname Linux in the package manifest; for an IllegalStateException whose message names a "startup timeout" (GreenMail) the advice says that the program names the setting of the wait | no | corpus-results-v3.md, ofbiz and tomcat-9-jre8; corpus-nonanswer.md, wildfly-quickstart-mail |
| erlchild | "Failed to write to erl_child_setup: N" (Erlang; the missing fork is a reading, not said by the console) | no | limits.md, "No fork" |
| usermissing | httpd "AH00543: httpd: bad user name X", nginx 'getpwnam("X") failed' | no | corpus-results-v3.md, sclorg-httpd-c9s and spring-petclinic-angular |
| openfailed | nginx 'open() "/abs/path" failed (2: No such file or directory)' (the log file of the image); not repaired by copying | no | corpus-results-v3.md, nginx-unprivileged-* rows |
| nofeatures | Liberty "installed the following features: []." | no | corpus-results-v3.md, openliberty-kernel-ubi17 and wlp-ga-kernel-ubi21 |
| kernelassert | a line "assertion EXPR failed at FILE:LINE" of the kernel | no | corpus-results-v3.md, influxdb3-core |

The wording msg="open /path: no such file or directory" (logrus, quay-web) is read by configmissing too.

The last line when no failure is known says what the console held: "console empty" (only white space), "console has only the network lines of the guest" (the "assigned" lines and nothing from the program) or "console has output but no known pattern: no known failure found in the console". The rules above come from the consoles of the runs 48811542412, 48811556533, 48811572399 and 48811587334 of corpus.yml (fixtures in internal/diagnose/testdata, each copied as it is; the cassandra one is cut to six lines). Silent rows with no pattern added because the console has no cause: devfile-springboot (the application started on 8081, the probe asked 8080; diagnose does not know the probe port), mosquitto-alpine, nifi-dockerhub, ghost and haproxy-alpine (only the network lines), pinot (the guest line "open /tmp/pinot.log: no such file or directory", which configmissing does not read on purpose), redis-noble and couchdb-335 (empty console).

The wordings come from real consoles of CI runs; the fixtures of the tests (internal/diagnose/testdata) are copies, trimmed to at most 40 lines. The line "OSError: [Errno 38] Function not implemented" of noprocess now has a real console too: noprocess_httpbin.txt, gunicorn with the gevent worker (httpbin, run 46183985211). For that console the advice of noprocess adds what the console shows of gunicorn (the banner and the worker class) and that the report prints a --command only for the worker classes of uvicorn.

The kinds gofork, configmissing, envinvalid and the lines about the mac of noboot come from the rows of run 46183985211 (syncthing, shlink, glance, reactive-resume, and gitea with kanboard and gogs, whose console is empty and whose ops output has only the lines named in the noboot row; for these three the console file has nothing in it, so the ops output is the file to give). The fixtures are copies of those files.

What a kind does not claim:
- noprocess: the advice lists what the tool knows (the --command of convert, the single-process commands for django, uvicorn, gunicorn and apache2, the table of JVM launchers, the single_process table for nginx); SonarQube has none, and its limit is open.
- kernelcrash: the cause of the fault is not known; that the program was a shell script is a hypothesis to check in the report, not something the console shows.
- signal11 and dotnetmemory: the causes are not known; the advice is a thing to try, not a measured fix.
- gofork: it names the program that the Go program tried to start; it does not know the single-process setting of any Go program: for syncthing STNORESTART=1 and --no-restart were tried and did not work (0 of 3 each), and for the RoadRunner of shlink none was tried.
- configmissing: that the file is a bind mount or a volume is a likely cause, said as such; the console only shows that the path was not found. Only the Go wording is read: the Python, Node and PHP wordings of the same failure are not in the catalog. A line that begins with "open /path:" and has no text before it is not read, because a console that works has such lines (the log file of the guest, in 12 of the 33 consoles of the run).
- Not in the catalog: the line "[mutex.cc : 956] RAW: pthread_getschedparam failed: 1". It is in the console of reactive-resume (45 times), where the program stopped for another reason (envinvalid), but also in the consoles of dashy, directus, homepage, http-echo and verdaccio of the same run; docs/top30.md has http-echo answering 200 (run 45432518617) and the console of run 46183985211 has its "Listening on ports 8080". A line that is printed by programs that work is not a failure, so a rule on it would be a false alarm; its cause is not known.
- envinvalid: the wording is the one of the t3 env library of Node (a list of path: [ 'NAME' ]); other programs that check their environment say it otherwise and are not read. The tool does not give values for the variables.
- Not in the catalog: the single line "schema-engine-cli HASH" of linkwarden (the Prisma engine started and stopped). The line has no error in it, and the cause (DATABASE_URL, Prisma error P1012) was seen only in the output of docker run of the image, not in this console, so a rule on that line would be a guess.
- hostname: the Netty form ("Failed to resolve 'HOST'"), the libpq form ('could not translate host name "HOST" to address') and the .NET form ("Temporary failure in name resolution (HOST:PORT)") are wording from the source and the documentation of the libraries, not from a CI console; the tests say so. The real consoles on disk have only "UnknownHostException: NAME" and "NAME: Temporary failure in name resolution". The real .NET lookup failure on disk (System.Net.Sockets.SocketException (00000001, 11): Resource temporarily unavailable, console of aspnet-dll-a) carries no name, and is therefore not covered by the rule. When the console shows a marker that the program is up (Jenkins is fully up and running, CWWKF0011I, "is ready to run a smarter planet", Now listening on), a failed lookup is reported only for a peer: a name of one label (db, postgres) or ending in .service (without regard to case). A peer reached by a dotted name that does not end in .service (a network alias such as db.internal, or a compose service whose name has a dot) is taken for a name of the outside and is dropped when the console is up; without a marker it is reported.
- noboot: only a file with no line other than the lines of ops is reported. The rule cannot know what the guest printed: a file that holds only ops lines (the up.log of ops) gives noboot even when the console of the instance is not empty, so give the console (ops instance logs) when there is one. When the file has a line of the guest, the other kinds read it.

## Worked example: payara

The console of the row payara-a (image payara/server-full, whose JAVA_HOME /usr/lib/jvm/zulu21 is a link; the package kept it as a real directory) is one line:

    : error while loading shared libraries: libjli.so: cannot open shared object file: No such file or directory

Without --repair:

    $ dock2nano diagnose --console console.txt
    finding 1: sharedlib
      evidence (line 1): : error while loading shared libraries: libjli.so: cannot open shared object file: No such file or directory
      path: libjli.so
      meaning: the program started and the dynamic loader of the guest did not find the shared library libjli.so in the package.
      advice: Give --package and --image with --repair to copy the library from the image to the same path in the package, then run ops again. The directory of the library may be a link (JAVA_HOME as /usr/lib/jvm/zulu21 -> zulu21-ca-amd64): the program then reads its libraries beside the real directory, and a copy under the name of the link is not found. See docs/limits.md, section "A directory that is a link"; a package made by a tool that carries the link is the real fix.
      repair: not tried (give --repair with --package and --image)

    1 finding, 0 repaired, 1 remaining

The exit status is 1. With the package and the image:

    $ dock2nano diagnose --console console.txt --package out/payara --image payara/server-full --repair

the block ends with a line of the form "repair: copied PATH" for each match of libjli.so that find printed, and the last lines are of the form "1 finding, 1 repaired (sharedlib libjli.so), 0 remaining" and "dock2nano did not run ops: run ops again to see whether the repair is enough." The exit status is 0. The output of this second command is shown by its format only: it was not run against the payara image for this text, and the path that find prints for that image (it should be under /usr/lib/jvm/zulu21-ca-amd64) was not measured here. The tests run the same code with a fake docker.

For this image the better fix is the one of the conversion itself, which now asks for the directories above each carried path and keeps a link as a link (limits.md, "A directory that is a link"); diagnose is for a package that was made before that, or by hand.

## Real example: diagnose --repair on Halo (run 46179406104)

Run 46179406104 (workflow top30, branch check/diag-halo, head e559734, jobs halo-r1 and halo-r2; the log prints "ROW dock2nano commit: e559734866ec..." and the same ops 2177c54). The row is halo-dev/halo d29609ae, Dockerfile in the root, port 8090, after gradlew bootJar. The instance started, the probe got no answer (000 in every try), and the workflow ran diagnose on the console. The lines below are copied from the job log of halo-r1 (job 141085332969); the job log of halo-r2 (job 141085332735) has the same text, with its own package path and address. The workflow cuts each line at 260 characters (cut -c1-260), so the advice line ends in the middle of its sentence: the advice of the code continues "to copy it from the image, then run ops again; or make the observation reach that code path."

    ROW diagnose (without repair) of the console:
    finding 1: jdklib
      evidence (line 460): java.lang.UnsatisfiedLinkError: no extnet in system library path: /opt/java/openjdk/lib
      path: /opt/java/openjdk/lib/libextnet.so
      meaning: the JVM loads the library /opt/java/openjdk/lib/libextnet.so by its name and the package does not have it.
      advice: The library is loaded only by a code path that the observation did not run (docs/limits.md, section "A page of the JDK library that is loaded late (halo)": libextnet.so is not in the trace of the observation). Give --package and --image with --repair
      repair: not tried (give --repair with --package and --image)

    1 finding, 0 repaired, 1 remaining
    ROW diagnose --repair, package /home/runner/.ops/local_packages/amd64/halo-r1_halo-r1, image top30-halo-r1:
    finding 1: jdklib
      evidence (line 460): java.lang.UnsatisfiedLinkError: no extnet in system library path: /opt/java/openjdk/lib
      path: /opt/java/openjdk/lib/libextnet.so
      meaning: the JVM loads the library /opt/java/openjdk/lib/libextnet.so by its name and the package does not have it.
      advice: The library is loaded only by a code path that the observation did not run (docs/limits.md, section "A page of the JDK library that is loaded late (halo)": libextnet.so is not in the trace of the observation). Give --package and --image with --repair
      repair: copied /opt/java/openjdk/lib/libextnet.so

    1 finding, 1 repaired (jdklib /opt/java/openjdk/lib/libextnet.so), 0 remaining
    dock2nano did not run ops: run ops again to see whether the repair is enough.

What followed in the same job: the workflow ran ops compose down and ops compose up again ("ROW repair compose_up=ok"). After ops was run again, the console of both rows has "NettyWebServer : Netty started on port 8090 (http)" and GET / answered 404 in all 60 tries (the line "ROW after repair" has 60 codes, all 404, in halo-r1 at address 192.168.33.177 and in halo-r2 at 192.168.33.34). The result line of each job still reads probe=no-answer, because it records the probe before the repair. After the repair the server started and answered (one run per row, so this is not shown to hold in general); 404 is not a green by the strict probe of the workflow, and what GET / should answer for Halo was not measured. One row each, two jobs of one run.

## Where diagnose runs in the CI step, and which file to give it

The step of the workflow (top30.yml, rows with the field diag) runs diagnose only after an instance that was started (ops compose up ended with success), has an address, and did not answer the probe. It does not run diagnose for a row where ops compose up fails in all its tries with "ip timeout": the step ends there, so no diagnose output exists for those rows in run 46183985211 (docs/top30.md), where only wallos has diagnose lines. For a row with ip timeout, save the console of the instance after the ip timeout too ("ops instance logs NAME > console.txt") and give THAT file to diagnose: in run 46183985211 the console of 7 of the 10 ip timeout rows was not empty (httpbin, syncthing, shlink, glance, reactive-resume, btcpay, linkwarden; the workflow keeps it as console-attempt-N.txt), and the other rules read it. The up.log of ops (the output of "ops compose up"; one per try as up-attempt-N.log) holds only lines of ops, never what the guest printed, so diagnose answers noboot for it whatever the guest did. Use the up.log only when the console is empty (gitea, kanboard and gogs).

## What it does not do

- It never runs ops, qemu or the program, and never starts the image (the one container it starts is a find, only for a library name).
- It does not know whether a repair is enough: a file copied may be followed by the next missing file. Run ops again and diagnose again.
- It does not read the package to judge the advice (for example whether etc/hostname is there): the advice says what to check.
- It does not recognise a failure that is not in the catalog; "no known failure found" says that the console shows none of the above, not that the program works.
- It does not change the report or the compose.yaml of the conversion.
