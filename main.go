package main

import (
	"embed"
	"os"
	"runtime"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	wr "github.com/wailsapp/wails/v2/pkg/runtime"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/appicon.png
var icon []byte

func main() {
	// The code editor is a window of its own, so it runs as a second copy of
	// the app (see editor.go).
	if len(os.Args) == 3 && os.Args[1] == editorFlag {
		runEditor(os.Args[2])
		return
	}
	app := NewApp()

	err := wails.Run(&options.App{
		Title:     "OpenClose",
		Width:     1280,
		Height:    840,
		MinWidth:  880,
		MinHeight: 600,
		// Fill the screen on start so nothing is cut off at any display scaling.
		WindowStartState: options.Maximised,
		// Custom title bar on Windows (like the rest of the interface);
		// native traffic lights on macOS.
		Frameless: runtime.GOOS == "windows",
		AssetServer: &assetserver.Options{
			Assets:  assets,
			Handler: app.fileHandler(),
		},
		BackgroundColour: &options.RGBA{R: 18, G: 18, B: 18, A: 255}, // matches --bg in app.css
		OnStartup:        app.startup,
		OnShutdown:       app.shutdown,
		DragAndDrop: &options.DragAndDrop{
			EnableFileDrop:     true,
			DisableWebViewDrop: true,
		},
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "io.github.jonathanjasperse.openclose",
			OnSecondInstanceLaunch: func(options.SecondInstanceData) {
				if app.ctx != nil {
					wr.WindowUnminimise(app.ctx)
					wr.Show(app.ctx)
				}
			},
		},
		// Editor is bound here too so its methods get bindings; with no
		// project they do nothing.
		Bind: []interface{}{app, &Editor{}},
		Windows: &windows.Options{
			Theme:                windows.Dark,
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
		},
		Mac: &mac.Options{
			TitleBar:   mac.TitleBarHiddenInset(),
			Appearance: mac.NSAppearanceNameDarkAqua,
			About: &mac.AboutInfo{
				Title:   "OpenClose",
				Message: "AI that runs on your own computer.\nBy Jonathan Jasperse.",
				Icon:    icon,
			},
		},
	})
	if err != nil {
		println("Error:", err.Error())
	}
}
