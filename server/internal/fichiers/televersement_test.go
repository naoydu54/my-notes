package fichiers

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

func TestTeleverserCollisionsEtCreationDossier(t *testing.T) {
	s, dir := preparer(t, map[string]string{"PJ/photo.png": "ancien", "PJ/photo (2).png": "ancien 2"})

	p, err := s.Televerser("PJ", "photo.png", strings.NewReader("nouveau"))
	if err != nil || p != "PJ/photo (3).png" {
		t.Fatalf("collision : %q %v", p, err)
	}
	if lireDisque(t, dir, "PJ/photo.png") != "ancien" || lireDisque(t, dir, "PJ/photo (2).png") != "ancien 2" {
		t.Error("un fichier existant a été modifié")
	}
	if lireDisque(t, dir, p) != "nouveau" {
		t.Error("contenu écrit")
	}

	// Dossier absent (avec accents) : créé ; racine ("") acceptée.
	if p, err := s.Televerser("Été/Photos", "Vue (mer).jpg", strings.NewReader("x")); err != nil || p != "Été/Photos/Vue (mer).jpg" {
		t.Fatalf("nouveau dossier : %q %v", p, err)
	}
	if p, err := s.Televerser("", "a.pdf", strings.NewReader("x")); err != nil || p != "a.pdf" {
		t.Fatalf("racine : %q %v", p, err)
	}
	// Un dossier portant le nom visé compte comme occupé.
	if err := os.Mkdir(filepath.Join(dir, "PJ", "d.png"), 0o755); err != nil {
		t.Fatal(err)
	}
	if p, err := s.Televerser("PJ", "d.png", strings.NewReader("x")); err != nil || p != "PJ/d (2).png" {
		t.Fatalf("dossier homonyme : %q %v", p, err)
	}
	// L'index est à jour (résolution des liens).
	if c, ok, _ := s.ResoudreLien("Vue (mer).jpg", ""); !ok || c != "Été/Photos/Vue (mer).jpg" {
		t.Errorf("index non mis à jour : %q", c)
	}
	aucunTemporaire(t, dir)
}

func TestTeleverserNomsRefuses(t *testing.T) {
	s, dir := preparer(t, map[string]string{"fichier.md": "x"})
	exterieur := t.TempDir()
	if err := os.Symlink(exterieur, filepath.Join(dir, "lienDossier")); err != nil {
		t.Fatal(err)
	}
	cas := []struct {
		dossier, nom string
		attendu      error
	}{
		{"PJ", "../x.png", ErrCheminInvalide},
		{"PJ", "a/b.png", ErrCheminInvalide},
		{"PJ", ".cache.png", ErrCheminInvalide},
		{"PJ", "..", ErrCheminInvalide},
		{"PJ", "", ErrCheminInvalide},
		{"PJ", "x\x00.png", ErrCheminInvalide},
		{"PJ", `a\b.png`, ErrCheminInvalide},
		{"PJ", "x#1.png", ErrNomInterdit},
		{"PJ", "x​.png", ErrNomInterdit},
		{"../dehors", "x.png", ErrCheminInvalide},
		{"/tmp", "x.png", ErrCheminInvalide},
		{".trash", "x.png", ErrCheminInvalide},
		{"a/../b", "x.png", ErrCheminInvalide},
		{"Nouveau [1]", "x.png", ErrNomInterdit},
		{"fichier.md", "x.png", ErrCheminInvalide},
		{"lienDossier", "x.png", ErrNonPrisEnCharge},
		{"lienDossier/sous", "x.png", ErrNonPrisEnCharge},
	}
	for _, c := range cas {
		if _, err := s.Televerser(c.dossier, c.nom, strings.NewReader("x")); !errors.Is(err, c.attendu) {
			t.Errorf("%q / %q : %v, attendu %v", c.dossier, c.nom, err, c.attendu)
		}
	}
	if entrees, _ := os.ReadDir(exterieur); len(entrees) != 0 {
		t.Error("écriture hors du dossier des notes")
	}
	for _, d := range []string{"PJ", "Nouveau [1]", "dehors"} {
		if _, err := os.Stat(filepath.Join(dir, d)); err == nil {
			t.Errorf("dossier %q créé malgré le refus", d)
		}
	}
}

type lecteurEnErreur struct{ n int }

func (l *lecteurEnErreur) Read(p []byte) (int, error) {
	if l.n > 0 {
		k := min(l.n, len(p))
		l.n -= k
		return k, nil
	}
	return 0, io.ErrUnexpectedEOF
}

func TestTeleverserEchecLectureNeLaisseRien(t *testing.T) {
	s, dir := preparer(t, nil)
	if _, err := s.Televerser("PJ", "x.png", &lecteurEnErreur{n: 100000}); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("erreur attendue : %v", err)
	}
	entrees, _ := os.ReadDir(filepath.Join(dir, "PJ"))
	if len(entrees) != 0 {
		t.Errorf("restes après échec : %v", entrees)
	}
}

func TestTeleverserConcurrent(t *testing.T) {
	s, dir := preparer(t, nil)
	const n = 8
	var wg sync.WaitGroup
	chemins := make([]string, n)
	for i := range n {
		wg.Go(func() {
			p, err := s.Televerser("PJ", "img.png", strings.NewReader(strings.Repeat("x", i+1)))
			if err != nil {
				t.Error(err)
			}
			chemins[i] = p
		})
	}
	wg.Wait()
	slices.Sort(chemins)
	if len(slices.Compact(chemins)) != n {
		t.Fatalf("noms en double : %v", chemins)
	}
	entrees, _ := os.ReadDir(filepath.Join(dir, "PJ"))
	if len(entrees) != n {
		t.Errorf("%d fichiers sur disque, %d attendus", len(entrees), n)
	}
	aucunTemporaire(t, dir)
}

func TestFichiersListePlate(t *testing.T) {
	s, dir := preparer(t, map[string]string{
		"b.md": "x", "A/c.png": "x", "A/B/d.md": "x", ".obsidian/app.json": "{}", ".trash/vieux.md": "x", "A/.cache": "x",
	})
	if err := os.Symlink(filepath.Join(dir, "b.md"), filepath.Join(dir, "lien.md")); err != nil {
		t.Fatal(err)
	}
	// Ajout hors de l'application après le démarrage : visible.
	if err := os.WriteFile(filepath.Join(dir, "ajout.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	l, err := s.Fichiers()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"A/B/d.md", "A/c.png", "ajout.md", "b.md"}; !slices.Equal(l, want) {
		t.Errorf("liste : %v, attendu %v", l, want)
	}
}

// aucunTemporaire vérifie qu'aucun fichier temporaire d'écriture ne traîne.
func aucunTemporaire(t *testing.T, dir string) {
	t.Helper()
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && estTemporaire(d.Name()) {
			t.Errorf("temporaire restant : %s", p)
		}
		return nil
	})
}
