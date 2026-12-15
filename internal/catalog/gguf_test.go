package catalog

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// gguf builds a small GGUF header from key/value writers.
type gguf struct {
	buf    bytes.Buffer
	values uint64
}

func (g *gguf) put(v any) { _ = binary.Write(&g.buf, binary.LittleEndian, v) }
func (g *gguf) text(s string) {
	g.put(uint64(len(s)))
	g.buf.WriteString(s)
}
func (g *gguf) key(k string, kind uint32) {
	g.values++
	g.text(k)
	g.put(kind)
}

func (g *gguf) write(t *testing.T) string {
	var out bytes.Buffer
	out.WriteString("GGUF")
	_ = binary.Write(&out, binary.LittleEndian, uint32(3))
	_ = binary.Write(&out, binary.LittleEndian, uint64(0))
	_ = binary.Write(&out, binary.LittleEndian, g.values)
	out.Write(g.buf.Bytes())
	p := filepath.Join(t.TempDir(), "model.gguf")
	if err := os.WriteFile(p, out.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestContextLengthReadsTheModelsOwnArchitecture(t *testing.T) {
	var g gguf
	// Another architecture's value comes first and must be ignored.
	g.key("clip.vision.context_length", ggufUint32)
	g.put(uint32(999))
	g.key("general.name", ggufString)
	g.text("Test model")
	// A word list (array of strings) and a nested array are skipped.
	g.key("tokenizer.ggml.tokens", ggufArray)
	g.put(uint32(ggufString))
	g.put(uint64(3))
	for _, w := range []string{"a", "bb", "ccc"} {
		g.text(w)
	}
	g.key("tokenizer.ggml.scores", ggufArray)
	g.put(uint32(ggufFloat32))
	g.put(uint64(2))
	g.put([]float32{1, 2})
	g.key("nested", ggufArray)
	g.put(uint32(ggufArray))
	g.put(uint64(1))
	g.put(uint32(ggufUint8))
	g.put(uint64(2))
	g.put([]uint8{1, 2})
	// The length can come before the architecture.
	g.key("gemma3.context_length", ggufUint32)
	g.put(uint32(131072))
	g.key("general.architecture", ggufString)
	g.text("gemma3")

	n, err := ContextLength(g.write(t))
	if err != nil || n != 131072 {
		t.Fatalf("got %d, %v; want 131072", n, err)
	}
}

func TestContextLengthMissingOrBroken(t *testing.T) {
	var g gguf
	g.key("general.architecture", ggufString)
	g.text("llama")
	if n, err := ContextLength(g.write(t)); n != 0 || err != nil {
		t.Fatalf("missing length: got %d, %v", n, err)
	}

	p := filepath.Join(t.TempDir(), "bad.gguf")
	_ = os.WriteFile(p, []byte("not a model at all"), 0o644)
	if n, err := ContextLength(p); n != 0 || err == nil {
		t.Fatalf("bad file: got %d, %v", n, err)
	}

	var huge gguf
	huge.key("general.architecture", ggufString)
	huge.put(uint64(1 << 40)) // claims a terabyte of text
	if _, err := ContextLength(huge.write(t)); err == nil {
		t.Fatal("expected an error for an impossible length")
	}
}
