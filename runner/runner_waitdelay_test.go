package runner_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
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
		if child.Start() == nil {
			// The test kills the grandchild by this pid: left running,
			// it would hold the test binary open past the test (Windows
			// then cannot delete it).
			fmt.Println(child.Process.Pid)
		}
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
	stdout, _, _, _ := runner.ExecRunner{}.Run(ctx, self, "-test.run=^$")
	elapsed := time.Since(start)
	killGrandchild(t, stdout)
	if elapsed > 5*time.Second {
		t.Fatalf("Run returned after %s; want it within 5s of a 300ms deadline", elapsed)
	}
}

// killGrandchild kills the grandchild whose pid the parent printed first
// on stdout, and waits for it to exit.
func killGrandchild(t *testing.T, stdout string) {
	t.Helper()
	pid, err := strconv.Atoi(strings.TrimSpace(strings.SplitN(stdout, "\n", 2)[0]))
	if err != nil {
		t.Fatalf("no grandchild pid in the parent's stdout %q", stdout)
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return
	}
	_ = p.Kill()
	_, _ = p.Wait() // the grandchild is not ours on Unix: the error is expected there
}
