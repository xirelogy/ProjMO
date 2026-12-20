package reservation

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"projmo/internal/storage"
)

func fixture(t *testing.T) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	if err = root.Mkdir(".projmo", 0700); err != nil {
		t.Fatal(err)
	}
	if err = root.WriteFile(storage.IgnoreFile, []byte("/.live/\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestReservationLifecycle(t *testing.T) {
	root := fixture(t)
	holder, other := NewIdentity(), NewIdentity() // Same PID, different process instances.
	now := time.Now().UTC()
	clock := func() time.Time { return now }
	snapshot := func() Snapshot {
		t.Helper()
		var s Snapshot
		if err := transact(root, clock, func(tx *transaction) error { s = tx.Snapshot; return nil }); err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := snapshot()
	start := s.Revision("A")
	b := s.Revision("B")
	a := Action{Kind: "reserve", Purpose: "edit", Reason: "prepare", Request: "1", Targets: []string{"A"}, Revisions: map[string]string{"A": start}}
	created, _, err := apply(root, holder, a, nil, clock)
	if err != nil {
		t.Fatal(err)
	}
	r := created["reservation"].(Entry)
	if r.Expires.Sub(r.Created) != 30*time.Minute || !r.HeldBy(holder) || r.HeldBy(other) {
		t.Fatal(r)
	}
	s = snapshot()
	if s.Revision("A") == start || s.Revision("B") != b {
		t.Fatal("revision scope")
	}
	if _, _, err := apply(root, other, Action{Kind: "release", ID: r.ID, Reason: "same pid", Request: "2"}, nil, clock); err == nil {
		t.Fatal("PID reuse permitted release")
	}
	revoke := Action{Kind: "revoke", ID: r.ID, Reason: "handoff", Request: "3"}
	_, review, err := apply(root, other, revoke, nil, clock)
	if err != nil || review == nil {
		t.Fatal(err)
	}
	now = r.Expires
	if _, _, err = apply(root, other, revoke, review, clock); err == nil {
		t.Fatal("revoked expired entry")
	}
	if _, _, err = apply(root, holder, Action{Kind: "renew", ID: r.ID, Request: "4"}, nil, clock); err == nil {
		t.Fatal("renewed expired entry")
	}
	a.Request = "5"
	a.Revisions["A"] = s.Revision("A")
	conflict, _, err := apply(root, holder, a, nil, clock)
	if err != nil || conflict["reserved"] != false {
		t.Fatal(err, conflict)
	}
	after := snapshot()
	if after.Revision("A") == start || after.Revision("A") == s.Revision("A") || len(after.Active) > 0 {
		t.Fatal("expiry failed to invalidate observations")
	}
	a.Request = "6"
	a.Revisions["A"] = after.Revision("A")
	if _, _, err = apply(root, holder, a, nil, clock); err != nil {
		t.Fatal(err)
	}
	if err = root.Rename(storage.LiveDir, ".old"); err != nil {
		t.Fatal(err)
	}
	if newer := snapshot(); newer.Revision("B") == b || len(newer.Active) != 0 {
		t.Fatal("stale after recreation")
	}
	if separate, err := Inspect(fixture(t)); err != nil || separate.Revision("B") == b {
		t.Fatal("shared revision across roots")
	}
	for _, n := range []int64{0, -1, 1 << 62} {
		if _, err := expiry(now, &n); err == nil {
			t.Fatal(n)
		}
	}
}

func TestReservationStorageIsolation(t *testing.T) {
	root := fixture(t)
	if _, err := Inspect(root); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root.Name(), storage.LiveDir, "reservations.sqlite")
	if err := os.Symlink(file+".outside", file+"-wal"); err != nil {
		t.Fatal(err)
	}
	if _, err := Inspect(root); err == nil {
		t.Fatal("accepted unsafe sidecar")
	}
	if _, err := os.Stat(file + ".outside"); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestRevocationAudit(t *testing.T) {
	root := fixture(t)
	holder, other := NewIdentity(), NewIdentity()
	s, err := Inspect(root)
	if err != nil {
		t.Fatal(err)
	}
	a, _, err := Apply(root, holder, Action{Kind: "reserve", Request: "1", Purpose: "review", Reason: "read", Targets: []string{"A"}, Revisions: map[string]string{"A": s.Revision("A")}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	revoke := Action{Kind: "revoke", ID: a["reservation_id"].(string), Request: "2", Reason: "handoff"}
	_, pending, err := Apply(root, other, revoke, nil)
	if err != nil || pending == nil {
		t.Fatal(err)
	}
	if _, _, err := Apply(root, NewIdentity(), revoke, pending); err == nil {
		t.Fatal("a different requester reused approval")
	}
	for range 2 {
		result, _, err := Apply(root, other, revoke, pending)
		if err != nil || result["released"] != true {
			t.Fatal(err, result)
		}
	}
	err = transact(root, time.Now, func(tx *transaction) error {
		var n int
		if err := tx.QueryRow("SELECT count(*) FROM revocations WHERE justification='handoff'").Scan(&n); err != nil {
			return err
		}
		if n != 1 || len(tx.Active) != 0 {
			t.Fatal(n, tx.Active)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestFailedReservationRollsBackAllTargets(t *testing.T) {
	root := fixture(t)
	before, err := Inspect(root)
	if err != nil {
		t.Fatal(err)
	}
	// Fail after the entry and both target revisions have been written.
	exec := func(stmt string) {
		t.Helper()
		err := transact(root, time.Now, func(tx *transaction) error {
			_, err := tx.Exec(stmt)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	exec("CREATE TRIGGER fail_receipt BEFORE INSERT ON receipts BEGIN SELECT RAISE(ABORT,'simulated failure'); END")
	actor := NewIdentity()
	action := Action{Kind: "reserve", Request: "lost", Reason: "verify", Purpose: "edit", Targets: []string{"A", "B"}, Revisions: map[string]string{"A": before.Revision("A"), "B": before.Revision("B")}}
	if _, _, err := Apply(root, actor, action, nil); err == nil {
		t.Fatal("reservation succeeded despite failure to persist receipt")
	}
	after, err := Inspect(root)
	if err != nil || len(after.Active) != 0 || before.Revision("A") != after.Revision("A") || before.Revision("B") != after.Revision("B") {
		t.Fatal(after, err)
	}
	exec("DROP TRIGGER fail_receipt")
	if r, _, err := Apply(root, actor, action, nil); err != nil || r["reserved"] != true {
		t.Fatal(r, err)
	}
}
