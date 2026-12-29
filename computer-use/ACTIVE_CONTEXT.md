# `active_context` — computer-use daemon contract (G3b)

The Swift helper (`Alma Computer Use`, `computer-use/src/ActiveContext.swift`) answers a
read-only question over its unix socket (NDJSON, same framing as every other verb):

> **What is the user looking at right now?**

It reads the Accessibility tree of the frontmost (or a named) app —
`AXDocument`, `AXSelectedText` / `AXSelectedTextRange`, and the terminal's
`AXTextArea` buffer. **No screenshot, no synthetic input, no `activate`, no focus
change.** It exists so `alma app context --json` can fill the local half of
`{ appId, bundleId, windowTitle, filePath, lineRange, selection, diagnostics, terminalTail }`
in well under 500 ms.

## Request

```json
{"id":"1","cmd":"active_context","args":{"bundle":"com.apple.Terminal","budget_ms":300,"max_chars":2000}}
```

All args are optional:

| arg | type | default | meaning |
| :--- | :--- | :--- | :--- |
| `bundle` | string | — | target app bundle id (`bundleId` accepted as an alias — server-go's `ProbeActiveContext` sends it that way); omit → the frontmost app |
| `pid` | int | — | target app pid (wins over `bundle`) |
| `budget_ms` | int | `300` | total read budget, clamped `50…450`; per-AX-call messaging timeout is derived from it |
| `max_chars` | int | `2000` | cap on `selection`, `terminalTail`, `documentText`, clamped `64…20000` |

The call is bounded: every AX round-trip carries a messaging timeout and the
collector checks the deadline between steps. A wedged target app therefore costs
one timeout, not the whole call — the reply simply carries `timedOut: true` and
whatever was read so far.

## Response `data`

| field | type | meaning |
| :--- | :--- | :--- |
| `bundleId` | string \| null | target app bundle id |
| `appName` | string \| null | target app localized name |
| `pid` | int | target pid |
| `isFrontmost` | bool | target is the frontmost application |
| `kind` | `terminal` \| `browser` \| `document` \| `other` | coarse classification |
| `windowTitle` | string \| null | focused window `AXTitle` |
| `cgWindowId` | int \| null | `CGWindowID` of the focused window (0/absent when unknown) |
| `filePath` | string \| null | from `AXDocument` (`file://` decoded, absolute path); for a terminal this is its working directory; for a web page null |
| `url` | string \| null | from `AXDocument` or the focused `AXWebArea`'s `AXURL` (`http(s)://` only) |
| `selection` | string \| null | `AXSelectedText` of the focused control, capped to `max_chars` |
| `selectionRange` | `{location,length}` \| null | raw `AXSelectedTextRange` (UTF-16 code units; `length:0` = caret) |
| `lineRange` | `[start, end]` \| null | 1-based inclusive line numbers covered by `selectionRange` (two-element array, as `alma app context` prints `file: path:start-end`); a caret gives `start == end`; computed from the focused control's value, null when unavailable or for a terminal |
| `documentText` | string \| null | focused text control's `AXValue`, capped to the **first** `max_chars`; not filled for terminals |
| `terminalTail` | string \| null | terminal buffer's `AXValue`, capped to the **last** `max_chars` |
| `source` | string | always `"ax"` |
| `truncated` | bool | any of `selection` / `terminalTail` / `documentText` was cut to `max_chars` |
| `timedOut` | bool | the budget ran out before the reads finished (the rest of the payload is partial) |
| `snapshotSha256` | string | 64-char lowercase hex, see below |
| `latencyMs` | int | server-side collection time |
| `capturedAt` | string | ISO-8601 UTC with milliseconds |

Every key is always present; unknown values are `null`.

### `snapshotSha256`

SHA-256 (lowercase hex) of the six returned strings — `bundleId`, `filePath`,
`windowTitle`, `selection`, `terminalTail`, `documentText` — joined with U+001F
(ASCII Unit Separator), absent fields as `""`, in that exact order, over the
**truncated** values the reply carries. It covers exactly the captured text, so
a caller can recompute it (`QcPeerSnapshot.SnapshotSha256`, M2 baseline check).

## Errors

| `error.code` | when | `alma app context` must render |
| :--- | :--- | :--- |
| `ax_not_granted` | `AXIsProcessTrusted()` is false | `缺少 macOS 辅助功能/自动化权限` |
| `app_not_found` | `bundle` / `pid` matches no running app | (no context) |

A locked screen is **not** an error: the reply carries
`bundleId: "com.apple.loginwindow"`, null content fields, and the caller treats
it as "no window". If the caller's wall clock passes 500 ms it prints
`上下文采集超时（>500ms）· 已中止` itself — the daemon never exceeds `budget_ms`
by more than one per-call AX timeout.

## Lazily-built trees (VS Code / Cursor / Chromium)

Chromium- and Electron-based apps do not publish an AX tree until nudged. When
the tree comes back empty for a bundle in `ActiveContext.lazyAXBundles`, the
command calls the daemon's existing `AXBridge.setEnhancedUI(app, on: true)` —
the same `AXEnhancedUserInterface` / `AXManualAccessibility` attributes `snap`
sets — and polls for the focused control for at most 150 ms of the budget.
This never touches focus and is restored when the daemon exits. The nudge is
remembered per pid for 3 min: a tree that woke without a focused control
(Chromium app whose window is not key) is not re-polled on every call, so only
the first call pays the poll.

**Known AX limit:** VS Code's `AXDocument` is its editor document URL, not the
open file's path, so `filePath` for an editor is filled from the IDE companion
bridge (G3), not from AX. Native document apps (Xcode, TextEdit, Ghostty,
Terminal, iTerm2, Notes) fill `filePath` / `selection` / `terminalTail` from AX.
