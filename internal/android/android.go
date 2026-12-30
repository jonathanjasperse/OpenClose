// Package android looks after the tools for making Android apps: Java, Gradle,
// adb and the emulator with its picture of a phone. The user installs them with
// one button in Settings, after reading Google's license, and what Android
// Studio has put on the computer already is used instead of being downloaded.
//
// The tools go in a folder of their own, where the programs coding mode runs
// can read but not change them. Everything else a project needs, such as the
// Android version it is built for, Gradle downloads by itself when it builds.
package android

import (
	"archive/zip"
	"context"
	"crypto/sha1"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"openclose/internal/download"
	"openclose/internal/paths"
)

// ID is what a download of the tools is called in progress reports.
const ID = "android-tools"

// GradleVersion, PluginVersion and SDKVersion go together, and are what the AI
// is told to make new projects with. They were built and run together before
// they were written here, so change them together too.
const (
	GradleVersion = "9.9.4"
	PluginVersion = "9.5.3"
	SDKVersion    = 36
)

// part is one of the tools.
type part struct {
	name string
	item download.Item
	// to is where what is in the archive goes in the tools' folder, and key a
	// file that is there once it is installed.
	to, key string
	size    int64 // on disk, about
}

// phoneImage is the emulator's phone: plain Android 15, without Google's apps.
// Android 17's takes 4 GB of memory whatever it is told, and 7 GB on disk once
// it is set up, where Android 15's takes 2.5 and 3.4 GB. Apps made for newer
// versions run on it too.
const (
	phoneImage = "system-images/android-35/default/x86_64"
	phoneAPI   = 35
	phoneDisk  = 3400 << 20 // what coding mode saves of it, ready to start
)

// Each is one fixed version, checked against the checksum its publisher gives.
var parts = []part{
	{"java", download.Item{URL: "https://github.com/adoptium/temurin17-binaries/releases/download/jdk-17.0.21.1%2B2/OpenJDK17U-jdk_x64_windows_hotspot_17.0.21.1_2.zip",
		Size: 191150540, SHA256: "eafba0944f777abdc74d5aad16049c9b5a1275b6ce99e2939ba9f7f3e6f08c87"}, "java", "bin/java.exe", 305 << 20},
	{"gradle", download.Item{URL: "https://services.gradle.org/distributions/gradle-" + GradleVersion + "-bin.zip",
		Size: 135071037, SHA256: "b2e9488498a2495d12f499d55c9a16fc48b1961ef051d384e13276e333de9f9b"}, "gradle", "bin/gradle.bat", 147 << 20},
	{"adb", download.Item{URL: "https://dl.google.com/android/repository/platform-tools_r37.0.3-win.zip",
		Size: 8188601, SHA1: "7fea85bc18d0480bc81d3603952d666f49496e5a"}, "sdk/platform-tools", "adb.exe", 18 << 20},
	{"emulator", download.Item{URL: "https://dl.google.com/android/repository/emulator-windows_x64-16970787.zip",
		Size: 456613348, SHA1: "7599293267e61ce67423f87848ff8219da09258b"}, "sdk/emulator", "emulator.exe", 1100 << 20},
	{"phone", download.Item{URL: "https://dl.google.com/android/repository/sys-img/android/x86_64-35_r02.zip",
		Size: 782404023, SHA1: "2d857d170c0d1b827149565da34b3383e5306f7f"}, "sdk/" + phoneImage, "system.img", 2300 << 20},
}

// Supported says whether this computer can have the tools. The emulator's phone
// is made for Intel and AMD processors.
func Supported() bool { return runtime.GOOS == "windows" && runtime.GOARCH == "amd64" }

func dir(sub ...string) string {
	return filepath.Join(append([]string{paths.AndroidDir()}, sub...)...)
}

