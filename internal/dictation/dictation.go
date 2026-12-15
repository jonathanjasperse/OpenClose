// Package dictation transcribes short prompts with the bundled offline model.
// Audio is only passed over stdin. Neither the audio nor the output is logged.
package dictation

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"openclose/internal/paths"
	"openclose/internal/procutil"
)

const (
	sampleRate = 16000
	maxBytes   = 121 * sampleRate * 2 // two minutes plus recorder padding
)

var (
	noSpeech = errors.New("I couldn't hear any speech. Check your microphone and try again.")
	invalid  = errors.New("This recording couldn't be read. Try dictating a shorter message.")
)

// The webview sends mono, 16-bit samples. Construct the header here so the
// helper always receives a bounded WAV with a known format.
func wav(encoded string) ([]byte, error) {
	if len(encoded) > base64.StdEncoding.EncodedLen(maxBytes) {
		return nil, invalid
	}
	pcm, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(pcm)%2 != 0 || len(pcm) > maxBytes {
		return nil, invalid
	}
	// Avoid inventing words for a muted microphone or a single click.
	audible := 0
	for i := 0; i < len(pcm); i += 2 {
		v := int16(binary.LittleEndian.Uint16(pcm[i:]))
		if v > 120 || v < -120 {
			audible++
		}
	}
	if len(pcm) < sampleRate/2 || audible < 160 {
		return nil, noSpeech
	}
	b := new(bytes.Buffer)
	b.Grow(44 + len(pcm))
	b.WriteString("RIFF")
	_ = binary.Write(b, binary.LittleEndian, uint32(36+len(pcm)))
	b.WriteString("WAVEfmt ")
	_ = binary.Write(b, binary.LittleEndian, struct {
		Size                 uint32
		Format, Channels     uint16
		Rate, BytesPerSecond uint32
		BlockAlign, Bits     uint16
	}{16, 1, 1, sampleRate, sampleRate * 2, 2, 16})
	b.WriteString("data")
	_ = binary.Write(b, binary.LittleEndian, uint32(len(pcm)))
	b.Write(pcm)
	return b.Bytes(), nil
}

// Only one worker can own the microphone transcript. A late cancellation
// from a previous composer must never interrupt a new recording.
type Transcriber struct {
	mu     sync.Mutex
	id     string
	cancel context.CancelFunc
}

func (t *Transcriber) Stop(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.cancel != nil && (id == "" || t.id == id) {
		t.cancel()
	}
}

func (t *Transcriber) Run(parent context.Context, id, encoded string) (string, error) {
	if id == "" {
		return "", invalid
	}
	t.mu.Lock()
	if t.cancel != nil {
		t.mu.Unlock()
		return "", errors.New("Please wait for the previous dictation to finish.")
	}
	ctx, cancel := context.WithTimeout(parent, 90*time.Second)
	t.id, t.cancel = id, cancel
	t.mu.Unlock()
	defer func() {
		cancel()
		t.mu.Lock()
		t.id, t.cancel = "", nil
		t.mu.Unlock()
	}()

	audio, err := wav(encoded)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(paths.ResourcesDir(), "dictation")
	exe := "whisper-cli"
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	if !paths.Exists(filepath.Join(dir, exe)) || !paths.Exists(filepath.Join(dir, "model.bin")) {
		return "", errors.New("Voice dictation is missing. Reinstall OpenClose to restore it.")
	}
	// For stdin, the CLI otherwise assumes the output basename is also "-"
	// and suppresses normal stdout. No output file formats are enabled.
	cmd := exec.CommandContext(ctx, filepath.Join(dir, exe), "-m", "model.bin", "-ng", "-t", "4", "-l", "auto", "-nt", "-np", "-of", "prompt", "-f", "-")
	cmd.Dir = dir
	cmd.Stdin = bytes.NewReader(audio)
	procutil.Prepare(cmd)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err = cmd.Start(); err == nil {
		procutil.Adopt(cmd)
		err = cmd.Wait()
	}
	if ctx.Err() != nil {
		return "", errors.New("Dictation stopped. Try a shorter recording.")
	}
	if err != nil {
		return "", errors.New("I couldn't turn that recording into text. Try again in a moment.")
	}
	text := strings.Join(strings.Fields(out.String()), " ")
	switch strings.ToLower(text) {
	case "", "[blank_audio]", "[silence]", "(silence)", "[music]", "(music)":
		return "", noSpeech
	}
	return text, nil
}
