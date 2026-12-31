package app

import (
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// appsUIState is the Connected Apps read-only UI state (g0-ui-spec.md):
// the live app catalog from /api/apps, the composer context pill, inline
// status cards, and Quick Chat's edge-latched snapshot.
type appsUIState struct {
	cards     []AppCard
	loaded    bool
	loading   bool
	lastFetch time.Time
	busy      map[string]bool
	pollGen   map[string]int

	// Composer context pill (backed by /api/apps/context).
	paired     bool
	deviceID   string
	web        bool // test seam: behave as the web build (GOOS=js)
	detached   bool
	file       string
	lines      int
	windowID   string // "" or "this" = frontmost, otherwise selected local app ID
	appID      string
	appIconKey string
	bundleID   string
	windows    []appsWindowOption
	ctxLoading bool
	ctxFetched time.Time
	swOpen     bool

	// card is the open inline status card: "<code>|<appId>", empty: none.
	card string

	// Quick Chat edge latch (g0-ui-spec.md §6).
	qcSnap     *QcPeerSnapshot
	qcCaptures int
	qcOrder    []string
}

type appsWindowOption struct {
	ID       string
	Title    string
	AppID    string
	BundleID string
	Icon     string
	File     string
	Lines    int
}

var (
	appsUIMu         sync.Mutex
	appsUIStores     = map[*App]*appsUIState{}
	appsOpenExternal = openExternal
)

func (a *App) appsUI() *appsUIState {
	appsUIMu.Lock()
	defer appsUIMu.Unlock()
	st := appsUIStores[a]
	if st == nil {
		st = &appsUIState{}
		appsUIStores[a] = st
	}
	return st
}

func (a *App) appsCards() []AppCard {
	return a.appsUI().cards
}

func (a *App) appsFindCard(id string) (AppCard, bool) {
	for _, c := range a.appsUI().cards {
		if c.ID == id {
			return c, true
		}
	}
	return AppCard{}, false
}

func (a *App) appsIsWeb() bool {
	return a.appsUI().web || runtime.GOOS == "js"
}

func (a *App) appsPairedHost() bool {
	st := a.appsUI()
	return !a.appsIsWeb() || st.deviceID != ""
}

// appsPillVisible is the one hidden branch shared by "no paired window"
// and "web build with no paired host" (spec §2).
func (a *App) appsPillVisible() bool {
	st := a.appsUI()
	hasWindow := st.paired && !st.detached && st.file != ""
	return appPillShown(hasWindow, a.appsPairedHost())
}

func (a *App) appsPillWindow() (file string, lines int) {
	st := a.appsUI()
	return st.file, st.lines
}

func (a *App) appsSwitchOptions() []appsWindowOption {
	st := a.appsUI()
	opts := []appsWindowOption{{ID: "this", Title: "This window"}}
	seen := map[string]bool{"this": true}
	for _, c := range st.cards {
		if c.Group != appGroupLocal || c.Status != appConnected || seen[c.ID] {
			continue
		}
		seen[c.ID] = true
		opts = append(opts, appsWindowOption{
			ID:       c.ID,
			Title:    c.Name,
			AppID:    c.ID,
			BundleID: c.BundleID,
			Icon:     c.Icon,
		})
	}
	for _, w := range st.windows {
		if w.ID == "" || seen[w.ID] {
			continue
		}
		seen[w.ID] = true
		opts = append(opts, w)
	}
	return opts
}

func appsOpenPrivacySettings(code string) {
	anchor := "Privacy_Accessibility"
	switch code {
	case "sc_not_granted":
		anchor = "Privacy_ScreenCapture"
	case "automation_denied":
		anchor = "Privacy_Automation"
	}
	appsOpenExternal(permPrivacyPaneURL(anchor))
}

func (a *App) appsLoad(force bool) {
	client, ctx := a.client, a.ctx
	if client == nil {
		return
	}
	st := a.appsUI()
	if st.loading {
		return
	}
	if !force && st.loaded && time.Since(st.lastFetch) < 5*time.Second {
		return
	}
	st.loading = true
	go func() {
		list, err := client.AppsList(ctx)
		a.update(func() {
			st.loading = false
			st.lastFetch = time.Now()
			if err != nil {
				return
			}
			cards := make([]AppCard, 0, len(list))
			for _, x := range list {
				cards = append(cards, appCardFromAPI(x))
			}
			st.cards = cards
			st.loaded = true
		})
	}()
}

func (a *App) appsLoadContext(appOrBundle string, userPick bool) {
	client, ctx := a.client, a.ctx
	if client == nil {
		return
	}
	st := a.appsUI()
	if st.ctxLoading && !userPick {
		return
	}
	query := appOrBundle
	if query == "this" {
		query = ""
	}
	st.ctxLoading = true
	st.ctxFetched = time.Now()
	go func() {
		res, err := client.AppContext(ctx, query)
		a.update(func() {
			st.ctxLoading = false
			st.ctxFetched = time.Now()
			if err != nil {
				return
			}
			if !res.Available || res.BundleID == qcAlmaBundle || res.BundleID == "com.yetone.alma" {
				st.paired = false
				st.file = ""
				st.lines = 0
				st.appID = ""
				st.bundleID = ""
				st.appIconKey = ""
				return
			}
			file := ""
			if res.FilePath != "" {
				if base := filepath.Base(res.FilePath); base != "" && base != "." && base != "/" {
					file = base
				}
			}
			if file == "" {
				file = strings.TrimSpace(res.WindowTitle)
			}
			if file == "" {
				file = strings.TrimSpace(res.AppName)
			}
			lines := 0
			if res.Selection != "" {
				if len(res.LineRange) == 2 && res.LineRange[0] > 0 && res.LineRange[1] >= res.LineRange[0] {
					lines = res.LineRange[1] - res.LineRange[0] + 1
				} else {
					lines = strings.Count(strings.TrimRight(res.Selection, "\n"), "\n") + 1
				}
			}
			if st.detached && !userPick {
				return
			}
			st.paired = file != ""
			st.file = file
			st.lines = lines
			st.appID = res.AppID
			st.bundleID = res.BundleID
			st.appIconKey = ""
			if card, ok := a.appsFindCard(res.AppID); ok {
				st.appIconKey = card.Icon
			}
			if userPick {
				st.detached = false
			}
		})
	}()
}

func (a *App) appsSetBusy(id string, busy bool) {
	st := a.appsUI()
	if st.busy == nil {
		st.busy = map[string]bool{}
	}
	if busy {
		st.busy[id] = true
	} else {
		delete(st.busy, id)
	}
}

func (a *App) appsTriggerAction(card AppCard) {
	client, ctx := a.client, a.ctx
	if client == nil || card.ID == "" || card.Status == appUnavailable {
		return
	}
	st := a.appsUI()
	if st.busy != nil && st.busy[card.ID] {
		return
	}
	switch card.Status {
	case appConnected:
		a.appsSetBusy(card.ID, true)
		go func() {
			_, err := client.AppDisconnect(ctx, card.ID)
			a.update(func() {
				a.appsSetBusy(card.ID, false)
				if err != nil {
					a.pushToast(toastPlain, "Could not disconnect "+card.Name+".", "Try again in a moment.")
				}
				a.appsLoad(true)
			})
		}()
	case appNeedsPermission:
		appsOpenPrivacySettings("")
		a.appsCheckDoctor(card.ID)
		a.appsPollUntilConnected(card.ID, true, 15)
	case appNotConnected, appNeedsSignin:
		a.appsSetBusy(card.ID, true)
		go func() {
			resp, err := client.AppConnect(ctx, card.ID)
			a.update(func() {
				a.appsSetBusy(card.ID, false)
				if err != nil {
					a.pushToast(toastPlain, "Could not connect "+card.Name+".", "Try again in a moment.")
					a.appsLoad(true)
					return
				}
				if card.Group == appGroupCloud {
					if resp.AuthorizationURL != "" {
						appsOpenExternal(resp.AuthorizationURL)
						a.appsPollUntilConnected(card.ID, false, 60)
					}
					a.appsLoad(true)
					return
				}
				switch resp.Code {
				case "ax_not_granted", "sc_not_granted", "automation_denied":
					appsOpenPrivacySettings(resp.Code)
					a.appsPollUntilConnected(card.ID, true, 15)
				}
				a.appsLoad(true)
			})
		}()
	}
}

func (a *App) appsCheckDoctor(appID string) {
	client, ctx := a.client, a.ctx
	if client == nil || appID == "" {
		return
	}
	go func() {
		_, _ = client.AppDoctor(ctx, appID)
		a.update(func() { a.appsLoad(true) })
	}()
}

func (a *App) appsPollUntilConnected(appID string, checkDoctor bool, maxTries int) {
	client, ctx := a.client, a.ctx
	if client == nil || appID == "" || maxTries <= 0 {
		return
	}
	st := a.appsUI()
	appsUIMu.Lock()
	if st.pollGen == nil {
		st.pollGen = map[string]int{}
	}
	st.pollGen[appID]++
	gen := st.pollGen[appID]
	appsUIMu.Unlock()

	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for i := 0; i < maxTries; i++ {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			appsUIMu.Lock()
			cur := st.pollGen[appID]
			appsUIMu.Unlock()
			if cur != gen {
				return
			}
			if checkDoctor {
				_, _ = client.AppDoctor(ctx, appID)
			}
			list, err := client.AppsList(ctx)
			if err != nil {
				continue
			}
			done := false
			a.update(func() {
				appsUIMu.Lock()
				still := st.pollGen[appID] == gen
				appsUIMu.Unlock()
				if !still {
					done = true
					return
				}
				cards := make([]AppCard, 0, len(list))
				for _, x := range list {
					c := appCardFromAPI(x)
					if c.ID == appID && (c.Status == appConnected || c.Status == appUnavailable) {
						done = true
					}
					cards = append(cards, c)
				}
				st.cards = cards
				st.loaded = true
				st.lastFetch = time.Now()
			})
			if done {
				return
			}
		}
	}()
}
