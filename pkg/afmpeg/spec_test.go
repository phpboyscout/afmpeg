package afmpeg_test

import (
	"context"
	"strings"
	"testing"

	"github.com/spf13/afero"

	"gitlab.com/phpboyscout/afmpeg/pkg/afmpeg"
)

func TestSpecsRefuseANulCharacter(t *testing.T) {
	t.Parallel()

	rt, err := afmpeg.New(context.Background(), afmpeg.WithModuleBytes(guestModule))
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = rt.Close(context.Background()) }()

	command := func(in, out, filter string) error {
		_, err := afmpeg.Command{
			Inputs:        []afmpeg.Input{{Path: in}},
			FilterComplex: filter,
			Outputs:       []afmpeg.Output{{Path: out, Map: []string{"0:a"}, AudioCodec: afmpeg.CodecCopy}},
		}.JobSpec()

		return err
	}

	_, probe := rt.ProbeInput(context.Background(), afero.NewMemMapFs(), afmpeg.Input{Path: "a\x00b"})
	_, frames := afmpeg.FrameJob{
		Input: "in.mp4", Select: afmpeg.FrameSelect{Interval: 1}, Path: "a\x00.png",
	}.JobSpec()

	for name, err := range map[string]error{
		"input": command("a\x00b", "o.wav", ""), "output": command("a.wav", "o\x00.wav", ""),
		"filter": command("a.wav", "o.wav", "anull\x00"), "probe": probe, "frames": frames,
	} {
		if err == nil || !strings.Contains(err.Error(), "NUL") {
			t.Errorf("%s: err = %v, want one about the NUL character", name, err)
		}
	}

	if err := command("a.wav", `odd\u0000name.wav`, ""); err != nil {
		t.Errorf("a name that only spells out the escape: %v", err)
	}
}

func TestRun_refusesANulCharacterInAHandWrittenSpec(t *testing.T) {
	t.Parallel()

	rt, err := afmpeg.New(context.Background(), afmpeg.WithModuleBytes(guestModule))
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = rt.Close(context.Background()) }()

	for spec, want := range map[string]string{
		`{"op":"process","outputs":[{"path":"o\u0000.wav"}]}`: `"o\u0000.wav" contains`,
		"\ufeff\n" + `{"outputs":[{"path":"\"o\\\u0000"}]}`:   `"\"o\\\u0000" contains`,
		`{"note":01,"path":"o\u0000"}`:                        `"o\u0000" contains`,
		`{"path":"o\u0000`:                                    "the job spec contains",
		`{"options":{"k\u0000":"v"}}`:                         `"k\u0000" contains`,
		`{"path":"odd\\u0000name.wav"}`:                       "",
		`{"path":"o\uzzzz.wav"}`:                              "four hex digits",
		`{"path":"o\u000g.wav"}`:                              "four hex digits",
		`{"path":"o\u-000.wav"}`:                              "four hex digits",
		`{"path":"o\u+000.wav"}`:                              "four hex digits",
		`{"path":"o\u000"}`:                                   "four hex digits",
		`{"path":"o\u00`:                                      "four hex digits",
		`{"path":"\u00e9\u00C9.wav"}`:                         "",
		`{"path":"odd\\uzzzz.wav"}`:                           "",
		`print \u0000`:                                        "",
	} {
		_, err := rt.Run(context.Background(), afero.NewMemMapFs(), spec)
		if want == "" && err != nil {
			t.Errorf("%s: %v", spec, err)
		}

		if want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: err = %v, want %q", spec, err, want)
		}
	}
}
