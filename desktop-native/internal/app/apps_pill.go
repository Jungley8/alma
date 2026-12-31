package app

import (
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Screen B: the composer's App Context Pill (g0-ui-spec.md §2). One row
// on the composer's top edge: [icon · file · Selected N lines] [Switch ▾] [×].
// With no paired window — or on the web build with no paired host — the
// row draws nothing at all, so it takes no height.

const appsPillH = 28

// appsPill draws the pill above the composer input. It is a no-op (no
// element, no gap) unless appsPillVisible.
func (a *App) appsPill(c *ui.Context, p *theme.Palette, key string) {
	st := a.appsUI()
	if a.client != nil && a.connected && !a.qwQuickChat() && a.appsPairedHost() && !st.detached && !st.ctxLoading &&
		(st.ctxFetched.IsZero() || time.Since(st.ctxFetched) >= 10*time.Second) {
		a.appsLoadContext(st.windowID, false)
	}
	if !a.appsPillVisible() {
		return
	}
	file, lines := a.appsPillWindow()
	icon := appIconForBundle(st.bundleID)
	if st.appIconKey != "" {
		icon = appIcon(st.appIconKey)
	}
	ui.Row(c.Key("apps-pill")).Label("App context pill").Height(appsPillH).Shrink(0).
		Margin(6.5, 9.75, 0, 9.75).Padding(0, 10, 0, 10).Gap(6.5).AlignItems(ui.Center).
		Radius(999).Background(p.Muted).Children(func() {
		ui.Icon(c, icon).Size(14, 14).Shrink(0).TextColor(p.MutedForeground)
		ui.Text(c, appPillText(file, lines)).FontSize(textXs).LineHeight(lhXs).TextColor(p.Foreground).
			Shrink(1).MinWidth(0).MaxLines(1).Ellipsis("…").Grow(1)

		sw := ui.ButtonBase(c.Key("apps-pill-switch")).Label(i18n.T("apps.pill.switch", "Switch")).
			Padding(2, 6).Radius(999).Gap(2).AlignItems(ui.Center).Shrink(0)
		swf := p.MutedForeground
		if sw.Hovered() || st.swOpen {
			swf = p.Foreground
		}
		sw.Transition(colorFade(hoverDuration)).Children(func() {
			ui.Text(c, i18n.T("apps.pill.switch", "Switch")).FontSize(textXs).LineHeight(lhXs).FontWeight(500).TextColor(swf)
			ui.Icon(c, siChevronDown).Size(11, 11).TextColor(swf)
		})
		if sw.Clicked() {
			st.swOpen = !st.swOpen
		}
		open := st.swOpen
		shown := open
		if shown {
			ui.PopoverBase(c, sw, &shown, func(panel ui.Element) {
				panel.AttachTo(sw, ui.AnchorBottomStart, ui.AnchorTopStart).Margin(6, 0, 0, 0)
				popShadow(panel.MinWidth(196).Padding(4).Radius(radiusMd).Background(p.Popover).Border(1, p.Border), p)
				panel.Children(func() {
					for _, w := range a.appsSwitchOptions() {
						it := w
						label := it.Title
						if it.ID == "this" {
							label = i18n.T("apps.pill.thisWindow", "This window")
						}
						rb := ui.ButtonBase(c.Key("apps-pill-win-"+it.ID)).FillWidth().Padding(6, 8).Gap(6).Radius(radiusSm).
							AlignItems(ui.Center).Label(label)
						if st.windowID == it.ID || (st.windowID == "" && it.ID == "this") {
							rb.Background(p.Muted)
						} else if rb.Hovered() {
							rb.Background(p.Foreground.Alpha(0.05))
						}
						rb.Children(func() {
							ui.Text(c, label).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground)
						})
						if rb.Clicked() {
							if it.ID == "this" {
								st.windowID = ""
								st.detached = false
								a.appsLoadContext("", true)
							} else {
								st.windowID = it.ID
								st.detached = false
								if it.File != "" {
									st.file, st.lines, st.paired = it.File, it.Lines, true
								} else if it.AppID != "" {
									a.appsLoadContext(it.AppID, true)
								}
							}
							st.swOpen = false
						}
					}
				})
				if panel.PressedOutside() || panel.OverlayShortcut(0, ui.KeyEscape) {
					st.swOpen = false
				}
			})
		}
		if !shown {
			st.swOpen = false
		}

		x := ui.ButtonBase(c.Key("apps-pill-x")).Label(i18n.T("apps.pill.remove", "Remove app context")).
			Padding(3).Radius(999).Shrink(0)
		xf := p.MutedForeground
		if x.Hovered() {
			xf = p.Foreground
		}
		x.Transition(colorFade(hoverDuration)).Children(func() {
			ui.Icon(c, siX).Size(11, 11).TextColor(xf)
		})
		if x.Clicked() {
			st.detached = true
			st.swOpen = false
		}
	})
	_ = key
}
