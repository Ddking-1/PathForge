package proto

import (
	"testing"
	"time"

	"pathforge/internal/identity"
)

func newIdent(t *testing.T) *identity.Identity {
	t.Helper()
	id, err := identity.LoadOrCreate(t.TempDir() + "/identity.json")
	if err != nil {
		t.Fatalf("identitás: %v", err)
	}
	return id
}

func TestAnnouncementSignVerify(t *testing.T) {
	id := newIdent(t)
	ann := &Announcement{
		V: ProtoVersion, Name: "Teszt Elek", Hostname: "gep", Room: "lan",
		IPs: []string{"192.168.1.10"}, TCPPort: 40404, QUICPort: 443, WebPort: 8787,
	}
	if err := ann.Sign(id); err != nil {
		t.Fatalf("aláírás: %v", err)
	}
	if ann.ID != id.ID || ann.Pub != id.PubB64 {
		t.Fatal("az aláírás nem töltötte ki az identitást")
	}
	if err := ann.Verify(time.Now()); err != nil {
		t.Fatalf("ellenőrzés: %v", err)
	}
	tampered := *ann
	tampered.Name = "Hacker"
	if err := tampered.Verify(time.Now()); err == nil {
		t.Fatal("a módosított reklámot el kellene utasítani")
	}
	old := *ann
	old.TS = time.Now().Add(-2 * time.Hour).Unix()
	if err := old.Verify(time.Now()); err == nil {
		t.Fatal("a lejárt időbélyegű reklámot el kellene utasítani")
	}
}

func TestHelloSignVerify(t *testing.T) {
	id := newIdent(t)
	h, err := HelloMessage(id, "Játékos", "gep", "windows", "PathForge 1.0.0")
	if err != nil {
		t.Fatalf("hello: %v", err)
	}
	h.Sign(id)
	if err := h.Verify(); err != nil {
		t.Fatalf("hello ellenőrzés: %v", err)
	}
	h.SessionID = "mas"
	if err := h.Verify(); err == nil {
		t.Fatal("a módosított session azonosítót el kellene utasítani")
	}
}

func TestIdentityMismatchRejected(t *testing.T) {
	id1 := newIdent(t)
	id2 := newIdent(t)
	h, err := HelloMessage(id1, "A", "a", "windows", "v")
	if err != nil {
		t.Fatal(err)
	}
	h.Sign(id1)
	h.ID = id2.ID
	h.Pub = id2.PubB64
	if err := h.Verify(); err == nil {
		t.Fatal("idegen kulccsal aláírt hello nem lehet érvényes")
	}
}
