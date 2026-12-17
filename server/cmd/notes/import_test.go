package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSousCommandeImport(t *testing.T) {
	var sortie, messages bytes.Buffer
	if code := importer([]string{"--help"}, &sortie, &messages); code != 0 || !strings.Contains(messages.String(), "--dry-run") {
		t.Errorf("--help : code %d, %q", code, messages.String())
	}
	if code := importer([]string{"--from", "x"}, &sortie, &messages); code != 2 {
		t.Errorf("--to manquant : code %d", code)
	}
	if code := importer([]string{"--inconnue"}, &sortie, &messages); code != 2 {
		t.Errorf("option inconnue : code %d", code)
	}

	base := t.TempDir()
	coffre := filepath.Join(base, "coffre")
	if err := os.MkdirAll(coffre, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(coffre, "a.md"), []byte("[[b]]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(base, "notes")
	sortie.Reset()
	if code := importer([]string{"--from", coffre, "--to", dst, "--dry-run"}, &sortie, &messages); code != 0 {
		t.Errorf("simulation : code %d\n%s", code, sortie.String())
	}
	if !strings.Contains(sortie.String(), "SIMULATION") || !strings.Contains(sortie.String(), "1 préexistant(s)") {
		t.Errorf("sortie : %s", sortie.String())
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Error("la simulation a créé la destination")
	}
	if code := importer([]string{"--from", coffre, "--to", dst}, &sortie, &messages); code != 0 {
		t.Errorf("import : code %d", code)
	}
	// Erreur sur un fichier : code 1.
	if err := os.WriteFile(filepath.Join(coffre, "c.md"), []byte("c"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dst, "c.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	if code := importer([]string{"--from", coffre, "--to", dst}, &sortie, &messages); code != 1 {
		t.Errorf("erreur sur un fichier : code %d", code)
	}
	// Emplacements refusés : code 1, message.
	messages.Reset()
	if code := importer([]string{"--from", coffre, "--to", filepath.Join(coffre, "n")}, &sortie, &messages); code != 1 || !strings.Contains(messages.String(), "Erreur") {
		t.Errorf("destination dans le coffre : code %d, %q", code, messages.String())
	}
}
