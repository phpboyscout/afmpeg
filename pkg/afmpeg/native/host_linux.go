package native

import (
	"os/exec"
	"runtime"
	"syscall"
)

// startWithHost starts cmd so that the kernel kills it when this program dies. In
// its own process group, a terminal's Ctrl-C no longer reaches it. Call release
// once cmd has ended.
func startWithHost(cmd *exec.Cmd) (release func(), err error) {
	cmd.SysProcAttr.Pdeathsig = syscall.SIGKILL

	started, ended := make(chan error), make(chan struct{})

	go func() {
		// The kernel goes by the thread that started cmd, and Go may end a thread
		// early unless a goroutine is locked to it.
		runtime.LockOSThread()

		started <- cmd.Start()

		<-ended
		runtime.UnlockOSThread()
	}()

	return func() { close(ended) }, <-started
}
