//go:build !windows

package screen

// Displays lists the computer's displays.
func Displays() ([]Display, error) { return nil, ErrUnsupported }

func open(int, int) (source, error) { return nil, ErrUnsupported }

func perform(Act) error { return ErrUnsupported }

// Supported says whether this computer's displays can be pictured.
const Supported = false
