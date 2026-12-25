---
id: penpot_tokens_css
title: "penpot_tokens_css"
sidebar_label: "penpot_tokens_css"
---

# penpot_tokens_css

Render the design tokens of a Penpot file as CSS custom properties

## Input Schema

```json
{
  "properties": {
    "file_id": {
      "description": "Design file id, from penpot_files or a Penpot link",
      "type": "string"
    }
  },
  "required": [
    "file_id"
  ],
  "type": "object"
}
```

## Example Call

### JSON-RPC

```json
{
  "id": 1,
  "jsonrpc": "2.0",
  "method": "tools/call",
  "params": {
    "arguments": {
      "file_id": "DEV_STATUS.md"
    },
    "name": "penpot_tokens_css"
  }
}
```

### CLI

```bash
dendrite mcp call penpot_tokens_css '{"file_id":"DEV_STATUS.md"}'
```
