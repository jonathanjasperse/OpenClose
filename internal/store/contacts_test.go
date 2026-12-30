package store

import (
	"os"
	"slices"
	"strings"
	"testing"

	"openclose/internal/paths"
)

func called(list []Contact) string {
	var names []string
	for _, c := range list {
		names = append(names, c.Name)
	}
	return strings.Join(names, ", ")
}

func TestContacts(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	s := Open()
	if got := s.Contacts(); got == nil || len(got) != 0 {
		t.Fatalf("%#v", got)
	}
	for _, bad := range []Contact{{Emails: []string{"a@b.co"}}, {Name: "A", Emails: []string{"nonsense"}}, {Name: "A", Emails: []string{"a@b"}}, {Name: strings.Repeat("a", 81)}, {Name: "A", Bio: strings.Repeat("a", 601)}, {Name: "A", Emails: []string{"a@b.co\r\nBcc: x@y.z"}}} {
		if _, err := s.SaveContact(bad); err == nil {
			t.Errorf("saved %+v", bad)
		}
	}
	for _, c := range []Contact{
		{Name: " Stefan   Berg ", Emails: []string{"stefan@example.com", "STEFAN@example.com", " "}, Bio: "My brother. Lives in Oslo."},
		{Name: "Stefan Holm", Emails: []string{"holm@example.com"}, Bio: "Accountant"},
		{Name: "Ana", Bio: "Landlord"},
	} {
		if _, err := s.SaveContact(c); err != nil {
			t.Fatal(err)
		}
	}
	list := s.Contacts()
	if called(list) != "Ana, Stefan Berg, Stefan Holm" || !slices.Equal(list[1].Emails, []string{"stefan@example.com"}) || list[1].Auto {
		t.Fatalf("%+v", list)
	}
	for q, want := range map[string]string{"stefan": "Stefan Berg, Stefan Holm", "stefan berg": "Stefan Berg", "Berg Stefan": "Stefan Berg", "stef": "", "": "", "ana": "Ana"} {
		if got := called(s.NamedContacts(q)); got != want {
			t.Errorf("named %q: %s", q, got)
		}
	}
	for q, want := range map[string]string{"stephan berg": "Stefan Berg, Stefan Holm", "accountant": "Stefan Holm", "holm@example.com": "Stefan Holm, Stefan Berg", "brother": "Stefan Berg", "zoe": "", "": "Ana, Stefan Berg, Stefan Holm"} {
		got := called(s.SearchContacts(q))
		if q == "holm@example.com" {
			got = got[:min(len(got), len("Stefan Holm"))]
			want = "Stefan Holm"
		}
		if got != want {
			t.Errorf("search %q: %s", q, got)
		}
	}
	// What the AI saves adds to a contact and never takes an address away.
	c, isNew, err := s.PlanContact("ana", "ana@example.com", "")
	if err != nil || isNew || c.Name != "Ana" || c.Bio != "Landlord" || len(c.Emails) != 1 {
		t.Fatalf("%+v %v %v", c, isNew, err)
	}
	if len(s.NamedContacts("ana")[0].Emails) != 0 {
		t.Error("planning saved it")
	}
	if _, err := s.LearnContact(c); err != nil {
		t.Fatal(err)
	}
	if c, _, _ = s.PlanContact("Ana", "new@example.com", "Moved out"); !slices.Equal(c.Emails, []string{"ana@example.com", "new@example.com"}) || c.Bio != "Moved out" {
		t.Errorf("%+v", c)
	}
	if c, isNew, err = s.PlanContact("Zoe", "zoe@example.com", "Dentist"); err != nil || !isNew || !c.Auto {
		t.Fatalf("%+v %v", c, err)
	}
	if c, err = s.LearnContact(c); err != nil || c.ID == "" {
		t.Fatal(err)
	}
	if got, ok := Open().ContactWith("ZOE@example.com"); !ok || got.Name != "Zoe" {
		t.Errorf("after opening again: %+v", got)
	}
	if list, err = s.DeleteContact(c.ID); err != nil || called(list) != "Ana, Stefan Berg, Stefan Holm" {
		t.Errorf("%v %s", err, called(list))
	}
}

func TestGoalsAndWipe(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	s := Open()
	if _, err := s.ChangeGoal("gone", func(g *Goal) { g.State = GoalWorking }); err == nil {
		t.Error("a goal for no chat")
	}
	if err := s.SaveChat(Chat{ID: "c1", Agent: true}); err != nil {
		t.Fatal(err)
	}
	g, err := s.ChangeGoal("c1", func(g *Goal) { g.Text, g.State = "find a flat", GoalWorking })
	if err != nil || !g.Active() || g.Changed.IsZero() {
		t.Fatalf("%+v %v", g, err)
	}
	_, _ = s.SaveContact(Contact{Name: "Ana"})
	// The index can be made again, and takes none of these files for a chat.
	if err := os.Remove(s.indexFile()); err != nil {
		t.Fatal(err)
	}
	s = Open()
	if list := s.ListChats(); len(list) != 1 || !list[0].Agent {
		t.Errorf("%+v", list)
	}
	if got, ok := s.Goal("c1"); !ok || got.Text != "find a flat" {
		t.Errorf("%+v", got)
	}
	f, _ := s.CreateChatFolder("Trips", "agent")
	chat, _ := s.CreateChatFolder("Notes", "chat")
	if s.FileChat("c1", chat.ID) == nil || s.FileChat("c1", f.ID) != nil {
		t.Error("filed in the wrong mode's folder")
	}
	if got := Open().ListChats()[0].Folder; got != f.ID {
		t.Errorf("folder %q", got)
	}
	if err := s.DeleteChat("c1"); err != nil {
		t.Fatal(err)
	}
	if len(s.Goals()) != 0 {
		t.Error("the goal outlived its chat")
	}
	st := s.Settings()
	st.MailContacts = true
	_ = s.SaveSettings(st)
	if err := s.Wipe(); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(paths.ChatsDir()); len(left) != 0 {
		t.Errorf("files left: %v", left)
	}
	if len(s.Contacts()) != 0 || s.Settings().MailContacts || len(Open().Contacts()) != 0 {
		t.Error("something is left")
	}
}
