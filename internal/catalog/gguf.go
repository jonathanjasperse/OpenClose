package catalog

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

// GGUF value types, from the file format's specification.
const (
	ggufUint8 = iota
	ggufInt8
	ggufUint16
	ggufInt16
	ggufUint32
	ggufInt32
	ggufFloat32
	ggufBool
	ggufString
	ggufArray
	ggufUint64
	ggufInt64
	ggufFloat64
)

// ggufSizes is the byte size of each fixed-size value type.
var ggufSizes = map[uint32]int64{
	ggufUint8: 1, ggufInt8: 1, ggufBool: 1,
	ggufUint16: 2, ggufInt16: 2,
	ggufUint32: 4, ggufInt32: 4, ggufFloat32: 4,
	ggufUint64: 8, ggufInt64: 8, ggufFloat64: 8,
}

// Design is what a model's file says about itself, as far as it decides how
// much memory the model needs and how much of it is read for each word.
type Design struct {
	Context int // longest conversation the model was trained for, in tokens
	Layers  int // layers a graphics card can take a share of
	// MTP is set when the file has a layer of its own that guesses the next
	// words, so the model needs no separate MTP file.
	MTP bool

	Weights int64 // bytes of the model kept in memory while it runs
	OnDisk  int64 // bytes of word tables the engine reads from the disk as needed
	Active  int64 // bytes read for each word it writes

	// How many numbers the conversation memory holds for each token, in its
	// key and value halves, added up over the layers that have one.
	Keys, Values int64
	KVLayers     int
	// Some models have layers that only remember the last Window tokens.
	WindowKeys, WindowValues int64
	Window                   int64
	// And some have layers that sum up a conversation of any length in a state
	// of this many bytes.
	State int64
}

// lazyTable is the size from which the engine leaves a per-layer word table on
// the disk and reads only the rows it needs (llama-server's --lazy-mode auto).
const lazyTable = 4 << 30

// ReadDesign reads a model's design from its GGUF header, and the headers of
// its other pieces if it is split over several files. The weights themselves
// are never read. When something is missing, what was found is returned with
// an error.
func ReadDesign(path string) (Design, error) {
	first, err := readHeader(path)
	if err != nil {
		return first.design(nil), err
	}
	tensors := first.tensors
	_, _, others := splitParts(path)
	for _, o := range others {
		h, err := readHeader(o)
		if err != nil {
			return first.design(nil), err
		}
		tensors = append(tensors, h.tensors...)
	}
	return first.design(tensors), nil
}

// ggufHeader is the part of a model file before its weights.
type ggufHeader struct {
	arch    string
	numbers map[string][]int64 // whole numbers and yes/no values, by name
	tensors []ggufTensor
}

type ggufTensor struct {
	name string
	at   int64 // where it starts among the weights
	size int64
}

func readHeader(path string) (ggufHeader, error) {
	h := ggufHeader{numbers: map[string][]int64{}}
	f, err := os.Open(path)
	if err != nil {
		return h, err
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 1<<18)
	magic := make([]byte, 4)
	if _, err := io.ReadFull(r, magic); err != nil {
		return h, err
	}
	if string(magic) != "GGUF" {
		return h, errors.New("not a GGUF file")
	}
	version, err := readUint(r, 4)
	if err != nil {
		return h, err
	}
	if version < 2 { // version 1 used 32-bit counts and is long obsolete
		return h, errors.New("this GGUF file is too old to read")
	}
	count, err := readUint(r, 8)
	if err != nil {
		return h, err
	}
	values, err := readUint(r, 8)
	if err != nil {
		return h, err
	}
	if count > 1<<20 || values > 1<<20 {
		return h, errors.New("GGUF header is too long")
	}
	for range values {
		if err := h.readValue(r); err != nil {
			return h, err
		}
	}
	for range count {
		t, err := readTensor(r)
		if err != nil {
			return h, err
		}
		h.tensors = append(h.tensors, t)
	}
	// The weights follow the header. Each one runs up to where the next one
	// starts, which holds for every way of compressing them, old or new.
	end, err := f.Seek(0, io.SeekCurrent)
	if err != nil {
		return h, err
	}
	info, err := f.Stat()
	if err != nil {
		return h, err
	}
	align := h.one("general.alignment", 32)
	if align <= 0 || align > 1<<20 {
		align = 32
	}
	start := (end - int64(r.Buffered()) + align - 1) / align * align
	sort.Slice(h.tensors, func(i, j int) bool { return h.tensors[i].at < h.tensors[j].at })
	for i := range h.tensors {
		next := info.Size() - start
		if i+1 < len(h.tensors) {
			next = h.tensors[i+1].at
		}
		h.tensors[i].size = max(next-h.tensors[i].at, 0)
	}
	return h, nil
}

