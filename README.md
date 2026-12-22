# OpenClose

![The OpenClose home screen](docs/screenshots/home.png)

OpenClose is a free, eco friendly and user friendly AI solution. It runs on your own computer, so there are no accounts or subscriptions, and no data center sits behind every question you ask.

## Installing

On Windows, run the installer from the Releases page and follow the steps. It installs for your user only, so it never asks for administrator access.

On a Mac, open the disk image that matches your Mac (Apple Silicon or Intel) and drag OpenClose into Applications. If macOS says it can't verify the app, open System Settings, go to Privacy & Security, and click Open Anyway next to OpenClose. You only have to do this once.

## Your first chat

The first time you open OpenClose it looks at your computer and recommends an AI model. Pick one and press Download. Models are several gigabytes, so give it a few minutes, and know that you only do it once. Bigger models think better but answer more slowly and need more memory. If replies feel slow, pick a smaller one on the AI models page.

Each model on that page shows its download size and how fast it should run on your computer. A brain means it can think step by step, an eye means it can see pictures, and a yellow triangle is a warning you can read by pointing at it.

![The AI models page](docs/screenshots/models.PNG)

If you already have a model file, choose it under Your own model files on the AI models page. It is used where it is, and nothing is copied. If yours is a version of a model OpenClose offers, OpenClose can download the small helper files that model uses. Press Let it see pictures for the picture reader, which lets it read photos, or MTP file for its multi-token prediction file, which lets it write several words at a time, so replies come faster.

Once your model is ready, type a question on the home screen. You can also start from one of its three cards, to make a spreadsheet, research a topic or write code.

## Using your Android phone

Install the OpenClose companion APK. Connect the phone and computer to the same Tailscale account. In desktop **Settings → Android phone**, choose **Pair phone**. Open the gear on your phone and enter the computer address and private code within ten minutes. Keep OpenClose running and the PC awake. To revoke access, choose **Turn off and forget** on the computer.

Choose **Chat** or **Code** at the bottom. Open the sidebar for chats, projects and change history. Use the controls above the microphone to change the model, Thinking or coding permissions for the next message. Code starts in **Full auto**, which allows edits and commands without asking. Select **Ask** for approval prompts or **Read only** to prevent changes. Use the paperclip to attach files before speaking. Hold the microphone, speak in English and release to send automatically. Slide up before releasing to cancel. The keyboard button opens a typed draft. Whisper runs on the phone and discards the audio.

While a reply is streaming, type or hold the microphone to queue up to 16 follow-ups per chat. Tap the queued count to review or remove messages. Your computer sends them in order even if the phone locks. A stopped or failed reply pauses the queue until you resume it. Closing desktop OpenClose or revoking the pairing clears unsent messages.

To see your computer's whole screen on the phone, turn on **Show this screen on your phone** in desktop **Settings → Android phone**, then choose **Screen** at the bottom of the app. Pinch or double tap to zoom, drag to move around, and tap **Full screen** to turn the phone on its side. If you have more than one display, pick one with the numbers. A note at the top of the OpenClose window shows while the phone is looking.

To use the computer from the phone, also turn on **Control this computer from your phone**, which appears below that switch. Tap to click, double tap to double click, and hold for a right click. Hold and then move to drag, and swipe to scroll. Two fingers zoom and move the picture. The keyboard button lets you type, with a row of extra keys such as Esc, Ctrl and the arrows: tap **Ctrl** and then **C** to copy. The arrow button switches between controlling and only looking. Anyone holding your unlocked phone can use your computer this way, so keep a screen lock on it. Windows doesn't let OpenClose click or type on the lock screen, in security prompts or in programs running as administrator.

Both switches are off until you turn them on, and turn off again when you forget the phone. It works with Windows computers for now, and shows nothing while the computer is locked.

## What you can do

Click the microphone beside Send to dictate a prompt in chat or coding mode. Click **Listening** to finish, or press Escape to discard it. Recording stops after two minutes. The text goes into your draft for review. OpenClose transcribes on your computer and does not save the recording.

