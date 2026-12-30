package android

import (
	"archive/zip"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// pretend puts the data folder in a new place, without Android Studio.
func pretend(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("OPENCLOSE_DATA_DIR", dir)
	s, j := studios, studioJava
	studios, studioJava = func() []string { return nil }, func() string { return "" }
	t.Cleanup(func() { studios, studioJava = s, j })
	return dir
}

func put(t *testing.T, files ...string) {
	t.Helper()
	for _, f := range files {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestEverythingIsPinned(t *testing.T) {
	for _, p := range parts {
		if !strings.HasPrefix(p.item.URL, "https://") || p.item.Size == 0 || len(p.item.SHA256) != 64 && len(p.item.SHA1) != 40 {
			t.Errorf("%s isn't pinned: %+v", p.name, p.item)
		}
	}
}

func TestInstall(t *testing.T) {
	if !Supported() {
		t.Skip("only on Windows for now")
	}
	pretend(t)
	if s := Now(); s.Ready || s.Download < 1<<30 || s.Disk < s.Download || s.Own != 0 || s.Studio || s.Accepted {
		t.Errorf("%+v", s)
	}
	for _, p := range parts {
		if err := os.MkdirAll(filepath.Dir(p.archive()), 0o755); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(p.archive())
		if err != nil {
			t.Fatal(err)
		}
		z := zip.NewWriter(f)
		_, _ = z.Create("top/")
		w, _ := z.Create("top/" + p.key)
		_, _ = w.Write([]byte("x"))
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	if err := Install(); err != nil {
		t.Fatal(err)
	}
	if s := Now(); s.Ready || s.Download != 0 || s.Own == 0 {
		t.Errorf("before the license: %+v", s)
	}
	if err := Accept("Terms"); err != nil {
		t.Fatal(err)
	}
	if s := Now(); !s.Ready || !s.Accepted || s.Studio {
		t.Errorf("%+v", s)
	}
	if left, _ := filepath.Glob(dir("download", "*")); len(left) > 0 {
		t.Error("archives left behind:", left)
	}
	if err := Remove(); err != nil || Now().Own != 0 || Now().Accepted {
		t.Errorf("%v %+v", err, Now())
	}
}

func TestArchivesCantLeaveTheirFolder(t *testing.T) {
	d := t.TempDir()
	f, err := os.Create(filepath.Join(d, "a.zip"))
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	w, _ := z.Create("top/../../evil.txt")
	_, _ = w.Write([]byte("x"))
	_ = z.Close()
	f.Close()
	if err := unpack(filepath.Join(d, "a.zip"), filepath.Join(d, "out", "to")); err == nil {
		t.Error("it was unpacked")
	}
	if _, err := os.Stat(filepath.Join(d, "evil.txt")); err == nil {
		t.Error("a file got out")
	}
}

func TestAndroidStudioIsUsed(t *testing.T) {
	if !Supported() {
		t.Skip("only on Windows for now")
	}
	pretend(t)
	studio := t.TempDir()
	sdk, java := filepath.Join(studio, "Sdk"), filepath.Join(studio, "jbr")
	studios, studioJava = func() []string { return []string{"", "relative", sdk, sdk} }, func() string { return java }
	image := func(name string) string { return filepath.Join(sdk, "system-images", filepath.FromSlash(name), "system.img") }
	put(t, filepath.Join(java, "bin", "java.exe"), filepath.Join(sdk, "platform-tools", "adb.exe"), filepath.Join(sdk, "emulator", "emulator.exe"),
		filepath.Join(sdk, "licenses", licenseID), image("android-37.0/default/x86_64"), image("android-30/default/x86_64"), image("android-36/google_apis_playstore/x86_64"))
	got := Find()
	if got.Java != java || got.ADB == "" || got.Emulator == "" || got.API != 37 || len(got.SDKs) != 1 || got.Gradle != "" {
		t.Errorf("%+v", got)
	}
	if s := Now(); s.Ready || !s.Studio || !s.Accepted || len(Downloads()) != 1 {
		t.Errorf("only Gradle is missing: %+v", s)
	}
	// Android 17 needs far more memory, so an older one goes first.
	put(t, image("android-34/google_apis/x86_64"), image("android-36/default/x86_64"))
	if got := Find(); got.API != 36 {
		t.Error("took", got.Image)
	}
}

func TestLicense(t *testing.T) {
	pretend(t)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<sdk><license id="other" type="text">No</license><license id="android-sdk-license" type="text">Terms &amp; conditions

1. Read
them.
</license></sdk>`))
	}))
	defer s.Close()
	old := repository
	defer func() { repository = old }()
	repository = s.URL
	text, err := License(t.Context())
	if err != nil || text != "Terms & conditions\n\n1. Read\nthem." {
		t.Errorf("%q %v", text, err)
	}
	// Line breaks inside a paragraph and extra spaces make no difference.
	if licenseSum(text) != licenseSum("Terms & conditions\r\n\r\n1. Read   them.") || licenseSum(text) == licenseSum("Other terms") {
		t.Error("the checksum isn't of the words")
	}
	repository = s.URL + "\x00"
	if _, err := License(t.Context()); err == nil {
		t.Error("no problem was reported")
	}
}
