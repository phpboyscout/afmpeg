package afmpeg

import (
	"errors"
	"testing"

	"github.com/spf13/afero"
)

func TestWASMBackend_refusesOutputUnderTmp(t *testing.T) {
	t.Parallel()

	for spec, refused := range map[string]bool{
		`{"op":"process","outputs":[{"path":"/tmp/o.mkv"}]}`:                                                          true,
		`{"op":"process","outputs":[{"path":"tmp/o.mkv"}]}`:                                                           true,
		`{"op":"process","outputs":[{"path":"./a/../tmp//o.mkv"}]}`:                                                   true,
		`{"op":"process","outputs":[{"path":"file:/tmp/o.mkv"}]}`:                                                     true,
		`{"op":"process","outputs":[{"path":"o.mkv"},{"path":"/tmp/o.mkv"}]}`:                                         true,
		`{"op":"process","outputs":[{"path":"o.m3u8","format_options":{"hls_segment_filename":"/tmp/%d.ts"}}]}`:       true,
		`{"op":"frames","path":"/tmp/%d.png"}`:                                                                        true,
		`{"op":"process","outputs":[{"path":"/tmpfile.mkv"}]}`:                                                        false,
		`{"op":"process","outputs":[{"path":"out/tmp/o.mkv"}]}`:                                                       false,
		`{"op":"process","outputs":[{"path":"/dev/null"}]}`:                                                           false,
		`{"op":"process","inputs":[{"path":"/tmp/a.mkv"}],"outputs":[{"path":"o.mkv","options":{"stats":"/tmp/p"}}]}`: false,
	} {
		if err := refuseScratchOutput([]string{spec}); errors.Is(err, ErrScratchOutput) != refused {
			t.Errorf("%s: err = %v, want refused %v", spec, err, refused)
		}
	}

	_, err := (&wasmBackend{}).Invoke(t.Context(), afero.NewMemMapFs(), `{"op":"process","outputs":[{"path":"/tmp/o.mkv"}]}`)
	if !errors.Is(err, ErrScratchOutput) {
		t.Errorf("Invoke: %v, want ErrScratchOutput", err)
	}
}
