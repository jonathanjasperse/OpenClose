package coding

// The tools that run a project and look at it: run_command, start_app,
// open_page, click_page, type_page, choose_file and send_screenshot.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"strconv"
	"strings"
	"time"

	"openclose/internal/store"
)

// runCommand runs a command (run_command) or starts an app (start_app) in the
// reply's copy of the project, once the user allows it in Ask mode. sub is the
// folder in the project to run it from.
func (s Session) runCommand(ctx context.Context, name, dir, sub string, index int, a arguments) (string, *store.Change, error) {
	command := a.Command
	if command == "" {
		return "", nil, errors.New("give the command to run, e.g. npm test")
	}
	docker := name == "run_command" && s.docker()
	switch {
	case docker:
		if sub != "." {
			return "", nil, errors.New("give just the project number, e.g. 1: the test environment runs from the top of the project")
		}
	case !sandboxReady():
		return "", nil, errNoSandbox
	case name == "start_app" && s.Live == nil:
		return "", nil, errors.New("apps can't be started in this chat")
	}
	if err := s.Live.adbNote(command); err != nil {
		return "", nil, err
	}
	where := s.projectName(index)
	if sub != "." {
		where += "/" + sub
	}
	question, detail := "Run this command?", "In a copy of "+where+" on this computer:\n"+command
	if docker {
		detail = "In a copy of " + where + " in " + s.Image + ":\n" + command
	} else if s.Packages {
		detail += "\nIt can download packages and tools from package sites."
	}
	limit := time.Duration(a.Minutes) * time.Minute
	if name == "run_command" && !docker && limit > commandLimit {
		detail += fmt.Sprintf("\nIt may take up to %d minutes.", int(min(limit, longestCommand).Minutes()))
	}
	if name == "start_app" {
		question = "Start this app?"
	}
	if !s.allowed(ctx, question, detail, nil) {
		return "", nil, errors.New("declined. Don't run it again unless the user asks")
	}
	if s.Live.androidReady() && usesADB.MatchString(command) {
		_, _ = s.Live.startADB() // without it, the command would start its own
	}
	var out string
	var err error
	switch {
	case docker:
		var log *CommandLog
		if s.Live != nil {
			log = s.Live.Commands
		}
		out, err = run(ctx, log, where, dir, s.Image, command)
	case name == "run_command":
		out, err = runHere(ctx, s.Live, s.Folders[index-1], dir, sub, command, s.budget(), limit, s.Packages)
	default:
		out, err = s.Live.start(ctx, s.Folders[index-1], dir, sub, command, s.budget(), s.Packages)
	}
	return out, nil, err
}

// projectName is the name of project index, as the user sees it.
func (s Session) projectName(index int) string {
	if name := nameOf(s.Folders[index-1]); name != "" {
		return name
	}
	return "project " + strconv.Itoa(index)
}

// nameOf is the name of the project with an ID, or "" when it is gone.
func nameOf(project string) string {
	for _, f := range List() {
		if f.ID == project {
			return f.Name
		}
	}
	return ""
}

