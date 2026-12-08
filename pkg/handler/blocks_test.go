package handler

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/slack-go/slack"
)

func marshalBlocks(t *testing.T, blocks []slack.Block) string {
	t.Helper()
	out, err := json.Marshal(blocks)
	if err != nil {
		t.Fatalf("marshal blocks: %v", err)
	}
	return string(out)
}

func TestParseRawBlocksPassesTableThrough(t *testing.T) {
	// Both payloads from upstream issue #349 that slack-go v0.19 mangles.
	input := `[{"type":"table","block_id":"t1","rows":[[{"type":"raw_text","text":"Header A"},{"type":"raw_number","value":42}]],"column_settings":[{"is_wrapped":true}]},{"type":"divider"}]`

	blocks, err := parseRawBlocks([]byte(input))
	if err != nil {
		t.Fatalf("parseRawBlocks: %v", err)
	}
	if len(blocks) != 2 || blocks[0].BlockType() != slack.MBTTable || blocks[0].ID() != "t1" || blocks[1].BlockType() != slack.MBTDivider {
		t.Fatalf("unexpected blocks: %+v", blocks)
	}

	var want bytes.Buffer
	if err := json.Compact(&want, []byte(input)); err != nil {
		t.Fatal(err)
	}
	if got := marshalBlocks(t, blocks); got != want.String() {
		t.Errorf("marshalled blocks =\n%s\nwant\n%s", got, want.String())
	}
}

func TestParseRawBlocksErrors(t *testing.T) {
	for name, input := range map[string]string{
		"not_an_array": `{"type":"divider"}`,
		"missing_type": `[{"text":"x"}]`,
		"invalid_json": `[{"type":`,
		"non_object":   `["divider"]`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := parseRawBlocks([]byte(input)); err == nil {
				t.Error("expected an error")
			}
		})
	}
}

func TestMarkdownToBlocksTable(t *testing.T) {
	md := "Weekly report\n\n| Service | p99 | Note |\n|:--|--:|:-:|\n| `api` | 120ms | **slow** |\n| [web](https://example.com) | 80ms \\| ok |\n\nThanks"

	blocks, err := markdownToBlocks(md)
	if err != nil {
		t.Fatalf("markdownToBlocks: %v", err)
	}
	if len(blocks) != 3 || blocks[0].BlockType() != slack.MBTSection || blocks[1].BlockType() != slack.MBTTable || blocks[2].BlockType() != slack.MBTSection {
		types := make([]string, len(blocks))
		for i, b := range blocks {
			types[i] = string(b.BlockType())
		}
		t.Fatalf("block types = %v, want [section table section]", types)
	}

	var table struct {
		Rows [][]struct {
			Type     string `json:"type"`
			Elements []struct {
				Elements []struct {
					Type  string `json:"type"`
					Text  string `json:"text"`
					URL   string `json:"url"`
					Style *struct {
						Bold bool `json:"bold"`
						Code bool `json:"code"`
					} `json:"style"`
				} `json:"elements"`
			} `json:"elements"`
		} `json:"rows"`
		ColumnSettings []struct {
			Align string `json:"align"`
		} `json:"column_settings"`
	}
	tableJSON, err := json.Marshal(blocks[1])
	if err != nil {
		t.Fatalf("marshal table: %v", err)
	}
	if err := json.Unmarshal(tableJSON, &table); err != nil {
		t.Fatalf("decode table: %v", err)
	}

	if len(table.Rows) != 3 || len(table.Rows[0]) != 3 {
		t.Fatalf("table is %dx%d, want 3x3", len(table.Rows), len(table.Rows[0]))
	}
	header := table.Rows[0][0].Elements[0].Elements[0]
	if header.Text != "Service" || header.Style == nil || !header.Style.Bold {
		t.Errorf("header cell = %+v, want bold Service", header)
	}
	code := table.Rows[1][0].Elements[0].Elements[0]
	if code.Text != "api" || code.Style == nil || !code.Style.Code || code.Style.Bold {
		t.Errorf("code cell = %+v, want code-only api", code)
	}
	link := table.Rows[2][0].Elements[0].Elements[0]
	if link.Type != "link" || link.URL != "https://example.com" || link.Text != "web" {
		t.Errorf("link cell = %+v", link)
	}
	if escaped := table.Rows[2][1].Elements[0].Elements[0].Text; escaped != "80ms | ok" {
		t.Errorf("escaped pipe cell = %q, want %q", escaped, "80ms | ok")
	}
	if empty := table.Rows[2][2].Elements[0].Elements[0].Text; empty != " " {
		t.Errorf("padded cell = %q, want a single space", empty)
	}
	gotAligns := []string{}
	for _, s := range table.ColumnSettings {
		gotAligns = append(gotAligns, s.Align)
	}
	if strings.Join(gotAligns, ",") != "left,right,center" {
		t.Errorf("column aligns = %v, want [left right center]", gotAligns)
	}
}

