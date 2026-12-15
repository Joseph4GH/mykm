package jira

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/datasource"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

var _ datasource.Connector = (*Connector)(nil)

// Connector implements datasource.Connector for Jira Cloud / Data Center.
// One data source imports the issues of one or more projects; settings
// content_kind narrows that to requirements (Epic/Story) or defects
// (Defect/Bug).
type Connector struct {
	newClient func(config) (*client, error)
}

// NewConnector creates a stateless Jira connector.
func NewConnector() *Connector { return &Connector{newClient: newClient} }

// Type returns the connector type identifier.
func (*Connector) Type() string { return types.ConnectorTypeJira }

func (c *Connector) configured(ds *types.DataSourceConfig) (*client, config, error) {
	cfg, err := parseConfig(ds)
	if err != nil {
		return nil, config{}, err
	}
	factory := c.newClient
	if factory == nil {
		factory = newClient
	}
	cli, err := factory(cfg)
	if err != nil {
		return nil, config{}, err
	}
	return cli, cfg, nil
}

// Validate checks credentials against /myself and, when a selection is already
// present, that every selected project is reachable.
func (c *Connector) Validate(ctx context.Context, ds *types.DataSourceConfig) error {
	cli, _, err := c.configured(ds)
	if err != nil {
		return err
	}
	if err := cli.ping(ctx); err != nil {
		return err
	}
	for _, raw := range ds.ResourceIDs {
		key, err := projectKey(raw)
		if err != nil {
			return err
		}
		if _, err := cli.projectByKey(ctx, key); err != nil {
			return fmt.Errorf("jira project %s: %w", key, err)
		}
	}
	return nil
}

// ListResources exposes the project list (the "space" level in Jira terms). The
// issue-type / content-kind choice is a settings field, so projects are leaves.
func (c *Connector) ListResources(
	ctx context.Context, ds *types.DataSourceConfig, parentID string,
) ([]types.Resource, error) {
	if parentID != "" {
		return []types.Resource{}, nil
	}
	cli, _, err := c.configured(ds)
	if err != nil {
		return nil, err
	}
	projects, err := cli.projects(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]types.Resource, 0, len(projects))
	for _, p := range projects {
		if p.Key == "" {
			continue
		}
		out = append(out, types.Resource{
			ExternalID: resourceID(p.Key),
			Name:       p.Name,
			Type:       "project",
			URL:        cli.cfg.baseURL + "/browse/" + p.Key,
			ModifiedAt: time.Time{},
			Metadata: map[string]interface{}{
				"project_key": p.Key,
				"project_id":  p.ID,
			},
		})
	}
	return out, nil
}

// ResolveResourceAncestors has nothing to do: projects are a flat list.
func (*Connector) ResolveResourceAncestors(
	context.Context, *types.DataSourceConfig, []string,
) ([]string, error) {
	return []string{}, nil
}

// FetchAll imports every issue matching the configured content kind for every
// selected project.
func (c *Connector) FetchAll(
	ctx context.Context, ds *types.DataSourceConfig, resourceIDs []string,
) ([]types.FetchedItem, error) {
	cli, cfg, err := c.configured(ds)
	if err != nil {
		return nil, err
	}
	keys, err := selectedProjects(ds, resourceIDs)
	if err != nil {
		return nil, err
	}
	var out []types.FetchedItem
	for _, key := range keys {
		items, err := c.fetchProject(ctx, cli, cfg, key, time.Time{})
		if err != nil {
			return nil, fmt.Errorf("jira project %s: %w", key, err)
		}
		out = append(out, items...)
	}
	return out, nil
}

