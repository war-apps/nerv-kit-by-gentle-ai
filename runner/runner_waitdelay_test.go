package runner_test

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/war-apps/nerv-kit-by-gentle-ai/runner"
)

// helperEnv selects what the test binary does when it is re-run as a
// helper process: "parent" starts a "grandchild" that inherits its stdout,
// then waits; "grandchild" just sleeps, holding that stdout open. Each
// sleeps 10s: long enough to fail the 5s bound without WaitDelay, short
// enough that the orphaned grandchild goes away soon after the test.
const helperEnv = "NERV_KIT_RUNNER_HELPER"

func TestMain(m *testing.M) {
	switch os.Getenv(helperEnv) {
	case "parent":
		self, _ := os.Executable()
		child := exec.Command(self, "-test.run=^$")
		child.Env = append(os.Environ(), helperEnv+"=grandchild")
		child.Stdout = os.Stdout
		child.Stderr = os.Stderr
		_ = child.Start()
		time.Sleep(10 * time.Second)
		os.Exit(0)
	case "grandchild":
		time.Sleep(10 * time.Second)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// A command killed by its context returns soon after, even when a process
// it started still holds its output open (git's launcher on Windows).
func TestExecRunner_ReturnsSoonAfterCancelDespiteGrandchild(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(helperEnv, "parent")
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, _, _, _ = runner.ExecRunner{}.Run(ctx, self, "-test.run=^$")
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("Run returned after %s; want it within 5s of a 300ms deadline", elapsed)
	}
}
