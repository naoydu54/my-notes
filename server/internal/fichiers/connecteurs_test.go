package fichiers

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestContenuAvecAjout(t *testing.T) {
	cas := []struct{ nom, contenu, texte, attendu string }{
		{"LF avec fin", "a\nb\n", "c", "a\nb\nc\n"},
		{"LF sans fin", "a\nb", "c\nd", "a\nb\nc\nd\n"},
		{"CRLF", "a\r\nb\r\n", "c\nd\n", "a\r\nb\r\nc\r\nd\r\n"},
		{"CRLF sans fin", "a\r\nb", "c\r\nd", "a\r\nb\r\nc\r\nd\r\n"},
		{"vide", "", "c", "c\n"},
		{"BOM seul", "\xef\xbb\xbf", "c", "\xef\xbb\xbfc\n"},
		{"BOM et CRLF", "\xef\xbb\xbfa\r\n", "c", "\xef\xbb\xbfa\r\nc\r\n"},
		{"sans saut de ligne", "a", "b", "a\nb\n"},
		{"espaces conservés", "  - x  \n", "  y  ", "  - x  \n  y  \n"},
		{"CR isolé", "a\n", "b\rc", "a\nb\nc\n"},
	}
	for _, c := range cas {
		if got := string(ContenuAvecAjout([]byte(c.contenu), c.texte)); got != c.attendu {
			t.Errorf("%s : %q, attendu %q", c.nom, got, c.attendu)
		}
	}
}

func TestConnecteursUtilisation(t *testing.T) {
	s, _ := preparer(t, nil)
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	s.maintenant = func() time.Time { return now }
	c, cle, err := s.CreerConnecteur("  Mon assistant ", DroitsLecture, "")
	if err != nil || c.Nom != "Mon assistant" || c.Ecriture() {
		t.Fatalf("%+v %v", c, err)
	}
	if _, ok := s.VerifierConnecteur(cle + "x"); ok {
		t.Error("clé modifiée acceptée")
	}
	if _, ok := s.VerifierConnecteur(""); ok {
		t.Error("clé vide acceptée")
	}
	v, ok := s.VerifierConnecteur(cle)
	if !ok || v.DerniereUtilisation == nil || *v.DerniereUtilisation != "2026-12-15T10:00:00Z" {
		t.Fatalf("vérification : %+v %v", v, ok)
	}
	// Moins de 10 minutes plus tard : date inchangée.
	now = now.Add(5 * time.Minute)
	v, _ = s.VerifierConnecteur(cle)
	if *v.DerniereUtilisation != "2026-12-15T10:00:00Z" {
		t.Errorf("date réécrite trop tôt : %s", *v.DerniereUtilisation)
	}
	now = now.Add(6 * time.Minute)
	s.VerifierConnecteur(cle)
	l, _ := s.ListerConnecteurs()
	if len(l) != 1 || *l[0].DerniereUtilisation != "2026-12-15T10:11:00Z" {
		t.Errorf("date non mise à jour : %+v", l)
	}
	// Clé HMAC changée (mot de passe changé) : clé invalide.
	s.DefinirCleConnecteurs([]byte("autre clé"))
	if _, ok := s.VerifierConnecteur(cle); ok {
		t.Error("clé acceptée après changement de la clé HMAC")
	}
	for range MaxConnecteurs - 1 {
		if _, _, err := s.CreerConnecteur("x", DroitsEcriture, ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := s.CreerConnecteur("x", DroitsEcriture, ""); err == nil {
		t.Error("limite du nombre de clés non appliquée")
	}
}

// Après un changement de clé de signature (NOTES_CLE_SECRETE, mot de passe…),
// les clés existantes sont signalées invalides et peuvent être supprimées.
func TestConnecteursInvalidesApresChangementDeCle(t *testing.T) {
	s, _ := preparer(t, nil)
	s.DefinirCleConnecteurs([]byte("première clé"))
	c, _, err := s.CreerConnecteur("Assistant", DroitsLecture, "")
	if err != nil {
		t.Fatal(err)
	}
	if l, _ := s.ListerConnecteurs(); len(l) != 1 || l[0].Statut != PartageActif {
		t.Fatalf("statut initial : %+v", l)
	}
	s.DefinirCleConnecteurs([]byte("autre clé"))
	if l, _ := s.ListerConnecteurs(); len(l) != 1 || l[0].Statut != PartageInvalide {
		t.Fatalf("statut après changement : %+v", l)
	}
	if err := s.SupprimerConnecteur(c.ID); err != nil {
		t.Fatal(err)
	}
	if l, _ := s.ListerConnecteurs(); len(l) != 0 {
		t.Errorf("clé invalide non supprimée : %+v", l)
	}
}

func TestConnecteurDossierDoitExister(t *testing.T) {
	s, dir := preparer(t, map[string]string{"Inbox/a.md": "x", "Note.md": "y"})
	if err := os.Symlink("Inbox", filepath.Join(dir, "Lien")); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"Absent", "Note.md", "Lien", "Inbox/a.md/x"} {
		if _, _, err := s.CreerConnecteur("x", DroitsEcriture, d); !errors.Is(err, ErrDemandeInvalide) {
			t.Errorf("dossier %q accepté : %v", d, err)
		}
	}
	if _, _, err := s.CreerConnecteur("x", DroitsEcriture, "Inbox/"); err != nil {
		t.Errorf("dossier existant refusé : %v", err)
	}
}
