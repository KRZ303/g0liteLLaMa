package server

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestDecisionMediaFollowsNativeAttachmentPositions(t *testing.T) {
	inputs := []struct {
		name, json string
		status     int
	}{
		{name: "top-level files and images", json: `{"state":null,"files":["data:image/png;base64,iVBORw0KGgo="],"images":["data:video/mp4;base64,AAAADGZ0eXAAAAAA"],"questions":{"q":{}}}`},
		{name: "message parts", json: `{"state":{"messages":[{"content":[{"type":"image_url","image_url":{"url":"data:image/jpeg;base64,/9j/"}},{"type":"input_audio","input_audio":{"data":"UklGRgAAAABXQVZF","format":"wav"}},{"type":"input_audio","input_audio":{"url":"data:audio/wav;base64,UklGRgAAAABXQVZF"}},{"type":"video_url","video_url":"data:video/mp4;base64,AAAADGZ0eXAAAAAA"}]}]},"questions":{"q":{}}}`},
		{name: "spoken instructions", json: `{"state":"text","questions":{"q":{"instructions":{"type":"input_audio","input_audio":{"data":"UklGRgAAAABXQVZF","format":"wav"}}}}}`},
		{name: "ordinary JSON state", json: `{"state":{"record":{"messages":[{"content":[{"type":"image_url","image_url":"https://example.invalid/image"}]}]}},"questions":{"q":{}}}`},
		{name: "reject remote file", json: `{"state":"text","files":["https://example.invalid/image"],"questions":{"q":{}}}`, status: 400},
		{name: "reject remote image", json: `{"state":[{"content":[{"type":"image_url","image_url":"file:///secret"}]}],"questions":{"q":{}}}`, status: 400},
		{name: "reject remote audio", json: `{"state":[{"content":[{"type":"input_audio","input_audio":{"data":"https://example.invalid/secret"}}]}],"questions":{"q":{}}}`, status: 400},
		{name: "reject wrong bytes", json: `{"state":"text","files":["data:image/png;base64,UklGRgAAAABXQVZF"],"questions":{"q":{}}}`, status: 400},
		{name: "reject wrong MIME for part", json: `{"state":[{"content":[{"type":"image_url","image_url":"data:audio/wav;base64,UklGRgAAAABXQVZF"}]}],"questions":{"q":{}}}`, status: 400},
		{name: "reject null without media", json: `{"state":null,"questions":{"q":{}}}`, status: 400},
		{name: "reject URL as spoken input", json: `{"state":"text","questions":{"q":{"instructions":{"type":"input_audio","input_audio":{"data":"file:///secret"}}}}}`, status: 400},
		{name: "reject more than eight attachments", json: `{"state":"text","files":[` + strings.Repeat(`"data:image/png;base64,iVBORw0KGgo=",`, 8) + `"data:image/png;base64,iVBORw0KGgo="],"questions":{"q":{}}}`, status: 413},
	}
	capabilities := map[string]string{"input:image": "true", "input:audio": "true", "input:video": "true"}
	for _, input := range inputs {
		t.Run(input.name, func(t *testing.T) {
			var request decisionRequest
			if err := json.Unmarshal([]byte(input.json), &request.fields); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(request.fields["questions"], &request.questions); err != nil {
				t.Fatal(err)
			}
			var status int
			if err := validateDecisionMedia(request, capabilities); err != nil {
				status = err.Status
			}
			if status != input.status {
				t.Fatalf("status = %d, want %d", status, input.status)
			}
		})
	}
}

func TestDecisionMediaBudgetAndCapabilityGuard(t *testing.T) {
	png := base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\n"))
	budget := decisionMediaBudget{capabilities: map[string]string{"input:text": "true"}}
	if err := budget.add("image/png", png); err == nil || err.Status != http.StatusBadRequest {
		t.Fatalf("image routing error = %v", err)
	}
	budget.capabilities["input:image"] = "true"
	budget.decodedBytes = maxDecisionMediaBytes - 7
	if err := budget.add("image/png", png); err == nil || err.Status != http.StatusRequestEntityTooLarge {
		t.Fatalf("image budget error = %v", err)
	}
}

func TestDecisionMediaAndStructuredJSONAreForwardedUnchanged(t *testing.T) {
	received := make(chan string, 1)
	upstream := decisionTestUpstream(t, received, "media")
	runner := decisionTestRunner("omni", "omni-model", upstream.URL)
	runner.Capabilities["input:audio"] = "true"
	server := newDecisionTestServer(t, RunnerSnapshotResponse{Runners: []RunnerSnapshot{runner}})
	body := `{"state":{"messages":[{"content":[{"type":"input_audio","input_audio":{"data":"UklGRgAAAABXQVZF","format":"wav"}}]}],"exact_numeric_value":9007199254740993},"model":"omni-model","questions":{"q":{"type":"noul","instructions":"Speech?"}}}`
	reply := sendDecisionTestRequest(server.Handler(), "/v1/systemone", body)
	if reply.Code != http.StatusOK {
		t.Fatalf("media request = %d %s", reply.Code, reply.Body.String())
	}
	if forwarded := <-received; forwarded != "media:"+body {
		t.Fatalf("media payload changed: %q", forwarded)
	}
}
