package jira

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/Tencent/WeKnora/internal/types"
)

const (
	fileNameMaxRunes = 120
	// markupTimeFormat is the layout Jira returns for created/updated fields.
	markupTimeFormat = "2006-01-02T15:04:05.000-0700"
)

// renderIssue converts one Jira issue (plus its discussion, when enabled) into
// a Markdown document for knowledge-base ingestion.
func renderIssue(baseURL, projectKey string, cfg config, issue *issue, comments []comment) types.FetchedItem {
	summary := issueFieldString(issue, "summary")
	issueType := namedValue(issue, "issuetype")
	status := namedValue(issue, "status")
	priority := namedValue(issue, "priority")

	title := issue.Key
	if summary != "" {
		title = issue.Key + " " + summary
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", title)
	fmt.Fprintf(&b, "> Jira %s · %s · %s\n\n",
		fallback(issueType, "Issue"), fallback(status, "Unknown status"), projectKey)

	b.WriteString("## 事项信息\n\n")
	b.WriteString("| 字段 | 值 |\n| --- | --- |\n")
	writeRow := func(label, value string) {
		if strings.TrimSpace(value) == "" {
			return
		}
		fmt.Fprintf(&b, "| %s | %s |\n", label, escapeTableCell(value))
	}
	writeRow("Key", issue.Key)
	writeRow("链接", baseURL+"/browse/"+issue.Key)
	writeRow("项目", projectKey)
	writeRow("类型", issueType)
	writeRow("状态", status)
	writeRow("优先级", priority)
	writeRow("经办人", personName(issue, "assignee"))
	writeRow("报告人", personName(issue, "reporter"))
	writeRow("创建时间", formatIssueTime(issueFieldString(issue, "created")))
	writeRow("更新时间", formatIssueTime(issueFieldString(issue, "updated")))
	writeRow("截止日期", formatIssueTime(issueFieldString(issue, "duedate")))
	writeRow("解决结果", namedValue(issue, "resolution"))
	writeRow("修复版本", joinObjects(issue, "fixVersions"))
	writeRow("组件", joinObjects(issue, "components"))
	writeRow("标签", strings.Join(issueFieldStrings(issue, "labels"), ", "))
	if parent := parentIssue(issue); parent != "" {
		writeRow("父事项", parent)
	}
	b.WriteString("\n")

	if description := renderADF(issue.Fields["description"]); description != "" {
		b.WriteString("## 描述\n\n")
		b.WriteString(description)
		b.WriteString("\n\n")
	}
	if environment := renderADF(issue.Fields["environment"]); environment != "" {
		b.WriteString("## 环境\n\n")
		b.WriteString(environment)
		b.WriteString("\n\n")
	}
	if links := issueLinks(issue); len(links) > 0 {
		b.WriteString("## 关联事项\n\n")
		for _, link := range links {
			b.WriteString("- " + link + "\n")
		}
		b.WriteString("\n")
	}
	if extra := extraFieldBlocks(issue, cfg.extraFields); extra != "" {
		b.WriteString("## 其他字段\n\n")
		b.WriteString(extra)
		b.WriteString("\n")
	}
	if len(comments) > 0 {
		b.WriteString("## 评论\n\n")
		for i := range comments {
			comment := &comments[i]
			author := comment.Author.DisplayName
			if author == "" {
				author = comment.Author.Email
			}
			header := "### " + fallback(author, "评论")
			if created := formatIssueTime(comment.Created); created != "" {
				header += " · " + created
			}
			b.WriteString(header + "\n\n")
			body := renderBodyJSON(comment.Body)
			if body == "" {
				body = "（空）"
			}
			b.WriteString(body + "\n\n")
		}
	}

	content := strings.TrimSpace(b.String()) + "\n"
	kind := issueKind(issueType)
	if cfg.contentKind != contentKindAll {
		kind = cfg.contentKind
	}

	updatedAt, _ := time.Parse(markupTimeFormat, issueFieldString(issue, "updated"))
	createdAt, _ := time.Parse(markupTimeFormat, issueFieldString(issue, "created"))

	return types.FetchedItem{
		ExternalID:       "jira:" + issue.Key,
		Title:            title,
		Content:          []byte(content),
		ContentType:      "text/markdown",
		FileName:         sanitizeFileName(title) + ".md",
		URL:              baseURL + "/browse/" + issue.Key,
		UpdatedAt:        updatedAt,
		CreatedAt:        createdAt,
		SourceResourceID: resourceID(projectKey),
		Metadata: map[string]string{
			"channel":       "jira",
			"issue_key":     issue.Key,
			"project_key":   projectKey,
			"issue_type":    issueType,
			"issue_kind":    kind,
			"status":        status,
			"priority":      priority,
			"assignee":      personName(issue, "assignee"),
			"reporter":      personName(issue, "reporter"),
			"content_kind":  cfg.contentKind,
			"source_system": "jira",
		},
	}
}

// renderBodyJSON renders an ADF body or a plain string body (Data Center).
func renderBodyJSON(raw any) string {
	if raw == nil {
		return ""
	}
	switch typed := raw.(type) {
	case string:
		return strings.TrimSpace(typed)
	case map[string]any, []any:
		blob, err := json.Marshal(typed)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(renderADF(blob))
	}
	return ""
}

func issueFieldString(issue *issue, name string) string {
	raw, ok := issue.Fields[name]
	if !ok || len(raw) == 0 {
		return ""
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return ""
	}
	return strings.TrimSpace(value)
}

func issueFieldStrings(issue *issue, name string) []string {
	raw, ok := issue.Fields[name]
	if !ok || len(raw) == 0 {
		return nil
	}
	var values []string
	if err := json.Unmarshal(raw, &values); err != nil {
		return nil
	}
	return values
}

// namedValue reads `{"name": "..."}` shapes such as issuetype/status/priority.
func namedValue(issue *issue, name string) string {
	raw, ok := issue.Fields[name]
	if !ok || len(raw) == 0 {
		return ""
	}
	var value struct {
		Name        string `json:"name"`
		Value       string `json:"value"`
		DisplayName string `json:"displayName"`
	}
	if err := json.Unmarshal(raw, &value); err != nil {
		return ""
	}
	if value.Name != "" {
		return value.Name
	}
	if value.Value != "" {
		return value.Value
	}
	return value.DisplayName
}

func personName(issue *issue, name string) string {
	raw, ok := issue.Fields[name]
	if !ok || len(raw) == 0 {
		return ""
	}
	var value struct {
		DisplayName string `json:"displayName"`
		Email       string `json:"emailAddress"`
		Name        string `json:"name"`
		AccountID   string `json:"accountId"`
	}
	if err := json.Unmarshal(raw, &value); err != nil {
		return ""
	}
	if value.DisplayName != "" {
		return value.DisplayName
	}
	if value.Email != "" {
		return value.Email
	}
	if value.Name != "" {
		return value.Name
	}
	return value.AccountID
}

func joinObjects(issue *issue, name string) string {
	raw, ok := issue.Fields[name]
	if !ok || len(raw) == 0 {
		return ""
	}
	var values []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(raw, &values); err != nil {
		return ""
	}
	names := make([]string, 0, len(values))
	for _, value := range values {
		if value.Name != "" {
			names = append(names, value.Name)
		}
	}
	return strings.Join(names, ", ")
}

func parentIssue(issue *issue) string {
	raw, ok := issue.Fields["parent"]
	if !ok || len(raw) == 0 {
		return ""
	}
	var parent struct {
		Key    string `json:"key"`
		Fields struct {
			Summary string `json:"summary"`
		} `json:"fields"`
	}
	if err := json.Unmarshal(raw, &parent); err != nil {
		return ""
	}
	if parent.Key == "" {
		return ""
	}
	if parent.Fields.Summary == "" {
		return parent.Key
	}
	return parent.Key + " " + parent.Fields.Summary
}

func issueLinks(issue *issue) []string {
	raw, ok := issue.Fields["issuelinks"]
	if !ok || len(raw) == 0 {
		return nil
	}
	var links []struct {
		Type struct {
			Name    string `json:"name"`
			Inward  string `json:"inward"`
			Outward string `json:"outward"`
		} `json:"type"`
		InwardIssue *struct {
			Key string `json:"key"`
		} `json:"inwardIssue"`
		OutwardIssue *struct {
			Key string `json:"key"`
		} `json:"outwardIssue"`
	}
	if err := json.Unmarshal(raw, &links); err != nil {
		return nil
	}
	out := make([]string, 0, len(links))
	for _, link := range links {
		switch {
		case link.OutwardIssue != nil && link.OutwardIssue.Key != "":
			label := link.Type.Outward
			if label == "" {
				label = link.Type.Name
			}
			out = append(out, fmt.Sprintf("%s %s", label, link.OutwardIssue.Key))
		case link.InwardIssue != nil && link.InwardIssue.Key != "":
			label := link.Type.Inward
			if label == "" {
				label = link.Type.Name
			}
			out = append(out, fmt.Sprintf("%s %s", label, link.InwardIssue.Key))
		}
	}
	return out
}

// extraFieldBlocks renders user-configured custom fields (settings.extra_fields)
// so tenant-specific attributes (acceptance criteria, severity, ...) also reach
// the knowledge base.
func extraFieldBlocks(issue *issue, fields []string) string {
	if len(fields) == 0 {
		return ""
	}
	var b strings.Builder
	for _, name := range fields {
		raw, ok := issue.Fields[name]
		if !ok || len(raw) == 0 {
			continue
		}
		value := renderFieldValue(raw)
		if strings.TrimSpace(value) == "" {
			continue
		}
		fmt.Fprintf(&b, "### %s\n\n%s\n\n", name, value)
	}
	return strings.TrimRight(b.String(), "\n")
}

// renderFieldValue renders one raw field: ADF documents become Markdown,
// scalars become text, lists/objects fall back to compact JSON.
func renderFieldValue(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return ""
	}
	switch trimmed[0] {
	case '"':
		var value string
		if err := json.Unmarshal(raw, &value); err == nil {
			return strings.TrimSpace(value)
		}
	case '{':
		var node adfNode
		if err := json.Unmarshal(raw, &node); err == nil && node.Type != "" {
			return strings.TrimSpace(renderBlock(&node, 0))
		}
		var object map[string]any
		if err := json.Unmarshal(raw, &object); err == nil {
			if name, ok := object["value"].(string); ok && name != "" {
				return name
			}
			if name, ok := object["name"].(string); ok && name != "" {
				return name
			}
			if name, ok := object["displayName"].(string); ok && name != "" {
				return name
			}
		}
	case '[':
		var values []any
		if err := json.Unmarshal(raw, &values); err == nil {
			parts := make([]string, 0, len(values))
			for _, value := range values {
				if text, ok := value.(string); ok && text != "" {
					parts = append(parts, text)
					continue
				}
				if object, ok := value.(map[string]any); ok {
					for _, key := range []string{"value", "name", "displayName"} {
						if text, ok := object[key].(string); ok && text != "" {
							parts = append(parts, text)
							break
						}
					}
				}
			}
			if len(parts) > 0 {
				return strings.Join(parts, ", ")
			}
		}
	case 't', 'f':
		return trimmed
	case '0', '1', '2', '3', '4', '5', '6', '7', '8', '9', '-':
		var number json.Number
		if err := json.Unmarshal(raw, &number); err == nil {
			return number.String()
		}
	}
	var compact any
	if err := json.Unmarshal(raw, &compact); err == nil {
		if blob, err := json.Marshal(compact); err == nil && len(blob) <= 500 {
			return string(blob)
		}
	}
	return ""
}

