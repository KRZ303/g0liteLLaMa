package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"strings"
)

const (
	maxDecisionMediaBytes = 20 << 20
	maxDecisionMediaItems = 8
)

type decisionMediaBudget struct {
	capabilities map[string]string
	decodedBytes int
	items        int
}

func validateDecisionMedia(input decisionRequest, capabilities map[string]string) *ActionAPIError {
	budget := decisionMediaBudget{capabilities: capabilities}
	for _, field := range []string{"files", "images"} {
		raw, ok := input.fields[field]
		if !ok {
			continue
		}
		var files []string
		if json.Unmarshal(raw, &files) != nil {
			return badActionRequest(field + " must be an array of data URLs")
		}
		for _, file := range files {
			if err := budget.addDataURL(file, ""); err != nil {
				return err
			}
		}
	}
	if err := budget.inspectState(input.fields["state"]); err != nil {
		return err
	}
	for _, raw := range input.questions {
		var question map[string]json.RawMessage
		if json.Unmarshal(raw, &question) != nil || question == nil {
			return badActionRequest("each decision question must be an object")
		}
		// llama.cpp also accepts WAV data as spoken instructions on Omni models.
		var instructions map[string]json.RawMessage
		if json.Unmarshal(question["instructions"], &instructions) == nil && decisionString(instructions["type"]) == "input_audio" {
			if err := budget.addAudio(instructions["input_audio"], false); err != nil {
				return err
			}
		}
	}
	if decisionJSONKind(input.fields["state"]) == 'n' && budget.items == 0 {
		return badActionRequest("null state requires decision media")
	}
	return nil
}

func (budget *decisionMediaBudget) inspectState(state json.RawMessage) *ActionAPIError {
	// Only inspect the top-level message forms read by the native media parser.
	if decisionJSONKind(state) == '{' {
		var wrapper map[string]json.RawMessage
		_ = json.Unmarshal(state, &wrapper)
		state = wrapper["messages"]
	}
	if decisionJSONKind(state) != '[' {
		return nil
	}
	var messages []json.RawMessage
	_ = json.Unmarshal(state, &messages)
	for _, message := range messages {
		var fields map[string]json.RawMessage
		if json.Unmarshal(message, &fields) != nil || decisionJSONKind(fields["content"]) != '[' {
			continue
		}
		var parts []json.RawMessage
		_ = json.Unmarshal(fields["content"], &parts)
		for _, raw := range parts {
			if err := budget.inspectStatePart(raw); err != nil {
				return err
			}
		}
	}
	return nil
}

func (budget *decisionMediaBudget) inspectStatePart(raw json.RawMessage) *ActionAPIError {
	var part map[string]json.RawMessage
	if json.Unmarshal(raw, &part) != nil {
		return nil
	}
	kind := decisionString(part["type"])
	payload, ok := part[kind]
	if !ok {
		return nil
	}
	switch kind {
	case "image_url":
		return budget.addDataURL(decisionURLValue(payload), "image")
	case "video_url":
		return budget.addDataURL(decisionURLValue(payload), "video")
	case "input_audio":
		return budget.addAudio(payload, true)
	}
	return nil
}

func decisionString(raw json.RawMessage) string {
	var value string
	_ = json.Unmarshal(raw, &value)
	return value
}

func decisionJSONKind(raw json.RawMessage) byte {
	raw = bytes.TrimSpace(raw)
	if len(raw) > 0 {
		return raw[0]
	}
	return 0
}

func decisionURLValue(raw json.RawMessage) string {
	if decisionJSONKind(raw) == '{' {
		var object map[string]json.RawMessage
		_ = json.Unmarshal(raw, &object)
		raw = object["url"]
	}
	return decisionString(raw)
}

func (budget *decisionMediaBudget) addAudio(raw json.RawMessage, allowURL bool) *ActionAPIError {
	var object map[string]json.RawMessage
	_ = json.Unmarshal(raw, &object)
	if data, ok := object["data"]; ok {
		value := decisionString(data)
		if strings.HasPrefix(value, "data:") {
			return budget.addDataURL(value, "audio")
		}
		return budget.add("audio/wav", value)
	}
	if allowURL {
		return budget.addDataURL(decisionString(object["url"]), "audio")
	}
	return badActionRequest("spoken decision instructions require inline WAV audio")
}

func (budget *decisionMediaBudget) addDataURL(value, expected string) *ActionAPIError {
	mediaType, encoded := inlineMediaDataURL(value)
	if expected != "" && !strings.HasPrefix(mediaType, expected+"/") {
		return badActionRequest("decision media requires an inline " + expected + " data URL")
	}
	return budget.add(mediaType, encoded)
}

func (budget *decisionMediaBudget) add(mediaType, encoded string) *ActionAPIError {
	switch mediaType {
	case "image/png", "image/jpeg", "audio/wav", "video/mp4":
	default:
		return badActionRequest("decision media requires inline PNG, JPEG, WAV, or MP4 data")
	}
	modality, _, _ := strings.Cut(mediaType, "/")
	if budget.capabilities["input:"+modality] != "true" {
		return badActionRequest("the selected decision model does not support " + modality + " input")
	}
	const bytesForPadding = 2 // DecodedLen can overestimate padded input by two bytes.
	if budget.items >= maxDecisionMediaItems || base64.StdEncoding.DecodedLen(len(encoded)) > maxDecisionMediaBytes-budget.decodedBytes+bytesForPadding {
		return decisionTooLarge("decision media exceeds 8 items or 20 MiB decoded")
	}
	if encoded == "" || strings.ContainsAny(encoded, " \t\r\n") {
		return badActionRequest("decision media must contain nonempty strict base64 data")
	}
	data, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || !validInlineMediaSignature(mediaType, data) {
		return badActionRequest("decision media does not match its declared format")
	}
	budget.items++
	budget.decodedBytes += len(data)
	if budget.decodedBytes > maxDecisionMediaBytes {
		return decisionTooLarge("decision media exceeds 20 MiB decoded")
	}
	return nil
}
