package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The Connected Apps section (design/connected-apps/g0-ui-spec.md, screen A):
// two groups of app cards, each with a status badge and one action, and a
// 360px drawer that says what Alma can read and how many events exist.
// The cards come from appsMockSource until the 只读 gateway lands.

func init() { settingsPages["apps"] = (*App).settingsApps }

type appsState struct {
	sel string // the app whose drawer is open
}

func appIcon(key string) *ui.SVG {
	switch key {
	case "editor":
		return snPlug
	case "terminal":
		return snCpu
	case "notes":
		return snCamera
	case "github":
		return snGitBranch
	case "linear":
		return snSparkles
	}
	return snGlobe
}

func appBadgeColor(p *theme.Palette, st AppStatus) ui.Color {
	switch st {
	case appConnected:
		return p.Primary
	case appNeedsSignin, appNeedsPermission:
		return ui.Hex("#f59e0b")
	}
	return p.MutedForeground
}

func (a *App) settingsApps(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	st := pageState[appsState](s, "apps")
	T := i18n.T
	cards := appsMockSource().Cards()

	sgPage(c, func() {
		ui.Column(c).Gap(4).Children(func() {
			sH3(c, p, T("settings.apps.title", "Connected Apps"), 0)
			sDesc(c, p, T("settings.apps.desc", "Connect the apps you use. Alma asks before it changes anything."), 0)
		})
		groups := []struct {
			id    AppGroup
			title string
		}{
			{appGroupLocal, T("settings.apps.local", "Apps on this computer")},
			{appGroupCloud, T("settings.apps.cloud", "Cloud services")},
		}
		for _, g := range groups {
			g := g
			sgSection(c, p, g.title, func() {
				ui.Row(c).Gap(12).Wrap().AlignItems(ui.Stretch).Children(func() {
					for _, card := range cards {
						if card.Group != g.id {
							continue
						}
						a.appsCard(c, p, st, card)
					}
				})
			})
		}
	})
	if st.sel != "" {
		for _, card := range cards {
			if card.ID == st.sel {
				a.appsDrawer(c, p, st, card)
				break
			}
		}
	}
}

func (a *App) appsCard(c *ui.Context, p *theme.Palette, st *appsState, card AppCard) {
	box := sgCardBox(c, p).Padding(sgPadY(), sgCardPadX).Gap(sgStackY).Grow(1).MinWidth(260)
	box.OnClick(func() { st.sel = card.ID })
	if st.sel == card.ID {
		box.Border(sgRule, p.Primary)
	}
	box.Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, appIcon(card.Icon)).Size(32, 32).TextColor(p.Foreground)
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(c, card.Name).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground)
				ui.Text(c, card.Subtitle).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).MaxLines(1)
			})
		})
		ui.Row(c).Gap(8).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			if badge := appBadgeText(card.Status); badge != "" {
				ui.Text(c, badge).FontSize(textXs).LineHeight(lhXs).TextColor(appBadgeColor(p, card.Status))
			} else {
				ui.Box(c)
			}
			if sButton(c.Key("apps-act-"+card.ID), p, btnOutlineSm, appActionLabel(card.Status), false).Clicked() {
				st.sel = card.ID
			}
		})
		if ui.Box(c.Key("apps-open-" + card.ID)).Absolute().Clicked() {
			st.sel = card.ID
		}
	})
}

func (a *App) appsDrawer(c *ui.Context, p *theme.Palette, st *appsState, card AppCard) {
	T := i18n.T
	ui.Overlay(c, func() {
		root := ui.Box(c.Key("apps-drawer-root")).Absolute().Left(0).Top(0).Right(0).Bottom(0)
		root.Modal()
		if root.OverlayShortcut(0, ui.KeyEscape) {
			st.sel = ""
		}
		root.Children(func() {
			back := ui.Box(c).Absolute().Left(0).Top(0).Right(0).Bottom(0)
			back.Background(ui.RGBA(0, 0, 0, 0.25))
			if back.Clicked() {
				st.sel = ""
			}
			panel := ui.Column(c.Key("apps-drawer")).Absolute().Right(0).Top(0).Bottom(0).Width(360).
				Background(p.Card).Border(sgRule, p.Border).Padding(sgPadY(), sgCardPadX).Gap(sgCardGap)
			panel.Children(func() {
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, appIcon(card.Icon)).Size(32, 32).TextColor(p.Foreground)
					ui.Column(c).Grow(1).MinWidth(0).Children(func() {
						ui.Text(c, card.Name).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground)
						if badge := appBadgeText(card.Status); badge != "" {
							ui.Text(c, badge).FontSize(textXs).LineHeight(lhXs).TextColor(appBadgeColor(p, card.Status))
						}
					})
					if sButton(c.Key("apps-drawer-act-"+card.ID), p, btnOutlineSm, appActionLabel(card.Status), false).Clicked() {
						st.sel = ""
					}
				})
				sGroup(c, p, T("settings.apps.canRead", "What Alma can read"), func() {
					sRow(c.Key("apps-drawer-read"), p, T("settings.apps.canReadRow", "This app's content"), T("settings.apps.canReadDesc", "Alma reads the app you name in a chat."), nil)
				})
				sGroup(c, p, T("settings.apps.events", "App events"), func() {
					sRow(c.Key("apps-drawer-events"), p,
						T("settings.apps.eventsCount", "Events ({{n}})", "n", card.TriggerCount),
						T("settings.apps.eventsLater", "Available in a later release"), nil)
				})
				sGroup(c, p, T("settings.apps.details", "Details"), func() {
					sRow(c.Key("apps-drawer-connect"), p, T("settings.apps.connectedOn", "Connected"), card.Subtitle, nil)
				})
			})
		})
	})
}
