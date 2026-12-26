//go:build !linux

package native

import "os/exec"

func startWithHost(cmd *exec.Cmd) (release func(), err error) {
	return func() {}, cmd.Start() //nolint:wrapcheck // the caller wraps it
}
