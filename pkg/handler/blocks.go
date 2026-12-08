package handler

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/slack-go/slack"
	slackGoUtil "github.com/takara2314/slack-go-util"
)

// rawBlock is a Block Kit block kept exactly as the caller wrote it. Decoding
// blocks into slack-go v0.19 structs loses raw_text and raw_number table cells
// and serialises an empty column align, both of which Slack rejects with
// invalid_blocks; passing the JSON through avoids that for every block type.
type rawBlock struct {
	blockType slack.MessageBlockType
	blockID   string
	raw       json.RawMessage
}

func (b rawBlock) BlockType() slack.MessageBlockType { return b.blockType }
func (b rawBlock) ID() string                        { return b.blockID }
func (b rawBlock) MarshalJSON() ([]byte, error)      { return b.raw, nil }

// parseRawBlocks splits a Block Kit JSON array into blocks sent verbatim.
func parseRawBlocks(data []byte) ([]slack.Block, error) {
	var items []json.RawMessage
	if err := json.Unmarshal(data, &items); err != nil {
		return nil, err
	}

	blocks := make([]slack.Block, 0, len(items))
	for i, item := range items {
		var head struct {
			Type    string `json:"type"`
			BlockID string `json:"block_id"`
		}
		if err := json.Unmarshal(item, &head); err != nil {
			return nil, fmt.Errorf("block %d: %w", i, err)
		}
		if head.Type == "" {
			return nil, fmt.Errorf("block %d has no type", i)
		}
		blocks = append(blocks, rawBlock{blockType: slack.MessageBlockType(head.Type), blockID: head.BlockID, raw: item})
	}
	return blocks, nil
}

// Slack's documented table limits.
const (
	maxTableRows  = 100
	maxTableCols  = 20
	maxTableChars = 10000
)

var (
	tableDelimiterRe = regexp.MustCompile(`^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$`)
	codeFenceRe      = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})(.*)$")
)

// markdownToBlocks converts markdown to blocks like slack-go-util does, and
// turns the first GFM table, which slack-go-util leaves as a paragraph of
// pipes, into a native table block. Later tables stay text, since a message
// shares one table character budget.
func markdownToBlocks(markdown string) ([]slack.Block, error) {
	before, table, after, ok := extractFirstTable(markdown)
	if !ok {
		return slackGoUtil.ConvertMarkdownTextToBlocks(markdown)
	}

	var blocks []slack.Block
	if strings.TrimSpace(before) != "" {
		converted, err := slackGoUtil.ConvertMarkdownTextToBlocks(before)
		if err != nil {
			return nil, err
		}
		blocks = append(blocks, converted...)
	}
	blocks = append(blocks, table)
	if strings.TrimSpace(after) != "" {
		converted, err := slackGoUtil.ConvertMarkdownTextToBlocks(after)
		if err != nil {
			return nil, err
		}
		blocks = append(blocks, converted...)
	}
	return blocks, nil
}

// extractFirstTable finds the first GFM table outside fenced code and returns
// the markdown around it and the table as a block. ok is false when there is
// no table or it exceeds Slack's limits.
func extractFirstTable(markdown string) (before string, table slack.Block, after string, ok bool) {
	lines := strings.Split(markdown, "\n")
	fence := "" // marker of the open code fence, if any
	for i := 0; i+1 < len(lines); i++ {
		if m := codeFenceRe.FindStringSubmatch(lines[i]); m != nil {
			marker, info := m[1], strings.TrimSpace(m[2])
			switch {
			case fence == "" && !(marker[0] == '`' && strings.Contains(info, "`")):
				fence = marker
				continue
			case fence != "" && marker[0] == fence[0] && len(marker) >= len(fence) && info == "":
				fence = ""
				continue
			}
		}
		// An indented table belongs to a list item or code; splitting the
		// markdown around it would break the list, so it stays text.
		if fence != "" || strings.HasPrefix(lines[i], "  ") || strings.HasPrefix(lines[i], "\t") ||
			!strings.Contains(lines[i], "|") || !strings.Contains(lines[i+1], "|") ||
			!tableDelimiterRe.MatchString(lines[i+1]) {
			continue
		}

		header := splitTableRow(lines[i])
		aligns := splitTableRow(lines[i+1])
		if len(header) != len(aligns) || len(header) > maxTableCols {
			continue
		}

		end := i + 2
		for end < len(lines) && strings.TrimSpace(lines[end]) != "" && strings.Contains(lines[end], "|") {
			end++
		}
		rows := [][]string{header}
		for _, line := range lines[i+2 : end] {
			rows = append(rows, fitCells(splitTableRow(line), len(header)))
		}
		if len(rows) > maxTableRows || tableChars(rows) > maxTableChars {
			return "", nil, "", false
		}

		block, err := tableBlock(rows, aligns)
		if err != nil {
			return "", nil, "", false
		}
		return strings.Join(lines[:i], "\n"), block, strings.Join(lines[end:], "\n"), true
	}
	return "", nil, "", false
}

