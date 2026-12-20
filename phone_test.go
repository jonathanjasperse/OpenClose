package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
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
	for _, route := range []string{"DeleteAllData", "pair", "run", "save", "ImportFiles"} {
		if r := request("POST", "/"+route, "{}"); r.Code != http.StatusNotFound {
			t.Fatal("extra route", route)
		}
	}
}
