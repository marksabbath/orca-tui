package orca

import (
	"testing"
	"time"
)

func bp(b bool) *bool { return &b }

func ids(cs []ChatTreeChat) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.ChatID)
	}
	return out
}

func TestListedChatsFollowsTheGUIRule(t *testing.T) {
	now := time.UnixMilli(1_797_650_000_000)
	day := int64(24 * time.Hour / time.Millisecond)
	ms := now.UnixMilli()
	tree := []ChatTreeChat{
		{ChatID: "auto-run", Origin: "automation", Live: "idle", Tab: bp(false), LastActiveAt: ms - 1000},                                              // no tab: hidden
		{ChatID: "closed", Origin: "side", Live: "idle", Closed: true, Tab: bp(true), LastActiveAt: ms},                                                // closed: hidden
		{ChatID: "home", Origin: "home", Live: "idle", Tab: bp(false), LastActiveAt: ms - 10*day},                                                      // Home always
		{ChatID: "side-new", Origin: "side", Live: "idle", Tab: bp(true), LastActiveAt: ms - 2000},                                                     // recent
		{ChatID: "replying", Origin: "side", Live: "replying", Tab: bp(true), LastActiveAt: ms - 5*day},                                                // going: never folds
		{ChatID: "asks", Origin: "side", Live: "needs-you", Tab: bp(true), LastActiveAt: ms - 6*day},                                                   // waits on owner
		{ChatID: "old-1", Origin: "side", Live: "idle", Tab: bp(true), LastActiveAt: ms - 2*day},                                                       // settled > a day
		{ChatID: "old-2", Origin: "side", Live: "idle", Tab: bp(true), LastActiveAt: ms - 3*day},                                                       // settled > a day
		{ChatID: "older-host", Origin: "side", Live: "idle", LastActiveAt: ms - 3000},                                                                  // tab unknown: lists
		{ChatID: "undated", Origin: "side", Live: "idle", Tab: bp(true), LastActiveAt: ms - 9*day, Finished: []ChatTreeWorker{{SettledUndated: true}}}, // no dated outcome: held
	}
	recent, older := ListedChats(tree, now)
	wantRecent := []string{"home", "asks", "replying", "side-new", "older-host", "undated"}
	wantOlder := []string{"old-1", "old-2"}
	if got := ids(recent); !equal(got, wantRecent) {
		t.Fatalf("recent = %v, want %v", got, wantRecent)
	}
	if got := ids(older); !equal(got, wantOlder) {
		t.Fatalf("older = %v, want %v", got, wantOlder)
	}
}

func TestListedChatsFoldsOnlyTwoOrMore(t *testing.T) {
	now := time.UnixMilli(1_797_650_000_000)
	day := int64(24 * time.Hour / time.Millisecond)
	tree := []ChatTreeChat{
		{ChatID: "home", Origin: "home", Live: "idle"},
		{ChatID: "old", Origin: "side", Live: "idle", Tab: bp(true), LastActiveAt: now.UnixMilli() - 2*day},
	}
	recent, older := ListedChats(tree, now)
	if len(older) != 0 || len(recent) != 2 {
		t.Fatalf("one due chat does not fold: recent %v older %v", ids(recent), ids(older))
	}
	// A turn or a worker settling later than lastActiveAt keeps it recent.
	tree[1].TurnDone = &TurnDone{At: now.UnixMilli() - 1000}
	tree = append(tree, ChatTreeChat{ChatID: "old2", Origin: "side", Live: "idle", Tab: bp(true), LastActiveAt: now.UnixMilli() - 3*day,
		Finished: []ChatTreeWorker{{SettledAt: now.UnixMilli() - 500}}})
	if _, older := ListedChats(tree, now); len(older) != 0 {
		t.Fatalf("fresh outcomes do not fold: %v", ids(older))
	}
}

func TestBotAsleep(t *testing.T) {
	quiet := []ChatTreeChat{{Origin: "home", Live: "idle"}, {Origin: "side", Live: "idle", Tab: bp(true)}}
	if !BotAsleep(quiet, 0) {
		t.Fatal("nothing running, waiting or unread: asleep")
	}
	if BotAsleep(quiet, 1) {
		t.Fatal("a Needs you item wakes it")
	}
	for _, c := range []ChatTreeChat{{Live: "replying"}, {Live: "idle", RunningTotal: 1}, {Live: "idle", Unread: true}, {Live: "needs-you"}} {
		if BotAsleep(append(append([]ChatTreeChat{}, quiet...), c), 0) {
			t.Fatalf("%+v wakes it", c)
		}
	}
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestChatTreeAndSidebarViewParse(t *testing.T) {
	r, srv := newCannedReader(t)
	tree, err := r.ChatTree(t.Context(), "b2")
	if err != nil {
		t.Fatal(err)
	}
	if p := srv.lastRequest()["params"].(map[string]any); p["botId"] != "b2" {
		t.Fatalf("params %v", p)
	}
	if len(tree) != 2 || tree[0].Origin != "home" || tree[1].Tab == nil || *tree[1].Tab || tree[1].TurnDone == nil {
		t.Fatalf("tree = %+v", tree)
	}
	bots, err := r.Bots(t.Context())
	if err != nil || !bots.SidebarView.HidePausedBots || bots.SidebarView.SortBy != "name" {
		t.Fatalf("sidebar view = %+v %v", bots.SidebarView, err)
	}
}
