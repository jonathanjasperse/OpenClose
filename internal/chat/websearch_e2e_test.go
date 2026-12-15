//go:build e2e

package chat

import (
	"os"
	"strings"
	"testing"
	"time"
)

// With the web button on, the model decides to search and writes its own
// queries; a follow-up in the same chat replays those searches.
//
//	$env:OPENCLOSE_DATA_DIR = "<folder with models\<id>\*.gguf>"
//	go test -tags e2e -run E2EWebTool -v -timeout 30m ./internal/chat/
func TestE2EWebTool(t *testing.T) {
	svc, events := e2eService(t)

	// 1. A question that needs the web.
	start := time.Now()
	r, err := svc.Send(SendRequest{Text: "What's the latest news about NASA's Artemis program?", WebSearch: true})
	if err != nil {
		t.Fatal(err)
	}
	m, kinds := waitDone(t, events, r.ChatID)
	if !svc.LLM.ToolCalls() {
		t.Skip("this model can't call tools; the app searched for it")
	}
	chat, _ := svc.Store.GetChat(r.ChatID)
	queries := chat.Messages[0].SearchQueries
	t.Logf("news: %.1fs, queries %q, %d sources, events %v\n%s", time.Since(start).Seconds(), queries, len(m.Sources), kinds, m.Content)
	if m.Error != "" || strings.TrimSpace(m.Content) == "" {
		t.Fatalf("no answer: %q", m.Error)
	}
	if len(queries) == 0 {
		t.Fatalf("the model did not search for a news question")
	}
	if len(m.Sources) == 0 {
		t.Fatalf("searched but no sources were kept")
	}
	if !strings.Contains(m.Content, "[1]") && !strings.Contains(m.Content, "[2]") && !strings.Contains(m.Content, "[3]") {
		t.Errorf("answer has no citations")
	}
	if _, err := os.Stat(toolLogPath(r.ChatID, chat.Messages[0].ID)); err != nil {
		t.Errorf("searches were not saved for later turns: %v", err)
	}

	// 2. A follow-up that doesn't need the web, in the same chat.
	start = time.Now()
	_, err = svc.Send(SendRequest{ChatID: r.ChatID, Text: "Thanks! Now write a two-line poem about the Moon.", WebSearch: true})
	if err != nil {
		t.Fatal(err)
	}
	m2, _ := waitDone(t, events, r.ChatID)
	chat, _ = svc.Store.GetChat(r.ChatID)
	q2 := chat.Messages[2].SearchQueries
	t.Logf("poem: %.1fs, queries %q, used %d tokens\n%s", time.Since(start).Seconds(), q2, chat.LastTokens, m2.Content)
	if m2.Error != "" || strings.TrimSpace(m2.Content) == "" {
		t.Fatalf("no answer to the follow-up: %q", m2.Error)
	}
	if len(q2) > 0 {
		t.Logf("note: the model searched for a poem request")
	}

	// 3. Web button off: no tool offered, earlier searches still replay.
	_, err = svc.Send(SendRequest{ChatID: r.ChatID, Text: "In one sentence, what was the first news item you found?"})
	if err != nil {
		t.Fatal(err)
	}
	m3, _ := waitDone(t, events, r.ChatID)
	chat, _ = svc.Store.GetChat(r.ChatID)
	t.Logf("web off: queries %q\n%s", chat.Messages[4].SearchQueries, m3.Content)
	if m3.Error != "" || strings.TrimSpace(m3.Content) == "" {
		t.Fatalf("no answer with the web off: %q", m3.Error)
	}
	if len(chat.Messages[4].SearchQueries) > 0 {
		t.Errorf("searched with the web button off")
	}
}
