package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Screen D: the inline conversation status cards (g0-ui-spec.md §4).
// M1 draws three cards only — Sign in / Allow access / Host not
// available — plus the "not available yet" card a refused write stands
// in as. No write-approval card in M1, no raw error text, one primary
// button.

// appsStatusCard draws one inline card: full width, radius 12, no iframe,
// no close button. Its one primary button closes the card.
func (a *App) appsStatusCard(c *ui.Context, p *theme.Palette, code, appName string) {
	title, body, button := appStatusCardFor(code, appName)
	card := ui.Column(c.Key("apps-status-card")).FillWidth().Radius(12).Border(1, p.Border).
		Background(p.Card).Padding(14).Gap(8).Label(title)
	card.Children(func() {
		ui.Text(c, title).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground).TextAlign(ui.Start)
		ui.Text(c, body).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).TextAlign(ui.Start)
		ui.Row(c).Justify(ui.End).Children(func() {
			if sButton(c.Key("apps-status-act"), p, btnPrimary, button, false).Clicked() {
				a.appsUI().card = ""
			}
		})
	})
}

// appsStatusCardsSlot draws the open status card above the composer.
func (a *App) appsStatusCardsSlot(c *ui.Context, p *theme.Palette) {
	st := a.appsUI()
	if st.card == "" {
		return
	}
	code, id, _ := strings.Cut(st.card, "|")
	name := "this app"
	for _, card := range appsMockSource().Cards() {
		if card.ID == id {
			name = card.Name
			break
		}
	}
	ui.Column(c.Key("apps-status-slot")).Padding(0, 9.75, 6.5, 9.75).Children(func() {
		a.appsStatusCard(c, p, code, name)
	})
}
