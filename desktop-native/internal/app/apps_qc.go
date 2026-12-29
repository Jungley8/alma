package app

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"time"
)

// Quick Chat's edge-latched peer snapshot (g0-ui-spec.md §6): the
// moment the global hotkey fires, BEFORE Quick Chat takes the Key
// Window, one snapshot of the frontmost external window is taken and
// latched. Every piece of Quick Chat UI reads only that snapshot — the
// snapshot is never taken again at render or send time, when the
// frontmost application is Alma itself.

// QcPeerSnapshot is the latched external window context.
type QcPeerSnapshot struct {
	DeviceID       string `json:"deviceId"`
	BundleID       string `json:"bundleId"`
	PID            int    `json:"pid"`
	CGWindowID     int    `json:"cgWindowId"`
	WindowTitle    string `json:"windowTitle"`
	FilePath       string `json:"filePath"`
	SnapshotSha256 string `json:"snapshotSha256"`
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

func qcCapturePeerOS() *QcPeerSnapshot {
	f := hbFrontFn(hbFrontTimeoutMs)
	if f == nil || hbIsOwnApp(f, os.Getpid()) {
		return nil
	}
	snap := &QcPeerSnapshot{
		BundleID:    hbDeref(f.BundleID),
		WindowTitle: hbDeref(f.WindowTitle),
		AppName:     hbDeref(f.AppName),
		CapturedAt:  time.Now(),
	}
	if f.Pid != nil {
		snap.PID = *f.Pid
	}
	text := ""
	if f.FocusedElement != nil {
		text = hbDeref(f.FocusedElement.TextSelection)
		if text == "" {
			text = hbDeref(f.FocusedElement.Value)
		}
	}
	if text != "" {
		sum := sha256.Sum256([]byte(text))
		snap.SnapshotSha256 = hex.EncodeToString(sum[:])
	}
	if f.AppPath != nil {
		snap.FilePath = *f.AppPath
	}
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
	return a.appsUI().qcSnap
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
