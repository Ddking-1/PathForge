package games

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCatalogComplete(t *testing.T) {
	cat := Catalog()
	if len(cat) != 9 {
		t.Fatalf("9 játékot várunk, kaptunk: %d", len(cat))
	}
	want := map[string]bool{
		"supertuxkart": false, "teeworlds": false, "hedgewars": false,
		"openra": false, "luanti": false, "wesnoth": false,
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
	xml := stkPlayersXML(`Teszt & "Elek"`, "#12ab34")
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

func TestServerNameFormat(t *testing.T) {
	cases := []struct {
		in     string
		maxLen int
		want   string
	}{
		{"TesztJatekos", 0, "PathForge - TesztJatekos"},
		{"", 0, "PathForge - Jatekos"},
		{"  Peti  ", 0, "PathForge - Peti"},
		{"Elek \"Idezojel\"", 0, "PathForge - Elek Idezojel"},
		{"NagyonHosszuJatekosNev", 20, "PathForge - NagyonHo"},
	}
	for _, c := range cases {
		if got := ServerName(c.in, c.maxLen); got != c.want {
			t.Errorf("ServerName(%q, %d) = %q, várt %q", c.in, c.maxLen, got, c.want)
		}
	}
	if !strings.HasPrefix(ServerName("NagyonHosszuJatekosNev", 12), "PathForge") {
		t.Error("rövid karakterkorlátnál is meg kell tartani a PathForge előtagot")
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

func TestDroppedGames(t *testing.T) {
	for _, key := range []string{"xonotic", "zerok"} {
		if _, ok := ByKey(key); ok {
			t.Fatalf("a %s játéknak nem szabad a katalógusban lennie (2,2 GB keret)", key)
		}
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
