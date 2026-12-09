package jira

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

func cloudConfig(serverURL string) *types.DataSourceConfig {
	return &types.DataSourceConfig{
		Type: types.ConnectorTypeJira,
		Credentials: map[string]interface{}{
			"base_url":  serverURL,
			"username":  "engineer@honeywell.com",
			"api_token": "secret-token",
		},
		ResourceIDs: []string{"project:RDC"},
		Settings: map[string]interface{}{
			"content_kind": "requirement",
			"edition":      "cloud",
		},
	}
}

func TestParseConfigInfersCloudEditionAndIssueTypes(t *testing.T) {
	cfg, err := parseConfig(&types.DataSourceConfig{
		Type: types.ConnectorTypeJira,
		Credentials: map[string]interface{}{
			"base_url":  "honeywell.atlassian.net",
			"username":  "engineer@honeywell.com",
			"api_token": "token",
		},
		Settings: map[string]interface{}{"content_kind": "defect"},
	})
	if err != nil {
		t.Fatalf("parseConfig: %v", err)
	}
	if !cfg.cloud() {
		t.Fatalf("edition = %q, want cloud", cfg.edition)
	}
	if cfg.baseURL != "https://honeywell.atlassian.net" {
		t.Fatalf("baseURL = %q", cfg.baseURL)
	}
	if strings.Join(cfg.issueTypes, ",") != "Defect,Bug" {
		t.Fatalf("issueTypes = %v", cfg.issueTypes)
	}
	if cfg.useBearer {
		t.Fatal("cloud API token must use basic auth")
	}
	if got := cfg.jqlForProject("RDC"); !strings.Contains(got, `project = "RDC"`) ||
		!strings.Contains(got, `issuetype in ("Defect", "Bug")`) {
		t.Fatalf("jqlForProject = %q", got)
	}
}

func TestParseConfigAcceptsPATBearerToken(t *testing.T) {
	cfg, err := parseConfig(&types.DataSourceConfig{
		Type: types.ConnectorTypeJira,
		Credentials: map[string]interface{}{
			"base_url": "https://jira.honeywell.com",
			"token":    "pat-value",
		},
	})
	if err != nil {
		t.Fatalf("parseConfig: %v", err)
	}
	if !cfg.useBearer {
		t.Fatal("PAT token must use bearer auth")
	}
	if cfg.edition != editionServer {
		t.Fatalf("edition = %q, want server", cfg.edition)
	}
}

func TestParseConfigRequiresCredentials(t *testing.T) {
	if _, err := parseConfig(&types.DataSourceConfig{Type: types.ConnectorTypeJira}); err == nil {
		t.Fatal("expected base_url validation error")
	}
	if _, err := parseConfig(&types.DataSourceConfig{
		Type:        types.ConnectorTypeJira,
		Credentials: map[string]interface{}{"base_url": "https://honeywell.atlassian.net"},
	}); err == nil {
		t.Fatal("expected missing token validation error")
	}
}

func TestProjectKeyValidation(t *testing.T) {
	for _, raw := range []string{"RDC", "project:RDC", " RDC1 "} {
		if _, err := projectKey(raw); err != nil {
			t.Fatalf("projectKey(%q): %v", raw, err)
		}
	}
	for _, raw := range []string{"", "RDC AND 1=1", "project:", "R-DC"} {
		if _, err := projectKey(raw); err == nil {
			t.Fatalf("projectKey(%q) unexpectedly succeeded", raw)
		}
	}
}

func TestValidateAndListResources(t *testing.T) {
	t.Setenv("SSRF_WHITELIST", "127.0.0.1,::1,localhost")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, pass, ok := r.BasicAuth(); !ok || user != "engineer@honeywell.com" || pass != "secret-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/rest/api/3/myself":
			_ = json.NewEncoder(w).Encode(map[string]any{"accountId": "1", "displayName": "Engineer"})
		case "/rest/api/3/project/search":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"isLast": true,
				"values": []map[string]any{{"id": "10000", "key": "RDC", "name": "RDK Cloud"}},
			})
		case "/rest/api/3/project/RDC":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "10000", "key": "RDC", "name": "RDK Cloud"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	connector := NewConnector()
	config := cloudConfig(server.URL)
	if err := connector.Validate(context.Background(), config); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	resources, err := connector.ListResources(context.Background(), config, "")
	if err != nil {
		t.Fatalf("ListResources: %v", err)
	}
	if len(resources) != 1 || resources[0].ExternalID != "project:RDC" || resources[0].Name != "RDK Cloud" {
		t.Fatalf("unexpected resources: %+v", resources)
	}
}

const sampleIssueJSON = `{
  "issues": [
    {
      "id": "10101",
      "key": "RDC-101",
      "fields": {
        "summary": "Add gas detector calibration report",
        "issuetype": {"name": "Story"},
        "status": {"name": "In Progress"},
        "priority": {"name": "High"},
        "labels": ["kb", "report"],
        "components": [{"name": "Backend"}],
        "created": "2026-01-02T03:04:05.000+0000",
        "updated": "2026-02-03T04:05:06.000+0000",
        "assignee": {"displayName": "Alice"},
        "reporter": {"displayName": "Bob"},
        "description": {
          "type": "doc",
          "version": 1,
          "content": [
            {"type": "paragraph", "content": [
              {"type": "text", "text": "Users "},
              {"type": "text", "text": "must", "marks": [{"type": "strong"}]},
              {"type": "text", "text": " see calibration results."}
            ]},
            {"type": "bulletList", "content": [
              {"type": "listItem", "content": [{"type": "paragraph", "content": [{"type": "text", "text": "detector id"}]}]},
              {"type": "listItem", "content": [{"type": "paragraph", "content": [{"type": "text", "text": "calibration date"}]}]}
            ]}
          ]
        }
      }
    }
  ],
  "isLast": true
}`

