package coding

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"
	"unicode/utf16"
)

const phoneXML = `<?xml version='1.0' encoding='UTF-8' standalone='yes' ?><hierarchy rotation="0">
<node text="" resource-id="" class="android.widget.FrameLayout" bounds="[0,0][720,1280]" enabled="true">
 <node text="My notes" class="android.widget.TextView" bounds="[0,40][720,100]" enabled="true"/>
 <node text="" class="android.widget.ScrollView" scrollable="true" bounds="[0,100][720,1200]" enabled="true">
  <node text="Your name" HINT resource-id="com.example:id/name" class="android.widget.EditText" clickable="true" focused="true" bounds="[0,100][720,200]" enabled="true"/>
  <node text="hunter2" password="true" content-desc="Password" class="android.widget.EditText" clickable="true" bounds="[0,200][720,300]" enabled="true"/>
  <node text="SAVE" class="android.widget.Button" clickable="true" bounds="[0,300][720,400]" enabled="false"/>
  <node text="Loud" class="android.widget.Switch" checkable="true" checked="true" clickable="true" bounds="[0,400][720,500]" enabled="true"/>
  <node text="" class="android.view.View" clickable="true" bounds="[0,500][720,600]" enabled="true">
   <node text="Shopping" class="android.widget.TextView" bounds="[0,500][300,540]" enabled="true"/>
   <node text="Milk &amp; eggs" class="android.widget.TextView" bounds="[0,540][300,600]" enabled="true"/>
   <node text="" content-desc="Delete" class="android.widget.ImageButton" clickable="true" bounds="[600,500][720,600]" enabled="true"/>
  </node>
  <node text="Below the screen" class="android.widget.TextView" bounds="[0,1290][720,1400]" enabled="true"/>
 </node>
</node></hierarchy>`

func TestPhoneScreensAreRead(t *testing.T) {
	v := readScreen(strings.Replace(phoneXML, "HINT", `hint="Your name"`, 1))
	want := []string{"My notes", "(This part scrolls.)", `[1] field "Your name" (empty) (typing here)`, `[2] field "Password" showing "•••••••"`,
		`[3] button "SAVE" (disabled)`, `[4] switch "Loud" (on)`, `[5] item "Shopping · Milk & eggs"`, `[6] button "Delete"`}
	if !slices.Equal(v.lines, want) || v.width != 720 || v.height != 1280 {
		t.Errorf("%d×%d\n%s", v.width, v.height, strings.Join(v.lines, "\n"))
	}
	// Android 15 doesn't say what is a hint, so neither do we.
	v = readScreen(strings.Replace(phoneXML, "HINT", "", 1))
	if v.lines[2] != `[1] field name showing "Your name" (typing here)` {
		t.Error(v.lines[2])
	}
	if v := readScreen("not a screen"); len(v.lines) != 0 {
		t.Error(v.lines)
	}
}

func TestPhoneItemsAreFound(t *testing.T) {
	v := readScreen(phoneXML[:strings.Index(phoneXML, "HINT")] + phoneXML[strings.Index(phoneXML, "HINT")+4:])
	e := &emulator{items: v.items, width: 720, height: 1280, scale: 0.5}
	for at, want := range map[string][2]int{"3": {360, 350}, "[3]": {360, 350}, "save": {360, 350}, "Delete": {660, 550}, "milk": {360, 550},
		"My notes": {360, 70}, "name": {360, 150}, "100,200": {200, 400}} {
		if x, y, _, err := e.aim(at); err != nil || x != want[0] || y != want[1] {
			t.Error(at, x, y, err)
		}
	}
	for _, at := range []string{"9", "0", "Send", "500,20", ""} {
		if x, y, _, err := e.aim(at); err == nil {
			t.Errorf("%q hit %d,%d", at, x, y)
		}
	}
	if line, err := e.swipe("down"); err != nil || line != "input swipe 360 980 360 320 350" {
		t.Error(line, err)
	}
	if _, err := e.swipe("sideways"); err == nil {
		t.Error("sideways is no direction")
	}
}

func TestPhoneInput(t *testing.T) {
	if got, err := phoneKeys("Back, volume_up landscape"); err != nil || len(got) != 3 || got[0] != "input keyevent 4" || got[1] != "input keyevent 24" {
		t.Error(got, err)
	}
	if _, err := phoneKeys("4; reboot"); err == nil {
		t.Error("a command got through as a key")
	}
	if got := shellQuote(`it's $(reboot)`); got != `'it'\''s $(reboot)'` && !strings.HasPrefix(got, "'") {
		t.Error(got)
	}
	if typeable("Hello, 100% & more\nnext") != nil || typeable("héllo") == nil {
		t.Error("typeable")
	}
}

