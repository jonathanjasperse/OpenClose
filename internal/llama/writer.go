package llama

import (
	"context"
	"encoding/json"
)

// Writer is a model that writes replies. The engine on this computer is one.
// The others run somewhere else, on the user's own server or at an online
// service, and internal/remote talks to them. A reply keeps the one it started
// with, so replies from different ones can be written side by side.
type Writer interface {
	NCtx() int
	Vision() bool
	ToolCalls() bool
	Stream(ctx context.Context, r Request, onDelta func(Delta)) (Result, error)
	Complete(ctx context.Context, r Request) (string, error)
	CountTokens(ctx context.Context, text string) (int, error)
}

// Thought is how a model got to a message. Most online services want it back
// along with what the tools answered, and some refuse to go on without it. The
// engine on this computer never gets it, because it would have to read the
// conversation again.
type Thought struct {
	Model string `json:"model"` // whose it is: no other model can use Data
	Text  string `json:"text,omitempty"`
	// Data is what the service signed or encrypted. It goes back as it came.
	Data json.RawMessage `json:"data,omitempty"`
}
