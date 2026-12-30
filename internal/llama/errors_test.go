package llama

import (
	"errors"
	"strings"
	"testing"
)

func logOf(lines ...string) *ring {
	r := newRing(50)
	for _, l := range lines {
		r.add(l)
	}
	return r
}

func TestNewerModelIsExplainedAndNotRetried(t *testing.T) {
	// The lines llama-server printed for a model newer than the engine.
	r := logOf(
		"0.00.073 I srv    load_model: loading model 'model-00001-of-00003.gguf'",
		"0.00.211 E llama_model_load: error loading model: error loading model vocabulary: unknown pre-tokenizer type: 'qwen4'",
		"0.00.384 E srv    load_model: failed to load model",
		"0.00.385 E srv  server_run_i: exiting due to model loading error",
	)
	var known plainError
	if err := r.lastError(); !errors.As(err, &known) || !known.final || !strings.Contains(known.msg, "newer than the AI engine") {
		t.Fatalf("got %v", err)
	}
}

func TestDamagedAndMissingFilesAreExplained(t *testing.T) {
	for line, want := range map[string]string{
		"0.38 E llama_model_load: error loading model: tensor 'token_embd.weight' data is not within the file bounds, model is corrupted or incomplete": "damaged or only partly there",
		"0.26 E gguf_init_from_reader: failed to read header":                                          "damaged or only partly there",
		"0.25 E gguf_init_from_file: failed to open GGUF file 'D:/x.gguf' (No such file or directory)": "moved, renamed or deleted",
	} {
		var known plainError
		if err := logOf(line, "0.38 E srv  server_run_i: exiting due to model loading error").lastError(); !errors.As(err, &known) || !known.final || !strings.Contains(known.msg, want) {
			t.Errorf("%s\ngot %v", line, err)
		}
	}
}

func TestMemoryAndOtherFailures(t *testing.T) {
	var known plainError
	err := logOf("0.01 E ggml_backend: failed to allocate buffer of size 9000 MiB").lastError()
	if !errors.As(err, &known) || known.final || !strings.Contains(known.msg, "enough memory") {
		t.Fatalf("memory: got %v", err)
	}
	// Anything else keeps the engine's own line for the logs, with no hint.
	err = logOf("0.01 E something unexpected happened").lastError()
	if errors.As(err, &known) || !strings.HasPrefix(err.Error(), "Engine stopped: ") {
		t.Fatalf("other: got %v", err)
	}
	if err := logOf().lastError(); err == nil || errors.As(err, &known) {
		t.Fatalf("empty: got %v", err)
	}
}
