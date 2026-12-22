package coding

// Watching the AI's browser: while the side panel shows it, the browser sends
// a picture each time the page changes. Nothing is sent while nobody looks.

import (
	"context"
	"encoding/json"
	"time"
)

const (
	// watchFor is how long pictures keep coming after the panel last asked.
	watchFor = 4 * time.Second
	// watchEvery is the shortest time between two pictures.
	watchEvery = 120 * time.Millisecond
)

// Screen is what the AI's browser shows.
type Screen struct {
	Open bool   `json:"open"` // the AI has a page open
	URL  string `json:"url"`
	// Image is a data URL, or empty when nothing changed since picture N.
	Image string `json:"image"`
	N     int    `json:"n"`
}

// screencast is what a browser remembers for the panel. Its lock is the
// browser's own.
type screencast struct {
	until time.Time // someone is watching until then
	on    bool
	image string
	n     int
	url   string
}

// Watch gives the newest picture of the AI's browser, if it is newer than
// picture after, and keeps new ones coming for a few seconds.
func (l *Live) Watch(after int) Screen {
	l.mu.Lock()
	br := l.browser
	l.mu.Unlock()
	var out Screen
	if br == nil {
		return out
	}
	br.mu.Lock()
	defer br.mu.Unlock()
	if !br.opened {
		return out
	}
	c := &br.cast
	c.until = time.Now().Add(watchFor)
	if !c.on {
		c.on = true
		go br.startCast()
	}
	out.Open, out.URL, out.N = true, c.url, c.n
	if c.n != after {
		out.Image = c.image
	}
	return out
}

// Addresses are those of the web apps the AI has running.
func (l *Live) Addresses() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
	for _, a := range l.apps {
		if a.url != "" && !a.exited() {
			out = append(out, a.url)
		}
	}
	return out
}

func (b *browser) startCast() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	params := map[string]any{"format": "jpeg", "quality": 70, "maxWidth": pageWidth, "maxHeight": pageHeight}
	if b.call(ctx, "Page.startScreencast", params, nil) != nil {
		b.mu.Lock()
		b.cast.on = false
		b.mu.Unlock()
	}
}

// frame keeps a picture the browser sent. The browser waits for an answer
// before it sends the next one, which sets the pace.
func (b *browser) frame(params json.RawMessage) {
	var p struct {
		Data      string `json:"data"`
		SessionID int    `json:"sessionId"`
	}
	if json.Unmarshal(params, &p) != nil || p.Data == "" {
		return
	}
	b.mu.Lock()
	b.cast.image = "data:image/jpeg;base64," + p.Data
	b.cast.n++
	watched := time.Now().Before(b.cast.until)
	if !watched {
		b.cast.on = false
	}
	b.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if !watched {
			_ = b.call(ctx, "Page.stopScreencast", nil, nil)
			return
		}
		select {
		case <-time.After(watchEvery):
		case <-b.closed:
			return
		}
		_ = b.call(ctx, "Page.screencastFrameAck", map[string]any{"sessionId": p.SessionID}, nil)
	}()
}
