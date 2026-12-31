import ApplicationServices
import AppKit
import Foundation

/// `cmd: "active_context"` — what the user is looking at right now, read
/// through the Accessibility API only: no screenshot, no synthetic input,
/// no `activate`, no focus change.
///
/// Wire contract (request `args`, all optional; response `data`). The full
/// contract lives in `computer-use/ACTIVE_CONTEXT.md`:
///
///   request:  { bundle?: String, pid?: Int, budget_ms?: Int, max_chars?: Int }
///     - bundle / pid  target app; neither → the frontmost application
///     - budget_ms     total read budget, default 300, clamped 50…450
///     - max_chars     cap on selection / terminalTail / documentText,
///                     default 2000, clamped 64…20000
///
///   response: {
///     bundleId, appName, pid, isFrontmost, kind,          // identity
///     windowTitle, cgWindowId,                            // window
///     filePath, url,                                      // location (AXDocument / AXURL)
///     selection, selectionRange{location,length}, lineRange{start,end},
///     documentText, terminalTail,                         // content
///     source: "ax", truncated, timedOut,
///     snapshotSha256, latencyMs, capturedAt
///   }
///
/// Errors: `ax_not_granted` (Accessibility permission missing),
/// `app_not_found` (bad bundle/pid). A slow app never hangs the call: the
/// budget is enforced by per-call AX messaging timeouts and deadline checks,
/// and the reply then carries `timedOut: true` with the fields read so far.
///
/// Only Chromium/Electron apps in `lazyAXBundles` get the daemon's existing
/// enhanced-UI nudge (`AXBridge.setEnhancedUI`) when their AX tree comes back
/// empty — the Chromium tree is built lazily after that flip. That sets two
/// AX attributes on the app element (as `snap` already does), never touches
/// focus, and is restored when the daemon shuts down.
enum ActiveContext {
    static let defaultBudgetMs = 300
    static let minBudgetMs = 50
    static let maxBudgetMs = 450
    static let defaultMaxChars = 2000
    static let minMaxChars = 64
    static let maxMaxChars = 20_000

    /// Apps whose AX tree Chromium builds lazily (only after the
    /// AXEnhancedUserInterface / AXManualAccessibility nudge).
    static let lazyAXBundles: Set<String> = [
        "com.microsoft.vscode", "com.microsoft.vscodeinsiders",
        "com.todesktop.230313mzl4w4u92", // Cursor
        "com.exafunction.windsurf",
        "md.obsidian",
        "com.microsoft.edgemac", "com.google.chrome", "org.chromium.chromium",
        "com.brave.browser", "company.thebrowser.browser", // Arc
        "com.tinyspeck.slackmacgap", "com.hnc.discord", "notion.id",
        "com.microsoft.teams2", "com.openai.chat",
        "com.github.electron",
    ]

    /// Terminal apps whose focused AXTextArea value is the session buffer.
    static let terminalBundles: Set<String> = [
        "com.apple.terminal", "com.googlecode.iterm2", "com.mitchellh.ghostty",
        "dev.warp.warp-stable", "org.alacritty", "net.kovidgoyal.kitty",
        "com.github.wez.wezterm", "co.zeit.hyper", "org.tabby",
        "com.raphaelamorim.rio", "com.termius-dmg.mac",
    ]

    static let textRoles: Set<String> = [
        "AXTextArea", "AXTextField", "AXSearchField", "AXComboBox",
    ]

    /// Per-pid note of the last lazy-tree nudge and whether it produced a
    /// focused control. A tree that woke without one (Chromium app whose
    /// window is not key) is not re-nudged / re-polled on every call.
    private static var wakeMemo: [pid_t: (at: UInt64, foundFocus: Bool)] = [:]
    private static let wakeLock = NSLock()
    private static let wakeMemoTTL: UInt64 = 180 * 1_000_000_000 // 3 min

    private static func noteWake(pid: pid_t, foundFocus: Bool) {
        wakeLock.lock()
        wakeMemo[pid] = (nowNs(), foundFocus)
        wakeLock.unlock()
    }

    private static func wakeWithoutFocusRecently(pid: pid_t) -> Bool {
        wakeLock.lock()
        defer { wakeLock.unlock() }
        guard let rec = wakeMemo[pid] else { return false }
        if nowNs() &- rec.at > wakeMemoTTL { wakeMemo.removeValue(forKey: pid); return false }
        return !rec.foundFocus
    }

    private static let isoFormatter: ISO8601DateFormatter = {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        f.timeZone = TimeZone(secondsFromGMT: 0)
        return f
    }()

    private static func nowNs() -> UInt64 { DispatchTime.now().uptimeNanoseconds }

    // MARK: - Thin AX attribute readers (bounded by `perCall`)

