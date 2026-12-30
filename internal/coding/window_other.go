//go:build !windows

package coding

// Looking at and working app windows, and REAPER, aren't available here
// yet: apps run as before, and the window tools aren't offered.

import (
	"context"
	"errors"
	"image"
	"io/fs"
)

func desktopApps() bool { return false }

type desktop struct{}

func (d *desktop) close() {}

type windowState struct{}

func pictureOf(uintptr) (image.Image, error) { return nil, errNoWindows }

var errNoWindows = errors.New("looking at app windows works only on Windows for now")

func (l *Live) startApp(b *box, dir, line string, env []string) (*process, error) {
	return startProcess(b, dir, line, env)
}

func (l *Live) hasWindow(*app) string { return "" }

func (l *Live) anyWindow() bool { return false }

func (l *Live) lookAt(which, did string, budget int, vision bool) (string, error) {
	return "", errNoWindows
}

func (l *Live) clickWindow(which, at, to string, budget int, vision bool) (string, error) {
	return "", errNoWindows
}

func (l *Live) typeWindow(which, at, text, keys string, budget int, vision bool) (string, error) {
	return "", errNoWindows
}

func (l *Live) windowShot(which string) (picture, string, error) {
	return picture{}, "", errNoWindows
}

func (l *Live) editorCheck(ctx context.Context, r *reaperRun, name string, vision bool) (string, []string, error) {
	return "", nil, nil
}

// reaperPath is where REAPER is installed: testing plugins in it works
// only on Windows for now.
func reaperPath() string { return "" }

func (l *Live) startReaper(ctx context.Context, fsys fs.FS, rel string) (*reaperRun, error) {
	return nil, errors.New("testing plugins in REAPER works only on Windows for now")
}

func (r *reaperRun) unblock() string { return "" }
