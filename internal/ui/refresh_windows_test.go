//go:build windows

package ui

import "testing"

// F5, the Refresh button and a click on the tab already on screen reload the
// list once; a second request while it loads is dropped, and a click on
// another tab navigates instead.
func TestRefreshReloadsTheListOnScreen(t *testing.T) {
	var refreshed []NavSection
	var navs []NavSection
	w := &Window{
		state: &State{View: ViewBrowse, Section: NavHistory},
		callbacks: Callbacks{
			OnRefresh: func(s NavSection) { refreshed = append(refreshed, s) },
			OnNav:     func(s NavSection) { navs = append(navs, s) },
		},
	}
	if !w.keyDown(0, vkF5) {
		t.Fatal("F5 was not handled")
	}
	w.activate(0, HitRegion{ID: "refresh", Kind: HitRefresh})
	if len(refreshed) != 1 || refreshed[0] != NavHistory || !w.state.Loading {
		t.Fatalf("refreshes while loading: %v loading=%v", refreshed, w.state.Loading)
	}

	w.state.Loading = false
	w.activate(0, HitRegion{ID: "nav-2", Kind: HitNav, ItemIdx: int(NavHistory)})
	if len(refreshed) != 2 || len(navs) != 0 {
		t.Fatalf("click on the open tab: refreshes %v navs %v", refreshed, navs)
	}

	w.state.Loading = false
	w.activate(0, HitRegion{ID: "nav-4", Kind: HitNav, ItemIdx: int(NavOmoi)})
	if len(refreshed) != 2 || len(navs) != 1 || navs[0] != NavOmoi {
		t.Fatalf("click on another tab: refreshes %v navs %v", refreshed, navs)
	}

	// Watch keeps F5 for nothing: the list is not on screen.
	w.state.View = ViewWatch
	w.keyDown(0, vkF5)
	if len(refreshed) != 2 {
		t.Fatal("F5 in Watch refreshed a list that is not on screen")
	}
}
