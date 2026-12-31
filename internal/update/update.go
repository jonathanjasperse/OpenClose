// Package update asks OpenClose's page on GitHub whether a newer version is
// out, and says which file of it is for this computer. It sends nothing about
// the user. The app downloads the file only when the user asks for it.
package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const releases = "https://github.com/jonathanjasperse/OpenClose/releases"

// latest is a variable so that tests can ask a server of their own.
var latest = "https://api.github.com/repos/jonathanjasperse/OpenClose/releases/latest"

// Release is a published version, with its installer for one kind of computer.
type Release struct {
	Version string
	Name    string // of the installer
	Size    int64
	SHA256  string
}

// URL is where the installer is. It is put together here rather than taken
// from GitHub's answer, so nothing else can ever be downloaded.
func (r Release) URL() string { return releases + "/download/v" + r.Version + "/" + r.Name }

// Page says what is new in this version.
func (r Release) Page() string { return releases + "/tag/v" + r.Version }

var client = &http.Client{Timeout: 20 * time.Second}

// Latest returns the newest version. It returns nil if there is no installer
// in it for this kind of computer (yet: the ones for the Mac are added a while
// after the others).
func Latest(ctx context.Context, goos, goarch string) (*Release, error) {
	failed := errors.New("Couldn't ask GitHub for the newest version. Check your internet connection and try again.")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, latest, nil)
	if err != nil {
		return nil, failed
	}
	req.Header.Set("User-Agent", "OpenClose")
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, failed
	}
	defer resp.Body.Close()
	var got struct {
		Tag    string `json:"tag_name"`
		Assets []struct {
			Name   string `json:"name"`
			State  string `json:"state"`
			Size   int64  `json:"size"`
			Digest string `json:"digest"`
		} `json:"assets"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&got) != nil {
		return nil, failed
	}
	r := &Release{Version: strings.TrimPrefix(got.Tag, "v")}
	if _, ok := parts(r.Version); !ok {
		return nil, failed
	}
	if r.Name = installer(r.Version, goos, goarch); r.Name == "" {
		return nil, nil
	}
	for _, a := range got.Assets {
		sum := strings.TrimPrefix(a.Digest, "sha256:")
		if a.Name == r.Name && a.State == "uploaded" && a.Size > 0 && checksum.MatchString(sum) {
			r.Size, r.SHA256 = a.Size, sum
			return r, nil
		}
	}
	return nil, nil
}

var checksum = regexp.MustCompile(`^[0-9a-f]{64}$`)

// installer is what the release scripts call the file for a computer.
func installer(version, goos, goarch string) string {
	switch goos + "/" + goarch {
	case "windows/amd64":
		return "OpenClose-Setup-" + version + ".exe"
	case "darwin/arm64":
		return "OpenClose-" + version + "-macOS-arm64.dmg"
	case "darwin/amd64":
		return "OpenClose-" + version + "-macOS-x64.dmg"
	}
	return ""
}

// Newer reports whether version a comes after version b.
func Newer(a, b string) bool {
	x, ok := parts(a)
	y, ok2 := parts(b)
	if !ok || !ok2 {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return x[i] > y[i]
		}
	}
	return false
}

func parts(version string) (n [3]int, ok bool) {
	list := strings.Split(version, ".")
	if len(list) != len(n) {
		return n, false
	}
	for i, s := range list {
		v, err := strconv.ParseUint(s, 10, 16)
		if err != nil {
			return n, false
		}
		n[i] = int(v)
	}
	return n, true
}

// Path is where the installer goes in dir, in a folder named for its version.
func (r Release) Path(dir string) string { return filepath.Join(dir, r.Version, r.Name) }

// Downloaded reports whether the whole installer is there.
func (r Release) Downloaded(dir string) bool {
	st, err := os.Stat(r.Path(dir))
	return err == nil && st.Size() == r.Size
}

// Check reads the installer once more, right before it is started, and
// deletes it if it isn't the published one.
func (r Release) Check(dir string) error {
	f, err := os.Open(r.Path(dir))
	if err != nil {
		return errors.New("The update isn't there any more. Download it again.")
	}
	h := sha256.New()
	_, err = io.Copy(h, f)
	f.Close()
	if err != nil {
		return fmt.Errorf("The update couldn't be read (%v). Try again.", err)
	}
	if hex.EncodeToString(h.Sum(nil)) != r.SHA256 {
		os.Remove(r.Path(dir))
		return errors.New("The update was damaged on this computer, so it was deleted. Download it again.")
	}
	return nil
}

// Tidy deletes the installers in dir, except those of versions newer than this
// one, which the user may still want.
func Tidy(dir, version string) {
	list, _ := os.ReadDir(dir)
	for _, e := range list {
		if !Newer(e.Name(), version) {
			_ = os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
}
