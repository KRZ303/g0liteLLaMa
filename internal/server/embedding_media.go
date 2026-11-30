package server

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"

	"g0litellama/internal/proxy"
)

const (
	maxEmbeddingRequestBytes = 32 << 20
	maxEmbeddingMediaBytes   = 20 << 20
	maxEmbeddingBatchItems   = 16
	maxEmbeddingContentParts = 16
)

type embeddingMediaPart struct {
	Type     string  `json:"type"`
	Text     *string `json:"text,omitempty"`
	ImageURL *struct {
		URL string `json:"url"`
	} `json:"image_url,omitempty"`
	InputAudio *struct {
		Data   string `json:"data"`
		Format string `json:"format"`
	} `json:"input_audio,omitempty"`
	InputVideo *struct {
		URL string `json:"url"`
	} `json:"input_video,omitempty"`
}

type embeddingMediaInput struct {
	Content []embeddingMediaPart `json:"content"`
}

// Text and token requests keep their existing wire representation.
func normalizeEmbeddingRequest(body []byte, contentType string, target proxy.Target) ([]byte, *ActionAPIError) {
	var request map[string]json.RawMessage
	if json.Unmarshal(body, &request) != nil {
		return body, nil
	}
	if raw, ok := request["dimensions"]; ok && target.Managed && target.Runtime == "llamacpp" && target.ModelID == "embeddinggemma2-gguf" {
		var dimensions int
		if json.Unmarshal(raw, &dimensions) != nil || dimensions != 768 {
			return nil, badActionRequest("EmbeddingGemma 2 llama.cpp embeddings require 768 dimensions")
		}
	}
	if !embeddingInputHasObjects(request["input"]) {
		return body, nil
	}
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil || mediaType != "application/json" {
		return nil, ErrActionUnsupportedMedia
	}
	nativeLiteRT := target.Runtime == "litert" && (target.ModelID == "embeddinggemma2-litert" ||
		target.ModelID == "embeddinggemma2-270m-litert" || target.ModelID == "embeddinggemma2-440m-litert")
	if !target.Managed || !(nativeLiteRT || target.Runtime == "llamacpp" && target.ModelID == "embeddinggemma2-gguf") {
		return nil, badActionRequest("canonical embedding content requires a managed EmbeddingGemma 2 model")
	}
	modelAdded := false
	if raw, ok := request["model"]; ok {
		var model string
		if json.Unmarshal(raw, &model) != nil || model != target.ModelID {
			return nil, badActionRequest("canonical embedding model must match the selected runner")
		}
	} else {
		request["model"], _ = json.Marshal(target.ModelID)
		modelAdded = true
	}
	var inputs []embeddingMediaInput
	decoder := json.NewDecoder(bytes.NewReader(request["input"]))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&inputs); err != nil || len(inputs) == 0 {
		return nil, badActionRequest("embedding input must contain content wrappers")
	}
	if len(inputs) > maxEmbeddingBatchItems {
		return nil, actionAPIError(http.StatusRequestEntityTooLarge, "embedding input exceeds 16 items")
	}

	decodedBytes := 0
	for _, input := range inputs {
		if len(input.Content) == 0 {
			return nil, badActionRequest("embedding content must contain at least one part")
		}
		if len(input.Content) > maxEmbeddingContentParts {
			return nil, actionAPIError(http.StatusRequestEntityTooLarge, "embedding content exceeds 16 parts")
		}
		for _, part := range input.Content {
			if err := validateEmbeddingMediaPart(part, target, &decodedBytes); err != nil {
				return nil, err
			}
		}
	}
	if target.Runtime == "llamacpp" {
		if !modelAdded {
			return body, nil
		}
		normalized, _ := json.Marshal(request)
		return normalized, nil
	}
	grouped := make([][]embeddingMediaPart, len(inputs))
	for i, input := range inputs {
		grouped[i] = input.Content
	}
	request["input"], _ = json.Marshal(grouped)
	normalized, _ := json.Marshal(request)
	return normalized, nil
}

func embeddingInputHasObjects(raw json.RawMessage) bool {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	for {
		token, err := decoder.Token()
		if err != nil {
			return false
		}
		if token == json.Delim('{') {
			return true
		}
	}
}

