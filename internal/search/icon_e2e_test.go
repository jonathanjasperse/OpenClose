//go:build e2e

package search

import (
	"context"
	"testing"
	"time"
)

// Well-known websites, to see that their icons are found where they keep them.
func TestE2ESiteIcons(t *testing.T) {
	for _, site := range []string{"www.tomshardware.com", "en.wikipedia.org", "github.com", "www.bbc.co.uk", "www.reddit.com", "developer.android.com"} {
		start := time.Now()
		icon, err := SiteIcon(context.Background(), site)
		if err != nil {
			t.Errorf("%s: %v after %v", site, err, time.Since(start))
			continue
		}
		t.Logf("%s: %s, %d bytes, %v", site, IconType(icon), len(icon), time.Since(start).Round(time.Millisecond))
	}
}