func (p part) dir() string { return dir(filepath.FromSlash(p.to)) }
func (p part) installed() bool {
	return paths.Exists(filepath.Join(p.dir(), filepath.FromSlash(p.key)))
}
func (p part) archive() string { return dir("download", p.name+".zip") }
func (p part) download() download.Item {
	it := p.item
	it.Dest = p.archive()
	return it
}

// Tools is where everything is, each found or "".
type Tools struct {
	Java   string // the folder with bin in it
	Gradle string // the folder with bin in it
	ADB    string // the folder adb is in
	// Emulator is the folder the emulator is in, and Image the phone's, with
	// Android's API level. They come from the same place, because an older
	// emulator can't run a newer phone.
	Emulator, Image string
	API             int
	// SDKs are Android Studio's folders, whose Android versions builds can use.
	SDKs []string
}

// Ready says whether nothing is missing.
func (t Tools) Ready() bool {
	return t.Java != "" && t.Gradle != "" && t.ADB != "" && t.Emulator != "" && t.Image != ""
}

// studios are the places Android Studio keeps its tools in, and studioJava the
// Java that comes with it. Tests put others here.
var studios = func() []string {
	list := []string{os.Getenv("ANDROID_HOME"), os.Getenv("ANDROID_SDK_ROOT")}
	if d := os.Getenv("LOCALAPPDATA"); d != "" {
		list = append(list, filepath.Join(d, "Android", "Sdk"))
	}
	return list
}

var studioJava = func() string {
	for _, env := range []string{"ProgramW6432", "ProgramFiles"} {
		if d := os.Getenv(env); d != "" {
			return filepath.Join(d, "Android", "Android Studio", "jbr")
		}
	}
	return ""
}

// Find looks for the tools: OpenClose's own first, then Android Studio's.
func Find() Tools {
	var t Tools
	if !Supported() {
		return t
	}
	own := map[string]string{}
	for _, p := range parts {
		if p.installed() {
			own[p.name] = p.dir()
		}
	}
	t.Java, t.Gradle, t.ADB = own["java"], own["gradle"], own["adb"]
	if own["emulator"] != "" && own["phone"] != "" {
		t.Emulator, t.Image, t.API = own["emulator"], own["phone"], phoneAPI
	}
	if d := studioJava(); t.Java == "" && d != "" && paths.Exists(filepath.Join(d, "bin", "java.exe")) {
		t.Java = d
	}
	seen := map[string]bool{}
	for _, sdk := range studios() {
		key := strings.ToLower(filepath.Clean(sdk))
		if sdk == "" || !filepath.IsAbs(sdk) || seen[key] || !paths.Exists(filepath.Join(sdk, "platform-tools")) {
			continue
		}
		seen[key] = true
		t.SDKs = append(t.SDKs, sdk)
		if t.ADB == "" && paths.Exists(filepath.Join(sdk, "platform-tools", "adb.exe")) {
			t.ADB = filepath.Join(sdk, "platform-tools")
		}
		if t.Emulator == "" && paths.Exists(filepath.Join(sdk, "emulator", "emulator.exe")) {
			if image, api := newestImage(sdk); image != "" {
				t.Emulator, t.Image, t.API = filepath.Join(sdk, "emulator"), image, api
			}
		}
	}
	return t
}

var imageAPI = regexp.MustCompile(`^android-(\d+)(\.\d+)?$`)

// newestImage is the newest phone in an Android SDK that will do: Android 12 or
// newer, whose shell knows the commands used here, and not one with the Play
// Store, which lets nobody in without a tap on its screen. Android 17 and newer
// need more memory, so they are taken only when there is no other.
func newestImage(sdk string) (string, int) {
	best, api := "", 30
	for _, kind := range []string{"google_apis", "default"} {
		found, _ := filepath.Glob(filepath.Join(sdk, "system-images", "android-*", kind, "x86_64", "system.img"))
		for _, f := range found {
			image := filepath.Dir(f)
			m := imageAPI.FindStringSubmatch(filepath.Base(filepath.Dir(filepath.Dir(image))))
			if m == nil {
				continue
			}
			n, _ := strconv.Atoi(m[1])
			if n > api && (n < 37 || best == "") || n > 30 && n < 37 && api >= 37 {
				best, api = image, n
			}
		}
	}
	return best, api
}