    private static func raw(_ el: AXUIElement, _ name: String, _ perCall: Float) -> CFTypeRef? {
        AXUIElementSetMessagingTimeout(el, perCall)
        var v: CFTypeRef?
        return AXUIElementCopyAttributeValue(el, name as CFString, &v) == .success ? v : nil
    }

    private static func str(_ el: AXUIElement, _ name: String, _ perCall: Float) -> String? {
        guard let v = raw(el, name, perCall) else { return nil }
        if let s = v as? String { return s }
        if let u = v as? URL { return u.absoluteString }
        return nil
    }

    private static func el(_ el: AXUIElement, _ name: String, _ perCall: Float) -> AXUIElement? {
        guard let v = raw(el, name, perCall), CFGetTypeID(v) == AXUIElementGetTypeID() else { return nil }
        return (v as! AXUIElement)
    }

    private static func range(_ el: AXUIElement, _ name: String, _ perCall: Float) -> NSRange? {
        guard let v = raw(el, name, perCall), CFGetTypeID(v) == AXValueGetTypeID() else { return nil }
        var r = CFRange(location: 0, length: 0)
        guard AXValueGetValue(v as! AXValue, .cfRange, &r) else { return nil }
        guard r.location >= 0, r.length >= 0 else { return nil }
        return NSRange(location: r.location, length: r.length)
    }

    private static func valueString(_ el: AXUIElement, _ perCall: Float) -> String? {
        guard let v = raw(el, kAXValueAttribute, perCall) else { return nil }
        if let s = v as? String { return s }
        if let n = v as? NSNumber { return n.stringValue }
        return nil
    }

    // MARK: - Bounded tree probes

    /// The one descendant that says `AXFocused = true`. Apps that leave the
    /// app-level `AXFocusedUIElement` empty still flag the focused control.
    private static func findFocusedDescendant(in root: AXUIElement, deadline: UInt64, perCall: Float) -> AXUIElement? {
        var queue: [(AXUIElement, Int)] = [(root, 0)]
        var i = 0
        var seen = 0
        while i < queue.count && seen < 60 {
            if nowNs() >= deadline { break }
            let (node, depth) = queue[i]
            i += 1
            seen += 1
            if depth > 0 {
                let focused = (raw(node, kAXFocusedAttribute, perCall) as? Bool) ?? false
                if focused {
                    let role = str(node, kAXRoleAttribute, perCall) ?? ""
                    if role != "AXWindow" && role != "AXApplication" { return node }
                }
            }
            if depth >= 5 { continue }
            if let kids = raw(node, kAXChildrenAttribute, perCall) as? [AXUIElement] {
                for k in kids { queue.append((k, depth + 1)) }
            }
        }
        return nil
    }

    /// The value of the first AXTextArea under `root` — a terminal's buffer.
    private static func findTextAreaValue(in root: AXUIElement, deadline: UInt64, perCall: Float) -> String? {
        var queue: [(AXUIElement, Int)] = [(root, 0)]
        var i = 0
        var seen = 0
        while i < queue.count && seen < 80 {
            if nowNs() >= deadline { break }
            let (node, depth) = queue[i]
            i += 1
            seen += 1
            let role = str(node, kAXRoleAttribute, perCall) ?? ""
            if role == "AXTextArea" {
                if let v = valueString(node, perCall), !v.isEmpty { return v }
            }
            if depth >= 6 { continue }
            if let kids = raw(node, kAXChildrenAttribute, perCall) as? [AXUIElement] {
                for k in kids { queue.append((k, depth + 1)) }
            }
        }
        return nil
    }

    // MARK: - Command

