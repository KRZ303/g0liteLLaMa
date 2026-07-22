# Third-party notices

## shadcn/ui

This repository includes components adapted from the shadcn/ui registry in
`web/src/components/ui/`.
[Upstream source and license](https://github.com/shadcn-ui/ui/blob/main/LICENSE.md)

```text
MIT License

Copyright (c) 2023 shadcn

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

## Sonner

The package patch at `patches/sonner@2.0.8.patch` contains excerpts from Sonner
2.0.8. The patch replaces Sonner's CSS injection with a no-op.
[Upstream source and license](https://github.com/emilkowalski/sonner/blob/v2.0.8/LICENSE.md)

```text
MIT License

Copyright (c) 2023 Emil Kowalski

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

## LiteRT-LM

Copyright 2026 The ODML Authors.

Historical patches adapted excerpts from LiteRT-LM under the Apache License,
Version 2.0. The g0liteLLaMa patches changed those excerpts for runtime
compatibility. The patch manifests identify the upstream files and replacements.
[Apache License text](LICENSES/Apache-2.0.txt)

- `internal/runtimeinstaller/litert-v015-gpu-decode-compat.json` changes how
  the engine configures GPU decode settings.
  [LiteRT-LM 0.15.0 source](https://github.com/google-ai-edge/LiteRT-LM/tree/2117fc4314670e00047bc8469783f02a68c33f0c)
- `internal/runtimeinstaller/litert-compat.json` changes the engine and CLI
  to forward GPU decode and disk cache settings.
  [LiteRT-LM 0.17.1 source](https://github.com/google-ai-edge/LiteRT-LM/tree/5e58e9a)
