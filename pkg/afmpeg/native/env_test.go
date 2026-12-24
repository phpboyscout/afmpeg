package native

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/afero"
)

func TestDriverGetsOnlyTheEnvironmentItNeeds(t *testing.T) {
	for _, name := range []string{"AFMPEG_NATIVE_TIMEOUT", "LD_LIBRARY_PATH", "MALLOC_ARENA_MAX", "GLIBC_TUNABLES", "TZ", "TZDIR"} {
		t.Setenv(name, "")
	}

	t.Setenv("DATABASE_PASSWORD", "x")
	t.Setenv("TZ_NOT_THIS", "x")
	t.Setenv("ASKED_FOR", "x")

	// env lists what it was given; the job's arguments are its operands.
	b := New(WithNativeBinary("/usr/bin/env"), WithInheritedEnv("ASKED_FOR", "NOT_SET"))

	res, err := b.Invoke(context.Background(), afero.NewMemMapFs())
	if err != nil {
		t.Fatal(err)
	}

	var got []string

	for _, line := range strings.Fields(res.Stdout) {
		name, _, _ := strings.Cut(line, "=")

		// The integration tests' own settings also start with AFMPEG_.
		if !strings.HasPrefix(name, "AFMPEG_TEST_") {
			got = append(got, name)
		}
	}

	slices.Sort(got)

	want := []string{
		"AFMPEG_NATIVE_SOCKET", "AFMPEG_NATIVE_TIMEOUT", "ASKED_FOR", "GLIBC_TUNABLES",
		"LD_LIBRARY_PATH", "MALLOC_ARENA_MAX", "TZ", "TZDIR",
	}
	if !slices.Equal(got, want) {
		t.Errorf("the driver was given %v, want %v", got, want)
	}
}
