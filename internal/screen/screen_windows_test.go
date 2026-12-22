//go:build windows

package screen

import (
	"bytes"
	"context"
	"image/jpeg"
	"testing"
	"time"
)

// The real display, when there is one to see.
func TestRealDisplay(t *testing.T) {
	list, err := Displays()
	if err != nil || len(list) == 0 || !list[0].Main {
		t.Skip("no display here", list, err)
	}
	began := time.Now()
	data, _, err := Next(context.Background(), 0, 960, 0, yes)
	if err == errLocked {
		t.Skip("the computer is locked")
	}
	if err != nil {
		t.Fatal(err)
	}
	c, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || c.Width != min(960, list[0].Width) {
		t.Fatal(c, err)
	}
	t.Logf("%d displays, main %dx%d, %d KB in %v", len(list), list[0].Width, list[0].Height, len(data)>>10, time.Since(began))
	if _, _, err := Next(context.Background(), len(list), 960, 0, yes); err != errNoDisplay {
		t.Fatal("pictured a display that isn't there", err)
	}
}
