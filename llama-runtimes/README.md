# llama.cpp Runtimes

The interactive installers place downloaded llama.cpp runtime archives here.
Each runtime lives in its own ignored folder, for example:

```text
llama-win-cpu-x64/
llama-win-cuda-13.4-x64/
llama-linux-cpu-x64/
llama-macos-arm64/
```

Every runtime comes from the pinned llama.cpp release `b11669`. CUDA runtime
folders also receive the matching `cudart` archive contents next to
`llama-server`.
The launch scripts add the selected runtime folder to `PATH` before starting the
G0LiteLLaMa so runner creation can resolve `llama-server` or `llama-server.exe`.

Downloaded runtime binaries and DLLs are local artifacts and must not be
committed.
