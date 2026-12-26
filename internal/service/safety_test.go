package service_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/w4jnl/doma/internal/domain"
	"github.com/w4jnl/doma/internal/push"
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

// What a person adds to a list of their own is said to nobody else: not in
// a push's words, not in the number on the icon, not in what is typed ahead.
func TestAPersonalListIsSaidToNobodyElse(t *testing.T) {
	svc, h, a, b := newSyncWorld(t)
	ctx := context.Background()
	first := sync1(t, svc, h, a)
	shared := payloadField(first.Events[0].Payload, "list_id")
	personal, secret, plain := domain.NewID(), domain.NewID(), domain.NewID()
	res := sync1(t, svc, h, a,
		a.event("list.created", map[string]any{"list_id": personal, "name": "Private", "owner_person_id": a.person}),
		a.event("item.named", map[string]any{"item_id": secret, "name": "surprise for Sam"}),
		a.event("entry.added", map[string]any{"list_id": personal, "item_id": secret}),
		a.event("item.named", map[string]any{"item_id": plain, "name": "melk"}),
		a.event("entry.added", map[string]any{"list_id": shared, "item_id": plain}),
	)
	if len(res.Rejected) != 0 {
		t.Fatalf("%v", res.Rejected)
	}
	reg := push.ServiceRegistry{Svc: svc}
	changes, err := reg.Changes(ctx, h.ID, 0, res.Next)
	if err != nil {
		t.Fatal(err)
	}
	_, body, _ := push.Compose(push.Wanted(changes, push.Target{PersonID: b.person}), b.person)
	if strings.Contains(body, "surprise") || !strings.Contains(body, "melk") {
		t.Errorf("Sam's phone is told %q", body)
	}
	_, own, _ := push.Compose(push.Wanted(changes, push.Target{PersonID: a.person}), "someone else")
	if !strings.Contains(own, "surprise") {
		t.Errorf("the list's own person is told %q", own)
	}
	if n, err := svc.AddedByOthersSince(ctx, h.ID, b.person, 0); err != nil || n != 1 {
		t.Errorf("Sam's badge counts %d, want the one shared add (%v)", n, err)
	}
	// All items shows a name to those who have met it on a list of theirs
	names := func(person string) string {
		t.Helper()
		all, err := svc.WebItems(ctx, domain.Scope{HouseholdID: h.ID, PersonID: person, Role: domain.RoleMember}, "")
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, it := range all {
			out = append(out, it.Name)
		}
		return strings.Join(out, ", ")
	}
	if got := names(b.person); got != "melk" {
		t.Errorf("Sam's All items holds %q, want melk alone", got)
	}
	if got := names(a.person); got != "melk, surprise for Sam" {
		t.Errorf("the list's own person's All items holds %q", got)
	}
	// a staple at a home is the family's, whoever named the item
	if res := sync1(t, svc, h, a,
		a.event("home.created", map[string]any{"home_id": "HOME1", "name": "Thuis"}),
		a.event("staple.added", map[string]any{"home_id": "HOME1", "item_id": secret}),
	); len(res.Rejected) != 0 {
		t.Fatalf("%v", res.Rejected)
	}
	if got := names(b.person); got != "melk, surprise for Sam" {
		t.Errorf("after the staple Sam's All items holds %q", got)
	}
}

// The export writes a list's file whatever its id looks like, and a device
// invite does not outlive the removal of one of its person's devices.
func TestExportNamesAndDeviceInvites(t *testing.T) {
	svc, h, a, _ := newSyncWorld(t)
	ctx := context.Background()
	sync1(t, svc, h, a)
	if res := sync1(t, svc, h, a, a.event("list.created", map[string]any{"list_id": "ab", "name": "Kort"})); len(res.Accepted) != 1 {
		t.Fatalf("a list with a short id: %v", res.Rejected)
	}
	var buf bytes.Buffer
	if err := svc.Export(ctx, domain.Scope{HouseholdID: h.ID, PersonID: a.person, Role: domain.RoleOwner}, &buf); err != nil {
		t.Fatalf("export: %v", err)
	}
	inv, err := svc.CreateDeviceInvite(ctx, domain.Scope{HouseholdID: h.ID, PersonID: a.person, Role: domain.RoleOwner})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.RevokeCredential(ctx, a.person, a.cred); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.InviteByToken(ctx, inv.Token); err == nil {
		t.Error("the device invite still opens after its person's device was removed")
	}
}

