//go:build e2e

package search

import (
	"context"
	"testing"
	"time"
)

// Exercise the actual image category and bounded downloader, including the
// private-address filter. The search term is fixed, independent of user data.
func TestE2EFindPicture(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	e := New()
	defer e.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	found, err := e.Images(ctx, "red panda", 8)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range found {
		if p, err := item.Fetch(ctx); err == nil {
			t.Logf("received %s %d×%d", p.Mime, p.Width, p.Height)
			return
		}
	}
	t.Fatalf("no usable pictures among %d results", len(found))
}
