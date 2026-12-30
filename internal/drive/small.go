package drive

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"openclose/internal/paths"
)

func smallDir() string { return paths.Sub("files", "drive-small") }

// smallName changes with the file, so an edited picture gets a new one.
func smallName(folder, p, rev string, side int) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%s\x00%d", folder, p, rev, side)))
	return hex.EncodeToString(sum[:16]) + ".jpg"
}

// TidySmall deletes small pictures made over two months ago. The ones still
// needed are made again.
func TidySmall() {
	entries, _ := os.ReadDir(smallDir())
	for _, e := range entries {
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > 60*24*time.Hour {
			_ = os.Remove(filepath.Join(smallDir(), e.Name()))
		}
	}
}
