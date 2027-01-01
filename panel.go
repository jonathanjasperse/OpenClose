package main

// The side panel in coding mode: pages running on this computer, a look at the
// browser and the commands the AI is using, and the user's own terminals.

import (
	"context"
	"net/url"
	"os"
	"slices"

	"openclose/internal/coding"
	"openclose/internal/terminal"
)

// LocalSites lists the web apps running on this computer. known are addresses
// the user's terminals printed.
func (a *App) LocalSites(chatID string, known []string) []coding.Site {
	return a.localSites(a.ctx, chatID, known)
}

func (a *App) localSites(ctx context.Context, chatID string, known []string) []coding.Site {
	ai := a.chats.AIAddresses(chatID)
	skip := map[string]bool{}
	if u, err := url.Parse(a.llm.BaseURL()); err == nil {
		skip[u.Port()] = true // the AI engine has a page of its own
	}
	sites := coding.Sites(ctx, append(slices.Clone(ai), known...), skip)
	for i := range sites {
		sites[i].AI = slices.ContainsFunc(ai, func(u string) bool { return port(u) == port(sites[i].URL) })
	}
	return sites
}

// StopSite stops a web app the AI started, which stays up after its reply. It
// can stop nothing else.
func (a *App) StopSite(address string) bool { return a.chats.StopApp(address) }

func port(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Port()
}

// CheckSite gives the full address of a page on this computer once something
// answers there, or says why it can't be shown. The panel calls it before it
// opens or reloads a page, so what it kept of an older one is dropped here.
func (a *App) CheckSite(address string) (coding.Site, error) {
	s, err := coding.CheckSite(context.WithoutCancel(a.ctx), address)
	if err == nil {
		clearWebCache(a.ctx)
	}
	return s, err
}

// WatchBrowser gives the newest picture of the AI's browser in a chat.
func (a *App) WatchBrowser(chatID string, after int) coding.Screen {
	return a.chats.WatchBrowser(chatID, after)
}

// WatchCommands gives what the AI ran in a chat and what that prints, as far
// as it changed after change number after.
func (a *App) WatchCommands(chatID string, after int) coding.Commands {
	return a.chats.Commands(chatID, after)
}

// userShell is the user's own terminal, as the AI is told about it.
func userShell() coding.Shell {
	name, fence := terminal.Name()
	return coding.Shell{Name: name, Fence: fence}
}

// OpenTerminal starts a terminal in a project folder, or in the home folder
// when no project is given, and gives the folder it opened in.
func (a *App) OpenTerminal(id, projectID string, cols, rows int) (string, error) {
	dir, err := os.UserHomeDir()
	if projectID != "" {
		dir, err = coding.Directory(projectID)
	}
	if err != nil {
		return "", err
	}
	return dir, a.terminals.Open(id, dir, cols, rows)
}

// AttachTerminal says who shows a terminal from now on: reader is the caller's
// own name for itself, and only it is given what the terminal prints. A
// terminal that moves to another window is attached again there.
func (a *App) AttachTerminal(id, reader string) error { return a.terminals.Attach(id, reader) }

// ReadTerminal waits for a terminal to print something, and gives it.
func (a *App) ReadTerminal(id, reader string) (terminal.Output, error) {
	return a.terminals.Read(id, reader)
}

func (a *App) WriteTerminal(id, text string) error { return a.terminals.Write(id, text) }

// RunInTerminal runs commands from a reply in one of the user's terminals,
// once they click Run on them. It gives false when a program is running there.
// The chat shows that they were run from then on.
func (a *App) RunInTerminal(id, chatID string, commands []string) (bool, error) {
	ran, err := a.terminals.Run(id, commands)
	if ran {
		_ = a.store.CommandRan(chatID, commands) // it ran, even if that can't be noted
	}
	return ran, err
}

// RanCommands gives when the user last ran each command of a chat, in
// milliseconds since 1970, as the interface counts.
func (a *App) RanCommands(chatID string) map[string]int64 {
	out := map[string]int64{}
	for command, at := range a.store.RanCommands(chatID) {
		out[command] = at.UnixMilli()
	}
	return out
}

func (a *App) ResizeTerminal(id string, cols, rows int) error {
	return a.terminals.Resize(id, cols, rows)
}

func (a *App) CloseTerminal(id string) { a.terminals.Close(id) }
