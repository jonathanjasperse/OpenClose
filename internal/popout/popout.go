// Package popout is the link between OpenClose and the separate windows it
// opens for a chat, a terminal or the browser. Wails gives each process one
// window, so each of those is a second copy of the app that holds nothing
// itself: it asks this one for everything. They talk over the pipes a program
// is started with, one line of JSON each, so nothing touches the network and
// no other program can listen in. When either side goes away the pipe ends,
// and the other notices.
package popout

import (
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"sync"
)

var errClosed = errors.New("OpenClose has closed. Open it again to go on.")

// line is one message. A call has an ID and a name, its answer the same ID,
// and an event only a name.
type line struct {
	ID     int               `json:"id,omitempty"`
	Call   string            `json:"call,omitempty"`
	Args   []json.RawMessage `json:"args,omitempty"`
	Result json.RawMessage   `json:"result,omitempty"`
	Error  string            `json:"error,omitempty"`
	Event  string            `json:"event,omitempty"`
	Data   json.RawMessage   `json:"data,omitempty"`
}

// Conn is one end of the link.
type Conn struct {
	// Answer does what the other side calls for. Each call runs on its own,
	// since some wait for a long time.
	Answer func(name string, args []json.RawMessage) (any, error)
	// Event gets what the other side tells, in the order it was told.
	Event func(name string, data json.RawMessage)

	mu      sync.Mutex
	more    *sync.Cond // something to send, or closed
	out     []line
	waiting map[int]chan line
	last    int
	closed  bool
}

// Run carries messages until the other side goes away.
func (c *Conn) Run(r io.Reader, w io.WriteCloser) {
	c.mu.Lock()
	c.ready()
	c.mu.Unlock()
	go c.send(w)
	in := json.NewDecoder(r)
	for {
		var m line
		if in.Decode(&m) != nil {
			break
		}
		switch {
		case m.Call != "":
			go c.answer(m)
		case m.Event != "":
			if c.Event != nil {
				c.Event(m.Event, m.Data)
			}
		default:
			c.mu.Lock()
			ch := c.waiting[m.ID]
			delete(c.waiting, m.ID)
			c.mu.Unlock()
			if ch != nil {
				ch <- m
			}
		}
	}
	c.Close()
}

func (c *Conn) ready() {
	if c.more == nil {
		c.more = sync.NewCond(&c.mu)
		c.waiting = map[int]chan line{}
	}
}

// send writes what is queued. Nothing that queues a message waits for it, so
// a window that is slow to read never holds up a reply.
func (c *Conn) send(w io.WriteCloser) {
	defer w.Close()
	enc := json.NewEncoder(w)
	for {
		c.mu.Lock()
		for len(c.out) == 0 && !c.closed {
			c.more.Wait()
		}
		next := c.out
		c.out = nil
		closed := c.closed
		c.mu.Unlock()
		for _, m := range next {
			if enc.Encode(m) != nil {
				c.Close()
				return
			}
		}
		if closed {
			return
		}
	}
}

func (c *Conn) queue(m line) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ready()
	if c.closed {
		return errClosed
	}
	c.out = append(c.out, m)
	c.more.Signal()
	return nil
}

func (c *Conn) answer(m line) {
	back := line{ID: m.ID}
	var v any
	err := errors.New("unknown request")
	if c.Answer != nil {
		v, err = c.Answer(m.Call, m.Args)
	}
	if err == nil {
		back.Result, err = json.Marshal(v)
	}
	if err != nil {
		back.Error = err.Error()
	}
	_ = c.queue(back)
}

// Call asks the other side for something and waits for it.
func (c *Conn) Call(name string, args ...any) (json.RawMessage, error) {
	raw := make([]json.RawMessage, len(args))
	for i, a := range args {
		b, err := json.Marshal(a)
		if err != nil {
			return nil, err
		}
		raw[i] = b
	}
	ch := make(chan line, 1)
	c.mu.Lock()
	c.ready()
	if c.closed {
		c.mu.Unlock()
		return nil, errClosed
	}
	c.last++
	id := c.last
	c.waiting[id] = ch
	c.mu.Unlock()
	if err := c.queue(line{ID: id, Call: name, Args: raw}); err != nil {
		return nil, err
	}
	m, ok := <-ch
	if !ok {
		return nil, errClosed
	}
	if m.Error != "" {
		return nil, errors.New(m.Error)
	}
	return m.Result, nil
}

// Emit tells the other side something, without waiting.
func (c *Conn) Emit(name string, data any) {
	if b, err := json.Marshal(data); err == nil {
		_ = c.queue(line{Event: name, Data: b})
	}
}

// Close ends the link once what is queued has been sent.
func (c *Conn) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ready()
	if c.closed {
		return
	}
	c.closed = true
	for id, ch := range c.waiting {
		close(ch)
		delete(c.waiting, id)
	}
	c.more.Broadcast()
}

// Do calls an exported method of target by its name, the way Wails does for
// the page in the main window.
func Do(target any, name string, args []json.RawMessage) (any, error) {
	m := reflect.ValueOf(target).MethodByName(name)
	if !m.IsValid() || m.Type().NumIn() != len(args) {
		return nil, errors.New("unknown request: " + name)
	}
	in := make([]reflect.Value, len(args))
	for i, raw := range args {
		v := reflect.New(m.Type().In(i))
		if err := json.Unmarshal(raw, v.Interface()); err != nil {
			return nil, err
		}
		in[i] = v.Elem()
	}
	var result any
	for _, v := range m.Call(in) {
		if v.Type() == reflect.TypeFor[error]() {
			if err, _ := v.Interface().(error); err != nil {
				return nil, err
			}
		} else {
			result = v.Interface()
		}
	}
	return result, nil
}
