# Connected Apps — `app.json` contract (M1)

Single-driver manifest contract for `bundled-apps/<id>/app.json` and `~/.config/alma/apps/<id>/app.json`.
Types + validator live in `app-manifest.ts`, the JSON Schema (Draft 2020-12, including `$defs/triggerTemplate`)
lives in `app.schema.json`, and Codex / Gemini package importers live in `importers.ts`.

## Rules enforced by `validateAppManifest` / `parseAppManifest`

- `driver` is **one** value from `oauth-mcp | stdio-mcp | companion-ipc | browser-iab | macos-cu | native-bridge`.
  Arrays, `drivers`, `fallbackDriver`, `fallback`, illegal enums, and a `driver`/`endpoint.kind` mismatch are rejected.
  Missing required fields use the pinned copy `应用包声明缺失必需字段: <appId>.<field>`; dual declarations use
  `驱动声明冲突: <appId> 同时声明 <a> 与 <b>`.
- `apple-notes` is bound to `macos-cu` and every verb in its `riskMap` must be `read`.
- `auth` is `oauth` (only for `oauth-mcp`) or `local` (all other drivers):
  - `readScopes` / `writeScopes` are separate lists, may not overlap, and neither may contain `offline_access` or `*`.
  - M1 connect issues `m1ConnectScopes(manifest)` (`readScopes` only); `validateM1ScopeRequest` rejects any write scope.
- `riskMap` values are `read | draft | commit`. An undeclared verb fails closed as `commit`
  (`classifyAppVerb`), and `isM1CallAllowed` only passes declared `read` verbs.
- `triggers[]` mirrors `design/connected-apps/trigger-bus.md` §3 (`$defs/triggerTemplate`): `source`, `eventTypes`,
  `inputs` (the `filterSchema` that drives the form), `match`, `dedupeKey`, `prompt`, `targets`, optional `verify`.
  M1 declares and validates only; no runtime is wired.
- `intents[]` (macos-cu only) declare `urlTemplate`, parameter whitelist (`params[].urlSafe: true`), and the
  `CFBundleURLSchemes` allowlist (`schemes`). Expand only through `expandAppIntentUrl`, which `urlSafe` encodes
  every value and refuses schemes outside the allowlist.

## Bundled apps (first six)

| id | group | driver | notes |
| :--- | :--- | :--- | :--- |
| `apple-notes` | local | `macos-cu` | read-only, Accessibility; `notes://` / `applenotes:` intents |
| `apple-calendar` | local | `native-bridge` | EventKit via `caltool`; `calendar-soon` trigger template |
| `vscode` | local | `companion-ipc` | IDE companion socket; read verbs + `preview_patch` draft, `apply_edit` commit |
| `github` | cloud | `oauth-mcp` | remote MCP `https://api.githubcopilot.com/mcp`; `ci-failure`, `review-requested` templates |
| `linear` | cloud | `oauth-mcp` | remote MCP `https://mcp.linear.app/mcp`; `issue-assigned` template |
| `slack` | cloud | `oauth-mcp` | remote MCP `https://mcp.slack.com/mcp`; `app-mention` template |

## Importers

`importCodexPlugin(pluginJson, { appJson })` and `importGeminiExtension(extensionJson)` map external package
metadata to a manifest draft and run it through `validateAppManifest`. Iframe widget fields (`visualize`, `widget`,
`widgets`, `iframe`, `ui`, `screenshots`) are dropped and reported in `dropped`; MCP server env values are never copied
(only env names). A source with no resolvable driver or endpoint returns `ok: false` rather than falling back.
