package coding

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func needSandbox(t *testing.T) {
	t.Helper()
	if !sandboxReady() {
		t.Skip("commands can't be sandboxed on this computer")
	}
}

// lowProject is project, kept where sandboxed programs can read every
// folder on the way: on Windows they may be refused AppData, where test
// folders usually go, and Node.js looks at every folder in a path. It is in the
// home folder, like the copies the app makes. Windows also gives some apps an
// AppData of their own, LocalLow included, and links in there lead nowhere when
// the tests are run from such an app.
func lowProject(t *testing.T, files map[string]string) (Session, string) {
	t.Helper()
	if runtime.GOOS != "windows" {
		return project(t, files)
	}
	home, _ := os.UserHomeDir()
	base, err := os.MkdirTemp(home, ".openclose-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for try := 0; try < 20 && os.RemoveAll(base) != nil; try++ {
			time.Sleep(250 * time.Millisecond)
		}
	})
	s, dir := project(t, nil)
	t.Setenv("OPENCLOSE_DATA_DIR", filepath.Join(base, "data"))
	dir = filepath.Join(base, "project")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s.Folders = []string{link(t, dir).ID}
	return s, dir
}

func q(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func TestRunCommandWorksOnACopy(t *testing.T) {
	needSandbox(t)
	s, dir := project(t, map[string]string{"a.txt": "keep\n", "sub/b.txt": "b\n"})
	cmd := "echo hello && rm a.txt && echo new > c.txt"
	if runtime.GOOS == "windows" {
		cmd = "echo hello&& del a.txt && echo new> c.txt"
	}
	out := callTool(t, s, "run_command", `{"path":"1","command":`+q(cmd)+`}`)
	if !strings.HasPrefix(out, "Passed (exit code 0)") || !strings.Contains(out, "hello") {
		t.Fatal(out)
	}
	// It says what the command made is not in the project.
	if !strings.Contains(out, "this made c.txt.") || !strings.Contains(out, "The user's project doesn't have it") {
		t.Fatal(out)
	}
	if _, err := os.Stat(filepath.Join(dir, "a.txt")); err != nil {
		t.Fatal("the command deleted a file in the project itself")
	}
	if _, err := os.Stat(filepath.Join(dir, "c.txt")); err == nil {
		t.Fatal("the command wrote into the project itself")
	}
	out = callTool(t, s, "run_command", `{"path":"1/sub","command":"exit 3"}`)
	if !strings.HasPrefix(out, "Failed (exit code 3)") {
		t.Fatal(out)
	}
	if out := callTool(t, s, "run_command", `{"path":"1/nowhere","command":"exit 0"}`); !strings.Contains(out, "isn't in the project") {
		t.Fatal(out)
	}
	if entries, _ := os.ReadDir(runsDir()); len(entries) > 1 { // only the cache folder stays
		time.Sleep(time.Second)
		if entries, _ := os.ReadDir(runsDir()); len(entries) > 1 {
			t.Fatalf("copies were left behind: %v", entries)
		}
	}
}

func TestRunCommandCantChangeOtherFiles(t *testing.T) {
	needSandbox(t)
	s, _ := project(t, map[string]string{"a.txt": "a\n"})
	outside := filepath.Join(t.TempDir(), "mine.txt")
	if err := os.WriteFile(outside, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := "echo changed > '" + outside + "'; rm -f '" + outside + "'"
	if runtime.GOOS == "windows" {
		cmd = `echo changed> "` + outside + `" & del /f "` + outside + `"`
	}
	out := callTool(t, s, "run_command", `{"path":"1","command":`+q(cmd)+`}`)
	if b, err := os.ReadFile(outside); err != nil || string(b) != "mine" {
		t.Fatalf("a command changed a file outside its copy (%v):\n%s", err, out)
	}
}

func TestRunCommandStopsWhenTheReplyDoes(t *testing.T) {
	needSandbox(t)
	s, dir := project(t, map[string]string{"a.txt": "a\n"})
	cmd := "sleep 30"
	if runtime.GOOS == "windows" {
		cmd = "ping -n 30 127.0.0.1 >nul"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := runHere(ctx, nil, s.Folders[0], dir, ".", cmd, 12000, 0, false); err == nil {
		t.Fatal("a stopped command reported success")
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("took %v to stop", d)
	}
}

func TestDependenciesAreLinkedReadOnly(t *testing.T) {
	needSandbox(t)
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("Node.js isn't installed")
	}
	s, dir := lowProject(t, map[string]string{
		"package.json":                    `{"name":"demo","version":"1.0.0"}`,
		"node_modules/greet/package.json": `{"name":"greet","main":"index.js"}`,
		"node_modules/greet/index.js":     `module.exports = () => "hi from greet"`,
		"main.js":                         `console.log(require("greet")())`,
	})
	out := callTool(t, s, "run_command", `{"path":"1","command":"node main.js"}`)
	if !strings.Contains(out, "hi from greet") {
		t.Fatal(out)
	}
	// Caches in node_modules can be written; the packages can't.
	out = callTool(t, s, "run_command", `{"path":"1","command":`+q(`node -e "require('fs').mkdirSync('node_modules/.vite/deps',{recursive:true});console.log('cache ok')"`)+`}`)
	if !strings.Contains(out, "cache ok") {
		t.Fatal(out)
	}
	out = callTool(t, s, "run_command", `{"path":"1","command":`+q(`node -e "require('fs').writeFileSync(require.resolve('greet'), 'broken')"`)+`}`)
	if b, _ := os.ReadFile(filepath.Join(dir, "node_modules", "greet", "index.js")); !strings.Contains(string(b), "hi from greet") {
		t.Fatalf("a command changed a package in the project:\n%s", out)
	}
	if !strings.HasPrefix(out, "Failed") {
		t.Fatalf("writing into a package should fail:\n%s", out)
	}
}

// Web requests from commands go to a proxy that leads nowhere. Here a stand-in
// listens where that proxy would be, to see them arrive; nothing goes online,
// since .invalid names never exist.
func TestWebRequestsGoNowhere(t *testing.T) {
	needSandbox(t)
	l, err := net.Listen("tcp", strings.TrimPrefix(deadProxy, "http://"))
	if err != nil {
		t.Skip("can't stand in for the proxy here")
	}
	defer l.Close()
	got := make(chan string, 8)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			c.SetDeadline(time.Now().Add(5 * time.Second))
			line, _ := bufio.NewReader(c).ReadString('\n')
			got <- strings.TrimSpace(line)
			c.Close()
		}
	}()
	s, _ := lowProject(t, map[string]string{"a.txt": "a"})
	tries := map[string]string{}
	if _, err := exec.LookPath("node"); err == nil {
		tries["node"] = `node -e "fetch('http://openclose-test.invalid/node').catch(() => {})"`
	}
	if _, err := exec.LookPath("python"); err == nil {
		tries["python"] = `python -c "import urllib.request as u; u.urlopen('http://openclose-test.invalid/python', timeout=5)"`
	}
	if len(tries) == 0 {
		t.Skip("neither Node.js nor Python is installed")
	}
	for name, cmd := range tries {
		callTool(t, s, "run_command", `{"path":"1","command":`+q(cmd)+`}`)
		// Browsers started by other tests send their own requests here too.
		seen := false
		for wait := time.After(10 * time.Second); !seen; {
			select {
			case line := <-got:
				seen = strings.Contains(line, "openclose-test.invalid/"+name)
			case <-wait:
				t.Fatalf("%s's web request didn't go to the proxy", name)
			}
		}
	}
}

