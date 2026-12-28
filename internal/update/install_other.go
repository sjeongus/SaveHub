//go:build !windows

package update

const canInstall = false

func runInstaller(string, string) error { return ErrUnsupported }
