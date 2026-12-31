package coding

// The copy of a project that commands run in gets a small .git folder of its
// own, so that git status, diff, log and blame work there as they do in the
// project. It borrows the history from the project's .git, which the sandbox
// lets it read but not change. What the AI commits or resets stays in the copy
// and is deleted with it.
//
// The user's settings aren't copied whole: a web address in them can hold a
// password. Only what git needs to compare files as it does in the project is.
// Without the address, the copy can't push anything either.
//
// Only a .git folder in the project itself counts. A .git file or a link could
// lead to a repository the user never gave the AI.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"openclose/internal/procutil"
)

// gitExe is the user's own git, or "" if there is none.
var gitExe = sync.OnceValue(func() string {
	exe, err := exec.LookPath("git")
	if err != nil {
		return ""
	}
	// A Mac without Apple's developer tools has a git that only asks to
	// install them, in a window of its own.
	if runtime.GOOS == "darwin" && exe == "/usr/bin/git" && exec.Command("/usr/bin/xcode-select", "-p").Run() != nil {
		return ""
	}
	return exe
})

// hasGit says whether git can work in copies of the project in dir.
func hasGit(dir string) bool {
	info, err := os.Lstat(filepath.Join(dir, ".git"))
	return err == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0 && gitExe() != ""
}

// runGit runs git on the repository in gitDir and gives what it printed. The
// commands used here only read, and start no program that a repository's
// settings name.
func runGit(ctx context.Context, gitDir string, in io.Reader, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, gitExe(), args...)
	procutil.Prepare(cmd)
	cmd.WaitDelay = time.Second
	cmd.Dir, cmd.Stdin = gitDir, in
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(kv), "GIT_") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_DIR="+gitDir, "GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1", "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.Output()
	return string(out), err
}

// gitStamp changes whenever the project's repository does: a commit, another
// branch, a file staged. It is "" when git can't work in copies of the project.
func gitStamp(project string) string {
	if !hasGit(project) {
		return ""
	}
	var b strings.Builder
	b.WriteString("git")
	dir := filepath.Join(project, ".git")
	note := func(path string, info fs.FileInfo) {
		fmt.Fprintf(&b, "\n%s %d %d", path, info.Size(), info.ModTime().UnixNano())
	}
	for _, name := range []string{"HEAD", "index", "packed-refs", "config", "shallow", "reftable/tables.list"} {
		if info, err := os.Lstat(filepath.Join(dir, name)); err == nil {
			note(name, info)
		}
	}
	_ = filepath.WalkDir(filepath.Join(dir, "refs"), func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			if info, err := entry.Info(); err == nil {
				note(path, info)
			}
		}
		return nil
	})
	return b.String()
}

// makeGit makes a .git folder at dst for a copy of the project that holds the
// files in have. No sandboxed program may be able to change dst yet.
func makeGit(project, dst string, have map[string]fileStamp) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	real := filepath.Join(project, ".git")
	root, err := os.OpenRoot(real)
	if err != nil {
		return err
	}
	defer root.Close()

	objects := filepath.ToSlash(filepath.Join(real, "objects"))
	if strings.ContainsAny(objects, "\r\n") {
		return errors.New("git can't borrow from this path")
	}
	settings, err := runGit(ctx, real, nil, "config", "--list", "-z")
	if err != nil {
		return err
	}
	head, err := runGit(ctx, real, nil, "symbolic-ref", "-q", "HEAD")
	if err == nil {
		head = "ref: " + head
	} else if head, err = runGit(ctx, real, nil, "rev-parse", "--verify", "HEAD"); err != nil {
		return err // not on a branch, and not on a commit either
	}
	refs, err := runGit(ctx, real, nil, "for-each-ref", "--format=%(objectname) %(refname)")
	if err != nil {
		return err
	}
	config, ignore := gitConfig(settings)
	if own, err := root.ReadFile("info/exclude"); err == nil {
		ignore += "\n" + string(own)
	}

	for _, d := range []string{"refs", "info", "objects/info"} {
		if err := os.MkdirAll(filepath.Join(dst, d), 0o700); err != nil {
			return err
		}
	}
	files := map[string]string{"HEAD": head, "config": config, "packed-refs": refs,
		"info/exclude": ignore, "objects/info/alternates": objects + "\n"}
	for _, name := range []string{"index", "shallow"} { // a new repository has neither
		if data, err := root.ReadFile(name); err == nil {
			files[name] = string(data)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dst, filepath.FromSlash(name)), []byte(text), 0o600); err != nil {
			return err
		}
	}
	return hideLeftOut(ctx, project, dst, have)
}

