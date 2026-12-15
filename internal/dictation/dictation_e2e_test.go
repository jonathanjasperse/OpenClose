//go:build e2e

package dictation

import (
	"context"
	"encoding/base64"
	"os"
	"strings"
	"testing"
)

// OPENCLOSE_TEST_SPEECH is the upstream whisper.cpp samples/jfk.wav fixture
// (16 kHz mono PCM). This never accesses the computer's microphone.
func TestE2EDictation(t *testing.T) {
	sample := os.Getenv("OPENCLOSE_TEST_SPEECH")
	if sample == "" {
		t.Skip("provide OPENCLOSE_TEST_SPEECH and OPENCLOSE_RESOURCES_DIR")
	}
	audio, err := os.ReadFile(sample)
	if err != nil {
		t.Fatal(err)
	}
	pos := strings.Index(string(audio), "data")
	if pos < 0 || pos+8 >= len(audio) {
		t.Fatal("missing PCM data")
	}
	var tr Transcriber
	text, err := tr.Run(context.Background(), "sample", base64.StdEncoding.EncodeToString(audio[pos+8:]))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ToLower(text), "your country") {
		t.Fatalf("unexpected transcript %q", text)
	}
}
