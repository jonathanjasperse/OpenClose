package coding

// A web app the AI started stays up when its reply ends, so that the address
// it gave the user works. It goes on in its copy of the project, which is kept
// up to date with the project meanwhile, until the user stops it, removes the
// project, deletes the chat or closes OpenClose. The next reply in the chat
// finds it still running. Everything else a reply had open ends with it.

import (
	"net"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// keepFresh is how often the copy behind a kept app takes over what changed in
// the project. On a big project it waits longer, so that looking for changes
// takes a small part of the time.
const keepFresh = 3 * time.Second

// Rest is called when the reply ends. It closes everything but the web apps
// that are running, and says whether there are any.
func (l *Live) Rest() bool {
	l.mu.Lock()
	if l.closed {
		defer l.mu.Unlock()
		return len(l.apps) > 0
	}
	if l.leave {
		l.mu.Unlock()
		l.Close()
		return false
	}
	l.closed, l.shot = true, ""
	br, rp := l.browser, l.reaper
	l.browser, l.reaper = nil, nil
	closePhone := l.letGoPhone()
	var ended []*app
	for project, a := range l.apps {
		if a.url == "" || a.exited() {
			ended = append(ended, a)
			delete(l.apps, project)
		}
	}
	if l.last != nil && l.apps[l.last.project] != l.last {
		l.last = nil
		for _, a := range l.apps {
			l.last = a
		}
	}
	var gone []*box
	for project, b := range l.copies {
		if l.apps[project] == nil {
			gone = append(gone, b)
			delete(l.copies, project)
		} else if b.gate != nil {
			b.gate.close() // nothing downloads packages between replies
			b.gate = nil
		}
	}
	d, left := l.desk, len(l.apps) > 0
	if left {
		l.resting, l.rested = make(chan struct{}), make(chan struct{})
		go l.keep(l.resting, l.rested)
	} else {
		l.desk = nil
	}
	l.mu.Unlock()

	if br != nil {
		br.close()
	}
	if rp != nil {
		rp.stop()
	}
	closePhone()
	for _, a := range ended {
		a.stop()
	}
	if !left {
		d.close()
	}
	for _, b := range gone {
		b.remove()
	}
	return left
}

// Wake is called when the chat's next reply starts, which takes over the apps
// that are still running.
func (l *Live) Wake() {
	l.wait()
	l.mu.Lock()
	l.closed, l.stale = false, false
	l.mu.Unlock()
}

// wait ends the work done between replies.
func (l *Live) wait() {
	l.mu.Lock()
	stop, done := l.resting, l.rested
	l.resting, l.rested = nil, nil
	l.mu.Unlock()
	if stop != nil {
		close(stop)
		<-done
	}
}

// End closes everything for good: now between replies, and otherwise as soon
// as the reply being written has ended.
func (l *Live) End() {
	l.mu.Lock()
	l.leave = true
	closed := l.closed
	l.mu.Unlock()
	if closed {
		l.Close()
	}
}

// keep looks after the kept apps until stop is closed.
func (l *Live) keep(stop, done chan struct{}) {
	defer close(done)
	pause := keepFresh
	for {
		select {
		case <-stop:
			return
		case <-time.After(pause):
		}
		started := time.Now()
		l.mu.Lock()
		copies := map[string]*box{}
		var gone []*box
		for project, b := range l.copies {
			if a := l.apps[project]; a == nil || a.exited() {
				gone = append(gone, b)
				delete(l.copies, project)
				delete(l.apps, project)
				if a != nil && a == l.last {
					l.last = nil
				}
				continue
			}
			copies[project] = b
		}
		l.mu.Unlock()
		for _, b := range gone {
			b.remove()
		}
		for project, b := range copies {
			_ = os.Chtimes(b.root, started, started) // see sweepRuns
			if dir, err := Directory(project); err == nil {
				_ = b.refresh(dir)
			}
		}
		pause = max(keepFresh, 20*time.Since(started))
	}
}

// Running is a web app of the AI's that is up.
type Running struct{ URL, Command, Where string }

// Running lists the web apps the AI has running.
func (l *Live) Running() []Running {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []Running
	for _, a := range l.apps {
		if a.url != "" && !a.exited() {
			out = append(out, Running{a.url, a.command, a.box.name})
		}
	}
	slices.SortFunc(out, func(a, b Running) int { return strings.Compare(a.URL, b.URL) })
	return out
}

// StopAt stops the AI's app at an address, if it has one there.
func (l *Live) StopAt(address string) bool {
	a := l.appAt(address)
	if a != nil {
		a.stop()
	}
	return a != nil
}

// StopProject stops the app kept from a project, when no reply is using it.
func (l *Live) StopProject(project string) {
	l.mu.Lock()
	a := l.apps[project]
	if !l.closed {
		a = nil
	}
	l.mu.Unlock()
	if a != nil {
		a.stop()
	}
}

// portFor gives an app that is started again the port it had, so that the
// address the user was given still works, and a free one otherwise.
func portFor(old *app) int {
	if old != nil && old.url != "" {
		if u, err := url.Parse(old.url); err == nil {
			if n, _ := strconv.Atoi(u.Port()); n > 0 && !answers(old.url) {
				if ln, err := net.Listen("tcp", "127.0.0.1:"+u.Port()); err == nil {
					ln.Close()
					return n
				}
			}
		}
	}
	return freePort()
}

// portTaken explains an app that stopped because something else has its port.
func portTaken(output string) string {
	low := strings.ToLower(output)
	for _, sign := range []string{"eaddrinuse", "address already in use", "address in use", "only one usage of each socket address", "winerror 10048", "port is already allocated"} {
		if strings.Contains(low, sign) {
			return " Something else on this computer already uses its port, perhaps an app from another chat. Start it on another port: the PORT variable holds a free one."
		}
	}
	return ""
}
