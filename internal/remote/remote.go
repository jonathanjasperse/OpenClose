// Package remote writes replies with AI models that don't run on this computer:
// on a server of the user's own, such as a computer with better graphics cards,
// or at an online service the user has a key for.
//
// It is off until the user turns it on in Settings. Only the user can add,
// change or remove a connection, and only on this computer: neither the AI nor
// the phone has a way to it. A key is sealed for the address it was typed in
// for (internal/seal), so it can't be sent anywhere else, and the page never
// gets it back.
//
// Only the model runs elsewhere. Tools, files, commands and the undo history
// stay on this computer, and what the model needs of them goes along with the
// conversation.
package remote

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"openclose/internal/llama"
	"openclose/internal/paths"
	"openclose/internal/seal"
)

// Most is how many replies are written at once over one connection. A server
// that says it takes fewer gets fewer, and the others wait their turn.
const Most = 4

// Model is one a connection offers.
type Model struct {
	ID      string `json:"id"` // what the service calls it
	Name    string `json:"name"`
	Context int    `json:"context"` // tokens it can hold, 0 if nobody says
	Output  int    `json:"output,omitempty"`
	Vision  bool   `json:"vision,omitempty"`
	NoTools bool   `json:"noTools,omitempty"`
	Shown   bool   `json:"shown"` // in the model menu

	// How it is spoken to.
	Efforts  []string `json:"efforts,omitempty"`  // thinking levels it takes, lightest first
	Thinking []string `json:"thinking,omitempty"` // ways its thinking can be set
	Engine   string   `json:"engine,omitempty"`   // llamaCpp, which takes more settings
}

// Connection is a server or a service, as the page sees it.
type Connection struct {
	ID      string  `json:"id"`
	Kind    string  `json:"kind"` // see makers
	Name    string  `json:"name"`
	Address string  `json:"address"`
	HasKey  bool    `json:"hasKey"`
	Slots   int     `json:"slots,omitempty"` // replies the server takes at once, 0 if it doesn't say
	Models  []Model `json:"models"`
}

// saved is what is kept on disk.
type saved struct {
	Connection
	Sealed []byte `json:"sealed,omitempty"`
}

// Set holds the connections.
type Set struct {
	// On says whether the user has switched this on in Settings.
	On func() bool
	// OnChange hears that a connection was added, changed or removed.
	OnChange func()

	http *http.Client

	mu      sync.Mutex
	list    []saved
	using   map[string]int             // replies being written over each connection
	changed chan struct{}              // closed when one ends
	without map[string]map[string]bool // what a model turned out not to take
}

// In the chats folder, so Delete my data removes it with the chats. The Mac's
// Keychain needs Clear as well.
func file() string { return filepath.Join(paths.ChatsDir(), "ai-services.json") }

func Open() *Set {
	s := &Set{http: newClient(), using: map[string]int{}, changed: make(chan struct{}), without: map[string]map[string]bool{}}
	if b, err := os.ReadFile(file()); err == nil {
		_ = json.Unmarshal(b, &s.list)
	}
	return s
}

func (s *Set) saveLocked() error {
	b, err := json.MarshalIndent(s.list, "", " ")
	if err == nil {
		err = os.WriteFile(file(), b, 0o600)
	}
	if err != nil {
		return errors.New("This couldn't be saved. Check your computer's free space and try again.")
	}
	return nil
}

func (s *Set) tell() {
	if s.OnChange != nil {
		s.OnChange()
	}
}

// List is every connection, without its key.
func (s *Set) List() []Connection {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Connection{}
	for _, c := range s.list {
		c.Models = slices.Clone(c.Models)
		out = append(out, c.Connection)
	}
	return out
}

// sealName is what a key is sealed for. With another address it doesn't open.
func sealName(c Connection) string { return c.ID + " " + c.Address }

// Draft is a connection the user typed in. Key is empty when an existing one
// keeps the key it has.
type Draft struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Address string `json:"address"`
	Key     string `json:"key"`
	Context int    `json:"context"` // for a server that doesn't say, or 0
}

