package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The Quick Chat float draws its peer pill from the latched snapshot only:
// the child App reads the main App's latch, rendering never captures again,
// and a closed window degrades to "<App> · Window closed" with an OK button.
func TestQcPeerPillReadsLatchOnly(t *testing.T) {
	a := New()
	calls := 0
	old := qcCapturePeer
	qcCapturePeer = func() *QcPeerSnapshot {
		calls++
		return &QcPeerSnapshot{DeviceID: "local", BundleID: "com.microsoft.VSCode", AppName: "Code",
			WindowTitle: "main.go", FilePath: "/src/main.go", SnapshotSha256: "9f2c", CapturedAt: time.Now()}
	}
	defer func() { qcCapturePeer = old }()
	a.qcHotkeyEdge(func() {})

	child := New()
	child.qw.quick, child.qw.parent = true, a
	p := theme.Light()
	tt := ui.NewTester(func(c *ui.Context) { child.qcPeerPill(c, p) }, 420, 60)
	for i := 0; i < 3; i++ {
		tt.Frame()
	}
	if !tt.HasText("Code") {
		t.Fatalf("pill title missing: %v", tt.Texts())
	}
	if calls != 1 {
		t.Fatalf("render recaptured: calls = %d, want 1", calls)
	}

	child.qcPeerInvalidate()
	tt2 := ui.NewTester(func(c *ui.Context) { child.qcPeerPill(c, p) }, 420, 60)
	tt2.Frame()
	if !tt2.HasText("Code · Window closed") || !tt2.HasText("OK") {
		t.Fatalf("closed pill = %v", tt2.Texts())
	}
	if calls != 1 {
		t.Fatalf("closed pill recaptured: calls = %d, want 1", calls)
	}
}
