package chat

import (
	"testing"
	"time"
)

func TestScreenshotNames(t *testing.T) {
	at := time.Date(2026, 12, 14, 9, 5, 7, 0, time.UTC)
	for caption, want := range map[string]string{
		"The finished settings page":      "Screenshot - The finished settings page",
		`Home: "new" layout / dark mode?`: "Screenshot - Home new layout dark mode",
		"  ...  ":                         "Screenshot 2026-12-14 09.05.07",
		"":                                "Screenshot 2026-12-14 09.05.07",
	} {
		if got := shotName(caption, at); got != want {
			t.Errorf("%q: got %q, want %q", caption, got, want)
		}
	}
}
