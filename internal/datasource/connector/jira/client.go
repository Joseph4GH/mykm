package jira

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/datasource"
)

const (
	maxJSONResponseBytes  int64 = 20 << 20
	requestAttempts             = 4
	maxErrorResponseRunes       = 800
	maxRetryDelay               = 30 * time.Second
	maxPaginationHops           = 200
	commentPageSize             = 100
	maxCommentsPerIssue         = 300
)

type apiError struct {
	endpoint string
	status   int
	excerpt  string
}

func (e *apiError) Error() string {
	if e.excerpt == "" {
		return fmt.Sprintf("jira API %s: status %d", e.endpoint, e.status)
	}
	return fmt.Sprintf("jira API %s: status %d body=%q", e.endpoint, e.status, e.excerpt)
}

type client struct {
	cfg  config
	http *http.Client
	// legacySearch is set once the enhanced search endpoint answers 404/410/400
	// so subsequent pages do not pay for the failed probe again.
	legacySearch bool
}

func newClient(cfg config) (*client, error) {
	if err := datasource.ValidateConnectorBaseURL(cfg.baseURL); err != nil {
		return nil, err
	}
	return &client{cfg: cfg, http: datasource.NewConnectorHTTPClient(60 * time.Second)}, nil
}

func (c *client) authenticate(req *http.Request) {
	if c.cfg.useBearer {
		req.Header.Set("Authorization", "Bearer "+c.cfg.secret)
		return
	}
	req.SetBasicAuth(c.cfg.username, c.cfg.secret)
}

func (c *client) apiPath(path string) string {
	return "/rest/api/" + c.cfg.apiVersion() + path
}

func (c *client) get(ctx context.Context, path string, query url.Values, output interface{}) error {
	endpoint := c.apiPath(path)
	fullURL := c.cfg.baseURL + endpoint
	if len(query) > 0 {
		fullURL += "?" + query.Encode()
	}
	for attempt := 0; attempt < requestAttempts; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, fullURL, nil)
		if err != nil {
			return err
		}
		c.authenticate(req)
		req.Header.Set("Accept", "application/json")
		resp, err := c.http.Do(req)
		if err == nil {
			body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxJSONResponseBytes+1))
			_ = resp.Body.Close()
			if readErr != nil {
				return readErr
			}
			if int64(len(body)) > maxJSONResponseBytes {
				return fmt.Errorf("jira response exceeds %d MiB limit", maxJSONResponseBytes>>20)
			}
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				if output == nil {
					return nil
				}
				if err := json.Unmarshal(body, output); err != nil {
					return fmt.Errorf("decode jira response %s: %w", endpoint, err)
				}
				return nil
			}
			if resp.StatusCode != http.StatusTooManyRequests && resp.StatusCode < 500 {
				return &apiError{endpoint: endpoint, status: resp.StatusCode, excerpt: responseExcerpt(body)}
			}
			if attempt == requestAttempts-1 {
				return &apiError{endpoint: endpoint, status: resp.StatusCode}
			}
			if err = waitRetry(ctx, resp.Header.Get("Retry-After"), attempt); err != nil {
				return err
			}
			continue
		}
		if attempt == requestAttempts-1 {
			return fmt.Errorf("jira API %s: %w", endpoint, err)
		}
		if err = waitRetry(ctx, "", attempt); err != nil {
			return err
		}
	}
	return fmt.Errorf("jira API %s: retry exhausted", endpoint)
}

func responseExcerpt(body []byte) string {
	value := []rune(strings.TrimSpace(string(body)))
	if len(value) <= maxErrorResponseRunes {
		return string(value)
	}
	return string(value[:maxErrorResponseRunes]) + "..."
}

