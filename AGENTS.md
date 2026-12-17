# Working on OpenClose

This file is for coding agents and for people who want to change OpenClose. Read it before you touch anything.

OpenClose is a desktop app, built with Go and Wails with a React and TypeScript interface, that runs open AI models on the user's own computer through llama.cpp. It is made by Jonathan Jasperse, released as free, open-source software under the MIT License at github.com/jonathanjasperse/OpenClose, and is meant for everyone, including people who have never used AI before. That shapes almost every decision below.

## Rules that matter most

OpenClose uses the internet to download models, for the web searches the user switches on, and in coding mode for the code libraries pages load while the AI tests a web project and for the packages and tools its commands download from package sites, both of which the user can switch off. Ask the maintainer before adding a new kind of network use. When one is added, tell the user in the interface and describe it in EULA.txt.

Tuning is automatic and lives in internal/llama. If you are tempted to add a setting, ask whether the app can decide it instead.

Error messages are written for someone who has never seen a terminal. Say what happened and what to do next, in plain words.

The look is dark with black and white accents, and no gradients for decoration. Colour is kept for a few set places. Thinking is blue: the Thinking button in the message box, and the light beside a chat that is writing a reply, share one blue. The three dots that orbit while the AI thinks are purple, and purple is used nowhere else. Status lights are green when ready, amber while loading and red on errors. In coding mode the context bar starts green and turns gradually red as the context fills. In coding mode, added lines are green and removed lines are red. Code is coloured by language with a palette that leaves out red, green and purple. The code editor window is the exception: it colours code the way VS Code's dark theme does, shows markdown files the way GitHub does (with GitHub's link and alert colours), and its file icons for the most common languages wear those languages' own colours, because that is what people who write code expect to see. Apart from that bar, red is only for destructive actions. Reuse the classes in frontend/src/styles/app.css before inventing new ones.

User data is sacred. Never read, move or delete anything outside the app's data folder, with one exception. Files added to chats and the Library are copied in, and the app works on the copies, never the originals. The exception is coding mode, where the AI works directly in project folders the user picked with the folder picker. Those folders are reached only through internal/coding, which keeps the AI inside them, hides version history, secrets, dependency folders and links, and refuses drives, the home folder and the app's own folders. Every change the AI makes is written to the undo history before it happens, and the change is refused if that fails, so the user can always undo it. Undo never overwrites a file the user changed since. Commands, apps and the browser the AI starts work on a temporary copy, never in the folder itself. Each reply makes one copy of each project it runs something in, brings it up to date before each command, and deletes it when the reply ends. Files from it reach the project only through save_to_project, which writes them to the undo history first, like any other change; it saves up to 256 MB at a time, and past 2 GB of history the oldest replies holding big files are forgotten. Commands, apps and the browser are confined so they can't change anything else: at low integrity inside a job object on Windows, under a sandbox profile on macOS and in bubblewrap on Linux. On Windows the copies live in a hidden .openclose folder in the home folder, because programs at low integrity may be refused AppData. Dependency folders are linked into the copy read-only. Commands' web requests go to a gatekeeper in internal/coding/gate.go that lets them reach only the package sites listed there, and what they download is kept in a cache folder next to the copies; when the user switches downloads off, package managers are set to work offline and web requests go to a proxy that leads nowhere. The browser can only open pages on this computer, though those pages may load code libraries from cdnjs, jsDelivr and unpkg unless the user switches that off. Files the AI chooses in a page's file picker are copied into the browser's own temporary folder, and what pages download is saved there too, so neither touches the project. On Windows, apps the AI starts run on a hidden desktop of their own, so their windows never appear on the user's screen. The window tools picture those windows and post clicks and keys to them, pausing the app's thread for a moment so each click arrives whole. When the user turns on Audio plugin testing, which is off by default, test_plugin runs REAPER the same way, from a slim copy of its program in the runs folder with a fresh profile each time: dummy audio, no update check, and no plugins but the one under test, because the profile tells REAPER it already tried every plugin in the shared VST3 folder. REAPER's evaluation reminder is never clicked, and the AI is never shown it. Removing a project or deleting the user's data forgets the link and its undo history but leaves the folder and its files alone.

Do not commit model files, build output, bundled engines, logs, secrets or signing certificates. The .gitignore already covers build/bin, build/deps, build/.cache, build/redist, dist and frontend/dist.

