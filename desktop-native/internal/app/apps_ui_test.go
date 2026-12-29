package app

import "testing"

func TestConnectedAppsStates(t *testing.T) {
	want := map[AppStatus]struct{ badge, action string }{
		appNotConnected:    {"", "Connect"},
		appConnected:       {"Connected", "Disconnect"},
		appNeedsSignin:     {"Sign in again", "Sign in"},
		appNeedsPermission: {"Permission needed", "Open Settings"},
	}
	for st, w := range want {
		if appBadgeText(st) != w.badge {
			t.Errorf("%s badge = %q, want %q", st, appBadgeText(st), w.badge)
		}
		if appActionLabel(st) != w.action {
			t.Errorf("%s action = %q, want %q", st, appActionLabel(st), w.action)
		}
	}
}

func TestPillHiddenWithoutWindow(t *testing.T) {
	if appPillShown(false, true) {
		t.Error("pill shown without a paired window")
	}
	if !appPillShown(true, true) {
		t.Error("pill hidden with a paired window")
	}
}

func TestPillHiddenOnWeb(t *testing.T) {
	if appPillShown(true, false) {
		t.Error("pill shown on the web build with no paired host")
	}
}

func TestAtMenuGroupsOrder(t *testing.T) {
	if len(appAtMenuGroups) < 2 || appAtMenuGroups[0] != "Connected apps" || appAtMenuGroups[1] != "References" {
		t.Fatalf("group order = %v", appAtMenuGroups)
	}
}

func TestStatusCardsNoRawError(t *testing.T) {
	for _, code := range []string{"needs_signin", "reauth_required", "needs_permission", "ax_not_granted", "host_offline", "not_implemented_m1"} {
		title, body, button := appStatusCardFor(code, "GitHub")
		for _, s := range []string{title, body, button} {
			if appHasForbiddenWord(s) {
				t.Errorf("%s card text %q has a forbidden word", code, s)
			}
		}
		if button == "" {
			t.Errorf("%s card has no button", code)
		}
	}
}

func TestNoWriteApprovalCardInM1(t *testing.T) {
	title, body, button := appStatusCardFor("not_implemented_m1", "GitHub")
	if title == "Confirm this change" {
		t.Error("M1 rendered the write approval card")
	}
	if button != "OK" || title != "This action is not available yet." {
		t.Errorf("not available card = %q / %q", title, button)
	}
	if appHasForbiddenWord(body) || appHasForbiddenWord(title) {
		t.Error("not available card leaks an internal word")
	}
}

func TestNoForbiddenWords(t *testing.T) {
	for _, card := range appsMockSource().Cards() {
		for _, s := range []string{card.Name, card.Subtitle, appBadgeText(card.Status), appActionLabel(card.Status)} {
			if appHasForbiddenWord(s) {
				t.Errorf("card %s text %q has a forbidden word", card.ID, s)
			}
		}
	}
	for _, code := range []string{"needs_signin", "needs_permission", "host_offline"} {
		title, body, button := appStatusCardFor(code, "Notes")
		for _, s := range []string{title, body, button} {
			if appHasForbiddenWord(s) {
				t.Errorf("%s text %q has a forbidden word", code, s)
			}
		}
	}
}
