package connecteur

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"notes-app/server/internal/fichiers"
)

func nouveauConnecteur(t *testing.T) *Serveur {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/Note.md", []byte("# Note\nbonjour\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	racine, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { racine.Close() })
	notes, err := fichiers.Nouveau(racine, nil)
	if err != nil {
		t.Fatal(err)
	}
	return Nouveau(notes, nil)
}

// Les outils lourds du connecteur passent un par un, sans attendre
// indéfiniment : l'interface garde l'accès aux places du service.
func TestAnalyseOccupee(t *testing.T) {
	m := nouveauConnecteur(t)
	ancien := attenteAnalyse
	attenteAnalyse = 20 * time.Millisecond
	t.Cleanup(func() { attenteAnalyse = ancien })
	m.analyse <- struct{}{}
	sortie, _ := m.Traiter(context.Background(),
		[]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"search_notes","arguments":{"query":"bonjour"}}}`),
		Acces{ID: "a"})
	if !strings.Contains(string(sortie), `"isError":true`) || !strings.Contains(string(sortie), "occupé") {
		t.Errorf("connecteur occupé : %s", sortie)
	}
	// La lecture simple n'utilise pas cette place.
	sortie, _ = m.Traiter(context.Background(),
		[]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"read_note","arguments":{"path":"Note.md"}}}`),
		Acces{ID: "a"})
	if !strings.Contains(string(sortie), "bonjour") {
		t.Errorf("lecture : %s", sortie)
	}
	<-m.analyse
	sortie, _ = m.Traiter(context.Background(),
		[]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"search_notes","arguments":{"query":"bonjour"}}}`),
		Acces{ID: "a"})
	if !strings.Contains(string(sortie), "Note.md") {
		t.Errorf("recherche : %s", sortie)
	}
}

func TestQuotaGlissant(t *testing.T) {
	m := nouveauConnecteur(t)
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	m.DefinirHorloge(func() time.Time { return now })
	for range MaxEcrituresParMinute {
		if !m.prendreQuota("a") {
			t.Fatal("quota atteint trop tôt")
		}
	}
	if m.prendreQuota("a") {
		t.Error("quota dépassé")
	}
	now = now.Add(time.Minute)
	if !m.prendreQuota("a") {
		t.Error("quota non libéré après une minute")
	}
}