    static func capture(args: [String: AnyCodable]?) throws -> [String: Any?] {
        let t0 = nowNs()
        let budgetMs = ActiveContextText.clamp(args.int("budget_ms") ?? defaultBudgetMs, minBudgetMs, maxBudgetMs)
        let maxChars = ActiveContextText.clamp(args.int("max_chars") ?? defaultMaxChars, minMaxChars, maxMaxChars)
        let deadline = t0 &+ UInt64(budgetMs) * 1_000_000
        // Each AX round-trip is bounded too, so a wedged app costs one
        // timeout rather than the whole call.
        let perCall = Float(min(0.08, max(0.02, Double(budgetMs) / 1000.0 * 0.30)))
        var timedOut = false

        func remainingMs() -> Int {
            let now = nowNs()
            return deadline > now ? Int((deadline - now) / 1_000_000) : 0
        }
        func pastDeadline() -> Bool { nowNs() >= deadline }

        guard AXBridge.isTrusted(prompt: false) else { throw CUError.axDenied() }

        let frontmost = NSWorkspace.shared.frontmostApplication
        // `bundle` is the canonical key; `bundleId` is accepted too because
        // server-go's ProbeActiveContext (internal/computeruse/probe.go)
        // names the app that way.
        let bundleArg = args.str("bundle") ?? args.str("bundleId")
        let pidArg = args.int("pid").map { pid_t($0) }
        let app: NSRunningApplication
        if bundleArg != nil || pidArg != nil {
            app = try AXBridge.resolveApp(bundle: bundleArg, pid: pidArg)
        } else if let front = frontmost {
            app = front
        } else {
            throw CUError(code: "app_not_found", message: "No frontmost application.", hint: nil)
        }
        let pid = app.processIdentifier
        let bundleId = app.bundleIdentifier
        let bundleKey = (bundleId ?? "").lowercased()
        let isFrontmost = pid == frontmost?.processIdentifier
        let locked = (frontmost?.bundleIdentifier ?? "") == "com.apple.loginwindow"
        let isTerminal = terminalBundles.contains(bundleKey)
        let isLazy = lazyAXBundles.contains(bundleKey)
            || bundleKey.hasPrefix("com.electron.")
            || bundleKey.hasPrefix("com.todesktop.")

        let appEl = AXUIElementCreateApplication(pid)
        AXUIElementSetMessagingTimeout(appEl, perCall)

        struct Pass {
            var window: AXUIElement?
            var title: String?
            var cgWindowId: Int?
            var document: String?
            var focused: AXUIElement?
        }

        func readFocused() -> AXUIElement? {
            guard let f = el(appEl, kAXFocusedUIElementAttribute, perCall) else { return nil }
            let role = str(f, kAXRoleAttribute, perCall) ?? ""
            // A locked screen (or an app that will not answer) hands back the
            // application element itself; that is not a focused control.
            if role == "AXApplication" || role == "AXWindow" { return nil }
            return f
        }

        func readPass() -> Pass {
            var p = Pass()
            if pastDeadline() { timedOut = true; return p }
            var win = el(appEl, kAXFocusedWindowAttribute, perCall)
            if win == nil && !pastDeadline() { win = el(appEl, kAXMainWindowAttribute, perCall) }
            if win == nil && !pastDeadline() {
                if let wins = raw(appEl, kAXWindowsAttribute, perCall) as? [AXUIElement] { win = wins.first }
            }
            if let w = win, (str(w, kAXRoleAttribute, perCall) ?? "") == "AXWindow" {
                p.window = w
                if !pastDeadline() { p.title = str(w, kAXTitleAttribute, perCall) }
                var wid: CGWindowID = 0
                if _AXUIElementGetWindow(w, &wid) == .success, wid != 0 { p.cgWindowId = Int(wid) }
                if !pastDeadline() { p.document = str(w, kAXDocumentAttribute, perCall) }
            }
            if pastDeadline() { timedOut = true } else { p.focused = readFocused() }
            if p.focused == nil, let w = p.window, remainingMs() > 80, !wakeWithoutFocusRecently(pid: pid) {
                p.focused = findFocusedDescendant(in: w, deadline: deadline, perCall: perCall)
            }
            return p
        }

        var pass = readPass()

        // Chromium/Electron build their AX tree lazily: when the tree came
        // back empty, nudge it the way `snap` does and poll for the focused
        // control for at most 150 ms of the budget. A tree that woke without
        // a focused control is remembered so the next call does not re-poll.
        if pass.focused == nil, isLazy, !locked, remainingMs() > 90, !wakeWithoutFocusRecently(pid: pid) {
            AXBridge.setEnhancedUI(app, on: true)
            let pollNs = min(UInt64(150) * 1_000_000, deadline &- UInt64(30) * 1_000_000)
            let pollDeadline = nowNs() &+ pollNs
            var found: AXUIElement?
            while nowNs() < pollDeadline {
                usleep(25_000)
                if let f = readFocused() { found = f; break }
            }
            if let f = found {
                pass = readPass()
                if pass.focused == nil { pass.focused = f }
                noteWake(pid: pid, foundFocus: true)
            } else {
                noteWake(pid: pid, foundFocus: false)
            }
        }

        // ---- focused control: role, selection, cursor/selection range, value ----
        var role: String?
        var selection: String?
        var selectionRange: NSRange?
        var focusedValue: String?

        if let f = pass.focused {
            if !pastDeadline() { role = str(f, kAXRoleAttribute, perCall) }
            if !pastDeadline() {
                if let s = str(f, kAXSelectedTextAttribute, perCall), !s.isEmpty { selection = s }
            }
            if !pastDeadline() { selectionRange = range(f, kAXSelectedTextRangeAttribute, perCall) }
            if !pastDeadline() { focusedValue = valueString(f, perCall) }
        }

        // ---- document location: AXDocument on the window, else on the focus chain ----
        var document = pass.document ?? ""
        if document.isEmpty, let f = pass.focused {
            var cur: AXUIElement? = f
            var depth = 0
            while let c = cur, depth < 4, !pastDeadline() {
                if let d = str(c, kAXDocumentAttribute, perCall), !d.isEmpty { document = d; break }
                cur = el(c, kAXParentAttribute, perCall)
                depth += 1
            }
        }
        // ---- web page URL: the nearest AXWebArea ancestor's AXURL ----
        var pageURL: String?
        if document.isEmpty, let f = pass.focused {
            var cur: AXUIElement? = f
            var depth = 0
            while let c = cur, depth < 12, !pastDeadline() {
                if (str(c, kAXRoleAttribute, perCall) ?? "") == "AXWebArea" {
                    if let u = str(c, "AXURL", perCall), !u.isEmpty { pageURL = u }
                    break
                }
                cur = el(c, kAXParentAttribute, perCall)
                depth += 1
            }
        }

        var filePath: String?
        var url: String?
        func absorb(_ rawValue: String) {
            let s = rawValue.trimmingCharacters(in: .whitespacesAndNewlines)
            if s.isEmpty { return }
            let lower = s.lowercased()
            if lower.hasPrefix("http://") || lower.hasPrefix("https://") {
                if url == nil { url = s }
            } else if lower.hasPrefix("file://") {
                if let u = URL(string: s), u.isFileURL {
                    var p = u.path
                    if p.count > 1, p.hasSuffix("/") { p.removeLast() }
                    if !p.isEmpty { filePath = p }
                }
            } else if s.hasPrefix("/") {
                filePath = s
            }
        }
        if !document.isEmpty { absorb(document) }
        if url == nil, let p = pageURL { absorb(p) }

        // ---- content: terminal buffer tail, or the focused text control ----
        var terminalTail: String?
        var documentText: String?
        var lineRange: [Int]?
        var truncated = false

        if isTerminal {
            var buffer: String? = (role == "AXTextArea" || role == "AXTextField") ? focusedValue : nil
            if (buffer ?? "").isEmpty, let w = pass.window, !pastDeadline() {
                buffer = findTextAreaValue(in: w, deadline: deadline, perCall: perCall)
            }
            if let b = buffer, !b.isEmpty {
                let t = ActiveContextText.tailCap(b, maxChars)
                terminalTail = t.text
                if t.cut { truncated = true }
            }
        } else if let v = focusedValue, !v.isEmpty {
            if let r = role, textRoles.contains(r) {
                let p = ActiveContextText.prefixCap(v, maxChars)
                documentText = p.text
                if p.cut { truncated = true }
            }
            if let r = selectionRange { lineRange = ActiveContextText.lineRange(v, range: r) }
        }

        var selectionOut: String?
        if let s = selection {
            let p = ActiveContextText.prefixCap(s, maxChars)
            selectionOut = p.text
            if p.cut { truncated = true }
        }

        var selectionRangeOut: [String: Int]?
        if let r = selectionRange {
            selectionRangeOut = ["location": r.location, "length": r.length]
        }

        let kind: String
        if isTerminal {
            kind = "terminal"
        } else if url != nil {
            kind = "browser"
        } else if documentText != nil || filePath != nil {
            kind = "document"
        } else {
            kind = "other"
        }

        let digest = ActiveContextText.snapshotDigest(
            bundleId: bundleId,
            filePath: filePath,
            windowTitle: pass.title,
            selection: selectionOut,
            terminalTail: terminalTail,
            documentText: documentText
        )

        // The deadline stopped the collector before it could finish (an app
        // that did not answer within its per-call timeout, or a wake poll
        // that used the budget): say so — the payload is partial.
        if nowNs() >= deadline { timedOut = true }
        let latencyMs = Int((nowNs() - t0) / 1_000_000)

        return [
            "bundleId": bundleId as Any?,
            "appName": app.localizedName as Any?,
            "pid": Int(pid),
            "isFrontmost": isFrontmost,
            "kind": kind,
            "windowTitle": pass.title as Any?,
            "cgWindowId": pass.cgWindowId as Any?,
            "filePath": filePath as Any?,
            "url": url as Any?,
            "selection": selectionOut as Any?,
            "selectionRange": selectionRangeOut as Any?,
            "lineRange": lineRange as Any?,
            "documentText": documentText as Any?,
            "terminalTail": terminalTail as Any?,
            "source": "ax",
            "truncated": truncated,
            "timedOut": timedOut,
            "snapshotSha256": digest,
            "latencyMs": latencyMs,
            "capturedAt": isoFormatter.string(from: Date()),
        ]
    }
}
