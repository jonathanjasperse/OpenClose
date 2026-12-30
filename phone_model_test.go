package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openclose/internal/catalog"
	"openclose/internal/store"
)

// The phone chooses the model and its context length for the computer. There
// is no engine here, so loading fails quietly; what counts is what is saved.
func TestPhoneChoosesModelAndContext(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	t.Setenv("OPENCLOSE_RESOURCES_DIR", t.TempDir())
	a := NewApp()
	defer a.search.Close()
	defer a.llm.Stop()
	var ids []string
	for _, name := range []string{"first.gguf", "second.gguf"} {
		file := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(file, []byte("GGUF"+strings.Repeat("x", 100)), 0o644); err != nil {
			t.Fatal(err)
		}
		m, err := catalog.AddCustom(file)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, m.ID)
	}
	first, second := ids[0], ids[1]
	a.store.UpdateSettings(func(s *store.Settings) {
		s.DefaultModel = first
		s.Models = map[string]store.ModelOptions{second: {KeyBits: 8, Context: 16384}}
	})
	api := a.phoneAPI()
	post := func(route, body string, code int, into any) {
		t.Helper()
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest("POST", route, strings.NewReader(body)))
		if w.Code != code {
			t.Fatalf("%s %s: %d %s", route, body, w.Code, w.Body.String())
		}
		if into != nil {
			if err := json.Unmarshal(w.Body.Bytes(), into); err != nil {
				t.Fatal(err)
			}
		}
	}

	post("/model", `{"id":"`+second+`"}`, 200, nil)
	var state struct {
		Model  string `json:"model"`
		Models []struct {
			ID      string `json:"id"`
			Context int    `json:"context"`
		} `json:"models"`
	}
	post("/state", `{}`, 200, &state)
	if state.Model != second || len(state.Models) != 2 {
		t.Fatalf("state after choosing: %+v", state)
	}
	for _, m := range state.Models {
		if want := map[string]int{first: 0, second: 16384}[m.ID]; m.Context != want {
			t.Errorf("%s has context %d, want %d", m.ID, m.Context, want)
		}
	}

	var plan phoneModelPlan
	post("/plan", `{"id":"`+second+`","context":32768}`, 200, &plan)
	if plan.Context != 32768 || plan.Max < 32768 || plan.Auto < 4096 {
		t.Errorf("plan: %+v", plan)
	}
	if got := a.store.Settings().Models[second].Context; got != 16384 {
		t.Errorf("planning saved %d", got)
	}

	post("/context", `{"id":"`+second+`","context":65536}`, 200, nil)
	if got := a.store.Settings().Models[second]; got.Context != 65536 || got.KeyBits != 8 {
		t.Errorf("saved %+v; the other settings must stay", got)
	}
	post("/context", `{"id":"`+second+`","context":0}`, 200, nil)
	if got := a.store.Settings().Models[second].Context; got != 0 {
		t.Errorf("Auto saved as %d", got)
	}

	for _, bad := range [][2]string{
		{"/model", `{"id":"nope"}`}, {"/plan", `{"id":"nope"}`}, {"/context", `{"id":"nope","context":8192}`},
		{"/context", `{"id":"` + second + `","context":12}`}, {"/context", `{"id":"` + second + `","context":99999999}`},
		{"/plan", `{"id":"` + second + `","context":-1}`},
	} {
		post(bad[0], bad[1], 400, nil)
	}
	if s := a.store.Settings(); s.DefaultModel != second || s.Models[second].Context != 0 || len(s.Models) != 1 {
		t.Errorf("a refused request changed the settings: %+v", s.Models)
	}
}
