package proc

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// With commands running side by side, a signal to ahub must still reach every
// one of them and then end ahub.
func TestASignalReachesEveryCommandRunningInParallel(t *testing.T) {
	const env = "AHUB_TEST_PARALLEL_SIGNAL"
	if dir := os.Getenv(env); dir != "" {
		for i := range 3 {
			go func() {
				script := "echo $$ > " + dir + "/" + strconv.Itoa(i) + "; exec sleep 30"
				_, _ = Run(exec.CommandContext(context.Background(), "sh", "-c", script))
			}()
		}
		time.Sleep(20 * time.Second)
		os.Exit(0)
	}
	dir := t.TempDir()
	helper := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$")
	helper.Env = append(os.Environ(), env+"="+dir)
	helper.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := helper.Start(); err != nil {
		t.Fatal(err)
	}
	var pids []int
	for deadline := time.Now().Add(5 * time.Second); len(pids) < 3 && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		pids = pids[:0]
		for i := range 3 {
			b, _ := os.ReadFile(dir + "/" + strconv.Itoa(i))
			if pid, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && pid > 1 {
				pids = append(pids, pid)
			}
		}
	}
	if len(pids) != 3 {
		_ = helper.Process.Kill()
		t.Fatalf("only %d commands started", len(pids))
	}

	_ = helper.Process.Signal(syscall.SIGTERM)
	err := helper.Wait()

	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGTERM {
		t.Errorf("ahub ended with %v, want death by SIGTERM", err)
	}
	time.Sleep(200 * time.Millisecond)
	for _, pid := range pids {
		if syscall.Kill(pid, 0) == nil {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Errorf("command %d outlived the signal", pid)
		}
	}
}
