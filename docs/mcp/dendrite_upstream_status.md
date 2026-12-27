---
id: dendrite_upstream_status
title: "dendrite_upstream_status"
sidebar_label: "dendrite_upstream_status"
---

# dendrite_upstream_status

Which upstream servers are running, and why the others are not

## Input Schema

```json
{
  "properties": {},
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
    "arguments": {},
    "name": "dendrite_upstream_status"
  }
}
```

### CLI

```bash
dendrite mcp call dendrite_upstream_status
```
