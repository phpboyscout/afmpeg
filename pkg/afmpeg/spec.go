package afmpeg

import (
	"encoding/json"
	"regexp"

	"gitlab.com/phpboyscout/go/errors"
)

var (
	jsonObject = regexp.MustCompile(`^[\x00-\x20\x{feff}]*\{`)

	// quoteOrEscape matches a bare \u only when four hex digits don't follow it.
	quoteOrEscape = regexp.MustCompile(`(?s)"|\\u[0-9a-fA-F]{4}|\\.`)
)

// marshalSpec renders a job for the engine, and refuses one with a NUL character.
func marshalSpec(spec any) ([]byte, error) {
	data, err := json.Marshal(spec)
	if err != nil {
		return nil, errors.Wrap(err, "marshal")
	}

	return data, refuseNUL(string(data))
}

// refuseNUL refuses a job spec with an escaped NUL character or a malformed \u
// escape in it. An argument that isn't a JSON object is left to the module it is
// meant for.
//
// It reads the text instead of decoding it, because the engine's JSON parser may
// accept a spec that encoding/json doesn't.
func refuseNUL(arg string) error {
	if !jsonObject.MatchString(arg) {
		return nil
	}

	start, found := 0, false

	for _, at := range quoteOrEscape.FindAllStringIndex(arg, -1) {
		switch arg[at[0]:at[1]] {
		case `\u`:
			return errors.New(`the job spec has a \u that isn't followed by four hex digits`)
		case `\u0000`:
			found = true
		case `"`:
			if found {
				return errors.Newf("%s contains a NUL character", arg[start:at[1]])
			}

			start = at[0]
		}
	}

	if found {
		return errors.New("the job spec contains a NUL character")
	}

	return nil
}
