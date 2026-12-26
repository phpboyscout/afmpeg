package afmpeg

import (
	"context"
	"io/fs"
	"path"
	"slices"
	"strings"

	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
)

// WASI preview 1 flags for path_open.
const (
	wasiCreate     = 1 << 0
	wasiTruncate   = 1 << 3
	wasiRightWrite = 1 << 6
)

type refusalsKey struct{}

func withRefusals(ctx context.Context, r *refusals) context.Context {
	return context.WithValue(ctx, refusalsKey{}, r)
}

// watchNames has the WASI module built with ctx report each name that leads out of
// the mount. wazero refuses those before the job's filesystem sees them.
func watchNames(ctx context.Context) context.Context {
	return experimental.WithFunctionListenerFactory(ctx, experimental.FunctionListenerFactoryFunc(nameWatcher))
}

func nameWatcher(def api.FunctionDefinition) experimental.FunctionListener {
	if !strings.HasPrefix(def.Name(), "path_") {
		return nil
	}

	params := def.ParamNames()
	writes := writesCheck(def.Name(), params)

	return experimental.FunctionListenerFunc(func(
		ctx context.Context, mod api.Module, _ api.FunctionDefinition, values []uint64, _ experimental.StackIterator,
	) {
		refused, ok := ctx.Value(refusalsKey{}).(*refusals)
		if !ok {
			return
		}

		for i, param := range params {
			if !strings.HasSuffix(param, "path_len") {
				continue
			}

			name, ok := mod.Memory().Read(api.DecodeU32(values[i-1]), api.DecodeU32(values[i]))
			if ok && !fs.ValidPath(path.Clean(string(name))) {
				refused.ask(string(name), writes(values))
			}
		}
	})
}

// writesCheck returns whether a call to the WASI function would have written a file.
func writesCheck(function string, params []string) func(values []uint64) bool {
	switch function {
	case "path_open":
		flags, rights := slices.Index(params, "oflags"), slices.Index(params, "fs_rights_base")

		return func(values []uint64) bool {
			return values[flags]&(wasiCreate|wasiTruncate) != 0 || values[rights]&wasiRightWrite != 0
		}
	case "path_create_directory", "path_rename":
		return func([]uint64) bool { return true }
	default:
		return func([]uint64) bool { return false }
	}
}
