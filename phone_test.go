package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"openclose/internal/screen"
	"openclose/internal/store"
	"strings"
	"testing"
)

func TestPhoneRoutes(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	a := NewApp()
	defer a.search.Close()
	api := a.phoneAPI()
	request := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		return w
	}
	for _, name := range []string{"", ".", "..", "../escape.txt", "..\\escape.txt", "secrets.txt:ads", "x\x00y", "trailing."} {
		if got := request("POST", "/upload?name="+url.QueryEscape(name), "hello"); got.Code != 400 {
			t.Fatalf("%q: got %d", name, got.Code)
		}
	}
	if len(a.Library()) != 0 {
		t.Fatal("imported invalid paths")
	}
	upload := request("POST", "/upload?name=read+me.txt", "sample content")
	var f store.File
	if err := json.Unmarshal(upload.Body.Bytes(), &f); err != nil || f.ID == "" || f.Path != "" {
		t.Fatalf("bad import %s", upload.Body.String())
	}
	if file := request("GET", "/file/"+f.ID, ""); file.Body.String() != "sample content" {
		t.Fatal("file didn't round-trip")
	}
	for _, route := range []string{"chat", "send"} {
		r := request("POST", "/"+route, `{"chatId":"../settings","id":"../settings","text":"hello"}`)
		if r.Code != 400 {
			t.Fatal("bad id accepted", route)
		}
	}
	if r := request("POST", "/send", `{"coding":true,"permission":"ask","text":"hi"}`); r.Code != 400 {
		t.Fatal("expected missing project")
	}
	if r := request("POST", "/send", `{"attachmentIds":["missing"],"text":"hi"}`); r.Code != 400 {
		t.Fatal("missing file silently dropped")
	}
	for _, body := range []string{
		`{"text":"hi","effort":"unknown"}`,
		`{"text":"hi","modelId":"not-installed"}`,
		`{"text":"hi","coding":true,"permission":"invalid","folders":["foo"]}`,
	} {
		if r := request("POST", "/send", body); r.Code != 400 {
			t.Fatal("accepted invalid chat controls", body)
		}
	}
	for _, route := range []string{"DeleteAllData", "pair", "save", "ImportFiles", "terminal"} {
		if r := request("POST", "/"+route, "{}"); r.Code != http.StatusNotFound {
			t.Fatal("extra route", route)
		}
	}
	// It may run what a coding reply shows, once the user allows that, and never
	// a command of its own. phone_run_test.go has the rest.
	if r := request("POST", "/run", `{"id":"abc","commands":["echo hi"]}`); r.Code != 400 || !strings.Contains(r.Body.String(), "Run commands from your phone") {
		t.Fatal("ran a command that wasn't allowed", r.Code, r.Body.String())
	}
}

// The screen stays private until it is turned on, stops when it is turned off
// again, and is off for the next phone.
func TestPhoneScreenIsOptIn(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	a := NewApp()
	defer a.search.Close()
	api := a.phoneAPI()
	ask := func(method, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader("{}")))
		return w
	}
	for _, r := range [][2]string{{"POST", "/screens"}, {"GET", "/screen/0?w=320&after=0"}} {
		if got := ask(r[0], r[1]); got.Code == 200 {
			t.Fatal(r, "gave the screen away")
		}
	}
	if !screen.Supported {
		return
	}
	a.store.UpdateSettings(func(s *store.Settings) { s.PhoneScreen = true })
	if got := ask("GET", "/screen/x?w=320&after=0"); got.Code != 400 {
		t.Fatal("accepted a display that isn't a number", got.Code)
	}
	if got := ask("POST", "/screens"); got.Code != 200 {
		t.Fatal(got.Code, got.Body)
	}
	if err := a.ForgetPhone(); err != nil {
		t.Fatal(err)
	}
	if a.store.Settings().PhoneScreen {
		t.Fatal("still on for the next phone")
	}
}

// The mouse and keyboard have a switch of their own, and only work while the
// phone is looking and the title bar says so.
func TestPhoneControlIsOptIn(t *testing.T) {
	if !screen.Supported {
		t.Skip("Windows only")
	}
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	a := NewApp()
	defer a.search.Close()
	did := ""
	a.hands.Do = func(act screen.Act) error { did += act.Do + " "; return nil }
	api := a.phoneAPI()
	click := func(want int) {
		t.Helper()
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest("POST", "/control", strings.NewReader(`{"acts":[{"do":"down","x":0.5,"y":0.5}]}`)))
		if w.Code != want || (want == 200) != (did != "") {
			t.Fatal(w.Code, w.Body, did)
		}
		did = ""
	}
	set := func(see, control bool) {
		s := a.store.Settings()
		s.PhoneScreen, s.PhoneControl = see, control
		if _, err := a.SaveSettings(s); err != nil {
			t.Fatal(err)
		}
	}
	quiet := func(bool) {}
	a.watching.start(quiet)
	click(400)
	set(true, false)
	click(400)
	set(true, true)
	click(200)
	// Turning it off in the middle of a drag lets go of the button.
	set(true, false)
	if did != "release " {
		t.Fatal(did)
	}
	did = ""
	click(400)
	// Hiding the screen takes control with it, and showing it doesn't bring
	// it back.
	set(true, true)
	set(false, true)
	if s := a.store.Settings(); s.PhoneControl {
		t.Fatal("control without a picture")
	}
	set(true, true)
	if err := a.ForgetPhone(); err != nil {
		t.Fatal(err)
	}
	if s := a.store.Settings(); s.PhoneScreen || s.PhoneControl {
		t.Fatal("still on for the next phone")
	}
	// Nobody is looking.
	b := NewApp()
	defer b.search.Close()
	b.hands.Do = a.hands.Do
	api = b.phoneAPI()
	b.store.UpdateSettings(func(s *store.Settings) { s.PhoneScreen, s.PhoneControl = true, true })
	click(400)
}

// One note goes up when the phone starts looking and comes down when it stops.
func TestWatchingNote(t *testing.T) {
	var v watching
	var told []bool
	tell := func(on bool) { told = append(told, on) }
	for range 3 {
		if !v.start(tell) {
			t.Fatal("refused")
		}
	}
	if v.start(tell) {
		t.Fatal("no limit")
	}
	for range 3 {
		v.stop(tell)
	}
	if !v.start(tell) || len(told) != 1 || !told[0] {
		t.Fatal(told)
	}
}
