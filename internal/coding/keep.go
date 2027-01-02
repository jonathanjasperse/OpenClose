package coding

// What stays when a reply ends. A web app the AI started stays up, so that the
// address it gave the user works. It goes on in its copy of the project, which
// is kept up to date with the project meanwhile, until the user stops it,
// removes the project, deletes the chat or closes OpenClose. The next reply in
// the chat finds it still running.
//
// The copies themselves stay too, without programs, for the next reply to go
// on in. When each reply started with a new one, "just take a screenshot" after
// a stopped reply meant building everything again, without the files that only
// the copy had. They can be big, so only the chats used last keep theirs.
// Everything else a reply had open ends with it.

import (
	"net"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// keepFresh is how often the copy behind a kept app takes over what changed in
// the project. On a big project it waits longer, so that looking for changes
// takes a small part of the time.
const keepFresh = 3 * time.Second

// maxIdle is how many chats keep the copies nothing runs in.
const maxIdle = 3

// idle are the chats that do, the one used last at the end.
var idle struct {
	sync.Mutex
	lives []*Live
}

// setIdle adds a chat whose reply ended to those, and deletes the copies of the
// one that has waited longest if there are too many now. Without keeps, it takes
// the chat off the list.
func (l *Live) setIdle(keeps bool) {
	idle.Lock()
	idle.lives = slices.DeleteFunc(idle.lives, func(o *Live) bool { return o == l })
	var old []*Live
	if keeps {
		idle.lives = append(idle.lives, l)
		n := max(0, len(idle.lives)-maxIdle)
		old, idle.lives = slices.Clone(idle.lives[:n]), slices.Clone(idle.lives[n:])
	}
	idle.Unlock()
	for _, o := range old {
		o.dropIdle()
	}
}

// dropIdle deletes the copies nothing runs in, unless a reply is being written.
// It says whether there were any.
func (l *Live) dropIdle() bool {
	l.mu.Lock()
	var gone []*box
	if l.closed {
		for project, b := range l.copies {
			if l.apps[project] == nil {
				gone = append(gone, b)
				delete(l.copies, project)
			}
		}
	}
	l.mu.Unlock()
	for _, b := range gone {
		b.remove()
	}
	return len(gone) > 0
}

// dropAllIdle does so for every chat, when the computer is out of space.
func dropAllIdle() bool {
	idle.Lock()
	lives := idle.lives
	idle.lives = nil
	idle.Unlock()
	dropped := false
	for _, l := range lives {
		dropped = l.dropIdle() || dropped
	}
	return dropped
}

// Rest is called when the reply ends. It closes everything but the web apps
// that are running, and says whether those or any copies stay.
func (l *Live) Rest() bool {
	l.mu.Lock()
	if l.closed {
		defer l.mu.Unlock()
		return len(l.apps) > 0 || len(l.copies) > 0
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
		// The user may have removed the project while the reply was written.
		if _, err := Directory(project); err != nil && l.apps[project] == nil {
			gone = append(gone, b)
			delete(l.copies, project)
			continue
		}
		b.rested = true
		if b.gate != nil {
			b.gate.close() // nothing downloads packages between replies
			b.gate = nil
		}
	}
	d, left, keeps := l.desk, len(l.apps) > 0, len(l.copies) > 0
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
	l.setIdle(keeps)
	return keeps
}

// Wake is called when the chat's next reply starts, which takes over the apps
// that are still running and the copies.
func (l *Live) Wake() {
	l.wait()
	l.setIdle(false)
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

// keep looks after the kept apps until stop is closed or none is left.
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
		ended := false
		for project, b := range l.copies {
			a := l.apps[project]
			if a != nil && !a.exited() {
				copies[project] = b
				continue
			}
			delete(l.apps, project)
			if a != nil {
				ended = true
				if a == l.last {
					l.last = nil
				}
			}
			if b.unwanted {
				gone = append(gone, b)
				delete(l.copies, project)
			}
		}
		keeps := len(l.copies) > 0
		l.mu.Unlock()
		for _, b := range gone {
			b.remove()
		}
		if ended { // its copy is one that nothing runs in now
			l.setIdle(keeps)
		}
		if len(copies) == 0 {
			return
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

// StopProject stops the app kept from a project and deletes the copy, when no
// reply is using them.
func (l *Live) StopProject(project string) {
	l.mu.Lock()
	a, b := l.apps[project], l.copies[project]
	switch {
	case !l.closed:
		a, b = nil, nil
	case a != nil && b != nil: // keep may be at work in it, so that deletes it
		b.unwanted, b = true, nil
	default:
		delete(l.copies, project)
	}
	l.mu.Unlock()
	if a != nil {
		a.stop()
	}
	if b != nil {
		b.remove()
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
