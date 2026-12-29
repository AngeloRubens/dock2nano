#!/usr/bin/env python3
# The Java rows of the measurement: two matrices (Dockerfile rows, compose rows).
import json, os, re
from importlib.machinery import SourceFileLoader

cr = SourceFileLoader("corpus_rows", "scripts/corpus-rows.py").load_module()
ROWS = {r["name"]: r for r in cr.read_rows("testdata/official/rows.tsv")}

# Java Dockerfile rows of rows.tsv
DOCKERFILE = """
openliberty-ubuntu17 openliberty-kernel-ubi17 openliberty-ubi21 wlp-ga-ubuntu17 wlp-ga-kernel-ubi21 daytrader7
liberty-guide-getting-started liberty-guide-containerize-system liberty-guide-containerize-inventory
liberty-sample-getting-started liberty-sample-keycloak liberty-nosql-game
wildfly-jboss wildfly-s2i-docker-build keycloak-quarkus jboss-business-central devfile-springboot quarkus-tutorial-app
jetty-temurin-12.1-jdk21 glassfish-embedded glassfish-embedded-7
helidon-se-quickstart helidon-mp-quickstart helidon-inject-quickstart helidon-standalone-se helidon-standalone-mp
helidon-translator-backend helidon-petclinic
tomcat-9-jre8 tomcat-10-jdk17 activemq kafka-official-jvm rocketmq-ubuntu rocketmq-alpine dubbo-quickstart solr-9 solr-10
cassandra-5 flink-java17 shardingsphere-proxy skywalking-oap pulsar-docker karaf-docker camel-resume-cassandra druid
nifi-dockerhub pinot shenyu-bootstrap ofbiz
payara-micro payara-server-full payara-k8s-backend payara-fishmaps
spring-guide-docker spring-guide-docker-kotlin spring-guide-kubernetes spring-petclinic-micro-config spring-configserver
spring-cloud-customers
quarkus-getting-started quarkus-rest-json quarkus-openapi quarkus-reactive-routes quarkus-hibernate-orm quarkus-grpc
quarkus-todo-demo quarkus-insurance quarkus-sh-rest-heroes quarkus-sh-rest-villains quarkus-sh-rest-fights quarkus-sh-ui
quarkus-sh-narration quarkus-sh-locations
""".split()

# compose-only rows of rows.tsv that belong to a Java project
COMPOSE_ONLY = """
wildfly-quickstart-mail wildfly-quickstart-micrometer ditto-compose payara-petclinic-compose glassfish-petclinic-compose
tomee-petclinic-compose liberty-petclinic-compose wildfly-petclinic-compose tomee-compose spring-petclinic-rest-compose
spring-brewery-compose camelbee-compose
""".split()

# compose files attached to Java Dockerfile rows (never run by corpus-compose.yml)
ATTACHED = """
liberty-nosql-game activemq camel-resume-cassandra druid karaf-docker ofbiz pinot skywalking-oap
spring-petclinic-micro-config spring-configserver payara-fishmaps
""".split()

GRADLE = ("JAVA_HOME=$JAVA_HOME_21_X64 PATH=$JAVA_HOME_21_X64/bin:$PATH "
          "./gradlew bootJar -x test --no-daemon -q")
AMQ = "apache-activemq-6.4.0-bin.tar.gz"


def slug(n):
    return re.sub(r"[^a-z0-9-]", "-", n.lower())


def drow(name, repo, sha, dockerfile, context, port, probe="http", pre="", bargs="", ccmd="", path="/", wait="300"):
    return dict(name=name, slug=slug(name), repo=repo, sha=sha, dockerfile=dockerfile, context=context, port=port,
                probe=probe, pre=pre, bargs=bargs, ccmd=ccmd, path=path, wait=wait)


