//go:build !unix

package native

import "os/exec"

func ownGroup(*exec.Cmd) {}
