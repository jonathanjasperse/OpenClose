# OpenClose

![The OpenClose home screen](docs/screenshots/home.png)

OpenClose is a free, eco friendly and user friendly AI solution. It runs on your own computer, so there are no accounts or subscriptions, and no data center sits behind every question you ask.

## Installing

On Windows, run the installer from the Releases page and follow the steps. It installs for your user only, so it never asks for administrator access.

On a Mac, open the disk image that matches your Mac (Apple Silicon or Intel) and drag OpenClose into Applications. If macOS says it can't verify the app, open System Settings, go to Privacy & Security, and click Open Anyway next to OpenClose. You only have to do this once.

## Your first chat

The first time you open OpenClose it looks at your computer and recommends an AI model. Pick one and press Download. Models are several gigabytes, so give it a few minutes, and know that you only do it once. Bigger models think better but answer more slowly and need more memory. If replies feel slow, pick a smaller one on the AI models page.

For coding and research OpenClose recommends Qwen 4 35B A3B if your computer can run it, and marks it on the page. OpenClose sets every model up for your computer by itself, for quick replies and for conversations long enough to work on a real project.

If you have an NVIDIA RTX or recent AMD Radeon graphics card with 8 GB or more and Windows, some models can run with Strata, a second engine that is often faster there. It is downloaded along with those models, and for a model you already have there is a button on its card. If Strata can't start a model, OpenClose uses its usual engine, llama.cpp. You can choose between them under Load with settings.

Each model on that page shows its download size and how fast it should run on your computer. A brain means it can think step by step, an eye means it can see pictures, and a yellow triangle is a warning you can read by pointing at it.

![The AI models page](docs/screenshots/models.PNG)

If you already have a model file, choose it under Your own model files on the AI models page. It is used where it is, and nothing is copied. If yours is a version of a model OpenClose offers, OpenClose can download the small helper files that model uses. Press Let it see pictures for the picture reader, which lets it read photos, or MTP file for its multi-token prediction file, which lets it write several words at a time, so replies come faster.

Once your model is ready, type a question on the home screen. You can also start from one of its three cards, to make a spreadsheet, research a topic or write code.

## Using your Android phone

Install the OpenClose companion APK. Connect the phone and computer to the same Tailscale account. In desktop **Settings → Android phone**, choose **Pair phone**. Open the gear on your phone and enter the computer address and private code within ten minutes. Keep OpenClose running and the PC awake. To revoke access, choose **Turn off and forget** on the computer.

Choose **Chat**, **Code**, **Agent**, **Screen** or **Drive** at the bottom. In the first three, open the sidebar for your chats, and in Code also for projects and change history. To delete chats, hold one, tick any others and press **Delete** at the top. Pinch in a chat to make its text bigger or smaller, and tap a picture to see it whole, where you can pinch to zoom in and drag to move around. Tap **Sources** under a reply to see the websites it used, and tap one to open it. Use the controls above the microphone to change the model, Thinking or coding permissions. Choosing a model loads it on your computer. Tap the title at the top to set the context length, which is how much the AI can keep in mind at once, and see how much memory it takes. Code starts in **Full auto**, which allows edits and commands without asking. Select **Ask** for approval prompts or **Read only** to prevent changes. Use the paperclip to attach files before speaking. Hold the microphone, speak in English and release to send automatically. Slide up before releasing to cancel. The keyboard button opens a typed draft. Whisper runs on the phone and discards the audio.

While a reply is streaming, type or hold the microphone to queue up to 16 follow-ups per chat. Tap the queued count to review or remove messages. Your computer sends them in order even if the phone locks. A stopped or failed reply pauses the queue until you resume it. Closing desktop OpenClose or revoking the pairing clears unsent messages.

To see your computer's whole screen on the phone, turn on **Show this screen on your phone** in desktop **Settings → Android phone**, then choose **Screen** at the bottom of the app. Pinch or double tap to zoom, drag to move around, and tap **Full screen** to turn the phone on its side. If you have more than one display, pick one with the numbers. A note at the top of the OpenClose window shows while the phone is looking.

To use the computer from the phone, also turn on **Control this computer from your phone**, which appears below that switch. Tap to click, double tap to double click, and hold for a right click. Hold and then move to drag, and swipe to scroll. Two fingers zoom and move the picture. The keyboard button lets you type, with a row of extra keys such as Esc, Ctrl and the arrows: tap **Ctrl** and then **C** to copy. The arrow button switches between controlling and only looking. Anyone holding your unlocked phone can use your computer this way, so keep a screen lock on it. Windows doesn't let OpenClose click or type on the lock screen, in security prompts or in programs running as administrator.

