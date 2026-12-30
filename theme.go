package main

// The light and dark looks. The user picks one in the title bar or Settings.
// The colours are in app.css. What is here makes a window start in the right
// one, so it never flashes black or white before its page has loaded.

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"strconv"

	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"openclose/internal/paths"
)

// themeEnv tells the other windows, which are copies of the app without its
// settings, which look to start in.
const themeEnv = "OPENCLOSE_THEME"

type look bool // whether it is the light one

func (a *App) look() look { return a.store.Settings().Theme == "light" }

func (a *App) windowEnv() []string {
	theme := "dark"
	if a.look() {
		theme = "light"
	}
	return append(editorEnv(), themeEnv+"="+theme)
}

func lookFromEnv() look { return os.Getenv(themeEnv) == "light" }

// savedLook reads it from the settings, for the code editor. It is a program
// of its own that stays open when the main window closes.
func savedLook() look {
	var s struct{ Theme string }
	b, err := os.ReadFile(paths.SettingsFile())
	return err == nil && json.Unmarshal(b, &s) == nil && s.Theme == "light"
}

// background matches --bg in app.css.
func (light look) background() *options.RGBA {
	if light {
		return &options.RGBA{R: 255, G: 255, B: 255, A: 255}
	}
	return &options.RGBA{R: 0, G: 0, B: 0, A: 255}
}

func (light look) windows() windows.Theme {
	if light {
		return windows.Light
	}
	return windows.Dark
}

func (light look) mac() mac.AppearanceType {
	if light {
		return mac.NSAppearanceNameAqua
	}
	return mac.NSAppearanceNameDarkAqua
}

const darkPage, lightPage = `<html lang="en"`, `<html lang="en" data-theme="light"`

// page marks the start page, so its first paint is in the right look.
func page(light func() look) assetserver.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !light() || r.URL.Path != "/" && r.URL.Path != "/index.html" {
				next.ServeHTTP(w, r)
				return
			}
			held := heldPage{ResponseWriter: w, code: http.StatusOK}
			next.ServeHTTP(&held, r)
			body := bytes.Replace(held.body.Bytes(), []byte(darkPage), []byte(lightPage), 1)
			if w.Header().Get("Content-Length") != "" {
				w.Header().Set("Content-Length", strconv.Itoa(len(body)))
			}
			w.WriteHeader(held.code)
			_, _ = w.Write(body)
		})
	}
}

// heldPage keeps a page back so it can be changed before it is sent.
type heldPage struct {
	http.ResponseWriter
	code int
	body bytes.Buffer
}

func (h *heldPage) WriteHeader(code int)        { h.code = code }
func (h *heldPage) Write(b []byte) (int, error) { return h.body.Write(b) }
