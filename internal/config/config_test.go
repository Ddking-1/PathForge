package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDirUsable(t *testing.T) {
	base := t.TempDir()
	if !dirUsable(filepath.Join(base, "uj-mappa")) {
		t.Fatal("az új mappa létrehozható kell legyen")
	}
	if !dirUsable(base) {
		t.Fatal("a létező, írható mappa használható kell legyen")
	}
	// Egy létező fájl nem használható mappaként.
	file := filepath.Join(base, "fajl.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if dirUsable(file) {
		t.Fatal("fájl nem lehet mappa")
	}
}
