# Working on OpenClose

This file is for coding agents and for people who want to change OpenClose.

OpenClose is a desktop app that runs open AI models on the user's own computer. The program is written in Go, the interface in React and TypeScript, and Wails joins the two. An Android app talks to it. It is made by Jonathan Jasperse, released as free, open-source software under the MIT License at github.com/jonathanjasperse/OpenClose, and is meant for everyone, including people who have never used AI before.

**Read Part 1 whole. It is short.** Part 2 is reference: find the heading for what you are changing, and read only that.

# Part 1: what everyone must know

## How to work, step by step

1. Read the request. Do that, and nothing else.
2. Find the file in the table "Where to change what". Search for a word you can see in the app if the table doesn't help.
3. Read the code you will change and the code that calls it. Never guess what a function is called or what it takes: search for it.
4. Read the section of Part 2 about that area.
5. Make the smallest change that does the job, in the style of the code around it.
6. Add or change a test beside it.
7. Run the checks under "Before you finish". Fix what fails, and run them again.
8. Say what you changed, which checks you ran and what they printed. If you couldn't run one, say so.

If you are stuck after two tries at the same problem, stop and say what you tried and what happened. Don't try random changes.

## Do

- **Do** change only the lines you need. Edit a part of a file rather than writing the whole file again.
- **Do** reuse what is there: a function, a class in app.css, an icon in Icons.tsx. Search before you write a new one.
- **Do** use Go's standard library, and plain React.
- **Do** write text and errors for someone who has never seen a terminal. Say what happened and what to do next.
- **Do** use colour variables such as `var(--text-2)`, and look at your change in the dark and in the light look.
- **Do** build paths with `filepath.Join`, and take folders from internal/paths.
- **Do** put code for one system in a file named for it, such as `window_windows.go`, and give the other systems a file that does without.
- **Do** keep each file's line endings. `git ls-files --eol FILE` shows them, and a diff of the whole file means you changed them.
- **Do** write a comment when the reason for something can't be seen in the code. Say why, not what.
- **Do** run the checks, every time, even for a small change.

## Do not

- **Do not** read, change, move or delete files outside the app's data folder. The only exceptions are under "The user's files" in Part 2.
- **Do not** add a new use of the internet, a new dependency, a new setting or a new download without asking the maintainer.
- **Do not** weaken a safety rule so that something works: the sandbox, the undo history, a question the user is asked, never.go, the gatekeeper in gate.go, or a switch that is off by default.
- **Do not** let the AI or the phone turn on a switch that only the user may turn on.
- **Do not** put a password or a key into settings, logs, errors, tests or anything the page or the phone is given.
- **Do not** edit what is generated: frontend/wailsjs, frontend/dist, build/bin, build/deps, dist.
- **Do not** delete, skip or loosen a test so that it passes. If a test is wrong, say why.
- **Do not** change numbers in tune.go, strata.go or agent.go that a comment says were measured, unless you measured again.
- **Do not** tidy, rename or reformat code you weren't asked about.
- **Do not** write `#fff`, `gray` or any other fixed colour in the interface, and add no gradients for decoration.
- **Do not** commit, push, tag or publish. The maintainer does that.
- **Do not** close or start the installed OpenClose, and do not use its data for a test.
- **Do not** say that something works if you didn't see it work.

## Stop and ask first

Ask the maintainer, and wait for the answer, when a change would do one of these.

| It would | Example |
|---|---|
| Send something to a new place, or download from one | A new online service, an update check |
| Reach more of the user's files or apps | A new exception to "The user's files" |
| Take something off a list of what is refused | An app in never.go, a folder in internal/coding |
| Add a setting or a dependency | A new npm package or Go module |
| Change how saved chats or settings are written | A renamed JSON field |
| Remove something the user can do today | |

## Where to change what

| To change | Look in |
|---|---|
| Something the page asks the program to do | app.go, coding.go, agent.go, services.go and the other .go files in the root, then frontend/src/lib/api.ts |
| How a chat answers, its prompt, its tools | internal/chat |
| What the AI can do in a project | internal/coding (tools.go lists the tools) |
| Agent mode | internal/chat/agent.go, internal/agent, internal/mail |
| Models people can download | internal/catalog/catalog.go |
| Which settings a model starts with | internal/llama/tune.go |
| Models on a server or an online service | internal/remote, services.go, components/Services.tsx |
| Using the user's apps | internal/apps |
| Chats and settings on disk | internal/store |
| What the phone may ask for | phone.go and the other phone_*.go files in the root |
| A screen on the computer | frontend/src/components (App.tsx decides which one shows) |
| How the computer's interface looks | frontend/src/styles/app.css |
| A screen on the phone | frontend/src/mobile (main.tsx decides which one shows) |
| How the phone's interface looks | mobile.css, drive.css and ide.css in frontend/src/mobile, and wide.css for tablets and phones on their side |
| What both share | frontend/src/styles/shared.css and code.css, frontend/src/lib |
| What Android itself does | android/app/src/main/java |
| Installers and what comes with them | scripts, scripts/deps.json |