// manifest is an APK's manifest as Android's build tools write it, with only
// what is read from it.
func manifest(pkg string, wide bool) []byte {
	texts := []string{"versionCode", "package", "manifest", pkg}
	le := binary.LittleEndian
	var offsets, data []byte
	for _, s := range texts {
		offsets = le.AppendUint32(offsets, uint32(len(data)))
		if wide {
			data = le.AppendUint16(data, uint16(len(s)))
			for _, u := range utf16.Encode([]rune(s)) {
				data = le.AppendUint16(data, u)
			}
			data = append(data, 0, 0)
			continue
		}
		for range 2 {
			if len(s) > 127 {
				data = append(data, byte(len(s)>>8)|0x80)
			}
			data = append(data, byte(len(s)))
		}
		data = append(append(data, s...), 0)
	}
	for len(data)%4 != 0 {
		data = append(data, 0)
	}
	chunk := func(kind, head int, body []byte) []byte {
		b := le.AppendUint16(nil, uint16(kind))
		b = le.AppendUint16(b, uint16(head))
		return append(le.AppendUint32(b, uint32(8+len(body))), body...)
	}
	u32 := func(v ...int) (b []byte) {
		for _, n := range v {
			b = le.AppendUint32(b, uint32(n))
		}
		return b
	}
	flags := 0x100
	if wide {
		flags = 0
	}
	pool := chunk(1, 28, slices.Concat(u32(len(texts), 0, flags, 28+len(offsets), 0), offsets, data))
	attrs := slices.Concat(u32(-1, 0, -1, 0x10000008, 1), u32(-1, 1, 3, 0x03000008, 3))
	element := append(u32(1, -1, -1, 2), 20, 0, 20, 0, 2, 0, 0, 0, 0, 0, 0, 0)
	return chunk(3, 8, slices.Concat(pool, chunk(0x180, 8, u32(0)), chunk(0x102, 16, append(element, attrs...))))
}

