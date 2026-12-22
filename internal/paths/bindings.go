//go:build bindings

package paths

import (
	"os"
	"path/filepath"
)

// To write the TypeScript bindings, wails build and wails generate start the
// app for a moment with this tag. That copy must never open the user's data:
// it could change files under an installed app, which may be running.
func init() {
	if os.Getenv("OPENCLOSE_DATA_DIR") == "" {
		_ = os.Setenv("OPENCLOSE_DATA_DIR", filepath.Join(os.TempDir(), "openclose-bindings"))
	}
}
