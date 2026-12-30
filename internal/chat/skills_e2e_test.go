//go:build e2e

package chat

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openclose/internal/paths"
	"openclose/internal/store"
)

// A real model picks the right skill, leaves the others alone, writes one when
// asked, and learns or improves one from what the user explained. Models
// differ, so a wrong choice is reported with what the model wrote.
func TestE2ESkills(t *testing.T) {
	svc, events := e2eService(t)
	// It needs a folder without skills, and leaves it that way. Deleting them
	// one by one wouldn't do: the app doesn't write a deleted skill again.
	file := filepath.Join(paths.ChatsDir(), "skills.json")
	if _, err := os.Stat(file); err == nil {
		t.Skip("this folder has skills in it already: " + file)
	}
	t.Cleanup(func() { _ = os.Remove(file) })
	save := func(name, when, text string) {
		if _, err := svc.Store.SaveSkill("", store.SkillText{Name: name, When: when, Text: text}, ""); err != nil {
			t.Fatal(err)
		}
	}
	save("Meeting notes", "The user asks for notes or a summary of a meeting.", "- Start with a line that says DECISIONS.\n- Then a line that says WHO DOES WHAT, with one bullet per person.\n- End with the words: Notes by OpenClose.")
	save("Weekly report", "The user asks for their weekly work report.", "- Three headings: Done, Next, Stuck.")
	save("Recipe cards", "The user asks for a recipe.", "- List the ingredients first, with grams.")
	send := func(chatID, text string) (string, store.Message) {
		t.Helper()
		r, err := svc.Send(SendRequest{ChatID: chatID, Text: text})
		if err != nil {
			t.Fatal(err)
		}
		m, _ := waitDone(t, events, r.ChatID)
		if m.Error != "" {
			t.Fatal(m.Error)
		}
		t.Logf("%s\n  skills %v, %.0f tokens/s\n%s", text, m.Skills, m.Stats.TokensPerSec, m.Content)
		return r.ChatID, m
	}

	_, m := send("", "Can you turn this into meeting notes? We agreed to launch on 3 May. Priya books the venue, Tom writes the invitation.")
	if len(m.Skills) != 1 || m.Skills[0] != "Meeting notes" || !strings.Contains(m.Content, "DECISIONS") {
		t.Errorf("didn't follow the skill for meetings")
	}
	if _, m = send("", "How far away is the moon, in one sentence?"); len(m.Skills) != 0 {
		t.Errorf("used a skill for a plain question: %v", m.Skills)
	}
	quiet := func(m store.Message) {
		t.Helper()
		if strings.Contains(strings.ToLower(m.Content), "skill") {
			t.Errorf("talked about skills when none fits: %s", m.Content)
		}
	}
	quiet(m)

	send("", "Please save a skill called Birthday cards: when I ask for a birthday card text, keep it to four lines that rhyme, and never mention age.")
	if k := findSkill("Birthday cards", svc.Store.ActiveSkills(false)); k == nil {
		t.Errorf("no skill was saved: %+v", svc.Store.Skills())
	} else {
		t.Logf("saved: %+v", k.SkillText)
	}

	// Learning, as it happens once a chat has gone quiet.
	learn := func(id string) {
		t.Helper()
		chat, err := svc.Store.GetChat(id)
		if err != nil {
			t.Fatal(err)
		}
		before := len(svc.Store.Skills())
		if !svc.learnSkill(context.Background(), chat) {
			t.Error("couldn't look back")
		}
		t.Logf("skills: %d before, %d after", before, len(svc.Store.Skills()))
	}
	id, m := send("", "Write a product description for my handmade oak chopping board. For product descriptions I always want exactly three bullet points, no adjectives like amazing or stunning, and the care instructions on the last line.")
	quiet(m)
	send(id, "Good. From now on do all my product descriptions like that, and always start with the wood it is made of.")
	learn(id)
	learned := ""
	for _, k := range svc.Store.Skills() {
		if k.Auto && k.Name != "Birthday cards" {
			learned = k.Name
			t.Logf("learned: %+v", k.SkillText)
		}
	}
	if learned == "" {
		t.Fatal("learned nothing from how the user wants product descriptions")
	}
	id, m = send("", "I need a product description for my walnut serving tray.")
	if len(m.Skills) != 1 || m.Skills[0] != learned {
		t.Errorf("didn't use what it learned: %v", m.Skills)
	}
	send(id, "Next time also put the size in centimetres in the first bullet point. Always do that for product descriptions.")
	learn(id)
	if k := findSkill(learned, svc.Store.Skills()); k == nil || len(k.Earlier) == 0 || !strings.Contains(strings.ToLower(k.Text), "cent") {
		t.Errorf("didn't improve the skill: %+v", k)
	} else {
		t.Logf("improved: %+v", k.SkillText)
	}

	id, m = send("", "What should I cook tonight? I have rice and eggs and not much time.")
	quiet(m)
	send(id, "Nice, thanks. That sounds good, I will try it with some soy sauce tonight.")
	count := len(svc.Store.Skills())
	if learn(id); len(svc.Store.Skills()) != count {
		t.Errorf("made a skill out of small talk: %+v", svc.Store.Skills())
	}

	k, err := svc.DraftSkill(context.Background(), store.SkillText{}, "I want help planning lessons for my class of ten year olds. Lessons are 45 minutes.")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("draft: %+v", k)
}
