package strata

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"openclose/internal/download"
	"openclose/internal/paths"
)

// Package is the download of Strata itself for this system. It comes along with
// a model, and each model has its own copy, as two may be downloading at once.
func Package(id string) download.Item {
	it := programs[runtime.GOOS+"/"+runtime.GOARCH]
	it.Dest = dir("download-" + id + ".zip")
	it.Extra = true
	return it
}

// Downloaded reports whether the package that came with a model is there.
func Downloaded(id string) bool { return paths.Exists(Package(id).Dest) }

var installMu sync.Mutex

// Install unpacks the package that was downloaded with a model. The download
// checked its checksum.
func Install(id string) error {
	installMu.Lock()
	defer installMu.Unlock()
	archive := Package(id).Dest
	if Installed() { // with another model, in the meantime
		return os.Remove(archive)
	}
	if err := unpack(archive, programDir()); err != nil {
		return errors.New("Strata could not be installed. Check that there is enough free disk space and try again.")
	}
	_ = os.Remove(archive)
	// An earlier version is no use any more, and a newer one may well run what
	// that one couldn't.
	old, _ := filepath.Glob(dir("control-*"))
	for _, d := range old {
		if d != programDir() {
			_ = os.RemoveAll(d)
		}
	}
	return os.WriteFile(tries(), []byte("{}"), 0o644)
}

// unpack puts the whole archive in a folder, or nothing.
func unpack(archive, to string) error {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer z.Close()
	part := to + ".part"
	if err := os.RemoveAll(part); err != nil {
		return err
	}
	for _, f := range z.File {
		if !filepath.IsLocal(filepath.FromSlash(f.Name)) {
			return errors.New("unexpected path in the archive")
		}
		dst := filepath.Join(part, filepath.FromSlash(f.Name))
		if strings.HasSuffix(f.Name, "/") {
			if err := os.MkdirAll(dst, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := extract(f, dst); err != nil {
			_ = os.RemoveAll(part)
			return err
		}
	}
	if err := os.RemoveAll(to); err != nil {
		return err
	}
	return os.Rename(part, to)
}

func extract(f *zip.File, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := f.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644|f.Mode()&0o111)
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// RemoveModel deletes what Strata prepared for a model.
func RemoveModel(id string) error { return os.RemoveAll(modelDir(id)) }

// Remove deletes Strata, its engines and everything it made.
func Remove() error { return os.RemoveAll(dir()) }

// Forget deletes what Strata keeps about its use, such as its logs and
// settings. The engines and prepared models stay.
func Forget() error { return os.RemoveAll(dir("home")) }

var triesMu sync.Mutex

// tries is the file that counts how often in a row Strata failed with a model.
func tries() string { return dir("tries.json") }

func failures() map[string]int {
	n := map[string]int{}
	if b, err := os.ReadFile(tries()); err == nil {
		_ = json.Unmarshal(b, &n)
	}
	return n
}

// Tried remembers whether Strata could start a model.
func Tried(id string, worked bool) {
	triesMu.Lock()
	defer triesMu.Unlock()
	n := failures()
	if worked {
		delete(n, id)
	} else {
		n[id]++
	}
	if b, err := json.Marshal(n); err == nil {
		_ = os.WriteFile(tries(), b, 0o644)
	}
}

// GaveUp reports whether Strata failed twice in a row with a model. Trying it
// again at every start would only make the user wait for llama.cpp.
func GaveUp(id string) bool {
	triesMu.Lock()
	defer triesMu.Unlock()
	return failures()[id] >= 2
}
