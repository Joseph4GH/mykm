// Package jira imports Jira Cloud / Data Center projects (Epic, Story and
// Defect issues) as Markdown documents.
package jira

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/Tencent/WeKnora/internal/datasource"
	"github.com/Tencent/WeKnora/internal/types"
)

const (
	editionCloud  = "cloud"
	editionServer = "server"

	// contentKind* mirror the values the data source editor writes into
	// settings.content_kind. "requirement" and "defect" are the two buckets the
	// Honeywell integration exposes; "all" keeps the legacy behaviour of
	// importing every configured issue type.
	contentKindRequirement = "requirement"
	contentKindDefect      = "defect"
	contentKindAll         = "all"

	defaultIssueTypesRequirement = "Epic,Story"
	defaultIssueTypesDefect      = "Defect,Bug"

	// maxIssuesPerJQL bounds one project's traversal so a runaway JQL cannot
	// pull an unbounded number of issues into a single KB ingest.
	maxIssuesPerJQL = 5000
	pageSize        = 100
	// maxProjectScan bounds project enumeration for pickers.
	maxProjectScan = 2000
)

// requirementIssueTypes and defectIssueTypes are Honeywell-flavoured defaults:
// the tenant tracks bugs as the "Defect" issue type, with "Bug" kept for
// projects that still use the Jira standard type.
var (
	requirementIssueTypes = []string{"Epic", "Story", "Requirement"}
	defectIssueTypes      = []string{"Defect", "Bug"}
)

