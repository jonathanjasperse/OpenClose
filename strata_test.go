package main

import (
	"os"
	"path/filepath"
	"testing"

	"openclose/internal/paths"
	"openclose/internal/store"
)

// Without a card that Strata runs on there is nothing to choose or download.
func TestStrataIsOnlyOfferedWhereItHelps(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	a := NewApp()
	if err := a.DownloadStrata("no such model"); err == nil {
		t.Error("should refuse")
	}
	p := a.PlanModel("no such model", store.ModelOptions{Engine: "strata"})
	if p.Strata || p.Engine != "llama" || p.AutoEngine != "llama" || p.GaveUp {
		t.Errorf("%+v", p)
	}
	if validateOptions(store.ModelOptions{Engine: "strata"}) != nil || validateOptions(store.ModelOptions{Engine: "other"}) == nil {
		t.Error("the engine isn't checked")
	}
}

// Delete my data takes what Strata wrote about its use and keeps its engines,
// as it keeps the models. Removing the last model it helps with removes it.
func TestStrataIsTidiedUp(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	a := NewApp()
	at := func(name string) string { return filepath.Join(paths.DataDir(), "strata", name) }
	for _, name := range []string{"home", "engines"} {
		if err := os.MkdirAll(at(name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.DeleteAllData(); err != nil {
		t.Fatal(err)
	}
	if paths.Exists(at("home")) || !paths.Exists(at("engines")) {
		t.Error("should delete what it keeps about its use, and only that")
	}
	if err := tidyStrata("m"); err != nil || paths.Exists(at("engines")) {
		t.Error("nothing is left that needs it", err)
	}
}
