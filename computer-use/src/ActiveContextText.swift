import CommonCrypto
import Foundation

/// Pure text / range helpers for `active_context` (no Accessibility calls,
/// so they compile — and can be exercised — on their own).
enum ActiveContextText {
    /// Joins the captured fields when building the canonical text hashed
    /// into `snapshotSha256`. ASCII Unit Separator: never a legal character
    /// in an AX title or path, so two different field tuples cannot collide.
    static let snapshotSeparator = "\u{1F}"

    static func clamp(_ v: Int, _ lo: Int, _ hi: Int) -> Int {
        min(max(v, lo), hi)
    }

    /// Keep the first `maxChars` characters (grapheme clusters).
    static func prefixCap(_ s: String, _ maxChars: Int) -> (text: String, cut: Bool) {
        if maxChars <= 0 { return ("", !s.isEmpty) }
        if s.count <= maxChars { return (s, false) }
        return (String(s.prefix(maxChars)), true)
    }

    /// Keep the last `maxChars` characters — a terminal's interesting text
    /// is at the tail of its buffer, not the top.
    static func tailCap(_ s: String, _ maxChars: Int) -> (text: String, cut: Bool) {
        if maxChars <= 0 { return ("", !s.isEmpty) }
        if s.count <= maxChars { return (s, false) }
        return (String(s.suffix(maxChars)), true)
    }

    /// 1-based inclusive [start, end] line numbers covered by `range` — an
    /// NSRange in UTF-16 code units, which is what AXSelectedTextRange
    /// reports. An empty selection (just a cursor) gives start == end: the
    /// caret's line. A two-element array, as `alma app context` prints it
    /// (`file: path:3-7`).
    static func lineRange(_ text: String, range: NSRange) -> [Int]? {
        let ns = text as NSString
        let len = ns.length
        let loc = range.location
        guard loc >= 0, loc <= len, range.length >= 0 else { return nil }
        guard len <= 8_000_000 else { return nil } // not worth scanning a giant buffer
        let end = min(len, loc + range.length)
        let startLine = 1 + countNewlines(ns, from: 0, to: loc)
        let endLine = startLine + countNewlines(ns, from: loc, to: end)
        return [startLine, endLine]
    }

    /// Count `\n` (UTF-16 0x000A) in `[from, to)`.
    static func countNewlines(_ ns: NSString, from: Int, to: Int) -> Int {
        guard to > from else { return 0 }
        let chunkSize = 4096
        var buf = [unichar](repeating: 0, count: chunkSize)
        var count = 0
        var pos = from
        while pos < to {
            let n = min(chunkSize, to - pos)
            ns.getCharacters(&buf, range: NSRange(location: pos, length: n))
            for i in 0..<n where buf[i] == 10 { count += 1 }
            pos += n
        }
        return count
    }

    static func sha256Hex(_ s: String) -> String {
        let data = Data(s.utf8)
        var digest = [UInt8](repeating: 0, count: Int(CC_SHA256_DIGEST_LENGTH))
        _ = data.withUnsafeBytes { buf in
            CC_SHA256(buf.baseAddress, CC_LONG(data.count), &digest)
        }
        return digest.map { String(format: "%02x", $0) }.joined()
    }

    /// `snapshotSha256`: SHA-256 (lowercase hex) of the captured fields
    /// joined by U+001F, in this fixed order:
    ///   bundleId, filePath, windowTitle, selection, terminalTail, documentText
    /// Absent fields are the empty string. The hash covers exactly the
    /// truncated values the reply carries, so a caller can recompute it.
    static func snapshotDigest(
        bundleId: String?,
        filePath: String?,
        windowTitle: String?,
        selection: String?,
        terminalTail: String?,
        documentText: String?
    ) -> String {
        let parts: [String] = [
            bundleId ?? "",
            filePath ?? "",
            windowTitle ?? "",
            selection ?? "",
            terminalTail ?? "",
            documentText ?? "",
        ]
        return sha256Hex(parts.joined(separator: snapshotSeparator))
    }
}
