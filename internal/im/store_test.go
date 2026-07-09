package im

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	s := New(t.TempDir())
	return s
}

func TestAllowlist_ListAndRevoke(t *testing.T) {
	s := newTestStore(t)
	code, _ := s.GeneratePairingCode(time.Minute)
	if ok, _ := s.RedeemPairing("feishu", "acct", "u1", "User One", code); !ok {
		t.Fatalf("redeem should succeed")
	}

	list := s.ListAllowed()
	if len(list) != 1 || list[0].IMUserID != "u1" || list[0].DisplayName != "User One" {
		t.Fatalf("ListAllowed unexpected: %+v", list)
	}

	if err := s.Revoke("feishu", "acct", "u1"); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	if s.IsAllowed("feishu", "acct", "u1") {
		t.Fatalf("revoked peer must no longer be allowed")
	}
	if len(s.ListAllowed()) != 0 {
		t.Fatalf("allowlist should be empty after revoke")
	}

	// Revoking a non-existent peer is a no-op (no error).
	if err := s.Revoke("feishu", "acct", "ghost"); err != nil {
		t.Fatalf("revoke of absent peer should be nil, got %v", err)
	}

	// The revoke persisted: a fresh store loading the same file sees no allow.
	reloaded := New(filepath.Dir(s.path))
	if err := reloaded.Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(reloaded.ListAllowed()) != 0 {
		t.Fatalf("revoke must persist across reload")
	}
}

func TestPairing_RedeemSucceedsOnceThenConsumed(t *testing.T) {
	s := newTestStore(t)
	code, err := s.GeneratePairingCode(time.Minute)
	if err != nil {
		t.Fatalf("GeneratePairingCode: %v", err)
	}
	if len(code) != pairingCodeLen {
		t.Fatalf("code length = %d, want %d", len(code), pairingCodeLen)
	}

	ok, err := s.RedeemPairing("feishu", "acct", "u1", "User One", code)
	if err != nil || !ok {
		t.Fatalf("first redeem should succeed, ok=%v err=%v", ok, err)
	}
	if !s.IsAllowed("feishu", "acct", "u1") {
		t.Fatalf("sender should be allowed after redeem")
	}
	// Code consumed: a second redeem of the same code fails.
	if ok, _ := s.RedeemPairing("feishu", "acct", "u2", "User Two", code); ok {
		t.Fatalf("code must be single-use")
	}
	if s.IsAllowed("feishu", "acct", "u2") {
		t.Fatalf("second user must not be allowed by a consumed code")
	}
}

func TestPairing_WrongCodeFails(t *testing.T) {
	s := newTestStore(t)
	if _, err := s.GeneratePairingCode(time.Minute); err != nil {
		t.Fatalf("generate: %v", err)
	}
	if ok, _ := s.RedeemPairing("feishu", "acct", "u1", "", "WRONGCOD"); ok {
		t.Fatalf("wrong code must not redeem")
	}
}

func TestPairing_Expired(t *testing.T) {
	s := newTestStore(t)
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	now := base
	s.now = func() time.Time { return now }

	code, _ := s.GeneratePairingCode(5 * time.Minute)
	now = base.Add(6 * time.Minute) // past TTL
	if ok, _ := s.RedeemPairing("feishu", "acct", "u1", "", code); ok {
		t.Fatalf("expired code must not redeem")
	}
}

func TestPairing_GeneratingNewInvalidatesOld(t *testing.T) {
	s := newTestStore(t)
	old, _ := s.GeneratePairingCode(time.Minute)
	_, _ = s.GeneratePairingCode(time.Minute) // invalidates old
	if ok, _ := s.RedeemPairing("feishu", "acct", "u1", "", old); ok {
		t.Fatalf("old code must be invalid after a new one is generated")
	}
}

