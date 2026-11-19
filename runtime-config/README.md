# Runtime Backend Configuration

`configure.sh` and `configure.ps1` are developer probes for the real-runtime E2E suite.
They write local results to `backends.json` in this checkout by default.
Git ignores the file because it contains machine-specific probe details.
Configure marks a backend working only after the probe gets a usable model
response: LiteRT must return non-error `litert-lm run` output, and llama.cpp
starts with reasoning off and must return non-empty chat-completion content
from `/v1/chat/completions`.

The app uses its own backend probe results. Run the application-managed probe in System.
See [Storage](../README.md#storage) for the app's probe results path.
