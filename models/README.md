# Local Models

Copy model files into the folder shown in Library, Models. The core scans its subfolders.
Files appear in Inventory even when the core has no compatible runtime.
Open Settings, Storage to change the model folder.

The built-in suggestions use these paths:

```text
litert/main/gemma-4-E2B-it.litertlm
litert/embedding/embeddinggemma-2-text-270m.litertlm
litert/embedding/embeddinggemma-2-text-vision-440m.litertlm
litert/embedding/embeddinggemma-2-740m.litertlm
llamacpp/main/gemma-4-E2B-it-qat-UD-Q4_K_XL.gguf
llamacpp/main/Qwen3.5-2B-IQ4_NL.gguf
llamacpp/main/Qwen3.5-0.8B-UD-Q8_K_XL.gguf
llamacpp/embedding/Qwen3-Embedding-0.6B-q8_0.gguf
llamacpp/embedding/Qwen3-Embedding-0.6B-iq4_nl.gguf
llamacpp/embedding/Qwen3-VL-Embedding-2B-Q4_K_M.gguf
llamacpp/embedding/mmproj-Qwen3-VL-Embedding-2B-F16.gguf
llamacpp/reranking/Qwen3-Reranker-0.6B-Q4_K_M.gguf
llamacpp/reranking/Qwen3-VL-Reranker-2B-Q4_K_M.gguf
llamacpp/reranking/mmproj-Qwen3-VL-Reranker-2B-F16.gguf
```

Actual model binaries, partial downloads, and split model chunks are ignored by
Git and must not be committed.

## Current embedding artifacts

The [catalog](../internal/catalog/catalog.go) defines the current paths and SHA-256 values.
The optional EmbeddingGemma 2 LiteRT models have separate catalog identities.
The 270M model accepts text, the 440M model adds images, and the 740M model adds audio.
The catalog no longer offers the legacy 300M model.

| Artifact | SHA-256 |
| --- | --- |
| `embeddinggemma-2-text-270m.litertlm` | `2d079ee2f6f066b1f368e8d7c819f55214eaef1d0513b312321901f30ab286fb` |
| `embeddinggemma-2-text-vision-440m.litertlm` | `92dcbea108899e5d6e30d919b0744f90d9967e80c67a4ab5503ac16d54f62eb0` |
| `embeddinggemma-2-740m.litertlm` | `e7a8a2204b91e0f96e92960e84a09a89212e1633dcb7575a9bf3378b4df77f4c` |

The 270M artifact pins upstream revision `9be6e8b90982095dc05c2bd162e4b954ee4dbac7`.
The 440M artifact pins upstream revision `538e6574db281b4fe17993a3212f10c73bd678c6`.
The 740M provenance is upstream revision `24d962e906c7d332c6428e71c9676855024569e2`.

## Qwen3-VL retrieval

The optional 2B Qwen3-VL embedder and reranker use the Gorse Q4_K_M GGUF files.
Each model uses its matching F16 vision projector.
The catalog pins the revision and SHA-256 for each file.
Changing embedding models requires re-embedding the search index.

## Historical catalog checksum provenance

The following July receipt preserves the previous embedding artifact and its identity.
Use the current catalog values above for installation.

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
