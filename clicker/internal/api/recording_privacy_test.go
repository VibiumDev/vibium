package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestRecordingCredentialRedaction(t *testing.T) {
	var event map[string]interface{}
	raw := `{"type":"resource-snapshot","snapshot":{"request":{"url":"https://user:URL-PASSWORD@example.com/api?token=QUERY-SECRET&item=1","headers":[{"name":"Authorization","value":"AUTH-SECRET"},{"name":"X-API-Key","value":{"type":"string","value":"KEY-SECRET"}},{"name":"Accept","value":"application/json"}],"cookies":[{"name":"session","value":{"type":"string","value":"COOKIE-SECRET"}}],"queryString":[{"name":"token","value":"QUERY-SECRET"}]},"response":{"headers":[{"name":"Set-Cookie","value":"RESPONSE-SECRET"}]},"html":["INPUT",{"type":"password","value":"DOM-SECRET","__playwright_value_":"LIVE-SECRET"}],"password":"PARAM-SECRET"}}`
	if err := json.Unmarshal([]byte(raw), &event); err != nil {
		t.Fatal(err)
	}
	data, err := marshalRecordingEvent(event)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"URL-PASSWORD", "QUERY-SECRET", "AUTH-SECRET", "KEY-SECRET", "COOKIE-SECRET", "RESPONSE-SECRET", "DOM-SECRET", "LIVE-SECRET", "PARAM-SECRET"} {
		if strings.Contains(string(data), secret) {
			t.Errorf("credential leaked: %s", secret)
		}
	}
	var decoded map[string]interface{}
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "application/json") || !strings.Contains(string(data), "item=1") {
		t.Fatal("removed useful evidence")
	}
	original, _ := json.Marshal(event)
	if !strings.Contains(string(original), "AUTH-SECRET") {
		t.Fatal("mutated original event")
	}
}

func TestRecordingRedactsEarlierObservationsAndOmitsSensitiveVisuals(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "PROVIDER-KEY-SENTINEL")
	t.Setenv("XAI_API_KEY", "XAI-KEY-SENTINEL")
	t.Setenv("ANTHROPIC_API_KEY", "ANTHROPIC-KEY-SENTINEL")
	t.Setenv("GOOGLE_API_KEY", "GOOGLE-KEY-SENTINEL")
	t.Setenv("GEMINI_API_KEY", "GEMINI-KEY-SENTINEL")
	r := NewRecorder()
	r.Start(RecordingStartOptions{}, nil)
	r.RegisterSecret("PASSWORD-SENTINEL")
	r.mu.Lock()
	r.events = append(r.events,
		recordEvent{"type": "before", "callId": "call@1", "method": "vibium:element.fill", "params": map[string]interface{}{"value": "PASSWORD-SENTINEL"}},
		recordEvent{"type": "after", "callId": "call@1", "result": map[string]interface{}{"status": "passed", "observation": "PASSWORD-SENTINEL and PROVIDER-KEY-SENTINEL and XAI-KEY-SENTINEL and ANTHROPIC-KEY-SENTINEL and GOOGLE-KEY-SENTINEL and GEMINI-KEY-SENTINEL and LATE-HEADER-SECRET"}},
	)
	r.network = append(r.network, recordEvent{"type": "resource-snapshot", "snapshot": map[string]interface{}{"request": map[string]interface{}{"headers": []interface{}{map[string]interface{}{"name": "X-API-Key", "value": "LATE-HEADER-SECRET"}}}}})
	r.omitVisuals = true
	r.mu.Unlock()
	r.AddScreenshot([]byte("SECRET-IMAGE"), "page", 1, 1, time.Now())
	r.AddFrameSnapshot("call@1", "after", "page", "https://example.test", "html", []interface{}{"HTML", map[string]interface{}{}, "SECRET-DOM"}, nil, nil)
	data, err := r.Stop()
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range z.File {
		if strings.HasPrefix(file.Name, "resources/") || strings.HasPrefix(file.Name, "video/") {
			t.Fatal("sensitive visual resource exported")
		}
		reader, _ := file.Open()
		contents, _ := io.ReadAll(reader)
		reader.Close()
		for _, secret := range []string{"PASSWORD-SENTINEL", "PROVIDER-KEY-SENTINEL", "XAI-KEY-SENTINEL", "ANTHROPIC-KEY-SENTINEL", "GOOGLE-KEY-SENTINEL", "GEMINI-KEY-SENTINEL", "LATE-HEADER-SECRET", "SECRET-IMAGE", "SECRET-DOM"} {
			if bytes.Contains(contents, []byte(secret)) {
				t.Fatalf("%s leaked %s", file.Name, secret)
			}
		}
		if file.Name == "trace.trace" && (!bytes.Contains(contents, []byte("vibiumPrivacy")) || !bytes.Contains(contents, []byte(`"status":"passed"`))) {
			t.Fatal("lost privacy marker or result schema")
		}
	}
}

