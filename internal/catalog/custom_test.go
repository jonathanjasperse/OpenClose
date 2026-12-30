package catalog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCustomModelLifecycle(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	dir := t.TempDir()

	good := writeFile(t, dir, "My_Model-Q4.gguf", "GGUF"+strings.Repeat("x", 100))
	m, err := AddCustom(good)
	if err != nil {
		t.Fatal(err)
	}
	if !m.Custom || !m.Installed() || m.Title != "My_Model-Q4" || m.LocalPath("model") != good || m.Dir() != "" {
		t.Fatalf("unexpected model: %+v", m)
	}
	if got, ok := Get(m.ID); !ok || got.Path != good {
		t.Fatalf("Get(%q) = %+v, %v", m.ID, got, ok)
	}

	// Adding the same file again must not create a second entry.
	if _, err := AddCustom(good); err != nil {
		t.Fatal(err)
	}
	if n := len(Customs()); n != 1 {
		t.Fatalf("want 1 custom model, got %d", n)
	}

	// It shows up in the full list and is a fallback only when nothing else is installed.
	if best, ok := BestInstalled(); !ok || best.ID != m.ID {
		t.Fatalf("BestInstalled = %+v, %v", best, ok)
	}

	// Removing forgets the entry but never deletes the user's file.
	if err := RemoveCustom(m.ID); err != nil {
		t.Fatal(err)
	}
	if len(Customs()) != 0 {
		t.Fatal("model still listed after removal")
	}
	if _, err := os.Stat(good); err != nil {
		t.Fatal("RemoveCustom deleted the user's file")
	}
}

func TestCustomModelMissingFile(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	p := writeFile(t, t.TempDir(), "gone.gguf", "GGUFdata")
	m, err := AddCustom(p)
	if err != nil {
		t.Fatal(err)
	}
	os.Remove(p)
	got, ok := Get(m.ID)
	if !ok || got.Installed() {
		t.Fatalf("a deleted file should stay listed but not installed: %+v, %v", got, ok)
	}
}

