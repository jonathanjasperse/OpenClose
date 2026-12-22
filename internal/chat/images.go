package chat

// Pictures from the web. When web search is on, the model is also offered a
// find_image tool. The app searches for pictures, downloads the best few,
// saves them as library files (so Delete my data removes them) and shows them
// in the reply. The model is told the titles and sites, not given the
// pictures, so it only says what the search said about them.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"openclose/internal/llama"
	"openclose/internal/paths"
	"openclose/internal/search"
	"openclose/internal/store"
)

const (
	maxImageSearches  = 2 // picture searches for one message
	picturesPerSearch = 3
)

var pictureRequest = regexp.MustCompile(`(?i)\b(show|send|find|get|see|display|look up)\b.{0,80}\b(pictures?|photos?|images?)\b|^\s*(pictures?|images?|photos?) of\b`)

func wantsPicture(text string) bool { return pictureRequest.MatchString(text) }

var findImageTool = llama.Tool{Type: "function", Function: llama.ToolFunction{
	Name: "find_image",
	Description: "Find pictures on the internet and show them to the user in your reply. Use it when the user asks to see, " +
		"find or show a picture, photo or image of something, or when a picture would clearly help. Don't use it for " +
		"greetings, writing, or questions that need only words. The pictures appear below your answer by themselves: " +
		"don't write image links or markdown for them.",
	Parameters: map[string]any{
		"type": "object",
		"properties": map[string]any{
			"query": map[string]any{
				"type":        "string",
				"description": "What the picture shows, in a few words, like an image-search query.",
			},
		},
		"required": []string{"query"},
	},
}}

// pictureSaver saves a downloaded picture as a library file and returns its ID.
func (s *Service) pictureSaver(chatID string) func(p *search.Picture, caption string) (string, error) {
	return func(p *search.Picture, caption string) (string, error) {
		ext := map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp"}[p.Mime]
		id := store.NewID()
		path := filepath.Join(paths.FilesDir(), id+ext)
		if err := os.WriteFile(path, p.Data, 0o644); err != nil {
			return "", err
		}
		name := strings.TrimPrefix(shotName(caption, time.Now()), "Screenshot - ")
		if strings.HasPrefix(name, "Screenshot ") {
			name = "Picture " + time.Now().Format("2006-01-02 15.04.05")
		}
		s.Store.AddFile(store.File{
			ID: id, Name: name + ext, Path: path, Kind: "image", Mime: p.Mime,
			Size: int64(len(p.Data)), Created: time.Now(), ChatID: chatID, Origin: "created",
		})
		return id, nil
	}
}

// findImages runs one picture search. It returns one action per picture shown
// (each shows with its own caption) and what to tell the model.
func (s *Service) findImages(ctx context.Context, chatID, query string, status func(string)) ([]store.Action, string) {
	if query == "" {
		return nil, "The search needs a query. Call find_image with a few words describing the picture."
	}
	label := "Picture of “" + query + "”"
	status("Looking for pictures of “" + query + "”…")
	found, err := s.Search.Images(ctx, query, 12)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ""
		}
		return nil, "Picture search is unavailable right now. Tell the user you couldn't get pictures, and answer in words."
	}
	if len(found) == 0 {
		return nil, "No pictures were found for " + fmt.Sprintf("%q", query) + ". Try different words, or answer in words."
	}
	status("Downloading pictures…")
	save := s.pictureSaver(chatID)
	ctx, stop := context.WithTimeout(ctx, 30*time.Second)
	defer stop()
	var acts []store.Action
	var b strings.Builder
	for _, r := range found {
		if ctx.Err() != nil || len(acts) >= picturesPerSearch {
			break
		}
		fctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		p, err := r.Fetch(fctx)
		cancel()
		if err != nil {
			continue
		}
		caption := strings.TrimSpace(r.Title)
		if site := search.Site(r.Page); site != "" {
			if caption == "" {
				caption = site
			} else {
				caption += " — " + site
			}
		}
		id, err := save(p, caption)
		if err != nil {
			continue
		}
		f, _ := s.Store.GetFile(id)
		page := r.Page
		if !strings.HasPrefix(page, "https://") && !strings.HasPrefix(page, "http://") {
			page = ""
		}
		acts = append(acts, store.Action{Label: label, Result: caption,
			Shot: &store.Shot{File: id, Name: f.Name, Page: page, Caption: caption, Width: p.Width, Height: p.Height}})
		fmt.Fprintf(&b, "%d. %s\n", len(acts), caption)
	}
	if len(acts) == 0 {
		return nil, "None of the pictures found could be downloaded. Tell the user, and answer in words."
	}
	return acts, fmt.Sprintf("Showed the user %d pictures of %q below your answer:\n%s"+
		"You can't see them, so say only what these titles say. Don't write image links or markdown. "+
		"Mention that the pictures come from the sites named.", len(acts), query, b.String())
}
