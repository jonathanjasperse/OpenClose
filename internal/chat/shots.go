package chat

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"openclose/internal/paths"
	"openclose/internal/store"
)

// shotSaver saves the screenshots the AI sends in a chat as library files,
// so they show in the reply, open full size, and go with Delete my data.
func (s *Service) shotSaver(chatID string) func(data []byte, mime, caption string) (string, error) {
	return func(data []byte, mime, caption string) (string, error) {
		ext := ".png"
		if mime == "image/jpeg" {
			ext = ".jpg"
		}
		id := store.NewID()
		path := filepath.Join(paths.FilesDir(), id+ext)
		if err := os.WriteFile(path, data, 0o644); err != nil {
			return "", err
		}
		s.Store.AddFile(store.File{
			ID: id, Name: shotName(caption, time.Now()) + ext, Path: path, Kind: "image", Mime: mime,
			Size: int64(len(data)), Created: time.Now(), ChatID: chatID, Origin: "created",
		})
		return id, nil
	}
}

// shotName names a screenshot after its caption, or the time it was taken,
// using only characters every system allows in file names.
func shotName(caption string, at time.Time) string {
	name := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?*`, r) || r < 32 {
			return -1
		}
		return r
	}, caption)
	name = strings.Trim(strings.Join(strings.Fields(name), " "), ". ")
	if r := []rune(name); len(r) > 60 {
		name = strings.TrimSpace(string(r[:60]))
	}
	if name == "" {
		return "Screenshot " + at.Format("2006-01-02 15.04.05")
	}
	return "Screenshot - " + name
}
