package jira

import (
	"encoding/json"
	"fmt"
	"strings"
)

// adfNode is a minimal Atlassian Document Format node. Jira Cloud returns
// issue descriptions and comment bodies as ADF; Data Center returns wiki markup
// strings, which are passed through untouched.
type adfNode struct {
	Type    string         `json:"type"`
	Text    string         `json:"text"`
	Attrs   map[string]any `json:"attrs"`
	Marks   []adfMark      `json:"marks"`
	Content []adfNode      `json:"content"`
}

type adfMark struct {
	Type  string         `json:"type"`
	Attrs map[string]any `json:"attrs"`
}

// renderADF converts an ADF document (or a plain wiki-markup string) into
// Markdown. Unknown nodes degrade to their rendered children instead of
// failing, so a new Atlassian node type never blocks a sync.
func renderADF(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return ""
	}
	if strings.HasPrefix(trimmed, `"`) {
		var text string
		if err := json.Unmarshal(raw, &text); err == nil {
			return strings.TrimSpace(text)
		}
	}
	var doc adfNode
	if err := json.Unmarshal(raw, &doc); err != nil {
		return ""
	}
	return strings.TrimSpace(renderBlock(&doc, 0))
}

func renderBlocks(nodes []adfNode, depth int) string {
	var b strings.Builder
	for i := range nodes {
		b.WriteString(renderBlock(&nodes[i], depth))
	}
	return b.String()
}

func renderBlock(n *adfNode, depth int) string {
	if n == nil {
		return ""
	}
	switch n.Type {
	case "doc":
		return renderBlocks(n.Content, depth)
	case "paragraph":
		text := renderInlineNodes(n.Content)
		if strings.TrimSpace(text) == "" {
			return ""
		}
		return text + "\n\n"
	case "heading":
		level := intAttr(n.Attrs, "level", 1)
		if level < 1 {
			level = 1
		}
		if level > 6 {
			level = 6
		}
		text := strings.TrimSpace(renderInlineNodes(n.Content))
		if text == "" {
			return ""
		}
		return strings.Repeat("#", level) + " " + text + "\n\n"
	case "bulletList":
		return renderList(n, depth, false)
	case "orderedList":
		return renderList(n, depth, true)
	case "listItem":
		return renderBlocks(n.Content, depth)
	case "codeBlock":
		language := stringAttr(n.Attrs, "language")
		code := renderInlineNodes(n.Content)
		return "```" + language + "\n" + strings.TrimRight(code, "\n") + "\n```\n\n"
	case "blockquote":
		return prefixLines(strings.TrimRight(renderBlocks(n.Content, depth), "\n"), "> ") + "\n\n"
	case "rule":
		return "---\n\n"
	case "hardBreak":
		return "\n"
	case "panel":
		body := strings.TrimSpace(renderBlocks(n.Content, depth))
		label := stringAttr(n.Attrs, "panelType")
		if label != "" {
			body = "**" + label + "**\n\n" + body
		}
		return prefixLines(body, "> ") + "\n\n"
	case "expand", "nestedExpand":
		title := ""
		for i := range n.Content {
			if n.Content[i].Type == "expandTitle" || n.Content[i].Type == "heading" {
				title = strings.TrimSpace(renderInlineNodes(n.Content[i].Content))
				continue
			}
		}
		body := strings.TrimSpace(renderBlocks(n.Content, depth))
		if title != "" {
			return "**" + title + "**\n\n" + body + "\n\n"
		}
		return body + "\n\n"
	case "table":
		return renderTable(n) + "\n"
	case "taskList":
		return renderTaskList(n, depth)
	case "taskItem":
		return renderTaskItem(n, depth)
	case "decisionList":
		return renderBlocks(n.Content, depth)
	case "decisionItem":
		body := strings.TrimSpace(renderBlocks(n.Content, depth+1))
		return "- " + body + "\n"
	case "mediaSingle", "mediaGroup", "media":
		return renderMedia(n) + "\n"
	case "text":
		return renderText(n)
	default:
		if len(n.Content) > 0 {
			return renderBlocks(n.Content, depth)
		}
		return ""
	}
}

func renderInlineNodes(nodes []adfNode) string {
	var b strings.Builder
	for i := range nodes {
		b.WriteString(renderInline(&nodes[i]))
	}
	return b.String()
}

func renderInline(n *adfNode) string {
	if n == nil {
		return ""
	}
	switch n.Type {
	case "text":
		return renderText(n)
	case "hardBreak":
		return "\n"
	case "mention":
		if text := stringAttr(n.Attrs, "text"); text != "" {
			return text
		}
		return "@" + stringAttr(n.Attrs, "displayName")
	case "emoji":
		if text := stringAttr(n.Attrs, "text"); text != "" {
			return text
		}
		if short := stringAttr(n.Attrs, "shortName"); short != "" {
			return short
		}
		return ""
	case "inlineCard", "blockCard", "embedCard":
		return stringAttr(n.Attrs, "url")
	case "status":
		return "`" + stringAttr(n.Attrs, "text") + "`"
	case "date":
		if ts, ok := n.Attrs["timestamp"].(float64); ok && ts > 0 {
			return formatMillis(int64(ts))
		}
		return ""
	case "media":
		return renderMedia(n)
	case "mediaInline":
		return "[media: " + stringAttr(n.Attrs, "alt") + "]"
	case "placeholder":
		return stringAttr(n.Attrs, "text")
	case "inlineExtension", "extension":
		return renderInlineNodes(n.Content)
	default:
		if len(n.Content) > 0 {
			return renderInlineNodes(n.Content)
		}
		if n.Text != "" {
			return n.Text
		}
		return ""
	}
}