Both switches are off until you turn them on, and turn off again when you forget the phone. It works with Windows computers for now, and shows nothing while the computer is locked.

**Drive** is your own cloud storage. It keeps files in a folder on your computer, and your phone can reach them from anywhere. Choose the folder next to **Storage** in desktop **Settings → Android phone**, or on the phone the first time you open Drive. Tap **New** to upload files, take a photo, scan paper into a PDF, or start a folder, document, spreadsheet or note. You can also send files to it from other apps with Android's Share button. If the connection drops, an upload goes on where it stopped.

Tap a file to open it. Drive shows pictures, videos, PDFs, sound, Word documents, spreadsheets, notes and code, and tapping the pencil lets you edit documents, spreadsheets and text. Hold a file to select several, or use its … menu to share, rename, move, copy or star it, or to keep it on the phone so it opens without a connection. Deleted files wait in the trash until you empty it, and **Details and earlier versions** brings back an older version of a file you edited. Open the sidebar and tap **Storage** to see how much room is left and what takes it up.

Your files are ordinary files in that folder, so you can also use them on the computer as usual. Drive needs the computer to be on with OpenClose running, and it is not a backup, so keep a second copy of anything you can't lose.

## What you can do

Click the microphone beside Send to dictate a prompt in chat or coding mode. Click **Listening** to finish, or press Escape to discard it. Recording stops after two minutes. The text goes into your draft for review. OpenClose transcribes on your computer and does not save the recording.

Ask questions, draft emails, summarize long documents and talk about photos. Use the plus button, or drop files onto the window, to attach photos, PDFs, Word and PowerPoint files, text files and spreadsheets. Press Ctrl+F (Cmd+F on a Mac) to find words in the open chat. To make chat text bigger or smaller, hold Ctrl (Cmd on a Mac) and scroll, or press Ctrl with + or -. Ctrl+0 puts it back to normal.

If you think of something while the AI is still answering, send it anyway. It waits above the message box and goes when the answer is done. Click **Send now** beside a waiting message to stop the answer and send that one right away.

To see two chats at once, drag one from the sidebar to a side of the open chat, or choose Open beside this chat from its … menu. Drag the line between them to make one wider. To give a chat a window of its own, drag it off the OpenClose window or up to the bar at the top. A window of its own can go on another screen, and the button in its corner puts it back. Below, two coding chats are open side by side, with a browser and a terminal next to them.

![Two coding chats side by side, with a browser and a terminal](docs/screenshots/split.png)

To keep a chat at the top of the sidebar, hover over it and click the pin, or choose Pin to top from the … menu. Pinned chats stay in their own group until you unpin them.

Turn on Web search to look things up or ask to see a photo. Your search terms go to public search engines. Picture sites see the download. OpenClose keeps a copy in your Library. Click a picture to see it large, and go through the others in the chat with the arrow buttons, the arrow keys or a swipe. You can also ask for a colored flowchart or bar chart with Web search off. In the chat below, OpenClose explained how Windows manages memory with a flowchart and a summary table.

![A chat with a flowchart and a table](docs/screenshots/chat.png)

OpenClose remembers useful things between chats. A couple of minutes after a chat goes quiet, the AI looks back over what you wrote and saves the few things worth knowing next time, such as your work, your projects and how you like answers. New chats use what it saved. Everything it saved is listed under **Settings → Memory**, where you can add your own, change or forget any of it, or turn off **Remember things from chats**. It never reads files, web pages or coding chats for this, and it all stays on your computer.

**Skills** teach the AI how you like a task done, such as your weekly report or the way you write emails. Open **Skills** in the sidebar to write one or start from an example, or describe what you want and let the AI write it. The AI picks the right skill by itself when a message calls for it, and you can also choose one with the plus button. It learns too: ask it to save a skill, or explain in a chat how you always want something done, and it writes a skill or updates one you have. You can read, change, switch off or undo anything it wrote, and a skill that could contain text from a file, a web page or a project waits for your OK before it is used. To write every skill yourself, turn off **Let the AI write skills**.

Spreadsheet mode creates and edits Excel files. It always works on a copy, so your original is never changed. Ask for something like a monthly budget and the finished spreadsheet shows up in the chat, where you can open it or save a copy. With Web search on it can look up the numbers too. Here it tracked the cost of upgrading a PC.

![A PC upgrade cost tracker made in spreadsheet mode](docs/screenshots/spreadsheet.PNG)

Everything you add or OpenClose makes is kept in the Library, and Scheduled lets you send a message at a set time, once or on repeat.

## Agent mode

