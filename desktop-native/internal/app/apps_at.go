package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Screen C: the @ menu's "Connected apps" group (g0-ui-spec.md §3). It
// sits at the top of the picker, before the reference groups. A
// connected app becomes an @App token; one that is not connected opens
// the Sign in card (screen D); permission-gated and unavailable apps are
// greyed out (not hidden) and open their status card.

// appsAtMenu is the cards the picker lists for the typed query.
func (a *App) appsAtMenu(s *cmpRefState) []AppCard {
	if s.kind != "" || s.invalid != "" || s.favActive() {
		return nil
	}
	if !a.appsUI().loaded {
		a.appsLoad(false)
	}
	q := strings.ToLower(strings.TrimSpace(s.query))
	var out []AppCard
	for _, c := range a.appsCards() {
		if q == "" || strings.Contains(strings.ToLower(c.Name), q) {
			out = append(out, c)
		}
	}
	return out
}

// appsAtMenuSection draws the group header and its rows. Rows take the
// picker's first selection slots (0 … len(s.apps)-1); the caller shifts
// the reference rows by that many.
func (a *App) appsAtMenuSection(c *ui.Context, p *theme.Palette, s *cmpRefState, key string, text *string, set func(string, int, bool)) (hov int) {
	hov = -1
	if len(s.apps) == 0 {
		return hov
	}
	cmpRefSection(c, p, appAtMenuGroups[0])
	for i := range s.apps {
		if a.appsAtRow(c, p, s, i, key, text, set) {
			hov = i
		}
	}
	ui.Box(c).Height(3.25).Shrink(0) // mb-1
	return hov
}

func (a *App) appsAtRow(c *ui.Context, p *theme.Palette, s *cmpRefState, i int, key string, text *string, set func(string, int, bool)) bool {
	card := s.apps[i]
	row, hovered := cmpRefRowBase(c, p, s, i, card.Name)
	off := appAtMenuDisabled(card.Status)
	row.Children(func() {
		fg := p.Foreground
		if off {
			fg = p.MutedForeground
		}
		ui.Icon(c, appIcon(card.Icon)).Size(16, 16).Shrink(0).TextColor(p.MutedForeground)
		ui.Text(c, card.Name).FontSize(textSm).LineHeight(lhSm).FontWeight(500).TextColor(fg).
			Grow(1).Shrink(1).MinWidth(0).MaxLines(1).Ellipsis("…")
		if tail := appAtMenuTail(card.Status); tail != "" {
			ui.Text(c, tail).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).Shrink(0)
		}
	})
	if row.Clicked() {
		if t, at, ok := a.appsAtPick(key, card, *text, s.caret); ok {
			set(t, at, true)
		}
	}
	return hovered
}

// appsAtPick handles choosing an app in the @ menu: a connected app
// becomes an @App token; the others open their status card.
func (a *App) appsAtPick(key string, card AppCard, text string, caret int) (string, int, bool) {
	st := a.appsUI()
	switch card.Status {
	case appConnected:
		cand := api.CmpRefCandidate{ID: card.ID, URI: "alma://app/" + card.ID, Kind: "app", Title: card.Name}
		return a.cmpRefInsertOpt(key, cand, text, caret, true)
	case appNotConnected, appNeedsSignin:
		st.card = "needs_signin|" + card.ID
		a.cmpRefS().want = false
		return "", 0, false
	case appUnavailable:
		st.card = "unavailable|" + card.ID
		a.cmpRefS().want = false
		return "", 0, false
	default: // needs_permission
		st.card = "needs_permission|" + card.ID
		a.cmpRefS().want = false
		return "", 0, false
	}
}