func validateEmbeddingMediaPart(part embeddingMediaPart, target proxy.Target, decodedBytes *int) *ActionAPIError {
	fields := 0
	for _, present := range []bool{part.Text != nil, part.ImageURL != nil, part.InputAudio != nil, part.InputVideo != nil} {
		if present {
			fields++
		}
	}
	if fields != 1 {
		return badActionRequest("embedding content part must contain exactly one value")
	}
	var encoded, mediaType string
	switch {
	case part.Type == "text" && part.Text != nil:
		if strings.TrimSpace(*part.Text) == "" {
			return badActionRequest("embedding text parts must not be empty or blank")
		}
		*decodedBytes += len(*part.Text)
		if *decodedBytes > maxEmbeddingMediaBytes {
			return actionAPIError(http.StatusRequestEntityTooLarge, "embedding content exceeds 20 MiB decoded")
		}
		return nil
	case part.Type == "image_url" && part.ImageURL != nil:
		if target.ModelID == "embeddinggemma2-270m-litert" {
			return badActionRequest("EmbeddingGemma 2 270M does not support images")
		}
		mediaType, encoded = inlineMediaDataURL(part.ImageURL.URL)
		if mediaType != "image/png" && mediaType != "image/jpeg" {
			return badActionRequest("embedding images require inline PNG or JPEG base64 data")
		}
	case part.Type == "input_audio" && part.InputAudio != nil:
		if target.ModelID == "embeddinggemma2-270m-litert" || target.ModelID == "embeddinggemma2-440m-litert" {
			return badActionRequest("the selected EmbeddingGemma 2 model does not support audio")
		}
		if part.InputAudio.Format != "wav" {
			return badActionRequest("embedding audio requires WAV format")
		}
		mediaType, encoded = "audio/wav", part.InputAudio.Data
	case part.Type == "input_video" && part.InputVideo != nil:
		if target.Runtime == "litert" {
			return badActionRequest("LiteRT embeddings do not support video")
		}
		mediaType, encoded = inlineMediaDataURL(part.InputVideo.URL)
		if mediaType != "video/mp4" {
			return badActionRequest("embedding video requires inline MP4 base64 data")
		}
	default:
		return badActionRequest("unsupported embedding content part")
	}
	if encoded == "" || strings.ContainsAny(encoded, " \t\r\n") {
		return badActionRequest("embedding media must contain nonempty strict base64 data")
	}
	// DecodedLen can overestimate padded input by at most two bytes.
	if base64.StdEncoding.DecodedLen(len(encoded)) > maxEmbeddingMediaBytes-*decodedBytes+2 {
		return actionAPIError(http.StatusRequestEntityTooLarge, "embedding content exceeds 20 MiB decoded")
	}
	data, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || len(data) == 0 {
		return badActionRequest("embedding media must contain nonempty strict base64 data")
	}
	*decodedBytes += len(data)
	if *decodedBytes > maxEmbeddingMediaBytes {
		return actionAPIError(http.StatusRequestEntityTooLarge, "embedding content exceeds 20 MiB decoded")
	}
	if !validInlineMediaSignature(mediaType, data) {
		return badActionRequest("embedding media does not match its declared format")
	}
	return nil
}

func validInlineMediaSignature(mediaType string, data []byte) bool {
	switch mediaType {
	case "image/png":
		return bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n"))
	case "image/jpeg":
		return bytes.HasPrefix(data, []byte{0xff, 0xd8, 0xff})
	case "audio/wav":
		return len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WAVE"
	case "video/mp4":
		return len(data) >= 12 && string(data[4:8]) == "ftyp" && binary.BigEndian.Uint32(data[:4]) >= 8
	}
	return false
}

func inlineMediaDataURL(value string) (string, string) {
	header, data, ok := strings.Cut(value, ",")
	if !ok || !strings.HasPrefix(header, "data:") || !strings.HasSuffix(header, ";base64") {
		return "", ""
	}
	return strings.TrimSuffix(strings.TrimPrefix(header, "data:"), ";base64"), data
}

func readEmbeddingRequestBody(w http.ResponseWriter, r *http.Request) ([]byte, *ActionAPIError) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxEmbeddingRequestBytes))
	if err == nil {
		return body, nil
	}
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		return nil, actionAPIError(http.StatusRequestEntityTooLarge, "embedding request exceeds 32 MiB")
	}
	return nil, badActionRequest("read embedding request")
}