Ask questions, draft emails, summarize long documents and talk about photos. Use the plus button, or drop files onto the window, to attach photos, PDFs, Word and PowerPoint files, text files and spreadsheets. Press Ctrl+F (Cmd+F on a Mac) to find words in the open chat.

To keep a chat at the top of the sidebar, hover over it and click the pin, or choose Pin to top from the … menu. Pinned chats stay in their own group until you unpin them.

Turn on Web search to look things up or ask to see a photo. Your search terms go to public search engines. Picture sites see the download. OpenClose keeps a copy in your Library. You can also ask for a colored flowchart or bar chart with Web search off. In the chat below, OpenClose explained how Windows manages memory with a flowchart and a summary table.

![A chat with a flowchart and a table](docs/screenshots/chat.png)

OpenClose remembers useful things between chats. A couple of minutes after a chat goes quiet, the AI looks back over what you wrote and saves the few things worth knowing next time, such as your work, your projects and how you like answers. New chats use what it saved. Everything it saved is listed under **Settings → Memory**, where you can add your own, change or forget any of it, or turn off **Remember things from chats**. It never reads files, web pages or coding chats for this, and it all stays on your computer.

Spreadsheet mode creates and edits Excel files. It always works on a copy, so your original is never changed. Ask for something like a monthly budget and the finished spreadsheet shows up in the chat, where you can open it or save a copy. With Web search on it can look up the numbers too. Here it tracked the cost of upgrading a PC.

![A PC upgrade cost tracker made in spreadsheet mode](docs/screenshots/spreadsheet.PNG)

Everything you add or OpenClose makes is kept in the Library, and Scheduled lets you send a message at a set time, once or on repeat.

## Coding

Choose the code icon above the sidebar, then Add folder to pick a project folder. The AI works in that folder directly, so to start something new, add an empty folder and ask it to build the project there. It never sees version history, common secret files, dependency folders or links.

Choose Read only for advice, Ask before changes to review each edit, or YOLO to let the AI work on its own. Each reply lists the files it created, edited, moved or removed, with how many lines were added and removed. Click a file, or Show changes, to see exactly which lines changed. Undo under a reply takes its changes back, and the undo history beside the folder list lets you undo or redo any reply's changes later. A file you changed yourself since is always left as it is. Forgetting a folder takes it off the list without touching its files. In a coding chat, click **IDE** beside the chat's title to open the folder's files in a code editor window, where you can read and change them yourself. Press Ctrl+S, or Command+S on a Mac, to save. If the AI changed a file since you opened it, the editor asks before replacing its changes. Here it is with the code of an audio plugin.

![The code editor window](docs/screenshots/editor.png)

The AI finds its way around a project by searching, outlining long files and reading only the lines it needs, and it keeps its own task list on longer jobs. Click View tasks at the top to see what is done and what is left. It checks the files it changes for mistakes as it goes, for Go, JavaScript, TypeScript, CSS, HTML, JSON, Python, XML and TOML files.

