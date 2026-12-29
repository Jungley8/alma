package app

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// TestAppsShots writes the Connected Apps screens (design/connected-apps
// /g0-ui-spec.md §7) light and dark into $ALMA_APPS_SHOTS: screen A
// (four states + drawer), screen B (paired + no paired), screen C (@
// menu group) and screen D (three status cards).
func TestAppsShots(t *testing.T) {
	dir := os.Getenv("ALMA_APPS_SHOTS")
	if dir == "" {
		t.Skip("ALMA_APPS_SHOTS not set")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	save := func(tt *ui.Tester, name, mode string) {
		var buf bytes.Buffer
		if err := png.Encode(&buf, tt.Image()); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name+"-"+mode+".png"), buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, mode := range []string{"light", "dark"} {
		dark := mode == "dark"
		p := theme.Light()
		if dark {
			p = theme.Dark()
		}
		frames := func(tt *ui.Tester) {
			for i := 0; i < 20; i++ {
				tt.Advance(8 * time.Millisecond)
				tt.Frame()
			}
		}
		newT := func(view func(*ui.Context), w, h int) *ui.Tester {
			tt := ui.NewTester(view, w, h)
			tt.SetScale(2)
			tt.SetDark(dark)
			frames(tt)
			return tt
		}

		// A — the Connected Apps page, all four states.
		a := New()
		sa := newT(func(c *ui.Context) { a.settingsApps(c, p) }, 980, 720)
		save(sa, "A-connected", mode)
		save(sa, "A-allstates", mode)

		// A — the drawer open on GitHub.
		ad := New()
		ad.sw.pages = map[string]any{"apps": &appsState{sel: "github"}}
		sd := newT(func(c *ui.Context) { ad.settingsApps(c, p) }, 980, 720)
		save(sd, "A-drawer", mode)

		// B — the composer pill, paired and without a paired window.
		bp := New()
		bp.appsUI().paired = true
		bp.appsUI().file = "app.tsx"
		bp.appsUI().lines = 12
		sp := newT(func(c *ui.Context) {
			ui.Column(c).Padding(16).Width(420).Background(p.Background).Children(func() {
				bp.appsPill(c, p, "k")
				ui.Column(c).Height(84).FillWidth().Radius(12).Border(1, p.Border).Background(p.Card).Padding(10).Children(func() {
					ui.Text(c, "Ask anything").FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
				})
			})
		}, 420, 160)
		save(sp, "B-paired", mode)

		bn := New()
		sn := newT(func(c *ui.Context) {
			ui.Column(c).Padding(16).Width(420).Background(p.Background).Children(func() {
				bn.appsPill(c, p, "k")
				ui.Column(c).Height(84).FillWidth().Radius(12).Border(1, p.Border).Background(p.Card).Padding(10).Children(func() {
					ui.Text(c, "Ask anything").FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
				})
			})
		}, 420, 160)
		save(sn, "B-nopair", mode)

		// C — the @ menu's Connected apps group.
		ca := New()
		s := &cmpRefState{apps: appsMockSource().Cards()}
		text := "@"
		sc := newT(func(c *ui.Context) {
			ui.Column(c).Width(400).Radius(radiusMd).Border(1, p.Border).Background(p.Popover).Padding(4).Children(func() {
				ca.appsAtMenuSection(c, p, s, "k", &text, func(string, int, bool) {})
			})
		}, 400, 320)
		save(sc, "C-atmenu", mode)

		// D — the three M1 status cards.
		for _, card := range []struct{ name, code string }{
			{"D-signin", "needs_signin"},
			{"D-allow", "needs_permission"},
			{"D-offline", "host_offline"},
		} {
			da := New()
			sd := newT(func(c *ui.Context) {
				ui.Column(c).Padding(16).Width(420).Background(p.Background).Children(func() {
					da.appsStatusCard(c, p, card.code, "GitHub")
				})
			}, 420, 200)
			save(sd, card.name, mode)
		}
	}
}