// splitTableRow splits a GFM table row on pipes that are neither escaped as \|
// nor inside Slack syntax such as <https://x|label> or <@U123|name>.
func splitTableRow(line string) []string {
	s := strings.TrimSpace(line)
	s = strings.TrimPrefix(s, "|")
	if strings.HasSuffix(s, "|") && !strings.HasSuffix(s, `\|`) {
		s = strings.TrimSuffix(s, "|")
	}

	var cells []string
	var cell strings.Builder
	inSlackToken := false
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '<' && slackTokenStartRe.MatchString(s[i:]):
			inSlackToken = true
			cell.WriteByte('<')
		case s[i] == '>' && inSlackToken:
			inSlackToken = false
			cell.WriteByte('>')
		case s[i] == '\\' && i+1 < len(s) && s[i+1] == '|':
			cell.WriteByte('|')
			i++
		case s[i] == '|' && !inSlackToken:
			cells = append(cells, strings.TrimSpace(cell.String()))
			cell.Reset()
		default:
			cell.WriteByte(s[i])
		}
	}
	return append(cells, strings.TrimSpace(cell.String()))
}

func fitCells(cells []string, n int) []string {
	if len(cells) >= n {
		return cells[:n]
	}
	return append(cells, make([]string, n-len(cells))...)
}

func tableChars(rows [][]string) int {
	total := 0
	for _, row := range rows {
		for _, cell := range row {
			total += utf8.RuneCountInString(cell)
		}
	}
	return total
}

type tableCellJSON struct {
	Type     string            `json:"type"`
	Elements []richSectionJSON `json:"elements"`
}

type richSectionJSON struct {
	Type     string           `json:"type"`
	Elements []richInlineJSON `json:"elements"`
}

type richInlineJSON struct {
	Type        string         `json:"type"`
	Text        string         `json:"text,omitempty"`
	URL         string         `json:"url,omitempty"`
	UserID      string         `json:"user_id,omitempty"`
	ChannelID   string         `json:"channel_id,omitempty"`
	UsergroupID string         `json:"usergroup_id,omitempty"`
	Range       string         `json:"range,omitempty"`
	Style       *richStyleJSON `json:"style,omitempty"`
}

type richStyleJSON struct {
	Bold bool `json:"bold,omitempty"`
	Code bool `json:"code,omitempty"`
}

type columnSettingJSON struct {
	Align string `json:"align"`
}

func tableBlock(rows [][]string, delimiters []string) (slack.Block, error) {
	cells := make([][]tableCellJSON, len(rows))
	for r, row := range rows {
		cells[r] = make([]tableCellJSON, len(row))
		for c, text := range row {
			cells[r][c] = tableCellJSON{
				Type: "rich_text",
				Elements: []richSectionJSON{{
					Type:     "rich_text_section",
					Elements: inlineMarkdown(text, r == 0),
				}},
			}
		}
	}

	table := struct {
		Type           string              `json:"type"`
		Rows           [][]tableCellJSON   `json:"rows"`
		ColumnSettings []columnSettingJSON `json:"column_settings,omitempty"`
	}{Type: "table", Rows: cells}

	// Slack rejects a column setting without align, so when any column is
	// aligned every column gets an explicit one.
	settings := make([]columnSettingJSON, len(delimiters))
	aligned := false
	for i, d := range delimiters {
		settings[i].Align = "left"
		switch {
		case strings.HasPrefix(d, ":") && strings.HasSuffix(d, ":"):
			settings[i].Align, aligned = "center", true
		case strings.HasSuffix(d, ":"):
			settings[i].Align, aligned = "right", true
		}
	}
	if aligned {
		table.ColumnSettings = settings
	}

	raw, err := json.Marshal(table)
	if err != nil {
		return nil, err
	}
	return rawBlock{blockType: slack.MBTTable, raw: raw}, nil
}

