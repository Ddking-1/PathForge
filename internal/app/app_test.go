package app

import (
	"archive/zip"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"pathforge/internal/games"
	"pathforge/internal/proto"
)

func TestSanitizeFileName(t *testing.T) {
	cases := map[string]string{
		"../../etc/passwd":     "passwd",
		`C:\Windows\evil.exe`:  "evil.exe",
		"név:teszt?.txt":       "név_teszt_.txt",
		"":                     "pathforge-fajl",
		"..":                   "pathforge-fajl",
		"normális fájl.tar.gz": "normális fájl.tar.gz",
	}
	for in, want := range cases {
		if got := sanitizeFileName(in); got != want {
			t.Errorf("sanitizeFileName(%q) = %q, várt: %q", in, got, want)
		}
	}
}

func TestSplitHostPort(t *testing.T) {
	cases := []struct {
		in   string
		host string
		port int
	}{
		{"192.168.0.10", "192.168.0.10", 0},
		{"192.168.0.10:40404", "192.168.0.10", 40404},
		{"gep.local:8787", "gep.local", 8787},
		{"gep.local", "gep.local", 0},
		{"::1", "::1", 0},
	}
	for _, c := range cases {
		host, port := splitHostPort(c.in)
		if host != c.host || port != c.port {
			t.Errorf("splitHostPort(%q) = (%q,%d), várt (%q,%d)", c.in, host, port, c.host, c.port)
		}
	}
}

func TestExtractZipRejectsTraversal(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "bad.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("../kilepes.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
	dest := filepath.Join(dir, "ki")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := games.ExtractZip(zipPath, dest); err == nil {
		t.Fatal("az útvonal-kilépő zipet el kellene utasítani")
	}
}

func TestExtractZipStripsRoot(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "good.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, body := range map[string]string{
		"Game/":           "",
		"Game/jatek.exe":  "MZ",
		"Game/data/x.txt": "adat",
	} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
	dest := filepath.Join(dir, "ki")
	if err := games.ExtractZip(zipPath, dest); err != nil {
		t.Fatalf("kicsomagolás: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "jatek.exe")); err != nil {
		t.Fatalf("a gyökérkönyvtár nélkül kell kicsomagolni: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "data", "x.txt")); err != nil {
		t.Fatalf("az adatfájl hiányzik: %v", err)
	}
}

func TestScoreRoutePrefersFastSuccess(t *testing.T) {
	fast := scoreRoute(routeForTest(true, 10, 0))
	slow := scoreRoute(routeForTest(true, 800, 0))
	failed := scoreRoute(routeForTest(false, 10, 3))
	if fast <= slow {
		t.Errorf("a gyors útvonalnak nagyobb pontszámot kell kapnia: %v <= %v", fast, slow)
	}
	if slow <= failed {
		t.Errorf("a sikertelen útvonal pontszáma túl magas: %v <= %v", slow, failed)
	}
}

func routeForTest(success bool, rtt int64, failures int) proto.Route {
	return proto.Route{Success: success, RTTms: rtt, Failures: failures}
}

func TestAdminKeyIsHashed(t *testing.T) {
	if len(adminKeySHA256) != 64 {
		t.Fatalf("a hash hossza hibás: %d", len(adminKeySHA256))
	}
	for _, r := range adminKeySHA256 {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			t.Fatalf("nem hex karakter: %q", r)
		}
	}
	a := &App{}
	if a.AdminKeyOK("") {
		t.Fatal("üres kulcs nem lehet érvényes")
	}
	if a.AdminKeyOK("nem- ez-a-kulcs") {
		t.Fatal("hibás kulcs elfogadva")
	}
}

func TestLocalAdminNeedsNoKey(t *testing.T) {
	a := &App{adminTokens: map[string]time.Time{}, log: slog.New(slog.DiscardHandler)}
	tok, _, err := a.AdminGrant("local")
	if err != nil {
		t.Fatalf("helyi admin token hiba: %v", err)
	}
	if tok == "" {
		t.Fatal("üres token")
	}
	if !a.IsAdmin(tok) {
		t.Fatal("a helyi token nem admin")
	}
	if a.IsAdmin("") {
		t.Fatal("token nélkül nem lehet admin")
	}
}
