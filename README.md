# OpenClose

Free, private local AI. Chat, web, coding, remote desktop, drive, and an Agent. No account or subscription. External inference servers and popular vendor APIs supported.

![The OpenClose home screen](docs/screenshots/home.png)

| | |
|---|---|
| **[Install it](#install)** | Windows, Mac and Android |
| **[Get started](#get-started)** | Download a model and ask your first question |
| **[Chat](#chat)** | Questions, files, pictures, spreadsheets and web search |
| **[Agent mode](#agent-mode)** | Finds files, sends emails and uses your apps |
| **[Coding mode](#coding-mode)** | Builds, runs and tests projects on your computer |
| **[Android app](#android-app)** | Your chats, code, files and screen from anywhere |
| **[AI models elsewhere](#ai-models-elsewhere)** | Use your own AI server, or Claude, GPT, Gemini and others |
| **[Settings and data](#settings-and-your-data)** | Memory, model settings, shortcuts and privacy |

## Install

Get the file for your device from the [Releases page](https://github.com/jonathanjasperse/OpenClose/releases).

| Device | File | What to do |
|---|---|---|
| **Windows** | `OpenClose-Setup` … `.exe` | Run it and follow the steps. It never asks for administrator access. |
| **Mac** | `.dmg` for Apple Silicon or Intel | Open it and drag OpenClose into Applications. |
| **Android 10 or newer** | `OpenClose-Android` … `.apk` | Open it on your phone and allow the install when Android asks. It needs OpenClose on a computer too. |

> [!NOTE]
> If a Mac says it can't verify the app, open **System Settings → Privacy & Security** and click **Open Anyway**. You only do this once.

## Get started

| Step | What to do |
|:---:|---|
| **1** | Open OpenClose. It looks at your computer and recommends an AI model. |
| **2** | Press **Download**. Models are several gigabytes, but you only download each one once. |
| **3** | Type a question and press Enter. |

![The AI models page](docs/screenshots/models.PNG)

### Choosing a model

Bigger models think better, but answer more slowly and need more memory. If replies feel slow, pick a smaller one.

| On a model's card | Meaning |
|---|---|
| Brain | It can think step by step |
| Eye | It can see pictures |
| Yellow triangle | A warning. Point at it to read it |
| **Everyday chats** | The best fit for your computer |
| **Coding and research** | The best fit for longer, harder work |

<details>
<summary><b>Use a model file you already have</b></summary>

Choose it under **Your own model files** on the AI models page. It is used where it is, and nothing is copied.

If OpenClose knows the model, it can add two helper files. **Let it see pictures** lets it read photos, and **MTP file** lets it write several words at a time, so replies come faster.

</details>

<details>
<summary><b>Faster replies with an NVIDIA RTX or recent AMD Radeon card</b></summary>

On Windows, with 8 GB or more of graphics memory, some models can run with Strata, a second engine that is often faster there. OpenClose downloads it along with those models. If Strata can't start a model, the usual engine, llama.cpp, takes over.

An NVIDIA RTX card with 20 GB or more can also write two replies at once with these models, so a second chat doesn't have to wait.

</details>

## The three modes

Switch between them with the icons at the top left.

| Mode | Use it to | What it can reach |
|---|---|---|
| **Chat** | Ask, write, summarize and research | Only what you add to the chat, and the web if you turn it on |
| **Coding** | Build and fix projects | The project folders you choose |
| **Agent** | Get things done for you | Files it finds by name, your contacts, and apps you allow |

## Chat

![A chat with a flowchart and a table](docs/screenshots/chat.png)

| To do this | Do that |
|---|---|
| **Add files** | Press **+**, or drop photos, PDFs, Word, PowerPoint, Excel or text files onto the window |
| **Search the web** | Turn on **Web search** in the message box |
| **Get a picture or diagram** | Ask to see a photo with Web search on, or ask for a flowchart or bar chart any time |
| **Try out numbers** | Ask for a calculator, for a loan or a trip for example. Change a number or drag a slider in it and the result follows at once |
| **Speak instead of type** | Click the microphone, talk, then click **Listening** |
| **Let the AI think longer** | Choose a **Thinking** level beside the model |
| **Send while it is still answering** | Just send. It waits its turn, or goes right away with **Send now** |
| **See two chats at once** | Drag a chat from the sidebar to a side of the open one |
| **Give a chat its own window** | Drag it off the OpenClose window |
| **Keep a chat at the top** | Point at it and click the pin |
| **Send a message later** | Open **Scheduled**, for one time or on repeat |

> [!NOTE]
> With Web search on, your search words go to public search engines.

### Spreadsheets

Choose **Make a spreadsheet** and describe it, for example “a monthly budget for two people”. You can open the result or save a copy. OpenClose always works on a copy, so your original never changes.

![A cost tracker made in spreadsheet mode](docs/screenshots/spreadsheet.PNG)

### Skills

A skill teaches the AI how you like something done, such as a weekly report. Write one yourself, or describe it and let the AI write it. The right skill is used by itself when a message calls for it.

![The Skills page](docs/screenshots/skills.png)

The AI can also save a skill when you explain how you always want something done. You can read, change, switch off or undo anything it wrote.

### Memory

A couple of minutes after a chat goes quiet, the AI saves the few things worth knowing next time, such as your work or how you like answers. It learns only from what you wrote, never from files or web pages.

See, change or forget everything under **Settings → Memory**.

## Agent mode

Ask for something to be done, and the agent does it. Here it was told *“Find the March invoice in my downloads and email it to Stefan”*.

![The agent asks before it sends an email](docs/screenshots/agent.png)

**You see every email first and press Send yourself.**

| It can | Set it up |
|---|---|
| **Find and read files** anywhere on your computer | Ready to use. It never changes, moves or deletes them |
| **Send emails** with attachments | Press **Connect Gmail** and follow the steps. It can't read your mail |
| **Know who people are** | Add them under **Contacts**, or say “Maya is my plumber, her email is maya@example.com” |
| **Search the web** and show pictures and links | Ready to use |
| **Use your apps** | Turn it on in Settings, as shown below |
| **Keep working toward a goal** | Choose **Work on a goal** above the message box, and leave OpenClose open |

### Let the AI use your apps

This works on Windows, in agent mode and coding mode.

| Step | What to do |
|:---:|---|
| **1** | Turn on **Settings → Your apps → Let the AI use your apps**. |
| **2** | Ask, for example “Open Calculator and work out 48 times 27”. |
| **3** | Choose **Allow in this chat** the first time it wants an app. |

![The AI asks before it uses an app](docs/screenshots/apps.png)

> [!WARNING]
> In an app you allow, the AI can do what you can do there, and some things can't be undone. Keep an eye on it and press **Stop** if something looks wrong. Think twice before allowing a web browser, where you are signed in to your accounts.

It never gets terminals, code editors, password managers, File Explorer, Windows' settings or OpenClose itself.

## Coding mode

Describe an idea, and the AI builds it in a folder on your computer. This is **Kharon Veil**, a 3D star system to fly around in, made in coding mode.

![Kharon Veil, a 3D star system made in coding mode](docs/screenshots/kharon-prime.png)

<details>
<summary><b>See one of its planets</b></summary>

![Vhal, a ringed planet in Kharon Veil](docs/screenshots/kharon-vhal.png)

</details>

### Start a project

| Step | What to do |
|:---:|---|
| **1** | Click the code icon at the top left, then **Projects**, and add a folder. Use an empty one to start something new. |
| **2** | Choose how much the AI may do on its own. |
| **3** | Describe what you want. |

| Permission | What happens |
|---|---|
| **Read only** | It gives advice and changes nothing |
| **Ask before changes** | You approve each edit and each command |
| **YOLO** | It works on its own |

Below, a small model is building a website. Click **View tasks** to see its plan, and the line that shows how long it has worked to read its thinking.

![The AI thinking, with its task list open](docs/screenshots/thinking.png)

### Check and undo its work

Each reply lists the files it changed. Click one to see the exact lines, or press **Undo** to take the whole reply back. Undo never overwrites a file you changed yourself since.

Click **IDE** at the top to read and edit the code yourself.

![The code editor window](docs/screenshots/editor.png)

### Run what it builds

The AI runs and tests your project in a temporary copy, so a mistake there can't harm your files. The copy stays for your next message, so the AI can carry on where it stopped. If you use Git, the AI can look at your changes and history there too, but its commits stay in the copy. Ask it to show you, and it sends pictures into the chat. Press **Mark up** to draw on one and send it back.

![A picture of a website the AI worked on](docs/screenshots/webdev.PNG)

A website the AI starts **stays up after its reply**, so the address it gives you keeps working. It runs until you press **Stop** beside it in the side panel, or close OpenClose.

### The side panel

Open it with the button at the top right.

| Tab | What it is for |
|---|---|
| **Browser** | Pages running on this computer, including the AI's |
| **AI terminal** | Watch the commands the AI runs |
| **Terminal** | Your own terminal, in your project's folder |

When a reply contains a command, click **Run** beside it to run it in your terminal.

![A game playing beside the command that started it](docs/screenshots/browser.png)

> [!IMPORTANT]
> Your own terminal works in the real folder. What you run there can't be undone from OpenClose.

### Spread out

Put chats side by side, or drag any chat, terminal or browser out into a window of its own.

![Two coding chats side by side, with a browser and a terminal](docs/screenshots/split.png)

<details>
<summary><b>See it spread over five windows</b></summary>

![OpenClose spread over five windows](docs/screenshots/windows.png)

</details>

<details>
<summary><b>What the AI can download and look up</b></summary>

Its commands can download packages from official sites such as npm, PyPI and Go, and pages it tests can load code libraries from cdnjs, jsDelivr and unpkg. It can also search the web, and its search words can include words from your project.

You can switch each of these off under **Settings → Coding**.

</details>

<details>
<summary><b>Choose how long the AI may work</b></summary>

A reply goes on until the work is done. It stops after 500 steps, or when it goes round in circles.

Under **Settings → Coding → Step limit for coding replies** you can set another number or switch the limit off. If a reply stops at the limit, send "continue".

</details>

<details>
<summary><b>Test audio plugins with REAPER</b></summary>

If you make audio plugins on Windows and have REAPER installed, turn on **Settings → Coding → Audio plugin testing**. The AI can then load the plugins it builds, play test sounds or notes through them, measure what comes out and try their windows.

It uses a private copy of REAPER, so your own settings and plugins are left alone. REAPER is made by Cockos, and its own license terms apply.

</details>

<details>
<summary><b>Build and test Android apps</b></summary>

The AI can build your Android app and try it on an emulated phone. It opens the app, taps, types, looks at the screen and reads any crash. This works on Windows for now.

| Step | What to do |
| :---: | --- |
| **1** | Turn on **Settings → Coding → Android app testing**. |
| **2** | Press **Install Android tools**, then read and accept Google's license. |
| **3** | Ask for what you want, such as *"Add a dark mode and try it on the emulator"*. |

The tools are a 1.6 GB download and take about 8 GB on your disk. If you have Android Studio, OpenClose uses its tools and downloads only what is missing.

The phone runs out of sight and starts empty for each reply. Ask for a screenshot later, and the AI opens your app on it again without building it. Apps on it can use the internet. It needs about 3 GB of free memory while it runs.

</details>

## Android app

Your phone connects straight to your own computer, encrypted, over [Tailscale](https://tailscale.com). It works on Android 10 and newer.

| Chat | Agent | Code editor | Drive |
|:---:|:---:|:---:|:---:|
| ![A chat on the phone](docs/screenshots/phone-chat.png) | ![Agent mode on the phone](docs/screenshots/phone-agent.png) | ![The code editor on the phone](docs/screenshots/phone-code.png) | ![Drive on the phone](docs/screenshots/phone-drive.png) |

### Connect your phone

| Step | What to do |
|:---:|---|
| **1** | Install Tailscale on your computer and your phone, and sign in to the same account on both. |
| **2** | On the computer, open **Settings → Android phone** and choose **Pair phone**. |
| **3** | On the phone, tap **Pair computer** and enter the address and code within ten minutes. |

Keep the computer awake with OpenClose running. To disconnect a phone, choose **Turn off and forget** on the computer.

### Use it

| Tab | What you can do |
|---|---|
| **Chat, Code, Agent** | Hold the microphone, talk and let go to send. Slide up to cancel, or tap the keyboard to type |
| **Screen** | See your computer's screen, and control it if you allow that |
| **Drive** | Keep files on your computer and open them from anywhere |

| To do this | Do that |
|---|---|
| **Start a new project** | In **Code**, open the folder button, tap **New project** and type a name. It goes next to your other projects, or tap **Choose another place** |
| **Use it sideways or on a tablet** | Turn it. The buttons move to the left, and a tablet keeps your chats beside the one you read |
| **Change the model or Thinking** | Use the buttons above the microphone |
| **Set how much the AI keeps in mind** | Tap the title at the top |
| **Delete chats** | Hold one in the sidebar, tick any others and press **Delete** |
| **Line up more messages** | Send while a reply is being written, up to 16 for each chat. Tap **queued** to edit or remove one before the AI reads it, or **Send now** to stop the reply and send it right away |
| **Use your project's web page** | Tap the globe at the top of a chat in **Code**. The page runs on your phone, with touch, sliders and 3D. Links to **localhost** in a reply open the same way |
| **Run a command the AI suggests** | Tap **Run** above it in **Code**. It runs on your computer, and you see what it prints and can stop it. Turn on **Run commands from your phone** on the computer first, under **Settings → Android phone** |
| **Make text or pictures bigger** | Pinch |
| **Listen to a reply** | Tap the speaker under it, or switch on **Read replies when they finish** behind the gear |

<details>
<summary><b>Read and change code on the phone</b></summary>

In **Code**, open **Projects** and tap **&lt;/&gt;** beside a project. With a project chosen, the same button is also at the top of the chat.

| To do this | Do that |
|---|---|
| **Find a file or a word** | Type it at the top of the file list |
| **Search in the open file** | Tap the magnifying glass at the bottom |
| **Type code signs** | Use the row of keys above the keyboard. Swipe it for more |
| **Keep a change** | Tap **Save** |
| **Ask about a piece of code** | Select it and tap **Ask the AI** |
| **Take a change back** | Open **Projects → Change history** and tap **Undo** |

The files stay on your computer. If the AI or someone at the computer changed a file in the meantime, the phone asks which one to keep.

</details>

<details>
<summary><b>See and control your computer's screen</b></summary>

This works with Windows computers. Both switches are under **Settings → Android phone** on the computer, and both start off.

| Switch | What it allows |
|---|---|
| **Show this screen on your phone** | Looking at the screen |
| **Control this computer from your phone** | Clicking and typing too |

| Touch | What it does |
|---|---|
| Tap, or double tap | Click, or double click |
| Hold | Right click |
| Hold, then move | Drag |
| Swipe | Scroll |
| Two fingers | Zoom and move the picture |

Anyone holding your unlocked phone can use your computer this way, so keep a screen lock on it.

</details>

<details>
<summary><b>Your own cloud storage with Drive</b></summary>

Choose a folder on your computer the first time you open Drive. The files in it are ordinary files, so you can use them on the computer as usual.

| To do this | Do that |
|---|---|
| **Add something** | Tap **New** to upload, take a photo, scan paper or start a document |
| **Edit** | Open a document, spreadsheet or note and tap the pencil |
| **Use a file without a connection** | Open its **…** menu and keep it on the phone |
| **Get a file back** | Open the trash, or **Details and earlier versions** |

Drive is not a backup. Keep a second copy of anything you can't lose.

</details>

## AI models elsewhere

OpenClose runs AI on your computer. If you want a bigger model than it can hold, you can use one that runs somewhere else. This is off until you turn it on.

![A server and an online service in Settings](docs/screenshots/servers.png)

| You can add | Such as | What you need |
|---|---|---|
| **An online service** | Claude, GPT, Gemini, DeepSeek, Z.ai, Kimi, Mistral, Grok or OpenRouter | A key from its website |
| **Your own server** | A DGX Spark, or a computer with several graphics cards | Its address, and the key you gave it |
| **Another service** | Any that works with OpenAI's chat completions | Its address and a key |

### Add one

| Step | What to do |
|:---:|---|
| **1** | Turn on **Settings → AI models elsewhere**. |
| **2** | Press **Add a server or service** and choose what it is. |
| **3** | Paste the key and press **Connect**. OpenClose checks it and lists the models. |
| **4** | Tick the models you want, then choose one in the menu beside the message box. |

A cloud beside a model's name means it runs elsewhere. Your phone can use these models too.

> [!IMPORTANT]
> A chat with such a model is sent there, with the files the AI reads and what it remembers about you. Online services charge you for what you use, and coding uses a lot, so set a spending limit on their website.

Your projects, commands and undo history stay on your computer, and so does your key. It is kept locked, and neither the AI nor your phone can see it.

### Several chats at once

| Where the model runs | Chats that can answer at once |
|---|---|
| **Your computer** | One, or two with Strata on an NVIDIA RTX card with 20 GB or more |
| **Your own server** | Up to four, or as many as the server allows |
| **An online service** | Up to four |

More chats wait their turn by themselves. Two chats may even work in one project: neither writes over what the other just changed.

<details>
<summary><b>Set up your own server</b></summary>

Any computer that runs llama.cpp, vLLM, SGLang, TensorRT-LLM, Ollama or LM Studio will do. You need to be comfortable with a terminal there.

| Step | What to do |
|:---:|---|
| **1** | Install [Tailscale](https://tailscale.com) on the server and on your computer, with the same account. It connects them safely from anywhere, and you don't have to open your router. |
| **2** | Find the server's Tailscale address. It starts with **100.** |
| **3** | Make up a long key, as you would a password. |
| **4** | Start the AI program with one of the commands below, with your own address, key and model. |
| **5** | In OpenClose, choose **Your own server** and enter the address with its port, such as `100.101.102.103:8080`, and the key. |

**llama.cpp** suits a DGX Spark, one card, or several cards of different kinds. It spreads the model over all of them by itself.

```
llama-server -m model.gguf --host 100.101.102.103 --port 8080 --api-key YOUR-KEY -np 4 -c 524288
```

Here `-np 4` lets four chats answer at once, and they share the length after `-c`, so each gets 128K. Make it smaller if the memory runs out.

**vLLM** suits several cards of the same kind, such as two or four RTX 3090s, and is faster when many chats run at once.

```
vllm serve Qwen/Qwen4-35B-A3B-FP8 --host 100.101.102.103 --port 8000 --api-key YOUR-KEY --tensor-parallel-size 4 --enable-auto-tool-choice --tool-call-parser qwen4 --reasoning-parser qwen4
```

Set `--tensor-parallel-size` to the number of cards. The two parsers belong to the model, and its page says which ones it needs. Without them the AI can't use tools, which coding and agent mode need.

| If this happens | Try this |
|---|---|
| **OpenClose can't reach the server** | Check that Tailscale is on at both ends and that the port is right |
| **It says an address needs https** | Use the server's Tailscale address instead of its public one |
| **Replies are cut short, or old messages are forgotten** | Give each chat more room, with fewer chats or a larger length |
| **A model can't be used for coding** | Its server doesn't offer tools. Look at the parsers above |

</details>

## Settings and your data

### Handy keys

On a Mac, use Cmd instead of Ctrl.

| Keys | What they do |
|---|---|
| **Ctrl+N** | New chat |
| **Ctrl+F** | Find words in the open chat |
| **Ctrl +** and **Ctrl −** | Bigger or smaller text |
| **Ctrl+0** | Normal size |

### Light or dark

Click the sun or moon at the top of the window. The phone has its own switch, behind the gear.

### Model settings

OpenClose works out the best settings for your computer by itself. To see or change them, open the menu beside the model and choose **Advanced model settings**. Whatever stays on Auto adjusts to what you set.

![Advanced model settings](docs/screenshots/model-settings.png)

### Updates

OpenClose tells you when a new version is out. Nothing is downloaded or installed until you say so.

| Device | Where it tells you | What to do |
|---|---|---|
| **Windows** | At the bottom of the sidebar | Press **Update**, then **Install**, and follow the installer. |
| **Mac** | At the bottom of the sidebar | Press **Update**, then **Install**, and drag OpenClose into Applications. |
| **Android** | Above the message box | Tap **Update**. The first time, Android asks you to allow installs from OpenClose. Open the app again afterwards. |

To find out, it asks GitHub once a day and sends nothing about you. **Check for updates** in Settings turns that off, on the computer and on the phone separately. **Check now** looks right away.

### Where your data is

Everything OpenClose saves is on your computer, in one folder. Only chats with a model that [runs elsewhere](#ai-models-elsewhere) are also sent there. Settings has a button that opens it.

| System | Folder |
|---|---|
| **Windows** | `AppData\Local\OpenClose` in your user folder |
| **Mac** | `Library/Application Support/OpenClose` |

**Delete my data** in the sidebar erases your chats, memories, skills, contacts, files and connections for good. Your project folders and downloaded models stay.

<details>
<summary><b>Uninstalling</b></summary>

On Windows, uninstall OpenClose as usual, and it asks whether to remove the folder too. On a Mac, drag the app to the Trash and delete the folder yourself.

</details>

## About

OpenClose is made by Jonathan Jasperse. It is free and open source under the [MIT License](LICENSE).

| | |
|---|---|
| **Questions, ideas and problems** | [Issues](https://github.com/jonathanjasperse/OpenClose/issues) |
| **Change the code** | Start with [AGENTS.md](AGENTS.md) |
| **Terms and notices** | [EULA.txt](EULA.txt) and [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) |
