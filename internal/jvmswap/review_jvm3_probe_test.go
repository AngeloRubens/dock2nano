package jvmswap

import "testing"

// A system directory that holds JAVA_HOME (/usr/lib when JAVA_HOME is /usr/lib/jvm/java-17-openjdk, the JAVA_HOME
// of the openjdk images of Alpine, or the home found through the PATH) is never copied: naming it
// (-Djava.library.path=/usr/lib) must not stop the swap as "a directory of the application that holds the JVM".
func TestReviewJvm3SystemDirThatHoldsJavaHomeDoesNotBlock(t *testing.T) {
	_, skip := Candidates("/app", nil, []string{"java", "-jar", "/app/a.jar"}, []string{"JAVA_OPTS=-Djava.library.path=/usr/lib"}, "/usr/lib/jvm/java-17-openjdk")
	for _, s := range skip {
		if s.Blocks {
			t.Errorf("%s blocks the swap (%s), it is a system directory that is never copied", s.Path, s.Reason)
		}
	}
}
