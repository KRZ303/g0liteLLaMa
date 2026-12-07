package catalog

const (
	Qwen3VLEmbeddingID = "qwen3-vl-embedding-2b-gguf"
	Qwen3VLRerankerID  = "qwen3-vl-reranker-2b-gguf"

	Qwen3VLEmbeddingSuffix = "<|im_end|>\n<|im_start|>assistant\n"
)

// Qwen3VLEmbeddingPrefix starts Qwen's embedding chat template.
func Qwen3VLEmbeddingPrefix(instruction string) string {
	if instruction == "" {
		instruction = "Represent the user's input."
	}
	return "<|im_start|>system\n" + instruction + "<|im_end|>\n<|im_start|>user\n"
}
