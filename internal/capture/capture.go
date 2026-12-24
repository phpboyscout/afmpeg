// Package capture holds what an engine prints within limits, so that a job
// cannot fill the host's memory through its log or its result.
package capture

import (
	"context"
	"fmt"

	"gitlab.com/phpboyscout/go/errors"
)

const (
	// DefaultLogBytes is how much of the engine's log is kept.
	DefaultLogBytes = 1 << 20
	// DefaultResultBytes is the largest result accepted.
	DefaultResultBytes = 64 << 20
)

// ErrResultTooLarge reports a result over the limit. A shortened one would be
// broken JSON, so there is nothing to hand back.
var ErrResultTooLarge = errors.NewSentinel("afmpeg.result_too_large",
	"afmpeg: the engine's result is over the limit (raise it with WithResultLimit)")

// Limits are in bytes. Zero or less means no limit.
type Limits struct {
	Log, Result int
}

type limitsKey struct{}

// WithLimits returns a context that carries l to the backend.
func WithLimits(ctx context.Context, l Limits) context.Context {
	return context.WithValue(ctx, limitsKey{}, l)
}

// LimitsFrom returns the limits ctx carries, or the defaults.
func LimitsFrom(ctx context.Context) Limits {
	if l, ok := ctx.Value(limitsKey{}).(Limits); ok {
		return l
	}

	return Limits{Log: DefaultLogBytes, Result: DefaultResultBytes}
}

// Log keeps the start and the end of what is written to it. The start says what
// was opened and the end says why it failed.
type Log struct {
	limit   int
	head    []byte
	tail    []byte // a ring once full
	next    int
	dropped int64
}

// NewLog returns a Log that keeps limit bytes, or everything if limit is not
// positive.
func NewLog(limit int) *Log {
	return &Log{limit: limit}
}

// Write never fails: a full log must not end the job.
func (l *Log) Write(p []byte) (int, error) {
	n := len(p)

	if l.limit <= 0 {
		l.head = append(l.head, p...)

		return n, nil
	}

	headCap := l.limit / 2 //nolint:mnd // half for each end
	tailCap := l.limit - headCap

	take := min(headCap-len(l.head), len(p))
	l.head = append(l.head, p[:take]...)
	p = p[take:]

	if over := len(p) - tailCap; over > 0 {
		l.dropped += int64(over)
		p = p[over:]
	}

	take = min(tailCap-len(l.tail), len(p))
	l.tail = append(l.tail, p[:take]...)
	p = p[take:]
	l.dropped += int64(len(p))

	for len(p) > 0 {
		c := copy(l.tail[l.next:], p)
		p = p[c:]
		l.next = (l.next + c) % tailCap
	}

	return n, nil
}

// String returns the log, with a line where bytes were dropped.
func (l *Log) String() string {
	if l.dropped == 0 {
		return string(l.head) + string(l.tail)
	}

	return fmt.Sprintf("%s\n[afmpeg: %d bytes of log dropped here; WithLogLimit keeps more]\n%s%s",
		l.head, l.dropped, l.tail[l.next:], l.tail[:l.next])
}

// Result keeps everything written to it, up to a limit.
type Result struct {
	limit int
	buf   []byte
	over  bool
}

// NewResult returns a Result that accepts limit bytes, or any number if limit is
// not positive.
func NewResult(limit int) *Result {
	return &Result{limit: limit}
}

func (r *Result) Write(p []byte) (int, error) {
	if r.over || (r.limit > 0 && len(p) > r.limit-len(r.buf)) {
		r.over, r.buf = true, nil

		return 0, ErrResultTooLarge
	}

	r.buf = append(r.buf, p...)

	return len(p), nil
}

// Text returns the result, or ErrResultTooLarge if it went over the limit.
func (r *Result) Text() (string, error) {
	if r.over {
		return "", ErrResultTooLarge
	}

	return string(r.buf), nil
}
