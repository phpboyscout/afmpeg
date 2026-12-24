package afmpeg_test

import (
	"context"
	"testing"

	"github.com/spf13/afero"

	"gitlab.com/phpboyscout/afmpeg/internal/capture"
	"gitlab.com/phpboyscout/afmpeg/pkg/afmpeg"
)

type seesLimits struct{ got *capture.Limits }

func (s seesLimits) Invoke(ctx context.Context, _ afero.Fs, _ ...string) (afmpeg.Result, error) {
	*s.got = capture.LimitsFrom(ctx)

	return afmpeg.Result{}, nil
}

func (seesLimits) Close(context.Context) error { return nil }

func TestTheDefaultLogAndResultLimits(t *testing.T) {
	t.Parallel()

	var got capture.Limits

	rt, err := afmpeg.New(context.Background(), afmpeg.WithBackend(seesLimits{&got}))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := rt.Run(context.Background(), afero.NewMemMapFs(), "job"); err != nil {
		t.Fatal(err)
	}

	if want := (capture.Limits{Log: 1 << 20, Result: 64 << 20}); got != want {
		t.Errorf("limits = %+v, want %+v", got, want)
	}
}
