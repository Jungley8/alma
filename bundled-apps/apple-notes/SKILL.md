---
name: app-apple-notes
description: Read the note or selection in Apple Notes through the Connected App read-only gateway.
allowed-tools:
  - Bash
---

# Apple Notes

Apple Notes is a local companion app read through the read-only `macos-cu` driver (Accessibility API, no EventKit).

## Usage

```bash
# Current selection / visible note in the frontmost Notes window
alma app context --app apple-notes --json

# Read verbs (all read-only in M1)
alma app call apple-notes list_folders --input '{}'
alma app call apple-notes list_notes --input '{"folder":"Notes"}'
alma app call apple-notes search_notes --input '{"query":"budget"}'
alma app call apple-notes read_note --input '{"identifier":"<note-id>"}'
```

## Rules

- M1 is read-only: every verb is `read`. Do not attempt writes; the gateway rejects anything else with 403 `not_implemented_m1`.
- Never ask the user to paste note contents into a command. Read through `alma app` so the capture stays under the permission gate.
- If the app reports `ax_not_granted`, tell the user to grant Accessibility access in System Settings; do not retry in a loop.
- `notes://` / `applenotes:` links come from the `show-note` URL intent and only accept the whitelisted `identifier` parameter.