// readValue reads one named value, keeping it if it is a whole number, a yes
// or no, or a short list of them (some values are given per layer). The word
// list is skipped.
func (h *ggufHeader) readValue(r *bufio.Reader) error {
	key, err := readText(r, 1<<16)
	if err != nil {
		return err
	}
	k, err := readUint(r, 4)
	if err != nil {
		return err
	}
	kind := uint32(k)
	switch {
	case key == "general.architecture" && kind == ggufString:
		h.arch, err = readText(r, 256)
		return err
	case strings.HasPrefix(key, "tokenizer."):
		return skipValue(r, kind, 0)
	case ggufSizes[kind] > 0:
		n, err := readWhole(r, kind)
		h.numbers[key] = []int64{n}
		return err
	case kind == ggufArray:
		e, err := readUint(r, 4)
		if err != nil {
			return err
		}
		n, err := readUint(r, 8)
		if err != nil {
			return err
		}
		elem := uint32(e)
		if ggufSizes[elem] == 0 || n > 4096 {
			return skipList(r, elem, n, 0)
		}
		list := make([]int64, n)
		for i := range list {
			if list[i], err = readWhole(r, elem); err != nil {
				return err
			}
		}
		h.numbers[key] = list
		return nil
	}
	return skipValue(r, kind, 0)
}

func readTensor(r *bufio.Reader) (ggufTensor, error) {
	var t ggufTensor
	var err error
	if t.name, err = readText(r, 1<<16); err != nil {
		return t, err
	}
	dims, err := readUint(r, 4)
	if err != nil {
		return t, err
	}
	if dims > 8 {
		return t, errors.New("GGUF header describes an impossible weight")
	}
	if _, err := r.Discard(int(dims)*8 + 4); err != nil { // its shape and type
		return t, err
	}
	at, err := readUint(r, 8)
	if at > math.MaxInt64 {
		return t, errors.New("GGUF header describes an impossible weight")
	}
	t.at = int64(at)
	return t, err
}

// one is a value of the file, or def when the file does not say.
func (h ggufHeader) one(key string, def int64) int64 {
	if v := h.numbers[key]; len(v) > 0 {
		return v[0]
	}
	return def
}

// of is a value of the model's own architecture for one layer. It is given
// once for all layers, or in a list with one for each.
func (h ggufHeader) of(name string, layer int, def int64) int64 {
	v := h.numbers[h.arch+"."+name]
	switch {
	case len(v) == 1:
		return v[0]
	case layer < len(v):
		return v[layer]
	}
	return def
}

// design works out a model's design from its header and all its weights.
func (h ggufHeader) design(tensors []ggufTensor) Design {
	d := Design{Context: int(min(h.of("context_length", 0, 0), 1<<31-1))}
	if h.arch == "" {
		d.Context = 0
		return d
	}
	// Extra layers that only guess the next words don't take part otherwise.
	layers := int(min(max(h.of("block_count", 0, 0)-h.of("nextn_predict_layers", 0, 0), 0), 4096))
	d.Layers = layers

	heads := h.of("attention.head_count", 0, 0)
	width := int64(0)
	if heads > 0 {
		width = h.of("embedding_length", 0, 0) / heads
	}
	d.Window = h.of("attention.sliding_window", 0, 0)
	pattern := h.numbers[h.arch+".attention.sliding_window_pattern"]
	skips := h.numbers[h.arch+".attention.recurrent_layers"]
	every := int(h.of("full_attention_interval", 0, 0))
	state := 4 * h.of("ssm.state_size", 0, 0) * h.of("ssm.inner_size", 0, 0)
	// The last layers of some models reuse the memory of earlier ones.
	for i := range layers - int(min(h.of("attention.shared_kv_layers", 0, 0), int64(layers))) {
		kv := h.of("attention.head_count_kv", i, h.of("attention.head_count", i, 0))
		k := kv * h.of("attention.key_length", i, width)
		v := kv * h.of("attention.value_length", i, width)
		if i < len(skips) && skips[i] != 0 || len(skips) == 0 && every > 0 && (i+1)%every != 0 || k+v == 0 {
			d.State += state
			continue
		}
		k += kv * h.of("attention.indexer.key_length", i, 0)
		d.KVLayers++
		short := false
		switch {
		case d.Window <= 0:
		case len(pattern) == 1 && pattern[0] > 0: // every n-th layer sees everything
			short = int64(i+1)%pattern[0] != 0
		case i < len(pattern):
			short = pattern[i] != 0
		}
		if short {
			d.WindowKeys += kv * h.of("attention.key_length_swa", i, k/max(kv, 1))
			d.WindowValues += kv * h.of("attention.value_length_swa", i, v/max(kv, 1))
			continue
		}
		d.Keys += k
		d.Values += v
	}

	// A mixture-of-experts model reads a few of its experts for each word.
	share := 1.0
	if n, used := h.of("expert_count", 0, 0), h.of("expert_used_count", 0, 0); n > 0 && used > 0 && used < n {
		share = float64(used) / float64(n)
	}
	separate, guesses := false, false
	for _, t := range tensors {
		separate = separate || t.name == "output.weight"
		guesses = guesses || strings.Contains(t.name, ".nextn.")
	}
	// Some files still name the layer after it was left out.
	d.MTP = guesses && h.of("nextn_predict_layers", 0, 0) > 0
	for _, t := range tensors {
		switch {
		case strings.HasPrefix(t.name, "per_layer_token_embd."):
			// One row for each word, so next to nothing is read.
			if t.size > lazyTable {
				d.OnDisk += t.size
				continue
			}
		case strings.HasPrefix(t.name, "token_embd.") && separate:
			// The same. Without a separate output table this one also picks
			// the next word, for which all of it is read.
		case strings.Contains(t.name, "_exps."):
			d.Active += int64(float64(t.size) * share)
		default:
			d.Active += t.size
		}
		d.Weights += t.size
	}
	return d
}

