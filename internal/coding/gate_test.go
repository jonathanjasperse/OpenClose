package coding

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestPackageSitesAreKnownByName(t *testing.T) {
	for host, want := range map[string]bool{
		"registry.npmjs.org": true, "GitHub.com": true, "github.com.": true, "codeload.github.com": true,
		"objects.githubusercontent.com": true, "release-assets.githubusercontent.com": true,
		"proxy.golang.org": true, "sum.golang.org": true, "files.pythonhosted.org": true, "api.nuget.org": true,
		"downloads.sourceforge.net": true, "netix.dl.sourceforge.net": true, "files.jrsoftware.org": true,
		"center2.conan.io": true, "gitlab.com": true, "repo.maven.apache.org": true, "dl.google.com": true,
		"plugins.gradle.org": true, "services.gradle.org": true,

		"example.com": false, "evilgithub.com": false, "github.com.evil.example": false, "githubusercontent.com.evil.example": false,
		"google.com": false, "www.google.com": false, "notsourceforge.net": false, "localhost": false, "140.82.112.3": false, "[::1]": false, "": false,
	} {
		if got := packageSite(host); got != want {
			t.Errorf("packageSite(%q) = %v", host, got)
		}
	}
}

// fakeSites starts a secure site and a plain one on this computer, and a
// gate that knows them as example.com and plain.test.
func fakeSites(t *testing.T) (*gate, *http.Client) {
	t.Helper()
	page := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "a package from "+r.Host) })
	secure, plain := httptest.NewTLSServer(page), httptest.NewServer(page)
	t.Cleanup(secure.Close)
	t.Cleanup(plain.Close)
	sites := map[string]string{"example.com:443": secure.Listener.Addr().String(), "plain.test:80": plain.Listener.Addr().String()}
	g, err := startGate(func(host string) bool { return host == "example.com" || host == "plain.test" },
		func(ctx context.Context, network, addr string) (net.Conn, error) {
			if sites[addr] == "" {
				return nil, fmt.Errorf("the gate tried to reach %s", addr)
			}
			return (&net.Dialer{}).DialContext(ctx, network, sites[addr])
		})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(g.close)
	gateURL, _ := url.Parse(g.url())
	tr := secure.Client().Transport.(*http.Transport).Clone()
	tr.Proxy = http.ProxyURL(gateURL)
	return g, &http.Client{Transport: tr, Timeout: 10 * time.Second}
}

func TestGatePassesOnlyPackageSites(t *testing.T) {
	g, client := fakeSites(t)
	get := func(address string) (int, string, error) {
		resp, err := client.Get(address)
		if err != nil {
			return 0, "", err
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body), nil
	}
	for _, address := range []string{"https://example.com/pkg", "http://plain.test/pkg"} {
		if code, body, err := get(address); err != nil || code != 200 || !strings.HasPrefix(body, "a package from") {
			t.Errorf("%s: %d %q %v", address, code, body, err)
		}
	}
	// Secure connections to other sites are refused before they start, and
	// plain requests get a page saying why.
	if _, _, err := get("https://other.example/pkg"); err == nil {
		t.Error("reached a site that isn't a package site")
	}
	if _, _, err := get("https://example.com:8443/pkg"); err == nil {
		t.Error("reached a package site on an unusual port")
	}
	if code, body, _ := get("http://nope.example/pkg"); code != http.StatusForbidden || !strings.Contains(body, "only from package sites") {
		t.Errorf("a plain request to another site got %d %q", code, body)
	}
	get("https://other.example/again")
	if got, want := g.refusedSites(), []string{"other.example", "example.com:8443", "nope.example"}; !slices.Equal(got, want) {
		t.Errorf("refused %q, want %q", got, want)
	}
}

func TestGateEndsDownloadsWhenClosed(t *testing.T) {
	held, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	go func() {
		for {
			c, err := held.Accept()
			if err != nil {
				return
			}
			defer c.Close() // a site that never answers
		}
	}()
	g, err := startGate(func(string) bool { return true }, func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, held.Addr().String())
	})
	if err != nil {
		t.Fatal(err)
	}
	c, err := net.Dial("tcp", g.ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	fmt.Fprint(c, "CONNECT slow.example:443 HTTP/1.1\r\nHost: slow.example:443\r\n\r\n")
	r := bufio.NewReader(c)
	if line, _ := r.ReadString('\n'); !strings.HasPrefix(line, "HTTP/1.1 200") {
		t.Fatalf("the gate answered %q", line)
	}
	r.ReadString('\n') // the blank line after the answer
	g.close()
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := r.ReadByte(); err == nil || strings.Contains(err.Error(), "timeout") {
		t.Fatalf("the download went on after the gate closed: %v", err)
	}
}

