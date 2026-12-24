package native

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/spf13/afero"
	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/afmpeg/pkg/afmpeg"
)

func dial(t *testing.T, sock string) *wireClient {
	t.Helper()

	c, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}

	return &wireClient{c: c}
}

func TestSessionLimit(t *testing.T) {
	t.Parallel()

	fs := afero.NewMemMapFs()
	script := func(sock string) (int, string) {
		var open []*wireClient

		for _, name := range []string{"a", "b"} {
			w := dial(t, sock)
			w.version()
			w.open(name, modeWrite)

			open = append(open, w)
		}

		third := dial(t, sock)
		_, _ = io.Copy(io.Discard, third.c) // returns once the host hangs up

		for _, w := range open {
			w.close()
			_ = w.c.Close()
		}

		return 1, ""
	}

	b := New(WithSessionLimit(2))
	b.spawn = fakeSpawn(script)

	if _, err := b.Invoke(context.Background(), fs, "job"); err == nil || !strings.Contains(err.Error(), "WithSessionLimit") {
		t.Errorf("err = %v, want one naming WithSessionLimit", err)
	}
}

// The limit is on files open at once, not on how many a job opens.
func TestSessionLimit_AClosedFileFreesItsPlace(t *testing.T) {
	t.Parallel()

	const limit = 8

	b := New(WithSessionLimit(limit))
	b.spawn = fakeSpawn(func(sock string) (int, string) {
		for range 5 * limit {
			w := dial(t, sock)
			w.version()
			w.open("a", modeWrite)
			w.close()
			_, _ = io.Copy(io.Discard, w.c) // returns once the host has finished with it
			_ = w.c.Close()
		}

		return 1, `{"sandbox":"landlock"}`
	})

	if _, err := b.Invoke(context.Background(), afero.NewMemMapFs(), "job"); err != nil {
		t.Errorf("one file at a time: %v", err)
	}
}

func TestServeConn_refusesALongName(t *testing.T) {
	t.Parallel()

	for name, frame := range map[string][]byte{
		"open": {opOpen, modeRead},
		"move": {opMove},
	} {
		w, done := serveOver(afero.NewMemMapFs())
		w.version()
		w.put(binary.LittleEndian.AppendUint32(frame, maxNameBytes+1))
		_ = w.c.Close()

		if err := <-done; err == nil || !strings.Contains(err.Error(), "exceeds cap") {
			t.Errorf("%s: err = %v, want the name refused for its length", name, err)
		}
	}
}

func TestTheDefaultSessionLimitIs256(t *testing.T) {
	t.Parallel()

	const limit = 256

	accepted := 0

	b := New()
	b.spawn = fakeSpawn(func(sock string) (int, string) {
		var open []*wireClient

		for range limit {
			w := dial(t, sock)
			if w.version() == protocolVersion {
				accepted++
			}

			open = append(open, w)
		}

		// The host hangs up on this one. The deadline is for when it doesn't.
		past := dial(t, sock)
		_ = past.c.SetDeadline(time.Now().Add(5 * time.Second))
		_, _ = io.Copy(io.Discard, past.c)

		for _, w := range append(open, past) {
			_ = w.c.Close()
		}

		return 1, ""
	})

	_, err := b.Invoke(context.Background(), afero.NewMemMapFs(), "job")
	if err == nil || !strings.Contains(err.Error(), "WithSessionLimit") || accepted != limit {
		t.Errorf("accepted %d, then err = %v; want %d and an error naming WithSessionLimit", accepted, err, limit)
	}
}

// A driver that announces a full frame on many sessions and moves almost none of
// it costs the host little.
func TestUnfinishedFramesHoldLittleMemory(t *testing.T) {
	const sessions = 24

	host := afero.NewMemMapFs()
	if err := afero.WriteFile(host, "in", make([]byte, maxFrameBytes), 0o600); err != nil {
		t.Fatal(err)
	}

	for name, start := range map[string]func(*wireClient){
		"write": func(w *wireClient) {
			w.open("out", modeWrite)

			frame := make([]byte, 6)
			frame[0] = opWrite
			binary.LittleEndian.PutUint32(frame[1:], maxFrameBytes)
			w.put(frame)
		},
		"read": func(w *wireClient) {
			w.open("in", modeRead)
			w.readRaw(maxFrameBytes)
		},
	} {
		t.Run(name, func(t *testing.T) {
			var before, after runtime.MemStats

			runtime.GC()
			runtime.ReadMemStats(&before)

			var held []*wireClient

			var done []<-chan error

			for range sessions {
				w, d := serveOver(host)
				w.version()
				start(w)

				held, done = append(held, w), append(done, d)
			}

			runtime.ReadMemStats(&after)

			if grew := int64(after.HeapAlloc) - int64(before.HeapAlloc); grew > sessions*(ioChunkBytes+(64<<10)) {
				t.Errorf("%d unfinished frames hold %d MiB", sessions, grew>>20)
			}

			for i, w := range held {
				finish(w, done[i])
			}
		})
	}
}

// A frame larger than one chunk arrives whole.
func TestServeConn_largeFrame(t *testing.T) {
	t.Parallel()

	fs := afero.NewMemMapFs()
	data := []byte(strings.Repeat("0123456789", ioChunkBytes/4))

	w, done := serveOver(fs)
	w.version()
	w.open("big", modeWrite)

	if n := w.write(data); int(n) != len(data) {
		t.Errorf("write acknowledged %d bytes, want %d", n, len(data))
	}

	w.close()

	if err := <-done; err != nil {
		t.Fatal(err)
	}

	if got, err := afero.ReadFile(fs, "big"); err != nil || string(got) != string(data) {
		t.Errorf("the file holds %d bytes, %v; want the %d sent", len(got), err, len(data))
	}
}

func TestOutputLimitCoversEveryFile(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"out.mp4", "/tmp/pass.log"} {
		b := New()
		b.spawn = fakeSpawn(func(sock string) (int, string) {
			w := dial(t, sock)
			w.version()
			w.open(name, modeWrite)
			w.seek(1<<30, io.SeekStart)
			w.put(append([]byte{opWrite, 1, 0, 0, 0}, 'x'))
			_, _ = io.Copy(io.Discard, w.c)

			// Reported here so that the backend does not run this script again to ask.
			return 1, `{"sandbox":"landlock"}`
		})

		rt, err := afmpeg.New(context.Background(), afmpeg.WithBackend(&skipPreflight{Backend: b}), afmpeg.WithOutputLimit(1<<20))
		if err != nil {
			t.Fatal(err)
		}

		if _, err := rt.Run(context.Background(), afero.NewMemMapFs(), "job"); !errors.Is(err, afmpeg.ErrOutputTooLarge) {
			t.Errorf("%s: err = %v, want ErrOutputTooLarge", name, err)
		}
	}
}

// skipPreflight answers the vocabulary check New makes, so a scripted driver sees
// only the job.
type skipPreflight struct {
	*Backend

	asked bool
}

func (s *skipPreflight) Invoke(ctx context.Context, fs afero.Fs, args ...string) (afmpeg.Result, error) {
	if !s.asked {
		s.asked = true

		return afmpeg.Result{}, nil
	}

	return s.Backend.Invoke(ctx, fs, args...)
}

// finish hangs up and waits, for tests that judge the reply and not the error.
func finish(w *wireClient, done <-chan error) {
	_ = w.c.Close()

	for range done {
		return
	}
}
