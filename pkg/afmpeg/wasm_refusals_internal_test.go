package afmpeg

import (
	"context"
	"strings"
	"testing"

	"github.com/spf13/afero"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
	"gitlab.com/phpboyscout/go/errors"
)

type guestMemory struct {
	api.Memory
	bytes string
}

func (m guestMemory) Read(offset, length uint32) ([]byte, bool) {
	end := uint64(offset) + uint64(length)
	if end > uint64(len(m.bytes)) {
		return nil, false
	}

	return []byte(m.bytes[offset:end]), true
}

type guest struct {
	api.Module
	memory guestMemory
}

func (g guest) Memory() api.Memory { return g.memory }

func TestNameWatcher(t *testing.T) {
	t.Parallel()

	folder, err := OpenJobFolder(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = folder.Close() })

	rt := wazero.NewRuntime(t.Context())
	t.Cleanup(func() { _ = rt.Close(context.Background()) })

	wasi, err := wasi_snapshot_preview1.NewBuilder(rt).Compile(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	const (
		memory = "in.mp4../out.mp4"
		in     = 0
		inLen  = 6
		out    = 6
		outLen = 10
	)

	for what, c := range map[string]struct {
		function        string
		values          []uint64
		refused, writes bool
	}{
		"read":          {"path_open", []uint64{3, 0, out, outLen, 0, 2, 0, 0, 0}, true, false},
		"create":        {"path_open", []uint64{3, 0, out, outLen, 1, 0, 0, 0, 0}, true, true},
		"truncate":      {"path_open", []uint64{3, 0, out, outLen, 8, 0, 0, 0, 0}, true, true},
		"write":         {"path_open", []uint64{3, 0, out, outLen, 0, 64, 0, 0, 0}, true, true},
		"inside":        {"path_open", []uint64{3, 0, in, inLen, 1, 64, 0, 0, 0}, false, false},
		"out of memory": {"path_open", []uint64{3, 0, out, 99, 1, 64, 0, 0, 0}, false, false},
		"stat":          {"path_filestat_get", []uint64{3, 0, out, outLen, 0}, true, false},
		"make a folder": {"path_create_directory", []uint64{3, out, outLen}, true, true},
		"remove":        {"path_unlink_file", []uint64{3, out, outLen}, true, false},
		"rename out":    {"path_rename", []uint64{3, in, inLen, 3, out, outLen}, true, true},
		"rename in":     {"path_rename", []uint64{3, out, outLen, 3, in, inLen}, true, true},
	} {
		def := wasi.ExportedFunctions()[c.function]
		call := func(fs afero.Fs) *refusals {
			r := &refusals{Fs: fs}
			nameWatcher(def).Before(withRefusals(t.Context(), r), guest{memory: guestMemory{bytes: memory}}, def, c.values, nil)

			return r
		}

		r := call(folder)
		if (r.first != nil) != c.refused || (r.output != nil) != c.writes {
			t.Errorf("%s: noted %v, as an output %v", what, r.first, r.output)
		}

		if c.refused && (!errors.Is(r.first, ErrOutsideJobFolder) || !strings.Contains(r.first.Error(), `"../out.mp4"`)) {
			t.Errorf("%s: %v", what, r.first)
		}

		if r := call(afero.NewMemMapFs()); r.first != nil {
			t.Errorf("%s: another filesystem: %v", what, r.first)
		}
	}

	if nameWatcher(wasi.ExportedFunctions()["fd_read"]) != nil {
		t.Error("only the calls that take a name need watching")
	}
}
