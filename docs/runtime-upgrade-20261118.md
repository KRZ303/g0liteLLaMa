# Managed runtime upgrade

November 18, 2026, Europe/Warsaw.

## Release identity

- LiteRT-LM CLI, API, and builder use 0.19.2 together.
- Managed Python stays at 3.14.10. Core LiteRT stays at 2.2.0. SentencePiece stays at 0.2.2.
- The exact legacy EmbeddingGemma seq512 model and tokenizer were absent.
- Stable llama.cpp v1.0.0 points to build b12359.
- GitHub publishes SHA-256 digests for all 30 installer asset URLs.
- CUDA 13.5 uses separate folders. Existing CUDA 13.4 folders remain discoverable for launches.
- The CUDA 13.5 candidate reports not installed until the operator installs it.

The LiteRT integrity receipt identifies six upstream Python sources from
`7a03724cece417f1724c923b3d527b4319730841`.
All six hashes match the official 0.19.2 CLI and API wheels.
The macOS native library changed. The native build commit remains unverified.

| Official wheel | SHA-256 |
| --- | --- |
| [litert_lm-0.19.2-py3-none-any.whl](https://files.pythonhosted.org/packages/12/55/fda1320580b6b80a42dff0428449e5d202670cafdadd2c02aed0a007d15f/litert_lm-0.19.2-py3-none-any.whl) | `ec3eb66ac1bcae2ac034db91f779de91bd96aafddd532cabbb9ba5c88db1043b` |
| [litert_lm_api-0.19.2-py3-none-android_23_arm64_v8a.whl](https://files.pythonhosted.org/packages/5c/98/6873d196d1f297726193e1208d535ad73eda8856b1f61a03df4ddd631937/litert_lm_api-0.19.2-py3-none-android_23_arm64_v8a.whl) | `ba299b57381ba3974bff6459002caac2e1ed48629bb4a7f4d2bfda04ec04ce10` |
| [litert_lm_api-0.19.2-py3-none-android_23_x86_64.whl](https://files.pythonhosted.org/packages/59/a6/85eae6be6fda6d7bccd29f4d3b5c15377648cdff1717384492d8c21f2268/litert_lm_api-0.19.2-py3-none-android_23_x86_64.whl) | `74407de230e185b6597259c5fba704f470d273ad2e433f3d4446b7ef1dcbf2c5` |
| [litert_lm_api-0.19.2-py3-none-macosx_12_0_arm64.whl](https://files.pythonhosted.org/packages/7c/29/489d33e8f8de497fb0b019ef38e44a79a3cc60933ed975a690d9a301d4bf/litert_lm_api-0.19.2-py3-none-macosx_12_0_arm64.whl) | `733fae8ded2341ee8e8a5123cb977bb5a3ddb855582e83c6de26b4ed89533d46` |
| [litert_lm_api-0.19.2-py3-none-manylinux_2_27_aarch64.whl](https://files.pythonhosted.org/packages/54/2d/8de13dc435e803c06acb3ed617160a84130cacac1a363443a45a43638d83/litert_lm_api-0.19.2-py3-none-manylinux_2_27_aarch64.whl) | `1fff0ed0f3704db2c0a95cd27ba017d16c5496c7d2d91ae4dc5b6c6aaf959e1c` |
| [litert_lm_api-0.19.2-py3-none-manylinux_2_27_x86_64.whl](https://files.pythonhosted.org/packages/f4/5a/718d90cc2ebf3057e01d7201d0f91f9075501ff98bc39aa2c94b0e1887dd/litert_lm_api-0.19.2-py3-none-manylinux_2_27_x86_64.whl) | `e1f470487b9cac4870dc31c372921e8009ec62ca844b1d5ca55963330231791d` |
| [litert_lm_api-0.19.2-py3-none-win_amd64.whl](https://files.pythonhosted.org/packages/4a/3a/bccdc5c8c87e28b4b38f423e700af0bce07a67ac8460107b9fd6b755205e/litert_lm_api-0.19.2-py3-none-win_amd64.whl) | `e0ce1e031852bc6feba65d87d39e2385fb2080ce23432d6535501fee81e0a81d` |
| [litert_lm_builder-0.19.2-py3-none-any.whl](https://files.pythonhosted.org/packages/ce/b9/d960757b0c1fe3d0a460ee07746f3eab06d280b0d989db4faf8b58b89905/litert_lm_builder-0.19.2-py3-none-any.whl) | `6aa59b1989c3af189c55d553a56dd46e9c7bf16edceea096cb378f3c5c30f7f4` |

[llama.cpp v1.0.0](https://github.com/ggml-org/llama.cpp/releases/tag/v1.0.0) links to [the b12359 assets](https://github.com/ggml-org/llama.cpp/releases/tag/b12359).
## macOS arm64 verification

Run the physical E2E tests with a disposable application home.
Copy the pinned models and fixtures described in the November 7 media receipt.
Use the official installer to select both runtime candidates inside that home.

Tests exercised the following paths.

- Managed install, exact runtime identities, and source integrity.
- Managed LiteRT CPU and GPU probes with sealed evidence.
- Native LiteRT CPU and GPU image and audio embeddings.
- llama.cpp Metal and CPU image, audio, and video embeddings.
- Physical Gemma chat on GPU and six-thread CPU.
- llama.cpp Metal chat, embeddings, and document ranking.
- The typed unavailable response for NPU.
- Invalid image handling, successful follow-up inference, runner restart, and cleanup.

The invalid PNG produces an upstream Python error while encoding its diagnostic.
The app returns its expected structured error and the next inference succeeds.

The evidence is under `dist/runtime-upgrade-20261118/`.
It records isolated macOS arm64 runs. Linux and Windows native execution remain unverified.
The installed desktop app and its saved runtime paths were outside the test home.