func renderText(n *adfNode) string {
	text := n.Text
	if text == "" || n.Marks == nil {
		return text
	}
	for i := range n.Marks {
		mark := n.Marks[i]
		switch mark.Type {
		case "strong":
			text = "**" + text + "**"
		case "em":
			text = "*" + text + "*"
		case "code":
			text = "`" + text + "`"
		case "strike":
			text = "~~" + text + "~~"
		case "underline":
			text = "<u>" + text + "</u>"
		case "link":
			if href := stringAttr(mark.Attrs, "href"); href != "" {
				text = "[" + text + "](" + href + ")"
			}
		}
	}
	return text
}

func renderList(n *adfNode, depth int, ordered bool) string {
	var b strings.Builder
	indent := strings.Repeat("  ", depth)
	index := 1
	for i := range n.Content {
		item := &n.Content[i]
		if item.Type != "listItem" && item.Type != "taskItem" {
			continue
		}
		marker := "- "
		if ordered {
			marker = fmt.Sprintf("%d. ", index)
			index++
		}
		text, nested := renderListItem(item, depth)
		b.WriteString(indent + marker + text + "\n")
		for _, child := range nested {
			b.WriteString(child)
		}
	}
	return b.String() + "\n"
}

// renderListItem splits an item's inline body from its nested lists so nested
// bullets keep their indentation.
func renderListItem(item *adfNode, depth int) (string, []string) {
	var parts []string
	var nested []string
	for i := range item.Content {
		child := &item.Content[i]
		switch child.Type {
		case "bulletList", "orderedList", "taskList":
			nested = append(nested, renderList(child, depth+1, child.Type == "orderedList"))
		case "paragraph":
			parts = append(parts, strings.TrimSpace(renderInlineNodes(child.Content)))
		default:
			body := strings.TrimSpace(renderBlock(child, depth+1))
			if body != "" {
				parts = append(parts, body)
			}
		}
	}
	text := strings.Join(nonEmpty(parts), " ")
	text = strings.ReplaceAll(text, "\n", "\n"+strings.Repeat("  ", depth+1))
	return text, nested
}

func renderTaskList(n *adfNode, depth int) string {
	var b strings.Builder
	indent := strings.Repeat("  ", depth)
	for i := range n.Content {
		item := &n.Content[i]
		if item.Type != "taskItem" {
			continue
		}
		b.WriteString(indent + renderTaskItem(item, depth) + "\n")
	}
	return b.String() + "\n"
}

func renderTaskItem(n *adfNode, depth int) string {
	state := stringAttr(n.Attrs, "state")
	box := "[ ] "
	if state == "DONE" {
		box = "[x] "
	}
	text, nested := renderListItem(n, depth)
	var b strings.Builder
	b.WriteString(box + text + "\n")
	for _, child := range nested {
		b.WriteString(child)
	}
	return strings.TrimRight(b.String(), "\n")
}

func renderTable(n *adfNode) string {
	var rows [][]string
	for i := range n.Content {
		row := &n.Content[i]
		if row.Type != "tableRow" {
			continue
		}
		cells := make([]string, 0, len(row.Content))
		for j := range row.Content {
			cell := &row.Content[j]
			body := strings.TrimSpace(renderBlocks(cell.Content, 0))
			body = strings.ReplaceAll(body, "\n\n", "<br>")
			body = strings.ReplaceAll(body, "\n", "<br>")
			body = strings.ReplaceAll(body, "|", `\|`)
			cells = append(cells, body)
		}
		rows = append(rows, cells)
	}
	if len(rows) == 0 {
		return ""
	}
	width := 0
	for _, row := range rows {
		if len(row) > width {
			width = len(row)
		}
	}
	var b strings.Builder
	for i, row := range rows {
		for len(row) < width {
			row = append(row, "")
		}
		b.WriteString("| " + strings.Join(row, " | ") + " |\n")
		if i == 0 {
			separator := make([]string, width)
			for j := range separator {
				separator[j] = "---"
			}
			b.WriteString("| " + strings.Join(separator, " | ") + " |\n")
		}
	}
	return b.String()
}

func renderMedia(n *adfNode) string {
	name := stringAttr(n.Attrs, "alt")
	if name == "" {
		name = stringAttr(n.Attrs, "id")
	}
	kind := stringAttr(n.Attrs, "type")
	if name == "" {
		name = kind
	}
	if name == "" {
		return "[attachment]"
	}
	return "[attachment: " + name + "]"
}

func prefixLines(text, prefix string) string {
	if text == "" {
		return prefix + ""
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			lines[i] = strings.TrimRight(prefix, " ")
			continue
		}
		lines[i] = prefix + line
	}
	return strings.Join(lines, "\n")
}

func nonEmpty(values []string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			out = append(out, v)
		}
	}
	return out
}

func stringAttr(attrs map[string]any, name string) string {
	if attrs == nil {
		return ""
	}
	if v, ok := attrs[name].(string); ok {
		return v
	}
	return ""
}

func intAttr(attrs map[string]any, name string, fallback int) int {
	if attrs == nil {
		return fallback
	}
	switch v := attrs[name].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case json.Number:
		if parsed, err := v.Int64(); err == nil {
			return int(parsed)
		}
	}
	return fallback
}