// FetchIncremental re-reads every issue whose updated timestamp moved since the
// previous run of that project.
func (c *Connector) FetchIncremental(
	ctx context.Context, ds *types.DataSourceConfig, cursor *types.SyncCursor,
) ([]types.FetchedItem, *types.SyncCursor, error) {
	cli, cfg, err := c.configured(ds)
	if err != nil {
		return nil, nil, err
	}
	keys, err := selectedProjects(ds, nil)
	if err != nil {
		return nil, nil, err
	}
	if len(keys) == 0 {
		return nil, nil, datasource.ErrInvalidConfig
	}

	previous, err := decodeCursor(cursor)
	if err != nil {
		return nil, nil, err
	}
	next := &cursorState{Projects: make(map[string]string, len(keys))}
	now := time.Now().UTC()
	var out []types.FetchedItem
	for _, key := range keys {
		since := previous.since(key)
		items, err := c.fetchProject(ctx, cli, cfg, key, since)
		if err != nil {
			return nil, nil, fmt.Errorf("jira project %s: %w", key, err)
		}
		out = append(out, items...)
		next.Projects[key] = now.Format(time.RFC3339)
	}
	nextCursor := &types.SyncCursor{
		LastSyncTime:    now,
		ConnectorCursor: next.toConnectorCursor(),
	}
	return out, nextCursor, nil
}

// fetchProject walks one project's JQL result set and renders every issue.
func (c *Connector) fetchProject(
	ctx context.Context, cli *client, cfg config, key string, since time.Time,
) ([]types.FetchedItem, error) {
	jql := cfg.jqlForProject(key)
	if !since.IsZero() {
		// Jira accepts "yyyy/MM/dd HH:mm" in JQL and interprets it in the
		// user's configured timezone; sending UTC avoids ambiguity and can only
		// widen the window by the timezone offset, so no update is missed.
		jql = strings.Replace(jql, " ORDER BY",
			fmt.Sprintf(` AND updated >= "%s" ORDER BY`, since.UTC().Format("2006/01/02 15:04")), 1)
	}
	issues, err := cli.searchIssues(ctx, jql)
	if err != nil {
		return nil, err
	}
	items := make([]types.FetchedItem, 0, len(issues))
	for i := range issues {
		issue := &issues[i]
		if issue.Key == "" {
			continue
		}
		var comments []comment
		if cfg.includeComments {
			comments, err = cli.comments(ctx, issue.Key)
			if err != nil {
				// A single unreadable discussion thread must not drop the issue.
				logger.Warnf(ctx, "[Jira] fetch comments for %s failed: %v", issue.Key, err)
			}
		}
		items = append(items, renderIssue(cli.cfg.baseURL, key, cfg, issue, comments))
	}
	return items, nil
}

// selectedProjects resolves the project keys a sync must traverse. An empty
// selection falls back to the persisted resource_ids in the data source config.
func selectedProjects(ds *types.DataSourceConfig, resourceIDs []string) ([]string, error) {
	if len(resourceIDs) == 0 && ds != nil {
		resourceIDs = ds.ResourceIDs
	}
	keys := make([]string, 0, len(resourceIDs))
	seen := make(map[string]bool, len(resourceIDs))
	for _, raw := range resourceIDs {
		key, err := projectKey(raw)
		if err != nil {
			return nil, err
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		keys = append(keys, key)
	}
	if len(keys) == 0 {
		return nil, fmt.Errorf("%w: at least one Jira project is required", datasource.ErrInvalidConfig)
	}
	return keys, nil
}

type cursorState struct {
	Projects map[string]string `json:"projects"`
}

func decodeCursor(cursor *types.SyncCursor) (*cursorState, error) {
	state := &cursorState{Projects: make(map[string]string)}
	if cursor == nil || len(cursor.ConnectorCursor) == 0 {
		return state, nil
	}
	blob, err := json.Marshal(cursor.ConnectorCursor)
	if err != nil {
		return state, nil
	}
	if err := json.Unmarshal(blob, state); err != nil {
		return state, nil
	}
	if state.Projects == nil {
		state.Projects = make(map[string]string)
	}
	return state, nil
}

func (c *cursorState) since(key string) time.Time {
	raw, ok := c.Projects[key]
	if !ok {
		return time.Time{}
	}
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}
	}
	// A small overlap protects against clock skew and issues updated while the
	// previous sync was still running; re-ingesting is idempotent.
	return parsed.Add(-2 * time.Minute)
}

func (c *cursorState) toConnectorCursor() map[string]interface{} {
	projects := make(map[string]interface{}, len(c.Projects))
	for key, value := range c.Projects {
		projects[key] = value
	}
	return map[string]interface{}{"projects": projects}
}
