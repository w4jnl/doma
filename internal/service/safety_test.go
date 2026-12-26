package service_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/w4jnl/doma/internal/domain"
)

// What the review of 2026-12-26 found at the seams of the log and the fold:
// each case here failed before its fix.

// A purchase made long ago is still a purchase after the item is bought
// again, and an entry open for a year can still be struck.
func TestOldPurchasesSurviveTheNightlyJob(t *testing.T) {
	svc, h, a, _ := newSyncWorld(t)
	ctx := context.Background()
	first := sync1(t, svc, h, a)
	listID := payloadField(first.Events[0].Payload, "list_id")
	melk, brood := domain.NewID(), domain.NewID()
	sync1(t, svc, h, a,
		a.event("item.named", map[string]any{"item_id": melk, "name": "melk"}),
		a.event("entry.added", map[string]any{"list_id": listID, "item_id": melk}),
		a.event("entry.checked", map[string]any{"list_id": listID, "item_id": melk}),
	)
	sync1(t, svc, h, a, a.event("entry.cleared", map[string]any{"list_id": listID, "before_hlc": a.clock.Next().String()}))
	sync1(t, svc, h, a,
		a.event("item.named", map[string]any{"item_id": brood, "name": "brood"}),
		a.event("entry.added", map[string]any{"list_id": listID, "item_id": brood}),
	)
	svc.SetClock(func() time.Time { return time.Now().Add(2 * 365 * 24 * time.Hour) })
	if err := svc.RunSnapshots(ctx); err != nil {
		t.Fatal(err)
	}
	scan := func(q string, args ...any) int {
		var n int
		if err := svc.DB().Reader.QueryRowContext(ctx, q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	// two years on the phone's clock too: its stamps follow the wall
	later, _ := domain.NewClock("a2", func() time.Time { return time.Now().Add(2 * 365 * 24 * time.Hour) })
	a.clock = later
	res := sync1(t, svc, h, a,
		a.event("entry.added", map[string]any{"list_id": listID, "item_id": melk}),
		a.event("entry.checked", map[string]any{"list_id": listID, "item_id": brood}),
	)
	if len(res.Accepted) != 2 {
		t.Fatalf("accepted %d, rejected %v", len(res.Accepted), res.Rejected)
	}
	if n := scan("SELECT COUNT(*) FROM entries WHERE household_id = ? AND item_id = ? AND cleared_hlc IS NOT NULL", h.ID, melk); n != 1 {
		t.Errorf("melk's old purchase: %d rows, want 1", n)
	}
	if n := scan("SELECT COUNT(*) FROM entries WHERE household_id = ? AND item_id = ? AND cleared_hlc IS NULL", h.ID, melk); n != 1 {
		t.Errorf("melk open again: %d rows, want 1", n)
	}
	if n := scan("SELECT COUNT(*) FROM entries WHERE household_id = ? AND item_id = ? AND checked_hlc IS NOT NULL", h.ID, brood); n != 1 {
		t.Errorf("brood struck: %d rows, want 1", n)
	}
	// a phone that starts from nothing gets the whole household
	fresh := &phone{person: a.person, cred: a.cred, clock: later}
	got := sync1(t, svc, h, fresh)
	kinds := map[string]bool{}
	for _, e := range got.Events {
		kinds[e.Kind] = true
	}
	if got.Snapshot == nil && !kinds["list.created"] {
		t.Errorf("a new phone got neither a snapshot nor the list's creation: %v", kinds)
	}
}

// A member of one household cannot write over another household's rows by
// naming their ids.
func TestIdsOfAnotherHouseholdAreRefused(t *testing.T) {
	svc, h, a, _ := newSyncWorld(t)
	ctx := context.Background()
	first := sync1(t, svc, h, a)
	listA := payloadField(first.Events[0].Payload, "list_id")
	var homeA, nameA string
	if err := svc.DB().Reader.QueryRowContext(ctx, "SELECT id, name FROM homes WHERE household_id = ?", h.ID).Scan(&homeA, &nameA); err != nil {
		t.Fatal(err)
	}
	item := domain.NewID()
	sync1(t, svc, h, a,
		a.event("item.named", map[string]any{"item_id": item, "name": "zout"}),
		a.event("flag.set", map[string]any{"home_id": homeA, "item_id": item, "state": "have"}),
	)
	other, err := svc.CreateHousehold(ctx, "Other", "Europe/Amsterdam", "Hut")
	if err != nil {
		t.Fatal(err)
	}
	inv, err := svc.CreateInvite(ctx, domain.Scope{HouseholdID: other.ID, Role: domain.RoleOwner}, domain.RoleOwner)
	if err != nil {
		t.Fatal(err)
	}
	acc, _ := accept(t, svc, inv.Token, "Mallory")
	c, _ := domain.NewClock("m", nil)
	m := &phone{person: acc.PersonID, cred: acc.CredentialID, clock: c}
	for _, ev := range []struct {
		kind    string
		payload map[string]any
	}{
		{"home.renamed", map[string]any{"home_id": homeA, "name": "taken"}},
		{"list.renamed", map[string]any{"list_id": listA, "name": "taken"}},
		{"flag.set", map[string]any{"home_id": homeA, "item_id": item, "state": "out"}},
		{"item.renamed", map[string]any{"item_id": item, "name": "taken"}},
	} {
		res := sync1(t, svc, other, m, m.event(ev.kind, ev.payload))
		if len(res.Accepted) != 0 || len(res.Rejected) != 1 {
			t.Errorf("%s with another household's id: accepted %d, rejected %v", ev.kind, len(res.Accepted), res.Rejected)
		}
	}
	var home, list, state, name string
	_ = svc.DB().Reader.QueryRowContext(ctx, "SELECT name FROM homes WHERE household_id = ? AND id = ?", h.ID, homeA).Scan(&home)
	_ = svc.DB().Reader.QueryRowContext(ctx, "SELECT name FROM lists WHERE household_id = ? AND id = ?", h.ID, listA).Scan(&list)
	_ = svc.DB().Reader.QueryRowContext(ctx, "SELECT state FROM flags WHERE household_id = ? AND home_id = ? AND item_id = ?", h.ID, homeA, item).Scan(&state)
	_ = svc.DB().Reader.QueryRowContext(ctx, "SELECT name FROM items WHERE household_id = ? AND id = ?", h.ID, item).Scan(&name)
	if home != nameA || list == "taken" || state != "have" || name != "zout" {
		t.Errorf("household A changed: home %q list %q flag %q item %q", home, list, state, name)
	}
	// and nothing of the refused events stayed in the other household's log or tables
	var n int
	_ = svc.DB().Reader.QueryRowContext(ctx, "SELECT COUNT(*) FROM events WHERE household_id = ? AND kind IN ('home.renamed', 'list.renamed', 'flag.set', 'item.renamed')", other.ID).Scan(&n)
	if n != 0 {
		t.Errorf("%d refused events stayed in the log", n)
	}
	// an event id another household's log holds is refused, not swallowed
	var taken string
	_ = svc.DB().Reader.QueryRowContext(ctx, "SELECT id FROM events WHERE household_id = ? LIMIT 1", h.ID).Scan(&taken)
	raw := m.event("home.created", map[string]any{"home_id": domain.NewID(), "name": "Schuur"})
	raw = []byte(strings.Replace(string(raw), payloadField(raw, "id"), taken, 1))
	if res := sync1(t, svc, other, m, raw); len(res.Accepted) != 0 || len(res.Rejected) != 1 {
		t.Errorf("an event id of another household: accepted %d, rejected %v", len(res.Accepted), res.Rejected)
	}
}

// The household's list stays the household's: a member cannot make it their
// own by sending its creation again, nor make a second default list.
func TestASharedListCannotBeClaimed(t *testing.T) {
	svc, h, a, b := newSyncWorld(t)
	ctx := context.Background()
	first := sync1(t, svc, h, a)
	listID := payloadField(first.Events[0].Payload, "list_id")
	sync1(t, svc, h, b)
	res := sync1(t, svc, h, b, b.event("list.created", map[string]any{"list_id": listID, "name": "Shopping", "owner_person_id": b.person}))
	if len(res.Accepted) != 0 || len(res.Rejected) != 1 {
		t.Fatalf("the claim: accepted %d, rejected %v", len(res.Accepted), res.Rejected)
	}
	var owner *string
	_ = svc.DB().Reader.QueryRowContext(ctx, "SELECT owner_person_id FROM lists WHERE household_id = ? AND id = ?", h.ID, listID).Scan(&owner)
	if owner != nil {
		t.Errorf("the list is now %s's", *owner)
	}
	res = sync1(t, svc, h, b, b.event("list.created", map[string]any{"list_id": domain.NewID(), "name": "Mine", "default": true}))
	if len(res.Accepted) != 0 {
		t.Errorf("a device made a default list")
	}
	// a personal list of one's own is still fine, and sending its creation twice too
	mine := domain.NewID()
	res = sync1(t, svc, h, b,
		b.event("list.created", map[string]any{"list_id": mine, "name": "Cadeaus", "owner_person_id": b.person}),
		b.event("list.created", map[string]any{"list_id": mine, "name": "Cadeaus", "owner_person_id": b.person}),
	)
	if len(res.Accepted) != 2 {
		t.Errorf("own list: accepted %d, rejected %v", len(res.Accepted), res.Rejected)
	}
}

// An event the server refuses leaves nothing behind, so the next good one
// folds as if the bad one was never sent.
func TestARefusedEventLeavesNoTrace(t *testing.T) {
	svc, h, a, _ := newSyncWorld(t)
	ctx := context.Background()
	sync1(t, svc, h, a)
	before := 0
	_ = svc.DB().Reader.QueryRowContext(ctx, "SELECT COUNT(*) FROM events WHERE household_id = ?", h.ID).Scan(&before)
	far, _ := domain.NewClock("far", func() time.Time { return time.Now().Add(72 * time.Hour) })
	ahead := &phone{person: a.person, cred: a.cred, clock: far}
	res := sync1(t, svc, h, a,
		a.event("item.named", map[string]any{"item_id": domain.NewID(), "name": " "}),
		a.event("entry.added", map[string]any{"list_id": domain.NewID(), "item_id": domain.NewID(), "qty": 1e20}),
		ahead.event("item.named", map[string]any{"item_id": domain.NewID(), "name": "morgen"}),
	)
	if len(res.Accepted) != 0 || len(res.Rejected) != 3 {
		t.Fatalf("accepted %d, rejected %v", len(res.Accepted), res.Rejected)
	}
	after := 0
	_ = svc.DB().Reader.QueryRowContext(ctx, "SELECT COUNT(*) FROM events WHERE household_id = ?", h.ID).Scan(&after)
	if after != before {
		t.Errorf("the log grew by %d refused events", after-before)
	}
	item := domain.NewID()
	res = sync1(t, svc, h, a, a.event("item.named", map[string]any{"item_id": item, "name": "melk"}))
	if len(res.Accepted) != 1 {
		t.Fatalf("the next item: rejected %v", res.Rejected)
	}
	var n int
	_ = svc.DB().Reader.QueryRowContext(ctx, "SELECT COUNT(*) FROM items WHERE household_id = ? AND id = ?", h.ID, item).Scan(&n)
	if n != 1 {
		t.Errorf("melk is not in the catalog")
	}
}
