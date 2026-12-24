package capture

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"gitlab.com/phpboyscout/go/errors"
)

func TestLog(t *testing.T) {
	t.Parallel()

	var all strings.Builder
	for i := range 40 {
		fmt.Fprintf(&all, "%02d,", i)
	}

	text := all.String() // 120 bytes

	for _, chunk := range []int{1, 7, 10, 11, 120} {
		for _, limit := range []int{0, 1, 20, 21, 119, 120, 121} {
			log := NewLog(limit)
			for p := []byte(text); len(p) > 0; {
				n := min(chunk, len(p))
				if wrote, err := log.Write(p[:n]); wrote != n || err != nil {
					t.Fatalf("Write = %d, %v; want %d", wrote, err, n)
				}

				p = p[n:]
			}

			want := text
			if limit > 0 && limit < len(text) {
				want = fmt.Sprintf("%s\n[afmpeg: %d bytes of log dropped here; WithLogLimit keeps more]\n%s",
					text[:limit/2], len(text)-limit, text[len(text)-(limit-limit/2):])
			}

			if got := log.String(); got != want {
				t.Errorf("limit %d, chunks of %d:\n got %q\nwant %q", limit, chunk, got, want)
			}
		}
	}
}

func TestResult(t *testing.T) {
	t.Parallel()

	for limit, ok := range map[int]bool{0: true, 9: false, 10: true} {
		r := NewResult(limit)
		_, _ = r.Write([]byte("12345"))
		_, _ = r.Write([]byte("67890"))

		got, err := r.Text()
		if ok && (got != "1234567890" || err != nil) {
			t.Errorf("limit %d: %q, %v; want all of it", limit, got, err)
		}

		if !ok && !errors.Is(err, ErrResultTooLarge) {
			t.Errorf("limit %d: %q, %v; want ErrResultTooLarge", limit, got, err)
		}
	}
}

// One write far over the limit must not be held even briefly.
func TestLogHoldsNoMoreThanItsLimit(t *testing.T) {
	t.Parallel()

	log := NewLog(1000)
	for range 100 {
		_, _ = log.Write(bytes.Repeat([]byte("x"), 1<<16))
	}

	if held := cap(log.head) + cap(log.tail); held > 4000 {
		t.Errorf("holds %d bytes for a limit of 1000", held)
	}
}

func TestLimitsTravelInTheContext(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	if got := LimitsFrom(ctx); got != (Limits{DefaultLogBytes, DefaultResultBytes}) {
		t.Errorf("without limits: %+v, want the defaults", got)
	}

	want := Limits{Log: 1, Result: 2}
	if got := LimitsFrom(WithLimits(ctx, want)); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