func TestPackageNamesAreReadFromAPKs(t *testing.T) {
	long := "com.example." + strings.Repeat("a", 180)
	for _, wide := range []bool{false, true} {
		for _, pkg := range []string{"com.example.notes", long} {
			if got := manifestPackage(manifest(pkg, wide)); got != pkg {
				t.Errorf("wide=%v: %q", wide, got)
			}
		}
	}
	whole := manifest("com.example.notes", false)
	for i := range whole { // a damaged one must not stop the app
		manifestPackage(whole[:i])
		for _, v := range []byte{0, 0x7f, 0xff} {
			bad := slices.Clone(whole)
			bad[i] = v
			manifestPackage(bad)
		}
	}
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for name, pkg := range map[string]string{"good.apk": "com.example.notes", "bad.apk": "com.x; reboot"} {
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		f, _ := z.Create("AndroidManifest.xml")
		_, _ = f.Write(manifest(pkg, false))
		_ = z.Close()
		if err := os.WriteFile(filepath.Join(dir, name), b.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := packageIn(root, "good.apk"); err != nil || got != "com.example.notes" {
		t.Error(got, err)
	}
	if got, err := packageIn(root, "bad.apk"); err == nil {
		t.Errorf("%q was taken for a package", got)
	}
}

func TestTheNewestAPKIsTaken(t *testing.T) {
	now := time.Now()
	fsys := fstest.MapFS{
		"app/build/outputs/apk/debug/app-debug.apk":                         {ModTime: now},
		"app/build/outputs/apk/release/app-release-unsigned.apk":            {ModTime: now.Add(2 * time.Minute)},
		"app/build/outputs/apk/androidTest/debug/app-debug-androidTest.apk": {ModTime: now.Add(time.Minute)},
		"app/build/intermediates/apk/debug/app-debug.apk":                   {ModTime: now.Add(time.Hour)},
		"old/app-debug.apk": {ModTime: now.Add(-time.Hour)},
	}
	found := findAPKs(fsys)
	if len(found) != 4 || found[0].rel != "app/build/outputs/apk/debug/app-debug.apk" || found[1].rel != "old/app-debug.apk" {
		t.Errorf("%+v", found)
	}
}

func TestCrashesAreCutToWhatMatters(t *testing.T) {
	log := "FATAL EXCEPTION: main\nProcess: com.example.notes, PID: 27\njava.lang.IllegalStateException: broken\n" +
		"\tat com.example.notes.MainActivity.onCreate(MainActivity.kt:21)\n" + strings.Repeat("\tat android.os.Handler.dispatch(Handler.java:1)\n", 30) +
		"Caused by: java.lang.NullPointerException: no name\n\tat com.example.notes.Store.load(Store.kt:7)\n"
	out := crashIn(log, "com.example.notes")
	for _, want := range []string{"broken", "MainActivity.kt:21", "Caused by", "Store.kt:7"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q is missing in\n%s", want, out)
		}
	}
	if strings.Count(out, "\n") > 16 {
		t.Error("too long:\n" + out)
	}
	if crashIn(log, "com.example.other") != "" {
		t.Error("another app's crash was shown")
	}
}

func TestADBStaysWithTheEmulator(t *testing.T) {
	l := &Live{Android: true}
	for _, c := range []string{"adb -P 5037 devices", "adb.exe -H 10.0.0.2 shell", "adb kill-server", "adb devices && adb start-server", "set ANDROID_ADB_SERVER_PORT=5037&& adb devices"} {
		if l.adbNote(c) == nil {
			t.Error("allowed:", c)
		}
	}
	for _, c := range []string{"adb devices", "adb shell pm list packages", "adb install app-debug.apk", "gradle assembleDebug", "npm test"} {
		if err := l.adbNote(c); err != nil {
			t.Error(c, err)
		}
	}
	var none *Live
	if none.adbNote("adb kill-server") != nil || (&Live{}).adbNote("adb kill-server") != nil {
		t.Error("refused while Android app testing is off")
	}
	for c, want := range map[string]bool{"adb devices": true, "gradlew connectedDebugAndroidTest": true, "gradle installDebug": true, "gradle assembleDebug": false, "npm install": false} {
		if usesADB.MatchString(c) != want {
			t.Error(c)
		}
	}
}

func TestEmulatorArguments(t *testing.T) {
	a, err := decodeArgs("run_in_emulator", `{"path":"1/app","build_command":" gradle assembleDebug ","minutes":"15"}`)
	if err != nil || a.Path != "1/app" || a.Command != "gradle assembleDebug" || a.Minutes != 15 {
		t.Errorf("%+v %v", a, err)
	}
	for args, want := range map[string]string{`{"tap":3}`: "3", `{"element":"Save"}`: "Save", `{"x":10,"y":"20"}`: "10,20", `{"tap":[10,20]}`: "10,20"} {
		if a, err := decodeArgs("use_emulator", args); err != nil || a.At != want {
			t.Errorf("%s: %q %v", args, a.At, err)
		}
	}
	a, _ = decodeArgs("use_emulator", `{"tap":"Name","text":" a ","keys":"enter","swipe":"down","long_press":"true"}`)
	if a.Text != " a " || a.Keys != "enter" || a.Scroll != "down" || !a.Hold {
		t.Errorf("%+v", a)
	}
}

func TestGradleOutputIsntCopied(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"app/build/intermediates/x", "web/build/index.html", ".gradle/y"} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(f)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, f), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for rel, want := range map[string]bool{"app/build": true, "web/build": false, ".gradle": true} {
		if gradleOutput(root, rel, filepath.Base(rel)) != want {
			t.Error(rel)
		}
	}
}

func TestJavaIsToldWhereToGo(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	t.Setenv("JAVA_TOOL_OPTIONS", "-Dmine=1")
	b := &box{root: filepath.Join(t.TempDir(), "run 1")}
	opts := javaOptions(b, "http://127.0.0.1:4567")
	for _, want := range []string{"-Dmine=1", "-Dhttps.proxyHost=127.0.0.1", "-Dhttps.proxyPort=4567", `"-Duser.home=` + b.home() + `"`} {
		if !strings.Contains(opts, want) {
			t.Errorf("%s is missing in %s", want, opts)
		}
	}
	if strings.Contains(opts, "unixdomain") != (runtime.GOOS == "windows") {
		t.Error(opts)
	}
	b.android, b.have = &androidKit{sdk: `C:\tools\sdk`}, map[string]fileStamp{"local.properties": {}, "app/src/main/AndroidManifest.xml": {}}
	if !b.isAndroid() {
		t.Error("it is an Android app")
	}
	file := filepath.Join(b.root, "project", "local.properties")
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("# mine\r\nsdk.dir=C\\:\\\\Old\\\\Sdk\nkey=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	b.pointSDK()
	if text, _ := os.ReadFile(file); runtime.GOOS == "windows" && string(text) != "# mine\r\nsdk.dir=C\\:/tools/sdk\nkey=1\n" {
		t.Errorf("%q", text)
	}
}
