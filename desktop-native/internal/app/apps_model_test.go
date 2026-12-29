package app

import "testing"

func TestAppsMockCoversStatesAndGroups(t *testing.T) {
	cards := appsMockSource().Cards()
	states := map[AppStatus]int{}
	groups := map[AppGroup]int{}
	for _, c := range cards {
		states[c.Status]++
		groups[c.Group]++
	}
	for _, s := range []AppStatus{appNotConnected, appConnected, appNeedsSignin, appNeedsPermission} {
		if states[s] == 0 {
			t.Fatalf("status %q not covered", s)
		}
	}
	if groups[appGroupLocal] != 3 || groups[appGroupCloud] != 3 {
		t.Fatalf("want 3 local and 3 cloud cards, got %d and %d", groups[appGroupLocal], groups[appGroupCloud])
	}
}
