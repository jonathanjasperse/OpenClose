package coding

// What commands need to build Android apps: Java, Gradle and an Android SDK.
// The tools the user installed (internal/android) are read-only here. The SDK
// builds use is a folder of its own that holds links to them, because Gradle
// adds to it: the Android version a project is made for, and what goes with it.

import (
	"errors"
	"fmt"
	"hash/crc32"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"openclose/internal/android"
)

// androidKit is what a copy's commands get for Android.
type androidKit struct {
	tools android.Tools
	sdk   string
	port  int // where the reply's own adb answers
}

// androidTools says whether the emulator tools are offered: the user turned
// Android app testing on and has the tools.
func (s Session) androidTools() bool {
	return s.canStart() && s.Live.androidReady()
}

func (l *Live) androidReady() bool {
	return l != nil && l.Android && android.Now().Ready
}

// kit is what commands need for Android, or nil when it isn't on. A problem
// making it only shows in what a build says is missing.
func (l *Live) kit() *androidKit {
	if !l.androidReady() {
		return nil
	}
	tools := android.Find()
	sdk, err := buildSDK(tools)
	if err != nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.adbPort == 0 {
		l.adbPort = freePort()
	}
	return &androidKit{tools: tools, sdk: sdk, port: l.adbPort}
}

var sdkMu sync.Mutex

// buildSDK is the Android SDK builds use. It is made once, and complete before
// sandboxed programs may change it, so none can slip a link into it.
func buildSDK(t android.Tools) (string, error) {
	sdkMu.Lock()
	defer sdkMu.Unlock()
	accepted := android.AcceptedLicense()
	name := fmt.Sprintf("android-sdk-%08x", crc32.ChecksumIEEE([]byte(strings.ToLower(strings.Join(append([]string{t.ADB, accepted}, t.SDKs...), "|")))))
	dir := filepath.Join(runsDir(), name)
	if exists(dir) {
		return dir, nil
	}
	problem := errors.New("the Android tools couldn't be prepared. The computer may be out of space")
	part := dir + ".part"
	_ = os.RemoveAll(part)
	for _, d := range []string{"platforms", "build-tools", "licenses"} {
		if err := os.MkdirAll(filepath.Join(part, d), 0o700); err != nil {
			return "", problem
		}
	}
	if accepted != "" {
		if err := copyFile(accepted, filepath.Join(part, "licenses", filepath.Base(accepted))); err != nil {
			return "", problem
		}
	}
	if err := linkDir(t.ADB, filepath.Join(part, "platform-tools")); err != nil {
		return "", problem
	}
	// What Android Studio has already needn't be downloaded again.
	for _, sdk := range t.SDKs {
		for _, kind := range []string{"platforms", "build-tools"} {
			entries, _ := os.ReadDir(filepath.Join(sdk, kind))
			for _, e := range entries {
				from, to := filepath.Join(sdk, kind, e.Name()), filepath.Join(part, kind, e.Name())
				if e.IsDir() && !exists(to) && !sandboxCanWrite(from) {
					_ = linkDir(from, to)
				}
			}
		}
	}
	if makeTreeWritable(part) != nil || os.Rename(part, dir) != nil {
		_ = os.RemoveAll(part)
		return "", problem
	}
	return dir, nil
}

// ForgetAndroid deletes what was made from the Android tools: the SDKs of
// builds and the emulator's phone.
func ForgetAndroid() error {
	sdkMu.Lock()
	defer sdkMu.Unlock()
	phoneMu.Lock()
	defer phoneMu.Unlock()
	found, _ := filepath.Glob(filepath.Join(runsDir(), "android-*"))
	var errs []error
	for _, f := range found {
		errs = append(errs, os.RemoveAll(f))
	}
	return errors.Join(errs...)
}

