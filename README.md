<p align="center">
  <img src="docs/mascot.png" width="184" alt="Pixel-art llama in sunglasses wearing a gold chain with a g0lite nameplate">
</p>

<h1 align="center">g0liteLLaMa</h1>

<p align="center"><strong>A local AI workbench for LiteRT-LM and llama.cpp.</strong></p>

<p align="center">
  <a href="#what-you-can-do">Features</a> ·
  <a href="#run">Quick start</a> ·
  <a href="#build">Build</a> ·
  <a href="#api">API</a> ·
  <a href="#documentation">Docs</a>
</p>

Run local models, chat with them, test retrieval, and give your apps one
OpenAI-compatible endpoint. Use the desktop app on macOS and Windows or a
browser on Linux and macOS.

## What you can do

- **Chat with local models.** Switch between ready models, stream replies, and resume saved conversations.
- **Manage runners and models.** Install runtimes and download models from Hugging Face, or use compatible files you already have.
  Choose available CPU or GPU backends and inspect live runner logs.
- **Test retrieval.** Create text or media embeddings, rerank candidate passages, and measure retrieval quality and latency with the built-in benchmark.
- **Run structured decisions.** Use Julia-1 to answer choice, yes/no, and score questions from a text or JSON state.
- **Serve your own apps.** Route requests to dedicated Main, Embedding, Reranking, and Decision runners. Inspect callable models and try requests in API explorer.

![macOS Runners workspace in dark mode with the llama in the title bar and three assigned runner routes](docs/screenshots/current/wails-mascot.png)

## Run

Install Git, Go 1.27.4 or newer, and Bun 1.4.5. For the macOS desktop build,
install the Xcode command line tools with `xcode-select --install`. For the
Windows desktop app, install the WebView2 Runtime if your system lacks it.
[Go installation](https://go.dev/doc/install) · [Bun installation](https://bun.com/docs/installation) · [WebView2](https://developer.microsoft.com/en-us/microsoft-edge/webview2/)

Clone the repository. Open the checkout.

```bash
git clone https://github.com/KRZ303/g0liteLLaMa.git
cd g0liteLLaMa
```

| Where to run | Command |
| --- | --- |
| macOS desktop | `./run-desktop.sh` |
| Windows desktop in PowerShell | `.\run-desktop.ps1` |
| Browser on Linux or macOS | Run `./run.sh setup` once. Then run `./run.sh -launch-runtime=false`. |

The launch scripts build a missing executable. The desktop scripts start Vite
for development. At first desktop launch, choose an application home and create
an account. For the browser, open the URL printed by the core (default
`http://127.0.0.1:9379/`). Sign in with the account from terminal setup.

### Start your first runner

1. In **Setup**, select **Install recommended** to download the runtimes and models for your host.
2. Select **Launch** to start the first **Main** runner.
3. When the runner is ready, select **Open Chat**.
4. Send a message.

If managed LiteRT-LM is unavailable, install llama.cpp. Download a GGUF chat
model from **Library → Suggestions**. Start it with **New runner**.
Managed LiteRT-LM requires glibc 2.27 or newer on Linux. Its wheels exclude
musl Linux distributions. Intel macOS and Windows arm64 have no managed
LiteRT-LM candidate.

## Build

Run the scripts from the checkout. The release builds embed the React UI, so
the staged binaries can start without Vite.

| Target | Build | Start |
| --- | --- | --- |
| macOS desktop | `./build-release-desktop.sh` | `./run-release-desktop.sh` |
| Windows desktop | `.\build-release-desktop.ps1` | `.\run-release-desktop.ps1` |
| Headless core on Linux or macOS | `./build-release.sh` | `./run-release.sh -launch-runtime=false` |

For a fresh headless release, run `./run-release.sh setup` before starting the
core. Quit the desktop app before switching between development and release
builds. All build output goes under `dist/`. The desktop builds stage unsigned
applications. The core builder produces binaries for amd64 and arm64 on Linux,
macOS, and Windows. From PowerShell, use `.\build-release.ps1` to build the
same core matrix. [Artifact paths and version stamping](docs/workbench.md#core-release-artifacts)

## API

Open **Settings → Account and API key**. Use the API address as your OpenAI
client's base URL. Select **Show API key** to get the key. Start a runner
before you list the callable model IDs. The example uses the default loopback
port and Bash. Set `G0LITELLAMA_API_KEY` to your own key first.

```bash
curl -fsS http://127.0.0.1:9379/v1/models \
  -H "Authorization: Bearer ${G0LITELLAMA_API_KEY}"
```

To send a chat request, replace `gemma4-litert` with the ID of your running
Main model.

```bash
curl -fsS http://127.0.0.1:9379/v1/chat/completions \
  -H "Authorization: Bearer ${G0LITELLAMA_API_KEY}" \
  -H 'Content-Type: application/json' \
  -d '{"model":"gemma4-litert","messages":[{"role":"user","content":"Give me a one-line tour of your workbench."}]}'
```

The inference key covers `/v1` routes. The control API uses an operator session.
[API reference](API.md)

## Storage

Use **Settings → Storage** to see or change where the app stores its data,
models, runtimes, and caches. The default application home is `~/.g0liteLLaMa`.
For a headless checkout, `./run.sh paths` prints the effective paths.
[Storage defaults and overrides](docs/workbench.md#storage)

## Documentation

- The Go core serves the React UI, and the Wails desktop shell runs the same core in-process. [Project layout](docs/workbench.md#project-layout)
- [Workbench guide](docs/workbench.md) covers release artifacts, runtime and model workflows, and verification.
- [Headless service](docs/headless-service.md) covers systemd, runner autostart, and access from other hosts.
- [Desktop app](docs/desktop.md) covers installation and the Wails shell.
- [UI screenshots](docs/screenshots/current/README.md) identifies current and historical captures.
- [Roadmap](docs/roadmap.md) tracks completed work and the project queue.

## License

GNU General Public License, version 3 or later. [License](LICENSE) · [Third-party notices](THIRD_PARTY_NOTICES.md)
