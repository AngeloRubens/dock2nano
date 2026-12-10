package docker

import "testing"

// The repository of the image is taken out of stderr before it is read: a short repository name
// is also taken out of the words of a transient answer.
func TestReview3ShortRepositoryDoesNotHideA429(t *testing.T) {
	err := &ExitError{Bin: "docker", Args: []string{"manifest", "inspect", "a:1"}, Code: 1, Stderr: "toomanyrequests: You have reached your pull rate limit"}
	if !transientLookup(err, "", "a:1") {
		t.Errorf("a 429 answer for image a:1 is not taken as transient")
	}
}