// formatIssueTime normalizes Jira timestamps for display.
func formatIssueTime(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	for _, layout := range []string{markupTimeFormat, time.RFC3339, "2006-01-02"} {
		if parsed, err := time.Parse(layout, raw); err == nil {
			return parsed.UTC().Format("2006-01-02 15:04")
		}
	}
	return raw
}

func formatMillis(ms int64) string {
	return time.UnixMilli(ms).UTC().Format("2006-01-02")
}

func escapeTableCell(value string) string {
	replacer := strings.NewReplacer("|", `\|`, "\n", " ", "\r", " ")
	return replacer.Replace(strings.TrimSpace(value))
}

func fallback(value, fallbackValue string) string {
	if strings.TrimSpace(value) == "" {
		return fallbackValue
	}
	return value
}

// sanitizeFileName makes an issue title safe to use as a knowledge file name
// across the supported storage backends.
func sanitizeFileName(name string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range name {
		if unicode.IsControl(r) || strings.ContainsRune(`/\:*?"<>|`, r) {
			if !lastDash {
				b.WriteRune('-')
				lastDash = true
			}
			continue
		}
		if unicode.IsSpace(r) {
			if !lastDash {
				b.WriteRune(' ')
				lastDash = true
			}
			continue
		}
		b.WriteRune(r)
		lastDash = false
	}
	out := strings.TrimSpace(strings.Trim(b.String(), "-"))
	out = strings.TrimSpace(out)
	if out == "" {
		out = "jira-issue"
	}
	runes := []rune(out)
	if len(runes) > fileNameMaxRunes {
		out = strings.TrimSpace(string(runes[:fileNameMaxRunes]))
	}
	return out
}