var (
	// slackTokenStartRe matches a complete Slack token at the start of a string.
	slackTokenStartRe = regexp.MustCompile(`^<(?:https?://|mailto:|@|#|!)[^<>]*>`)

	inlineMarkdownRe = regexp.MustCompile("`(?P<code>[^`]+)`" +
		`|\*\*(?P<bold>[^*]+)\*\*` +
		`|\[(?P<mdtext>[^\]]+)\]\((?P<mdurl>https?://[^)\s]+)\)` +
		`|<(?P<url>(?:https?://|mailto:)[^|>\s]+)(?:\|(?P<label>[^>]+))?>` +
		`|<@(?P<user>[UW][A-Z0-9]+)(?:\|[^>]*)?>` +
		`|<#(?P<channel>C[A-Z0-9]+)(?:\|[^>]*)?>` +
		`|<!subteam\^(?P<usergroup>[A-Z0-9]+)(?:\|[^>]*)?>` +
		`|<!(?P<broadcast>here|channel|everyone)(?:\|[^>]*)?>`)
)

// inlineMarkdown converts what a table cell typically holds into rich text
// elements: code spans, bold, markdown and Slack links, and user, channel,
// user group and @here mentions, so mentions still notify. Header cells are
// bold.
func inlineMarkdown(text string, header bool) []richInlineJSON {
	style := func(s richStyleJSON) *richStyleJSON {
		s.Bold = s.Bold || header
		if !s.Bold && !s.Code {
			return nil
		}
		return &s
	}

	var out []richInlineJSON
	plain := func(s string) {
		if s != "" {
			out = append(out, richInlineJSON{Type: "text", Text: s, Style: style(richStyleJSON{})})
		}
	}

	names := inlineMarkdownRe.SubexpNames()
	last := 0
	for _, m := range inlineMarkdownRe.FindAllStringSubmatchIndex(text, -1) {
		group := map[string]string{}
		for i, name := range names {
			if name != "" && m[2*i] >= 0 {
				group[name] = text[m[2*i]:m[2*i+1]]
			}
		}

		plain(text[last:m[0]])
		switch {
		case group["code"] != "":
			out = append(out, richInlineJSON{Type: "text", Text: group["code"], Style: style(richStyleJSON{Code: true})})
		case group["bold"] != "":
			out = append(out, richInlineJSON{Type: "text", Text: group["bold"], Style: style(richStyleJSON{Bold: true})})
		case group["mdurl"] != "":
			out = append(out, richInlineJSON{Type: "link", Text: group["mdtext"], URL: group["mdurl"], Style: style(richStyleJSON{})})
		case group["url"] != "":
			out = append(out, richInlineJSON{Type: "link", Text: group["label"], URL: group["url"], Style: style(richStyleJSON{})})
		case group["user"] != "":
			out = append(out, richInlineJSON{Type: "user", UserID: group["user"]})
		case group["channel"] != "":
			out = append(out, richInlineJSON{Type: "channel", ChannelID: group["channel"]})
		case group["usergroup"] != "":
			out = append(out, richInlineJSON{Type: "usergroup", UsergroupID: group["usergroup"]})
		case group["broadcast"] != "":
			out = append(out, richInlineJSON{Type: "broadcast", Range: group["broadcast"]})
		}
		last = m[1]
	}
	plain(text[last:])

	// Slack rejects a rich text element with empty text.
	if len(out) == 0 {
		out = append(out, richInlineJSON{Type: "text", Text: " "})
	}
	return out
}
