package chat

import (
	"context"
	"errors"
	"sync"

	"openclose/internal/llama"
	"openclose/internal/remote"
	"openclose/internal/store"
)

// brain is the model one reply is written with, from its first word to its
// title. Replies can be written side by side by different ones: by the model
// loaded on this computer, and by others that run elsewhere (internal/remote).
type brain struct {
	llama.Writer
	id     string // the model
	away   bool   // it doesn't run on this computer
	speeds *speeds
}

// speeds is how fast each model was seen to read, in tokens a second. Those on
// this computer share one, since only one is loaded at a time.
type speeds struct {
	mu sync.Mutex
	of map[string]float64
}

const (
	slowRead = 250  // a modest processor, until it is measured
	awayRead = 2000 // a server or a service, which rarely says
	// mostFile is how much of the files in a message goes to a model elsewhere.
	// It is sent, and at a service paid for, again with every later message.
	mostFile = 60_000
)

func (b *brain) name() string {
	if b.away {
		return b.id
	}
	return ""
}

// readIn is about how many tokens the model reads in that time.
func (b *brain) readIn(seconds float64) int {
	b.speeds.mu.Lock()
	tps := b.speeds.of[b.name()]
	b.speeds.mu.Unlock()
	if tps <= 0 {
		if tps = slowRead; b.away {
			tps = awayRead
		}
	}
	return int(tps * seconds)
}

// readSpeed remembers how fast the model read, if it read enough to tell.
func (b *brain) readSpeed(res llama.Result) {
	if res.PromptPerSec > 0 {
		b.speeds.mu.Lock()
		defer b.speeds.mu.Unlock()
		if b.speeds.of == nil {
			b.speeds.of = map[string]float64{}
		}
		b.speeds.of[b.name()] = res.PromptPerSec
	}
}

// readingBudget is how many tokens of extra material (web pages) fit into
// about `seconds` of reading, within what the model can hold.
func (b *brain) readingBudget(nCtx int, seconds float64) int {
	return max(1200, min(b.readIn(seconds), nCtx*28/100))
}

// fileBudget is how many tokens of attached files go with a message: up to 45%
// of what the model can keep in mind, as far as it can read that in about three
// minutes. A slow computer still reads what fits in 45% of 32K.
func (b *brain) fileBudget(nCtx int) int {
	n := min(nCtx*45/100, max(14700, b.readIn(180)))
	if b.away {
		n = min(n, mostFile)
	}
	return n
}

// notesBudget is how many tokens of a chat are read to condense it. That may
// take four minutes in all, so reading gets two and a half.
func (b *brain) notesBudget(nCtx int) int {
	return min(nCtx*55/100, max(4000, b.readIn(150)))
}

// here is the model loaded on this computer.
func (s *Service) here(id string) *brain {
	return &brain{Writer: s.LLM, id: id, speeds: &s.speeds}
}

var errNoServices = errors.New("This model isn't available any more. Choose another one.")

// think gives a reply its model, until done is called: the one it asks for, or
// the one the user chose last. It calls waiting if other replies have to end
// first.
func (s *Service) think(ctx context.Context, id string, waiting func()) (b *brain, done func(), err error) {
	if id == "" {
		id = s.Store.Settings().DefaultModel
	}
	if !remote.Is(id) {
		if id, done, err = s.EnsureModel(ctx, id, waiting); err != nil {
			return nil, nil, err
		}
		return s.here(id), done, nil
	}
	if s.Remote == nil {
		return nil, nil, errNoServices
	}
	w, done, err := s.Remote.Use(ctx, id, waiting)
	if err != nil {
		return nil, nil, err
	}
	return &brain{Writer: w, id: id, away: true, speeds: &s.speeds}, done, nil
}

// writtenBy is the model elsewhere that wrote the last reply of a chat, or ""
// when that was one on this computer. Only what a service has seen already may
// go to it again unasked.
func writtenBy(chat store.Chat) string {
	for i := len(chat.Messages) - 1; i >= 0; i-- {
		if m := chat.Messages[i]; m.Role == "assistant" && m.ModelID != "" {
			if remote.Is(m.ModelID) {
				return m.ModelID
			}
			break
		}
	}
	return ""
}
