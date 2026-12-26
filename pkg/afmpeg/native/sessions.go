package native

import (
	"net"
	"sync"
	"time"

	"github.com/spf13/afero"
	"gitlab.com/phpboyscout/go/errors"
)

const (
	// leftoverGrace is how long a driver that has exited may leave its output or a
	// file open, through a child it started, before the host closes them.
	leftoverGrace = 2 * time.Second

	// acceptRetry is the pause after a failed accept, such as when the process is
	// briefly out of file descriptors.
	acceptRetry = 20 * time.Millisecond
)

// sessions serves one job's connections, one per open file.
type sessions struct {
	fs    afero.Fs
	limit int

	done chan struct{} // closed when the listener has and every session has ended

	mu    sync.Mutex
	conns map[net.Conn]struct{}
	err   error // the first fault that belongs to the host and not to the job
}

// serve starts serving ln until it is closed.
func serve(ln net.Listener, fs afero.Fs, limit int) *sessions {
	s := &sessions{fs: fs, limit: limit, done: make(chan struct{}), conns: map[net.Conn]struct{}{}}

	go func() {
		defer close(s.done)

		var wg sync.WaitGroup
		defer wg.Wait()

		for {
			conn, err := ln.Accept()

			switch {
			case errors.Is(err, net.ErrClosed):
				return
			case err != nil:
				time.Sleep(acceptRetry)
			case !s.admit(conn):
				_ = conn.Close()
			default:
				wg.Go(func() { s.run(conn) })
			}
		}
	}()

	return s
}

func (s *sessions) admit(conn net.Conn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.limit > 0 && len(s.conns) >= s.limit {
		s.fail(errors.Newf(
			"native: the job opened more than %d files at once (raise it with WithSessionLimit)", s.limit))

		return false
	}

	s.conns[conn] = struct{}{}

	return true
}

// run serves one connection. A panic in the caller's filesystem fails the job.
func (s *sessions) run(conn net.Conn) {
	defer func() {
		r := recover()

		s.mu.Lock()
		defer s.mu.Unlock()

		delete(s.conns, conn)

		if r != nil {
			s.fail(errors.Newf("native: serving a file panicked: %v", r))
		}
	}()

	_ = serveConn(conn, s.fs) // the driver has been told, and reports it
}

// fail records the first fault. The caller holds s.mu.
func (s *sessions) fail(err error) {
	if s.err == nil {
		s.err = err
	}
}

// drain waits for the sessions to end, closing what is left after grace, and
// returns the first fault. The listener must be closed first.
func (s *sessions) drain(grace time.Duration) error {
	select {
	case <-s.done:
	case <-time.After(grace):
		s.mu.Lock()
		for conn := range s.conns {
			_ = conn.Close()
		}
		s.mu.Unlock()

		<-s.done
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	return s.err
}
