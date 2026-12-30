//go:build !windows && !darwin

package seal

// There is no installer for these systems, and no store that all of them
// have. The caller's file can be read by this user only.

func seal(_, _, secret string) ([]byte, error)        { return []byte(secret), nil }
func open(_, _ string, sealed []byte) (string, error) { return string(sealed), nil }
func forget(string, string)                           {}