func TestGateWontReachThisComputer(t *testing.T) {
	for _, addr := range []string{"localhost:443", "127.0.0.1:443", "[::1]:443", "10.1.2.3:443", "192.168.1.10:80", "169.254.1.1:443"} {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		c, err := dialPublic(ctx, "tcp", addr)
		cancel()
		if err == nil {
			c.Close()
			t.Errorf("reached %s", addr)
		} else if !strings.Contains(err.Error(), "not the internet") {
			t.Errorf("%s: %v", addr, err)
		}
	}
}

func TestCommandEnvironmentWithDownloads(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	g, err := openGate()
	if err != nil {
		t.Fatal(err)
	}
	defer g.close()
	b := &box{root: t.TempDir(), gate: g}
	env := "\n" + strings.Join(commandEnv(b, true, 0), "\n") + "\n"
	for _, want := range []string{"\nHTTPS_PROXY=" + g.url() + "\n", "\nGOMODCACHE=" + filepath.Join(cacheDir(), "go", "pkg", "mod") + "\n",
		"\nGOPROXY=https://proxy.golang.org", "\nGOTOOLCHAIN=auto\n", "-modcacherw", "\nnpm_config_cache=" + filepath.Join(cacheDir(), "npm") + "\n"} {
		if !strings.Contains(env, want) {
			t.Errorf("missing %q", strings.TrimSpace(want))
		}
	}
	for _, offline := range []string{"npm_config_offline", "PIP_NO_INDEX", "UV_OFFLINE", "GOPROXY=off", deadProxy} {
		if strings.Contains(env, offline) {
			t.Errorf("%s is still set", offline)
		}
	}
}

func TestGoFindsDownloadedModulesByFileAddress(t *testing.T) {
	if runtime.GOOS == "windows" {
		if got := fileURL(`C:\Users\Jo Doe\go\pkg\mod\cache\download`); got != "file:///C:/Users/Jo%20Doe/go/pkg/mod/cache/download" {
			t.Fatal(got)
		}
	} else if got := fileURL("/home/jo/go/pkg/mod/cache/download"); got != "file:///home/jo/go/pkg/mod/cache/download" {
		t.Fatal(got)
	}
}

func TestCommandsCanAskForMoreTime(t *testing.T) {
	for raw, want := range map[string]int{
		`{"command":"x","minutes":10}`: 10, `{"command":"x","minutes":"12"}`: 12, `{"command":"x","timeout":600000}`: 10,
		`{"command":"x","timeout":300}`: 5, `{"command":"x","timeout":4}`: 4, `{"command":"x"}`: 0,
	} {
		if a, _ := decodeArgs("run_command", raw); a.Minutes != want {
			t.Errorf("%s: %d minutes, want %d", raw, a.Minutes, want)
		}
	}
	if got := label("run_command", arguments{Path: "1", Command: "cmake --build build", Minutes: 45}); got != "run_command 1 · cmake --build build · up to 30 min" {
		t.Error(got)
	}
	if got := label("run_command", arguments{Path: "1", Command: "npm test", Minutes: 2}); got != "run_command 1 · npm test" {
		t.Error(got)
	}
}

// With downloads allowed, a command's web requests reach the gate, which
// turns away sites that aren't package sites and says so. Nothing goes
// online: the gate refuses the .invalid name before looking it up.
func TestCommandDownloadsGoThroughTheGate(t *testing.T) {
	needSandbox(t)
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("curl isn't installed")
	}
	s, _ := lowProject(t, map[string]string{"a.txt": "a"})
	s.Packages = true
	out := callTool(t, s, "run_command", `{"path":"1","command":"curl -sS https://openclose-test.invalid/x"}`)
	if !strings.Contains(out, "couldn't reach openclose-test.invalid.") {
		t.Fatal(out)
	}
}

func TestTheAIIsToldWhatCommandsCanDownload(t *testing.T) {
	needSandbox(t)
	s, _ := project(t, nil)
	describe := func(s Session) string {
		for _, tool := range s.Tools() {
			if tool.Function.Name == "run_command" {
				b, _ := json.Marshal(tool)
				return string(b)
			}
		}
		return ""
	}
	if !strings.Contains(s.Instructions(), "nothing can be installed") || strings.Contains(describe(s), "package sites") {
		t.Error("with downloads off, the AI isn't told that nothing can be installed")
	}
	s.Packages = true
	if got := s.Instructions(); !strings.Contains(got, "PyPI") || !strings.Contains(got, "kept for later commands") {
		t.Errorf("the instructions don't say what can be downloaded:\n%s", got)
	}
	if got := describe(s); !strings.Contains(got, "package sites") || !strings.Contains(got, "builds or installs is there for the next") || !strings.Contains(got, `"minutes"`) {
		t.Errorf("run_command doesn't offer downloads and more time: %s", got)
	}
}
