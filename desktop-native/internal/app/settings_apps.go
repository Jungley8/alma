package app

import (
	"strconv"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The Connected Apps section (design/connected-apps/g0-ui-spec.md, screen A):
// two groups of app cards backed by GET /api/apps, each with a status badge
// and optional single action, plus a 360px drawer for details.

func init() { settingsPages["apps"] = (*App).settingsApps }

type appsState struct {
	sel string // the app whose drawer is open
}

func appIcon(key string) *ui.SVG {
	switch key {
	case "sf:note.text", "apple-notes", "notes":
		return pjiBookmark
	case "sf:calendar", "apple-calendar", "calendar":
		return cviCalendarDays
	case "sf:curlybraces", "vscode", "editor":
		return apIFileCode
	case "terminal":
		return apITerminal
	case "sf:chevron.left.forwardslash.chevron.right", "github":
		return cviGitBranch
	case "sf:circle.hexagongrid", "linear":
		return siWsKindListChecks
	case "sf:number", "slack":
		return pjiMessageSquareText
	}
	return snPlug
}

func appIconForBundle(bundleID string) *ui.SVG {
	switch bundleID {
	case "com.apple.Notes":
		return pjiBookmark
	case "com.apple.iCal":
		return cviCalendarDays
	case "com.microsoft.VSCode", "com.microsoft.VSCodeInsiders":
		return apIFileCode
	case "com.apple.Terminal", "com.googlecode.iterm2", "com.mitchellh.ghostty",
		"dev.warp.Warp-Stable", "org.alacritty", "net.kovidgoyal.kitty":
		return apITerminal
	}
	return apIFileCode
}

// appBadgeColor is the badge's semantic tone: success for connected,
// warning for the two that need the person, muted otherwise. No new
// colour: plEmerald / d6Amber are the existing semantic helpers.
func appBadgeColor(p *theme.Palette, st AppStatus) ui.Color {
	switch st {
	case appConnected:
		return plEmerald(p)
	case appNeedsSignin, appNeedsPermission:
		return d6Amber(p)
	}
	return p.MutedForeground
}

// appsBadge is the status pill: the word on a light wash of its tone.
func appsBadge(c *ui.Context, p *theme.Palette, st AppStatus) ui.Element {
	label := appBadgeText(st)
	col := appBadgeColor(p, st)
	return ui.Row(c).Shrink(0).Padding(sgChipPadY, sgChipPadX).Radius(sgPill).Background(col.Alpha(0.12)).Children(func() {
		ui.Text(c, label).FontSize(textXs).LineHeight(lhXs).FontWeight(500).TextColor(col)
	})
}

// appActionVariant: the status card's one button — Disconnect is the
// secondary button, the rest are primary.
func appActionVariant(st AppStatus) btnVariant {
	if st == appConnected {
		return btnOutlineSm
	}
	return btnPrimary
}

func (a *App) settingsApps(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	st := pageState[appsState](s, "apps")
	T := i18n.T
	a.appsLoad(false)
	cards := a.appsCards()

	sgPage(c, func() {
		ui.Column(c).Gap(sgStep4).Children(func() {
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
				ui.Row(c).Gap(sgStep12).Wrap().AlignItems(ui.Stretch).Children(func() {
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
	busy := a.appsUI().busy != nil && a.appsUI().busy[card.ID]
	box := sgCardBox(c, p).Padding(sgPadY(), sgCardPadX).Gap(sgStackY).Grow(1).Basis(260).MinWidth(260)
	box.OnClick(func() { st.sel = card.ID })
	if st.sel == card.ID {
		box.Border(sgRule, p.Primary)
	}
	box.Children(func() {
		ui.Row(c).Gap(sgStep10).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, appIcon(card.Icon)).Size(32, 32).TextColor(p.Foreground)
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(c, card.Name).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground)
				ui.Text(c, card.Subtitle).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).MaxLines(1).Ellipsis("…")
			})
		})
		ui.Row(c).Gap(sgInlineX).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			if badge := appBadgeText(card.Status); badge != "" {
				appsBadge(c, p, card.Status)
			} else {
				ui.Box(c)
			}
			if label := appActionLabel(card.Status); label != "" {
				if sButton(c.Key("apps-act-"+card.ID), p, appActionVariant(card.Status), label, busy).Clicked() {
					a.appsTriggerAction(card)
				}
			} else {
				ui.Box(c)
			}
		})
	})
}

func (a *App) appsDrawer(c *ui.Context, p *theme.Palette, st *appsState, card AppCard) {
	T := i18n.T
	busy := a.appsUI().busy != nil && a.appsUI().busy[card.ID]
	ui.Overlay(c, func() {
		root := ui.Box(c.Key("apps-drawer-root")).Absolute().Left(0).Top(0).Right(0).Bottom(0)
		root.Modal()
		if root.OverlayShortcut(0, ui.KeyEscape) {
			st.sel = ""
		}
		root.Children(func() {
			back := ui.Box(c).Absolute().Left(0).Top(0).Right(0).Bottom(0)
			back.Background(p.Foreground.Alpha(0.08))
			if back.Clicked() {
				st.sel = ""
			}
			panel := ui.Column(c.Key("apps-drawer")).Absolute().Right(0).Top(0).Bottom(0).Width(360).
				Background(p.Card).Border(sgRule, p.Border).Padding(sgDialogPad).Gap(sgDialogGap).Label("App details")
			panel.Children(func() {
				ui.Row(c).Gap(sgStep10).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, appIcon(card.Icon)).Size(32, 32).TextColor(p.Foreground)
					ui.Column(c).Grow(1).MinWidth(0).AlignItems(ui.Start).Children(func() {
						ui.Text(c, card.Name).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground)
						if badge := appBadgeText(card.Status); badge != "" {
							appsBadge(c, p, card.Status)
						}
					})
					if label := appActionLabel(card.Status); label != "" {
						if sButton(c.Key("apps-drawer-act-"+card.ID), p, appActionVariant(card.Status), label, busy).Clicked() {
							a.appsTriggerAction(card)
						}
					}
				})
				ui.Column(c).Gap(sgTitleGap).Children(func() {
					mgLabelText(c, p, T("settings.apps.canRead", "What Alma can read")).FontSize(12).LineHeight(1.4)
					ui.Text(c, appCanRead(card.ID)).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground)
				})
				ui.Column(c).Gap(sgTitleGap).Children(func() {
					mgLabelText(c, p, T("settings.apps.events", "App events")).FontSize(12).LineHeight(1.4)
					row := ui.Row(c.Key("apps-drawer-events")).FillWidth().Gap(sgInlineX).AlignItems(ui.Center).Opacity(0.6).Children(func() {
						ui.Text(c, T("settings.apps.eventsCount", "Events ({{n}})", "n", strconv.Itoa(card.TriggerCount))).
							FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground).Grow(1)
						ui.Text(c, T("settings.apps.eventsLater", "Available in a later release")).
							FontSize(12).LineHeight(1.4).TextColor(p.MutedForeground).Shrink(0)
					})
					_ = row
				})
				ui.Column(c).Gap(sgTitleGap).Children(func() {
					mgLabelText(c, p, T("settings.apps.details", "Details")).FontSize(12).LineHeight(1.4)
					if when := appConnectedOn(card); when != "" {
						ui.Text(c, when).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
					}
					ui.Text(c, appAccessLine(card.ID)).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
				})
			})
		})
	})
}