// missing are the parts to download.
func missing() []part {
	t := Find()
	have := map[string]bool{"java": t.Java != "", "gradle": t.Gradle != "", "adb": t.ADB != "",
		"emulator": t.Emulator != "", "phone": t.Image != ""}
	var out []part
	for _, p := range parts {
		if !have[p.name] && !p.installed() {
			out = append(out, p)
		}
	}
	return out
}

// Status is what Settings shows.
type Status struct {
	Supported bool `json:"supported"`
	Ready     bool `json:"ready"`
	// Download is how much there is still to download, and Disk about how much
	// room that takes once it is unpacked, both in bytes.
	Download int64 `json:"download"`
	Disk     int64 `json:"disk"`
	// Own is how much OpenClose's own copies take up, about, so that they can
	// be removed.
	Own int64 `json:"own"`
	// Studio says that some of it comes from Android Studio.
	Studio bool `json:"studio"`
	// Accepted says that Google's license has been accepted already.
	Accepted bool `json:"accepted"`
}

// Now is how things stand.
func Now() Status {
	s := Status{Supported: Supported()}
	if !s.Supported {
		return s
	}
	t := Find()
	s.Accepted = Accepted()
	s.Ready = t.Ready() && s.Accepted
	for _, p := range missing() {
		s.Download += p.item.Size
		s.Disk += p.size
	}
	if s.Download > 0 {
		s.Disk += phoneDisk
	}
	for _, p := range parts {
		if p.installed() {
			s.Own += p.size
		}
	}
	if s.Own > 0 && s.Ready {
		s.Own += phoneDisk
	}
	for _, d := range []string{t.Java, t.ADB, t.Emulator} {
		if d != "" && !paths.Within(d, paths.AndroidDir()) {
			s.Studio = true
		}
	}
	return s
}

// Downloads are the archives to fetch.
func Downloads() []download.Item {
	var items []download.Item
	for _, p := range missing() {
		items = append(items, p.download())
	}
	return items
}

// Room is how much free space installing takes: the archives and what comes out
// of them are there at the same time.
func Room() int64 {
	s := Now()
	return s.Download + s.Disk
}

var installMu sync.Mutex

// Install unpacks what was downloaded. The download checked the checksums.
func Install() error {
	installMu.Lock()
	defer installMu.Unlock()
	for _, p := range parts {
		if p.installed() || !paths.Exists(p.archive()) {
			continue
		}
		if err := unpack(p.archive(), p.dir()); err != nil {
			return errors.New("The Android tools could not be unpacked. Check that there is enough free disk space and try again.")
		}
		_ = os.Remove(p.archive())
	}
	// The emulator takes a folder for an Android SDK only when this is in it.
	if err := os.MkdirAll(dir("sdk", "platforms"), 0o755); err != nil {
		return errors.New("The Android tools could not be installed. Check that there is enough free disk space and try again.")
	}
	if !Find().Ready() {
		return errors.New("Some of the Android tools are missing. Try installing them again.")
	}
	return nil
}

// Remove deletes OpenClose's own copies. Android Studio's are left alone.
func Remove() error {
	installMu.Lock()
	defer installMu.Unlock()
	return os.RemoveAll(paths.AndroidDir())
}