Choose the eye above the sidebar, and the AI does things for you. Say “find the March invoice in my downloads and email it to Stefan”, and it finds the file, looks up Stefan's address and writes the email. You see the whole email, with what is attached, and press **Send** yourself. It can also open files to answer questions about them, search the web, and show you pictures and links. It finds files anywhere on your computer by their name, but never changes, moves or deletes them, and stays out of hidden folders and files that hold passwords or keys.

On Windows the AI can also use your apps, in agent mode and in coding mode. Turn on **Let the AI use your apps** in Settings, then ask for something like “open Spotify and play my jazz playlist”. The first time it wants an app in a chat, you see its name and choose whether to allow it. From then on it can open, read, click, type in and close that app until the chat is done, and you can press Stop at any time. It never gets terminals, code editors, password managers, File Explorer, Windows' settings or OpenClose itself, and it leaves password fields to you. Keep an eye on it: some things in an app can't be undone.

To let it send emails, press **Connect Gmail**. Google gives you a separate app password for this, so OpenClose never sees your normal one, and it only sends mail, never reads it. If you would rather not confirm emails to people you know, turn on **Email contacts without asking** in Settings.

**Contacts** is how the agent knows people. Each one has a name, an email address and a few words about who they are, so “send it to my landlord” works too. Add people there, or just tell the agent: “Maya is my plumber, her email is maya@example.com.”

Normally the agent answers and stops. Choose **Work on a goal** above the message box to leave it on instead. It keeps going until the goal is reached, and when it has to wait it looks again later, for example every hour. You can pause it, have it look right away or end the goal at any time. OpenClose has to stay open for this, and an email still waits for your OK.

Agent mode is built to work well with small models too, as long as they can call tools.

## Coding

Choose the code icon above the sidebar, then Add folder to pick a project folder. The AI works in that folder directly, so to start something new, add an empty folder and ask it to build the project there. It never sees version history, common secret files, dependency folders or links.

Choose Read only for advice, Ask before changes to review each edit, or YOLO to let the AI work on its own. Each reply lists the files it created, edited, moved or removed, with how many lines were added and removed. Click a file, or Show changes, to see exactly which lines changed. Undo under a reply takes its changes back, and the undo history beside the folder list lets you undo or redo any reply's changes later. A file you changed yourself since is always left as it is. Forgetting a folder takes it off the list without touching its files. In a coding chat, click **IDE** beside the chat's title to open the folder's files in a code editor window, where you can read and change them yourself. Press Ctrl+S, or Command+S on a Mac, to save. If the AI changed a file since you opened it, the editor asks before replacing its changes. Here it is with the code of an audio plugin.

![The code editor window](docs/screenshots/editor.png)

The AI finds its way around a project by searching, outlining long files and reading only the lines it needs, and it keeps its own task list on longer jobs. Click View tasks at the top to see what is done and what is left. It checks the files it changes for mistakes as it goes, for Go, JavaScript, TypeScript, CSS, HTML, JSON, Python, XML and TOML files.