// hideLeftOut tells git which files the copy leaves out on purpose, such as
// secrets and very large files, so that it doesn't call them deleted. A file
// the user did delete is in neither place, and still shows.
func hideLeftOut(ctx context.Context, project, gitDir string, have map[string]fileStamp) error {
	list, err := runGit(ctx, gitDir, nil, "ls-files", "--stage", "-z")
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(project)
	if err != nil {
		return err
	}
	defer root.Close()
	// Git may know a file by other capitals than the folder does.
	fold := func(s string) string {
		if runtime.GOOS == "linux" {
			return s
		}
		return strings.ToLower(s)
	}
	copied := make(map[string]bool, len(have))
	for rel := range have {
		copied[fold(rel)] = true
	}
	var out bytes.Buffer
	for _, entry := range strings.Split(list, "\x00") {
		about, rel, ok := strings.Cut(entry, "\t")
		// Only stage 0 can be hidden. The others are a merge's conflicts.
		if !ok || !strings.HasSuffix(about, " 0") || copied[fold(rel)] {
			continue
		}
		if _, err := root.Lstat(filepath.FromSlash(rel)); err == nil {
			out.WriteString(rel + "\x00")
		}
	}
	if out.Len() == 0 {
		return nil
	}
	_, err = runGit(ctx, gitDir, &out, "update-index", "-z", "--skip-worktree", "--stdin")
	return err
}

// keepTimes gives large files kept with Git LFS the times they have in the
// project. Git then sees that they didn't change without the LFS program,
// which can't run in the sandbox on Windows. work is the copy.
func keepTimes(work *os.Root, gitDir string, have map[string]fileStamp) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	list, _ := runGit(ctx, gitDir, nil, "ls-files", "-z", "--", ":(attr:filter=lfs)")
	for _, rel := range strings.Split(list, "\x00") {
		if was, ok := have[rel]; ok {
			_ = work.Chtimes(filepath.FromSlash(rel), was.mod, was.mod)
		}
	}
}

// gitKept are the user's settings the copy needs: how files are compared, and
// which branch follows which, for "ahead by 2 commits".
var gitKept = regexp.MustCompile(`^(core\.(repositoryformatversion|autocrlf|eol|ignorecase|filemode|symlinks|precomposeunicode|longpaths)|extensions\.objectformat|branch\..+\.(remote|merge)|remote\..+\.fetch)$`)

// gitConfig is the copy's config, from what git config --list -z printed, and
// the text of the user's own list of files to ignore everywhere.
func gitConfig(settings string) (config, ignore string) {
	var b strings.Builder
	set := func(key, value string) {
		section, name, _ := strings.Cut(key, ".")
		quote := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)
		if i := strings.LastIndex(name, "."); i >= 0 {
			section, name = section+` "`+quote.Replace(name[:i])+`"`, name[i+1:]
		}
		fmt.Fprintf(&b, "[%s]\n\t%s = \"%s\"\n", section, name, quote.Replace(value))
	}
	home, _ := os.UserHomeDir()
	list := filepath.Join(home, ".config", "git", "ignore")
	for _, entry := range strings.Split(settings, "\x00") {
		key, value, ok := strings.Cut(entry, "\n")
		if !ok {
			value = "true" // a name alone means yes
		}
		switch {
		case key == "core.excludesfile":
			list = value
			if rest, ok := strings.CutPrefix(value, "~/"); ok {
				list = filepath.Join(home, filepath.FromSlash(rest))
			}
		case gitKept.MatchString(key):
			set(key, value)
		}
	}
	if info, err := os.Stat(list); err == nil && info.Mode().IsRegular() && info.Size() < 1<<20 {
		data, _ := os.ReadFile(list)
		ignore = string(data)
	}
	// Commits work in the copy, but not in the user's name.
	for _, kv := range [][2]string{{"core.bare", "false"}, {"core.safecrlf", "false"}, {"core.fsmonitor", "false"},
		{"gc.auto", "0"}, {"maintenance.auto", "false"}, {"commit.gpgsign", "false"}, {"tag.gpgsign", "false"},
		// See keepTimes.
		{"core.checkstat", "minimal"}, {"core.trustctime", "false"}, {"filter.lfs.required", "false"},
		{"filter.lfs.process", ""}, {"filter.lfs.clean", ""}, {"filter.lfs.smudge", ""},
		{"user.name", "OpenClose"}, {"user.email", "openclose@localhost"}} {
		set(kv[0], kv[1])
	}
	return b.String(), ignore
}

