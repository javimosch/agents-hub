package hub

// A job is stopped from a different process than the one running it, so that
// process has to be identified before it is signalled. The pid in the job's
// record cannot do it: records are shared between machines, and pids are
// reused. The supervisor instead holds an fcntl lock on a file on its own
// machine for as long as it lives, and the kernel says which pid holds it.
//
// fcntl rather than flock: F_GETLK names the holder without taking any lock,
// so there is no pid read from a file that may be stale, and asking cannot make
// a supervisor's own lock fail. Children do not inherit the lock.
//
// The catch: closing ANY descriptor of a file drops this process's lock on it.
// A supervisor must never open its own lock file a second time.

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// stopTimeout is how long a stop waits for the supervisor to exit.
var stopTimeout = 5 * time.Second

// JobUnverifiedError means no process could be shown to be the job's
// supervisor, so nothing was signalled and nothing was changed.
type JobUnverifiedError struct{ ID, Reason string }

func (e *JobUnverifiedError) Error() string {
	return fmt.Sprintf("job %s: %s; nothing was signalled", e.ID, e.Reason)
}

// JobStillRunningError means the supervisor was signalled and has not exited.
type JobStillRunningError struct {
	ID  string
	PID int
}

func (e *JobStillRunningError) Error() string {
	return fmt.Sprintf("job %s: supervisor %d was signalled and is still running, "+
		"so its command has probably ignored SIGTERM", e.ID, e.PID)
}

func jobLockPath(id string) string { return filepath.Join(JobsDir(), id+".lock") }

// held keeps every lock file open: a garbage-collected file is a closed one.
var held []*os.File

func wholeFile() *syscall.Flock_t {
	return &syscall.Flock_t{Type: syscall.F_WRLCK, Whence: io.SeekStart}
}

// HoldJob marks this process as the job's supervisor until it exits.
func HoldJob(id string) error {
	if err := os.MkdirAll(JobsDir(), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(jobLockPath(id), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	if err := syscall.FcntlFlock(f.Fd(), syscall.F_SETLK, wholeFile()); err != nil {
		// Closing is safe here: a process that was refused holds no lock.
		f.Close()
		return fmt.Errorf("job %s already has a supervisor: %w", id, err)
	}
	held = append(held, f)
	host, _ := os.Hostname()
	// Written once the lock is ours: content means "locked here at least once".
	if err := f.Truncate(0); err != nil {
		return err
	}
	_, err = f.WriteAt([]byte(processScope()+"\n"+host+"\n"), 0)
	return err
}

// awaitSupervisor returns once the job's lock has been taken, the supervisor
// has exited, or stopTimeout has passed.
func awaitSupervisor(id string, exited <-chan struct{}) {
	for deadline := time.Now().Add(stopTimeout); time.Now().Before(deadline); {
		// Content, not the lock: a short job may have come and gone.
		if st, err := os.Stat(jobLockPath(id)); err == nil && st.Size() > 0 {
			return
		}
		select {
		case <-exited:
			return
		case <-time.After(10 * time.Millisecond):
		}
	}
}

type supervisorState int

const (
	supervisorUnknown supervisorState = iota
	supervisorRunning
	supervisorGone
)

// supervisorOf asks this machine about a job's supervisor. pid is set only for
// supervisorRunning, and why only for supervisorUnknown.
func supervisorOf(id string) (state supervisorState, pid int, why string) {
	f, err := os.Open(jobLockPath(id))
	if os.IsNotExist(err) {
		return supervisorUnknown, 0, "this machine has no lock for it (it ran on another " +
			"machine or profile, or was started by an older ahub)"
	}
	if err != nil {
		return supervisorUnknown, 0, err.Error()
	}
	defer f.Close()
	lock := wholeFile()
	if err := syscall.FcntlFlock(f.Fd(), syscall.F_GETLK, lock); err != nil {
		return supervisorUnknown, 0, "cannot query its lock: " + err.Error()
	}
	content, err := io.ReadAll(f)
	if err != nil {
		return supervisorUnknown, 0, err.Error()
	}
	scope, rest, _ := strings.Cut(string(content), "\n")
	host, _, _ := strings.Cut(rest, "\n")
	if lock.Type == syscall.F_UNLCK {
		// The host, not the scope: a reboot changes the scope, and a job that
		// was running before one is certainly gone.
		if here, _ := os.Hostname(); host == "" || host != here {
			return supervisorUnknown, 0, "its lock file was not written by this host"
		}
		return supervisorGone, 0, ""
	}
	// A pid means something only in the scope it was taken in. 0 and 1 are
	// never a supervisor, and signalling them or below reaches far more.
	if scope != processScope() || lock.Pid <= 1 {
		return supervisorUnknown, 0, "its lock is held from another machine or pid namespace"
	}
	return supervisorRunning, int(lock.Pid), ""
}

// StopJob stops a job this machine is running, and returns once its supervisor
// has exited. It never signals a pid taken from the record.
func (h *Hub) StopJob(j Job) error {
	if j.Done() {
		return nil
	}
	state, pid, why := supervisorOf(j.ID)
	switch state {
	case supervisorUnknown:
		return &JobUnverifiedError{ID: j.ID, Reason: why}
	case supervisorGone:
		return h.settleJob(j.ID, map[string]any{
			"status": JobFailed, "error": "the supervisor is gone and recorded no result",
		})
	}
	// Only the supervisor: it passes the signal to the command's process group
	// and stays until the command has exited.
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil && err != syscall.ESRCH {
		return fmt.Errorf("signal job %s: %w", j.ID, err)
	}
	for deadline := time.Now().Add(stopTimeout); ; time.Sleep(50 * time.Millisecond) {
		if state, _, _ := supervisorOf(j.ID); state == supervisorGone {
			return h.settleJob(j.ID, map[string]any{"status": JobStopped})
		}
		if time.Now().After(deadline) {
			return &JobStillRunningError{ID: j.ID, PID: pid}
		}
	}
}

// settleJob finishes a record that the supervisor has not finished itself.
func (h *Hub) settleJob(id string, fields map[string]any) error {
	j, err := h.GetJob(id)
	if err != nil || j.Done() {
		return err
	}
	fields["finished_at"] = now()
	return h.UpdateJob(id, fields)
}
