package afmpeg

import (
	"encoding/json"
	"path"
	"strings"

	"gitlab.com/phpboyscout/go/errors"
)

// ErrScratchOutput is returned by the WebAssembly backend for a job that would
// write its output under /tmp, which it discards when the job ends.
var ErrScratchOutput = errors.NewSentinel("afmpeg.scratch_output", "afmpeg: output is under /tmp, which is discarded when the job ends")

// segmentNameOption is the muxer option that names HLS media apart from its playlist.
const segmentNameOption = "hls_segment_filename"

// refuseScratchOutput fails a job spec that would report success and keep nothing.
// Arguments that aren't a job spec are left for the engine to judge.
func refuseScratchOutput(args []string) error {
	if len(args) != 1 {
		return nil
	}

	var spec struct {
		Path    string `json:"path"` // where a frames job writes
		Outputs []struct {
			Path          string            `json:"path"`
			FormatOptions map[string]string `json:"format_options"`
		} `json:"outputs"`
	}
	if err := json.Unmarshal([]byte(args[0]), &spec); err != nil {
		return nil //nolint:nilerr // not a spec this check understands
	}

	names := []string{spec.Path}
	for _, out := range spec.Outputs {
		names = append(names, out.Path, out.FormatOptions[segmentNameOption])
	}

	for _, name := range names {
		if isScratch(name) {
			return errors.Wrapf(ErrScratchOutput, "%q", name)
		}
	}

	return nil
}

func isScratch(name string) bool {
	clean := path.Clean("/" + strings.TrimPrefix(name, "file:"))

	return clean == "/tmp" || strings.HasPrefix(clean, "/tmp/")
}
