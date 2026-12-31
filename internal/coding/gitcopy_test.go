package coding

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// userGit runs git in a folder as the user would.
func userGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command(gitExe(), append([]string{"-C", dir, "-c", "user.name=Pat", "-c", "user.email=pat@example.com"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// repository is a project the user keeps in git, with one commit.
func repository(t *testing.T, files map[string]string) (Session, string) {
	t.Helper()
	if gitExe() == "" {
		t.Skip("git isn't installed")
	}
	s, dir := project(t, files)
	s.Live = NewLive()
	t.Cleanup(s.Live.Close)
	userGit(t, dir, "init", "-q", "-b", "main")
	userGit(t, dir, "add", "-A", "-f")
	userGit(t, dir, "commit", "-q", "-m", "First version")
	return s, dir
}

func command(t *testing.T, s Session, line string) string {
	t.Helper()
	return callTool(t, s, "run_command", `{"path":"1","command":`+q(line)+`}`)
}

func TestGitWorksInTheCopy(t *testing.T) {
	needSandbox(t)
	s, dir := repository(t, map[string]string{"a.txt": "one\n", "b.txt": "b\n", "gone.txt": "x\n", ".env": "KEY=1\n",
		"big.bin": strings.Repeat("0123456789abcdef", 600<<10)}) // over 8 MB, so the copy leaves it out

	if out := command(t, s, "git status"); !strings.Contains(out, "On branch main") || !strings.Contains(out, "working tree clean") {
		t.Fatal(out)
	}

	// The user's changes show, and only those.
	put(t, dir, "a.txt", "one\ntwo\n")
	put(t, dir, "new.txt", "new\n")
	if err := os.Remove(filepath.Join(dir, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	out := command(t, s, "git status --short")
	for _, want := range []string{" M a.txt", " D gone.txt", "?? new.txt"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, ".env") || strings.Contains(out, "big.bin") || strings.Contains(out, "b.txt") {
		t.Errorf("files that didn't change are listed:\n%s", out)
	}
	out = command(t, s, "git diff && git log --oneline")
	if !strings.Contains(out, "+two") || !strings.Contains(out, "First version") || strings.Contains(out, "warning") {
		t.Fatal(out)
	}

	// A commit the user makes meanwhile shows too.
	userGit(t, dir, "add", "-A")
	userGit(t, dir, "commit", "-q", "-m", "Second version")
	if out := command(t, s, "git log --oneline -1 && git status"); !strings.Contains(out, "Second version") || !strings.Contains(out, "working tree clean") {
		t.Fatal(out)
	}

	// A file that grew too big for the copy isn't deleted.
	put(t, dir, "b.txt", strings.Repeat("0123456789abcdef", 600<<10))
	if out := command(t, s, "git status --short"); strings.Contains(out, "b.txt") {
		t.Fatal(out)
	}
}

func TestGitChangesStayInTheCopy(t *testing.T) {
	needSandbox(t)
	s, dir := repository(t, map[string]string{"a.txt": "one\n"})
	userGit(t, dir, "remote", "add", "origin", "https://pat:example-password@example.invalid/demo.git")
	before := userGit(t, dir, "log", "--all", "--oneline") + gitStamp(dir)

	if out := command(t, s, "git status"); strings.Contains(out, "only in your copy") {
		t.Fatalf("looking changes nothing:\n%s", out)
	}
	out := command(t, s, "echo two>> a.txt && git commit -q -a -m Mine && git log --oneline -1")
	if !strings.Contains(out, "Mine") || !strings.Contains(out, "only in your copy") {
		t.Fatal(out)
	}
	if out := command(t, s, "git tag v9 && git reset -q --hard HEAD~1 && git gc -q"); !strings.HasPrefix(out, "Passed") {
		t.Fatal(out)
	}
	if out := command(t, s, "git push origin main"); !strings.HasPrefix(out, "Failed") || !strings.Contains(out, "isn't connected") {
		t.Fatal(out)
	}
	// Nor can it write into the user's repository by its path.
	command(t, s, `git --git-dir="`+filepath.ToSlash(filepath.Join(dir, ".git"))+`" tag theirs`)
	if out := command(t, s, "git config --list"); strings.Contains(out, "example-password") || strings.Contains(out, "example.invalid") || strings.Contains(out, "pat@") {
		t.Fatalf("the copy has more of the user's settings than it needs:\n%s", out)
	}
	if after := userGit(t, dir, "log", "--all", "--oneline") + gitStamp(dir); after != before {
		t.Fatalf("the user's repository changed:\n%s\n%s", before, after)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "a.txt")); strings.TrimSpace(string(b)) != "one" {
		t.Fatalf("the user's file changed: %q", b)
	}
	root := s.Live.madeCopy(s.Folders[0]).root
	s.Live.Close()
	if _, err := os.Stat(root); err == nil {
		t.Error("the copy was left behind")
	}
}

// The program that Git LFS keeps large files with can't run in the sandbox on
// Windows, and may not be installed.
func TestGitWithLargeFileStorage(t *testing.T) {
	needSandbox(t)
	s, dir := repository(t, map[string]string{"a.txt": "one\n", ".gitattributes": "*.psd filter=lfs diff=lfs merge=lfs -text\n"})
	userGit(t, dir, "config", "filter.lfs.clean", "git hash-object --stdin") // as LFS does, git keeps other text than the file's
	userGit(t, dir, "config", "filter.lfs.required", "true")
	// Git doesn't go by the time of a file from the same second.
	draw := func(name, text string, ago time.Duration) {
		put(t, dir, name, text)
		at := time.Now().Add(-ago)
		if err := os.Chtimes(filepath.Join(dir, name), at, at); err != nil {
			t.Fatal(err)
		}
	}
	draw("same.psd", "a picture\n", 2*time.Hour)
	draw("drawn.psd", "a picture\n", 2*time.Hour)
	userGit(t, dir, "add", "-A")
	userGit(t, dir, "commit", "-q", "-m", "Pictures")
	if out := command(t, s, "git status"); !strings.Contains(out, "working tree clean") {
		t.Fatal(out)
	}
	draw("drawn.psd", "another picture\n", time.Hour)
	put(t, dir, "a.txt", "two\n")
	if out := command(t, s, "git status --short"); !strings.Contains(out, " M drawn.psd") || !strings.Contains(out, " M a.txt") || strings.Contains(out, "same.psd") {
		t.Fatal(out)
	}
	userGit(t, dir, "commit", "-q", "-a", "-m", "Drawn")
	if out := command(t, s, "git status"); !strings.Contains(out, "working tree clean") {
		t.Fatal(out)
	}
}

// A repository can be damaged, new, or on no branch at all.
func TestGitInUnusualRepositories(t *testing.T) {
	needSandbox(t)
	s, dir := repository(t, map[string]string{"a.txt": "one\n"})
	userGit(t, dir, "checkout", "-q", "--detach")
	if out := command(t, s, "git status"); !strings.Contains(out, "Not currently on any branch") {
		t.Fatal(out)
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "index"), []byte("broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out := command(t, s, "echo still works"); !strings.HasPrefix(out, "Passed") {
		t.Fatal(out)
	}

	s, dir = project(t, map[string]string{"a.txt": "one\n"})
	userGit(t, dir, "init", "-q", "-b", "main")
	if out := command(t, s, "git status"); !strings.Contains(out, "No commits yet") || !strings.Contains(out, "a.txt") {
		t.Fatal(out)
	}
}

// A project that came from somewhere else can't lead to the user's other
// repositories, nor can the folder it is in.
func TestGitStaysInTheProject(t *testing.T) {
	_, other := repository(t, map[string]string{"private.txt": "x\n"})
	inside := filepath.Join(other, "sub")
	if err := os.Mkdir(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	pointed := t.TempDir()
	put(t, pointed, ".git", "gitdir: "+filepath.ToSlash(filepath.Join(other, ".git"))+"\n")
	linked := t.TempDir()
	if err := linkDir(filepath.Join(other, ".git"), filepath.Join(linked, ".git")); err != nil {
		t.Fatal(err)
	}
	empty := t.TempDir()
	if err := os.Mkdir(filepath.Join(empty, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, dir := range map[string]string{"a folder in a repository": inside, "a .git file": pointed, "a link": linked, "an empty .git": empty} {
		b, err := newBox(dir, false)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(filepath.Join(b.work, ".git")); err == nil {
			t.Errorf("%s gave the copy a repository", name)
		}
		b.remove()
	}
}

func TestGitConfigKeepsOnlyWhatIsNeeded(t *testing.T) {
	list := filepath.Join(t.TempDir(), "ignore")
	if err := os.WriteFile(list, []byte("*.swp\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	config, ignore := gitConfig(strings.Join([]string{"core.autocrlf\ntrue", "core.sshcommand\nssh -i key", "core.excludesfile\n" + list,
		"credential.helper\nstore", "http.https://example.com/.extraheader\nAUTHORIZATION: x", "remote.origin.url\nhttps://a:b@example.com",
		"remote.origin.fetch\n+refs/heads/*:refs/remotes/origin/*", `branch.a"b.c.merge` + "\nrefs/heads/x", "core.fsmonitor\nevil.exe",
		"alias.st\n!evil.exe", "filter.other.clean\nevil.exe", "include.path\n/x", "core.symlinks"}, "\x00"))
	for _, want := range []string{"autocrlf = \"true\"", "[remote \"origin\"]\n\tfetch = \"+refs", `[branch "a\"b.c"]`, "symlinks = \"true\"", "fsmonitor = \"false\""} {
		if !strings.Contains(config, want) {
			t.Errorf("missing %s in\n%s", want, config)
		}
	}
	for _, not := range []string{"ssh", "credential", "AUTHORIZATION", "example.com", "evil", "include"} {
		if strings.Contains(config, not) {
			t.Errorf("%s got into\n%s", not, config)
		}
	}
	if ignore != "*.swp\n" {
		t.Errorf("ignore list: %q", ignore)
	}
}

func TestRunCommandSaysWhatGitDoes(t *testing.T) {
	needSandbox(t)
	about := func(s Session) string {
		for _, tool := range s.Tools() {
			if tool.Function.Name == "run_command" {
				return tool.Function.Description
			}
		}
		return ""
	}
	with, _ := repository(t, map[string]string{"a.txt": "a\n"})
	if !strings.Contains(about(with), "stays in that copy") {
		t.Error("the tool doesn't mention git")
	}
	without, _ := project(t, map[string]string{"a.txt": "a\n"})
	if d := about(without); d == "" || strings.Contains(d, "Git ") {
		t.Errorf("a project without a repository: %q", d)
	}
}