// giveGit gives a new copy its .git folder. Without one, as when the
// repository is damaged, commands still run.
func (b *box) giveGit(project string) {
	if b.git = gitStamp(project); b.git == "" {
		return
	}
	dst := filepath.Join(b.work, ".git")
	if makeGit(project, dst, b.have) != nil {
		_ = os.RemoveAll(dst)
		return
	}
	if work, err := os.OpenRoot(b.work); err == nil {
		keepTimes(work, dst, b.have)
		work.Close()
	}
}

// refreshGit makes the copy's .git folder again when the project's repository
// changed, as when the user commits while the AI works.
func (b *box) refreshGit(project string) {
	stamp := gitStamp(project)
	if stamp == b.git {
		return
	}
	b.git = stamp
	// Programs that ran in the copy can have put links in it, so the new
	// folder is made elsewhere and goes in through a root that refuses any
	// path leading out of it.
	dst, err := os.OpenRoot(b.root)
	if err != nil {
		return
	}
	defer dst.Close()
	_ = dst.RemoveAll("project/.git")
	if stamp == "" {
		return
	}
	made, err := scratchDir("run-")
	if err != nil {
		return
	}
	defer os.RemoveAll(made)
	if makeGit(project, made, b.have) != nil {
		return
	}
	from, err := os.OpenRoot(made)
	if err != nil {
		return
	}
	defer from.Close()
	err = fs.WalkDir(from.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return dst.MkdirAll("project/.git/"+name, 0o700)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		return copyInto(dst, filepath.FromSlash("project/.git/"+name), from, name, info)
	})
	if err != nil {
		_ = dst.RemoveAll("project/.git")
		return
	}
	if work, err := dst.OpenRoot("project"); err == nil {
		keepTimes(work, made, b.have)
		work.Close()
	}
}

// gitRefs is where the copy's branches and tags are and which one is checked
// out, or "" if it has no .git folder.
func gitRefs(work string) string {
	root, err := os.OpenRoot(work)
	if err != nil {
		return ""
	}
	defer root.Close()
	head, err := root.ReadFile(".git/HEAD")
	if err != nil {
		return ""
	}
	var b strings.Builder
	b.Write(head)
	packed, _ := root.ReadFile(".git/packed-refs")
	b.Write(packed)
	_ = fs.WalkDir(root.FS(), ".git/refs", func(name string, entry fs.DirEntry, err error) error {
		if err == nil && entry.Type().IsRegular() {
			data, _ := root.ReadFile(name)
			b.WriteString(name + " " + string(data))
		}
		return nil
	})
	return b.String()
}

var gitOnline = regexp.MustCompile(`\bgit(\.exe)?\s+(-\S+\s+)*(push|pull|fetch)\b`)

// gitNote is what a command's result says about git, or "". Told nothing, a
// model would tell the user that their work is committed, or that something is
// wrong with their access.
func gitNote(command string, passed bool, before, after string) string {
	switch {
	case after == "":
		return ""
	case !passed && gitOnline.MatchString(command):
		return "[Your copy isn't connected to the place the user's repository is kept online, so push, pull and fetch can't work here. Nothing is wrong with the user's access. Give them the command to run instead.]"
	case before != "" && before != after:
		return "[This changed Git only in your copy, which is deleted when your reply ends. The user's repository has no new commit, branch or other change from it. If they want that, give them the commands to run.]"
	}
	return ""
}

// gitHere is what run_command's description says about git, when a project
// in the chat has a repository.
func (s Session) gitHere() string {
	for _, id := range s.Folders {
		if dir, err := Directory(id); err == nil && hasGit(dir) {
			return " Git shows the project's history and changes there, but what you commit or change with it stays in that copy."
		}
	}
	return ""
}
