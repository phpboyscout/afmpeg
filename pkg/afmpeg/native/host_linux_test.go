package native

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"sync"
	"syscall"
	"testing"
	"time"
)

// A driver that is busy, and so not reading its socket, ends with its host. The
// host here is this test binary, run again.
func TestInvoke_theDriverEndsWithItsHost(t *testing.T) {
	const pipeEnv = "AFMPEG_TEST_HOST_PIPE"

	if pipe := os.Getenv(pipeEnv); pipe != "" {
		_, err := sh(context.Background(), "exec 9>'"+pipe+"'; echo $$ >&9; while :; do :; done")
		t.Fatalf("the driver ended by itself: %v", err)
	}

	// Short, because the host's socket goes in here too. The host is killed before it
	// can tidy up.
	dir, err := os.MkdirTemp("", "host") //nolint:usetesting // t.TempDir is too long for a socket
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = os.RemoveAll(dir) }()

	pipe := filepath.Join(dir, "p")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}

	host := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^"+t.Name()+"$") //nolint:gosec // G204: this test again
	host.Env = append(os.Environ(), pipeEnv+"="+pipe, "TMPDIR="+dir)

	if err := host.Start(); err != nil {
		t.Fatal(err)
	}

	held, err := os.Open(pipe) // returns once the driver is running
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = held.Close() }()

	var driver int
	if _, err := fmt.Fscanln(held, &driver); err != nil {
		t.Fatal(err)
	}

	_ = host.Process.Signal(os.Interrupt)
	_ = host.Wait()

	ended := make(chan struct{})

	go func() {
		defer close(ended)

		_, _ = io.Copy(io.Discard, held)
	}()

	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Error("the driver outlived its host")

		_ = syscall.Kill(driver, syscall.SIGKILL)
	}
}

// The kernel ends the driver with the thread that started it, and Go can end a
// thread while the program carries on.
func TestStartWithHost_outlivesOtherThreads(t *testing.T) {
	// Several, because Go never ends the program's first thread, and one driver may
	// have been started on it.
	drivers := make([]*exec.Cmd, 4)

	for i := range drivers {
		cmd := exec.CommandContext(t.Context(), "/bin/sleep", "1")
		ownGroup(cmd)

		release, err := startWithHost(cmd)
		if err != nil {
			t.Fatal(err)
		}

		defer release()

		drivers[i] = cmd
	}

	// Go reuses its idle threads before it makes more, so locking this many at once
	// takes every one that isn't held.
	var locked, ended sync.WaitGroup

	threads := 2 * pprof.Lookup("threadcreate").Count()
	locked.Add(threads)

	for range threads {
		ended.Go(func() {
			runtime.LockOSThread() // and never unlocked, which ends the thread
			locked.Done()
			locked.Wait()
		})
	}

	ended.Wait()

	for _, cmd := range drivers {
		if err := cmd.Wait(); err != nil {
			t.Errorf("the driver ended with %v", err)
		}
	}
}
