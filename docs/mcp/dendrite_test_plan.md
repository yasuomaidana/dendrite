---
id: dendrite_test_plan
title: "dendrite_test_plan"
sidebar_label: "dendrite_test_plan"
---

# dendrite_test_plan

Plan a test before writing it: break a description into typed steps (given/when/then) and bind each step to a test helper the project already has (REUSE, with its import and file:line) or propose a new one (CREATE_NEW, with kind, name and path). Reuse the REUSE helpers; write helpers only for CREATE_NEW

## Input Schema

```json
{
  "properties": {
    "description": {
      "description": "What the test should do, in plain words or Gherkin",
      "type": "string"
    },
    "lang": {
      "description": "Language of new helpers: go, rust or ts (default: ts)",
      "type": "string"
    },
    "no_local": {
      "description": "Skip local models",
      "type": "boolean"
    },
    "offline": {
      "description": "Never use paid gateway models",
      "type": "boolean"
    },
    "project_path": {
      "description": "Project whose test helpers are searched (default: '.')",
      "type": "string"
    }
  },
  "required": [
    "description"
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
      "description": "sample",
      "lang": "ts",
      "no_local": false,
      "offline": false,
      "project_path": "'.'"
    },
    "name": "dendrite_test_plan"
  }
}
```

### CLI

```bash
dendrite mcp call dendrite_test_plan '{"description":"sample","lang":"ts","no_local":false,"offline":false,"project_path":"'.'"}'
```
