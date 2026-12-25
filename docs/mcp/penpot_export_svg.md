---
id: penpot_export_svg
title: "penpot_export_svg"
sidebar_label: "penpot_export_svg"
---

# penpot_export_svg

Export one Penpot frame as SVG

## Input Schema

```json
{
  "properties": {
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
      "file_id": "DEV_STATUS.md",
      "frame_id": "sample",
      "page_id": "sample"
    },
    "name": "penpot_export_svg"
  }
}
```

### CLI

```bash
dendrite mcp call penpot_export_svg '{"file_id":"DEV_STATUS.md","frame_id":"sample","page_id":"sample"}'
```
