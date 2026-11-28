package hub

import (
	"os/exec"
	"syscall"
	"testing"
	"time"
)

// bystander is a process that has nothing to do with any job. It leads a group
// of its own, so a test that wrongly signals it can reach nothing else.
func bystander(t *testing.T) (pid int, died <-chan struct{}) {
	t.Helper()
	cmd := exec.Command("sleep", "60")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	t.Cleanup(func() { _ = cmd.Process.Kill(); <-done })
	return cmd.Process.Pid, done
}

func survived(died <-chan struct{}) bool {
	select {
	case <-died:
		return false
	case <-time.After(300 * time.Millisecond):
		return true
	}
}

// recordedJob is a running job as bkn holds it, naming whatever pid it names.
func recordedJob(t *testing.T, h *Hub, pid int) Job {
	t.Helper()
	j, err := h.CreateJob(Job{Command: "seq"})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.UpdateJob(j.ID, map[string]any{"pid": pid, "started_at": "2020-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	got, err := h.GetJob(j.ID)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func statusOf(t *testing.T, h *Hub, id string) string {
	t.Helper()
	j, err := h.GetJob(id)
	if err != nil {
		t.Fatal(err)
	}
	return j.Status
}

func TestStopNeverSignalsAPIDItOnlyReadFromTheRecord(t *testing.T) {
	t.Setenv("AHUB_CONFIG", t.TempDir()+"/config.json")
	h, _ := newTestHub(t)
	pid, died := bystander(t)
	j := recordedJob(t, h, pid) // nothing on this machine ran this job

	err := h.StopJob(j)

	if !survived(died) {
		t.Error("an unrelated process was signalled because the record named its pid")
	}
	if err == nil {
		t.Error("stop reported success for a job it could not verify")
	}
	if got := statusOf(t, h, j.ID); got != JobRunning {
		t.Errorf("status = %q, want %q: nothing was stopped", got, JobRunning)
	}
}
