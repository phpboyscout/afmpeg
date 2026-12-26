package native

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/spf13/afero"
	"gitlab.com/phpboyscout/go/errors"
)

// sh runs script as the driver.
func sh(ctx context.Context, script string) (string, error) {
	res, err := New(WithNativeBinary("/bin/sh")).invoke(ctx, afero.NewMemMapFs(), "-c", script)

	return res.Stderr, err
}

func TestInvoke_deadlineIsAnErrorAndHoldsForChildren(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	start := time.Now()

	if _, err := sh(ctx, "sleep 30 & sleep 30"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want the deadline", err)
	}

	if took := time.Since(start); took > leftoverGrace {
		t.Errorf("returned after %v; the child was not killed", took)
	}
}

func TestInvoke_aLeftoverChildDoesNotHoldTheJob(t *testing.T) {
	t.Parallel()

	start := time.Now()

	if _, err := sh(context.Background(), "sleep 15 &"); err != nil {
		t.Errorf("the driver finished, so the job did: %v", err)
	}

	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("returned after %v", took)
	}
}

func TestInvoke_aFileLeftOpenDoesNotHoldTheJob(t *testing.T) {
	t.Parallel()

	b := New()
	b.spawn = fakeSpawn(func(sock string) (int, string) {
		w := dial(t, sock)
		w.version()
		w.open("f", modeWrite)

		return 0, ""
	})

	start := time.Now()

	if _, err := b.invoke(context.Background(), afero.NewMemMapFs(), "job"); err != nil {
		t.Errorf("the driver finished, so the job did: %v", err)
	}

	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("returned after %v", took)
	}
}

func TestInvoke_aKilledDriverSaysSo(t *testing.T) {
	t.Parallel()

	log, err := sh(context.Background(), "echo working >&2; kill -9 $$")
	if err != nil || !strings.Contains(log, "working") || !strings.Contains(log, "signal: killed") {
		t.Errorf("log %q, %v; want the driver's own and how it ended", log, err)
	}
}

// The child holds the output open, so the deadline passes after the driver has died
// and before the job returns.
func TestInvoke_aKilledDriverIsNotACancelledJob(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	log, err := sh(ctx, "sleep 4 & kill -9 $$")
	if err != nil || !strings.Contains(log, "signal: killed") {
		t.Errorf("log %q, %v; want how the driver ended and no error", log, err)
	}

	if ctx.Err() == nil {
		t.Error("the deadline had not passed, so this proves nothing")
	}
}

func TestServeConn_refusesABadSeek(t *testing.T) {
	t.Parallel()

	for whence, off := range []int64{-1, -1, -1, 0} { // there is no whence 3
		w, done := serveOver(afero.NewMemMapFs())
		w.version()
		w.open("f", modeWrite)
		w.put(append(binary.LittleEndian.AppendUint64([]byte{opSeek}, uint64(off)), byte(whence)))

		if _, err := io.Copy(io.Discard, w.c); err != nil {
			t.Fatal(err)
		}

		if err := <-done; err == nil {
			t.Errorf("seek %d, whence %d was accepted", off, whence)
		}
	}
}

type panicFs struct{ afero.Fs }

func (panicFs) Open(string) (afero.File, error) { panic("disk on fire") }

func TestInvoke_aPanickingFilesystemFailsTheJob(t *testing.T) {
	t.Parallel()

	b := New()
	b.spawn = fakeSpawn(func(sock string) (int, string) {
		w := dial(t, sock)
		w.version()
		w.put(append([]byte{opOpen, modeRead, 1, 0, 0, 0}, 'a'))
		_, _ = io.Copy(io.Discard, w.c)

		return 1, ""
	})

	_, err := b.invoke(context.Background(), panicFs{afero.NewMemMapFs()}, "job")
	if err == nil || !strings.Contains(err.Error(), "disk on fire") {
		t.Errorf("err = %v, want the panic", err)
	}
}

// brokeListener fails its first accept the way a process out of descriptors does.
type brokeListener struct {
	net.Listener

	failed atomic.Bool
}

func (l *brokeListener) Accept() (net.Conn, error) {
	if l.failed.CompareAndSwap(false, true) {
		return nil, os.NewSyscallError("accept4", syscall.EMFILE)
	}

	return l.Listener.Accept()
}

func TestServe_survivesAFailedAccept(t *testing.T) {
	t.Parallel()

	ln, err := net.Listen("unix", t.TempDir()+"/s")
	if err != nil {
		t.Fatal(err)
	}

	files := serve(&brokeListener{Listener: ln}, afero.NewMemMapFs(), 0)

	w := dial(t, ln.Addr().String())
	_ = w.c.SetDeadline(time.Now().Add(5 * time.Second))
	w.version()

	if st := w.open("f", modeWrite); st != statusOK {
		t.Errorf("open after a failed accept: status %d", st)
	}

	_ = w.c.Close()
	_ = ln.Close()

	if err := files.drain(time.Second); err != nil {
		t.Error(err)
	}
}
