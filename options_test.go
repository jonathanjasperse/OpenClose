package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"openclose/internal/catalog"
	"openclose/internal/hardware"
	"openclose/internal/store"
)

func TestValidateOptions(t *testing.T) {
	for _, o := range []store.ModelOptions{
		{},
		{Context: 4096, KeyBits: 8, ValueBits: 4},
		{Context: maxContext, KeyBits: 32, ValueBits: 16},
		{KeyBits: 4}, // the value half stays on Auto
		{Threads: 12, BatchThreads: 24, Batch: 2048, CacheMB: 8192, GPU: "on", MTP: "off", IdleMinutes: 60},
		{CacheMB: -1, GPU: "off", IdleMinutes: -1},
	} {
		if err := validateOptions(o); err != nil {
			t.Errorf("%+v rejected: %v", o, err)
		}
	}
	for _, o := range []store.ModelOptions{
		{Context: 4095},
		{Context: maxContext + 1},
		{KeyBits: 5},
		{ValueBits: 2},
		{Threads: -1},
		{BatchThreads: 100000},
		{Batch: -5},
		{CacheMB: -2},
		{IdleMinutes: -2},
		{GPU: "yes"},
		{MTP: "yes"},
	} {
		if validateOptions(o) == nil {
			t.Errorf("%+v accepted", o)
		}
	}
}

// modelFile writes the header of a model file, with nothing behind it.
func modelFile(t *testing.T, numbers map[string]uint32) string {
	t.Helper()
	var b bytes.Buffer
	put := func(v any) { _ = binary.Write(&b, binary.LittleEndian, v) }
	text := func(s string) { put(uint64(len(s))); b.WriteString(s) }
	b.WriteString("GGUF")
	put(uint32(3))
	put(uint64(0))
	put(uint64(len(numbers) + 1))
	text("general.architecture")
	put(uint32(8)) // text
	text("llama")
	for k, n := range numbers {
		text("llama." + k)
		put(uint32(4)) // a whole number
		put(n)
	}
	p := filepath.Join(t.TempDir(), "Test-8B-Q4.gguf")
	if err := os.WriteFile(p, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPlanModel(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	m, err := catalog.AddCustom(modelFile(t, map[string]uint32{"context_length": 65536, "block_count": 32,
		"embedding_length": 4096, "attention.head_count": 32, "attention.head_count_kv": 8}))
	if err != nil {
		t.Fatal(err)
	}
	a, hw := &App{}, hardware.Detect()

	auto := a.PlanModel(m.ID, store.ModelOptions{})
	if auto.Max != 65536 || auto.Threads != hw.Threads || auto.HasMTP || auto.RAM != int64(hw.RAM) {
		t.Errorf("%+v", auto)
	}
	if auto.Use.Threads < 1 || auto.Use.Context < 8192 || auto.Use.Memory <= 0 {
		t.Errorf("Auto should settle everything: %+v", auto.Use)
	}
	// With nothing chosen, both sides say the same.
	same := auto.Use
	same.Memory, same.Tight, same.Checkpoints = 0, false, 0
	if auto.Auto != same {
		t.Errorf("\n use %+v\nauto %+v", same, auto.Auto)
	}

	// What is chosen is used, and Auto still says what it would pick instead.
	p := a.PlanModel(m.ID, store.ModelOptions{Context: 65536, KeyBits: 32, Threads: 1, IdleMinutes: -1})
	if p.Use.Context != 65536 || p.Use.KeyBits != 32 || p.Use.Threads != 1 || p.Use.IdleMinutes != -1 {
		t.Errorf("%+v", p.Use)
	}
	if p.Auto.KeyBits == 32 || p.Auto.Threads != auto.Use.Threads || p.Auto.IdleMinutes < 15 {
		t.Errorf("%+v", p.Auto)
	}
	if short := a.PlanModel(m.ID, store.ModelOptions{Context: 4096}); short.Use.Context != 4096 || short.Auto.Context != auto.Use.Context {
		t.Errorf("Auto should say what it would pick instead of 4096: %+v", short)
	}
	if p.Use.Memory <= auto.Use.Memory {
		t.Errorf("a longer and more precise conversation should take more memory: %d and %d", p.Use.Memory, auto.Use.Memory)
	}
}

func TestPlanModelForUnknownModel(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	if p := (&App{}).PlanModel("no-such-model", store.ModelOptions{}); p.Max != maxContext || p.Use.Context < 8192 {
		t.Fatalf("got %+v", p)
	}
}
