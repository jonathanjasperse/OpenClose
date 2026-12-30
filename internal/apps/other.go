//go:build !windows

package apps

// Ready says whether apps can be worked on this computer.
func Ready() bool { return false }

func platform() system { return nil }
