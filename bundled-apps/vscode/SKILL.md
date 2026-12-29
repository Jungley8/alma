---
name: app-vscode
description: Read the active file, selection, and diagnostics from Visual Studio Code through the Connected App gateway.
allowed-tools:
  - Bash
---

# Visual Studio Code

Visual Studio Code is a local companion app read through the `companion-ipc` driver (the Alma Companion extension on a local socket).

## Usage

```bash
# Active editor: filePath, lineRange, selection, diagnostics
alma app context --app vscode --json
alma app call vscode list_editors --input '{}'
alma app call vscode diagnostics --input '{"filePath":"src/app.ts"}'
```

## Rules

- M1 is read-only: only `active_context`, `list_editors`, and `diagnostics` pass. `preview_patch` (draft) and `apply_edit` (commit) are declared but return 403 `not_implemented_m1`.
- Do not edit files on disk directly from this skill; wait for the M2 preview card.
- Read the selection through `alma app context` instead of asking the user to paste code.
- If the extension socket is unavailable, report that Visual Studio Code is not connected rather than retrying.