func TestMarkdownToBlocksWithoutNativeTable(t *testing.T) {
	tests := map[string]string{
		"no_table":                         "just | a pipe\nand text",
		"table_in_fence":                   "```\n| a | b |\n|---|---|\n| 1 | 2 |\n```",
		"horizontal_rule":                  "above\n---\nbelow",
		"column_mismatch":                  "| a | b |\n|---|\n| 1 | 2 |",
		"too_many_columns":                 "|" + strings.Repeat(" c |", 21) + "\n|" + strings.Repeat("---|", 21),
		"table_in_list":                    "1. step\n\n   | a | b |\n   |---|---|\n   | 1 | 2 |\n\n2. next",
		"tilde_line_inside_backtick_fence": "```go\n~~~\n| a | b |\n|---|---|\n| 1 | 2 |\n```",
	}
	for name, md := range tests {
		t.Run(name, func(t *testing.T) {
			blocks, err := markdownToBlocks(md)
			if err != nil {
				t.Fatalf("markdownToBlocks: %v", err)
			}
			for _, b := range blocks {
				if b.BlockType() == slack.MBTTable {
					t.Errorf("unexpected table block for %q", md)
				}
			}
		})
	}
}

func TestMarkdownToBlocksOnlyFirstTableIsNative(t *testing.T) {
	md := "| a | b |\n|---|---|\n| 1 | 2 |\n\n| c | d |\n|---|---|\n| 3 | 4 |"
	blocks, err := markdownToBlocks(md)
	if err != nil {
		t.Fatalf("markdownToBlocks: %v", err)
	}
	tables := 0
	for _, b := range blocks {
		if b.BlockType() == slack.MBTTable {
			tables++
		}
	}
	if tables != 1 || blocks[0].BlockType() != slack.MBTTable {
		t.Errorf("got %d table blocks (first %s), want exactly one leading table", tables, blocks[0].BlockType())
	}
	if !strings.Contains(marshalBlocks(t, blocks[1:]), "| c | d |") {
		t.Errorf("second table should stay markdown text: %s", marshalBlocks(t, blocks[1:]))
	}
}

func TestMarkdownToBlocksRowLimitFallsBack(t *testing.T) {
	md := "| n |\n|---|\n" + strings.Repeat("| x |\n", maxTableRows)
	blocks, err := markdownToBlocks(md)
	if err != nil {
		t.Fatalf("markdownToBlocks: %v", err)
	}
	for _, b := range blocks {
		if b.BlockType() == slack.MBTTable {
			t.Fatal("a table over the row limit must stay text")
		}
	}
}

func TestMarkdownToBlocksTableAfterInlineCodeFenceLine(t *testing.T) {
	// "```make build```" is inline code, not a fence opener, so the table
	// after it must still be converted.
	md := "```make build```\n\nResults:\n\n| a | b |\n|---|---|\n| 1 | 2 |"
	blocks, err := markdownToBlocks(md)
	if err != nil {
		t.Fatalf("markdownToBlocks: %v", err)
	}
	if last := blocks[len(blocks)-1]; last.BlockType() != slack.MBTTable {
		t.Errorf("last block is %s, want table", last.BlockType())
	}
}

func TestTableCellSlackSyntax(t *testing.T) {
	row := splitTableRow("| <https://github.com/x/pull/1|#1> | <@U012ABC> <!subteam^S08|team> | a < b |")
	if len(row) != 3 {
		t.Fatalf("splitTableRow() = %q, want 3 cells", row)
	}

	got, err := json.Marshal([]any{inlineMarkdown(row[0], false), inlineMarkdown(row[1], false), inlineMarkdown(row[2], false)})
	if err != nil {
		t.Fatal(err)
	}
	want := `[[{"type":"link","text":"#1","url":"https://github.com/x/pull/1"}],` +
		`[{"type":"user","user_id":"U012ABC"},{"type":"text","text":" "},{"type":"usergroup","usergroup_id":"S08"}],` +
		`[{"type":"text","text":"a < b"}]]`
	assertSameJSON(t, got, want)
}

// assertSameJSON compares decoded values, so escaping such as < for <
// does not matter.
func assertSameJSON(t *testing.T, got []byte, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal(got, &g); err != nil {
		t.Fatalf("decode got: %v", err)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatalf("decode want: %v", err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Errorf("JSON =\n%s\nwant\n%s", got, want)
	}
}

func TestTableCellMentionsAreNotStyledInHeader(t *testing.T) {
	got, err := json.Marshal(inlineMarkdown("<!here> owner", true))
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"type":"broadcast","range":"here"},{"type":"text","text":" owner","style":{"bold":true}}]`
	if string(got) != want {
		t.Errorf("header cell = %s, want %s", got, want)
	}
}