![The AI's task list and the file it edited](docs/screenshots/coding3.PNG)

The AI can also test its work. It runs the project's tests or build and reads what they print, and it can start a web project and open its pages in a browser, where it reads the page, sees any errors, clicks and types, chooses files to upload, and checks what the page downloads. It can use files from your project or sample files OpenClose provides, such as a short PDF. Models that can see pictures also get a screenshot. Ask it to show you the result and it sends screenshots of the pages into the chat; click one to see it full size. If something looks off, press Mark up to draw on the screenshot and send it back with a note. Below, the AI added a button to a website and sent a picture of the page.

![A screenshot of a website the AI worked on](docs/screenshots/webdev.PNG)

The AI can search the web while it works, to look up how a library works now or what an error means. You see each search in the reply. The search terms go to public search engines and can contain words from your project, such as an error message. To stop this, click **Web search** in the message box, or turn it off on your phone in the conversation settings. It stays off until you turn it on again.

On Windows it can also start the desktop apps it builds, see their windows, click, type and drag in them and send you screenshots; those windows open out of sight, so they never cover yours. All of this happens in a temporary copy of the project, kept for the whole reply, so it can't change your files or install anything on your computer. A website the AI started stays up after its reply, so the address it gives you opens. It picks up changes to the project, and it runs until you press **Stop** beside it in the browser in the side panel, or close OpenClose. Anything else stops when the reply ends. When you want something it made there, such as a built program or an updated lockfile, the AI can save it into your project, and you can undo that like any other change. It can save up to 256 MB at a time, and if saved files fill much of the undo history, the oldest replies holding big ones are forgotten. Commands can download the packages and tools a project needs from official package sites, such as npm, Python and Go packages, JUCE, CMake, pluginval and installer makers, and pages can load code libraries from cdnjs, jsDelivr and unpkg. Commands and pages can reach nothing else on the internet, and you can turn either off in Settings. With Ask before changes, the AI asks before each run. To run commands in a local Docker image instead, enter it in Settings.

The panel button at the top right of coding mode opens a panel beside the chat with a browser and terminals. The browser shows web pages running on this computer, such as a site you are building. It lists the ones it finds, or you can type an address like localhost:3000. While the AI is testing a page, you can watch its browser there too. **AI terminal** shows the commands the AI runs and what they print, as it happens. While one runs, **Watch** in the chat takes you there. You can't type there, and the commands still run in the AI's own copy of your project.

Drag a tab to a side of the panel to see a page and a terminal at the same time, or drag it off the window to give it one of its own. A terminal keeps running while you move it, and closing its window puts it back in the panel. Here the main window, the code editor, the browser, a terminal and a second chat each have their own.

![OpenClose spread over five windows](docs/screenshots/windows.png)

Your own terminals open in your project's folder. When the AI gives you a command, you don't have to copy it anywhere. Click the **Run** button beside it, and the panel opens and runs it in your terminal, so you can see what it does. Commands you already ran in a chat show when you ran them. Below, the AI built a 3D space game and gave the command to start it. After one click on Run, the game is playing in the browser beside the chat.

![A space game playing in the browser beside the command that started it](docs/screenshots/browser.png)

Unlike the AI's commands, what you type or run in your own terminals is for real, in the folder itself and with your own access, so changes made there are not in the undo history. In the picture below, the AI is building a mock operating system while Git is set up in the terminal next to it.

![The AI writing a file beside an open terminal](docs/screenshots/coding2.PNG)

If you make audio plugins, the effects and instruments music programs use, and have REAPER installed, turn on Audio plugin testing in Settings. The AI can then load the plugins it builds in REAPER, play test sounds through them, or notes for an instrument, and get a report on what comes out: how loud it is, whether it is distorted or delayed, and whether bypass, saved settings and the plugin's window work. It can also look at that window, turn its knobs and run its own checks in REAPER. REAPER runs out of sight from a private copy that starts fresh each time, so your own REAPER, its settings and your other plugins are left alone. This works on Windows for now, and the switch is off by default so the AI isn't given tools it won't use. REAPER is made by Cockos, not by us, and its own license terms apply.

OpenClose works out the best settings for each model from your computer when it loads it, such as how long a chat can get, how many processor threads to use and whether your graphics card helps. To see what it chose, or to set some yourself, open the menu beside the model and choose **Advanced model settings**, or choose **Load with settings** under AI models. Whatever you leave on Auto adjusts to what you set. This is what it picked for Qwen 4 35B on a computer with 64 GB of memory.

![Advanced model settings](docs/screenshots/model-settings.png)

**Thinking** starts off in every mode on both desktop and Android. Use the menu beside the model to turn it on for supported models. At 75% context use, coding mode condenses earlier work before the next step. Coding mode has its own memory, separate from chats, that only you add to. Write the things you want it to follow in every project under **Settings → Memory**: press **Edit** beside Coding memory. While the AI works, click the line that shows how long it has been working to read its thinking. In the picture below, a small model is building a website for a cafe, with its task list open at the top.

![The AI thinking, with its task list open](docs/screenshots/thinking.png)

OpenClose is dark until you choose light. Click the sun or moon at the top of the window to switch, or use **Look** in Settings. On the phone it is in the settings behind the gear.

## Your data

Everything OpenClose saves lives in one folder. On Windows that is AppData\Local\OpenClose in your user folder, and on a Mac it is Library/Application Support/OpenClose. Settings has a button that opens it.

To erase your chats, memories, skills, contacts, goals, files, scheduled messages, logs, the connection to Gmail and the undo history of your projects, choose Delete my data in the left sidebar. It cannot be undone. Your project folders and their files stay as they are, and so do the models you downloaded. When you uninstall on Windows you are asked whether to remove the folder too. On a Mac, drag the app to the Trash and delete the folder yourself.

## For developers

If you want to change OpenClose, or point a coding agent at it, start with AGENTS.md.

## About and license

OpenClose is made and maintained by Jonathan Jasperse. It is free and open source under the MIT License. Questions, ideas and problems are welcome on its Issues page at github.com/jonathanjasperse/OpenClose/issues. See LICENSE, EULA.txt and THIRD_PARTY_NOTICES.md.
