package catalog

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"openclose/internal/paths"
)

// A custom model is a model file the user already has on their computer. It
// is used right where it is — never copied or deleted — and is listed next to
// the built-in models.

type customEntry struct {
	ID   string `json:"id"`
	Path string `json:"path"`
}

var customMu sync.Mutex

func customFile() string { return filepath.Join(paths.DataDir(), "custom-models.json") }

func readCustom() []customEntry {
	var list []customEntry
	if b, err := os.ReadFile(customFile()); err == nil {
		_ = json.Unmarshal(b, &list)
	}
	return list
}

func writeCustom(list []customEntry) error {
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(customFile(), b, 0o644)
}

// customID is stable for a given file, so adding the same file twice is harmless.
func customID(path string) string {
	key := filepath.Clean(path)
	if runtime.GOOS == "windows" {
		key = strings.ToLower(key)
	}
	sum := sha1.Sum([]byte(key))
	return "custom-" + hex.EncodeToString(sum[:])[:10]
}

// shardRe matches big models that are split over several files:
// name-00001-of-00003.gguf
var shardRe = regexp.MustCompile(`(?i)^(.*)-(\d{5})-of-(\d{5})\.gguf$`)

// splitParts describes a model split over several files: which piece path is,
// and where the other pieces should be. For an ordinary file, parts is 0.
func splitParts(path string) (piece, parts int, others []string) {
	name := filepath.Base(path)
	m := shardRe.FindStringSubmatch(name)
	if m == nil {
		return 0, 0, nil
	}
	piece, _ = strconv.Atoi(m[2])
	parts, _ = strconv.Atoi(m[3])
	for i := 1; i <= parts; i++ {
		if i != piece {
			others = append(others, filepath.Join(filepath.Dir(path), fmt.Sprintf("%s-%05d-of-%s.gguf", m[1], i, m[3])))
		}
	}
	return piece, parts, others
}

// totalSize adds up all pieces of a model; missing pieces are reported.
func totalSize(path string) (size int64, missing string) {
	st, err := os.Stat(path)
	if err != nil {
		return 0, path
	}
	size = st.Size()
	_, _, others := splitParts(path)
	for _, o := range others {
		ss, err := os.Stat(o)
		if err != nil {
			if missing == "" {
				missing = filepath.Base(o)
			}
			continue
		}
		size += ss.Size()
	}
	return size, missing
}

// checkCustomFile makes sure path is a usable model file and returns its total
// size (all parts, for a model that is split over several files).
func checkCustomFile(path string) (int64, error) {
	st, err := os.Stat(path)
	if err != nil {
		return 0, errors.New("that file couldn't be found")
	}
	if st.IsDir() {
		return 0, errors.New("please choose a file, not a folder")
	}
	name := filepath.Base(path)
	if !strings.EqualFold(filepath.Ext(name), ".gguf") {
		return 0, errors.New("that doesn't look like an AI model file (its name should end in .gguf)")
	}
	if strings.HasPrefix(strings.ToLower(name), "mmproj") {
		return 0, errors.New("that file only helps a model read pictures. Choose the main model file instead")
	}
	if strings.HasPrefix(strings.ToLower(name), "mtp") {
		return 0, errors.New("that is an MTP file, which only helps a model write faster. Choose the main model file instead")
	}
	if strings.HasPrefix(strings.ToLower(name), "dflash") {
		return 0, errors.New("that is a draft file, which only helps a model write faster. Choose the main model file instead")
	}
	f, err := os.Open(path)
	if err != nil {
		return 0, fmt.Errorf("OpenClose couldn't open that file (%v)", err)
	}
	defer f.Close()
	magic := make([]byte, 4)
	if _, err := io.ReadFull(f, magic); err != nil || string(magic) != "GGUF" {
		return 0, errors.New("that file isn't a valid AI model — it may be damaged or only partly downloaded")
	}

	if piece, parts, _ := splitParts(path); parts > 0 && piece != 1 {
		return 0, fmt.Errorf("this is only one piece of a model that is split into %d files. Choose the first piece (the one with 00001 in its name)", parts)
	}
	total, missing := totalSize(path)
	if missing != "" {
		return 0, fmt.Errorf("this model is split into several files, but %s is missing from the same folder", missing)
	}
	return total, nil
}

// customModel builds the catalog entry for a registered file. The size is read
// fresh each time, so a replaced or missing file is noticed. Files that help
// the model and sit beside it are used too: see companion.
func customModel(e customEntry) Model {
	name := filepath.Base(e.Path)
	size, _ := totalSize(e.Path)
	m := Model{
		ID:          e.ID,
		Title:       strings.TrimSuffix(name, filepath.Ext(name)),
		RealName:    name,
		Maker:       "a file on your computer",
		Description: "A model file you added yourself. It stays where it is — OpenClose just uses it.",
		ActiveFrac:  1, // unless its file says otherwise, assume every weight is read for each word
		Custom:      true,
		Path:        e.Path,
		Files:       []File{{Role: "model", Path: name, Size: size}},
	}
	d, ok := designOf(e.Path)
	if ok && size > 0 {
		m.ActiveFrac, m.OnDisk = float64(d.Active)/float64(size), d.OnDisk
	}
	dir, own, family := filepath.Dir(e.Path), HelperDir(e.ID), modelFamily(name)
	for _, c := range []struct{ role, prefix string }{{"vision", "mmproj"}, {"draft", "mtp"}, {"draft", "dflash"}} {
		if m.File(c.role) != nil {
			continue // it has an MTP file already
		}
		if f, size := companion(dir, family, c.prefix); f != "" {
			m.Files = append(m.Files, File{Role: c.role, Path: f, Size: size})
		} else if f, size := companion(own, family, c.prefix); f != "" {
			m.Files = append(m.Files, File{Role: c.role, Path: filepath.Join(own, f), Size: size})
		} else {
			continue
		}
		m.Vision = m.Vision || c.role == "vision"
	}
	if b, ok := builtIn(family); ok {
		m.Thinks = b.Thinks
	}
	if !m.Vision {
		m.PictureReader = helperOffer(family, "vision")
	}
	if m.File("draft") == nil && !d.MTP {
		m.SpeedUp = helperOffer(family, "draft")
	}
	return m
}