// What a page writes is held to the same bounds as what a phone sends, and
// names nothing that is not the household's.
func TestPagesWriteWhatPhonesMay(t *testing.T) {
	svc, h, a, b := newSyncWorld(t)
	ctx := context.Background()
	first := sync1(t, svc, h, a)
	shared := payloadField(first.Events[0].Payload, "list_id")
	owner := domain.Scope{HouseholdID: h.ID, PersonID: a.person, Role: domain.RoleOwner}
	member := domain.Scope{HouseholdID: h.ID, PersonID: b.person, Role: domain.RoleMember}
	var ve domain.ErrValidation
	if err := svc.WebAdd(ctx, owner, a.cred, shared, "melk ("+strings.Repeat("x", 600)+")"); !errors.As(err, &ve) {
		t.Errorf("a note of 600 characters: %v, want a validation error", err)
	}
	var home string
	if err := svc.DB().Reader.QueryRowContext(ctx, "SELECT id FROM homes WHERE household_id = ?", h.ID).Scan(&home); err != nil {
		t.Fatal(err)
	}
	if err := svc.WebSetFlag(ctx, owner, a.cred, home, "nothing-of-ours", "out"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("a flag for an item nobody made: %v, want not found", err)
	}
	if err := svc.WebCancelTrip(ctx, owner, a.cred, "no-such-trip"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("cancelling a trip nobody planned: %v, want not found", err)
	}
	// what Jaro keeps on a list of his own is not offered to Sam as he types
	personal, secret := domain.NewID(), domain.NewID()
	sync1(t, svc, h, a,
		a.event("list.created", map[string]any{"list_id": personal, "name": "Private", "owner_person_id": a.person}),
		a.event("item.named", map[string]any{"item_id": secret, "name": "surprise"}),
		a.event("entry.added", map[string]any{"list_id": personal, "item_id": secret}),
	)
	if got, _, err := svc.WebSuggest(ctx, member, shared, "sur"); err != nil || len(got) != 0 {
		t.Errorf("Sam is offered %v (%v)", got, err)
	}
	if got, _, err := svc.WebSuggest(ctx, owner, personal, "sur"); err != nil || len(got) != 1 {
		t.Errorf("Jaro is offered %v on his own list (%v)", got, err)
	}
	if _, err := svc.WebPlanTrip(ctx, owner, a.cred, home, home, 0, personal); err == nil {
		t.Error("a trip from a home to itself was planned")
	}
}

// A phone whose cursor is ahead of the log (the doma came back from a backup
// the phone outran) is told where the log ends and hears what follows.
func TestACursorAheadOfTheLogStartsAgainAtItsEnd(t *testing.T) {
	svc, h, a, b := newSyncWorld(t)
	first := sync1(t, svc, h, a)
	head := first.Head
	if head == 0 || first.Next != head {
		t.Fatalf("head %d next %d", head, first.Next)
	}
	b.since = head + 800 // what b had seen before the restore
	res := sync1(t, svc, h, b)
	if res.Head != head || res.Next != head || len(res.Events) != 0 {
		t.Fatalf("a cursor ahead: head %d next %d events %d", res.Head, res.Next, len(res.Events))
	}
	listID := payloadField(first.Events[0].Payload, "list_id")
	item := domain.NewID()
	sync1(t, svc, h, a,
		a.event("item.named", map[string]any{"item_id": item, "name": "melk"}),
		a.event("entry.added", map[string]any{"list_id": listID, "item_id": item}),
	)
	if res := sync1(t, svc, h, b); len(res.Events) != 2 {
		t.Errorf("after the restore b hears %d events, want the two that followed", len(res.Events))
	}
}
