---
id: penpot_files
title: "penpot_files"
sidebar_label: "penpot_files"
---

# penpot_files

List the Penpot design files that can be read

## Input Schema

```json
{
  "properties": {
    "offset": {
      "description": "Continue a list: the next_offset of the previous answer",
      "type": "integer"
    },
    "query": {
      "description": "Keep only the items whose name contains this text, ignoring case",
      "type": "string"
    }
  },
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
      "offset": 1,
      "query": "sample"
    },
    "name": "penpot_files"
  }
}
```

### CLI

```bash
dendrite mcp call penpot_files '{"offset":1,"query":"sample"}'
```