// unpack puts an archive in a folder, or nothing. Everything in these archives
// is in one folder, which is left out.
func unpack(archive, to string) error {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer z.Close()
	part := to + ".part"
	if err := os.RemoveAll(part); err != nil {
		return err
	}
	fail := func(err error) error {
		_ = os.RemoveAll(part)
		return err
	}
	if err := os.MkdirAll(part, 0o755); err != nil {
		return err
	}
	for _, f := range z.File {
		_, name, inside := strings.Cut(f.Name, "/")
		if !inside || name == "" {
			continue
		}
		name = filepath.FromSlash(name)
		if !filepath.IsLocal(name) {
			return fail(errors.New("unexpected path in the archive"))
		}
		dst := filepath.Join(part, name)
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(dst, 0o755); err != nil {
				return fail(err)
			}
			continue
		}
		if err := extract(f, dst); err != nil {
			return fail(err)
		}
	}
	if err := os.RemoveAll(to); err != nil {
		return fail(err)
	}
	// A virus scanner can hold new files open for a moment.
	for try := 0; ; try++ {
		if err = os.Rename(part, to); err == nil || try == 20 {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if err != nil {
		return fail(err)
	}
	return nil
}

func extract(f *zip.File, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := f.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// repository is Google's list of the Android tools, which has their license.
var repository = "https://dl.google.com/android/repository/repository2-3.xml"

const licenseID = "android-sdk-license"

// Accept notes that the user accepted this license, in the way Google's own
// tools do: with its checksum. Gradle looks for it before it downloads the
// Android version a project needs.
func Accept(text string) error {
	file := LicenseFile()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return errors.New("The license couldn't be saved. Check that there is enough free disk space and try again.")
	}
	return os.WriteFile(file, []byte("\n"+licenseSum(text)), 0o644)
}

// LicenseFile is where that is kept.
func LicenseFile() string { return dir("licenses", licenseID) }

// Accepted says whether the user accepted the license, here or in Android
// Studio.
func Accepted() bool { return AcceptedLicense() != "" }

// AcceptedLicense is the file that says so, or "".
func AcceptedLicense() string {
	files := []string{LicenseFile()}
	for _, sdk := range Find().SDKs {
		files = append(files, filepath.Join(sdk, "licenses", licenseID))
	}
	for _, f := range files {
		if paths.Exists(f) {
			return f
		}
	}
	return ""
}

// licenseSum is the checksum Google's tools know a license by: of its text with
// the line breaks inside paragraphs and the extra spaces taken out.
func licenseSum(text string) string {
	var b strings.Builder
	last := 'x'
	for _, r := range strings.ReplaceAll(text, "\r\n", "\n") {
		if !((r == ' ' || r == '\t') && (last == ' ' || last == '\t' || last == '\n')) {
			b.WriteRune(r)
		}
		last = r
	}
	paragraphs := strings.Split(b.String(), "\n")
	text = ""
	for i, line := range paragraphs {
		switch {
		case i == 0:
		case line != "" && paragraphs[i-1] != "": // one line break
			text += " "
		default:
			text += "\n"
		}
		text += line
	}
	for strings.Contains(text, "  ") {
		text = strings.ReplaceAll(text, "  ", " ")
	}
	return fmt.Sprintf("%x", sha1.Sum([]byte(strings.TrimSpace(text))))
}

// License is the license Google gives the Android tools out under, as it is
// today, for the user to read before they accept it.
func License(ctx context.Context) (string, error) {
	problem := errors.New("Google's license couldn't be loaded. Check your internet connection and try again.")
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, repository, nil)
	if err != nil {
		return "", problem
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", problem
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", problem
	}
	dec := xml.NewDecoder(io.LimitReader(resp.Body, 16<<20))
	for {
		tok, err := dec.Token()
		if err != nil {
			return "", problem
		}
		el, ok := tok.(xml.StartElement)
		if !ok || el.Name.Local != "license" {
			continue
		}
		var l struct {
			ID   string `xml:"id,attr"`
			Text string `xml:",chardata"`
		}
		if dec.DecodeElement(&l, &el) != nil {
			return "", problem
		}
		if l.ID == licenseID && strings.TrimSpace(l.Text) != "" {
			return strings.TrimSpace(l.Text), nil
		}
	}
}