// projectKeyPattern keeps project keys safe to interpolate into JQL.
var projectKeyPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*$`)

type config struct {
	edition         string
	baseURL         string
	username        string
	secret          string
	useBearer       bool
	contentKind     string
	issueTypes      []string
	extraJQL        string
	extraFields     []string
	includeComments bool
}

func (c config) cloud() bool { return c.edition == editionCloud }

// apiVersion returns the REST API version segment to use. Cloud exposes the
// richest field set on v3 (Atlassian Document Format descriptions); Data Center
// keeps v2, where descriptions are wiki markup strings.
func (c config) apiVersion() string {
	if c.cloud() {
		return "3"
	}
	return "2"
}

func configValue(ds *types.DataSourceConfig, name string) string {
	if ds == nil {
		return ""
	}
	if v, ok := ds.Credentials[name].(string); ok {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	if v, ok := ds.Settings[name].(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

func settingStringList(ds *types.DataSourceConfig, name string) []string {
	if ds == nil {
		return nil
	}
	raw, ok := ds.Settings[name]
	if !ok || raw == nil {
		return nil
	}
	var values []string
	switch typed := raw.(type) {
	case []string:
		values = typed
	case []interface{}:
		for _, item := range typed {
			if s, ok := item.(string); ok {
				values = append(values, s)
			}
		}
	case string:
		values = strings.FieldsFunc(typed, func(r rune) bool { return r == ',' || r == ';' || r == '\n' })
	}
	out := make([]string, 0, len(values))
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func settingBool(ds *types.DataSourceConfig, name string) bool {
	if ds == nil {
		return false
	}
	switch typed := ds.Settings[name].(type) {
	case bool:
		return typed
	case string:
		return strings.EqualFold(strings.TrimSpace(typed), "true")
	}
	return false
}

// parseConfig validates the credentials/settings of a Jira data source. It does
// not touch the network, so it is safe to call during persistence validation.
func parseConfig(ds *types.DataSourceConfig) (config, error) {
	if ds == nil {
		return config{}, datasource.ErrInvalidConfig
	}

	cfg := config{
		edition:     strings.ToLower(configValue(ds, "edition")),
		baseURL:     strings.TrimRight(configValue(ds, "base_url"), "/"),
		username:    configValue(ds, "username"),
		contentKind: strings.ToLower(configValue(ds, "content_kind")),
		extraJQL:    configValue(ds, "jql"),
	}
	if cfg.baseURL == "" {
		return config{}, fmt.Errorf("%w: base_url is required", datasource.ErrInvalidCredentials)
	}
	normalized, err := normalizeBaseURL(cfg.baseURL)
	if err != nil {
		return config{}, err
	}
	cfg.baseURL = normalized
	if cfg.edition == "" {
		if isAtlassianCloudHost(normalized) {
			cfg.edition = editionCloud
		} else {
			cfg.edition = editionServer
		}
	}
	if cfg.edition != editionCloud && cfg.edition != editionServer {
		return config{}, fmt.Errorf("%w: unsupported edition %q", datasource.ErrInvalidCredentials, cfg.edition)
	}

	// PAT (token) is sent as a bearer credential; a Cloud API token pairs with
	// the account e-mail through basic auth. Accepting both keeps one form for
	// both Atlassian deployment models.
	if token := configValue(ds, "token"); token != "" {
		cfg.secret = token
		cfg.useBearer = true
	} else {
		cfg.secret = configValue(ds, "api_token")
		if cfg.secret == "" {
			cfg.secret = configValue(ds, "pat")
		}
	}
	if cfg.secret == "" {
		return config{}, fmt.Errorf("%w: access token is required", datasource.ErrInvalidCredentials)
	}
	if !cfg.useBearer && cfg.username == "" {
		return config{}, fmt.Errorf("%w: username (e-mail) is required with an API token", datasource.ErrInvalidCredentials)
	}

	switch cfg.contentKind {
	case "":
		cfg.contentKind = contentKindAll
	case contentKindRequirement, contentKindDefect, contentKindAll:
	default:
		return config{}, fmt.Errorf("%w: unsupported content_kind %q", datasource.ErrInvalidConfig, cfg.contentKind)
	}

	cfg.issueTypes = settingStringList(ds, "issue_types")
	if len(cfg.issueTypes) == 0 {
		switch cfg.contentKind {
		case contentKindRequirement:
			cfg.issueTypes = append([]string(nil), requirementIssueTypes...)
		case contentKindDefect:
			cfg.issueTypes = append([]string(nil), defectIssueTypes...)
		default:
			cfg.issueTypes = append(append([]string(nil), requirementIssueTypes...), defectIssueTypes...)
		}
	}
	cfg.extraFields = settingStringList(ds, "extra_fields")
	cfg.includeComments = settingBool(ds, "include_comments")
	return cfg, nil
}

func normalizeBaseURL(raw string) (string, error) {
	raw = strings.TrimSpace(strings.TrimRight(raw, "/"))
	if raw == "" {
		return "", fmt.Errorf("%w: base_url is required", datasource.ErrInvalidCredentials)
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || parsed.Scheme == "" {
		return "", fmt.Errorf("%w: invalid base_url", datasource.ErrInvalidCredentials)
	}
	return strings.TrimRight(parsed.String(), "/"), nil
}

func isAtlassianCloudHost(rawURL string) bool {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	return host == "atlassian.net" || strings.HasSuffix(host, ".atlassian.net")
}

// projectKey normalizes and validates one persisted resource ID (a Jira
// project key, optionally prefixed with "project:").
func projectKey(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	value = strings.TrimPrefix(value, "project:")
	value = strings.TrimSpace(value)
	if !projectKeyPattern.MatchString(value) {
		return "", fmt.Errorf("%w: invalid Jira project key %q", datasource.ErrInvalidConfig, raw)
	}
	return value, nil
}

// resourceID renders the canonical persisted form of a project selection.
func resourceID(key string) string { return "project:" + key }

func (c config) jqlForProject(key string) string {
	quoted := make([]string, 0, len(c.issueTypes))
	for _, issueType := range c.issueTypes {
		quoted = append(quoted, fmt.Sprintf("%q", issueType))
	}
	jql := fmt.Sprintf("project = %q AND issuetype in (%s)", key, strings.Join(quoted, ", "))
	if strings.TrimSpace(c.extraJQL) != "" {
		jql += " AND (" + strings.TrimSpace(c.extraJQL) + ")"
	}
	return jql + " ORDER BY updated ASC"
}

// issueKind maps an issue type name onto the requirement/defect buckets used
// for document metadata.
func issueKind(issueType string) string {
	lower := strings.ToLower(strings.TrimSpace(issueType))
	for _, name := range defectIssueTypes {
		if strings.ToLower(name) == lower {
			return contentKindDefect
		}
	}
	return contentKindRequirement
}
