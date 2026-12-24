package afmpeg_test

import (
	"context"
	"strings"
	"testing"

	"github.com/spf13/afero"
	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/afmpeg/pkg/afmpeg"
)

func TestOutputLimits(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	rt, err := afmpeg.New(ctx, afmpeg.WithModuleBytes(guestModule),
		afmpeg.WithLogLimit(10), afmpeg.WithResultLimit(5))
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = rt.Close(ctx) }()

	res, err := rt.Run(ctx, afero.NewMemMapFs(), "stderr:start"+strings.Repeat(".", 1000)+"stop!")
	if err != nil || !strings.HasPrefix(res.Stderr, "start\n[afmpeg: ") || !strings.Contains(res.Stderr, "top!") {
		t.Errorf("log %q, %v; want its start, a marker and its end", res.Stderr, err)
	}

	if _, err := rt.Run(ctx, afero.NewMemMapFs(), "stdout:123456"); !errors.Is(err, afmpeg.ErrResultTooLarge) {
		t.Errorf("err = %v, want ErrResultTooLarge", err)
	}

	if res, err := rt.Run(ctx, afero.NewMemMapFs(), "stdout:1234"); err != nil || !strings.HasPrefix(res.Stdout, "1234") {
		t.Errorf("a result inside the limit: %q, %v", res.Stdout, err)
	}
}