// sendShot takes a screenshot of a page or window and saves it for the user,
// who sees it in the reply.
func (s Session) sendShot(ctx context.Context, a arguments) (*store.Shot, string, error) {
	if !s.canStart() || (browserPath() == "" && !desktopApps()) || s.SendShot == nil {
		return nil, "", errors.New("screenshots can't be sent in this chat")
	}
	switch which := strings.ToLower(a.Window); {
	case strings.Contains(which, "emulator"), which == "phone", which == "android",
		which == "" && a.URL == "" && !s.Live.hasPage() && (s.Live.hasPhone() || s.Live.hadPhone()):
		return s.sendPhone(ctx)
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	// A window, when one is asked for, or when there is no page to show.
	if a.Window != "" || browserPath() == "" || (a.URL == "" && !s.Live.hasPage() && s.Live.anyWindow()) {
		pic, about, err := s.Live.windowShot(a.Window)
		if err != nil {
			return nil, "", err
		}
		return s.deliver(pic, about+".")
	}
	address := ""
	if a.URL != "" || !s.Live.hasPage() {
		addr, known, err := s.Live.resolvePage(a.URL)
		if err != nil {
			return nil, "", err
		}
		if !known && !s.allowed(ctx, "Open this page?", "It isn't from an app started in this reply:\n"+addr, nil) {
			return nil, "", errors.New("declined. Don't open it again unless the user asks")
		}
		address = addr
	}
	pic, about, err := s.Live.snap(ctx, address, a.Whole)
	if err != nil {
		return nil, "", err
	}
	return s.deliver(pic, "the "+about)
}

// sendPhone is sendShot for the emulator. If that closed with an earlier reply,
// it opens the app on it again, which can take longer than a picture does.
func (s Session) sendPhone(ctx context.Context) (*store.Shot, string, error) {
	again := ""
	if !s.Live.hasPhone() {
		var err error
		if again, err = s.reopen(ctx); err != nil {
			return nil, "", err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	pic, about, err := s.Live.phoneShot(ctx)
	if err != nil {
		return nil, "", err
	}
	shot, out, err := s.deliver(pic, about+".")
	if err == nil && again != "" {
		out += "\n" + again
	}
	return shot, out, err
}

// deliver saves a screenshot for the user and words the result for the model.
//
// A model that can see pictures gets the same one back, so that what it says
// about it comes from the picture. It doesn't write a caption: that was
// written before the picture existed, so it was a guess shown to the user as
// fact. The caption is the page's or window's own title.
func (s Session) deliver(pic picture, about string) (*store.Shot, string, error) {
	id, err := s.SendShot(pic.Data, pic.Mime, pic.Title)
	if err != nil {
		return nil, "", fmt.Errorf("the screenshot couldn't be saved: %v", err)
	}
	seen := ""
	if s.Vision {
		if img, _, err := image.Decode(bytes.NewReader(pic.Data)); err == nil {
			seen, _ = modelPicture(img)
		}
	}
	out := "Sent the user a screenshot of " + about + "\nIt is in your reply. "
	if seen != "" {
		s.Live.mu.Lock()
		s.Live.shot = seen
		s.Live.mu.Unlock()
		out += "The same picture is attached here: look at it before you write anything about it. Say only what you can see in it, and if it doesn't show what the user asked for, say that, or fix it and send another."
	} else {
		out += "You can't see it, so don't say what it shows."
	}
	return &store.Shot{File: id, Caption: pic.Title, Width: pic.Width, Height: pic.Height}, out, nil
}

// page runs open_page, click_page, type_page and choose_file.
func (s Session) page(ctx context.Context, name string, a arguments) (string, error) {
	if !s.canStart() || browserPath() == "" {
		return "", errors.New("pages can't be looked at in this chat")
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	switch name {
	case "open_page":
		address := ""
		if a.URL != "" || !s.Live.hasPage() {
			addr, known, err := s.Live.resolvePage(a.URL)
			if err != nil {
				return "", err
			}
			if !known && !s.allowed(ctx, "Open this page?", "It isn't from an app started in this reply:\n"+addr, nil) {
				return "", errors.New("declined. Don't open it again unless the user asks")
			}
			address = addr
		}
		return s.Live.openPage(ctx, address, a.LookFor, s.budget(), s.Vision)
	case "click_page":
		if a.Element == "" {
			return "", errors.New("give element: its number from the page, e.g. 3, or its text")
		}
		return s.Live.act(ctx, s.budget(), s.Vision, func(br *browser) (string, error) { return br.click(ctx, a.Element) })
	case "choose_file":
		if len(a.Paths) == 0 {
			return "", errors.New("give path: the file to choose, e.g. sample.pdf or 1/tests/photo.jpg")
		}
		return s.Live.act(ctx, s.budget(), s.Vision, func(br *browser) (string, error) {
			files, names, err := s.pickFiles(br, a.Paths)
			if err != nil {
				return "", err
			}
			return br.chooseFiles(ctx, a.Element, files, names)
		})
	default:
		if a.Element == "" {
			return "", errors.New("give element: the field's number from the page, e.g. 2, or its label")
		}
		return s.Live.act(ctx, s.budget(), s.Vision, func(br *browser) (string, error) { return br.typeInto(ctx, a.Element, a.Text, a.Enter) })
	}
}
