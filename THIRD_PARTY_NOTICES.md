# Third-party notices

OpenClose bundles or uses the following projects. Each one keeps its own license, and each license text is available from the project linked below.

Voice dictation uses whisper.cpp v1.9.2 and the multilingual Whisper base model (Q5_1). Both are distributed under the MIT license. The desktop notice is bundled in dictation/dictation-LICENSE.txt. The Android companion includes the same model, whisper.cpp compiled for Android, and the notice in assets/dictation-LICENSE.txt. Its bundled interface includes the licenses for React, React DOM, Scheduler, Marked, DOMPurify and highlight.js in assets. https://github.com/ggml-org/whisper.cpp and https://github.com/openai/whisper

llama.cpp, the engine that runs the AI models, is released under the MIT License. https://github.com/ggml-org/llama.cpp

Strata, a second engine that runs some models faster on a graphics card, is released under the MIT License. It is not bundled with the installer: OpenClose downloads it on computers it helps, and it then downloads the engine for the graphics card, which includes libraries from NVIDIA or AMD under their own license terms. https://github.com/Niko1221/Strata

SearXNG, the search service behind Web search, is released under the GNU Affero General Public License v3.0. OpenClose runs it as a separate program on your computer and adds one file to it, searx/version_frozen.py, which fixes its version number. Windows builds also add a small pwd.py compatibility file. The exact source that is bundled is commit ac80ddb032691c723bdf0ecb4ab71848036a6cb7 at https://github.com/searxng/searxng, and the scripts that prepare it are in the scripts folder of this repository.

Python, from the python-build-standalone project, runs SearXNG and the PDF reader, and checks Python and TOML files for mistakes in coding mode. It is released under the Python Software Foundation License, and the packages installed with it carry their own licenses. https://github.com/astral-sh/python-build-standalone

pypdf, which reads PDF files, is released under the BSD 3-Clause License. https://github.com/py-pdf/pypdf

Wails, the framework that wraps the interface in a desktop app, is released under the MIT License. https://github.com/wailsapp/wails

Excelize, which reads and writes Excel files, is released under the BSD 3-Clause License. https://github.com/qax-os/excelize

esbuild, which checks JavaScript, TypeScript and CSS files for mistakes in coding mode, is released under the MIT License. https://github.com/evanw/esbuild

Gorilla WebSocket, which lets coding mode talk to the browser it looks at a project's pages with, is released under the BSD 2-Clause License. https://github.com/gorilla/websocket

React, which draws the interface, is released under the MIT License. https://github.com/facebook/react

xterm.js and its fit, serialize and web links addons, which draw the terminal in coding mode's side panel, are released under the MIT License. https://github.com/xtermjs/xterm.js

creack/pty, which runs that terminal on macOS and Linux, is released under the MIT License. https://github.com/creack/pty

highlight.js, which colours code by language in coding mode and in replies, is released under the BSD 3-Clause License. https://github.com/highlightjs/highlight.js

Microsoft WebView2 and the Microsoft Visual C++ Redistributable are installed by the Windows installer when a computer does not already have them. They are Microsoft products used under Microsoft's own license terms.

The AI models that OpenClose offers to download are made by Google (Gemma), Alibaba (Qwen), Meta (Muse Glimmer) and Mistral (NemoChonk Nano). They are released under the Apache License 2.0, except NemoChonk Nano, which is released under the Mistral 5 Ecosystem Open-Weight License. Some of the files were prepared by Unsloth. They are downloaded from Hugging Face, not bundled with the installer.

The Go libraries listed in go.mod and the packages in frontend/package.json are used under their own open source licenses.