func TestCustomModelRejectsBadFiles(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	dir := t.TempDir()
	cases := map[string]string{
		"notes.txt":                  writeFile(t, dir, "notes.txt", "GGUFdata"),
		"fake.gguf":                  writeFile(t, dir, "fake.gguf", "not a model at all"),
		"empty.gguf":                 writeFile(t, dir, "empty.gguf", ""),
		"mmproj-Foo.gguf":            writeFile(t, dir, "mmproj-Foo.gguf", "GGUFdata"),
		"big-00002-of-00002.gguf":    writeFile(t, dir, "big-00002-of-00002.gguf", "GGUFdata"),
		"lonely-00001-of-00002.gguf": writeFile(t, dir, "lonely-00001-of-00002.gguf", "GGUFdata"),
		"folder":                     dir,
		"does-not-exist.gguf":        filepath.Join(dir, "does-not-exist.gguf"),
	}
	for name, p := range cases {
		if _, err := AddCustom(p); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	if len(Customs()) != 0 {
		t.Fatal("rejected files must not be listed")
	}
}

func TestCustomModelSplitFilesAreSummed(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	dir := t.TempDir()
	first := writeFile(t, dir, "big-00001-of-00002.gguf", "GGUF"+strings.Repeat("a", 96)) // 100 bytes
	writeFile(t, dir, "big-00002-of-00002.gguf", strings.Repeat("b", 50))
	m, err := AddCustom(first)
	if err != nil {
		t.Fatal(err)
	}
	if m.TotalSize() != 150 {
		t.Fatalf("want 150 bytes across both pieces, got %d", m.TotalSize())
	}
	if !m.Installed() {
		t.Fatal("split model should count as installed")
	}
}

// Files that help a model and sit beside it are used with it: the one named
// for its family first, else the only one that names no model.
func TestCustomModelFindsItsHelpers(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	dir := t.TempDir()
	model := writeFile(t, dir, "Qwen3.8-27B-UD-Q3_K_XL.gguf", "GGUF"+strings.Repeat("x", 100))
	writeFile(t, dir, "Qwen3.8-27B-UD-Q4_K_M.gguf", "GGUF")
	writeFile(t, dir, "mtp-Qwen3.8-27B-Q8_0.gguf", "GGUF"+strings.Repeat("x", 50))
	small := writeFile(t, dir, "mtp-Qwen3.8-27B-Q4_0.gguf", "GGUF"+strings.Repeat("x", 20))
	writeFile(t, dir, "mtp-Gemma-4-E4B-Q4_0.gguf", "GGUF")
	vision := writeFile(t, dir, "mmproj-F16.gguf", "GGUF")
	m, err := AddCustom(model)
	if err != nil {
		t.Fatal(err)
	}
	if m.LocalPath("model") != model || m.LocalPath("draft") != small || m.LocalPath("vision") != vision || !m.Vision {
		t.Fatalf("model %q, draft %q, vision %q", m.LocalPath("model"), m.LocalPath("draft"), m.LocalPath("vision"))
	}
	if _, err := AddCustom(small); err == nil {
		t.Fatal("a draft file was added as a model")
	}

	// Two plain picture files, and none named for the model: neither is used.
	writeFile(t, dir, "mmproj-model-f16.gguf", "GGUF")
	m, _ = Get(m.ID)
	if m.LocalPath("vision") != "" || m.Vision {
		t.Fatalf("picked %q from two unnamed picture files", m.LocalPath("vision"))
	}
	named := writeFile(t, dir, "mmproj-Qwen3.8-27B-Q8_0.gguf", "GGUF")
	if m, _ = Get(m.ID); m.LocalPath("vision") != named {
		t.Fatalf("vision %q", m.LocalPath("vision"))
	}

	// A model of another family doesn't take this one's helpers.
	other := writeFile(t, dir, "gemma-4-e4b-it-Q4_K_M.gguf", "GGUF")
	g, err := AddCustom(other)
	if err != nil {
		t.Fatal(err)
	}
	if g.LocalPath("vision") != "" || g.LocalPath("draft") != "" {
		t.Fatalf("gemma got vision %q, draft %q", g.LocalPath("vision"), g.LocalPath("draft"))
	}
}

// A file of a built-in model, compressed another way, is offered that
// model's picture reader and MTP file. Once it is in OpenClose's own folder for the file,
// the model sees pictures, and forgetting the file removes that folder but
// never the user's file.
func TestCustomModelIsOfferedHelperFiles(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	dir := t.TempDir()
	path := writeFile(t, dir, "Qwen3.8-27B-UD-Q4_K_M.gguf", "GGUF"+strings.Repeat("x", 100))
	writeFile(t, dir, "mtp-Qwen3.8-27B-Q4_0.gguf", "GGUF")
	m, err := AddCustom(path)
	if err != nil {
		t.Fatal(err)
	}
	if m.Vision || m.PictureReader == nil || m.PictureReader.From != "Qwen 3.8 27B" ||
		m.PictureReader.File.Path != "mmproj-Qwen3.8-27B-Q8_0.gguf" || m.PictureReader.File.Size == 0 {
		t.Fatalf("offer: %+v", m.PictureReader)
	}
	if m.SpeedUp != nil {
		t.Fatalf("an MTP file was offered though one is beside the file: %+v", m.SpeedUp)
	}
	if !m.Thinks {
		t.Fatal("a file of Qwen 3.8 27B should think like it")
	}

	own := HelperDir(m.ID)
	if err := os.MkdirAll(own, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, own, "mmproj-Qwen3.8-27B-Q8_0.gguf.part", "GGUF")
	if got, _ := Get(m.ID); got.Vision {
		t.Fatal("a half-downloaded picture reader was used")
	}
	reader := writeFile(t, own, "mmproj-Qwen3.8-27B-Q8_0.gguf", "GGUF")
	got, _ := Get(m.ID)
	if !got.Vision || got.PictureReader != nil || got.LocalPath("vision") != reader || got.LocalPath("draft") != filepath.Join(dir, "mtp-Qwen3.8-27B-Q4_0.gguf") {
		t.Fatalf("after download: vision %v, offer %+v, %q", got.Vision, got.PictureReader, got.LocalPath("vision"))
	}

	if err := RemoveCustom(m.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(own); !os.IsNotExist(err) {
		t.Fatal("the downloaded picture reader stayed after the file was forgotten")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("the user's file was deleted")
	}

	// A retrained model has a name of its own and gets no offer, nor does
	// one that already has a picture reader beside it.
	other, _ := AddCustom(writeFile(t, dir, "Qwen3.8-27B-Abliterated-Q4_K_M.gguf", "GGUF"+strings.Repeat("x", 100)))
	gemma := t.TempDir()
	writeFile(t, gemma, "mmproj-gemma-4-E4B-it-Q8_0.gguf", "GGUF")
	seeing, _ := AddCustom(writeFile(t, gemma, "gemma-4-E4B-it-Q4_K_M.gguf", "GGUF"+strings.Repeat("x", 100)))
	if other.Thinks || seeing.Thinks {
		t.Fatal("only files of a model that thinks are marked as thinking")
	}
	if other.PictureReader != nil || seeing.PictureReader != nil || !seeing.Vision {
		t.Fatalf("offers: %+v, %+v", other.PictureReader, seeing.PictureReader)
	}

	// A split file with no MTP file beside it is offered its model's,
	// and once that is in OpenClose's folder it is used.
	split := t.TempDir()
	first := writeFile(t, split, "Qwen4-35B-A3B-UD-Q2_K_XL-00001-of-00002.gguf", "GGUF"+strings.Repeat("x", 100))
	writeFile(t, split, "Qwen4-35B-A3B-UD-Q2_K_XL-00002-of-00002.gguf", "GGUF"+strings.Repeat("x", 100))
	q, err := AddCustom(first)
	if err != nil {
		t.Fatal(err)
	}
	if q.SpeedUp == nil || q.SpeedUp.File.Path != "mtp-Qwen4-35B-A3B-Q4_0.gguf" || q.SpeedUp.From != "Qwen 4 35B A3B" ||
		q.PictureReader == nil || q.Offer("draft") != q.SpeedUp || q.Offer("vision") != q.PictureReader {
		t.Fatalf("offers: %+v, %+v", q.SpeedUp, q.PictureReader)
	}
	if err := os.MkdirAll(HelperDir(q.ID), 0o755); err != nil {
		t.Fatal(err)
	}
	mtp := writeFile(t, HelperDir(q.ID), "mtp-Qwen4-35B-A3B-Q4_0.gguf", "GGUF")
	if got, _ := Get(q.ID); got.SpeedUp != nil || got.LocalPath("draft") != mtp || got.PictureReader == nil {
		t.Fatalf("after download: %+v, %q", got.SpeedUp, got.LocalPath("draft"))
	}
}

// A file with an MTP layer of its own needs no MTP file, and a DFlash draft
// beside a model is used like one.
func TestCustomModelWithItsOwnDraft(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	var file gguf
	file.key("general.architecture", ggufString)
	file.text("qwen4exp")
	file.number("qwen4exp.block_count", 5)
	file.number("qwen4exp.nextn_predict_layers", 1)
	file.weight("blk.0.attn_q.weight", 64)
	bare := file
	file.weight("blk.4.nextn.eh_proj.weight", 64)
	m, err := AddCustom(file.writeTo(t, filepath.Join(t.TempDir(), "Qwen4-35B-A3B-UD-Q5_K_M.gguf")))
	if err != nil || m.SpeedUp != nil || !m.Design().MTP {
		t.Fatalf("with a layer of its own: %+v, %+v, %v", m.SpeedUp, m.Design(), err)
	}
	m, err = AddCustom(bare.writeTo(t, filepath.Join(t.TempDir(), "Qwen4-35B-A3B-IQ3_XS.gguf")))
	if err != nil || m.SpeedUp == nil || m.Design().MTP {
		t.Fatalf("without the layer it only names: %+v, %+v, %v", m.SpeedUp, m.Design(), err)
	}

	dir := t.TempDir()
	draft := writeFile(t, dir, "dflash-Muse-Glimmer-1.5-30B-Q8_0.gguf", "GGUF")
	g, err := AddCustom(writeFile(t, dir, "Muse-Glimmer-1.5-30B-Q8_0.gguf", "GGUF"+strings.Repeat("x", 100)))
	if err != nil || g.LocalPath("draft") != draft || g.SpeedUp != nil || !g.Thinks || g.PictureReader == nil {
		t.Fatalf("beside a DFlash draft: %+v, %v", g, err)
	}
	if _, err := AddCustom(draft); err == nil {
		t.Fatal("a draft file was accepted as a model")
	}
}

func TestModelFamily(t *testing.T) {
	for name, want := range map[string]string{
		"Qwen3.8-27B-UD-Q3_K_XL.gguf":                   "qwen3.8-27b",
		"Qwen4-35B-A3B-Q4_K_M-00001-of-00003.gguf":      "qwen4-35b-a3b",
		"Qwen_Qwen3.8-27B-IQ3_XXS.gguf":                 "qwen_qwen3.8-27b",
		"gemma-4-e4b-it-BF16.gguf":                      "gemma-4-e4b-it",
		"F16.gguf":                                      "",
		"model-f16.gguf":                                "",
		"Llama-3.3-70B-Instruct-NVFP4.gguf":             "llama-3.3-70b-instruct",
		"Mistral-Small-3.2-24B-Instruct-2506-Q8_0.gguf": "mistral-small-3.2-24b-instruct-2506",
	} {
		if got := modelFamily(name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}
