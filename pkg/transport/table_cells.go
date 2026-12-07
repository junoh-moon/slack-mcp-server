package transport

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// tableCellsTransport rewrites raw_text and raw_number table cells in Slack
// Web API responses into rich_text cells. slack-go v0.19 models every table
// cell as a RichTextBlock, so the text of the two raw cell types is lost when
// a message is decoded. A later slack-go models all three cell types, but
// slack-go-util still pins v0.19, so the cells are fixed on the wire instead.
type tableCellsTransport struct {
	next http.RoundTripper
}

func (t *tableCellsTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.next.RoundTrip(req)
	if err != nil || resp.StatusCode != http.StatusOK ||
		!strings.Contains(req.URL.Path, "/api/") ||
		!strings.Contains(resp.Header.Get("Content-Type"), "application/json") ||
		resp.Header.Get("Content-Encoding") != "" {
		return resp, err
	}

	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		return nil, err
	}
	if rewritten, ok := rewriteRawTableCells(body); ok {
		body = rewritten
		resp.Header.Set("Content-Length", strconv.Itoa(len(body)))
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	resp.ContentLength = int64(len(body))
	return resp, nil
}

// rewriteRawTableCells returns the body with raw table cells turned into
// rich_text cells, or false when there was nothing to rewrite.
func rewriteRawTableCells(body []byte) ([]byte, bool) {
	if !bytes.Contains(body, []byte(`"raw_text"`)) && !bytes.Contains(body, []byte(`"raw_number"`)) {
		return nil, false
	}

	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var doc any
	if err := dec.Decode(&doc); err != nil {
		return nil, false
	}
	if !rewriteTables(doc) {
		return nil, false
	}

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(doc); err != nil {
		return nil, false
	}
	return buf.Bytes(), true
}

func rewriteTables(v any) bool {
	changed := false
	switch node := v.(type) {
	case map[string]any:
		if node["type"] == "table" {
			rows, _ := node["rows"].([]any)
			for _, row := range rows {
				cells, _ := row.([]any)
				for i, cell := range cells {
					if rich := rawCellToRichText(cell); rich != nil {
						cells[i] = rich
						changed = true
					}
				}
			}
		}
		for _, child := range node {
			changed = rewriteTables(child) || changed
		}
	case []any:
		for _, child := range node {
			changed = rewriteTables(child) || changed
		}
	}
	return changed
}

func rawCellToRichText(cell any) map[string]any {
	c, ok := cell.(map[string]any)
	if !ok {
		return nil
	}

	text, _ := c["text"].(string)
	switch c["type"] {
	case "raw_text":
	case "raw_number":
		if text == "" {
			if n, ok := c["value"].(json.Number); ok {
				text = n.String()
			}
		}
	default:
		return nil
	}

	return map[string]any{
		"type": "rich_text",
		"elements": []any{map[string]any{
			"type":     "rich_text_section",
			"elements": []any{map[string]any{"type": "text", "text": text}},
		}},
	}
}
