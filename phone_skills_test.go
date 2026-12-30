package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"openclose/internal/store"
)

// The phone reads and changes the same skills as the computer, and nothing
// the AI suggests is used until the user says so there.
func TestPhoneSkills(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	t.Setenv("OPENCLOSE_RESOURCES_DIR", t.TempDir())
	a := NewApp()
	defer a.search.Close()
	defer a.llm.Stop()
	api := a.phoneAPI()
	post := func(route string, body map[string]string, code int) []store.Skill {
		t.Helper()
		b, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest("POST", route, strings.NewReader(string(b))))
		if w.Code != code {
			t.Fatalf("%s %s: %d %s", route, b, w.Code, w.Body)
		}
		var list []store.Skill
		if code == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
				t.Fatal(err)
			}
		}
		return list
	}

	list := post("/skill", map[string]string{"do": "save", "name": "Emails", "when": "The user asks for an email.", "text": "- Keep it short.", "for": "chat"}, 200)
	if len(list) != 1 || list[0].Name != "Emails" || list[0].For != "chat" {
		t.Fatalf("after saving: %+v", list)
	}
	id := list[0].ID
	if list = post("/skill", map[string]string{"do": "off", "id": id}, 200); !list[0].Off {
		t.Error("still on")
	}
	if list = post("/skill", map[string]string{"do": "on", "id": id}, 200); list[0].Off {
		t.Error("still off")
	}

	if _, err := a.store.LearnSkill(store.SkillText{Name: "Lint first", When: "The user asks for a code change.", Text: "- Run the linter."}, "coding", false); err != nil {
		t.Fatal(err)
	}
	if list = post("/skills", nil, 200); len(list) != 2 {
		t.Fatalf("with a suggestion: %+v", list)
	}
	var asked store.Skill
	for _, s := range list {
		if s.New {
			asked = s
		}
	}
	if asked.Name != "Lint first" || len(a.store.ActiveSkills(true)) != 0 {
		t.Fatalf("a suggestion must wait: %+v", list)
	}
	post("/skill", map[string]string{"do": "accept", "id": asked.ID}, 200)
	if now := a.store.ActiveSkills(true); len(now) != 1 || now[0].Name != "Lint first" {
		t.Errorf("after accepting: %+v", now)
	}

	for _, bad := range []map[string]string{{"do": "delete"}, {"do": "delete", "id": "../x"}, {"do": "draft", "id": id}, {"do": "save", "name": "", "text": "x"}} {
		if w := httptest.NewRecorder(); true {
			b, _ := json.Marshal(bad)
			api.ServeHTTP(w, httptest.NewRequest("POST", "/skill", strings.NewReader(string(b))))
			if w.Code == 200 {
				t.Errorf("%v was accepted", bad)
			}
		}
	}
	if list = post("/skill", map[string]string{"do": "delete", "id": id}, 200); len(list) != 1 {
		t.Errorf("after deleting: %+v", list)
	}
}
