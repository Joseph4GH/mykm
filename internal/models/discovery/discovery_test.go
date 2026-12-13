package discovery

import (
	"strings"
	"testing"
)

func TestNormalizePlainOpenAIEntry(t *testing.T) {
	// A vanilla OpenAI /models entry carries nothing but an id; the caller
	// assigns the type it asked for.
	m, ok := normalize(map[string]any{"id": "gpt-4o-mini", "object": "model", "owned_by": "openai"})
	if !ok {
		t.Fatal("plain entry was dropped")
	}
	if m.ID != "gpt-4o-mini" || m.Name != "gpt-4o-mini" {
		t.Fatalf("id/name lost: %+v", m)
	}
	if m.Type != "" {
		t.Fatalf("plain entry must not invent a capability, got %q", m.Type)
	}
	if m.API != "" || m.Compat != nil || m.Reasoning {
		t.Fatalf("plain entry must not invent protocol facts: %+v", m)
	}
}

func TestNormalizeRichEntry(t *testing.T) {
	raw := map[string]any{
		"id":   "gpt-5.6-luna",
		"name": "GPT-5.6 Luna",
		"capabilities": map[string]any{
			"type": "chat",
			"limits": map[string]any{
				"max_context_window_tokens": float64(328000),
				"max_output_tokens":         float64(128000),
			},
			"supports": map[string]any{
				"vision":           true,
				"reasoning_effort": []any{"low", "medium", "HIGH"},
			},
		},
		"supported_endpoints": []any{"/responses"},
		"vendor":              "OpenAI",
		"policy":              map[string]any{"state": "enabled"},
		"preview":             true,
	}
	m, ok := normalize(raw)
	if !ok {
		t.Fatal("rich entry was dropped")
	}
	if m.Type != "chat" || m.Name != "GPT-5.6 Luna" || m.Vendor != "OpenAI" || !m.Preview {
		t.Fatalf("unexpected header fields: %+v", m)
	}
	if m.ContextWindow != 328000 || m.MaxOutputTokens != 128000 {
		t.Fatalf("limits lost: %+v", m)
	}
	if !m.Vision || !m.Reasoning {
		t.Fatalf("capability flags lost: %+v", m)
	}
	if len(m.ThinkingLevels) != 3 || m.ThinkingLevels[2] != "high" {
		t.Fatalf("thinking levels not normalized: %+v", m.ThinkingLevels)
	}
	// Responses-only entries must route through the Responses protocol.
	if m.API != "openai-responses" {
		t.Fatalf("expected responses protocol, got %q", m.API)
	}
	// The responses protocol carries its own reasoning knobs, so no
	// completions-shaped compat overlay is suggested.
	if m.Compat != nil {
		t.Fatalf("responses-only entry should not get a completions overlay: %+v", m.Compat)
	}
}

func TestNormalizeSuggestsEffortOverlayForChatCompletions(t *testing.T) {
	raw := map[string]any{
		"id": "claude-sonnet-5",
		"capabilities": map[string]any{
			"type":     "chat",
			"supports": map[string]any{"reasoning_effort": []any{"low", "medium"}},
		},
		"supported_endpoints": []any{"/chat/completions", "/v1/messages"},
	}
	m, ok := normalize(raw)
	if !ok {
		t.Fatal("entry dropped")
	}
	if m.API != "" {
		t.Fatalf("chat completions is the vendor default, want empty api, got %q", m.API)
	}
	if m.Compat == nil || m.Compat["thinking_format"] != "openai" ||
		m.Compat["supports_reasoning_effort"] != true {
		t.Fatalf("missing effort overlay: %+v", m.Compat)
	}
}

func TestNormalizeEmbeddingEntry(t *testing.T) {
	raw := map[string]any{
		"id": "text-embedding-3-small",
		"capabilities": map[string]any{
			"type":     "embeddings",
			"limits":   map[string]any{"max_inputs": float64(512)},
			"supports": map[string]any{"dimensions": true},
		},
	}
	m, ok := normalize(raw)
	if !ok {
		t.Fatal("embedding entry dropped")
	}
	if m.Type != "embedding" {
		t.Fatalf("want embedding, got %q", m.Type)
	}
	if m.Reasoning || m.Compat != nil {
		t.Fatalf("embeddings take no reasoning overlay: %+v", m)
	}
}

func TestNormalizeRejectsNonChatSurfaces(t *testing.T) {
	cases := []map[string]any{
		{"id": "gpt-6-luna-decisions", "capabilities": map[string]any{"type": "decisions"}},
		{"capabilities": map[string]any{"type": "chat"}}, // no id
	}
	for _, raw := range cases {
		if _, ok := normalize(raw); ok {
			t.Fatalf("expected drop for %+v", raw)
		}
	}
}

func TestNormalizeMarksDisabledPolicy(t *testing.T) {
	raw := map[string]any{
		"id":           "gpt-4o-legacy",
		"capabilities": map[string]any{"type": "chat"},
		"policy":       map[string]any{"state": "disabled"},
	}
	m, ok := normalize(raw)
	if !ok {
		t.Fatal("disabled entry should still normalize so the caller can count it")
	}
	if !m.Disabled {
		t.Fatal("policy.state=disabled must set Disabled")
	}
}

func TestParseAcceptsBareArray(t *testing.T) {
	entries, err := parse([]byte(`[{"id":"a"},{"id":"b"}]`))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("want 2 entries, got %d", len(entries))
	}
}

func TestProtocolFromEndpoints(t *testing.T) {
	cases := []struct {
		endpoints []string
		want      string
	}{
		{nil, ""},
		{[]string{"/chat/completions"}, "openai-completions"},
		{[]string{"/responses"}, "openai-responses"},
		{[]string{"/responses", "ws:/responses"}, "openai-responses"},
		{[]string{"/chat/completions", "/responses"}, "openai-completions"},
		{[]string{"/v1/systemone"}, ""},
	}
	for _, tc := range cases {
		if got := protocolFromEndpoints(tc.endpoints); got != tc.want {
			t.Errorf("protocolFromEndpoints(%v) = %q, want %q", tc.endpoints, got, tc.want)
		}
	}
}

func TestResponseErrorNamesTheCopilotCredentialKind(t *testing.T) {
	// Reproduced against api.githubcopilot.com: a classic ghp_ token gets this
	// 400 while the Copilot CLI's gho_ token gets 200 on the same host. The
	// error must say the token kind is wrong, otherwise it reads like a retry.
	err := responseError("https://api.githubcopilot.com/models", 400,
		`checking third-party user token: bad request: Personal Access Tokens are not supported for this endpoint`)
	if err == nil {
		t.Fatal("expected an error")
	}
	got := err.Error()
	if !strings.Contains(got, "Personal Access Tokens are not supported") {
		t.Fatalf("upstream message lost: %q", got)
	}
	if !strings.Contains(got, "copilot login") {
		t.Fatalf("missing actionable hint: %q", got)
	}
}

func TestResponseErrorLeavesOtherFailuresAlone(t *testing.T) {
	err := responseError("https://api.example.com/models", 401, `{"message":"invalid api key"}`)
	got := err.Error()
	if strings.Contains(got, "copilot login") {
		t.Fatalf("hint leaked into an unrelated vendor: %q", got)
	}
	if !strings.Contains(got, "returned 401") {
		t.Fatalf("status lost: %q", got)
	}
}
