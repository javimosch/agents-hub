package hub

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestHelperJobHolder is not a test: it is the supervisor of a job, as a second
// process, because a process cannot see its own fcntl lock.
func TestHelperJobHolder(t *testing.T) {
	id := os.Getenv("AHUB_TEST_HOLD")
	if id == "" {
		return
	}
	if os.Getenv("AHUB_TEST_IGNORE_TERM") != "" {
		signal.Ignore(syscall.SIGTERM)
	}
	if err := HoldJob(id); err != nil {
		fmt.Println("refused:", err)
		return
	}
	fmt.Println("held")
	time.Sleep(60 * time.Second)
}

// holder starts a process holding job id here, and returns once it does.
func holder(t *testing.T, id string, ignoreTerm bool) (cmd *exec.Cmd, died <-chan struct{}) {
	t.Helper()
	cmd = exec.Command(os.Args[0], "-test.run=^TestHelperJobHolder$")
	cmd.Env = append(os.Environ(), "AHUB_TEST_HOLD="+id)
	if ignoreTerm {
		cmd.Env = append(cmd.Env, "AHUB_TEST_IGNORE_TERM=1")
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	line, _ := bufio.NewReader(stdout).ReadString('\n')
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	t.Cleanup(func() { _ = cmd.Process.Kill(); <-done })
	if strings.TrimSpace(line) != "held" {
		t.Fatalf("holder said %q, want held", line)
	}
	return cmd, done
}

func jobHub(t *testing.T) *Hub {
	t.Helper()
	t.Setenv("AHUB_CONFIG", t.TempDir()+"/config.json")
	h, _ := newTestHub(t)
	return h
}

func stopWithin(t *testing.T, d time.Duration) {
	t.Helper()
	old := stopTimeout
	stopTimeout = d
	t.Cleanup(func() { stopTimeout = old })
}

func TestStopSignalsTheLockHolderNotTheRecordedPID(t *testing.T) {
	h := jobHub(t)
	other, otherDied := bystander(t)
	j := recordedJob(t, h, other) // the record's pid is wrong
	_, supervisorDied := holder(t, j.ID, false)

	if err := h.StopJob(j); err != nil {
		t.Fatalf("stop: %v", err)
	}

	if survived(supervisorDied) {
		t.Error("the process holding the job's lock was not stopped")
	}
	if !survived(otherDied) {
		t.Error("the recorded pid was signalled")
	}
	if got := statusOf(t, h, j.ID); got != JobStopped {
		t.Errorf("status = %q, want %q", got, JobStopped)
	}
}

func TestStopDoesNotClaimSuccessWhileTheSupervisorStillRuns(t *testing.T) {
	h := jobHub(t)
	stopWithin(t, 300*time.Millisecond)
	j := recordedJob(t, h, 0)
	holder(t, j.ID, true)

	err := h.StopJob(j)

	var alive *JobStillRunningError
	if !errors.As(err, &alive) {
		t.Errorf("err = %v, want JobStillRunningError", err)
	}
	if got := statusOf(t, h, j.ID); got != JobRunning {
		t.Errorf("status = %q, want %q", got, JobRunning)
	}
}

func TestStopRecordsAFailureWhenTheSupervisorHereIsAlreadyGone(t *testing.T) {
	h := jobHub(t)
	other, otherDied := bystander(t)
	j := recordedJob(t, h, other) // as if the pid had been reused
	cmd, died := holder(t, j.ID, false)
	_ = cmd.Process.Kill()
	<-died

	if err := h.StopJob(j); err != nil {
		t.Fatalf("stop: %v", err)
	}

	if !survived(otherDied) {
		t.Error("the process that reused the pid was signalled")
	}
	if got := statusOf(t, h, j.ID); got != JobFailed {
		t.Errorf("status = %q, want %q: it never reported a result", got, JobFailed)
	}
}

func TestStopRefusesALockHeldFromAnotherProcessScope(t *testing.T) {
	h := jobHub(t)
	j := recordedJob(t, h, 0)
	_, died := holder(t, j.ID, false)
	// As on a shared filesystem: held, but by a pid that means nothing here.
	host, _ := os.Hostname()
	if err := os.WriteFile(jobLockPath(j.ID), []byte("elsewhere\n"+host+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	err := h.StopJob(j)

	var unverified *JobUnverifiedError
	if !errors.As(err, &unverified) {
		t.Errorf("err = %v, want JobUnverifiedError", err)
	}
	if !survived(died) {
		t.Error("a holder in another scope was signalled")
	}
}

func TestOnlyOneProcessCanHoldAJob(t *testing.T) {
	jobHub(t)
	holder(t, "one", false)

	if err := HoldJob("one"); err == nil {
		t.Error("a second supervisor took the same job")
	}
}

func TestReapOnlyFailsJobsWhoseSupervisorWasHereAndIsGone(t *testing.T) {
	dead := deadPID(t)
	cases := []struct {
		name  string
		setup func(t *testing.T, id string)
		want  string
	}{
		{"never ran on this machine", func(*testing.T, string) {}, JobRunning},
		{"supervisor still holds it", func(t *testing.T, id string) { holder(t, id, false) }, JobRunning},
		{"supervisor here is gone", func(t *testing.T, id string) {
			cmd, died := holder(t, id, false)
			_ = cmd.Process.Kill()
			<-died
		}, JobFailed},
		{"lock left by another host", func(t *testing.T, id string) {
			if err := os.MkdirAll(JobsDir(), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(jobLockPath(id), []byte("x\nnot-this-host\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, JobRunning},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := jobHub(t)
			j := recordedJob(t, h, dead)
			c.setup(t, j.ID)

			if _, err := h.ReapJobs(time.Minute); err != nil {
				t.Fatal(err)
			}

			if got := statusOf(t, h, j.ID); got != c.want {
				t.Errorf("status = %q, want %q", got, c.want)
			}
		})
	}
}
