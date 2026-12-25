---
id: penpot_frame
title: "penpot_frame"
sidebar_label: "penpot_frame"
---

# penpot_frame

Read the layout specification of one Penpot frame: sizes, layout, applied tokens and layers

## Input Schema

```json
{
  "properties": {
    "depth": {
      "description": "How many levels of layers to include; default: as many as fit",
      "type": "integer"
    },
    "file_id": {
      "description": "Design file id, from penpot_files or a Penpot link",
      "type": "string"
    },
    "frame_id": {
      "description": "Frame (board) id, from penpot_frames or a Penpot link",
      "type": "string"
    },
    "page_id": {
      "description": "Page id, from penpot_pages or a Penpot link",
      "type": "string"
    }
  },
  "required": [
    "file_id",
    "page_id",
    "frame_id"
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
      "depth": 1,
      "file_id": "DEV_STATUS.md",
      "frame_id": "sample",
      "page_id": "sample"
    },
    "name": "penpot_frame"
  }
}
```

### CLI

```bash
dendrite mcp call penpot_frame '{"depth":1,"file_id":"DEV_STATUS.md","frame_id":"sample","page_id":"sample"}'
```