## Recipes

**Add something the page can ask the program**

1. Write an exported method on `App` in the root file that fits, such as coding.go.
2. Run `wails generate module` in the root. It writes frontend/wailsjs. If you can't run it, change App.js, App.d.ts and models.ts in there by hand to match.
3. Add a line for it to frontend/src/lib/api.ts, and call it through `api`.

**Let the phone ask for something**

1. Add a route to `phoneAPI` in phone.go. Don't pass on an App method that can do more than the phone may.
2. Call it with `call("route", {...})` in frontend/src/mobile. Add the name to the list in `request` in Remote.java too, or the Android app refuses it. TestPhoneAppPassesOn in phone_editor_test.go checks that.
3. Add a test beside phone_test.go. An older computer doesn't have your route, so let the phone say so in plain words.

**Add a model:** add an entry to `All` in internal/catalog/catalog.go with its files, size in bytes, tier, ActiveFrac, real name and a plain description. Check that recommend_test.go still passes.

**Add an online service:** add an entry to the list in internal/remote/makers.go. Most services speak like OpenAI's chat completions, and need nothing else. Add it to remote_test.go, name it in EULA.txt and README.md, and ask the maintainer first.

**Add a screen on the computer:** add a name to `View` in components/Sidebar.tsx, a button there, a component in components/Pages.tsx and a branch where App.tsx chooses the view.

**Add an area that scrolls:** add its class to the list in shared.css that makes it fade out at the edges. The code editor, terminals, spreadsheets and PDF pages keep plain edges.

**Store something new:** keep it in a folder that `Wipe` in internal/store clears (chats, files, logs), or add it there. "Delete my data" must stay true. Lock secrets with internal/seal.

**Change the icon:** replace branding/icon.png and run tools/iconkit.

**Change what is bundled:** edit scripts/deps.json and both fetch scripts, update THIRD_PARTY_NOTICES.md, and build again.

## Commands

Run these in the root folder. You need Go 1.26 or newer, Node 20 or newer, and the Wails CLI.

| To | Run |
|---|---|
| Test one package | `go test ./internal/chat` |
| Test one thing | `go test ./internal/chat -run TestName` |
| Test everything in internal | `go test ./internal/...` |
| Test the bridge and the phone's routes | `go test .` |
| Check the interface's types | `cd frontend && npx tsc --noEmit` |
| Test the interface | `cd frontend && node --test tests/*.test.mjs` |
| Get the packages, once | `cd frontend && npm install` |
| Get the Wails CLI, once | `go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.1` |

Some tests in internal/coding start confined programs and link folders. In a sandbox of your own they can fail although nothing is wrong. Say that they did, and leave them as they are.

To run the app with live reload, set WAILS_DEV_ALLOWED_HOSTS=wails.localhost and run `wails dev`. It needs the engine and the search service in build/deps, which scripts/fetch-deps.ps1 gets on Windows and scripts/build-mac.sh on a Mac.

To build installers, run scripts/build-windows.ps1 on Windows (add -NoInstaller for just the exe), scripts/build-mac.sh arm64 or x64 on a Mac, and scripts/build-android.ps1 for the phone. The macOS installers also build in GitHub Actions through .github/workflows/macos.yml. The versions of every bundled engine are pinned in scripts/deps.json.