// apply puts the tools in a command's environment. In an Android project they
// come before what is on the computer, whose Java may be too old or too new.
func (k *androidKit) apply(env *environment, b *box) {
	folders := []string{filepath.Join(k.tools.Java, "bin"), filepath.Join(k.tools.Gradle, "bin"), k.tools.ADB}
	path := os.Getenv("PATH")
	if b.isAndroid() {
		env.set("PATH", strings.Join(append(folders, path), string(os.PathListSeparator)))
		env.set("JAVA_HOME", k.tools.Java)
	} else {
		env.set("PATH", strings.Join(append([]string{path}, folders...), string(os.PathListSeparator)))
		if os.Getenv("JAVA_HOME") == "" {
			env.set("JAVA_HOME", k.tools.Java)
		}
	}
	env.set("ANDROID_HOME", k.sdk)
	env.set("ANDROID_SDK_ROOT", k.sdk)
	// Commands reach the reply's own adb, which knows only its emulator.
	env.set("ANDROID_ADB_SERVER_PORT", strconv.Itoa(k.port))
}

// isAndroid says whether the project in a copy is an Android app.
func (b *box) isAndroid() bool {
	for rel := range b.have {
		if path.Base(rel) == "AndroidManifest.xml" {
			return true
		}
	}
	return false
}

var sdkLine = regexp.MustCompile(`(?m)^[ \t]*sdk\.dir[ \t]*=.*$`)

// pointSDK changes where a copy's local.properties says the Android SDK is, as
// Android Studio writes it there, to the one builds can add to.
func (b *box) pointSDK() {
	if b.android == nil {
		return
	}
	root, err := os.OpenRoot(b.root)
	if err != nil {
		return
	}
	defer root.Close()
	line := "sdk.dir=" + strings.ReplaceAll(filepath.ToSlash(b.android.sdk), ":", `\:`)
	for rel := range b.have {
		if path.Base(rel) != "local.properties" {
			continue
		}
		name := filepath.Join("project", filepath.FromSlash(rel))
		text, err := root.ReadFile(name)
		if err != nil {
			continue
		}
		fixed := sdkLine.ReplaceAllLiteralString(string(text), line)
		if fixed != string(text) {
			_ = root.WriteFile(name, []byte(fixed), 0o600)
		}
	}
}

// javaOptions are for every Java program a command starts. Java doesn't read
// the proxy settings other tools do, nor where home is.
func javaOptions(b *box, proxy string) string {
	host, port, _ := strings.Cut(strings.TrimPrefix(proxy, "http://"), ":")
	opts := []string{os.Getenv("JAVA_TOOL_OPTIONS"),
		"-Dhttp.proxyHost=" + host, "-Dhttp.proxyPort=" + port, "-Dhttps.proxyHost=" + host, "-Dhttps.proxyPort=" + port,
		"-Dhttp.nonProxyHosts=localhost|127.*|[::1]|*.localhost",
		`"-Duser.home=` + b.home() + `"`, `"-Djava.io.tmpdir=` + b.temp() + `"`,
		`"-Dmaven.repo.local=` + filepath.Join(cacheDir(), "maven") + `"`}
	if runtime.GOOS == "windows" {
		// Java talks to itself through a kind of socket that Windows refuses at
		// low integrity, and Gradle and most servers stop there. When it can't
		// make the file for one, as in a folder that doesn't exist, it uses
		// ordinary connections instead.
		opts = append(opts, `"-Djdk.net.unixdomain.tmpdir=`+filepath.Join(b.root, "none")+`"`)
	}
	return strings.TrimSpace(strings.Join(opts, " "))
}

var otherADB = regexp.MustCompile(`(?i)\badb(\.exe)?"?\s[^|&]*(-[PHL]|kill-server|start-server|nodaemon|usb|reconnect)\b|\b5037\b|ANDROID_ADB_SERVER_`)

// adbNote refuses commands that would reach or start another adb than the
// reply's own, which could have the user's phone on it.
func (l *Live) adbNote(command string) error {
	if l != nil && l.Android && otherADB.MatchString(command) {
		return errors.New("adb works only with your own emulator here, not with the user's phones. It is running already, so leave out kill-server, start-server, -P, -H and -L")
	}
	return nil
}

// usesADB says whether a command may look for a phone to run something on.
var usesADB = regexp.MustCompile(`(?i)\badb\b|connected\w*(test|check)|\binstall(debug|release)\b|:install`)