// Field names a defensive pass found missing from the redaction list: a page
// or endpoint using these names leaked the value into the exported trace.
func TestSecretFieldCoversCommonCredentialNames(t *testing.T) {
	secret := []string{
		"secret", "SECRET", "Bearer", "csrf", "csrf_token", "X-CSRF-Token",
		"X-XSRF-TOKEN", "sessionid", "session_id", "session_token",
		"session-key", "auth_token", "private_key",
	}
	for _, name := range secret {
		if !secretField(name) {
			t.Errorf("secretField(%q) = false, want true", name)
		}
	}

	// Ordinary fields must stay readable or traces lose their value.
	plain := []string{"session", "user", "id", "content-type", "accept", "name", "value"}
	for _, name := range plain {
		if secretField(name) {
			t.Errorf("secretField(%q) = true, want false", name)
		}
	}
}

// Console text in the verifier payload leaves the machine, so a page that
// logs a captured credential must have it masked there too, not only in the
// written trace (#746).
func TestBrowserObservationsRedactKnownSecretsInConsoleText(t *testing.T) {
	rec := NewRecorder()
	rec.RegisterSecret("tok-9f8e7d6c5b4a")
	rec.events = append(rec.events, recordEvent{
		"method": "log.entryAdded",
		"time":   1.0,
		"params": map[string]interface{}{
			"source": map[string]interface{}{"context": "page-1"},
			"level":  "info",
			"type":   "console",
			"text":   "auth ok with tok-9f8e7d6c5b4a",
		},
	})

	obs := rec.BrowserObservations("console", "page-1")
	if len(obs) != 1 {
		t.Fatalf("expected one console observation, got %d", len(obs))
	}
	text, _ := obs[0]["text"].(string)
	if strings.Contains(text, "tok-9f8e7d6c5b4a") {
		t.Fatalf("console observation leaks a registered secret: %q", text)
	}
	if !strings.Contains(text, "[REDACTED]") {
		t.Fatalf("console observation lost its text instead of masking it: %q", text)
	}
}

// Credential headers and query names that cloud and forge APIs use. A page
// that calls one of these APIs must not leave the value in the exported trace.
func TestRecordingRedactsVendorCredentialNames(t *testing.T) {
	names := []string{
		"X-Goog-Api-Key", "X-Auth-Token", "X-Amz-Security-Token",
		"X-Access-Token", "x-functions-key", "Private-Token",
		"X-GitHub-Token", "api_secret", "X-Amz-Signature",
	}
	headers := make([]interface{}, 0, len(names)+1)
	query := url.Values{"item": {"1"}}
	for i, name := range names {
		if !secretField(name) {
			t.Errorf("secretField(%q) = false, want true", name)
		}
		headers = append(headers, map[string]interface{}{"name": name, "value": fmt.Sprintf("HEADER-SENTINEL-%d", i)})
		query.Set(name, fmt.Sprintf("QUERY-SENTINEL-%d", i))
	}
	headers = append(headers, map[string]interface{}{"name": "X-Amz-Date", "value": "20260101T000000Z"})
	event := map[string]interface{}{"type": "resource-snapshot", "snapshot": map[string]interface{}{"request": map[string]interface{}{
		"url":     "https://example.com/object?" + query.Encode(),
		"headers": headers,
	}}}
	data, err := marshalRecordingEvent(event)
	if err != nil {
		t.Fatal(err)
	}
	for i, name := range names {
		for _, kind := range []string{"HEADER", "QUERY"} {
			if strings.Contains(string(data), fmt.Sprintf("%s-SENTINEL-%d", kind, i)) {
				t.Errorf("%s leaked as a %s value", name, strings.ToLower(kind))
			}
		}
	}
	if !strings.Contains(string(data), "20260101T000000Z") || !strings.Contains(string(data), "item=1") {
		t.Fatal("removed useful evidence")
	}

	// Names that only look like the ones above must stay readable.
	plain := []string{
		"X-Amz-Date", "X-Amz-Algorithm", "X-Amz-Credential", "X-Amz-SignedHeaders",
		"X-Goog-Api-Client", "X-GitHub-Event", "X-GitHub-Delivery", "X-Request-Id",
	}
	for _, name := range plain {
		if secretField(name) {
			t.Errorf("secretField(%q) = true, want false", name)
		}
	}
}