![The AI's task list and the file it edited](docs/screenshots/coding3.PNG)

The AI can also test its work. It runs the project's tests or build and reads what they print, and it can start a web project and open its pages in a browser, where it reads the page, sees any errors, clicks and types, chooses files to upload, and checks what the page downloads. It can use files from your project or sample files OpenClose provides, such as a short PDF. Models that can see pictures also get a screenshot. Ask it to show you the result and it sends screenshots of the pages into the chat; click one to see it full size. If something looks off, press Mark up to draw on the screenshot and send it back with a note. Below, the AI added a button to a website and sent a picture of the page.

![A screenshot of a website the AI worked on](docs/screenshots/webdev.PNG)

On Windows it can also start the desktop apps it builds, see their windows, click, type and drag in them and send you screenshots; those windows open out of sight, so they never cover yours. All of this happens in a temporary copy of the project, kept for the whole reply, so it can't change your files or install anything on your computer, and it stops when the reply ends. When you want something it made there, such as a built program or an updated lockfile, the AI can save it into your project, and you can undo that like any other change. It can save up to 256 MB at a time, and if saved files fill much of the undo history, the oldest replies holding big ones are forgotten. Commands can download the packages and tools a project needs from official package sites, such as npm, Python and Go packages, JUCE, CMake, pluginval and installer makers, and pages can load code libraries from cdnjs, jsDelivr and unpkg. Nothing else on the internet can be reached, and you can turn either off in Settings. With Ask before changes, the AI asks before each run. To run commands in a local Docker image instead, enter it in Settings.

The panel button at the top right of coding mode opens a panel beside the chat with a browser and terminals. The browser shows web pages running on this computer, such as a site you are building. It lists the ones it finds, or you can type an address like localhost:3000. While the AI is testing a page, you can watch its browser there too. **AI terminal** shows the commands the AI runs and what they print, as it happens. While one runs, **Watch** in the chat takes you there. You can't type there, and the commands still run in the AI's own copy of your project.

Your own terminals open in your project's folder. When the AI gives you a command, you don't have to copy it anywhere. Click the **Run** button beside it, and the panel opens and runs it in your terminal, so you can see what it does. Commands you already ran in a chat show when you ran them. Below, the AI built a 3D space game and gave the command to start it. After one click on Run, the game is playing in the browser beside the chat.

![A space game playing in the browser beside the command that started it](docs/screenshots/browser.png)

Unlike the AI's commands, what you type or run in your own terminals is for real, in the folder itself and with your own access, so changes made there are not in the undo history. In the picture below, the AI is building a mock operating system while Git is set up in the terminal next to it.

![The AI writing a file beside an open terminal](docs/screenshots/coding2.PNG)

If you make audio plugins, the effects and instruments music programs use, and have REAPER installed, turn on Audio plugin testing in Settings. The AI can then load the plugins it builds in REAPER, play test sounds through them, or notes for an instrument, and get a report on what comes out: how loud it is, whether it is distorted or delayed, and whether bypass, saved settings and the plugin's window work. It can also look at that window, turn its knobs and run its own checks in REAPER. REAPER runs out of sight from a private copy that starts fresh each time, so your own REAPER, its settings and your other plugins are left alone. This works on Windows for now, and the switch is off by default so the AI isn't given tools it won't use. REAPER is made by Cockos, not by us, and its own license terms apply.

OpenClose works out the best settings for each model from your computer when it loads it, such as how long a chat can get, how many processor threads to use and whether your graphics card helps. To see what it chose, or to set some yourself, open the menu beside the model and choose **Advanced model settings**, or choose **Load with settings** under AI models. Whatever you leave on Auto adjusts to what you set. This is what it picked for Qwen 4 35B on a computer with 64 GB of memory.

![Advanced model settings](docs/screenshots/model-settings.png)

**Thinking** starts off in Chat and Code on both desktop and Android. Use the menu beside the model to turn it on for supported models. At 75% context use, coding mode condenses earlier work before the next step. Coding mode has its own memory, separate from chats, that only you add to. Write the things you want it to follow in every project under **Settings → Memory → Coding memory**.

## Your data

Everything OpenClose saves lives in one folder. On Windows that is AppData\Local\OpenClose in your user folder, and on a Mac it is Library/Application Support/OpenClose. Settings has a button that opens it.

To erase your chats, memories, files, scheduled messages, logs and the undo history of your projects, choose Delete my data in the left sidebar. It cannot be undone. Your project folders and their files stay as they are, and so do the models you downloaded. When you uninstall on Windows you are asked whether to remove the folder too. On a Mac, drag the app to the Trash and delete the folder yourself.

## For developers

If you want to change OpenClose, or point a coding agent at it, start with AGENTS.md.

## About and license

OpenClose is made and maintained by Jonathan Jasperse. It is free and open source under the MIT License. Questions, ideas and problems are welcome on its Issues page at github.com/jonathanjasperse/OpenClose/issues. See LICENSE, EULA.txt and THIRD_PARTY_NOTICES.md.