The end-to-end tests talk to a real model, and are skipped unless you pass the e2e tag. Point OPENCLOSE_DATA_DIR at a folder that contains models/<model-id>/*.gguf and OPENCLOSE_RESOURCES_DIR at build/deps/<os>-<arch>, then run `go test -tags e2e -run E2E -v -timeout 30m ./internal/chat/`.

## Before you finish

| Check | How |
|---|---|
| The Go tests pass | `go test ./internal/...` and `go test .` |
| It builds for all three systems, if you changed Go code | `go vet ./internal/...` with GOOS set to windows, linux and darwin, one after the other |
| The types are right, if you changed the interface | `npx tsc --noEmit` in frontend |
| The interface's tests pass | `node --test tests/*.test.mjs` in frontend |
| It looks right | Run the app, and look at it in both looks and in a small window |
| Nothing else changed | `git diff --stat` lists only files you meant to change |
| The documents are true | README.md if people would notice the change, EULA.txt if something uses the internet or the user's data in a new way, this file if a rule or a place changed |

README.md is a manual for users, not for developers: short sentences, tables, pictures and folded sections, with no bullet lists and no long paragraphs.

# Part 2: reference

## Internet use

OpenClose works without the internet unless one of these needs it.

| What | When | Can be switched off |
|---|---|---|
| Models, and Strata where it helps, which then gets its engine and its own files for a model by itself | The user downloads one | It only happens when asked |
| Models that run elsewhere: a server of the user's, or an online service | The user turned that on, added one and chose its model | Yes, and it starts off |
| Web search in chats and in agent mode | The user has it on | Yes |
| The AI's own web searches in coding mode | It looks something up | Yes |
| Code libraries that pages load while the AI tests them | It tries a web project | Yes |
| Packages and tools its commands download, from package sites only | It runs a command | Yes |
| The Android tools, from Adoptium, Gradle and Google | The user asks for them | Yes, and they start off |
| Apps on the emulated phone, which use the internet freely | The AI tries an app | Yes, with Android app testing |
| Email through the user's own Gmail | The user connected it | Yes |
| A look at GitHub for a newer version of OpenClose, about once a day on the computer and on the phone | The app is open | Yes, on each of them |
| What a project's page loads, over the phone's own connection | The user opens that page on the phone | Yes, at the computer |
| The newer version itself, from GitHub | The user presses Update | It only happens when asked |
| A website's icon, from the website itself and never from an icon service | A paired phone shows the sources of a reply | No |
| The paired phone, over Tailscale | The user paired one | Yes |

The browser in coding mode's side panel opens pages from this computer only, and the terminal beside it runs whatever the user types. Ask the maintainer before adding a new kind of network use. When one is added, tell the user in the interface and describe it in EULA.txt.

## Tuning

Tuning is automatic and lives in internal/llama. If you are tempted to add a setting, ask whether the app can decide it instead. The Advanced model settings show what it decided, and everything there starts on Auto. When the user fixes one, Tune works out the rest around it. Its rules come from measurements written down beside them, so measure before changing one. Auto aims for a conversation of 128K tokens, which is what coding needs, and shortens it only when replies would get slow or memory would run out.

## The look

The look is dark with black and white accents, or light with the same accents turned around, and no gradients for decoration. Reuse the classes in frontend/src/styles/app.css before inventing new ones.

What scrolls is the exception: it fades out at any edge it goes on past, on the computer and on the phone, and shared.css does that for a list of classes, so add a new scrolling area to the list. The code editor, terminals, spreadsheets and PDF pages keep plain edges.

Dark is the default on the computer and on the phone, whatever the system is set to, and the user switches each one separately. Every colour in app.css, code.css, mobile.css, drive.css and ide.css is a variable with a value for each look, so use those and never a fixed grey, and look at what you changed in both.

Colour is kept for a few set places.

| Colour | Where, and nowhere else |
|---|---|
| Blue | Thinking: the button in the message box, and the light beside a chat that is writing a reply. On the phone also the New chat button |
| Purple | The three dots that orbit while the AI thinks |
| Green, amber, red | Status lights: ready, loading, error |
| Green to red | The context bar in coding mode, as the context fills |
| Green and red | Lines added and removed in coding mode |
| Red | Apart from those, only what destroys something |

Code is coloured by language with a palette that leaves out red, green and purple. The code editor, on the computer and on the phone, is the exception: it colours code the way VS Code's dark and light themes do, shows markdown files the way GitHub does (with GitHub's link and alert colours), and its file icons for the most common languages wear those languages' own colours, because that is what people who write code expect to see.

The OpenClose text art on the start screens moves like a tree in an autumn wind, in greys and white only (frontend/src/lib/artwind.ts).

## The user's files

User data is sacred. Never read, move or delete anything outside the app's data folder. Files added to chats and the Library are copied in, and the app works on the copies, never the originals. There are four exceptions, each reached through one package only.

| Exception | Package | What it may do |
|---|---|---|
| Coding mode | internal/coding | Work in the project folders the user picked |
| Agent mode | internal/agent | Find and read files, never change them |
| The user's own apps | internal/apps | Work an app the user allowed, in that chat |
| Drive | internal/drive | Let the phone keep files in one folder the user picked |

### Coding mode: the project folders

In coding mode the AI works directly in project folders the user picked with the folder picker. Those folders are reached only through internal/coding, which keeps the AI inside them, hides version history, secrets, dependency folders and links, and refuses drives, the home folder and the app's own folders. Every change the AI makes is written to the undo history before it happens, and the change is refused if that fails, so the user can always undo it. Undo never overwrites a file the user changed since.

The AI may not replace a whole file that changed since it read it, because another chat or the user may have written that: live.go keeps what it saw of each file, and write_file refuses. Two chats can work in one project, so keep it that way.

The user edits files by hand in the code editor, on the computer (SaveFile in internal/coding/editor.go) and on the phone (SaveFromPhone beside it). Both check the file's version, and never write over one that changed meanwhile unless the user says so. What the phone saves is in the undo history as well, as an entry of its own, because a slip is easy on a small screen. The phone's editor can add files but not delete or rename them.

Removing a project or deleting the user's data forgets the link and its undo history but leaves the folder and its files alone.

### Coding mode: commands, apps and the browser

Commands, apps and the browser the AI starts work on a temporary copy, never in the folder itself. Each chat has one copy of each project it ran something in (internal/coding/copies.go). It is brought up to date before each command, and the next reply goes on in it, also after the user pressed Stop. Copies that nothing runs in are kept for the three chats used last, and every copy is deleted with its chat or project, or when the app closes.

The file tools work on the project itself but look in the copy too (internal/coding/view.go), and mark what only the copy has. Without that, a model that had just built a file was told there is no such file, and made it again. Files are only changed in the project, so one that only the copy has must be saved with save_to_project first.

When a project has a .git folder, its copy gets a small one of its own (internal/coding/gitcopy.go), so that git status, diff, log and blame work there. It borrows the history from the project's, which the sandbox lets it read but not change, so what the AI commits or resets stays in the copy and goes with it, and the command's result says so. The file tools still hide .git. Only a .git folder in the project itself counts: a .git file, a link or a folder further up could lead to a repository the user never picked. The user's git settings aren't copied, because an address in them can hold a password: gitKept lists the few that are. The AI can read old versions of files there, secrets that were once committed included, and Docs in Settings and EULA.txt say so.

A web app the AI started goes on between replies as well (internal/coding/keep.go): it stays up in its copy, which keeps taking over changes to the project, so the address the AI gave the user opens, until the user stops it in the side panel, removes the project, deletes the chat or closes the app. It stays confined and can't download anything between replies. Files from it reach the project only through save_to_project, which writes them to the undo history first, like any other change; it saves up to 256 MB at a time, and past 2 GB of history the oldest replies holding big files are forgotten.

Commands, apps and the browser are confined so they can't change anything else: at low integrity inside a job object on Windows, under a sandbox profile on macOS and in bubblewrap on Linux. On Windows the copies live in a hidden .openclose folder in the home folder, because programs at low integrity may be refused AppData. Dependency folders are linked into the copy read-only.

Commands' web requests go to a gatekeeper in internal/coding/gate.go that lets them reach only the package sites listed there, and what they download is kept in a cache folder next to the copies; when the user switches downloads off, package managers are set to work offline and web requests go to a proxy that leads nowhere. The browser can only open pages on this computer, though those pages may load code libraries from cdnjs, jsDelivr and unpkg unless the user switches that off. Files the AI chooses in a page's file picker are copied into the browser's own temporary folder, and what pages download is saved there too, so neither touches the project.

On Windows, apps the AI starts run on a hidden desktop of their own, so their windows never appear on the user's screen. The window tools picture those windows and post clicks and keys to them, pausing the app's thread for a moment so each click arrives whole.

When the user turns on Audio plugin testing, which is off by default, test_plugin runs REAPER the same way, from a slim copy of its program in the runs folder with a fresh profile each time: dummy audio, no update check, and no plugins but the one under test, because the profile tells REAPER it already tried every plugin in the shared VST3 folder. REAPER's evaluation reminder is never clicked, and the AI is never shown it.

When the user turns on Android app testing, which is off by default too, run_in_emulator tries the Android apps the AI builds on Google's emulator, confined like any other program, with no window and from a saved picture of an empty phone, so nothing done on it is kept. It closes with each reply, and send_screenshot can open the last app on it again from the kept copy, after the same question in Ask mode. The AI reaches it through an adb of the reply's own that is told to leave USB alone, and commands that would start or reach another adb are refused, so that a phone the user has plugged in isn't used. The apps on it have the internet and this computer's servers, unlike anything else the AI starts, and Settings and EULA.txt say so. Only the user can accept Google's license, on the text as Google has it that day: never accept it for them.

The terminal in the side panel is the user's own, so none of this applies to it: it runs in the real folder, unconfined, and nothing from it is in the undo history. The AI has no way to use it or read it, and the phone reaches it only through screen control, like anything else on the screen, or runs a command in a terminal of its own, as described under "The phone". A command in a coding reply has a Run button that types it there, only when the user clicks it and exactly as it is shown: scripts, commands still being written and anything with hidden characters get no button. Keep it that way. The AI terminal beside it shows the commands the AI runs in its copy and what they print, only to watch.

### Agent mode: finding files

In agent mode the AI can look for any file on this computer by its name, open it and attach it to an email. It only reads: nothing in internal/agent changes, moves or deletes a file, and files it opens are copied into the app first. It is reached only through internal/agent, which stays out of hidden folders, programs' own folders, keys and password stores, OpenClose's own data and Drive. Only an agent chat has these tools.

### The user's own apps

The AI can open, read, work and close the user's own apps in agent mode and in coding mode, on Windows, once the user turns that on in Settings. It is off by default, and neither the AI nor the phone can turn it on. It is reached only through internal/apps. The user is asked once for each app in each chat, in every permission mode, and until then the AI learns only the app's name. The answers are kept in memory, so closing the app takes them back. never.go lists what the AI never gets, whatever the user says: terminals and anything with one in it, File Explorer, scripts, password managers, Windows' security and settings, ways into other computers, and OpenClose itself. Don't take anything off that list without asking the maintainer, and add what is missing. The switch, the app a window belongs to and the user's answer are checked again right before every step, and typing stops when another window comes to the front. Password fields are never read or filled in, the address bar of a file dialog can't be typed in because Windows runs what is typed there, and closing an app never forces it. What an app shows counts as other people's words, as files and web pages do.

### Drive

Drive is the phone app's own place for files. The user picks one folder for it, under Storage in Settings on the computer or from the phone, and the paired phone can then open, add, change, move and delete what is in it. It is reached only through internal/drive, which goes through os.Root so that no path and no link leads out of the folder, and which refuses whole drives, the home folder and the app's own folders. Nothing is lost by a slip: deleting moves things to Drive's trash, where they stay until the user deletes them there, a save keeps the version it replaced, up to 30 for each file, and a file changed on the computer since the phone opened it is never overwritten. The trash, the versions and uploads that haven't finished live in a hidden .openclose folder inside the Drive folder, so nothing is copied to another disk. An edit to a Word file or a spreadsheet changes only the paragraphs or cells the user touched and leaves the rest of the file as it was, and what the phone can't show whole it doesn't let the user edit. The AI has no way into Drive. Choosing another folder, removing the phone or deleting the user's data leaves the folder and its files alone.

## Email, contacts and goals

An email can't be taken back, so the user sees each one whole, with its files and their folders, and presses Send themselves. The switch that lets the agent email people in the contacts without asking is off by default and warns before it goes on, and an address that isn't in the contacts always asks. What is sent is read before the user is asked, so a file can't change in between. Neither the AI nor the phone can connect Gmail, read its app password, or turn that switch on.

Gmail is used only to send, over smtp.gmail.com with an app password the user makes at Google, and never to read mail. The password is kept sealed, by Windows' data protection or in the macOS Keychain, never in settings, logs or anything the page or the phone is given. Never write a real one into a test: internal/mail's tests run against a server of their own.

Contacts are the agent's memory of people: a name, addresses and a few words about each. The user keeps them on the Contacts page. The agent may add someone by itself only when the details are in the user's own words in that chat. Otherwise the user is asked first, for the same reason as with memory below.

An agent chat stops after a reply like any other, unless the user leaves it on with a goal. Then it goes on by itself until the goal is reached, it has to wait, or only the user can help, and it stops for them after twelve replies in a row. A goal gives it no more freedom: whatever needs an OK still waits for one.

## Memory and skills

What the AI remembers from chats comes only from what the user wrote themselves, never from files, web pages or coding chats, because text from those could plant instructions that follow the user into every later chat. Coding memory is added to by the user alone.

Skills follow the same rule, because a skill is an instruction the AI follows in every later chat that calls for it. The AI may save or change one by itself only when everything in the chat is the user's own words. If the chat has a file, a web page or a long paste in it, and always in coding mode, what the AI writes is only a suggestion, and it isn't used until the user has read it and accepted it on the Skills page. A change the AI makes keeps the earlier versions, and a skill the user deleted or declined isn't written again unless they ask.

## Models that run elsewhere

A reply can be written by a model on a server of the user's own or at an online service. internal/remote does that, and only the model runs there: tools, files, commands and the undo history stay on this computer, and what the model needs of them goes along with the conversation.

- It is off by default. Only the user can turn it on, and add, change or remove a connection, and only on the computer. Neither the AI nor the phone has a way to it. The phone may choose among the models the user put in the menu, and is told their names and where they run, but no address and no key.
- A key goes one way. It is sealed with internal/seal for the address it was typed in for, so it can't be sent to another one, and the page never gets it back. Never write a real key into a test: the tests of internal/remote run against servers of their own.
- Plain http is allowed only to this computer, the home network and Tailscale. Everything else needs https. address.go decides.
- The interface always shows that a model runs elsewhere, with a cloud and the name of the place. Keep that sign wherever a model is named.
- Only what a service has seen already may go to it again unasked. So the look back over a chat for memories, and its title, use the model that wrote the chat, never another service.
- A reply keeps the model it started with, whatever the user chooses meanwhile. If the connection breaks, what was written so far is kept.
- Models refuse different settings, and new ones come out all the time. writer.go learns from a refusal and leaves that setting out. Don't add a list of models that need special treatment when a refusal can teach it.

chatapi.go speaks OpenAI's chat completions, which nearly every server and service understands, responses.go speaks OpenAI's newer form, and messages.go speaks Claude's. makers.go lists the services and what is known of their models. All of it is plain HTTP in Go, without the services' own libraries.

## Several replies at once

| Where the model runs | Replies at once |
|---|---|
| This computer | One. Others wait their turn |
| This computer, with Strata on an NVIDIA RTX card with 20 GB or more | Two (Chats in internal/strata) |
| A server or a service | Four for each connection (Most in internal/remote), or fewer if the server says so |

One reply after the other is what a computer without a strong graphics card does best, so don't raise the first number. Replies with models in different places don't wait for each other. Every reply in internal/chat has its own brain (brain.go), which says which model writes it, so never ask the engine directly from there: use the brain that was passed in.

## The phone

The paired phone can delete chats, after asking, but not the files in them that are in the Library. It can see this computer's screen only while the user has that switched on, which is checked before every picture. It is off by default, off again for the next phone, and shown in the title bar while it happens. Using the mouse and keyboard from the phone is a second switch, also off by default and off again for the next phone. It works only while the first is on and the phone is looking, both checked before every request, and hiding the screen turns it off. A drag lets go by itself when the phone goes quiet. Nothing the AI can reach may turn either switch on.

Running commands from the phone is a third switch, off by default and off again for the next phone, and only the user can turn it on, at the computer. phone_run.go does it. The phone never writes a command: it names one, and the computer runs it only if a saved reply of that coding chat shows it word for word in a block of commands. The phone asks the user before each one. It runs in a terminal of its own in the project folder, with the user's rights, and the phone can read what it prints and stop it, but type nothing. Switching it off, forgetting the phone, deleting the chat or removing the project ends what runs. Keep commands.ts and `suggested` in phone_run.go reading a reply alike.

The phone can open the web pages of projects, unless the user switches that off at the computer. Neither the AI nor the phone can change that switch. The phone runs a page itself: ProjectPage.java answers on the phone's localhost and passes each connection on through the private connection to phone_pages.go, which hands it to the app on this computer or serves a project's files read only (internal/coding/page.go). The phone can't name an address. It picks from the list phone_pages.go made, and nothing else is reached. The page has a web view of its own without any way into the app, and other apps on the phone are kept out by a cookie, so keep both.

phone.go lists everything the phone may ask for. It is a list of its own, apart from what the page may do: never let it import from a path, run a command other than through phone_run.go, or change whatever setting it names. Everything the phone sends is checked on the computer.

## Where things live

### The bridge

main.go and app.go are the bridge. Every exported method on App is callable from the interface. Wails generates the TypeScript bindings in frontend/wailsjs when you run wails dev or wails build. If you add or change a method and cannot run Wails, update frontend/wailsjs/go/main/App.js, App.d.ts and models.ts by hand to match, then call it through frontend/src/lib/api.ts. To do that, Wails starts the app for a moment with the bindings build tag, and internal/paths/bindings.go gives that copy an empty data folder so it never touches the user's.

### Models

internal/llama starts and talks to llama-server. turns.go decides which model runs next: replies and other work wait their turn, the model the user chose last wins, and a model is never swapped under a reply. A picture reader or MTP file the engine can't use is left out, and the model starts without it. tune.go picks settings from the hardware and the model's design, which gguf.go in internal/catalog reads from its file. EngineFor there picks the engine, and strata.go beside it starts Strata. If Strata fails, llama.cpp takes over with its own settings, and after two failures in a row Auto leaves Strata out for that model. internal/strata knows which models and graphics cards Strata helps with, installs one pinned release of it, checked by its checksum, and gives it a home in the data folder, so it never touches a Strata the user installed. Strata only accepts model files whose exact size it knows, so a new version of a model in the catalog may need its size added there. internal/catalog lists the downloadable models, recommends one for everyday chats and picks one for coding and research. Each file is pinned to a revision, so its size stays right. internal/hardware detects memory, graphics and disk.

writer.go in internal/llama is what a model that writes replies can do. The engine is one such writer, and internal/remote has the others. services.go in the root is the bridge to them, lib/pick.ts puts them and the installed models into one list, and components/Services.tsx is their part of Settings.

### Chats

internal/chat runs conversations: prompts, web search as a tool, citations, summarizing long chats and spreadsheet mode.

Replies in agent and coding mode use a low temperature (tempFor in internal/chat/service.go).

internal/chat/memory.go looks back over a chat once it has been quiet for two minutes and no reply is running, and internal/store/memory.go keeps both memories in the chats folder. internal/chat/skills.go tells the model which skills there are, gives it the one it asks for and writes new ones, internal/coding/skills.go has the tools for skills and for web search in coding mode, internal/store/skills.go keeps the skills in the chats folder, and skills.go is their bridge. Each chat keeps its thinking level, on the computer and on the phone: only SetEffort in internal/store changes it, so a reply that saves the chat can't put an old one back. A new chat starts with thinking off. Each chat keeps the notes and the date it started with, so its prompt stays the same and the engine can reuse its work. Web search stays among a coding chat's tools once it is there, and answers that it is off while the user has it switched off, for the same reason. internal/chat/ahead.go has the engine read a coding chat while the user is still typing, so that the first reply doesn't wait for that. It works only while the start of the prompt doesn't depend on the message, which ahead_test.go checks.

### Coding mode

internal/coding runs coding mode: the project folders, the AI's tools, the undo history, and the sandbox where commands, apps and a browser run. Its window files look at and work app windows, its reaper files run REAPER for plugin tests, and audio.go measures what a plugin does to sound.

internal/android installs the pinned Java, Gradle, emulator and phone or finds Android Studio's, and android.go in internal/coding gives commands an Android SDK of their own to add to. emulator.go there starts the phone and works it, and phonescreen.go turns its screen into numbered lines. The phone is saved with only its mobile connection, because its Wi-Fi is dead for seconds after a quick start. android.go in the root is the bridge to Settings.

The finding tools of internal/coding, in search.go, are written for small models, which guess at names and search for short words: they ignore case and punctuation, show the closest lines when nothing matches, and when a query is a whole word somewhere they show only those lines and list the longer words it hides in elsewhere (sidebar for ide), so results stay short and on point. When a model misreads what a tool gave it, change what the tool returns before adding rules to the prompt.

internal/terminal runs the shells in coding mode's side panel, with run.go for the Run button, whose commands frontend/src/lib/commands.ts finds in a reply. internal/store/ran.go keeps when the user ran each one, so the chat can show it. internal/coding/commands.go keeps what the AI ran in each chat, in memory only, for the AI terminal, and internal/coding/local.go and watch.go find the pages running on this computer and show the AI's browser there; panel.go is their bridge. Projects take turns at addresses like localhost:8000, so webcache_windows.go and webcache_darwin.go drop the pages the web view kept each time the panel opens or reloads one.

### Agent mode

internal/chat/agent.go is agent mode: its short prompt, its tools and the emails and contacts it asks about. goals.go beside it keeps an agent going on a goal. internal/apps works the user's own apps for agent mode and coding mode: apps.go holds the rules and the four tools, never.go the apps it never gets, ui_windows.go talks to UI Automation, which works most things without moving the mouse, and sys_windows.go knows the windows and the Start menu and uses the mouse and keyboard where nothing else works. Older apps answer nothing until a dialog they opened is closed, so their buttons are sent a click that isn't waited for. internal/chat/apps.go gives each chat its permissions. internal/agent finds files and describes the tools, internal/mail connects Gmail and sends, internal/store/contacts.go and goals.go keep the contacts and the goals, and agent.go is their bridge. Agent mode is made for small models, so it has few tools, forgiving arguments and a prompt of a few lines, and the measurements behind them are written beside agentRules.

### The phone

internal/seal locks small secrets with Windows' data protection or the macOS Keychain: the Gmail app password, the keys of servers and services, and the private key of the phone connection. internal/phone is the private connection to the Android app, phone.go lists what the phone may ask for, phone_model.go lets it choose the model and the context length, phone_queue.go keeps the messages sent while a reply is being written, and holds one for a minute at a time while the user edits it, so it isn't sent under their fingers, and internal/screen pictures the displays and, in its control files, clicks and types for phone_screen.go. The phone turns touches into those in frontend/src/mobile/control.ts and Screen.tsx. Picture.tsx shows a picture whole, with a zoom that stays when the fingers lift. lib/pictures.ts lists the pictures of a chat, so that buttons, the arrow keys and a swipe go from one to the next on the computer and on the phone. sources.ts shows the websites a reply names by their icons, in the text and under it. On the phone the page starts at the very top of the screen, so that chats run up behind the clock: MainActivity.java gives the page the height of the status bar as --top, and whatever must stay clear of it adds that.

The code editor on the phone is Ide.tsx, with ide.css, and tabs.ts for what it knows of each open file. It uses the computer's text area (components/CodeArea.tsx), file tree (lib/tree.ts), file icons and colours (styles/code.css), so a change to one of those changes both. Every project opened in it stays in the page while the chat is in front, so nothing typed is lost.

internal/drive is Drive, the phone's place for files: trash.go holds the trash and earlier versions, upload.go takes files in pieces so that one goes on where a lost connection stopped it, index.go answers searches, recent files and what takes up space, and word.go and document.go open and save documents. phone_drive.go lists what the phone may ask of it. The Android app is in android, and its interface in frontend/src/mobile, where Drive.tsx and the files it imports are Drive.

In the Android app, Drive.java moves files, keeps copies for use without a connection, draws PDF pages and straightens scans, and TransferService.java keeps transfers going while the app is closed. Replies are read aloud on the phone itself: Kokoro.java makes the voice, SpeechPlayer.java plays it, and RobotVoice.java gives the Robot style its chorus and reverb. scripts/build-android.ps1 builds one APK for 64-bit and 32-bit ARM and for x86-64. It needs Android 10, the first with TLS 1.3, which the computer insists on. Every release must be signed with the same key, or phones refuse the update. From Android 17 on, the app asks for the nearby devices permission before it connects, in MainActivity.java.

### Everything else

internal/sheets turns Excel files into a grid a small model can read and back again. internal/docs extracts text from PDFs, Word and PowerPoint files. internal/search runs the bundled SearXNG, and icon.go there finds the icon of a website, which phone.go keeps with the chat. internal/store saves chats, the library and settings as JSON. internal/schedule runs scheduled messages. internal/download fetches models with resume. internal/paths decides where data and bundled engines live on each operating system. internal/procutil starts helper processes quietly and makes sure they die with the app.

### Updates

internal/update asks GitHub for the newest release and checks a download, update.go in the root is its bridge, and components/Update.tsx shows it in the sidebar and in Settings. On the phone, Update.java does the same work and mobile/Update.tsx shows it, without the computer. lib/update.ts decides on both when the notice shows. A version is offered only once its file for this device is on GitHub with a checksum, so the names of the files in a release must stay as they are: OpenClose-Setup-1.3.1.exe, OpenClose-1.3.1-macOS-arm64.dmg, OpenClose-1.3.1-macOS-x64.dmg and OpenClose-Android-1.3.1.apk. The address of a download is put together in the code, never taken from GitHub's answer, and a file whose checksum is wrong is deleted. Nothing is downloaded or installed until the user presses the button for it. Never make it install by itself, and never let the AI or the phone update the computer.

### Windows of their own

Chats, terminals and the browser can each have a window of their own. Wails gives a program one window, so each is a second copy of the app started with --window, which talks to the first over its input and output and never over the network. internal/popout carries those messages, popout.go is both ends of it, and the copy opens no data of its own: every call its page makes is passed on to the main window. A chat in its own window follows its replies through Watch in internal/phone/events.go, and a terminal is handed over with Attach in internal/terminal, which keeps the shell running and loses nothing it prints. Closing such a window gives back what was in it, and closing the main window closes them all. In the interface, OwnWindow.tsx is those windows, Workspace.tsx is the split view, lib/layout.ts works out where everything goes and lib/drag.ts is the dragging. lib/zoom.ts is the size of chat text, on the computer and on the phone. Panes are placed by position and never moved in the page, because moving one would reload the web page in it.

### The interface

The interface is in frontend/src. App.tsx holds state and routing, components/ holds the screens, and lib/ holds the typed wrapper around the Go methods. Calculators in replies are made by lib/calculator.ts, which reads a model's formulas with a small parser of its own: never run them as code. Diagrams in replies are drawn by lib/diagram.ts and the files in lib/diagrams, which read the part of Mermaid that models use most and the older one path per line format that old chats still hold. Text is measured and the shapes are made to fit it, never the other way round, the app picks the layout that suits the window (lib/diagrams/pack.ts packs groups closely and leads arrows around the boxes, and the one that shows largest wins), and a block it can't read shows as text. styles/diagram-light.css recolours them in light mode, and styles/shared.css holds what the computer and the phone have in common. theme.go gives each window its look before its page has loaded, so nothing flashes, and lib/theme.ts changes it afterwards; on the phone, MainActivity.java does the same. styles/code.css is the code editor on both.

There are three modes, chat, coding and agent, and lib/mode.ts says which one a chat, a folder or a new conversation is in. AgentMark.tsx is agent mode's sign, and the eye on its start screens, which hovers, blinks, looks around and fires beams when it is touched.

## Conventions

Keep code simple and commented where the reason is not obvious. Prefer the standard library. Every new Go package that touches the disk takes its location from internal/paths, so tests can redirect it with OPENCLOSE_DATA_DIR.

Everything must work on Windows, macOS and Linux paths even though installers exist only for the first two. Use filepath, never hard-coded separators, and keep platform code in files with build tags.

Add tests next to what you change. Tests that need a real model or the network must be behind the e2e tag.

Several files use Windows line endings. Keep each file's existing endings so diffs stay small. Shell scripts and plists must stay LF, and .gitattributes enforces that.

Do not commit model files, build output, bundled engines, logs, secrets or signing certificates. The .gitignore already covers build/bin, build/deps, build/.cache, build/redist, dist and frontend/dist.