func TestPairing_RateLimitedAfterFailures(t *testing.T) {
	s := newTestStore(t)
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	now := base
	s.now = func() time.Time { return now }

	code, _ := s.GeneratePairingCode(time.Hour)
	// Exhaust the failure budget with wrong guesses.
	for range maxRedeemFailuresPerSender {
		if ok, _ := s.RedeemPairing("feishu", "acct", "attacker", "", "BADGUESS"); ok {
			t.Fatalf("bad guess should not succeed")
		}
	}
	// Now even the CORRECT code is refused while rate-limited.
	if ok, _ := s.RedeemPairing("feishu", "acct", "attacker", "", code); ok {
		t.Fatalf("correct code must be refused while rate-limited")
	}
	// A different sender is not affected by the attacker's limiter.
	if ok, _ := s.RedeemPairing("feishu", "acct", "other", "", code); !ok {
		t.Fatalf("a different sender should still be able to redeem")
	}
}

func TestAllowlist_PersistsAtomicallyAndReloads(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	code, _ := s.GeneratePairingCode(time.Minute)
	if ok, _ := s.RedeemPairing("feishu", "acct", "u1", "User", code); !ok {
		t.Fatalf("redeem failed")
	}

	// The state file exists and the temp file was renamed away.
	statePath := filepath.Join(dir, "im-state.json")
	if _, err := os.Stat(statePath); err != nil {
		t.Fatalf("state file missing: %v", err)
	}
	if _, err := os.Stat(statePath + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("temp file should not linger after atomic rename")
	}

	// A fresh store loads the persisted allowlist.
	s2 := New(dir)
	if err := s2.Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !s2.IsAllowed("feishu", "acct", "u1") {
		t.Fatalf("allowlist should survive reload")
	}
}

func TestBindings_PersistAndReload(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	if err := s.SaveBinding(Binding{ConvKey: "feishu/acct/conv", KarsaChatID: "chat-9", WorkspaceMode: "sandbox"}); err != nil {
		t.Fatalf("SaveBinding: %v", err)
	}
	s2 := New(dir)
	if err := s2.Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}
	b, ok := s2.Binding("feishu/acct/conv")
	if !ok || b.KarsaChatID != "chat-9" {
		t.Fatalf("binding should survive reload, got %+v ok=%v", b, ok)
	}
	if b.CreatedAt == 0 || b.UpdatedAt == 0 {
		t.Fatalf("timestamps should be set: %+v", b)
	}
}

func TestLoad_FailClosedOnCorruptFile(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "im-state.json")
	if err := os.WriteFile(statePath, []byte("{ this is not valid json"), 0600); err != nil {
		t.Fatalf("seed corrupt file: %v", err)
	}
	s := New(dir)
	if err := s.Load(); err == nil {
		t.Fatalf("Load should report an error on corrupt file")
	}
	// Fail-closed: nobody is allowed.
	if s.IsAllowed("feishu", "acct", "anyone") {
		t.Fatalf("corrupt state must yield an empty allowlist (deny-all)")
	}
}

func TestDedup_MarkAndUnmark(t *testing.T) {
	s := newTestStore(t)
	if s.MarkSeen("feishu", "m1") {
		t.Fatalf("first sight should not be a duplicate")
	}
	if !s.MarkSeen("feishu", "m1") {
		t.Fatalf("second sight should be a duplicate")
	}
	s.UnmarkSeen("feishu", "m1")
	if s.MarkSeen("feishu", "m1") {
		t.Fatalf("after unmark, the id should be processable again")
	}
	// Empty RawID is never deduped.
	if s.MarkSeen("feishu", "") {
		t.Fatalf("empty rawID must not be treated as seen")
	}
}

func TestDedup_BoundedEviction(t *testing.T) {
	s := newTestStore(t)
	for i := range maxSeenEntries + 10 {
		s.MarkSeen("feishu", "id-"+itoa(i))
	}
	// The very first entry should have been evicted, so re-marking it is "new".
	if s.MarkSeen("feishu", "id-0") {
		t.Fatalf("oldest entry should have been evicted under cap")
	}
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b [20]byte
	pos := len(b)
	for i > 0 {
		pos--
		b[pos] = byte('0' + i%10)
		i /= 10
	}
	return string(b[pos:])
}
