//go:build docker

package press_test

import (
	"os"
	"os/exec"
	"testing"
)

// The steps of a README run as written: one test, a cleanup closure with comments inside, a temporary directory.
func TestReadmeStepsInDocker(t *testing.T) {
	image := os.Getenv("PRESS_IMAGE")
	if image == "" {
		image = "press:dev"
	}
	dir := t.TempDir()
	// the check runs before the service starts
	if b, err := exec.Command("docker", "run", "--rm", "-v", dir+":/data", image, "check").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	t.Cleanup(func() {
		// the container owns the files: it removes them so the temporary directory can go } {
		exec.Command("docker", "run", "--rm", "-v", dir+":/data", image, "rm", "-rf", "/data/out").Run()
	})
	if b, err := exec.Command("docker", "run", "--rm", "-v", dir+":/data", image, "verify").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
}
