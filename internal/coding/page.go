package coding

// Shows a project's own web page on the phone when nothing serves it: its files
// as they are, read only, and never one that the editor leaves out.

import (
	"html"
	"io"
	"net/http"
	"os"
	"path"
	"regexp"
	"strings"
)

// Page is a web page in a project.
type Page struct {
	Dir   string // the folder in the project that it is served from, "" for the project itself
	File  string
	Title string
}

// A page that loads these needs its tools to build it, and would stay empty.
var unbuilt = regexp.MustCompile(`(?i)<script[^>]+src=["'][^"']+\.(?:tsx?|jsx|vue|svelte)["'?]`)

// Pages finds the pages of a project that work as plain files.
func Pages(project string) []Page {
	for _, dir := range pageDirs {
		names := []string{"index.html"}
		if dir == "" {
			names = append(names, loosePages(project)...)
		}
		var out []Page
		for _, name := range names {
			file, err := openPage(project, path.Join(dir, name))
			if err != nil {
				continue
			}
			start, _ := io.ReadAll(io.LimitReader(file, 64<<10))
			file.Close()
			if unbuilt.Match(start) {
				continue
			}
			p := Page{Dir: dir, File: name}
			if m := titleTag.FindSubmatch(start); m != nil {
				title := []rune(strings.Join(strings.Fields(html.UnescapeString(string(m[1]))), " "))
				p.Title = string(title[:min(len(title), 80)])
			}
			if out = append(out, p); name == "index.html" {
				break // it leads to the others
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return nil
}

// pageDirs are where a page usually is: the project itself, or what its tools
// built.
var pageDirs = []string{"", "dist", "build", "public"}

// PageDir says whether pages may be served from a folder of a project.
func PageDir(dir string) bool {
	for _, d := range pageDirs {
		if d == dir {
			return true
		}
	}
	return false
}

func loosePages(project string) []string {
	dir, err := Directory(project)
	if err != nil {
		return nil
	}
	found, _ := os.ReadDir(dir)
	var names []string
	for _, f := range found {
		if name := f.Name(); strings.HasSuffix(name, ".html") && name != "index.html" && len(names) < 6 {
			names = append(names, name)
		}
	}
	return names
}

func openPage(project, rel string) (http.File, error) {
	root, p, err := openProject(project, rel)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if info, err := root.Lstat(p); err != nil || !info.Mode().IsRegular() {
		return nil, gone
	}
	return root.Open(p)
}

// Windows lets other programs change what the system says a file is.
var pageKinds = map[string]string{
	".html": "text/html; charset=utf-8", ".htm": "text/html; charset=utf-8", ".css": "text/css; charset=utf-8",
	".js": "text/javascript; charset=utf-8", ".mjs": "text/javascript; charset=utf-8", ".json": "application/json",
	".map": "application/json", ".svg": "image/svg+xml", ".wasm": "application/wasm", ".txt": "text/plain; charset=utf-8",
	".webmanifest": "application/manifest+json", ".ico": "image/x-icon", ".webp": "image/webp", ".avif": "image/avif",
	".woff": "font/woff", ".woff2": "font/woff2", ".ttf": "font/ttf", ".otf": "font/otf",
	".mp3": "audio/mpeg", ".wav": "audio/wav", ".ogg": "audio/ogg", ".mp4": "video/mp4", ".webm": "video/webm",
}

// ServePage serves the files of a project, from one of pageDirs.
func ServePage(project, dir string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "These are only files.", http.StatusMethodNotAllowed)
			return
		}
		rel := strings.TrimPrefix(r.URL.Path, "/")
		if rel == "" || strings.HasSuffix(rel, "/") {
			rel += "index.html"
		}
		name := rel
		if dir != "" {
			rel = dir + "/" + rel
		}
		file, err := openPage(project, rel)
		if err != nil {
			if again, err := openPage(project, rel+"/index.html"); err == nil {
				again.Close()
				http.Redirect(w, r, "/"+name+"/", http.StatusFound)
				return
			}
			http.Error(w, "This file isn't in the project.", http.StatusNotFound)
			return
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil {
			http.Error(w, "This file couldn't be read.", http.StatusNotFound)
			return
		}
		if kind := pageKinds[strings.ToLower(path.Ext(rel))]; kind != "" {
			w.Header().Set("Content-Type", kind)
		}
		w.Header().Set("Cache-Control", "no-cache") // it changes while it is worked on
		http.ServeContent(w, r, "", info.ModTime(), file)
	})
}
