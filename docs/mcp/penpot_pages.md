---
id: penpot_pages
title: "penpot_pages"
sidebar_label: "penpot_pages"
---

# penpot_pages

List the pages of a Penpot design file

## Input Schema

```json
{
  "properties": {
    "file_id": {
      "description": "Design file id, from penpot_files or a Penpot link",
      "type": "string"
    },
    "offset": {
      "description": "Continue a list: the next_offset of the previous answer",
      "type": "integer"
    },
    "query": {
      "description": "Keep only the items whose name contains this text, ignoring case",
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
      "file_id": "DEV_STATUS.md",
      "offset": 1,
      "query": "sample"
    },
    "name": "penpot_pages"
  }
}
```

### CLI

```bash
dendrite mcp call penpot_pages '{"file_id":"DEV_STATUS.md","offset":1,"query":"sample"}'
```
