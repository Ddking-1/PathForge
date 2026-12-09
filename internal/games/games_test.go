package games

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCatalogComplete(t *testing.T) {
	cat := Catalog()
	if len(cat) != 11 {
		t.Fatalf("11 játékot várunk, kaptunk: %d", len(cat))
	}
	want := map[string]bool{
		"supertuxkart": false, "teeworlds": false, "xonotic": false, "hedgewars": false,
		"openra": false, "luanti": false, "zerok": false, "wesnoth": false,
		"armagetron": false, "openttd": false, "warzone2100": false,
	}
	for _, p := range cat {
		if _, ok := want[p.Key]; !ok {
			t.Errorf("váratlan játékkulcs: %s", p.Key)
			continue
		}
		want[p.Key] = true
		if p.Name == "" || p.Folder == "" || p.Download == "" || p.Note == "" {
			t.Errorf("hiányos profil: %s", p.Key)
		}
		if p.Port < 1 || p.Port > 65535 {
			t.Errorf("érvénytelen port: %s (%d)", p.Key, p.Port)
		}
		if p.Protocol != "tcp" && p.Protocol != "udp" && p.Protocol != "both" {
			t.Errorf("érvénytelen protokoll: %s (%s)", p.Key, p.Protocol)
		}
	}
	for k, seen := range want {
		if !seen {
			t.Errorf("hiányzó játék: %s", k)
		}
	}
}

func TestSTKPlayersXML(t *testing.T) {
	xml := stkPlayersXML(`Teszt & "Elek"`)
	if !strings.Contains(xml, "<players version=\"1\">") {
		t.Fatal("hiányzó players gyökér")
	}
	if strings.Contains(xml, `<player name="Teszt & "Elek"`) {
		t.Fatal("a felhasználónevet escape-elni kell")
	}
	if !strings.Contains(xml, "&amp;") || (!strings.Contains(xml, "&quot;") && !strings.Contains(xml, "&#34;")) {
		t.Fatal("az XML escape hiányos")
	}
	if !strings.Contains(xml, "first-time=\"false\"") {
		t.Fatal("a tutorialt ki kell kapcsolni")
	}
}

func TestSaveDirSanitizes(t *testing.T) {
	got := filepath.Base(SaveDir(`C:\Users\x\Saved Games\PathForge_Saves`, `Super:Turbo*Kart?`))
	if strings.ContainsAny(got, `:*?"<>|`) {
		t.Fatalf("a mentésmappa érvénytelen karaktert tartalmaz: %s", got)
	}
	if got != "Super_Turbo_Kart_" {
		t.Fatalf("váratlan mentésmappa: %s", got)
	}
}

func TestExpandReplacesAll(t *testing.T) {
	got := expand([]string{"--name", "{NAME}", "--port", "{PORT}", "{NAME}"}, map[string]string{"NAME": "Peti", "PORT": "2759"})
	want := []string{"--name", "Peti", "--port", "2759", "Peti"}
	if len(got) != len(want) {
		t.Fatalf("hossz eltérés: %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("expand[%d] = %q, várt %q", i, got[i], want[i])
		}
	}
}

func TestResolveAssetFallback(t *testing.T) {
	p, ok := ByKey("xonotic")
	if !ok {
		t.Fatal("xonotic hiányzik")
	}
	asset, err := ResolveAsset(t.Context(), p)
	if err != nil {
		t.Fatalf("közvetlen URL-t várunk: %v", err)
	}
	if !strings.Contains(asset.URL, "xonotic") {
		t.Fatalf("váratlan letöltési URL: %s", asset.URL)
	}
}

func TestPrepareRejectsExeOutsideGames(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	exe := filepath.Join(outside, "game.exe")
	if err := os.WriteFile(exe, []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}
	p, ok := ByKey("openttd")
	if !ok {
		t.Fatal("openttd hiányzik")
	}
	d := Detected{Profile: p, Root: root, Exe: exe, Dir: outside, Found: true}
	if _, err := Prepare(d, PrepareOptions{Username: "Teszt", SavesRoot: t.TempDir(), Port: p.Port}); err == nil {
		t.Fatal("a games mappán kívüli futtatható fájlt el kell utasítani")
	}
}
