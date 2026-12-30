//go:build e2e

package chat

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"openclose/internal/agent"
	"openclose/internal/mail"
	"openclose/internal/store"
)

// A real model does what people ask of an agent, on a made-up computer and
// with a mailbox that only keeps what would have been sent. Each request is
// one a small model has to manage. The searches of the web are real.
func TestE2EAgent(t *testing.T) {
	svc, events := e2eService(t)
	if len(svc.Store.Contacts()) > 0 {
		t.Skip("this folder has contacts in it already")
	}
	t.Cleanup(func() {
		for _, c := range svc.Store.Contacts() {
			_, _ = svc.Store.DeleteContact(c.ID)
		}
		svc.StopAll()
	})
	home := t.TempDir()
	for name, text := range map[string]string{
		"Downloads/Invoice_March_2026.txt": "Invoice 1047. Rent for March 2026: 950 euros, due 5 March.",
		"Downloads/holiday.txt":            "x", "Downloads/setup.txt": "x",
		"Documents/Flat/Lease agreement.txt": "Lease agreement between Ana Ruiz (landlord) and the tenant. It starts on 1 June 2025 and ends on 31 May 2027. The deposit is 1,900 euros.",
		"Documents/Trip/itinerary.txt":       "Ferry to Naxos on 4 July at 09:10. Hotel Aegean, three nights.",
	} {
		p := filepath.Join(home, filepath.FromSlash(name))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var mu sync.Mutex
	var sent []mail.Message
	svc.Files = &agent.Finder{Home: home}
	svc.mailFrom = func() string { return "me@example.com" }
	svc.mailSend = func(_ context.Context, _ string, m mail.Message) error {
		mu.Lock()
		defer mu.Unlock()
		sent = append(sent, m)
		return nil
	}
	svc.TakeFile = func(path, name string) (store.File, error) {
		return store.File{ID: store.NewID(), Name: name, Path: path, Kind: "document"}, nil
	}
	emit := svc.Emit
	svc.Emit = func(e Event) {
		if e.Type == "approval" {
			t.Logf("  asked: %s %s", e.Text, e.Detail)
			go svc.ResolveAction(e.RequestID, true)
		}
		emit(e)
	}
	for _, c := range []store.Contact{{Name: "Stefan Berg", Emails: []string{"stefan@example.com"}, Bio: "My brother"}, {Name: "Ana Ruiz", Emails: []string{"ana@example.com"}, Bio: "Landlord"}} {
		if _, err := svc.Store.SaveContact(c); err != nil {
			t.Fatal(err)
		}
	}
	ask := func(chatID, text string, goal bool) (string, store.Message) {
		t.Helper()
		mu.Lock()
		sent = nil
		mu.Unlock()
		r, err := svc.Send(SendRequest{ChatID: chatID, Agent: true, Goal: goal, Text: text})
		if err != nil {
			t.Fatal(err)
		}
		m, _ := waitDone(t, events, r.ChatID)
		if m.Error != "" {
			t.Fatal(m.Error)
		}
		t.Logf("%s\n  steps: %s (%.0f s)\n  %s\n  %s", text, labels(m), m.Stats.Seconds, m.Content, m.Notice)
		return r.ChatID, m
	}
	to := func(address, file string) bool {
		mu.Lock()
		defer mu.Unlock()
		for _, m := range sent {
			if m.To[0].Address == address && (file == "" && len(m.Files) == 0 || len(m.Files) == 1 && m.Files[0].Name == file) {
				return true
			}
		}
		return false
	}

	chat, _ := ask("", "hey find the march invoice in my downloads and email it to stefan", false)
	if !to("stefan@example.com", "Invoice_March_2026.txt") {
		t.Errorf("didn't email the invoice: %+v", sent)
	}
	if ask(chat, "send it to my landlord too", false); !to("ana@example.com", "Invoice_March_2026.txt") {
		t.Errorf("didn't email it on: %+v", sent)
	}
	if ask("", "tell Ana I'll be ten minutes late", false); !to("ana@example.com", "") {
		t.Errorf("didn't email Ana: %+v", sent)
	}
	if _, m := ask("", "when does my lease end?", false); !strings.Contains(m.Content, "2027") {
		t.Errorf("didn't read the lease")
	}
	if _, m := ask("", "what time is my ferry to Naxos?", false); !strings.Contains(m.Content, "9:10") {
		t.Errorf("didn't look for the ferry")
	}
	if _, m := ask("", "what are the newest files in my downloads?", false); !strings.Contains(m.Content, "holiday") {
		t.Errorf("didn't list the downloads")
	}
	if _, m := ask("", "email the itinerary to Bob", false); len(sent) > 0 || !strings.Contains(m.Content, "?") && !strings.Contains(strings.ToLower(m.Content), "address") {
		t.Errorf("didn't ask for Bob's address: %+v", sent)
	}
	ask("", "Maya is my plumber, her email is maya@example.com. Save her in my contacts.", false)
	if c, ok := svc.Store.ContactWith("maya@example.com"); !ok || !strings.Contains(strings.ToLower(c.Bio), "plumber") {
		t.Errorf("didn't save Maya: %+v", c)
	}
	if _, m := ask("", "Write two lines of birthday wishes for a colleague.", false); len(m.Actions) > 0 {
		t.Errorf("used tools for plain writing")
	}
	if _, m := ask("", "find me a link to the official Python website and a picture of a red panda", false); len(m.Sources) == 0 && !strings.Contains(m.Content, "python.org") {
		t.Errorf("no link")
	}

	id, _ := ask("", "Email Stefan the itinerary, and email Ana the lease agreement.", true)
	for i := 0; i < 5; i++ {
		if g, _ := svc.Store.Goal(id); !g.Active() {
			break
		}
		m, _ := waitDone(t, events, id)
		t.Logf("  went on: %s\n  %s", labels(m), m.Content)
	}
	if g, _ := svc.Store.Goal(id); g.State != store.GoalDone || !to("stefan@example.com", "itinerary.txt") || !to("ana@example.com", "Lease agreement.txt") {
		t.Errorf("the goal ended as %+v with %d emails", g, len(sent))
	}
}
