# OpenClose

![The OpenClose home screen](docs/screenshots/home.png)

OpenClose is a free, eco friendly and user friendly AI solution. It runs on your own computer, so there are no accounts or subscriptions, and no data center sits behind every question you ask.

## Installing

On Windows, run the installer from the Releases page and follow the steps. It installs for your user only, so it never asks for administrator access.

On a Mac, open the disk image that matches your Mac (Apple Silicon or Intel) and drag OpenClose into Applications. If macOS says it can't verify the app, open System Settings, go to Privacy & Security, and click Open Anyway next to OpenClose. You only have to do this once.

## Your first chat

The first time you open OpenClose it looks at your computer and recommends an AI model. Pick one and press Download. Models are several gigabytes, so give it a few minutes, and know that you only do it once. Bigger models think better but answer more slowly and need more memory. If replies feel slow, pick a smaller one on the AI models page.

If you already have a model file, choose it under Your own model files on the AI models page. It is used where it is, and nothing is copied. If yours is a version of a model OpenClose offers, OpenClose can download the small helper files that model uses. Press Let it see pictures for the picture reader, which lets it read photos, or MTP file for its multi-token prediction file, which lets it write several words at a time, so replies come faster.

## Using your Android phone

Install the OpenClose companion APK. Connect the phone and computer to the same Tailscale account. In desktop **Settings → Android phone**, choose **Pair phone**. Open the gear on your phone and enter the computer address and private code within ten minutes. Keep OpenClose running and the PC awake. To revoke access, choose **Turn off and forget** on the computer.

Choose **Chat** or **Code** at the bottom. Open the sidebar for chats, projects and change history. Tap the title to pick a model or change how the AI handles project edits. Use the paperclip to attach files before speaking. Hold the microphone, speak in English and release to send automatically. Slide up before releasing to cancel. The keyboard button opens a typed draft. Whisper runs on the phone and discards the audio.

## What you can do

Click the microphone beside Send to dictate a prompt in chat or coding mode. Click **Listening** to finish, or press Escape to discard it. Recording stops after two minutes. The text goes into your draft for review. OpenClose transcribes on your computer and does not save the recording.

Ask questions, draft emails, summarize long documents and talk about photos. Use the plus button, or drop files onto the window, to attach photos, PDFs, Word and PowerPoint files, text files and spreadsheets. Press Ctrl+F (Cmd+F on a Mac) to find words in the open chat.

![A chat with web search and its sources](docs/screenshots/chat.png)

To keep a chat at the top of the sidebar, hover over it and click the pin, or choose Pin to top from the … menu. Pinned chats stay in their own group until you unpin them.

Turn on Web search to look things up or ask to see a photo. Your search terms go to public search engines. Picture sites see the download. OpenClose keeps a copy in your Library. You can also ask for a colored flowchart or bar chart with Web search off.

Spreadsheet mode creates and edits Excel files. It always works on a copy, so your original is never changed. Everything you add or OpenClose makes is kept in the Library, and Scheduled lets you send a message at a set time, once or on repeat.

## Coding

Choose the code icon above the sidebar, then Add folder to pick a project folder. The AI works in that folder directly, so to start something new, add an empty folder and ask it to build the project there. It never sees version history, common secret files, dependency folders or links.

![Coding mode with the changes the AI made to a file](docs/screenshots/coding.png)

Choose Read only for advice, Ask before changes to review each edit, or YOLO to let the AI work on its own. Each reply lists the files it created, edited, moved or removed, with how many lines were added and removed. Click a file, or Show changes, to see exactly which lines changed. Undo under a reply takes its changes back, and the undo history beside the folder list lets you undo or redo any reply's changes later. A file you changed yourself since is always left as it is. Forgetting a folder takes it off the list without touching its files. In a coding chat, click **IDE** beside the chat's title to open the folder's files in a code editor window, where you can read and change them yourself. Press Ctrl+S, or Command+S on a Mac, to save. If the AI changed a file since you opened it, the editor asks before replacing its changes.

![The code editor window](docs/screenshots/editor.png)

The AI finds its way around a project by searching, outlining long files and reading only the lines it needs, and it keeps its own task list on longer jobs. It checks the files it changes for mistakes as it goes, for Go, JavaScript, TypeScript, CSS, HTML, JSON, Python, XML and TOML files.

The AI can also test its work. It runs the project's tests or build and reads what they print, and it can start a web project and open its pages in a browser, where it reads the page, sees any errors, clicks and types, chooses files to upload, and checks what the page downloads. It can use files from your project or sample files OpenClose provides, such as a short PDF. Models that can see pictures also get a screenshot. Ask it to show you the result and it sends screenshots of the pages into the chat; click one to see it full size. On Windows it can also start the desktop apps it builds, see their windows, click, type and drag in them and send you screenshots; those windows open out of sight, so they never cover yours. All of this happens in a temporary copy of the project, kept for the whole reply, so it can't change your files or install anything on your computer, and it stops when the reply ends. When you want something it made there, such as a built program or an updated lockfile, the AI can save it into your project, and you can undo that like any other change. It can save up to 256 MB at a time, and if saved files fill much of the undo history, the oldest replies holding big ones are forgotten. Commands can download the packages and tools a project needs from official package sites, such as npm, Python and Go packages, JUCE, CMake, pluginval and installer makers, and pages can load code libraries from cdnjs, jsDelivr and unpkg. Nothing else on the internet can be reached, and you can turn either off in Settings. With Ask before changes, the AI asks before each run. To run commands in a local Docker image instead, enter it in Settings.

If you make audio plugins, the effects and instruments music programs use, and have REAPER installed, turn on Audio plugin testing in Settings. The AI can then load the plugins it builds in REAPER, play test sounds through them, or notes for an instrument, and get a report on what comes out: how loud it is, whether it is distorted or delayed, and whether bypass, saved settings and the plugin's window work. It can also look at that window, turn its knobs and run its own checks in REAPER. REAPER runs out of sight from a private copy that starts fresh each time, so your own REAPER, its settings and your other plugins are left alone. This works on Windows for now, and the switch is off by default so the AI isn't given tools it won't use. REAPER is made by Cockos, not by us, and its own license terms apply.

Choose **Load with settings** under AI models to adjust context length and KV cache. The **Thinking** menu beside the model works with supported models. At 75% context use, coding mode condenses earlier work before the next step. Add preferences in **Settings → Personal memory**.

![Advanced model settings](docs/screenshots/model-settings.png)

## Your data

Everything OpenClose saves lives in one folder. On Windows that is AppData\Local\OpenClose in your user folder, and on a Mac it is Library/Application Support/OpenClose. Settings has a button that opens it.

To erase your chats, memories, files, scheduled messages, logs and the undo history of your projects, choose Delete my data in the left sidebar. It cannot be undone. Your project folders and their files stay as they are, and so do the models you downloaded. When you uninstall on Windows you are asked whether to remove the folder too. On a Mac, drag the app to the Trash and delete the folder yourself.

## For developers

If you want to change OpenClose, or point a coding agent at it, start with AGENTS.md.

## About and license

OpenClose is made and maintained by Jonathan Jasperse. It is free and open source under the MIT License. Questions, ideas and problems are welcome on its Issues page at github.com/jonathanjasperse/OpenClose/issues. See LICENSE, EULA.txt and THIRD_PARTY_NOTICES.md.