// designs remembers what was read, so a file is only opened again once it
// has changed.
var designs = struct {
	sync.Mutex
	known map[string]knownDesign
}{known: map[string]knownDesign{}}

type knownDesign struct {
	size   int64
	time   time.Time
	design Design
	ok     bool
}

// designOf is ReadDesign with a memory. ok is false when the file could not be
// read in full.
func designOf(path string) (d Design, ok bool) {
	info, err := os.Stat(path)
	if err != nil {
		return Design{}, false
	}
	size, _ := totalSize(path)
	designs.Lock()
	defer designs.Unlock()
	if k, found := designs.known[path]; found && k.size == size && k.time.Equal(info.ModTime()) {
		return k.design, k.ok
	}
	d, err = ReadDesign(path)
	ok = err == nil && d.Active > 0
	designs.known[path] = knownDesign{size, info.ModTime(), d, ok}
	return d, ok
}

func readUint(r *bufio.Reader, width int) (uint64, error) {
	var b [8]byte
	_, err := io.ReadFull(r, b[:width])
	return binary.LittleEndian.Uint64(b[:]), err
}

func readText(r *bufio.Reader, limit uint64) (string, error) {
	n, err := readUint(r, 8)
	if err != nil {
		return "", err
	}
	if n > limit {
		return "", errors.New("GGUF header text is too long")
	}
	b := make([]byte, n)
	_, err = io.ReadFull(r, b)
	return string(b), err
}

// readWhole reads a whole-number value of any width, or a yes or no as 1 or 0.
// Fractions and negative numbers are read as 0, which callers treat as "not
// stated".
func readWhole(r *bufio.Reader, kind uint32) (int64, error) {
	n, err := readUint(r, int(ggufSizes[kind]))
	if err != nil {
		return 0, err
	}
	switch kind {
	case ggufInt8:
		return max(int64(int8(n)), 0), nil
	case ggufInt16:
		return max(int64(int16(n)), 0), nil
	case ggufInt32:
		return max(int64(int32(n)), 0), nil
	case ggufFloat32, ggufFloat64:
		return 0, nil
	}
	return max(int64(n), 0), nil
}

// skipValue moves past one value without keeping it. Word lists are arrays of
// hundreds of thousands of strings, so they are skipped without allocating.
func skipValue(r *bufio.Reader, kind uint32, depth int) error {
	if size := ggufSizes[kind]; size > 0 {
		_, err := r.Discard(int(size))
		return err
	}
	switch kind {
	case ggufString:
		n, err := readUint(r, 8)
		if err != nil {
			return err
		}
		if n > 1<<32 {
			return errors.New("GGUF header text is too long")
		}
		_, err = io.CopyN(io.Discard, r, int64(n))
		return err
	case ggufArray:
		elem, err := readUint(r, 4)
		if err != nil {
			return err
		}
		count, err := readUint(r, 8)
		if err != nil {
			return err
		}
		return skipList(r, uint32(elem), count, depth)
	}
	return errors.New("unknown GGUF value type")
}

func skipList(r *bufio.Reader, elem uint32, count uint64, depth int) error {
	if depth > 4 {
		return errors.New("GGUF header is nested too deeply")
	}
	if count > 1<<32 {
		return errors.New("GGUF header list is too long")
	}
	if size := ggufSizes[elem]; size > 0 {
		_, err := io.CopyN(io.Discard, r, int64(count)*size)
		return err
	}
	for range count {
		if err := skipValue(r, elem, depth+1); err != nil {
			return err
		}
	}
	return nil
}
