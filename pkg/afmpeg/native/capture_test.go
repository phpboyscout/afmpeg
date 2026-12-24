package native_test

import (
	"context"
	"strings"
	"testing"

	"github.com/spf13/afero"
	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/afmpeg/pkg/afmpeg"
	"gitlab.com/phpboyscout/afmpeg/pkg/afmpeg/native"
)

// The limits given to afmpeg.New reach a real driver process.
func TestOutputLimitsReachTheDriver(t *testing.T) {
	t.Parallel()

	const script = "echo 0123456789; echo first >&2; echo middle >&2; echo last >&2"

	ctx := context.Background()
	backend := native.New(native.WithNativeBinary("/bin/sh"))

	rt, err := afmpeg.New(ctx, afmpeg.WithBackend(backend), afmpeg.WithLogLimit(10))
	if err != nil {
		t.Fatal(err)
	}

	res, err := rt.Run(ctx, afero.NewMemMapFs(), "-c", script)
	if err != nil || res.Stdout != "0123456789\n" {
		t.Errorf("result %q, %v", res.Stdout, err)
	}

	if !strings.HasPrefix(res.Stderr, "first") ||
		!strings.HasSuffix(res.Stderr, "last\n") || !strings.Contains(res.Stderr, "dropped") {
		t.Errorf("log %q, want its start, a marker and its end", res.Stderr)
	}

	rt, err = afmpeg.New(ctx, afmpeg.WithBackend(backend), afmpeg.WithResultLimit(5))
	if err != nil {
		t.Fatal(err)
	}

	for _, exit := range []string{"", "; exit 3"} {
		if _, err := rt.Run(ctx, afero.NewMemMapFs(), "-c", script+exit); !errors.Is(err, afmpeg.ErrResultTooLarge) {
			t.Errorf("script%s: err = %v, want ErrResultTooLarge", exit, err)
		}
	}
}
