package dictation

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"strings"
	"testing"
)

func TestPromptAudio(t *testing.T) {
	pcm := bytes.Repeat([]byte{0, 20}, sampleRate)
	b, err := wav(base64.StdEncoding.EncodeToString(pcm))
	if err != nil {
		t.Fatal(err)
	}
	if string(b[:4]) != "RIFF" || string(b[8:16]) != "WAVEfmt " || string(b[36:40]) != "data" || !bytes.Equal(b[44:], pcm) {
		t.Fatal("unexpected WAV data")
	}
	for pos, want := range map[int]uint32{4: 36 + uint32(len(pcm)), 24: 16000, 28: 32000, 40: uint32(len(pcm))} {
		if got := binary.LittleEndian.Uint32(b[pos:]); got != want {
			t.Errorf("at %d got %d want %d", pos, got, want)
		}
	}
}

func TestRejectInvalidOrSilent(t *testing.T) {
	for _, s := range []string{"not audio", "AA==", strings.Repeat("a", base64.StdEncoding.EncodedLen(maxBytes)+1)} {
		if _, err := wav(s); err != invalid {
			t.Errorf("expected invalid audio, got %v", err)
		}
	}
	for _, pcm := range [][]byte{nil, bytes.Repeat([]byte{42}, 2000), make([]byte, sampleRate*2)} {
		if _, err := wav(base64.StdEncoding.EncodeToString(pcm)); err != noSpeech {
			t.Errorf("expected no speech, got %v", err)
		}
	}
}

func TestScopedCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tr := Transcriber{id: "current", cancel: cancel}
	tr.Stop("older")
	if ctx.Err() != nil {
		t.Fatal("late cancellation stopped another prompt")
	}
	tr.Stop("current")
	if ctx.Err() == nil {
		t.Fatal("session still active")
	}
}
