//go:build windows

package update

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

const canInstall = true

// runInstaller runs the installer without any windows. The tray app keeps this
// server in a job object that dies with it (see desktop.adopt), so the
// installer has to leave that job or it would be killed when it closes SaveHub.
func runInstaller(path, logFile string) error {
	cmd := exec.Command(path, "/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART", "/LOG="+logFile)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_BREAKAWAY_FROM_JOB}
	return cmd.Run()
}
