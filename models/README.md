# Local Models

Put externally hosted model files under runtime and role folders when needed for
local runs.

Expected model paths:

```text
litert/browser/gemma-4-E2B-it-web.litertlm
litert/main/gemma-4-E2B-it.litertlm
litert/embedding/embeddinggemma-300M_seq2048_mixed-precision.tflite
llamacpp/main/gemma-4-E2B-it-qat-UD-Q4_K_XL.gguf
llamacpp/main/Qwen3.5-2B-IQ4_NL.gguf
llamacpp/main/Qwen3.5-0.8B-UD-Q8_K_XL.gguf
llamacpp/embedding/Qwen3-Embedding-0.6B-q8_0.gguf
llamacpp/embedding/Qwen3-Embedding-0.6B-iq4_nl.gguf
llamacpp/reranking/Qwen3-Reranker-0.6B-Q4_K_M.gguf
```

Actual model binaries, partial downloads, and split model chunks are ignored by
Git and must not be committed.

## Catalog checksum provenance

`internal/catalog` verifies every catalog download against the pinned SHA-256
before replacing its final path. Values below came from the Hugging Face model
tree API on 2026-07-10, using each file's LFS object SHA-256 at the listed
revision:

| Catalog ID | Hugging Face revision | SHA-256 |
| --- | --- | --- |
| `gemma4-gguf` | `45dde4a86b6c5dce72297198762d2e8e68c0cbd4` | `cd4526493dccbfd6791bee8822e37e30340074d1d4d9aada52ce09afefd6a33a` |
| `qwen35-2b-gguf` | `5fede970c0841920bf994fd0aa8069ff79bbd148` | `e430d87ebc5abbb269c2e2461f1a49b9c5dc79847c13c786dc3615d0b116c4ba` |
| `qwen35-08b-gguf` | `fc4674d8930cda4c0e23b28553c730dda3cdd1ce` | `167183aecc0735359970e977c21a88c7d69112be06aa5d2df27c0d2a23662805` |
| `qwen3-embedding-q8-mungert` | `48ccc6bc9fd9edd966b973ea8b588f59c1f1904a` | `a0e820fb3f8f448d3582862f9161bfaf58a63f89b46353f061e017597655821c` |
| `qwen3-embedding-iq4-mungert` | `48ccc6bc9fd9edd966b973ea8b588f59c1f1904a` | `2cb2b1feb724fa6feb997133a5577fe9bdc9f1fbaad38f0bd8ac77652507cd7e` |
| `qwen3-reranker-q4km` | `8ae70ff36eac26eb0be22e5fe6245eafc96e9e6f` | `c04f5f5657c52e04538c455e8c62817db3d3b795b39e9f547f8581510445f075` |
| `gemma4-litert` | `6e5c4f1e395deb959c494953478fa5cec4b8008f` | `181938105e0eefd105961417e8da75903eacda102c4fce9ce90f50b97139a63c` |
| `embeddinggemma-litert` | `85e7f838f7a31460ca4e2e125427023274b30d6e` | `d39b0bb3346bfb4f884f3bbce3196b261895aeece7e7ac02ffb44ed6e0f39381` |

`embeddinggemma-litert` is gated. Its tree response masks the LFS object ID
without authentication; the public Hugging Face model metadata response with
`blobs=true` supplies the LFS SHA-256 recorded above.