func TestCommandEnvironment(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	t.Setenv("MY_API_TOKEN", "s3cret")
	t.Setenv("PLAIN_SETTING", "ok")
	b := &box{root: t.TempDir()}
	env := "\n" + strings.Join(commandEnv(b, true, 4321), "\n") + "\n"
	for _, want := range []string{"\nPLAIN_SETTING=ok\n", "\nnpm_config_offline=true\n", "\nGOPROXY=off\n", "\nCI=true\n",
		"\nPORT=4321\n", "\nHOME=" + b.home() + "\n", "\nHTTPS_PROXY=" + deadProxy + "\n", "\nBROWSER=none\n"} {
		if !strings.Contains(env, want) {
			t.Errorf("missing %q", strings.TrimSpace(want))
		}
	}
	if strings.Contains(env, "s3cret") {
		t.Error("a secret reached the command")
	}
	if env := strings.Join(commandEnv(b, false, 0), "\n"); strings.Contains(env, "CI=true") || strings.Contains(env, "PORT=") && os.Getenv("PORT") == "" {
		t.Error("apps shouldn't get CI or PORT unless asked")
	}
}

func TestOutputIsCleanedAndShortened(t *testing.T) {
	if got := cleanOutput("\x1b[32mok\x1b[0m  \r\nloading 10%\rloading 100%\n\n\n\n\ndone"); got != "ok\nloading 100%\n\n\ndone" {
		t.Fatalf("%q", got)
	}
	var long strings.Builder
	for i := 0; i < 3000; i++ {
		long.WriteString("line " + strings.Repeat("x", 20) + "\n")
	}
	long.WriteString("FAIL: the last line")
	got := fitOutput(long.String(), 4000)
	if len(got) > 4200 || !strings.HasPrefix(got, "line ") || !strings.HasSuffix(got, "FAIL: the last line") || !strings.Contains(got, "lines left out") {
		t.Fatalf("%d %q…", len(got), got[:80])
	}
	o := &output{}
	o.Write([]byte("first "))
	text, n := o.since(0)
	o.Write([]byte("second"))
	if text != "first " {
		t.Fatalf("%q", text)
	}
	if more, _ := o.since(n); more != "second" {
		t.Fatalf("%q", more)
	}
}
