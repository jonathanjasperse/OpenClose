//go:build e2e

package coding

import (
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

// Commands download through the gate from the real package sites, and only
// from them. This goes online.
func TestCommandsDownloadFromPackageSites(t *testing.T) {
	needSandbox(t)
	s, _ := lowProject(t, map[string]string{
		"dl.cmake": "file(DOWNLOAD https://cmake.org/files/LatestRelease/cmake-latest-files-v1.json latest.json STATUS s)\nlist(GET s 0 code)\nmessage(\"cmake download: ${code}\")\n",
	})
	s.Packages = true
	pluginval, list, find := map[string]string{"windows": "Windows", "darwin": "macOS"}[runtime.GOOS], "unzip -l", "grep -l"
	if pluginval == "" {
		pluginval = "Linux"
	}
	if runtime.GOOS == "windows" {
		// Windows' own tools: Git's tar can't run in the sandbox.
		list, find = `%SystemRoot%\System32\tar.exe -tf`, "findstr /m"
	}
	for _, c := range []struct{ name, need, command, want string }{
		{"npm", "npm", "npm view typescript version", "."},
		{"PyPI", "python", "python -m pip download --no-deps -d dl six", "six-"},
		// rsc.io/quote isn't among the modules already on this computer.
		{"Go modules", "go", "go mod download -json rsc.io/quote@v1.5.2", `"Zip"`},
		{"JUCE with git", "git", "git ls-remote https://github.com/juce-framework/JUCE.git HEAD", "HEAD"},
		{"pluginval", "curl", "curl -sSfL -o pv.zip https://github.com/Tracktion/pluginval/releases/latest/download/pluginval_" + pluginval + ".zip && " + list + " pv.zip", "pluginval"},
		{"CMake", "cmake", "cmake -P dl.cmake", "cmake download: 0"},
		{"NSIS on SourceForge", "curl", "curl -sSfL -o nsis.exe https://sourceforge.net/projects/nsis/files/latest/download && " + find + " Nullsoft nsis.exe", "nsis.exe"},
		{"Inno Setup", "curl", "curl -sSf -o isdl.html https://jrsoftware.org/isdl.php && curl -sSfIL https://github.com/jrsoftware/issrc/releases/latest", "200"},
		{"NuGet", "curl", "curl -sSf https://api.nuget.org/v3/index.json", "resources"},
		{"not a package site", "curl", "curl -sS https://example.com/", "couldn't reach example.com."},
	} {
		t.Run(c.name, func(t *testing.T) {
			if _, err := exec.LookPath(c.need); err != nil {
				t.Skip(c.need + " isn't installed")
			}
			out := callTool(t, s, "run_command", `{"path":"1","minutes":10,"command":`+q(c.command)+`}`)
			t.Log(out)
			if !strings.Contains(out, c.want) || c.name != "not a package site" && !strings.HasPrefix(out, "Passed") {
				t.Fatalf("%s didn't work:\n%s", c.name, out)
			}
		})
	}
}