// Save asks the server or service which models it has, and keeps the connection
// if that works. So a wrong address or key shows at once, not in a chat.
func (s *Set) Save(ctx context.Context, d Draft) (Connection, error) {
	m, ok := makerOf(d.Kind)
	if !ok {
		return Connection{}, errors.New("Choose a service from the list.")
	}
	c := Connection{ID: d.ID, Kind: d.Kind, Name: strings.TrimSpace(d.Name), Address: m.Address}
	if m.Address == "" {
		var err error
		if c.Address, err = cleanAddress(d.Address); err != nil {
			return c, err
		}
	}
	key := strings.TrimSpace(d.Key)
	if strings.ContainsAny(key, "\"\\\r\n\t ") {
		return c, errors.New("This key has a space or another character that keys don't have. Copy it again and paste only the key.")
	}
	var before *saved
	if d.ID != "" {
		if before = s.find(d.ID); before == nil || before.Kind != d.Kind {
			return c, errors.New("This connection is gone. Add it again.")
		}
		if key == "" && before.HasKey {
			// The key was given for the old address and doesn't go to a new one.
			if before.Address != c.Address {
				return c, errors.New("The address is a new one, so paste the key again.")
			}
			var err error
			if key, err = s.key(*before); err != nil {
				return c, err
			}
		}
	}
	if key == "" && m.NeedsKey {
		return c, errors.New("Paste your key first. You make one on the service's own website.")
	}
	found, err := s.look(ctx, m, c.Address, key)
	if err != nil {
		return c, err
	}
	c.Address, c.Slots, c.Models = found.address, found.slots, found.models
	if d.Context > 0 {
		for i := range c.Models {
			if c.Models[i].Context == 0 {
				c.Models[i].Context = min(max(d.Context, 4096), 1<<20)
			}
		}
	}
	if c.Name == "" {
		c.Name = m.Name
	}
	if before != nil {
		// What the user chose stays as it is.
		for i := range c.Models {
			for _, old := range before.Models {
				if old.ID == c.Models[i].ID {
					c.Models[i].Shown = old.Shown
					if c.Models[i].Context == 0 {
						c.Models[i].Context = old.Context
					}
				}
			}
		}
	} else {
		c.ID = newID()
	}
	c.HasKey = key != ""
	kept := saved{Connection: c}
	if c.HasKey {
		if kept.Sealed, err = seal.Seal(seal.Remote, sealName(c), key); err != nil {
			return c, errors.New("The key couldn't be stored safely on this computer, so nothing was saved. Try again.")
		}
	}
	s.mu.Lock()
	list := slices.Clone(s.list)
	at := slices.IndexFunc(s.list, func(o saved) bool { return o.ID == c.ID })
	if at >= 0 {
		s.list[at] = kept
	} else {
		s.list = append(s.list, kept)
	}
	if err = s.saveLocked(); err != nil {
		s.list = list
	}
	s.mu.Unlock()
	if err != nil {
		if before == nil && kept.HasKey {
			seal.Forget(seal.Remote, sealName(c))
		}
		return c, err
	}
	if before != nil && before.HasKey && (!kept.HasKey || sealName(before.Connection) != sealName(c)) {
		seal.Forget(seal.Remote, sealName(before.Connection))
	}
	s.tell()
	return c, nil
}

// Show says which models of a connection the model menu lists.
func (s *Set) Show(id string, models []string) error {
	s.mu.Lock()
	at := slices.IndexFunc(s.list, func(o saved) bool { return o.ID == id })
	if at < 0 {
		s.mu.Unlock()
		return errors.New("This connection is gone. Add it again.")
	}
	all := slices.Clone(s.list[at].Models)
	for i := range all {
		all[i].Shown = slices.Contains(models, all[i].ID)
	}
	s.list[at].Models = all
	err := s.saveLocked()
	s.mu.Unlock()
	s.tell()
	return err
}

// Remove forgets a connection and its key.
func (s *Set) Remove(id string) error {
	s.mu.Lock()
	var err error
	if at := slices.IndexFunc(s.list, func(o saved) bool { return o.ID == id }); at >= 0 {
		seal.Forget(seal.Remote, sealName(s.list[at].Connection))
		s.list = slices.Delete(slices.Clone(s.list), at, at+1)
		err = s.saveLocked()
	}
	s.mu.Unlock()
	s.tell()
	return err
}

