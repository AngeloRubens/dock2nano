package trace

import "testing"

// The application JVM of SonarQube starts Elasticsearch as a child JVM first, and the web and
// compute engine JVMs only once Elasticsearch is up. An observation that ends while Elasticsearch
// is the only running child must keep the application JVM as the program: Elasticsearch alone is
// not the service.
func TestReviewAJVMWithOneJVMChildThatIsNotTheServerIsKept(t *testing.T) {
	trace := `9     execve("/opt/java/openjdk/bin/java", ["java", "-jar", "/opt/sonarqube/lib/sonar-application.jar"], 0x7ffd1 /* 5 vars */) = 0
9     clone(child_stack=NULL, flags=CLONE_VM|SIGCHLD) = 10
10    execve("/opt/java/openjdk/bin/java", ["/opt/java/openjdk/bin/java", "-Xms512m", "-cp", "/opt/sonarqube/elasticsearch/lib/*", "org.elasticsearch.bootstrap.Elasticsearch"], 0x7ffd1 /* 5 vars */) = 0
`
	got, found := FinalExec([]byte(trace))
	if !found || got.Pid != "9" {
		t.Errorf("FinalExec chose process %s (%v), want the application JVM, process 9", got.Pid, got.Argv)
	}
}
