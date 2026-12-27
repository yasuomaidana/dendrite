---
id: penpot_frames
title: "penpot_frames"
sidebar_label: "penpot_frames"
---

# penpot_frames

List the frames (boards) of a Penpot file or of one page, without their layers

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
    "page_id": {
      "description": "Page id, from penpot_pages or a Penpot link",
      "type": "string"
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
      "page_id": "sample",
      "query": "sample"
    },
    "name": "penpot_frames"
  }
}
```

### CLI

```bash
dendrite mcp call penpot_frames '{"file_id":"DEV_STATUS.md","offset":1,"page_id":"sample","query":"sample"}'
```
