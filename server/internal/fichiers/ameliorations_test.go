package fichiers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// horloge : horloge réglable pour les tests.
type horloge struct {
	mu sync.Mutex
	t  time.Time
}

func (h *horloge) maintenant() time.Time   { h.mu.Lock(); defer h.mu.Unlock(); return h.t }
func (h *horloge) avancer(d time.Duration) { h.mu.Lock(); h.t = h.t.Add(d); h.mu.Unlock() }

func avecHorloge(s *Service) *horloge {
	h := &horloge{t: time.Date(2026, 12, 15, 10, 15, 0, 0, time.UTC)}
	s.maintenant = h.maintenant
	return h
}

func ids(t *testing.T, s *Service, chemin string) []string {
	t.Helper()
	vs, err := s.Historique(chemin)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, v := range vs {
		out = append(out, v.ID)
	}
	return out
}

func TestHistoriqueSeuilDixMinutes(t *testing.T) {
	s, dir := preparer(t, map[string]string{"n.md": "v0\r\n"})
	h := avecHorloge(s)
	v := Version([]byte("v0\r\n"))
	ecrire := func(c string) {
		t.Helper()
		var err error
		if v, err = s.Ecrire("n.md", []byte(c), v); err != nil {
			t.Fatal(err)
		}
	}
	if got := ids(t, s, "n.md"); len(got) != 0 {
		t.Fatalf("historique initial : %v", got)
	}
	ecrire("v1") // première modification : copie de v0
	if got := ids(t, s, "n.md"); !reflect.DeepEqual(got, []string{"20261215-101500-000"}) {
		t.Fatalf("après v1 : %v", got)
	}
	h.avancer(9 * time.Minute)
	ecrire("v2") // moins de 10 min : pas de copie
	if got := ids(t, s, "n.md"); len(got) != 1 {
		t.Fatalf("après v2 : %v", got)
	}
	h.avancer(2 * time.Minute)
	ecrire("v3") // plus de 10 min après la dernière version : copie de v2
	got := ids(t, s, "n.md")
	if !reflect.DeepEqual(got, []string{"20261215-102600-000", "20261215-101500-000"}) {
		t.Fatalf("après v3 : %v", got)
	}
	// Contenu octet pour octet.
	c, err := s.LireVersion("n.md", "20261215-101500-000")
	if err != nil || string(c) != "v0\r\n" {
		t.Fatalf("version 0 : %q %v", c, err)
	}
	if c, _ := s.LireVersion("n.md", got[0]); string(c) != "v2" {
		t.Errorf("version 2 : %q", c)
	}
	// Ré-enregistrer le même contenu ne crée rien.
	h.avancer(time.Hour)
	ecrire("v3")
	if len(ids(t, s, "n.md")) != 2 {
		t.Error("version créée sans modification")
	}
	// note.json, fichiers internes invisibles.
	if !strings.Contains(lireDisque(t, dir, ".notes-app/historique/"+idHistorique("n.md")+"/note.json"), `"chemin":"n.md"`) {
		t.Error("note.json absent ou faux")
	}
	arbre, _ := s.Arbre()
	if len(arbre.Enfants) != 1 {
		t.Errorf("l'historique apparaît dans l'arbre : %+v", arbre.Enfants)
	}
	// Les fichiers non .md n'ont pas d'historique ; la création non plus.
	if _, err := s.Ecrire("x.txt", []byte("a"), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Ecrire("x.txt", []byte("b"), Version([]byte("a"))); err != nil {
		t.Fatal(err)
	}
	if len(ids(t, s, "x.txt")) != 0 {
		t.Error("historique d'un fichier non .md")
	}
}

func TestHistoriqueIdentifiantsInvalides(t *testing.T) {
	s, _ := preparer(t, map[string]string{"n.md": "x"})
	for _, id := range []string{"", "../../n", "20261215-101500", "20261215-101500-000.md", "2026121a-101500-000", "20261215-101500-000/x"} {
		if _, err := s.LireVersion("n.md", id); !errors.Is(err, ErrDemandeInvalide) {
			t.Errorf("LireVersion(%q) : %v", id, err)
		}
		if _, err := s.RestaurerVersion("n.md", id, Version([]byte("x"))); !errors.Is(err, ErrDemandeInvalide) {
			t.Errorf("RestaurerVersion(%q) : %v", id, err)
		}
	}
	for _, c := range []string{"../x.md", "/x.md", ".notes-app/preferences.json"} {
		if _, err := s.Historique(c); !errors.Is(err, ErrCheminInvalide) {
			t.Errorf("Historique(%q) : %v", c, err)
		}
	}
	if _, err := s.LireVersion("n.md", "20261215-101500-000"); !errors.Is(err, ErrIntrouvable) {
		t.Errorf("version absente : %v", err)
	}
}

func TestHistoriqueMaximumCent(t *testing.T) {
	s, _ := preparer(t, map[string]string{"n.md": "0"})
	h := avecHorloge(s)
	v := Version([]byte("0"))
	for i := 1; i <= 105; i++ {
		h.avancer(11 * time.Minute)
		var err error
		if v, err = s.Ecrire("n.md", []byte(fmt.Sprint(i)), v); err != nil {
			t.Fatal(err)
		}
	}
	got := ids(t, s, "n.md")
	if len(got) != 100 {
		t.Fatalf("%d versions", len(got))
	}
	// Les plus anciennes (contenus 0 à 4) sont parties.
	if c, _ := s.LireVersion("n.md", got[len(got)-1]); string(c) != "5" {
		t.Errorf("plus ancienne conservée : %q", c)
	}
	if c, _ := s.LireVersion("n.md", got[0]); string(c) != "104" {
		t.Errorf("plus récente : %q", c)
	}
}

func TestHistoriqueSuitDeplacement(t *testing.T) {
	s, dir := preparer(t, map[string]string{"A/n.md": "v0", "A/m.md": "m0", "lien.md": "[[n]]"})
	h := avecHorloge(s)
	if _, err := s.Ecrire("A/n.md", []byte("v1"), Version([]byte("v0"))); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Ecrire("A/m.md", []byte("m1"), Version([]byte("m0"))); err != nil {
		t.Fatal(err)
	}
	h.avancer(time.Hour)
	// Renommage d'un fichier, avec mise à jour des liens : lien.md reçoit une version.
	if _, err := s.Deplacer(context.Background(), "A/n.md", "A/n2.md", true, false); err != nil {
		t.Fatal(err)
	}
	if len(ids(t, s, "A/n.md")) != 0 || len(ids(t, s, "A/n2.md")) != 1 {
		t.Fatalf("après renommage : %v / %v", ids(t, s, "A/n.md"), ids(t, s, "A/n2.md"))
	}
	if lireDisque(t, dir, "lien.md") != "[[n2]]" {
		t.Fatalf("lien non mis à jour : %q", lireDisque(t, dir, "lien.md"))
	}
	if got := ids(t, s, "lien.md"); len(got) != 1 {
		t.Errorf("version avant réécriture des liens : %v", got)
	} else if c, _ := s.LireVersion("lien.md", got[0]); string(c) != "[[n]]" {
		t.Errorf("contenu de la version : %q", c)
	}
	// Déplacement d'un dossier : toutes ses notes.
	if _, err := s.Deplacer(context.Background(), "A", "B/A", false, false); err != nil {
		t.Fatal(err)
	}
	if len(ids(t, s, "B/A/n2.md")) != 1 || len(ids(t, s, "B/A/m.md")) != 1 || len(ids(t, s, "A/m.md")) != 0 {
		t.Error("l'historique n'a pas suivi le dossier")
	}
	if !strings.Contains(lireDisque(t, dir, ".notes-app/historique/"+idHistorique("B/A/m.md")+"/note.json"), "B/A/m.md") {
		t.Error("note.json non mis à jour")
	}
	// Corbeille puis restauration : l'historique est retrouvé.
	cible, err := s.MettreALaCorbeille("B/A/m.md")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Restaurer(cible); err != nil {
		t.Fatal(err)
	}
	if len(ids(t, s, "B/A/m.md")) != 1 {
		t.Error("historique perdu après corbeille")
	}
}

func TestRestaurerVersion(t *testing.T) {
	s, dir := preparer(t, map[string]string{"n.md": "ancien\r\n"})
	h := avecHorloge(s)
	v, err := s.Ecrire("n.md", []byte("récent"), Version([]byte("ancien\r\n")))
	if err != nil {
		t.Fatal(err)
	}
	id := ids(t, s, "n.md")[0]
	h.avancer(time.Minute) // moins de 10 min : la restauration copie quand même
	// Conflit : la note a changé.
	var conflit *ErreurConflit
	if _, err := s.RestaurerVersion("n.md", id, "périmée"); !errors.As(err, &conflit) || conflit.VersionActuelle != v {
		t.Fatalf("conflit attendu : %v", err)
	}
	if lireDisque(t, dir, "n.md") != "récent" {
		t.Fatal("note modifiée malgré le conflit")
	}
	nv, err := s.RestaurerVersion("n.md", id, v)
	if err != nil {
		t.Fatal(err)
	}
	if lireDisque(t, dir, "n.md") != "ancien\r\n" || nv != Version([]byte("ancien\r\n")) {
		t.Fatalf("restauration : %q", lireDisque(t, dir, "n.md"))
	}
	got := ids(t, s, "n.md")
	if len(got) != 2 {
		t.Fatalf("versions : %v", got)
	}
	if c, _ := s.LireVersion("n.md", got[0]); string(c) != "récent" {
		t.Errorf("état avant restauration non conservé : %q", c)
	}
	// Restaurer un contenu identique : rien n'est écrit.
	if v2, err := s.RestaurerVersion("n.md", got[1], nv); err != nil || v2 != nv || len(ids(t, s, "n.md")) != 2 {
		t.Errorf("restauration identique : %v %v", v2, err)
	}
	if _, err := s.RestaurerVersion("absente.md", id, v); !errors.Is(err, ErrIntrouvable) {
		t.Errorf("note absente : %v", err)
	}
}

func TestHistoriqueLienSymboliqueRefuse(t *testing.T) {
	s, dir := preparer(t, map[string]string{"n.md": "a"})
	ailleurs := t.TempDir()
	if err := os.Symlink(ailleurs, filepath.Join(dir, ".notes-app")); err != nil {
		t.Skip("liens symboliques non pris en charge")
	}
	// L'enregistrement réussit quand même ; rien n'est écrit ailleurs.
	if _, err := s.Ecrire("n.md", []byte("b"), Version([]byte("a"))); err != nil {
		t.Fatal(err)
	}
	if e, _ := os.ReadDir(ailleurs); len(e) != 0 {
		t.Errorf("écriture hors du dossier : %v", e)
	}
	if _, err := s.Historique("n.md"); !errors.Is(err, ErrNonPrisEnCharge) {
		t.Errorf("lecture via lien symbolique : %v", err)
	}
}

func TestBasculerCase(t *testing.T) {
	const note = "# T\r\n- [ ] un\r\n  * [x] deux\r\n1. [X] trois\r\ntexte\r\n- [ ] fin"
	cas := []struct {
		nom      string
		ligne    int
		attendu  string
		cochee   bool
		resultat string // "" : inchangé
		err      string // "conflit", "invalide"
	}{
		{"cocher CRLF", 2, "- [ ] un", true, "# T\r\n- [x] un\r\n  * [x] deux\r\n1. [X] trois\r\ntexte\r\n- [ ] fin", ""},
		{"décocher", 3, "  * [x] deux", false, "# T\r\n- [ ] un\r\n  * [ ] deux\r\n1. [X] trois\r\ntexte\r\n- [ ] fin", ""},
		{"décocher X majuscule", 4, "1. [X] trois", false, "# T\r\n- [ ] un\r\n  * [x] deux\r\n1. [ ] trois\r\ntexte\r\n- [ ] fin", ""},
		{"dernière ligne sans fin", 6, "- [ ] fin", true, "# T\r\n- [ ] un\r\n  * [x] deux\r\n1. [X] trois\r\ntexte\r\n- [x] fin", ""},
		{"déjà cochée", 3, "  * [x] deux", true, "", ""},
		{"déjà décochée", 2, "- [ ] un", false, "", ""},
		{"ligne différente", 2, "- [ ] autre", true, "", "conflit"},
		{"ligne décalée", 3, "- [ ] un", true, "", "conflit"},
		{"ligne hors du fichier", 99, "- [ ] un", true, "", "conflit"},
		{"ligne zéro", 0, "", true, "", "conflit"},
		{"pas une case", 5, "texte", true, "", "invalide"},
	}
	for _, c := range cas {
		t.Run(c.nom, func(t *testing.T) {
			s, dir := preparer(t, map[string]string{"n.md": note})
			complet := filepath.Join(dir, "n.md")
			ancienne := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
			_ = os.Chtimes(complet, ancienne, ancienne)
			v, err := s.BasculerCase("n.md", c.ligne, c.attendu, c.cochee)
			var conflit *ErreurConflit
			switch c.err {
			case "conflit":
				if !errors.As(err, &conflit) || conflit.VersionActuelle != Version([]byte(note)) || conflit.Error() != MessageNoteChangee {
					t.Fatalf("conflit attendu : %v", err)
				}
			case "invalide":
				if !errors.Is(err, ErrDemandeInvalide) {
					t.Fatalf("refus attendu : %v", err)
				}
			default:
				if err != nil {
					t.Fatal(err)
				}
			}
			attendu := c.resultat
			if attendu == "" {
				attendu = note
			}
			if got := lireDisque(t, dir, "n.md"); got != attendu {
				t.Fatalf("contenu :\n%q\nattendu\n%q", got, attendu)
			}
			if c.err == "" && v != Version([]byte(attendu)) {
				t.Error("version renvoyée incorrecte")
			}
			if c.resultat == "" {
				info, _ := os.Stat(complet)
				if !info.ModTime().Equal(ancienne) {
					t.Error("fichier réécrit alors que rien ne change")
				}
			} else if diff := octetsDifferents(note, attendu); diff != 1 {
				t.Errorf("%d octets modifiés", diff)
			}
		})
	}
	for _, c := range []struct {
		note  string
		ligne int
	}{
		{"```\n- [ ] a\n```", 2},
		{"texte\n\n    - [ ] a", 3},
		{"---\nx: 1\n---\n", 2},
	} {
		s, dir := preparer(t, map[string]string{"n.md": c.note})
		lignes := strings.Split(c.note, "\n")
		if _, err := s.BasculerCase("n.md", c.ligne, lignes[c.ligne-1], true); !errors.Is(err, ErrDemandeInvalide) {
			t.Errorf("%q : %v", c.note, err)
		}
		if lireDisque(t, dir, "n.md") != c.note {
			t.Errorf("%q : note modifiée", c.note)
		}
	}
	s, _ := preparer(t, map[string]string{"n.txt": "- [ ] a"})
	if _, err := s.BasculerCase("n.txt", 1, "- [ ] a", true); !errors.Is(err, ErrDemandeInvalide) {
		t.Errorf("fichier non .md : %v", err)
	}
	if _, err := s.BasculerCase("../n.md", 1, "- [ ] a", true); !errors.Is(err, ErrCheminInvalide) {
		t.Errorf("chemin piégé : %v", err)
	}
}

func octetsDifferents(a, b string) int {
	if len(a) != len(b) {
		return -1
	}
	n := 0
	for i := range len(a) {
		if a[i] != b[i] {
			n++
		}
	}
	return n
}

func TestBasculerCaseBOM(t *testing.T) {
	s, dir := preparer(t, map[string]string{"n.md": "\xef\xbb\xbf- [ ] a\r\n- [ ] b"})
	if _, err := s.BasculerCase("n.md", 1, "\xef\xbb\xbf- [ ] a", true); err == nil {
		t.Error("attendu avec BOM accepté")
	}
	if _, err := s.BasculerCase("n.md", 1, "- [ ] a", true); err != nil {
		t.Fatal(err)
	}
	if got := lireDisque(t, dir, "n.md"); got != "\xef\xbb\xbf- [x] a\r\n- [ ] b" {
		t.Errorf("contenu : %q", got)
	}
}

func TestBasculerCaseHistorique(t *testing.T) {
	s, _ := preparer(t, map[string]string{"n.md": "- [ ] a\n"})
	avecHorloge(s)
	if _, err := s.BasculerCase("n.md", 1, "- [ ] a", true); err != nil {
		t.Fatal(err)
	}
	got := ids(t, s, "n.md")
	if len(got) != 1 {
		t.Fatalf("versions : %v", got)
	}
	if c, _ := s.LireVersion("n.md", got[0]); string(c) != "- [ ] a\n" {
		t.Errorf("version : %q", c)
	}
}

func TestTachesService(t *testing.T) {
	notes := map[string]string{
		"b.md":        "- [x] b1\n```\n- [ ] code\n```\n",
		"a.md":        "---\nx: - [ ] fm\n---\n- [ ] a1\r\n",
		"c.txt":       "- [ ] pas une note",
		".cache/d.md": "- [ ] caché",
	}
	s, _ := preparer(t, notes)
	got, tronque, err := s.Taches(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	attendu := []Tache{{"a.md", 4, "- [ ] a1", false}, {"b.md", 1, "- [x] b1", true}}
	if tronque || !reflect.DeepEqual(got, attendu) {
		t.Errorf("tâches : %+v %v", got, tronque)
	}

	// Volume : peu de tâches mais très longues.
	long := "- [ ] " + strings.Repeat("x", 1900) + "\n"
	s, _ = preparer(t, map[string]string{"a.md": strings.Repeat(long, 1500)})
	got, tronque, err = s.Taches(context.Background())
	if err != nil || !tronque || len(got) >= 1500 || len(got) < 1000 {
		t.Errorf("volume : %d %v %v", len(got), tronque, err)
	}
	s, _ = preparer(t, map[string]string{"a.md": strings.Repeat("- [ ] t\n", 2000), "b.md": strings.Repeat("- [ ] u\n", 2000)})
	got, tronque, err = s.Taches(context.Background())
	if err != nil || !tronque || len(got) != MaxTaches {
		t.Errorf("limite : %d %v %v", len(got), tronque, err)
	}
}

func TestEtiquettesService(t *testing.T) {
	s, dir := preparer(t, map[string]string{
		"a.md":      "#Projet/x et #idée\n`#code`",
		"b.md":      "---\ntags: [projet, perso]\n---\n#projet/X",
		"c/d.md":    "#projet",
		"e.txt":     "#pastexte",
		"f.md":      "#123 # Titre",
		"Projet.md": "#projets",
	})
	h := avecHorloge(s)
	ctx := context.Background()
	et, err := s.Etiquettes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	attendu := []Etiquette{{"idée", 1}, {"perso", 1}, {"projet", 2}, {"Projet/x", 2}, {"projets", 1}}
	if !reflect.DeepEqual(et, attendu) {
		t.Fatalf("étiquettes : %+v", et)
	}
	notes, err := s.NotesEtiquetees(ctx, "#PROJET")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(notes, []NoteEtiquetee{{"a.md", "a"}, {"b.md", "b"}, {"c/d.md", "d"}}) {
		t.Errorf("notes de projet : %+v", notes)
	}
	if n, _ := s.NotesEtiquetees(ctx, "projet/x"); len(n) != 2 {
		t.Errorf("projet/x : %+v", n)
	}
	if _, err := s.NotesEtiquetees(ctx, " # "); !errors.Is(err, ErrDemandeInvalide) {
		t.Errorf("nom vide : %v", err)
	}
	// Une écriture par l'application invalide le cache.
	if _, err := s.Ecrire("g.md", []byte("#nouvelle"), ""); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.NotesEtiquetees(ctx, "nouvelle"); len(n) != 1 {
		t.Error("cache non invalidé après écriture")
	}
	// Modification hors application : vue après expiration du cache.
	if err := os.WriteFile(filepath.Join(dir, "h.md"), []byte("#externe"), 0o644); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.NotesEtiquetees(ctx, "externe"); len(n) != 0 {
		t.Error("le cache aurait dû servir")
	}
	h.avancer(2 * dureeIndexEtiquettes)
	if n, _ := s.NotesEtiquetees(ctx, "externe"); len(n) != 1 {
		t.Error("cache non expiré")
	}
	// Corbeille : invalidation.
	if _, err := s.MettreALaCorbeille("h.md"); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.NotesEtiquetees(ctx, "externe"); len(n) != 0 {
		t.Error("cache non invalidé après corbeille")
	}
}

func TestPreferencesJournalEtModeles(t *testing.T) {
	cas := []struct {
		brut string
		ok   bool
	}{
		{`{"journal":{"dossier":"Journal","modele":"Modèles/Journal.md"},"modeles":{"dossier":"Modèles"}}`, true},
		{`{"journal":{"dossier":""},"modeles":{"dossier":""}}`, true},
		{`{"journal":{"dossier":"../x"}}`, false},
		{`{"journal":{"dossier":"J","modele":"/abs.md"}}`, false},
		{`{"modeles":{"dossier":".cache"}}`, false},
		{`{"journal":{"dossier":"J","inconnu":1}}`, false},
	}
	for _, c := range cas {
		_, err := DecoderPreferences([]byte(c.brut))
		if (err == nil) != c.ok {
			t.Errorf("%s : %v", c.brut, err)
		}
	}

	s, dir := preparer(t, map[string]string{"Modèles/Journal.md": "m", "Journal/2026-12-15.md": "j"})
	if _, err := s.EcrirePreferences([]byte(cas[0].brut), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Deplacer(context.Background(), "Modèles", "Gabarits", false, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Deplacer(context.Background(), "Journal", "Quotidien", false, false); err != nil {
		t.Fatal(err)
	}
	p, _, _ := s.LirePreferences()
	if p.Journal == nil || p.Journal.Dossier != "Quotidien" || p.Journal.Modele != "Gabarits/Journal.md" ||
		p.Modeles == nil || p.Modeles.Dossier != "Gabarits" {
		t.Fatalf("après déplacement : %+v %+v", p.Journal, p.Modeles)
	}
	if _, err := s.MettreALaCorbeille("Gabarits/Journal.md"); err != nil {
		t.Fatal(err)
	}
	p, _, _ = s.LirePreferences()
	if p.Journal.Modele != "" || p.Journal.Dossier != "Quotidien" {
		t.Errorf("après corbeille : %+v", p.Journal)
	}
	if !strings.Contains(lireDisque(t, dir, ".notes-app/preferences.json"), `"journal":{"dossier":"Quotidien"}`) {
		t.Errorf("fichier : %s", lireDisque(t, dir, ".notes-app/preferences.json"))
	}
}

func TestPartagesService(t *testing.T) {
	s, dir := preparer(t, map[string]string{"A/n.md": "x", "img.png": "p", "autre.md": "y"})
	h := avecHorloge(s)
	id, jeton, err := s.CreerPartage("A/n.md", 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(id) != 16 || len(jeton) != 43 {
		t.Errorf("id %q, jeton de %d caractères", id, len(jeton))
	}
	brut := lireDisque(t, dir, ".notes-app/partages.json")
	if strings.Contains(brut, jeton) || !strings.Contains(brut, s.empreinteJeton(jeton)) {
		t.Error("le jeton est enregistré en clair")
	}
	if info, _ := os.Stat(filepath.Join(dir, ".notes-app/partages.json")); info.Mode().Perm() != 0o600 {
		t.Errorf("droits : %v", info.Mode().Perm())
	}
	if c, ok := s.NotePartagee(jeton); !ok || c != "A/n.md" {
		t.Fatalf("jeton valide : %q %v", c, ok)
	}
	for _, j := range []string{"", "inconnu", jeton + "x", strings.Repeat("a", 200)} {
		if _, ok := s.NotePartagee(j); ok {
			t.Errorf("jeton %q accepté", j)
		}
	}
	// Refus : non .md, dossier, absent, chemin piégé.
	for _, c := range []string{"img.png", "A", "absent.md", "../n.md", ".notes-app/x.md"} {
		if _, _, err := s.CreerPartage(c, 0); err == nil {
			t.Errorf("partage de %q accepté", c)
		}
	}
	// Suit le déplacement.
	if _, err := s.Deplacer(context.Background(), "A", "B", false, false); err != nil {
		t.Fatal(err)
	}
	if c, ok := s.NotePartagee(jeton); !ok || c != "B/n.md" {
		t.Fatalf("après déplacement : %q %v", c, ok)
	}
	// Illimité, liste, expiration.
	id2, jeton2, err := s.CreerPartage("autre.md", 0)
	if err != nil {
		t.Fatal(err)
	}
	liste, _ := s.ListerPartages()
	if len(liste) != 2 || liste[0].Chemin != "B/n.md" || liste[0].Expire == nil || liste[1].Expire != nil || liste[1].ID != id2 {
		t.Fatalf("liste : %+v", liste)
	}
	h.avancer(25 * time.Hour)
	if _, ok := s.NotePartagee(jeton); ok {
		t.Error("partage expiré accepté")
	}
	if liste, _ := s.ListerPartages(); len(liste) != 1 {
		t.Errorf("expiré listé : %+v", liste)
	}
	// Suppression.
	if err := s.SupprimerPartage("inconnu"); !errors.Is(err, ErrIntrouvable) {
		t.Errorf("suppression inconnue : %v", err)
	}
	if err := s.SupprimerPartage(id2); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.NotePartagee(jeton2); ok {
		t.Error("partage supprimé encore valide")
	}
	// Corbeille : partage suspendu (lien invalide), rétabli à la restauration.
	id3, jeton3, _ := s.CreerPartage("B/n.md", 0)
	dest, err := s.MettreALaCorbeille("B")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.NotePartagee(jeton3); ok {
		t.Error("partage actif alors que la note est à la corbeille")
	}
	liste, _ = s.ListerPartages()
	i := slices.IndexFunc(liste, func(p Partage) bool { return p.ID == id3 })
	if i < 0 || liste[i].Statut != PartageSuspendu || liste[i].Chemin != dest+"/n.md" {
		t.Errorf("partage suspendu : %+v", liste)
	}
	if _, err := s.Restaurer(dest + "/n.md"); err != nil {
		t.Fatal(err)
	}
	if c, ok := s.NotePartagee(jeton3); !ok || c != "B/n.md" {
		t.Errorf("partage non rétabli après restauration : %q %v", c, ok)
	}
	// Corbeille puis suppression définitive (hors application) : partage oublié.
	dest, err = s.MettreALaCorbeille("B/n.md")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(dir, filepath.FromSlash(dest))); err != nil {
		t.Fatal(err)
	}
	if liste, _ := s.ListerPartages(); slices.ContainsFunc(liste, func(p Partage) bool { return p.ID == id3 }) {
		t.Error("partage d'une note purgée encore listé")
	}
	if _, ok := s.NotePartagee(jeton3); ok {
		t.Error("partage d'une note purgée accepté")
	}
	_ = id
}

func TestSessionsFichier(t *testing.T) {
	s, dir := preparer(t, nil)
	if b, err := s.LireSessions(); b != nil || err != nil {
		t.Fatalf("absent : %q %v", b, err)
	}
	if err := s.EcrireSessions([]byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, ".notes-app", "sessions.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("droits : %v %v", info, err)
	}
	if b, _ := s.LireSessions(); !bytes.Equal(b, []byte(`{"a":1}`)) {
		t.Errorf("relu : %q", b)
	}
}

func TestPartagesForgesEtCle(t *testing.T) {
	s, dir := preparer(t, map[string]string{"n.md": "x"})
	s.DefinirClePartages([]byte("cle-1"))
	_, jeton, err := s.CreerPartage("n.md", 0)
	if err != nil {
		t.Fatal(err)
	}
	// Entrée ajoutée à la main avec l'empreinte SHA-256 d'un jeton choisi.
	h := sha256.Sum256([]byte("jeton-choisi"))
	forge := `{"partages":[{"id":"0011223344556677","empreinte":"` + hex.EncodeToString(h[:]) +
		`","chemin":"n.md","cree":"2026-12-15T10:00:00Z","expire":null}]}`
	if err := os.WriteFile(filepath.Join(dir, ".notes-app", "partages.json"), []byte(forge), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.NotePartagee("jeton-choisi"); ok {
		t.Error("partage forgé accepté")
	}
	// Changement de clé (mot de passe ou TOTP changé) : partages invalidés.
	s2, _ := preparer(t, map[string]string{"n.md": "x"})
	s2.DefinirClePartages([]byte("cle-1"))
	_, jeton2, _ := s2.CreerPartage("n.md", 0)
	s2.DefinirClePartages([]byte("cle-2"))
	if _, ok := s2.NotePartagee(jeton2); ok {
		t.Error("partage valide après changement de clé")
	}
	_ = jeton
}

func TestEntretienHistorique(t *testing.T) {
	s, dir := preparer(t, map[string]string{"a.md": "a0", "b.md": "b0", "supprimee.md": "s0", "corbeille.md": "c0", "recente.md": "r0"})
	h := avecHorloge(s)
	modifier := func(chemin, de, vers string) {
		t.Helper()
		if _, err := s.Ecrire(chemin, []byte(vers), Version([]byte(de))); err != nil {
			t.Fatal(err)
		}
	}
	// Versions anciennes de toutes les notes.
	modifier("supprimee.md", "s0", "s1")
	modifier("corbeille.md", "c0", "c1")
	modifier("a.md", "a0", "a1")
	h.avancer(time.Hour)
	modifier("b.md", "b0", "b1")
	h.avancer(time.Hour)
	modifier("a.md", "a1", "a2")
	if err := os.Remove(filepath.Join(dir, "supprimee.md")); err != nil { // supprimée hors application
		t.Fatal(err)
	}
	if _, err := s.MettreALaCorbeille("corbeille.md"); err != nil {
		t.Fatal(err)
	}
	h.avancer(91 * 24 * time.Hour)
	if err := os.Remove(filepath.Join(dir, "recente.md")); err != nil {
		t.Fatal(err)
	}
	modifier("b.md", "b1", "b2") // version récente de b
	// Un dossier piégé (nom invalide) n'est jamais touché.
	piege := filepath.Join(dir, ".notes-app", "historique", "pas-un-id")
	_ = os.MkdirAll(piege, 0o755)

	quota := quotaHistorique
	t.Cleanup(func() { quotaHistorique = quota })
	// Restent c0, a0, b0, a1, b1 (2 octets chacun) ; quota de 5 octets : les
	// trois plus anciennes (c0 et a0, puis b0) partent.
	quotaHistorique = 5
	bilan, err := s.EntretenirHistorique(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if bilan.DossiersOrphelins != 1 || len(ids(t, s, "supprimee.md")) != 0 {
		t.Errorf("orphelins : %+v", bilan)
	}
	if _, err := os.Stat(piege); err != nil {
		t.Error("dossier inconnu supprimé")
	}
	if bilan.Taille != 4 || bilan.VersionsSupprimees != 3 || len(ids(t, s, "corbeille.md")) != 0 || len(ids(t, s, "b.md")) != 1 {
		t.Errorf("quota : %+v", bilan)
	}
	if got := ids(t, s, "a.md"); len(got) != 1 {
		t.Errorf("a : %v", got)
	} else if c, _ := s.LireVersion("a.md", got[0]); string(c) != "a1" {
		t.Errorf("a : version restante %q", c)
	}
	if c, _ := s.Restaurer(".trash/corbeille.md"); c != "corbeille.md" {
		t.Fatal("restauration")
	}
	// Les notes elles-mêmes ne sont jamais touchées.
	if lireDisque(t, dir, "a.md") != "a2" || lireDisque(t, dir, "b.md") != "b2" {
		t.Error("note modifiée par l'entretien")
	}
}

func TestEtiquettesContexteAnnule(t *testing.T) {
	s, _ := preparer(t, map[string]string{"a.md": "#x", "b.md": "#y"})
	ctx, annuler := context.WithCancel(context.Background())
	annuler()
	if _, err := s.Etiquettes(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("étiquettes : %v", err)
	}
	if _, _, err := s.Taches(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("tâches : %v", err)
	}
}

func TestPartagesStatutCleDeSignature(t *testing.T) {
	s, dir := preparer(t, map[string]string{"n.md": "x", "m.md": "y"})
	s.DefinirClePartages([]byte("cle-ancienne"))
	if _, _, err := s.CreerPartage("n.md", 0); err != nil {
		t.Fatal(err)
	}
	// Partage d'une version antérieure (sans témoin de clé) ajouté au fichier.
	brut, err := os.ReadFile(filepath.Join(dir, ".notes-app", "partages.json"))
	if err != nil {
		t.Fatal(err)
	}
	ancien := `{"id":"00aa00aa00aa00aa","empreinte":"` + strings.Repeat("ab", 32) + `","chemin":"m.md","cree":"2026-12-01T10:00:00Z","expire":null}`
	modifie := strings.Replace(string(brut), `"partages":[`, `"partages":[`+ancien+`,`, 1)
	if err := os.WriteFile(filepath.Join(dir, ".notes-app", "partages.json"), []byte(modifie), 0o600); err != nil {
		t.Fatal(err)
	}
	// Autre instance (autre clé) : le partage de n.md ne fonctionne plus.
	s.DefinirClePartages([]byte("cle-nouvelle"))
	_, jeton, err := s.CreerPartage("n.md", 0)
	if err != nil {
		t.Fatal(err)
	}
	liste, err := s.ListerPartages()
	if err != nil {
		t.Fatal(err)
	}
	statuts := map[string]int{}
	for _, p := range liste {
		statuts[p.Statut]++
	}
	if statuts[PartageActif] != 1 || statuts[PartageInvalide] != 1 || statuts[PartageInconnu] != 1 {
		t.Fatalf("statuts : %v (%+v)", statuts, liste)
	}
	if c, ok := s.NotePartagee(jeton); !ok || c != "n.md" {
		t.Fatal("le partage actif doit fonctionner")
	}
	// Suppression des invalides : seuls ceux d'une autre clé partent.
	n, err := s.SupprimerPartagesInvalides()
	if err != nil || n != 1 {
		t.Fatalf("supprimés : %d, %v", n, err)
	}
	liste, _ = s.ListerPartages()
	if len(liste) != 2 {
		t.Fatalf("restants : %+v", liste)
	}
	for _, p := range liste {
		if p.Statut == PartageInvalide {
			t.Fatalf("invalide restant : %+v", p)
		}
	}
	if n, _ := s.SupprimerPartagesInvalides(); n != 0 {
		t.Fatalf("deuxième passage : %d", n)
	}
	// Le fichier ne contient jamais la clé elle-même.
	brut, _ = os.ReadFile(filepath.Join(dir, ".notes-app", "partages.json"))
	if strings.Contains(string(brut), "cle-nouvelle") {
		t.Fatal("clé écrite dans le fichier")
	}
}

func TestTriNomSansExtension(t *testing.T) {
	r := []ResultatRecherche{
		{Chemin: "Test éditeur (conflit 2026-12-15).md", Nom: "Test éditeur (conflit 2026-12-15).md"},
		{Chemin: "Test éditeur.md", Nom: "Test éditeur.md"},
		{Chemin: "abc.MD", Nom: "abc.MD"},
	}
	trierResultats(r, TriNom)
	if r[0].Nom != "abc.MD" || r[1].Nom != "Test éditeur.md" {
		t.Fatalf("ordre : %v, %v, %v", r[0].Nom, r[1].Nom, r[2].Nom)
	}
}

// Recette 3 : un partage suspendu dont la note a été supprimée de la
// corbeille hors de l'application ne doit pas se rattacher à une autre note
// arrivée plus tard au même emplacement (puis restaurée), ni un partage
// orphelin à une note déplacée à son emplacement.
func TestPartagePerimeNeSeRattachePas(t *testing.T) {
	s, dir := preparer(t, map[string]string{"S/s.md": "ancien", "D/x.md": "x"})
	_, jeton, err := s.CreerPartage("S/s.md", 0)
	if err != nil {
		t.Fatal(err)
	}
	dest, err := s.MettreALaCorbeille("S/s.md")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, filepath.FromSlash(dest))); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Ecrire("S/s.md", []byte("nouveau, privé"), ""); err != nil {
		t.Fatal(err)
	}
	dest2, err := s.MettreALaCorbeille("S/s.md")
	if err != nil || dest2 != dest {
		t.Fatalf("corbeille : %q %v (attendu %q)", dest2, err, dest)
	}
	if _, err := s.Restaurer(dest2); err != nil {
		t.Fatal(err)
	}
	if c, ok := s.NotePartagee(jeton); ok {
		t.Errorf("l'ancien lien affiche la nouvelle note %q", c)
	}
	// Partage orphelin (note supprimée hors application) puis déplacement
	// d'une autre note à cet emplacement.
	_, jeton2, err := s.CreerPartage("D/x.md", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "D", "x.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Ecrire("D/y.md", []byte("autre"), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Deplacer(context.Background(), "D/y.md", "D/x.md", false, false); err != nil {
		t.Fatal(err)
	}
	if c, ok := s.NotePartagee(jeton2); ok {
		t.Errorf("le lien orphelin affiche la note déplacée %q", c)
	}
}

// Recette 3 : un partage suspendu (note à la corbeille) créé avec une autre
// clé de signature est invalide, et supprimé avec les autres invalides.
func TestPartageSuspenduCleChangee(t *testing.T) {
	s, _ := preparer(t, map[string]string{"n.md": "x"})
	s.DefinirClePartages([]byte("cle-ancienne"))
	if _, _, err := s.CreerPartage("n.md", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MettreALaCorbeille("n.md"); err != nil {
		t.Fatal(err)
	}
	s.DefinirClePartages([]byte("cle-nouvelle"))
	liste, err := s.ListerPartages()
	if err != nil || len(liste) != 1 || liste[0].Statut != PartageInvalide {
		t.Fatalf("statut : %+v %v", liste, err)
	}
	if n, err := s.SupprimerPartagesInvalides(); err != nil || n != 1 {
		t.Fatalf("supprimés : %d, %v", n, err)
	}
}

// Recette 4 : un partage orphelin (note supprimée hors de l'application) ne
// se rattache pas à une note recréée plus tard au même chemin, que la
// nouvelle note soit créée hors de l'application (File Station) ou par
// l'application ; une note modifiée normalement garde son partage.
func TestPartageOrphelinNoteRecreee(t *testing.T) {
	s, dir := preparer(t, map[string]string{"N/a.md": "- [ ] tâche\n", "N/b.md": "b", "N/c.md": "c"})
	_, jeton, err := s.CreerPartage("N/a.md", 0)
	if err != nil {
		t.Fatal(err)
	}
	// Modifications normales par l'application : le partage suit.
	_, v, err := s.Lire("N/a.md")
	if err != nil {
		t.Fatal(err)
	}
	if v, err = s.Ecrire("N/a.md", []byte("- [ ] tâche\nsuite\n"), v); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Ecrire("N/a.md", []byte("- [ ] tâche\nsuite 2\n"), v); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BasculerCase("N/a.md", 1, "- [ ] tâche", true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Deplacer(context.Background(), "N/a.md", "M/a.md", false, false); err != nil {
		t.Fatal(err)
	}
	if c, ok := s.NotePartagee(jeton); !ok || c != "M/a.md" {
		t.Fatalf("partage perdu après des modifications normales : %q %v", c, ok)
	}

	// Note remplacée hors de l'application (supprimée puis recréée au même
	// chemin : nouveau fichier, sans réutilisation du numéro d'inode).
	recreer := func(rel, contenu string) {
		t.Helper()
		complet := filepath.Join(dir, filepath.FromSlash(rel))
		tmp := complet + ".nouveau"
		if err := os.WriteFile(tmp, []byte(contenu), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(complet); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(tmp, complet); err != nil {
			t.Fatal(err)
		}
	}
	recreer("M/a.md", "autre note, privée")
	if c, ok := s.NotePartagee(jeton); ok {
		t.Errorf("le lien orphelin affiche la note recréée %q", c)
	}
	// Le partage reste listé, « à confirmer » (voir TestPartageRemplaceHorsApplication).
	if l, _ := s.ListerPartages(); len(l) != 1 || l[0].Statut != PartageAConfirmer {
		t.Errorf("partage remplacé non listé « à confirmer » : %+v", l)
	}
	if err := s.SupprimerPartage(func() string { l, _ := s.ListerPartages(); return l[0].ID }()); err != nil {
		t.Fatal(err)
	}

	// Note supprimée hors de l'application puis recréée PAR l'application
	// (création par l'interface, l'assistant IA ou un téléversement) : le
	// partage est oublié.
	_, jetonB, err := s.CreerPartage("N/b.md", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "N", "b.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Ecrire("N/b.md", []byte("nouvelle, privée"), ""); err != nil {
		t.Fatal(err)
	}
	if c, ok := s.NotePartagee(jetonB); ok {
		t.Errorf("le lien orphelin affiche la note créée par l'application %q", c)
	}
	_, jetonC, err := s.CreerPartage("N/c.md", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "N", "c.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Televerser("N", "c.md", strings.NewReader("téléversée, privée")); err != nil {
		t.Fatal(err)
	}
	if c, ok := s.NotePartagee(jetonC); ok {
		t.Errorf("le lien orphelin affiche la note téléversée %q", c)
	}
	if l, _ := s.ListerPartages(); len(l) != 0 {
		t.Errorf("partages orphelins encore listés : %+v", l)
	}
}

// Un partage créé par une version antérieure (sans identité de fichier) en
// reçoit une à la prochaine mise à jour des partages.
func TestPartageAncienIdentifie(t *testing.T) {
	s, dir := preparer(t, map[string]string{"a.md": "a", "b.md": "b"})
	_, jeton, err := s.CreerPartage("a.md", 0)
	if err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(dir, ".notes-app", "partages.json")
	brut, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(brut), `"fichier":"`) {
		t.Skip("identité de fichier non disponible sur ce système")
	}
	sans := regexp.MustCompile(`,"fichier":"[^"]*"`).ReplaceAll(brut, nil)
	if err := os.WriteFile(f, sans, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.CreerPartage("b.md", 0); err != nil {
		t.Fatal(err)
	}
	brut, _ = os.ReadFile(f)
	if n := strings.Count(string(brut), `"fichier":"`); n != 2 {
		t.Errorf("identités relevées : %d, attendu 2 (%s)", n, brut)
	}
	if _, ok := s.NotePartagee(jeton); !ok {
		t.Error("ancien partage perdu")
	}
}

// Recette 5 : les extraits de recherche ne montrent jamais le texte d'un
// commentaire « %% … %% » (masqué comme en lecture), et une correspondance
// qui ne figure que dans un commentaire ne fait pas apparaître la note.
func TestRechercheSansCommentaires(t *testing.T) {
	s, _ := preparer(t, map[string]string{
		"a.md": "intro\r\nvisible motcle %%secret motcle%% fin\r\n%%\r\nbloc motcle caché\r\n%%\r\nautre motcle\r\n",
		"b.md": "rien ici %%motcle seulement en commentaire%%\n",
		"c.md": "\ufeff`%%motcle%%` en code reste visible\n",
		"d.md": "%% jamais fermé\nmotcle caché\n",
	})
	res, err := s.Rechercher(context.Background(), "motcle")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][]Extrait{}
	for _, r := range res {
		got[r.Chemin] = r.Extraits
		for _, e := range r.Extraits {
			if strings.Contains(e.Texte, "secret") || strings.Contains(e.Texte, "caché") ||
				strings.Contains(e.Texte, "%%") && r.Chemin != "c.md" {
				t.Errorf("%s : commentaire exposé dans l'extrait %q", r.Chemin, e.Texte)
			}
		}
	}
	want := map[string][]Extrait{
		"a.md": {{Ligne: 2, Texte: "visible motcle  fin"}, {Ligne: 6, Texte: "autre motcle"}},
		"c.md": {{Ligne: 1, Texte: "`%%motcle%%` en code reste visible"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("résultats %v, attendu %v", got, want)
	}
	// Le fichier n'est pas modifié par la recherche.
	if c, _, err := s.Lire("a.md"); err != nil || !strings.Contains(string(c), "%%secret motcle%%") {
		t.Errorf("a.md altéré : %v", err)
	}
}

// Recette 5 : l'identité d'un fichier partagé ne dépend pas du numéro de
// périphérique, qui peut changer au redémarrage du NAS (sous-volume btrfs,
// device-mapper) : les partages ne doivent pas être oubliés comme orphelins.
// Les identités « périphérique:inode » des versions antérieures restent
// reconnues ; une note réellement recréée reste détectée.
func TestPartageIdentiteSansPeripherique(t *testing.T) {
	s, dir := preparer(t, map[string]string{"a.md": "a", "b.md": "b"})
	_, jeton, err := s.CreerPartage("a.md", 0)
	if err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(dir, ".notes-app", "partages.json")
	brut, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`"fichier":"([^"]*)"`)
	m := re.FindSubmatch(brut)
	if m == nil {
		t.Skip("identité de fichier non disponible sur ce système")
	}
	if bytes.Contains(m[1], []byte(":")) {
		t.Errorf("identité enregistrée avec le périphérique : %s", m[1])
	}
	// Ancien format, périphérique différent (redémarrage du NAS).
	ancien := re.ReplaceAll(brut, []byte(`"fichier":"4242:`+string(m[1][bytes.LastIndexByte(m[1], ':')+1:])+`"`))
	if err := os.WriteFile(f, ancien, 0o600); err != nil {
		t.Fatal(err)
	}
	if c, ok := s.NotePartagee(jeton); !ok || c != "a.md" {
		t.Fatalf("partage perdu après changement de périphérique : %q %v", c, ok)
	}
	if l, _ := s.ListerPartages(); len(l) != 1 || l[0].Statut != PartageActif {
		t.Fatalf("partage non listé comme actif : %+v", l)
	}
	// Une écriture de l'application (nouvel inode) le fait suivre.
	_, v, err := s.Lire("a.md")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Ecrire("a.md", []byte("a modifiée"), v); err != nil {
		t.Fatal(err)
	}
	if c, ok := s.NotePartagee(jeton); !ok || c != "a.md" {
		t.Fatalf("partage perdu après une écriture : %q %v", c, ok)
	}
	// Note recréée hors de l'application : toujours orpheline.
	complet := filepath.Join(dir, "a.md")
	if err := os.WriteFile(complet+".n", []byte("autre"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(complet+".n", complet); err != nil {
		t.Fatal(err)
	}
	if c, ok := s.NotePartagee(jeton); ok {
		t.Errorf("le lien orphelin affiche la note recréée %q", c)
	}
}

// Point 1 de la recette finale : une note remplacée par un éditeur externe
// (enregistrement par remplacement du fichier : vim, Synology Drive,
// Obsidian) ne perd pas son partage, qui passe « à confirmer » : le lien
// répond comme un lien invalide jusqu'à sa réactivation. Une création par
// l'application au même chemin fait toujours oublier les anciens partages.
func TestPartageRemplaceHorsApplication(t *testing.T) {
	s, dir := preparer(t, map[string]string{"N/a.md": "a", "N/b.md": "b"})
	id, jeton, err := s.CreerPartage("N/a.md", 0)
	if err != nil {
		t.Fatal(err)
	}
	brut, err := os.ReadFile(filepath.Join(dir, ".notes-app", "partages.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(brut), `"fichier":"`) {
		t.Skip("identité de fichier non disponible sur ce système")
	}
	// Réactiver un partage actif : refusé.
	if err := s.ReactiverPartage(id); !errors.Is(err, ErrPartageNonAConfirmer) {
		t.Errorf("réactivation d'un partage actif : %v", err)
	}
	if err := s.ReactiverPartage("inconnu"); !errors.Is(err, ErrIntrouvable) {
		t.Errorf("réactivation d'un partage inexistant : %v", err)
	}
	// Remplacement externe (copie puis renommage, comme vim ou Drive).
	complet := filepath.Join(dir, "N", "a.md")
	if err := os.WriteFile(complet+".tmp", []byte("a modifiée ailleurs"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(complet+".tmp", complet); err != nil {
		t.Fatal(err)
	}
	if c, ok := s.NotePartagee(jeton); ok {
		t.Errorf("lien encore valide après un remplacement externe : %q", c)
	}
	l, err := s.ListerPartages()
	if err != nil || len(l) != 1 || l[0].ID != id || l[0].Statut != PartageAConfirmer {
		t.Fatalf("partage non « à confirmer » : %+v %v", l, err)
	}
	// Une autre mise à jour des partages (création d'un autre partage, écriture
	// de la note par l'application) ne l'oublie pas et ne le réactive pas.
	if _, _, err := s.CreerPartage("N/b.md", 0); err != nil {
		t.Fatal(err)
	}
	_, v, err := s.Lire("N/a.md")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Ecrire("N/a.md", []byte("a modifiée ici"), v); err != nil {
		t.Fatal(err)
	}
	if c, ok := s.NotePartagee(jeton); ok {
		t.Errorf("lien réactivé sans confirmation : %q", c)
	}
	l, _ = s.ListerPartages()
	if len(l) != 2 || l[0].Statut != PartageAConfirmer || l[1].Statut != PartageActif {
		t.Fatalf("statuts : %+v", l)
	}
	// Réactivation : le lien montre la note actuelle.
	if err := s.ReactiverPartage(id); err != nil {
		t.Fatal(err)
	}
	if c, ok := s.NotePartagee(jeton); !ok || c != "N/a.md" {
		t.Fatalf("lien inactif après réactivation : %q %v", c, ok)
	}
	if l, _ := s.ListerPartages(); l[0].Statut != PartageActif {
		t.Errorf("statut après réactivation : %+v", l)
	}
	// Note supprimée hors de l'application puis recréée PAR l'application :
	// le partage est oublié, la nouvelle note n'est pas exposée.
	if err := os.Remove(complet); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Ecrire("N/a.md", []byte("nouvelle, privée"), ""); err != nil {
		t.Fatal(err)
	}
	if c, ok := s.NotePartagee(jeton); ok {
		t.Errorf("la note recréée par l'application est exposée : %q", c)
	}
	if l, _ := s.ListerPartages(); len(l) != 1 || l[0].Chemin != "N/b.md" {
		t.Errorf("ancien partage non oublié : %+v", l)
	}
	if err := s.ReactiverPartage(id); !errors.Is(err, ErrIntrouvable) {
		t.Errorf("réactivation d'un partage oublié : %v", err)
	}
}