## Commands

Run these from the repository root. You need Go 1.26 or newer, Node 20 or newer, and the Wails CLI.

```
go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.1
go test ./internal/...
cd frontend && npm install && npx tsc --noEmit
```

To run the app with live reload set WAILS_DEV_ALLOWED_HOSTS=wails.localhost and run `wails dev`. The app needs the llama.cpp engine and the search service in build/deps, which scripts/fetch-deps.ps1 prepares on Windows and scripts/build-mac.sh prepares on a Mac.

To build installers, run scripts/build-windows.ps1 on Windows (add -NoInstaller for just the exe) or scripts/build-mac.sh arm64 or x64 on a Mac. The macOS installers also build in GitHub Actions through .github/workflows/macos.yml. Pinned versions of every bundled engine are in scripts/deps.json.

The end-to-end tests talk to a real model and are skipped unless you pass the e2e tag. Point OPENCLOSE_DATA_DIR at a folder that contains models/<model-id>/*.gguf and OPENCLOSE_RESOURCES_DIR at build/deps/<os>-<arch>, then run `go test -tags e2e -run E2E -v -timeout 30m ./internal/chat/`.

## Where things live

main.go and app.go are the bridge. Every exported method on App is callable from the interface. Wails generates the TypeScript bindings in frontend/wailsjs when you run wails dev or wails build. If you add or change a method and cannot run Wails, update frontend/wailsjs/go/main/App.js, App.d.ts and models.ts by hand to match, then call it through frontend/src/lib/api.ts.

internal/llama starts and talks to llama-server. tune.go picks settings from the hardware. internal/catalog lists the downloadable models and recommends one. internal/hardware detects memory, graphics and disk. internal/chat runs conversations: prompts, web search as a tool, citations, summarizing long chats and spreadsheet mode. internal/coding runs coding mode: the project folders, the AI's tools, the undo history, and the sandbox where commands, apps and a browser run. Its window files look at and work app windows, its reaper files run REAPER for plugin tests, and audio.go measures what a plugin does to sound. Its finding tools in search.go are written for small models, which guess at names and search for short words: they ignore case and punctuation, show the closest lines when nothing matches, and when a query is a whole word somewhere they show only those lines and list the longer words it hides in elsewhere (sidebar for ide), so results stay short and on point. When a model misreads what a tool gave it, change what the tool returns before adding rules to the prompt. internal/sheets turns Excel files into a grid a small model can read and back again. internal/docs extracts text from PDFs, Word and PowerPoint files. internal/search runs the bundled SearXNG. internal/store saves chats, the library and settings as JSON. internal/schedule runs scheduled messages. internal/download fetches models with resume. internal/paths decides where data and bundled engines live on each operating system. internal/procutil starts helper processes quietly and makes sure they die with the app.

The interface is in frontend/src. App.tsx holds state and routing, components/ holds the screens, and lib/ holds the typed wrapper around the Go methods.

## Conventions

Keep code simple and commented where the reason is not obvious. Prefer the standard library. Every new Go package that touches the disk takes its location from internal/paths, so tests can redirect it with OPENCLOSE_DATA_DIR.

Everything must work on Windows, macOS and Linux paths even though installers exist only for the first two. Use filepath, never hard-coded separators, and keep platform code in files with build tags.

Add tests next to what you change. Tests that need a real model or the network must be behind the e2e tag.

Several files use Windows line endings. Keep each file's existing endings so diffs stay small. Shell scripts and plists must stay LF, and .gitattributes enforces that.

## Common changes

To add a model, add an entry to All in internal/catalog/catalog.go with its files, size in bytes, tier, ActiveFrac and its real name and a plain-language description. Check recommend_test.go still passes.

To add a screen, add a name to View in components/Sidebar.tsx, a nav button there, a page component in components/Pages.tsx, and a branch in the view chain in App.tsx.

To store a new kind of user data, make sure it lives under the folders that internal/store.Wipe clears (chats, files, logs) or add it there, so Delete my data stays truthful.

To change what is bundled, edit scripts/deps.json and both fetch scripts, update THIRD_PARTY_NOTICES.md, and rebuild.

## Before you finish

Run go test ./internal/... and npx tsc --noEmit in frontend. If you changed anything the user sees, run the app and look at it. Keep README.md a short manual written for users, not developers.
