//go:build e2e

package coding

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openclose/internal/store"
)

// notesApp is a small app with what tests need: a field, a button, a switch, a
// list to scroll and a button that crashes it.
var notesApp = map[string]string{
	"settings.gradle": "pluginManagement { repositories { google(); mavenCentral(); gradlePluginPortal() } }\n" +
		"dependencyResolutionManagement { repositories { google(); mavenCentral() } }\nrootProject.name = 'Notes'\ninclude ':app'\n",
	"build.gradle":      "plugins { id 'com.android.application' version '9.5.3' apply false }\n",
	"gradle.properties": "org.gradle.jvmargs=-Xmx2g\nandroid.useAndroidX=true\n",
	// As Android Studio leaves it, for a folder this computer doesn't have.
	"local.properties": "sdk.dir=C\\:\\\\Nowhere\\\\Sdk\n",
	"app/build.gradle": "plugins { id 'com.android.application' }\nandroid {\n  namespace 'com.example.notes'\n  compileSdk 36\n" +
		"  defaultConfig { applicationId 'com.example.notes'; minSdk 26; targetSdk 36; versionCode 1; versionName '1.0' }\n}\n",
	"app/src/main/AndroidManifest.xml": `<manifest xmlns:android="http://schemas.android.com/apk/res/android">
  <uses-permission android:name="android.permission.INTERNET"/>
  <application android:label="Notes">
    <activity android:name=".MainActivity" android:exported="true">
      <intent-filter><action android:name="android.intent.action.MAIN"/><category android:name="android.intent.category.LAUNCHER"/></intent-filter>
    </activity>
  </application>
</manifest>`,
	// Kotlin, which this version of the plugin builds without another.
	"app/src/main/kotlin/com/example/notes/MainActivity.kt": `package com.example.notes

import android.app.Activity
import android.os.Bundle
import android.util.Log
import android.widget.*
import kotlin.concurrent.thread

class MainActivity : Activity() {
    override fun onCreate(state: Bundle?) {
        super.onCreate(state)
        val field = EditText(this).apply { hint = "Your name" }
        val said = TextView(this).apply { text = "Nobody yet" }
        val web = TextView(this).apply { text = "Web: waiting" }
        val list = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(0, 120, 0, 0) }
        list.addView(field)
        list.addView(Button(this).apply { text = "Greet"; setOnClickListener { Log.i("Notes", "greeting " + field.text); said.text = "Hello, " + field.text } })
        list.addView(said)
        list.addView(web)
        list.addView(Switch(this).apply { text = "Loud" })
        list.addView(Button(this).apply { text = "Break"; setOnClickListener { throw IllegalStateException("broken on purpose") } })
        for (i in 1..40) list.addView(TextView(this).apply { text = "Line " + i; textSize = 24f })
        setContentView(ScrollView(this).apply { addView(list) })
        thread {
            val answer = try { "Web: " + (java.net.URL("https://example.com/").openConnection() as java.net.HttpURLConnection).responseCode } catch (e: Exception) { "Web: " + e }
            runOnUiThread { web.text = answer }
        }
    }
}
`,
}

