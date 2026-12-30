package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"openclose/internal/paths"
	"openclose/internal/remote"
	"openclose/internal/store"
)

// The phone can choose a model that runs elsewhere, but it learns neither its
// address nor its key, and can't switch this on.
func TestPhoneAndModelsElsewhere(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("a key can only be sealed on Windows, or in a real Keychain on a Mac")
	}
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	t.Setenv("OPENCLOSE_RESOURCES_DIR", t.TempDir())
	const key = "made-up-key-0123456789" // for the server below
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			io.WriteString(w, `{"data":[{"id":"big"}]}`)
			return
		}
		io.WriteString(w, `{"default_generation_settings":{"n_ctx":65536}}`)
	}))
	defer s.Close()
	a := NewApp()
	defer a.search.Close()
	draft := remote.Draft{Kind: remote.Server, Name: "Spark", Address: s.URL, Key: key}
	if _, err := a.SaveAIService(draft); err == nil {
		t.Error("it is off until the user turns it on")
	}
	settings := a.store.Settings()
	settings.RemoteModels = true
	if _, err := a.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	c, err := a.SaveAIService(draft)
	if err != nil {
		t.Fatal(err)
	}
	id := remote.ModelID(c.ID, "big")
	api := a.phoneAPI()
	post := func(route, body string, code int) string {
		t.Helper()
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest("POST", route, strings.NewReader(body)))
		if w.Code != code {
			t.Fatalf("%s %s: %d %s", route, body, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	state := post("/state", "{}", 200)
	if !strings.Contains(state, id) || !strings.Contains(state, `"where":"Spark"`) {
		t.Errorf("the phone isn't told of it: %s", state)
	}
	if strings.Contains(state, key) || strings.Contains(state, strings.TrimPrefix(s.URL, "http://")) {
		t.Error("the phone is told too much")
	}
	post("/model", `{"id":"`+id+`"}`, 200)
	post("/model", `{"id":"remote:x:big"}`, 400)
	post("/plan", `{"id":"`+id+`"}`, 400) // its length isn't ours to set
	if a.store.Settings().DefaultModel != id {
		t.Error("it wasn't chosen")
	}
	// The key isn't in any file as it is.
	_ = filepath.WalkDir(paths.DataDir(), func(p string, e os.DirEntry, err error) error {
		if err == nil && !e.IsDir() {
			if b, _ := os.ReadFile(p); strings.Contains(string(b), key) {
				t.Errorf("the key is readable in %s", p)
			}
		}
		return nil
	})
	// Switched off, the app goes back to a model on this computer.
	settings = a.store.Settings()
	settings.RemoteModels = false
	if got, err := a.SaveSettings(settings); err != nil || got.DefaultModel == id || a.store.Settings().DefaultModel == id {
		t.Errorf("still in use: %v", err)
	}
	if strings.Contains(post("/state", "{}", 200), id) {
		t.Error("the phone still offers it")
	}
	post("/model", `{"id":"`+id+`"}`, 400)
	a.store.UpdateSettings(func(s *store.Settings) { s.RemoteModels, s.DefaultModel = true, id })
	if err := a.RemoveAIService(c.ID); err != nil || a.store.Settings().DefaultModel == id {
		t.Errorf("still in use after it was removed: %v", err)
	}
	if _, err := a.SaveAIService(draft); err != nil {
		t.Fatal(err)
	}
	if err := a.DeleteAllData(); err != nil || len(a.AIServices().List) != 0 {
		t.Errorf("Delete my data left it: %v", err)
	}
}
