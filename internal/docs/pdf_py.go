package docs

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"openclose/internal/paths"
	"openclose/internal/procutil"
	"openclose/internal/search"
)

// TextCachePath is where a document's extracted text is saved. The "v2" marks
// text read by the pypdf-based reader; older saved text (from the built-in
// reader, which garbled some PDFs) is ignored and re-read.
func TextCachePath(fileID string) string {
	return filepath.Join(paths.Sub("files", "text"), fileID+".v2.txt")
}

// pypdfText reads a PDF with pypdf on the bundled Python. ok is false when the
// bundled reader isn't available, so the caller falls back to the Go reader.
func pypdfText(path string) (text string, err error, ok bool) {
	py := search.PythonPath()
	script := filepath.Join(paths.ResourcesDir(), "pdf", "pdftext.py")
	if !paths.Exists(py) || !paths.Exists(script) {
		return "", nil, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, py, script, path)
	cmd.Env = append(os.Environ(), "PYTHONIOENCODING=utf-8", "PYTHONNOUSERSITE=1", "PYTHONDONTWRITEBYTECODE=1")
	procutil.Prepare(cmd)
	out, runErr := cmd.Output()
	if ctx.Err() != nil {
		return "", errors.New("this PDF took too long to read — it may be very large or damaged"), true
	}
	if runErr != nil {
		var ee *exec.ExitError
		if errors.As(runErr, &ee) {
			switch ee.ExitCode() {
			case 3:
				return "", errors.New("this PDF is password-protected. Remove the password (or print it to a new PDF) and try again"), true
			case 4:
				return "", errors.New("this PDF seems damaged or isn't really a PDF"), true
			}
		}
		return "", nil, false // unexpected problem with the reader: use the fallback
	}
	text = strings.TrimSpace(string(out))
	if len(text) < 20 {
		return "", errors.New("this PDF seems to contain only scanned images, so there's no text to read. Try attaching photos of the pages instead"), true
	}
	return text, nil, true
}