// Builds an app with the real tools, from nothing, and tries it on the real
// emulator. Install the tools with the button in Settings first, and link their
// folder, android, into OPENCLOSE_DATA_DIR. This goes online.
func TestE2EEmulator(t *testing.T) {
	data := os.Getenv("OPENCLOSE_DATA_DIR")
	if data == "" {
		t.Skip("set OPENCLOSE_DATA_DIR to a folder with the Android tools")
	}
	needSandbox(t)
	s, dir := lowProject(t, notesApp)
	t.Setenv("OPENCLOSE_DATA_DIR", data)
	s.Folders = []string{link(t, dir).ID}
	s.Live, s.Packages, s.Vision = NewLive(), true, true
	s.Live.Android = true
	defer s.Live.Close()
	if !s.androidTools() {
		t.Skip("the Android tools aren't installed")
	}
	step := func(tool, args string, want ...string) string {
		t.Helper()
		started := time.Now()
		out := callTool(t, s, tool, args)
		t.Logf("%s %s (%s)\n%s", tool, args, time.Since(started).Round(100*time.Millisecond), out)
		for _, w := range want {
			if !strings.Contains(out, w) {
				t.Fatalf("%q is missing", w)
			}
		}
		return out
	}
	step("run_in_emulator", `{"path":"1","build":"gradle assembleDebug"}`, "Installed", "MainActivity", "[1] field", "Your name", `[2] button "G`, "scrolls", "A picture of it is attached")
	if s.Live.TakeShot() == "" {
		t.Error("there was no picture")
	}
	step("use_emulator", `{"tap":"Your name","text":"Ada's friend & co"}`, "Ada's friend & co")
	step("use_emulator", `{"tap":"1","text":"Grace"}`, `"Grace"`)
	step("use_emulator", `{"tap":"greet"}`, "Hello, Grace", "Web: 200")
	step("use_emulator", `{"tap":"Loud"}`, `switch "Loud" (on)`)
	step("look_at_emulator", `{"log":"greeting"}`, "greeting Grace")
	step("use_emulator", `{"scroll":"down"}`, "Line 20")
	step("use_emulator", `{"scroll":"up","keys":"landscape"}`, "Nobody yet", "1024×576") // turning starts the screen again, as on any phone
	step("use_emulator", `{"keys":"portrait"}`, "Nobody yet", "450×800")
	step("run_command", `{"path":"1","command":"adb devices && gradle -v"}`, "emulator-", "Passed")
	step("use_emulator", `{"tap":"Break"}`, "THE APP CRASHED", "broken on purpose", "MainActivity.kt:")
	step("look_at_emulator", `{}`)
	step("run_in_emulator", `{"path":"1"}`, "Installed", "Nobody yet")

	pic, _, err := s.Live.phoneShot(t.Context())
	if err != nil || pic.Width != phoneWidth || pic.Height != phoneHeight {
		t.Error(pic.Width, pic.Height, err)
	}
	if to := os.Getenv("OPENCLOSE_TEST_SHOT"); to != "" {
		_ = os.WriteFile(to, pic.Data, 0o644)
	}

	// The next reply gets a clean phone, in seconds.
	s.Live.Rest()
	step("look_at_emulator", `{}`, "isn't running")
	s.Live.Wake()
	started := time.Now()
	e, first, err := s.Live.startPhone(t.Context())
	if err != nil || first {
		t.Fatal(first, err)
	}
	t.Log("started again in", time.Since(started).Round(100*time.Millisecond))
	if out, err := e.shell(t.Context(), "pm list packages com.example"); err != nil || strings.TrimSpace(out) != "" {
		t.Error("the phone isn't clean:", out, err)
	}

	// A later reply can send a picture of the app without building it again,
	// once the user allows it in Ask mode.
	s.Live.Rest()
	s.Live.Wake()
	sent, asked := 0, 0
	s.SendShot = func(data []byte, mime, caption string) (string, error) {
		sent++
		if to := os.Getenv("OPENCLOSE_TEST_SHOT"); to != "" {
			_ = os.WriteFile(to+".again.png", data, 0o644)
		}
		return "file", nil
	}
	allow := false
	s.Permission, s.Approve = "ask", func(label, detail string, change *store.Change) bool { asked++; return allow }
	step("send_screenshot", `{}`, "declined")
	if s.Live.hasPhone() || sent != 0 {
		t.Error("the phone was started without the user's yes")
	}
	allow = true
	step("send_screenshot", `{}`, "The emulator had closed", "Nobody yet")
	step("send_screenshot", `{"window":"emulator"}`)
	if sent != 2 || asked != 2 {
		t.Error("pictures sent and questions asked:", sent, asked)
	}

	// Once the chat is deleted, nothing of it is left.
	s.Live.Rest()
	s.Live.End()
	for end := time.Now().Add(15 * time.Second); ; time.Sleep(time.Second) {
		left, _ := filepath.Glob(filepath.Join(runsDir(), "run-*"))
		if len(left) == 0 {
			break
		}
		if time.Now().After(end) {
			t.Fatal("left behind:", left)
		}
	}
}
