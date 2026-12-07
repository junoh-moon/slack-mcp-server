package transport

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/slack-go/slack"
)

const historyWithRawCells = `{"ok":true,"messages":[{"type":"message","ts":"1.000001","text":"report","blocks":[
	{"type":"table","rows":[
		[{"type":"raw_text","text":"Host <a>"},{"type":"raw_text","text":"CPU"}],
		[{"type":"raw_text","text":"web-1"},{"type":"raw_number","value":93.5}],
		[{"type":"raw_text","text":"web-2"},{"type":"raw_number","value":7,"text":"7%"}]
	]}
]}]}`

func roundTrip(t *testing.T, path, contentType, body string) []byte {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", contentType)
		_, _ = io.WriteString(w, body)
	}))
	defer srv.Close()

	client := &http.Client{Transport: &tableCellsTransport{next: http.DefaultTransport}}
	resp, err := client.Get(srv.URL + path)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if resp.ContentLength != int64(len(got)) {
		t.Errorf("ContentLength = %d, body has %d bytes", resp.ContentLength, len(got))
	}
	return got
}

func TestTableCellsTransportRewritesRawCells(t *testing.T) {
	body := roundTrip(t, "/api/conversations.history", "application/json; charset=utf-8", historyWithRawCells)

	var decoded struct {
		Messages []slack.Message `json:"messages"`
	}
	if err := json.Unmarshal(body, &decoded); err != nil {
		t.Fatalf("decode rewritten body: %v", err)
	}
	table, ok := decoded.Messages[0].Blocks.BlockSet[0].(*slack.TableBlock)
	if !ok {
		t.Fatalf("first block is %T, want *slack.TableBlock", decoded.Messages[0].Blocks.BlockSet[0])
	}

	want := [][]string{{"Host <a>", "CPU"}, {"web-1", "93.5"}, {"web-2", "7%"}}
	for r, row := range want {
		for c, text := range row {
			section := table.Rows[r][c].Elements[0].(*slack.RichTextSection)
			got := section.Elements[0].(*slack.RichTextSectionTextElement).Text
			if got != text {
				t.Errorf("cell [%d][%d] = %q, want %q", r, c, got, text)
			}
		}
	}
}

func TestTableCellsTransportLeavesOtherResponsesAlone(t *testing.T) {
	tests := []struct {
		name        string
		path        string
		contentType string
		body        string
	}{
		{"no_raw_cells", "/api/conversations.history", "application/json", `{"ok":true,"messages":[{"text":"a  <b>"}]}`},
		{"not_an_api_call", "/files-pri/T1-F1/data.json", "application/json", historyWithRawCells},
		{"not_json", "/api/conversations.history", "text/plain", historyWithRawCells},
		{"invalid_json", "/api/conversations.history", "application/json", `{"raw_text"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := string(roundTrip(t, tt.path, tt.contentType, tt.body)); got != tt.body {
				t.Errorf("body changed:\n%s\nwant\n%s", got, tt.body)
			}
		})
	}
}