func TestFetchAllRendersJiraIssueAsMarkdown(t *testing.T) {
	t.Setenv("SSRF_WHITELIST", "127.0.0.1,::1,localhost")
	var requestedJQL string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/api/3/search/jql":
			requestedJQL = r.URL.Query().Get("jql")
			_, _ = w.Write([]byte(sampleIssueJSON))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	items, err := NewConnector().FetchAll(context.Background(), cloudConfig(server.URL), []string{"project:RDC"})
	if err != nil {
		t.Fatalf("FetchAll: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("items = %d, want 1", len(items))
	}
	item := items[0]
	if item.ExternalID != "jira:RDC-101" {
		t.Fatalf("ExternalID = %q", item.ExternalID)
	}
	if item.SourceResourceID != "project:RDC" {
		t.Fatalf("SourceResourceID = %q", item.SourceResourceID)
	}
	if item.UpdatedAt.IsZero() {
		t.Fatal("UpdatedAt must be parsed from the issue")
	}
	if !strings.Contains(requestedJQL, `issuetype in ("Epic", "Story", "Requirement")`) {
		t.Fatalf("jql = %q", requestedJQL)
	}
	body := string(item.Content)
	for _, want := range []string{
		"# RDC-101 Add gas detector calibration report",
		"| 类型 | Story |",
		"| 状态 | In Progress |",
		"Users **must** see calibration results.",
		"- detector id",
		"## 描述",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("markdown missing %q:\n%s", want, body)
		}
	}
	if item.Metadata["issue_kind"] != contentKindRequirement {
		t.Fatalf("issue_kind = %q", item.Metadata["issue_kind"])
	}
	if !strings.HasSuffix(item.FileName, ".md") || strings.ContainsAny(item.FileName, `/\:`) {
		t.Fatalf("FileName = %q", item.FileName)
	}
}

func TestFetchIncrementalUsesCursorWindow(t *testing.T) {
	t.Setenv("SSRF_WHITELIST", "127.0.0.1,::1,localhost")
	var requestedJQL string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestedJQL = r.URL.Query().Get("jql")
		_, _ = w.Write([]byte(`{"issues":[],"isLast":true}`))
	}))
	defer server.Close()

	cursor := &types.SyncCursor{
		LastSyncTime: time.Now().Add(-time.Hour),
		ConnectorCursor: map[string]interface{}{
			"projects": map[string]interface{}{"RDC": "2026-01-01T00:00:00Z"},
		},
	}
	items, next, err := NewConnector().FetchIncremental(context.Background(), cloudConfig(server.URL), cursor)
	if err != nil {
		t.Fatalf("FetchIncremental: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("items = %d", len(items))
	}
	if !strings.Contains(requestedJQL, `updated >= "2025/12/31 23:58"`) {
		t.Fatalf("jql = %q", requestedJQL)
	}
	if next == nil || next.ConnectorCursor == nil {
		t.Fatal("expected next cursor")
	}
	projects, ok := next.ConnectorCursor["projects"].(map[string]interface{})
	if !ok || projects["RDC"] == nil {
		t.Fatalf("next cursor = %#v", next.ConnectorCursor)
	}
}

func TestRenderADFBlocksAndMarks(t *testing.T) {
	raw := json.RawMessage(`{
	  "type": "doc",
	  "content": [
	    {"type": "heading", "attrs": {"level": 2}, "content": [{"type": "text", "text": "Scope"}]},
	    {"type": "codeBlock", "attrs": {"language": "go"}, "content": [{"type": "text", "text": "fmt.Println(1)"}]},
	    {"type": "table", "content": [
	      {"type": "tableRow", "content": [
	        {"type": "tableHeader", "content": [{"type": "paragraph", "content": [{"type": "text", "text": "A"}]}]},
	        {"type": "tableHeader", "content": [{"type": "paragraph", "content": [{"type": "text", "text": "B"}]}]}
	      ]},
	      {"type": "tableRow", "content": [
	        {"type": "tableCell", "content": [{"type": "paragraph", "content": [{"type": "text", "text": "1"}]}]},
	        {"type": "tableCell", "content": [{"type": "paragraph", "content": [{"type": "text", "text": "2"}]}]}
	      ]}
	    ]},
	    {"type": "paragraph", "content": [
	      {"type": "text", "text": "see "},
	      {"type": "text", "text": "docs", "marks": [{"type": "link", "attrs": {"href": "https://example.com"}}]}
	    ]}
	  ]
	}`)
	got := renderADF(raw)
	for _, want := range []string{"## Scope", "```go\nfmt.Println(1)\n```", "| A | B |", "| 1 | 2 |", "[docs](https://example.com)"} {
		if !strings.Contains(got, want) {
			t.Fatalf("renderADF missing %q:\n%s", want, got)
		}
	}
}

func TestRenderADFAcceptsWikiMarkupString(t *testing.T) {
	got := renderADF(json.RawMessage(`"h2. Legacy\n\nServer description"`))
	if got != "h2. Legacy\n\nServer description" {
		t.Fatalf("renderADF = %q", got)
	}
}

func TestSanitizeFileName(t *testing.T) {
	got := sanitizeFileName(`RDC-1 Fix a/b: "widget"`)
	if strings.ContainsAny(got, `/\:"`) {
		t.Fatalf("sanitizeFileName = %q", got)
	}
	if got == "" {
		t.Fatal("sanitizeFileName returned empty")
	}
	long := sanitizeFileName(strings.Repeat("x", 400))
	if len([]rune(long)) > fileNameMaxRunes {
		t.Fatalf("name not truncated: %d runes", len([]rune(long)))
	}
}
