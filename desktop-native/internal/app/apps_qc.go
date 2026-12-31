package app

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Quick Chat's edge-latched peer snapshot (g0-ui-spec.md §6): the
// moment the global hotkey fires, BEFORE Quick Chat takes the Key
// Window, one snapshot of the frontmost external window is taken and
// latched. Every piece of Quick Chat UI reads only that snapshot — the
// snapshot is never taken again at render or send time, when the
// frontmost application is Alma itself.

// QcPeerSnapshot is the latched external window context.
type QcPeerSnapshot struct {
	DeviceID       string    `json:"deviceId"`
	BundleID       string    `json:"bundleId"`
	PID            int       `json:"pid"`
	CGWindowID     int       `json:"cgWindowId"`
	WindowTitle    string    `json:"windowTitle"`
	FilePath       string    `json:"filePath"`
	SnapshotSha256 string    `json:"snapshotSha256"`
	CapturedAt     time.Time `json:"capturedAt"`

	// AppName is the human name of the app for labels; Closed marks the
	// target window having closed while the float lives.
	AppName string `json:"appName"`
	Closed  bool   `json:"-"`
}

const qcAlmaBundle = "ai.alma.desktop"

// qcCapturePeer is the OS probe seam: returns the external window
// snapshot, or nil when there is none (or the front app is Alma itself).
var qcCapturePeer = qcCapturePeerOS

// qcPeerDeviceID is the paired host the snapshot comes from: the desktop
// app is its own host; the Web UI has none until it pairs one.
func qcPeerDeviceID() string {
	if webBuild {
		return ""
	}
	return "local"
}

// qcSnapshotDigest computes a deterministic SHA-256 over window metadata
// and captured text using U+001F separators (matching active_context).
func qcSnapshotDigest(bundleID, filePath, windowTitle, selection, value string) string {
	joined := strings.Join([]string{bundleID, filePath, windowTitle, selection, "", value}, "\x1f")
	sum := sha256.Sum256([]byte(joined))
	return hex.EncodeToString(sum[:])
}

func qcCapturePeerOS() *QcPeerSnapshot {
	if qcPeerDeviceID() == "" {
		return nil // Web UI with no paired host: no capture, no pill
	}
	f := hbFrontFn(hbFrontTimeoutMs)
	if f == nil || hbIsOwnApp(f, os.Getpid()) {
		return nil
	}
	filePath := hbDeref(f.DocumentPath)
	if filePath == "" {
		filePath = hbDeref(f.AppPath)
	}
	snap := &QcPeerSnapshot{
		DeviceID:    qcPeerDeviceID(),
		BundleID:    hbDeref(f.BundleID),
		CGWindowID:  f.CGWindowID,
		WindowTitle: hbDeref(f.WindowTitle),
		FilePath:    filePath,
		AppName:     hbDeref(f.AppName),
		CapturedAt:  time.Now(),
	}
	if f.Pid != nil {
		snap.PID = *f.Pid
	}
	sel, val := "", ""
	if f.FocusedElement != nil {
		sel = hbDeref(f.FocusedElement.TextSelection)
		val = hbDeref(f.FocusedElement.Value)
	}
	snap.SnapshotSha256 = qcSnapshotDigest(snap.BundleID, snap.FilePath, snap.WindowTitle, sel, val)
	return snap
}

// qcStealFocus hands the Key Window to Quick Chat; a seam so a test can
// record that the snapshot was latched before this ran.
var qcStealFocus = func(a *App, show func()) {
	a.appsUI().qcOrder = append(a.appsUI().qcOrder, "focus")
	show()
}

// qcHotkeyEdge is the global hotkey's trigger edge: latch the previous
// external window synchronously, then let Quick Chat take focus.
func (a *App) qcHotkeyEdge(show func()) {
	a.qcLatchPeer()
	qcStealFocus(a, show)
}

// qcLatchPeer takes the snapshot once, at the edge.
func (a *App) qcLatchPeer() {
	st := a.appsUI()
	st.qcCaptures++
	st.qcOrder = append(st.qcOrder, "capture")
	if snap := qcCapturePeer(); snap != nil {
		st.qcSnap = snap
	}
}

// qcSnapshot returns the latched snapshot. It never captures.
func (a *App) qcSnapshot() *QcPeerSnapshot {
	if a.qw.quick && a.qw.parent != nil {
		return a.qw.parent.appsUI().qcSnap // the float reads the main App's latch
	}
	return a.appsUI().qcSnap
}

// qcPeerInvalidate degrades the latched peer: its window closed (or moved)
// while the float lives. The pill stays with "<App> · Window closed" and an
// OK button; nothing is captured again.
func (a *App) qcPeerInvalidate() {
	if a.qw.quick && a.qw.parent != nil {
		a = a.qw.parent
	}
	if st := a.appsUI(); st.qcSnap != nil {
		st.qcSnap.Closed = true
	}
}

// qcPeerDismiss closes the peer pill (its OK button): the latch is dropped
// and the pill goes away without a recapture.
func (a *App) qcPeerDismiss() {
	if a.qw.quick && a.qw.parent != nil {
		a = a.qw.parent
	}
	a.appsUI().qcSnap = nil
}

// qcPeerTitle is the label Quick Chat's pill shows for the latched peer:
// "<App> · Window closed" when its window closed while the float lives,
// empty when nothing was captured.
func (a *App) qcPeerTitle() string {
	snap := a.qcSnapshot()
	if snap == nil {
		return ""
	}
	name := snap.AppName
	if name == "" {
		name = snap.BundleID
	}
	if snap.Closed {
		return name + " · Window closed"
	}
	return name
}

// qcPeerPill is the float's peer pill: the latched window the user was in
// before the hotkey. It reads the latch only — rendering never captures,
// so the "frontmost app" can never become Alma itself.
func (a *App) qcPeerPill(c *ui.Context, p *theme.Palette) {
	if !a.qwQuickChat() {
		return
	}
	snap := a.qcSnapshot()
	if snap == nil {
		return
	}
	row := ui.Row(c.Key("qc-peer-pill")).Margin(3.25, 6.5, 3.25, 6.5).Gap(6.5).AlignItems(ui.Center).
		Radius(radiusMd).Border(1, p.Border).Background(p.Muted.Alpha(0.4)).Padding(4.875, 6.5)
	row.Children(func() {
		ui.Icon(c, appIconForBundle(snap.BundleID)).Size(14, 14).Shrink(0).TextColor(p.MutedForeground)
		ui.Text(c, a.qcPeerTitle()).FontSize(textXs).LineHeight(1.25).FontWeight(500).TextColor(p.Foreground).
			Grow(1).Shrink(1).MinWidth(0).MaxLines(1).Ellipsis("…")
		if snap.Closed {
			if sButton(c.Key("qc-peer-ok"), p, btnOutlineSm, "OK", false).Clicked() {
				a.qcPeerDismiss()
			}
			return
		}
		x := ui.ButtonBase(c.Key("qc-peer-x")).Padding(3.25).Radius(radiusXs).Shrink(0).Label("Dismiss")
		if x.Hovered() {
			x.Background(p.Muted)
		}
		x.Children(func() { ui.Icon(c, luX).Size(11.375, 11.375).TextColor(p.MutedForeground) })
		if x.Clicked() {
			a.qcPeerDismiss()
		}
	})
}
