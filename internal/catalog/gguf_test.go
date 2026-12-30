package catalog

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// gguf builds a small GGUF header from key/value writers. The weights it
// lists are only as real as the length of the file.
type gguf struct {
	buf     bytes.Buffer
	values  uint64
	weights []ggufTensor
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

func (g *gguf) number(k string, n uint32) {
	g.key(k, ggufUint32)
	g.put(n)
}
func (g *gguf) weight(name string, size int64) {
	g.weights = append(g.weights, ggufTensor{name: name, size: size})
}

func (g *gguf) write(t *testing.T) string {
	return g.writeTo(t, filepath.Join(t.TempDir(), "model.gguf"))
}

func (g *gguf) writeTo(t *testing.T, p string) string {
	t.Helper()
	out := gguf{}
	out.buf.WriteString("GGUF")
	out.put(uint32(3))
	out.put(uint64(len(g.weights)))
	out.put(g.values)
	out.buf.Write(g.buf.Bytes())
	at := int64(0)
	for _, w := range g.weights {
		out.text(w.name)
		out.put(uint32(2))
		out.put([]uint64{8, 8})
		out.put(uint32(0))
		out.put(uint64(at))
		at += w.size
	}
	if err := os.WriteFile(p, out.buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if len(g.weights) > 0 { // the weights start at the next multiple of 32
		if err := os.Truncate(p, (int64(out.buf.Len())+31)/32*32+at); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func TestDesignReadsTheModelsOwnArchitecture(t *testing.T) {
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

	d, err := ReadDesign(g.write(t))
	if err != nil || d.Context != 131072 {
		t.Fatalf("got %d, %v; want 131072", d.Context, err)
	}
}

func TestDesignMissingOrBroken(t *testing.T) {
	var g gguf
	g.key("general.architecture", ggufString)
	g.text("llama")
	if d, err := ReadDesign(g.write(t)); d != (Design{}) || err != nil {
		t.Fatalf("nothing stated: got %+v, %v", d, err)
	}

	p := filepath.Join(t.TempDir(), "bad.gguf")
	_ = os.WriteFile(p, []byte("not a model at all"), 0o644)
	if d, err := ReadDesign(p); d != (Design{}) || err == nil {
		t.Fatalf("bad file: got %+v, %v", d, err)
	}

	var huge gguf
	huge.key("general.architecture", ggufString)
	huge.put(uint64(1 << 40)) // claims a terabyte of text
	if _, err := ReadDesign(huge.write(t)); err == nil {
		t.Fatal("expected an error for an impossible length")
	}

	// A piece of a split model is missing: what the first one says is kept,
	// but the weights can't be added up.
	dir := t.TempDir()
	var first gguf
	first.key("general.architecture", ggufString)
	first.text("llama")
	first.number("llama.context_length", 4096)
	first.weight("output.weight", 64)
	d, err := ReadDesign(first.writeTo(t, filepath.Join(dir, "m-00001-of-00002.gguf")))
	if d.Context != 4096 || d.Active != 0 || err == nil {
		t.Fatalf("missing piece: got %+v, %v", d, err)
	}
}

// An ordinary model reads all of itself for each word, except the table that
// turns words into numbers, and every layer remembers every token.
func TestDesignOfAnOrdinaryModel(t *testing.T) {
	var g gguf
	g.key("general.architecture", ggufString)
	g.text("llama")
	g.number("llama.context_length", 131072)
	g.number("llama.block_count", 4)
	g.number("llama.embedding_length", 4096)
	g.number("llama.attention.head_count", 32)
	g.number("llama.attention.head_count_kv", 8)
	g.weight("token_embd.weight", 3200)
	g.weight("blk.0.attn_k.weight", 640)
	g.weight("blk.0.ffn_up.weight", 1280)
	g.weight("output.weight", 6400)
	want := Design{Context: 131072, Layers: 4, Weights: 11520, Active: 8320, Keys: 4 * 8 * 128, Values: 4 * 8 * 128, KVLayers: 4}
	if d, err := ReadDesign(g.write(t)); d != want || err != nil {
		t.Fatalf("got  %+v, %v\nwant %+v", d, err, want)
	}
}

// Without a table of its own for picking the next word, a model uses the first
// one for that and reads all of it. This one has layers that remember only
// the last 512 tokens, and two at the end that reuse the memory of others.
func TestDesignOfASlidingWindowModel(t *testing.T) {
	var g gguf
	g.key("general.architecture", ggufString)
	g.text("gemma4")
	g.number("gemma4.block_count", 8)
	g.number("gemma4.attention.head_count", 8)
	g.number("gemma4.attention.head_count_kv", 2)
	g.number("gemma4.attention.key_length", 512)
	g.number("gemma4.attention.value_length", 512)
	g.number("gemma4.attention.key_length_swa", 256)
	g.number("gemma4.attention.value_length_swa", 256)
	g.number("gemma4.attention.sliding_window", 512)
	g.number("gemma4.attention.shared_kv_layers", 2)
	g.key("gemma4.attention.sliding_window_pattern", ggufArray)
	g.put(uint32(ggufBool))
	g.put(uint64(8))
	g.put([]bool{true, true, false, true, true, false, true, false})
	g.weight("token_embd.weight", 3200)
	g.weight("per_layer_token_embd.weight", 9600)
	g.weight("blk.0.ffn_up.weight", 1280)
	want := Design{Layers: 8, Weights: 14080, Active: 4480, Keys: 2 * 2 * 512, Values: 2 * 2 * 512, KVLayers: 6,
		Window: 512, WindowKeys: 4 * 2 * 256, WindowValues: 4 * 2 * 256}
	if d, err := ReadDesign(g.write(t)); d != want || err != nil {
		t.Fatalf("got  %+v, %v\nwant %+v", d, err, want)
	}
}

// Like Qwen 4 35B: a mixture of experts split over two files, where three
// layers in four keep a fixed-size state and the last one only guesses ahead.
func TestDesignOfAMixtureOfExperts(t *testing.T) {
	dir := t.TempDir()
	var first, second gguf
	first.key("general.architecture", ggufString)
	first.text("qwen4exp")
	first.number("qwen4exp.block_count", 9)
	first.number("qwen4exp.nextn_predict_layers", 1)
	first.number("qwen4exp.attention.head_count", 16)
	first.number("qwen4exp.attention.head_count_kv", 2)
	first.number("qwen4exp.attention.key_length", 256)
	first.number("qwen4exp.attention.value_length", 256)
	first.number("qwen4exp.attention.indexer.key_length", 128)
	first.number("qwen4exp.expert_count", 256)
	first.number("qwen4exp.expert_used_count", 8)
	first.number("qwen4exp.full_attention_interval", 4)
	first.number("qwen4exp.ssm.state_size", 128)
	first.number("qwen4exp.ssm.inner_size", 4096)
	first.weight("per_layer_token_embd.weight", 9600)
	first.weight("token_embd.weight", 1024)
	second.weight("blk.0.ffn_up_exps.weight", 25600)
	second.weight("blk.0.ffn_up_shexp.weight", 512)
	second.weight("output.weight", 2048)
	path := first.writeTo(t, filepath.Join(dir, "m-00001-of-00002.gguf"))
	second.writeTo(t, filepath.Join(dir, "m-00002-of-00002.gguf"))
	want := Design{Layers: 8, Weights: 9600 + 1024 + 25600 + 512 + 2048, Active: 800 + 512 + 2048,
		Keys: 2 * 2 * (256 + 128), Values: 2 * 2 * 256, KVLayers: 2, State: 6 * 128 * 4096 * 4}
	if d, err := ReadDesign(path); d != want || err != nil {
		t.Fatalf("got  %+v, %v\nwant %+v", d, err, want)
	}

	// The list of layers says the same as the interval.
	first.key("qwen4exp.attention.recurrent_layers", ggufArray)
	first.put(uint32(ggufBool))
	first.put(uint64(9))
	first.put([]bool{true, true, true, false, true, true, true, false, false})
	first.writeTo(t, path)
	if d, err := ReadDesign(path); d != want || err != nil {
		t.Fatalf("with a list: got %+v, %v", d, err)
	}

	// The layer that guesses the next words counts only when it is there.
	second.weight("blk.8.nextn.eh_proj.weight", 64)
	second.writeTo(t, filepath.Join(dir, "m-00002-of-00002.gguf"))
	if d, err := ReadDesign(path); !d.MTP || err != nil {
		t.Fatalf("with its MTP layer: got %+v, %v", d, err)
	}
}

// The engine leaves a huge per-layer word table on the disk.
func TestDesignOfAHugeWordTable(t *testing.T) {
	h := ggufHeader{arch: "qwen4exp"}
	d := h.design([]ggufTensor{{name: "per_layer_token_embd.weight", size: 5 << 30}, {name: "output.weight", size: 2048}})
	if d.OnDisk != 5<<30 || d.Weights != 2048 || d.Active != 2048 {
		t.Fatalf("got %+v", d)
	}
}
