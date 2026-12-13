// Package discovery lists what an upstream OpenAI-compatible endpoint currently
// serves, so the model editor can fill its picker from the vendor instead of a
// catalog snapshot.
//
// The plain OpenAI answer ({"data":[{"id":"gpt-4o","owned_by":"openai"}]}) says
// nothing about limits or protocol. Subscription facades (GitHub Copilot) and
// several gateways ship a richer entry:
//
//	{
//	  "id": "gpt-5.6-luna",
//	  "name": "GPT-5.6 Luna",
//	  "capabilities": {
//	    "type": "chat",
//	    "limits": {"max_context_window_tokens": 328000, "max_output_tokens": 128000},
//	    "supports": {"vision": true, "reasoning_effort": ["low","medium","high"]}
//	  },
//	  "supported_endpoints": ["/responses"],
//	  "policy": {"state": "enabled"}
//	}
//
// Everything here is optional and sniffed per entry, so one parser covers both
// shapes and a vendor that adds fields needs no code change: what is absent
// simply produces a bare model id the operator can configure by hand.
package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/providers"
)

// Model is one upstream model entry, normalized across vendor dialects.
type Model struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
	// Type is "chat" or "embedding" (the two families this API serves).
	Type            string `json:"type"`
	ContextWindow   int    `json:"context_window,omitempty"`
	MaxOutputTokens int    `json:"max_output_tokens,omitempty"`
	Dimension       int    `json:"dimension,omitempty"`
	Vision          bool   `json:"vision,omitempty"`
	Reasoning       bool   `json:"reasoning,omitempty"`
	// ThinkingLevels are the effort values the upstream accepts, lower-case
	// and in upstream order. Empty means the model takes no effort knob.
	ThinkingLevels []string `json:"thinking_levels,omitempty"`
	// API is the protocol this entry must be called with when it differs from
	// the vendor default ("" keeps the vendor default). Copilot's newest
	// families are /responses-only.
	API string `json:"api,omitempty"`
	// Compat is a suggested protocol overlay for the saved row: it is what the
	// upstream advertised, expressed in the row's `spec.compat` vocabulary. It
	// is a suggestion — the editor applies it only to fields the operator has
	// not set.
	Compat map[string]any `json:"compat,omitempty"`
	// Disabled marks an entry the upstream reports as unusable for this
	// account (Copilot policy.state = disabled); callers filter it out.
	Disabled bool `json:"disabled,omitempty"`
	// Vendor is the upstream brand ("OpenAI", "Anthropic", ...) when reported.
	Vendor string `json:"vendor,omitempty"`
	// Preview marks models the upstream flags as preview/experimental.
	Preview bool `json:"preview,omitempty"`
}

// Request describes one listing call.
type Request struct {
	BaseURL string
	APIKey  string
	Auth    providers.AuthStyle
	// Headers are the vendor's static headers (Copilot's editor identity).
	Headers map[string]string
	Timeout time.Duration
}

// MaxBody caps the response we are willing to parse. Copilot's /models is
// ~60 KB; 8 MB leaves room for gateways that inline long descriptions.
const MaxBody = 8 << 20

// DefaultTimeout bounds the whole call: listing is an interactive request.
const DefaultTimeout = 20 * time.Second

// List fetches and normalizes GET <BaseURL>/models.
func List(ctx context.Context, req Request) ([]Model, error) {
	base := strings.TrimSpace(req.BaseURL)
	if base == "" {
		return nil, fmt.Errorf("base URL is empty")
	}
	url := strings.TrimRight(base, "/") + "/models"

	timeout := req.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	httpReq.Header.Set("Accept", "application/json")
	applyHeaders(httpReq, req.Headers)
	applyAuth(httpReq, req.Auth, req.APIKey)

	resp, err := api.HTTPClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", url, err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxBody))
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, responseError(url, resp.StatusCode, snippet(body))
	}

	entries, err := parse(body)
	if err != nil {
		return nil, fmt.Errorf("parse response from %s: %w", url, err)
	}

	out := make([]Model, 0, len(entries))
	for _, raw := range entries {
		m, ok := normalize(raw)
		if !ok {
			continue
		}
		out = append(out, m)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("GET %s returned no models", url)
	}
	return out, nil
}

// applyAuth mirrors the vendor's credential placement, so listing fails with
// the same 401/403 the chat call would rather than looking like a network
// problem.
func applyAuth(req *http.Request, style providers.AuthStyle, key string) {
	if key == "" {
		return
	}
	switch style {
	case providers.AuthAPIKeyHeader:
		req.Header.Set("api-key", key)
	case providers.AuthXAPIKey:
		req.Header.Set("x-api-key", key)
	case providers.AuthGoogleAPIKey:
		req.Header.Set("x-goog-api-key", key)
	case providers.AuthNone:
	case providers.AuthSigned:
		// Signed vendors build their own request; listing is not supported.
	default:
		req.Header.Set("Authorization", "Bearer "+key)
	}
}

func applyHeaders(req *http.Request, headers map[string]string) {
	for k, v := range headers {
		if strings.EqualFold(k, "authorization") || k == "" || v == "" {
			continue
		}
		req.Header.Set(k, v)
	}
}