# the rows of the earlier Java survey (docs/top30.md) that are not in rows.tsv in the same form
def survey():
    ol = ("OpenLiberty/ci.docker", "359269412a55bc43579d3088617851447ac85ace",
          "releases/latest/full/Dockerfile.ubuntu.openjdk17", "releases/latest/full", "9080")
    tc = ("docker-library/tomcat", "66f36aac84471fdf6bcbb42628b895c8d7e82704",
          "11.0/jdk21/temurin-noble/Dockerfile", "11.0/jdk21/temurin-noble", "8080")
    wf = ("jboss-dockerfiles/wildfly", "2c70dcb01c8d1fc1db4448480fd5b9d2e8c75548", "Dockerfile", ".", "8080")
    sg = ("spring-guides/gs-spring-boot-docker", "f6e96e447d8e1e36086ffb8cb3564c19e26674a4",
          "complete/Dockerfile", "complete", "8080")
    qg = ("quarkusio/quarkus-quickstarts", "b3e90af5f60b94a1acb14736be97e34127f079ec",
          "getting-started/src/main/docker/Dockerfile.jvm", "getting-started", "8080")
    halo = ("halo-dev/halo", "d29609ae2846c3c9c98990f4902e65bea6c63f75", "Dockerfile", ".", "8090")
    kc = ("keycloak/keycloak", "317dc60618ab8077e0a07278a4023c0bb06cc398",
          "quarkus/container/Dockerfile", "quarkus/container", "8080")
    jk = ("jenkinsci/docker", "155bf2878d9880c32fe9534269811d306186ec09", "debian/Dockerfile", ".", "8080")
    sq = ("SonarSource/docker-sonarqube", "d6830792f2f6837132c4e67a7dc249c9aba6dabe",
          "community-build/Dockerfile", "community-build", "9000")
    he = ("helidon-io/helidon-examples", "1ea90c465d86828922ae0ad04a06bbf8b43ef5d6",
          "examples/quickstarts/helidon-quickstart-se/Dockerfile", "examples/quickstarts/helidon-quickstart-se", "8080")
    kt = ("spring-petclinic/spring-petclinic-kotlin", "9823b3aa97988854668e608750db88502775caa7",
          "Dockerfile", ".", "8080")
    te = ("tomitribe/docker-tomee", "c24ab039cbbc9a4ed02e91b7b634c4ae1d7db9fd",
          "TomEE-11.0/jre21/Temurin/ubuntu/webprofile/Dockerfile",
          "TomEE-11.0/jre21/Temurin/ubuntu/webprofile", "8080")
    am = ("apache/activemq", "2dae41f0fceb051c684e0b2365410cbf7924d1cf",
          "assembly/src/docker/Dockerfile", "assembly/src/docker", "8161")
    return [
        drow("s-openliberty-latest", *ol),
        drow("s-tomcat-11", *tc),
        drow("s-wildfly-2c70", *wf),
        drow("s-spring-guide-mvnw", *sg, pre="./mvnw -q -B -DskipTests package && mkdir -p target/dependency && "
                                           "(cd target/dependency && jar -xf ../*.jar)"),
        drow("s-quarkus-gs", *qg),
        drow("s-quarkus-gs-mvn", *qg, pre="mvn -q -B -DskipTests package", path="/hello"),
        drow("s-halo", *halo),
        drow("s-halo-gradle", *halo, pre=GRADLE),
        drow("s-keycloak", *kc),
        drow("s-keycloak-2682-startdev", *kc, bargs="KEYCLOAK_VERSION=26.8.2", ccmd="start-dev"),
        drow("s-jenkins-root", *jk),
        drow("s-jenkins-java21", *jk, bargs="JAVA_RELEASE=21"),
        drow("s-sonarqube", *sq),
        drow("s-helidon-se-greet", *he, path="/greet"),
        drow("s-petclinic-kotlin", *kt),
        drow("s-tomee-11", *te),
        drow("s-payara-written", "local", "ci-rows/payara", "Dockerfile", ".", "8080"),
        drow("s-glassfish-written", "local", "ci-rows/glassfish", "Dockerfile", ".", "8080"),
        drow("s-activemq-archive", *am, bargs="activemq_dist=" + AMQ,
             pre="curl -fsSL -o %s https://archive.apache.org/dist/activemq/6.4.0/%s" % (AMQ, AMQ)),
    ]


def dockerfile_rows():
    out = []
    for n in DOCKERFILE:
        r = ROWS[n]
        out.append(drow(n, r["repo"], r["sha"], r["dockerfile"], r["context"], r["port"], r["probe"]))
    return out + survey()


def crow(name, repo, sha, compose, port, probe="http", path="/", wait="300"):
    return dict(name=name, slug=slug(name), repo=repo, sha=sha, compose=compose, port=port, probe=probe,
                path=path, wait=wait)


def compose_rows():
    out = []
    for n in COMPOSE_ONLY:
        r = ROWS[n]
        assert r["dockerfile"] == "-", n
        out.append(crow(n, r["repo"], r["sha"], r["compose"], r["port"], r["probe"]))
    for n in ATTACHED:
        r = ROWS[n]
        assert r["compose"] != "-", n
        out.append(crow("c-" + n, r["repo"], r["sha"], r["compose"], r["port"], r["probe"]))
    out.append(crow("c-petclinic-glassfish-example", "local", "examples/petclinic-glassfish",
                    "docker-compose.yml", "8080", path="/home.jsf", wait="600"))
    return out


if __name__ == "__main__":
    rx = re.compile(os.environ.get("ROWS") or ".")
    with open(os.environ.get("GITHUB_OUTPUT") or "/dev/stdout", "a") as f:
        for key, rows in (("d", dockerfile_rows()), ("c", compose_rows())):
            rows = [r for r in rows if rx.search(r["name"])]
            print("rows selected (%s):" % key, len(rows), [r["name"] for r in rows])
            assert len(set(r["slug"] for r in rows)) == len(rows)
            f.write("%s=%s\n" % (key, json.dumps({"include": rows})))
            f.write("%s_count=%d\n" % (key, len(rows)))
