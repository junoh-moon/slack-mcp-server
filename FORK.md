# Fork notes

This fork of [korotovsky/slack-mcp-server](https://github.com/korotovsky/slack-mcp-server) bundles open upstream pull requests and a few fixes while upstream is not merging. Images: `ghcr.io/junoh-moon/slack-mcp-server:<tag>` and `:latest`, built on tag push by `.github/workflows/release-image.yaml`.

## Upstream pull requests merged

| PR | What it adds |
|---|---|
| [#361](https://github.com/korotovsky/slack-mcp-server/pull/361) | Block text is kept when a message also has a text fallback (bot and integration messages) |
| [#373](https://github.com/korotovsky/slack-mcp-server/pull/373) | `conversations_update_message` and `conversations_delete_message` (opt-in: `SLACK_MCP_UPDATE_MESSAGE_TOOL`, `SLACK_MCP_DELETE_MESSAGE_TOOL`) |
| [#334](https://github.com/korotovsky/slack-mcp-server/pull/334) | `file_upload` (opt-in: `SLACK_MCP_FILE_UPLOAD_TOOL`, `SLACK_MCP_FILE_UPLOAD_PATHS`) |
| [#364](https://github.com/korotovsky/slack-mcp-server/pull/364) | `SLACK_MCP_ATTACHMENT_MAX_BYTES` and `SLACK_MCP_ATTACHMENT_DIR` for `attachment_get_data` |

## Fork changes

- Table blocks are read as pipe-separated rows. `raw_text` and `raw_number` cells, which slack-go v0.19 drops, are rewritten into `rich_text` in API responses before decoding (`pkg/transport/table_cells.go`).
- Image blocks and attachment `image_url` / `thumb_url` (Grafana alert snapshots) appear as `Image: <url>`.
- The `blocks` argument of `conversations_add_message` is sent verbatim, so table blocks no longer fail with `invalid_blocks` (upstream issue #349).
- In `text/markdown`, the first GFM table is sent as a native table block.
- The npm/DXT release and integration test workflows are removed; they need upstream secrets.

slack-go stays at v0.19 because `takara2314/slack-go-util` pins it; later slack-go versions model all table cell types and would make the transport rewrite unnecessary.