func waitRetry(ctx context.Context, retryAfter string, attempt int) error {
	backoff := time.Duration(1<<attempt)*time.Second + time.Duration(time.Now().UnixNano()%250)*time.Millisecond
	if backoff > maxRetryDelay {
		backoff = maxRetryDelay
	}
	if secs, err := strconv.Atoi(retryAfter); err == nil && secs > 0 {
		backoff = time.Duration(secs) * time.Second
		if backoff > maxRetryDelay {
			backoff = maxRetryDelay
		}
	} else if t, err := http.ParseTime(retryAfter); err == nil {
		if until := time.Until(t); until > 0 && until < maxRetryDelay {
			backoff = until
		}
	}
	if backoff <= 0 {
		backoff = 100 * time.Millisecond
	}
	timer := time.NewTimer(backoff)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// ping verifies the credentials by reading the authenticated account.
func (c *client) ping(ctx context.Context) error {
	var myself struct {
		AccountID   string `json:"accountId"`
		Name        string `json:"name"`
		DisplayName string `json:"displayName"`
		Email       string `json:"emailAddress"`
	}
	if err := c.get(ctx, "/myself", nil, &myself); err != nil {
		return err
	}
	return nil
}

type project struct {
	ID             string `json:"id"`
	Key            string `json:"key"`
	Name           string `json:"name"`
	ProjectTypeKey string `json:"projectTypeKey"`
	Simplified     bool   `json:"simplified"`
}

type projectSearchResponse struct {
	Values  []project `json:"values"`
	IsLast  bool      `json:"isLast"`
	Total   int       `json:"total"`
	StartAt int       `json:"startAt"`
}

// projects enumerates the projects visible to the token.
func (c *client) projects(ctx context.Context) ([]project, error) {
	out := make([]project, 0, 64)
	seen := make(map[string]bool)
	startAt := 0
	for hop := 0; hop < maxPaginationHops; hop++ {
		query := url.Values{}
		query.Set("startAt", strconv.Itoa(startAt))
		query.Set("maxResults", "50")
		query.Set("expand", "description")
		var page projectSearchResponse
		err := c.get(ctx, "/project/search", query, &page)
		if err != nil {
			var apiErr *apiError
			if errors.As(err, &apiErr) && (apiErr.status == http.StatusNotFound || apiErr.status == http.StatusBadRequest) {
				return c.legacyProjects(ctx)
			}
			return nil, err
		}
		for _, p := range page.Values {
			if p.Key == "" || seen[p.Key] {
				continue
			}
			seen[p.Key] = true
			out = append(out, p)
			if len(out) >= maxProjectScan {
				return out, nil
			}
		}
		if page.IsLast || len(page.Values) == 0 {
			return out, nil
		}
		startAt += len(page.Values)
		if page.Total > 0 && startAt >= page.Total {
			return out, nil
		}
	}
	return out, nil
}

// legacyProjects serves older Data Center releases without /project/search.
func (c *client) legacyProjects(ctx context.Context) ([]project, error) {
	var list []project
	if err := c.get(ctx, "/project", nil, &list); err != nil {
		return nil, err
	}
	if len(list) > maxProjectScan {
		list = list[:maxProjectScan]
	}
	return list, nil
}

// projectByKey resolves a single project, used to validate a saved selection.
func (c *client) projectByKey(ctx context.Context, key string) (*project, error) {
	var p project
	if err := c.get(ctx, "/project/"+url.PathEscape(key), nil, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

type issue struct {
	ID     string                     `json:"id"`
	Key    string                     `json:"key"`
	Self   string                     `json:"self"`
	Fields map[string]json.RawMessage `json:"fields"`
}

type searchResponse struct {
	Issues        []issue `json:"issues"`
	NextPageToken string  `json:"nextPageToken"`
	IsLast        bool    `json:"isLast"`
	Total         int     `json:"total"`
	StartAt       int     `json:"startAt"`
	MaxResults    int     `json:"maxResults"`
}

// searchFields lists the issue fields requested for every document. Extra
// custom fields can be appended through settings.extra_fields.
func (c *client) searchFields() string {
	fields := []string{
		"summary", "description", "issuetype", "status", "priority", "labels",
		"components", "created", "updated", "duedate", "resolution",
		"resolutiondate", "reporter", "assignee", "parent", "fixVersions",
		"environment", "issuelinks",
	}
	fields = append(fields, c.cfg.extraFields...)
	return strings.Join(fields, ",")
}

// searchIssues walks every page of one JQL query.
func (c *client) searchIssues(ctx context.Context, jql string) ([]issue, error) {
	if c.cfg.cloud() && !c.legacySearch {
		issues, err := c.enhancedSearch(ctx, jql)
		if err == nil {
			return issues, nil
		}
		var apiErr *apiError
		if !errors.As(err, &apiErr) || (apiErr.status != http.StatusNotFound && apiErr.status != http.StatusBadRequest && apiErr.status != http.StatusGone) {
			return nil, err
		}
		// Cloud tenants migrated to the token-paginated endpoint; anything else
		// falls back to the legacy startAt paging for older deployments.
		c.legacySearch = true
	}
	return c.legacySearchIssues(ctx, jql)
}

// enhancedSearch uses /search/jql (token pagination) available on Jira Cloud.
func (c *client) enhancedSearch(ctx context.Context, jql string) ([]issue, error) {
	out := make([]issue, 0, 128)
	token := ""
	for hop := 0; hop < maxPaginationHops; hop++ {
		query := url.Values{}
		query.Set("jql", jql)
		query.Set("maxResults", strconv.Itoa(pageSize))
		query.Set("fields", c.searchFields())
		if token != "" {
			query.Set("nextPageToken", token)
		}
		var page searchResponse
		if err := c.get(ctx, "/search/jql", query, &page); err != nil {
			return nil, err
		}
		out = append(out, page.Issues...)
		if page.IsLast || page.NextPageToken == "" || len(page.Issues) == 0 {
			return c.capIssues(out), nil
		}
		if len(out) >= maxIssuesPerJQL {
			return c.capIssues(out), nil
		}
		token = page.NextPageToken
	}
	return c.capIssues(out), nil
}

// legacySearchIssues uses /search with startAt paging (Data Center and legacy
// Cloud tenants).
func (c *client) legacySearchIssues(ctx context.Context, jql string) ([]issue, error) {
	out := make([]issue, 0, 128)
	startAt := 0
	for hop := 0; hop < maxPaginationHops; hop++ {
		query := url.Values{}
		query.Set("jql", jql)
		query.Set("startAt", strconv.Itoa(startAt))
		query.Set("maxResults", strconv.Itoa(pageSize))
		query.Set("fields", c.searchFields())
		var page searchResponse
		if err := c.get(ctx, "/search", query, &page); err != nil {
			return nil, err
		}
		out = append(out, page.Issues...)
		if len(page.Issues) < pageSize {
			return c.capIssues(out), nil
		}
		if page.Total > 0 && startAt+len(page.Issues) >= page.Total {
			return c.capIssues(out), nil
		}
		if len(out) >= maxIssuesPerJQL {
			return c.capIssues(out), nil
		}
		startAt += len(page.Issues)
	}
	return c.capIssues(out), nil
}

func (c *client) capIssues(issues []issue) []issue {
	if len(issues) > maxIssuesPerJQL {
		return issues[:maxIssuesPerJQL]
	}
	return issues
}

type comment struct {
	Author  person `json:"author"`
	Body    any    `json:"body"`
	Created string `json:"created"`
}

type person struct {
	DisplayName string `json:"displayName"`
	Email       string `json:"emailAddress"`
	AccountID   string `json:"accountId"`
	Name        string `json:"name"`
}

type commentPage struct {
	Comments []comment `json:"comments"`
	Total    int       `json:"total"`
	StartAt  int       `json:"startAt"`
}

// comments returns the issue discussion, oldest first.
func (c *client) comments(ctx context.Context, key string) ([]comment, error) {
	out := make([]comment, 0, 16)
	startAt := 0
	for hop := 0; hop < maxPaginationHops; hop++ {
		query := url.Values{}
		query.Set("startAt", strconv.Itoa(startAt))
		query.Set("maxResults", strconv.Itoa(commentPageSize))
		query.Set("orderBy", "created")
		var page commentPage
		if err := c.get(ctx, "/issue/"+url.PathEscape(key)+"/comment", query, &page); err != nil {
			return nil, err
		}
		out = append(out, page.Comments...)
		if len(page.Comments) == 0 || len(page.Comments) < commentPageSize || len(out) >= maxCommentsPerIssue {
			break
		}
		startAt += len(page.Comments)
	}
	if len(out) > maxCommentsPerIssue {
		out = out[:maxCommentsPerIssue]
	}
	return out, nil
}
