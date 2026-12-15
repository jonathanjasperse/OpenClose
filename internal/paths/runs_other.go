//go:build !windows

package paths

// runsBase is empty: runs go in the data folder.
func runsBase() string { return "" }