// parse accepts the OpenAI envelope, a bare array, and Copilot's `data` array
// with extra keys per item.
func parse(body []byte) ([]map[string]any, error) {
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		return nil, fmt.Errorf("empty body")
	}
	if strings.HasPrefix(trimmed, "[") {
		var arr []map[string]any
		if err := json.Unmarshal(body, &arr); err != nil {
			return nil, err
		}
		return arr, nil
	}
	var envelope struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, err
	}
	if envelope.Data == nil {
		return nil, fmt.Errorf("no data array")
	}
	return envelope.Data, nil
}

// normalize maps one upstream entry onto Model. ok is false for entries that
// cannot be addressed (no id) or that belong to a different surface
// (`decisions` and similar non-chat capabilities).
func normalize(raw map[string]any) (Model, bool) {
	id := strings.TrimSpace(stringAt(raw, "id"))
	if id == "" {
		return Model{}, false
	}
	m := Model{ID: id, Name: strings.TrimSpace(stringAt(raw, "name")), Vendor: stringAt(raw, "vendor")}
	if m.Name == "" {
		m.Name = id
	}
	if boolAt(raw, "preview") {
		m.Preview = true
	}

	caps := mapAt(raw, "capabilities")
	switch strings.ToLower(stringAt(caps, "type")) {
	case "chat", "chat_completions":
		m.Type = "chat"
	case "embeddings", "embedding":
		m.Type = "embedding"
	case "":
		// Plain OpenAI /models: shape tells nothing, caller assigns the type
		// it asked for.
	default:
		return Model{}, false
	}

	if limits := mapAt(caps, "limits"); limits != nil {
		m.ContextWindow = intAt(limits, "max_context_window_tokens")
		m.MaxOutputTokens = intAt(limits, "max_output_tokens")
		m.Dimension = intAt(limits, "dimension")
		if m.Dimension == 0 {
			m.Dimension = intAt(mapAt(caps, "supports"), "dimension")
		}
	}
	supports := mapAt(caps, "supports")
	if supports != nil {
		m.Vision = boolAt(supports, "vision")
		m.ThinkingLevels = stringSliceAt(supports, "reasoning_effort")
		m.Reasoning = len(m.ThinkingLevels) > 0
	}

	m.API = protocolFromEndpoints(stringSliceAt(raw, "supported_endpoints"))
	if m.API == string(api.APIOpenAICompletions) {
		// Chat Completions is the vendor default; leaving it empty keeps the
		// row free to follow a later vendor default change.
		m.API = ""
	}
	// Only the chat surface has a thinking knob worth pinning: the vendor
	// default is "no effort field" (gpt-4o rejects reasoning_effort), so a
	// model that advertises levels gets the OpenAI effort dialect written to
	// its row.
	if m.API == "" && m.Reasoning && m.Type == "chat" {
		m.Compat = map[string]any{
			"thinking_format":           string(api.ThinkingFormatOpenAI),
			"supports_reasoning_effort": true,
		}
	}

	if policy := mapAt(raw, "policy"); policy != nil {
		switch strings.ToLower(stringAt(policy, "state")) {
		case "disabled":
			m.Disabled = true
		}
	}
	return m, true
}

// protocolFromEndpoints picks the protocol the entry must be called with.
// A listener that advertises both keeps the vendor default.
func protocolFromEndpoints(endpoints []string) string {
	if len(endpoints) == 0 {
		return ""
	}
	hasCompletions, hasResponses := false, false
	for _, e := range endpoints {
		switch strings.ToLower(e) {
		case "/chat/completions":
			hasCompletions = true
		case "/responses":
			hasResponses = true
		}
	}
	if hasResponses && !hasCompletions {
		return string(api.APIOpenAIResponses)
	}
	if hasCompletions {
		return string(api.APIOpenAICompletions)
	}
	return ""
}

func snippet(body []byte) string {
	const limit = 240
	s := strings.TrimSpace(string(body))
	if len(s) > limit {
		return s[:limit] + "…"
	}
	return s
}

// responseError turns a non-200 answer into an actionable error. Copilot
// validates the credential kind before anything else, and its 400 for a
// personal access token reads like a transient problem — the fix is a
// different token, not a retry, so name the token it wants.
func responseError(url string, status int, msg string) error {
	if strings.Contains(msg, "Personal Access Tokens are not supported") {
		msg += " (this endpoint needs an OAuth user token from `copilot login`; " +
			"ghp_ and github_pat_ tokens are rejected)"
	}
	return fmt.Errorf("GET %s returned %d: %s", url, status, msg)
}

func mapAt(m map[string]any, key string) map[string]any {
	if m == nil {
		return nil
	}
	if v, ok := m[key].(map[string]any); ok {
		return v
	}
	return nil
}

func stringAt(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}

func boolAt(m map[string]any, key string) bool {
	if m == nil {
		return false
	}
	if v, ok := m[key].(bool); ok {
		return v
	}
	return false
}

func intAt(m map[string]any, key string) int {
	if m == nil {
		return 0
	}
	if v, ok := m[key].(float64); ok {
		return int(v)
	}
	return 0
}

func stringSliceAt(m map[string]any, key string) []string {
	if m == nil {
		return nil
	}
	raw, ok := m[key].([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
			out = append(out, strings.ToLower(strings.TrimSpace(s)))
		}
	}
	return out
}