// Clear forgets every connection and key, for Delete my data.
func (s *Set) Clear() error {
	s.mu.Lock()
	for _, c := range s.list {
		seal.Forget(seal.Remote, sealName(c.Connection))
	}
	s.list = nil
	err := os.Remove(file())
	s.mu.Unlock()
	s.tell()
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New("Couldn't forget your AI services. Close any program using OpenClose's files and try again.")
	}
	return nil
}

func (s *Set) find(id string) *saved {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.list {
		if c.ID == id {
			return &c
		}
	}
	return nil
}

func (s *Set) key(c saved) (string, error) {
	if !c.HasKey {
		return "", nil
	}
	key, err := seal.Open(seal.Remote, sealName(c.Connection), c.Sealed)
	if err != nil {
		return "", errors.New("Your key for " + c.Name + " can't be read any more. Paste it again in Settings, under AI models elsewhere.")
	}
	return key, nil
}

// ---- Choosing one

// Models elsewhere are named by their connection and by what the service calls
// them, so that no model on this computer can have the same name.
const prefix = "remote:"

func ModelID(connection, model string) string { return prefix + connection + ":" + model }

// Is reports whether a model runs somewhere else.
func Is(modelID string) bool { return strings.HasPrefix(modelID, prefix) }

// Choice is a model as the model menu shows it.
type Choice struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Where   string `json:"where"` // the name of the server or service
	Own     bool   `json:"own"`   // the user's own server, not an online service
	Context int    `json:"context"`
	Vision  bool   `json:"vision"`
}

// Choices are the models in the model menu, or none while this is off.
func (s *Set) Choices() []Choice {
	out := []Choice{}
	if s.On == nil || !s.On() {
		return out
	}
	for _, c := range s.List() {
		for _, m := range c.Models {
			if m.Shown {
				w := writer{maker: makers[c.Kind], model: m}
				out = append(out, Choice{ID: ModelID(c.ID, m.ID), Name: m.Name, Where: c.Name, Own: c.Kind == Server, Context: w.NCtx(), Vision: m.Vision})
			}
		}
	}
	return out
}

var (
	errOff  = errors.New("AI models elsewhere are switched off. Turn them on in Settings, or choose a model on this computer.")
	errGone = errors.New("This model's server or service was removed from OpenClose. Choose another model.")
)

// Use gives a reply the model it is written with, until done is called. When
// the connection is busy with as many replies as it takes, it waits, after
// calling waiting once so the user can be told.
func (s *Set) Use(ctx context.Context, modelID string, waiting func()) (w llama.Writer, done func(), err error) {
	c, m, err := s.pick(modelID)
	if err != nil {
		return nil, nil, err
	}
	key, err := s.key(c)
	if err != nil {
		return nil, nil, err
	}
	most := Most
	if c.Slots > 0 {
		most = min(most, c.Slots)
	}
	for {
		s.mu.Lock()
		if s.using[c.ID] < most {
			s.using[c.ID]++
			s.mu.Unlock()
			break
		}
		changed := s.changed
		s.mu.Unlock()
		if waiting != nil {
			waiting()
			waiting = nil
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		}
	}
	var once sync.Once
	done = func() {
		once.Do(func() {
			s.mu.Lock()
			s.using[c.ID]--
			close(s.changed)
			s.changed = make(chan struct{})
			s.mu.Unlock()
		})
	}
	return &writer{set: s, maker: makers[c.Kind], conn: c.Connection, model: m, key: key, id: modelID}, done, nil
}

func (s *Set) pick(modelID string) (saved, Model, error) {
	if s.On == nil || !s.On() {
		return saved{}, Model{}, errOff
	}
	connection, model, _ := strings.Cut(strings.TrimPrefix(modelID, prefix), ":")
	c := s.find(connection)
	if c == nil {
		return saved{}, Model{}, errGone
	}
	for _, m := range c.Models {
		if m.ID == model {
			return *c, m, nil
		}
	}
	return saved{}, Model{}, errGone
}

// Has reports whether a model can be chosen now.
func (s *Set) Has(modelID string) bool {
	_, m, err := s.pick(modelID)
	return err == nil && m.Shown
}
