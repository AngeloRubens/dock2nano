Jakarta EE PetClinic on GlassFish 7.0.5 with MySQL 8.4, started by docker compose.

Source: https://github.com/Jakarta-EE-Petclinic/petclinic-jakartaee
(license EPL-2.0), pinned at commit 242b5d79724ba4ce51168b713a814b47c3f6675b.

This is written the way a normal user would write it. It is not adapted to
nanos. The purpose is to see what the tool converts and what it reports.

Files
  docker-compose.yml     db (mysql:8.4, named volume, healthcheck) and
                         petclinic (build ./petclinic, port 8080, waits for db)
  petclinic/Dockerfile   stage 1 builds the WAR with mvn -B -q -Pglassfish
                         -DskipTests package (mvn, not ./mvnw: the maven image
                         sets MAVEN_CONFIG, which the wrapper reads as a build
                         phase); stage 2 is GlassFish on a JRE
  petclinic/start.sh     at container start: creates the JDBC pool and the
                         resource jdbc/petclinicDS from DB_HOST, DB_NAME,
                         DB_USER, DB_PASSWORD, deploys the WAR, runs GlassFish
                         in the foreground

Workflows
  .github/workflows/petclinic.yml     runs only convert, on manual dispatch or
                                      on a commit message containing
                                      [petclinic]. The report is the result,
                                      failures included.
  .github/workflows/petclinic-up.yml  converts, starts the result with
                                      "ops compose up" and reports how far it
                                      gets, on manual dispatch or on a commit
                                      message containing [petclinic-up]. It
                                      fails when home, owner, petType or
                                      veterinarian does not answer HTTP 200.

Verified (GitHub Actions, run of .github/workflows/petclinic-up.yml)
  - The example runs with plain docker compose (petclinic-docker.yml): home,
    owner, petType and veterinarian pages answer 200.
  - Converted by the tool and started with "ops compose up": the same four
    pages answer 200 on nanos, GlassFish reads the tables of MySQL, and no SQL
    or connection error is in the console. Startup takes about 7 minutes.
  - This needed three changes made by hand after the conversion, each one named
    by the report or by the console (they are in the "review the report" step
    of petclinic-up.yml):
      1. mysqld looks up the name of each client; the DNS of "ops compose"
         does not answer it and the connection of GlassFish fails ("Communications
         link failure"): --skip-name-resolve.
      2. In the JDBC pool of GlassFish (domain.xml in the sysroot of the
         petclinic package) the host db became db.service: on ops a service is
         reached as <pkg>.service, which the report notes.
      3. The JVM option -Xint (below).
    --user=root for mysqld is not one of them: the tool writes uid and gid
    into the manifest and the nightly nanos kernel reads them. It is needed
    only with a kernel that does not (input rootfix, default false).
  - Without -Xint (interpreter only) the application crashes or fails to
    deploy on nanos (SIGSEGV in compiled code or in libjvm, or "Application
    deployment failed"). The cause is not established. With the database up,
    5 of 5 runs with the default options crashed (4) or failed to start (1), and
    so did the runs with -XX:TieredStopAtLevel=1 and with -Xshare:off; 5 of 5
    runs with -Xint kept running. Fewer CPUs did not help. -Xint is added to
    the arguments of the petclinic package in the same step. It is slow.
    With ops 2177c549, 7 of 8 trials with -Xint answered 200, and all 7
    packages made from the restarted server answered 200. The other answered
    404 (first attempt of run 53188610505): a failure of the conversion, not
    of -Xint. The package was made from the first GlassFish start of start.sh,
    before deploy and restart. Why that start was chosen is not established
    (probably the restart did not happen within --seconds 120).
  - The schema is shipped as initdb/schema.sql, mounted in
    /docker-entrypoint-initdb.d. The application creates its tables when it is
    deployed (asadmin deploy in start.sh), and the package of the database is
    copied before that: what a dependent service writes into a dependency is
    not in the package of the dependency. The tool says so in the report of the
    dependency.

Not verified
  - The asadmin pool properties and the stop/start restart in start.sh were
    only exercised by the runs above.
  - Data: the pages show empty lists; the sample data of the project is not
    loaded.
