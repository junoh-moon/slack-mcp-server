package text

import (
	"encoding/json"
	"testing"

	"github.com/slack-go/slack"
)

func mustBlocks(t *testing.T, raw string) slack.Blocks {
	t.Helper()
	var blocks slack.Blocks
	if err := json.Unmarshal([]byte(raw), &blocks); err != nil {
		t.Fatalf("unmarshal blocks: %v", err)
	}
	return blocks
}

func TestBlocksToTextTable(t *testing.T) {
	blocks := mustBlocks(t, `[{"type":"table","rows":[
		[{"type":"rich_text","elements":[{"type":"rich_text_section","elements":[{"type":"text","text":"Service","style":{"bold":true}}]}]},
		 {"type":"rich_text","elements":[{"type":"rich_text_section","elements":[{"type":"text","text":"Status"}]}]}],
		[{"type":"rich_text","elements":[{"type":"rich_text_section","elements":[{"type":"text","text":"api"}]}]},
		 null],
		[{"type":"rich_text","elements":[{"type":"rich_text_section","elements":[{"type":"text","text":"a|b\nc"}]}]},
		 {"type":"rich_text","elements":[{"type":"rich_text_section","elements":[{"type":"text","text":"ok"}]}]}],
		[{"type":"rich_text","elements":[{"type":"rich_text_section","elements":[{"type":"user","user_id":"U012"},{"type":"text","text":" "},{"type":"emoji","name":"fire"}]}]},
		 {"type":"rich_text","elements":[{"type":"rich_text_section","elements":[{"type":"link","url":"https://example.com/pr/1","text":"PR"},{"type":"text","text":" "},{"type":"channel","channel_id":"C034"},{"type":"usergroup","usergroup_id":"S08"}]}]}]
	]}]`)

	want := "| Service | Status |\n| api |  |\n| a\\|b c | ok |\n| <@U012> :fire: | [PR](https://example.com/pr/1) <#C034><!subteam^S08> |"
	if got := BlocksToText(blocks); got != want {
		t.Errorf("BlocksToText() =\n%q\nwant\n%q", got, want)
	}
}

func TestBlocksToTextImage(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "image_url_with_alt_text",
			raw:  `[{"type":"image","image_url":"https://example.com/panel.png","alt_text":"CPU panel"}]`,
			want: "Image: CPU panel (https://example.com/panel.png)",
		},
		{
			name: "slack_file_id_only",
			raw:  `[{"type":"image","slack_file":{"id":"F0123"},"alt_text":""}]`,
			want: "Image: slack file F0123",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := BlocksToText(mustBlocks(t, tt.raw)); got != tt.want {
				t.Errorf("BlocksToText() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestMessageTextKeepsTableBehindFallback(t *testing.T) {
	blocks := mustBlocks(t, `[{"type":"table","rows":[
		[{"type":"rich_text","elements":[{"type":"rich_text_section","elements":[{"type":"text","text":"p99"}]}]},
		 {"type":"rich_text","elements":[{"type":"rich_text_section","elements":[{"type":"text","text":"120ms"}]}]}]
	]}]`)

	want := "Latency report. | p99 | 120ms |"
	if got := MessageText("Latency report.", blocks); got != want {
		t.Errorf("MessageText() = %q, want %q", got, want)
	}
}

func TestAttachmentToTextImage(t *testing.T) {
	tests := []struct {
		name string
		att  slack.Attachment
		want string
	}{
		{
			name: "grafana_alert_image",
			att: slack.Attachment{
				Title:    "[FIRING:1] HighCPU",
				Text:     "cpu > 90%",
				ImageURL: "https://grafana.example.com/render/panel.png",
			},
			want: "Title: [FIRING:1] HighCPU; Text: cpu > 90%; Image: https://grafana.example.com/render/panel.png",
		},
		{
			name: "link_preview_thumbnail_is_left_out",
			att:  slack.Attachment{Text: "preview", ThumbURL: "https://example.com/thumb.png"},
			want: "Text: preview",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := AttachmentToText(tt.att); got != tt.want {
				t.Errorf("AttachmentToText() = %q, want %q", got, tt.want)
			}
		})
	}
}
