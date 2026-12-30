// Package download fetches model files with resume support and progress.
package download

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

type Item struct {
	URL  string
	Dest string
	Size int64 // expected size, 0 if unknown
	// SHA256 is the checksum of a file that isn't a model. A download with
	// another one is thrown away.
	SHA256 string
	// SHA1 is the same for a file whose publisher gives only that, as Google
	// does for the Android tools.
	SHA1 string
	// Extra is a file the rest is useful without. If it can't be downloaded,
	// the others still count as done.
	Extra bool
}

type Progress struct {
	ID         string  `json:"id"`
	Done       int64   `json:"done"`
	Total      int64   `json:"total"`
	BytesPerS  float64 `json:"bytesPerSec"`
	State      string  `json:"state"` // downloading, verifying, done, error, canceled
	Error      string  `json:"error,omitempty"`
	SecondsETA float64 `json:"eta"`
}

type Manager struct {
	mu      sync.Mutex
	active  map[string]context.CancelFunc
	client  *http.Client
	OnEvent func(Progress)
	sending atomic.Bool // a progress update is on its way to the window
}

func NewManager() *Manager {
	return &Manager{
		active: map[string]context.CancelFunc{},
		client: &http.Client{Transport: &http.Transport{
			Proxy:               http.ProxyFromEnvironment,
			MaxIdleConnsPerHost: 4,
			ForceAttemptHTTP2:   true,
		}},
	}
}

func (m *Manager) Active(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.active[id]
	return ok
}

func (m *Manager) Cancel(id string) {
	m.mu.Lock()
	if c, ok := m.active[id]; ok {
		c()
	}
	m.mu.Unlock()
}

// Start downloads all items in the background and reports progress for id.
func (m *Manager) Start(id string, items []Item, onDone func(error)) error {
	m.mu.Lock()
	if _, ok := m.active[id]; ok {
		m.mu.Unlock()
		return errors.New("already downloading")
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.active[id] = cancel
	m.mu.Unlock()

	go func() {
		err := m.run(ctx, id, items)
		m.mu.Lock()
		delete(m.active, id)
		m.mu.Unlock()
		p := Progress{ID: id, State: "done"}
		if err != nil {
			if errors.Is(err, context.Canceled) {
				p.State = "canceled"
			} else {
				p.State = "error"
				p.Error = friendly(err)
			}
		}
		m.emit(p)
		if onDone != nil {
			onDone(err)
		}
	}()
	return nil
}

// emit reports progress without ever making the download wait: delivering
// an event to the window can take a while when the interface is busy (e.g.
// drawing a streaming reply), and waiting for it stalled downloads to a crawl.
// If the previous update is still being delivered, this one is skipped — the
// next one carries newer numbers anyway. Final states are always delivered.
func (m *Manager) emit(p Progress) {
	if m.OnEvent == nil {
		return
	}
	if p.State != "downloading" {
		m.OnEvent(p)
		return
	}
	if !m.sending.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer m.sending.Store(false)
		m.OnEvent(p)
	}()
}

func (m *Manager) run(ctx context.Context, id string, items []Item) error {
	var total int64
	for _, it := range items {
		total += it.Size
	}
	var doneBefore int64
	start := time.Now()
	var startBytes int64 = -1
	lastEmit := time.Time{}

	for _, it := range items {
		if st, err := os.Stat(it.Dest); err == nil && it.Size > 0 && st.Size() == it.Size {
			doneBefore += it.Size
			continue
		}
		base := doneBefore
		err := m.fetch(ctx, it, func(n int64) {
			done := base + n
			if startBytes < 0 {
				startBytes = done
				start = time.Now()
			}
			if time.Since(lastEmit) < 250*time.Millisecond {
				return
			}
			lastEmit = time.Now()
			el := time.Since(start).Seconds()
			speed := 0.0
			if el > 0.5 {
				speed = float64(done-startBytes) / el
			}
			eta := 0.0
			if speed > 0 {
				eta = float64(total-done) / speed
			}
			m.emit(Progress{ID: id, Done: done, Total: total, BytesPerS: speed, State: "downloading", SecondsETA: eta})
		})
		if err != nil && (!it.Extra || ctx.Err() != nil) {
			return err
		}
		doneBefore += it.Size
	}
	return nil
}

func (m *Manager) fetch(ctx context.Context, it Item, progress func(int64)) error {
	if err := os.MkdirAll(filepath.Dir(it.Dest), 0o755); err != nil {
		return err
	}
	part := it.Dest + ".part"
	var attempt int
	for {
		err := m.fetchOnce(ctx, it, part, progress)
		if err == nil {
			break
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		attempt++
		if attempt >= 6 {
			return err
		}
		// Network hiccup: wait and resume where we left off.
		select {
		case <-time.After(time.Duration(attempt*2) * time.Second):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if it.Size > 0 {
		st, err := os.Stat(part)
		if err != nil {
			return err
		}
		if st.Size() != it.Size {
			os.Remove(part)
			return fmt.Errorf("download incomplete (%d of %d bytes)", st.Size(), it.Size)
		}
	}
	check := checkGGUF
	switch {
	case it.SHA256 != "":
		check = func(path string) error { return checkSum(path, it.SHA256, sha256.New()) }
	case it.SHA1 != "":
		check = func(path string) error { return checkSum(path, it.SHA1, sha1.New()) }
	}
	if err := check(part); err != nil {
		os.Remove(part)
		return err
	}
	return os.Rename(part, it.Dest)
}

func (m *Manager) fetchOnce(ctx context.Context, it Item, part string, progress func(int64)) error {
	f, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	have, _ := f.Seek(0, io.SeekEnd)
	if it.Size > 0 && have >= it.Size {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, it.URL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "OpenClose/1.0")
	if have > 0 {
		req.Header.Set("Range", "bytes="+strconv.FormatInt(have, 10)+"-")
	}
	resp, err := m.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		if have > 0 { // server ignored the range: start over
			if err := f.Truncate(0); err != nil {
				return err
			}
			if _, err := f.Seek(0, io.SeekStart); err != nil {
				return err
			}
			have = 0
		}
	case http.StatusPartialContent:
	case http.StatusRequestedRangeNotSatisfiable:
		return nil
	default:
		return fmt.Errorf("server answered %s", resp.Status)
	}
	buf := make([]byte, 1<<20)
	n := have
	for {
		k, rerr := resp.Body.Read(buf)
		if k > 0 {
			if _, werr := f.Write(buf[:k]); werr != nil {
				return werr
			}
			n += int64(k)
			progress(n)
		}
		if rerr == io.EOF {
			return nil
		}
		if rerr != nil {
			return rerr
		}
	}
}

func checkSum(path, want string, h hash.Hash) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != want {
		return errors.New("the downloaded file isn't the one that was expected. Try again.")
	}
	return nil
}

func checkGGUF(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	magic := make([]byte, 4)
	if _, err := io.ReadFull(f, magic); err != nil {
		return errors.New("downloaded file is empty")
	}
	if string(magic) != "GGUF" {
		return errors.New("downloaded file is not a valid model")
	}
	return nil
}

func friendly(err error) string {
	var de interface{ Timeout() bool }
	if errors.As(err, &de) && de.Timeout() {
		return "The connection timed out. Check your internet and try again."
	}
	msg := err.Error()
	if len(msg) > 160 {
		msg = msg[:160]
	}
	return "Download stopped: " + msg
}
