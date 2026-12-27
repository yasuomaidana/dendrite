---
id: penpot_tokens
title: "penpot_tokens"
sidebar_label: "penpot_tokens"
---

# penpot_tokens

List the design tokens of a Penpot file: name, type, value and set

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
    "name": "penpot_tokens"
  }
}
```

### CLI

```bash
dendrite mcp call penpot_tokens '{"file_id":"DEV_STATUS.md","offset":1,"query":"sample"}'
```