// helperOffer finds the helper file of a role that the built-in model in the
// same family has. Picture readers and MTP files are made for a model,
// whichever way its file was compressed, so Qwen3.8-27B-UD-Q4_K_M.gguf can
// use Qwen 3.8 27B's. Only an exact family matches; a retrained model has a
// name of its own. If an MTP file doesn't suit a file after all, the
// engine starts again without it.
func helperOffer(family, role string) *HelperOffer {
	b, ok := builtIn(family)
	if !ok {
		return nil
	}
	// Qwen 4 35B A3B has its MTP layer in its own file now, which some other
	// files of it leave out. The separate one it used to have suits those.
	for _, files := range [][]File{b.Files, b.older} {
		if h := (Model{Files: files}).File(role); h != nil {
			return &HelperOffer{File: *h, From: b.RealName}
		}
	}
	return nil
}

// builtIn is the built-in model whose file is in the same family, if any.
func builtIn(family string) (Model, bool) {
	if family == "" {
		return Model{}, false
	}
	for _, b := range All {
		if main := b.File("model"); main != nil && modelFamily(path.Base(main.Path)) == family {
			return b, true
		}
	}
	return Model{}, false
}

// splitTag and quantTag are the parts of a model file's name that say how it
// was split or compressed, as in -00001-of-00003 or -UD-Q3_K_XL.
var (
	splitTag = regexp.MustCompile(`(?i)-\d{5}-of-\d{5}$`)
	quantTag = regexp.MustCompile(`(?i)^(ud|i?q\d\w*|bf16|f16|f32|fp\d+|\w*fp4|model)$`)
)

// modelFamily is a model file's name without its extension and the parts
// that say how it was split or compressed: Qwen3.8-27B-UD-Q3_K_XL.gguf is
// the qwen3.8-27b family, and so is mtp-Qwen3.8-27B-Q4_0.gguf after its
// prefix. Nothing is left of a name like F16.
func modelFamily(name string) string {
	name = splitTag.ReplaceAllString(strings.TrimSuffix(name, filepath.Ext(name)), "")
	parts := strings.Split(strings.ToLower(name), "-")
	for len(parts) > 0 && (parts[len(parts)-1] == "" || quantTag.MatchString(parts[len(parts)-1])) {
		parts = parts[:len(parts)-1]
	}
	return strings.Join(parts, "-")
}

// companion finds a file beside a model that helps it, as downloads of a
// model usually put them: mmproj files let it read pictures, and mtp and
// dflash files let it write several words at a time. A file named for the model's family
// is chosen, the smallest if there are several; otherwise the only such file
// that names no model at all, like mmproj-F16.gguf. If it turns out not to
// fit, the engine starts again without it.
func companion(dir, family, prefix string) (string, int64) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", 0
	}
	type found struct {
		name string
		size int64
	}
	var named, plain []found
	for _, e := range entries {
		low := strings.ToLower(e.Name())
		if e.IsDir() || !strings.HasPrefix(low, prefix) || filepath.Ext(low) != ".gguf" {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		own := modelFamily(strings.TrimLeft(low[len(prefix):], "-_."))
		switch {
		case family != "" && strings.Contains(own, family):
			named = append(named, found{e.Name(), info.Size()})
		case own == "":
			plain = append(plain, found{e.Name(), info.Size()})
		}
	}
	if len(named) > 0 {
		best := named[0]
		for _, f := range named[1:] {
			if f.size < best.size {
				best = f
			}
		}
		return best.name, best.size
	}
	if len(plain) == 1 {
		return plain[0].name, plain[0].size
	}
	return "", 0
}

// Customs lists the model files the user has added, oldest first.
func Customs() []Model {
	customMu.Lock()
	defer customMu.Unlock()
	var out []Model
	for _, e := range readCustom() {
		out = append(out, customModel(e))
	}
	return out
}

// AddCustom registers a model file the user picked.
func AddCustom(path string) (Model, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return Model{}, err
	}
	if _, err := checkCustomFile(abs); err != nil {
		return Model{}, err
	}
	customMu.Lock()
	defer customMu.Unlock()
	e := customEntry{ID: customID(abs), Path: abs}
	list := readCustom()
	for i := range list {
		if list[i].ID == e.ID {
			list[i] = e
			return customModel(e), writeCustom(list)
		}
	}
	if err := writeCustom(append(list, e)); err != nil {
		return Model{}, err
	}
	return customModel(e), nil
}

// RemoveCustom forgets a model file. The file itself is never touched; what
// OpenClose downloaded to help it, in its HelperDir, goes too.
func RemoveCustom(id string) error {
	customMu.Lock()
	defer customMu.Unlock()
	list := readCustom()
	kept := list[:0]
	for _, e := range list {
		if e.ID != id {
			kept = append(kept, e)
		}
	}
	if err := writeCustom(kept); err != nil {
		return err
	}
	if strings.HasPrefix(id, "custom-") {
		_ = os.RemoveAll(HelperDir(id))
	}
	return nil
}
