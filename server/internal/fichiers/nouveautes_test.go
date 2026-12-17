package fichiers

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// --- Liens entrants ---------------------------------------------------------------

func TestLiensEntrants(t *testing.T) {
	notes := map[string]string{
		"Cible.md":           "[[Cible]] auto-lien",
		"A/source.md":        "[[Cible]] et ![[Cible#titre|alias]] et [md](../Cible.md)",
		"B/autre.md":         "[texte](/Cible.md) `[[Cible]]` dans du code",
		"B/Cible.md":         "homonyme",
		"B/vers-homonyme.md": "[[Cible]]", // se résout vers B/Cible.md (même dossier)
		"C/rien.md":          "[[Inexistante]] https://exemple.fr/Cible.md",
		"D/img.png":          "png",
		"D/note.md":          "![[img.png]]",
		"E/x.md":             "![[img.png]] [[D/note]]",
		"Été/accentué.md":    "[[cible]]", // casse ignorée
		".trash/vieux.md":    "[[Cible]]",
		".notes-app/x.md":    "[[Cible]]",
	}
	s, _ := preparer(t, notes)
	cas := []struct {
		chemin  string
		attendu []FichierModifie
	}{
		{"Cible.md", []FichierModifie{{"A/source.md", 3}, {"B/autre.md", 1}, {"Été/accentué.md", 1}}},
		{"B/Cible.md", []FichierModifie{{"B/vers-homonyme.md", 1}}},
		{"D/img.png", []FichierModifie{{"D/note.md", 1}, {"E/x.md", 1}}},
		// Dossier : liens venus de l'extérieur uniquement.
		{"D", []FichierModifie{{"E/x.md", 2}}},
		{"C/rien.md", []FichierModifie{}},
	}
	for _, c := range cas {
		res, err := s.LiensEntrants(context.Background(), c.chemin)
		if err != nil {
			t.Errorf("%s : %v", c.chemin, err)
			continue
		}
		if !reflect.DeepEqual(res, c.attendu) {
			t.Errorf("%s : %v, attendu %v", c.chemin, res, c.attendu)
		}
	}
	for _, c := range []struct {
		chemin string
		err    error
	}{{"absent.md", ErrIntrouvable}, {"../x.md", ErrCheminInvalide}, {".trash/vieux.md", ErrCheminInvalide}, {"", ErrCheminInvalide}} {
		if _, err := s.LiensEntrants(context.Background(), c.chemin); !errors.Is(err, c.err) {
			t.Errorf("%q : %v, attendu %v", c.chemin, err, c.err)
		}
	}
	ctx, annuler := context.WithCancel(context.Background())
	annuler()
	if _, err := s.LiensEntrants(ctx, "Cible.md"); !errors.Is(err, context.Canceled) {
		t.Errorf("contexte annulé : %v", err)
	}
}

// --- Corbeille --------------------------------------------------------------------

func TestOrigineDeduite(t *testing.T) {
	cas := []struct {
		chemin  string
		dossier bool
		attendu string
	}{
		{".trash/A/n.md", false, "A/n.md"},
		{".trash/A/n (2).md", false, "A/n.md"},
		{".trash/A/n.tar (12).gz", false, "A/n.tar.gz"},
		{".trash/A (3)/B/n.md", false, "A/B/n.md"},
		{".trash/A (2)", true, "A"},
		{".trash/v (2).1", true, "v (2).1"}, // dossier : suffixe en fin de nom,
		{".trash/n (1).md", false, "n (1).md"},
		{".trash/n (02).md", false, "n (02).md"},
		{".trash/n ().md", false, "n ().md"},
		{".trash/(2).md", false, "(2).md"},
		{".trash/n(2).md", false, "n(2).md"},
		{".trash/Été (2)/ma note (1).md", false, "Été/ma note (1).md"},
	}
	for _, c := range cas {
		if o := origineDeduite(c.chemin, c.dossier); o != c.attendu {
			t.Errorf("%q : %q, attendu %q", c.chemin, o, c.attendu)
		}
	}
}

func TestCorbeilleListeEtRestauration(t *testing.T) {
	s, dir := preparer(t, map[string]string{
		"A/n.md":               "un",
		"A/Rapport (2).pdf":    "pdf",
		"B/x.md":               "x",
		"Été/accentué.md":      "é",
		".trash/legacy (2).md": "ancien", // mis à la corbeille avant le journal
	})
	if err := os.MkdirAll(filepath.Join(dir, "Vide"), 0o755); err != nil {
		t.Fatal(err)
	}
	mettre := func(c string) string {
		t.Helper()
		cible, err := s.MettreALaCorbeille(c)
		if err != nil {
			t.Fatalf("corbeille %s : %v", c, err)
		}
		return cible
	}
	if c := mettre("A/n.md"); c != ".trash/A/n.md" {
		t.Fatalf("cible : %s", c)
	}
	// Recréée puis remise à la corbeille : collision → suffixe.
	if _, err := s.Ecrire("A/n.md", []byte("deux"), ""); err != nil {
		t.Fatal(err)
	}
	if c := mettre("A/n.md"); c != ".trash/A/n (2).md" {
		t.Fatalf("cible collision : %s", c)
	}
	mettre("A/Rapport (2).pdf") // nom contenant déjà « (2) »
	mettre("Vide")
	mettre("Été")

	liste, err := s.ListerCorbeille()
	if err != nil {
		t.Fatal(err)
	}
	origines := map[string]string{}
	for _, e := range liste {
		origines[e.Chemin] = e.Origine + "|" + e.Type
		if e.Modifie == "" || (e.Type == "fichier") != (e.Taille > 0) {
			t.Errorf("élément incomplet : %+v", e)
		}
	}
	attendu := map[string]string{
		".trash/A/n.md":            "A/n.md|fichier",
		".trash/A/n (2).md":        "A/n.md|fichier",
		".trash/A/Rapport (2).pdf": "A/Rapport (2).pdf|fichier", // grâce au journal
		".trash/Vide":              "Vide|dossier",
		".trash/Été":               "Été|dossier",       // dossier supprimé en entier : un seul élément
		".trash/legacy (2).md":     "legacy.md|fichier", // déduit du nom
	}
	if !reflect.DeepEqual(origines, attendu) {
		t.Fatalf("liste : %v", origines)
	}
	// Date de suppression notée par l'application (sauf l'élément mis à la corbeille avant le journal).
	for _, e := range liste {
		if (e.Supprime == "") != (e.Chemin == ".trash/legacy (2).md") {
			t.Errorf("date de suppression inattendue : %+v", e)
		}
		if e.Chemin == ".trash/Été" && e.Contenu != 1 {
			t.Errorf("contenu du dossier : %+v", e)
		}
	}
	// Aucun fichier caché de l'application visible.
	for _, e := range liste {
		if strings.Contains(e.Chemin, ".notes-app") || strings.Contains(e.Chemin, ".notes-ecriture-") {
			t.Errorf("élément interne listé : %s", e.Chemin)
		}
	}

	// Restauration.
	cas := []struct {
		chemin, attendu string
		err             error
	}{
		{".trash/A/n.md", "A/n.md", nil},
		{".trash/A/n (2).md", "", ErrExisteDeja}, // A/n.md vient d'être restauré
		{".trash/A/Rapport (2).pdf", "A/Rapport (2).pdf", nil},
		{".trash/Vide", "Vide", nil},
		{".trash/Été", "Été", nil}, // dossier entier
		{".trash/legacy (2).md", "legacy.md", nil},
		{".trash/absent.md", "", ErrIntrouvable},
		{".trash", "", ErrCheminInvalide},
		{".trash/", "", ErrCheminInvalide},
		{".trash/../B/x.md", "", ErrCheminInvalide},
		{"B/x.md", "", ErrCheminInvalide},
		{"/.trash/A/n.md", "", ErrCheminInvalide},
		{".trash/.notes-app", "", ErrCheminInvalide},
		{".notes-app/corbeille.json", "", ErrCheminInvalide},
	}
	for _, c := range cas {
		o, err := s.Restaurer(c.chemin)
		if c.err != nil {
			if !errors.Is(err, c.err) {
				t.Errorf("%q : %v, attendu %v", c.chemin, err, c.err)
			}
			continue
		}
		if err != nil || o != c.attendu {
			t.Errorf("%q : %q %v, attendu %q", c.chemin, o, err, c.attendu)
		}
	}
	var er *ErreurRestauration
	if _, err := s.Restaurer(".trash/A/n (2).md"); !errors.As(err, &er) || !strings.Contains(err.Error(), "« A/n.md » existe déjà") {
		t.Errorf("message de conflit : %v", err)
	}
	if lireDisque(t, dir, "A/n.md") != "un" || lireDisque(t, dir, ".trash/A/n (2).md") != "deux" {
		t.Error("contenu altéré ou écrasé")
	}
	if lireDisque(t, dir, "Été/accentué.md") != "é" || lireDisque(t, dir, "legacy.md") != "ancien" {
		t.Error("restauration incorrecte")
	}
	if info, err := os.Stat(filepath.Join(dir, "Vide")); err != nil || !info.IsDir() {
		t.Error("dossier vide non restauré")
	}
	// Dossiers de la corbeille devenus vides retirés ; les autres gardés.
	if _, err := os.Stat(filepath.Join(dir, ".trash", "Été")); !errors.Is(err, os.ErrNotExist) {
		t.Error(".trash/Été devrait avoir disparu")
	}
	if _, err := os.Stat(filepath.Join(dir, ".trash", "A")); err != nil {
		t.Error(".trash/A (non vide) supprimé")
	}
	// Index reconstruit : les éléments restaurés sont résolus.
	if p, ok, _ := s.ResoudreLien("accentué", ""); !ok || p != "Été/accentué.md" {
		t.Errorf("index non reconstruit : %q %v", p, ok)
	}
	// Restauration avec parents manquants.
	mettre("B/x.md")
	if err := os.Remove(filepath.Join(dir, "B")); err != nil {
		t.Fatal(err)
	}
	if o, err := s.Restaurer(".trash/B/x.md"); err != nil || o != "B/x.md" || lireDisque(t, dir, "B/x.md") != "x" {
		t.Errorf("parents manquants : %q %v", o, err)
	}
	// Corbeille vide (ou absente) : liste vide.
	liste, err = s.ListerCorbeille()
	if err != nil || len(liste) != 1 || liste[0].Chemin != ".trash/A/n (2).md" {
		t.Errorf("liste finale : %+v %v", liste, err)
	}
	s2, _ := preparer(t, map[string]string{"a.md": "x"})
	if l, err := s2.ListerCorbeille(); err != nil || l == nil || len(l) != 0 {
		t.Errorf("sans corbeille : %v %v", l, err)
	}
}

func TestRestaurerRefuseLiensSymboliques(t *testing.T) {
	s, dir := preparer(t, map[string]string{".trash/a.md": "x"})
	ext := t.TempDir()
	if err := os.Symlink(ext, filepath.Join(dir, ".trash", "lien")); err != nil {
		t.Skip(err)
	}
	if _, err := s.Restaurer(".trash/lien"); !errors.Is(err, ErrNonPrisEnCharge) {
		t.Errorf("lien symbolique : %v", err)
	}
	l, _ := s.ListerCorbeille()
	if len(l) != 1 || l[0].Chemin != ".trash/a.md" {
		t.Errorf("liste : %+v", l)
	}
}

func TestCorbeillePlafond(t *testing.T) {
	notes := map[string]string{}
	for i := range maxElementsCorbeille + 50 {
		notes[".trash/d/"+strings.Repeat("x", 1+i%7)+string(rune('a'+i%26))+"-"+itoa(i)+".md"] = "x"
	}
	s, _ := preparer(t, notes)
	l, err := s.ListerCorbeille()
	if err != nil || len(l) != maxElementsCorbeille {
		t.Errorf("plafond : %d %v", len(l), err)
	}
}

// --- Préférences ------------------------------------------------------------------

func TestDecoderPreferences(t *testing.T) {
	beaucoup := make([]string, maxEntreesPreferences+1)
	for i := range beaucoup {
		beaucoup[i] = "n" + itoa(i)
	}
	tropDEntrees, _ := json.Marshal(map[string]any{"favoris": beaucoup})
	valides := []string{
		`{}`,
		`{"ordre":{},"favoris":[]}`,
		`{"ordre":{"":["b.md","A"],"A/Été":["n (1).md"]},"favoris":["A/Été/n (1).md"]}`,
		`{"ordre":null,"favoris":null}`,
		`{"ordre":{"A":null}}`,
	}
	for _, v := range valides {
		if _, err := DecoderPreferences([]byte(v)); err != nil {
			t.Errorf("%s refusé : %v", v, err)
		}
	}
	invalides := []string{
		``, `null`, `[]`, `"x"`, `{`, `{} {}`, `{"autre":1}`,
		`{"ordre":{"":["a"]},"favoris":["a"],"x":true}`,
		`{"favoris":["/etc/passwd"]}`, `{"favoris":["../x"]}`, `{"favoris":["a/../b"]}`,
		`{"favoris":[""]}`, `{"favoris":[null]}`, `{"favoris":[".trash/x"]}`, `{"favoris":[".notes-app/preferences.json"]}`,
		`{"favoris":["a\\b"]}`, `{"favoris":["a\u0000b"]}`, `{"favoris":[1]}`,
		`{"ordre":{"/A":["x"]}}`, `{"ordre":{"..":["x"]}}`, `{"ordre":{"A":["b/c"]}}`, `{"ordre":{"A":[".."]}}`,
		`{"ordre":{"A":[""]}}`, `{"ordre":[]}`,
		"{\"favoris\":[\"\xff\"]}",
		string(tropDEntrees),
	}
	for _, v := range invalides {
		if _, err := DecoderPreferences([]byte(v)); !errors.Is(err, ErrPreferencesInvalides) {
			t.Errorf("%q accepté (%v)", v, err)
		}
	}
	gros := `{"favoris":["` + strings.Repeat("a", TailleMaxPreferences) + `"]}`
	if _, err := DecoderPreferences([]byte(gros)); !errors.Is(err, ErrTropGrosPreferences) {
		t.Errorf("trop gros : %v", err)
	}
}

func TestPreferencesLectureEcriture(t *testing.T) {
	s, dir := preparer(t, map[string]string{"a.md": "x"})
	p, v, err := s.LirePreferences()
	if err != nil || v != "" || p.Ordre == nil || p.Favoris == nil || len(p.Favoris) != 0 {
		t.Fatalf("absentes : %+v %q %v", p, v, err)
	}
	if _, err := os.Stat(filepath.Join(dir, DossierApplication)); !errors.Is(err, os.ErrNotExist) {
		t.Error("la lecture a créé le dossier")
	}
	brut := `{"ordre":{"":["a.md"]},"favoris":["a.md"]}`
	v1, err := s.EcrirePreferences([]byte(brut), "")
	if err != nil {
		t.Fatal(err)
	}
	if v1 != Version([]byte(lireDisque(t, dir, ".notes-app/preferences.json"))) {
		t.Error("version ≠ empreinte du fichier")
	}
	p, v, _ = s.LirePreferences()
	if v != v1 || !reflect.DeepEqual(p.Favoris, []string{"a.md"}) {
		t.Errorf("relecture : %+v %q", p, v)
	}
	// Création alors que le fichier existe : conflit.
	var conflit *ErreurConflitPreferences
	if _, err := s.EcrirePreferences([]byte(`{}`), ""); !errors.As(err, &conflit) || conflit.Version != v1 ||
		!reflect.DeepEqual(conflit.Preferences.Favoris, []string{"a.md"}) {
		t.Errorf("conflit création : %v", err)
	}
	// Version périmée : conflit, fichier intact.
	if _, err := s.EcrirePreferences([]byte(`{}`), "perimee"); !errors.As(err, &conflit) {
		t.Errorf("conflit : %v", err)
	}
	// Contenu identique : pas de réécriture.
	info1, _ := os.Stat(filepath.Join(dir, ".notes-app", "preferences.json"))
	if v2, err := s.EcrirePreferences([]byte(brut), v1); err != nil || v2 != v1 {
		t.Errorf("identique : %q %v", v2, err)
	}
	info2, _ := os.Stat(filepath.Join(dir, ".notes-app", "preferences.json"))
	if !os.SameFile(info1, info2) {
		t.Error("fichier réécrit sans changement")
	}
	// Mise à jour.
	v3, err := s.EcrirePreferences([]byte(`{"favoris":[]}`), v1)
	if err != nil || v3 == v1 {
		t.Fatalf("mise à jour : %q %v", v3, err)
	}
	// Invalide : rien d'écrit.
	if _, err := s.EcrirePreferences([]byte(`{"favoris":["../x"]}`), v3); !errors.Is(err, ErrPreferencesInvalides) {
		t.Errorf("invalide : %v", err)
	}
	// Fichier corrompu à la main : lu vide, remplaçable avec sa version.
	corrompu := []byte("pas du json")
	_ = os.WriteFile(filepath.Join(dir, ".notes-app", "preferences.json"), corrompu, 0o644)
	p, v, err = s.LirePreferences()
	if err != nil || v != Version(corrompu) || len(p.Favoris) != 0 {
		t.Errorf("corrompu : %+v %q %v", p, v, err)
	}
	if _, err := s.EcrirePreferences([]byte(`{}`), v); err != nil {
		t.Errorf("remplacement du corrompu : %v", err)
	}
	// Invisible partout.
	if _, err := s.Ecrire("b.md", []byte("[[preferences.json]]"), ""); err != nil {
		t.Fatal(err)
	}
	racine, _ := s.Arbre()
	for _, n := range racine.Enfants {
		if strings.HasPrefix(n.Nom, ".") {
			t.Errorf("élément caché dans l'arbre : %s", n.Nom)
		}
	}
	if l, _ := s.Fichiers(); !reflect.DeepEqual(l, []string{"a.md", "b.md"}) {
		t.Errorf("liste : %v", l)
	}
	if _, ok, _ := s.ResoudreLien("preferences.json", ""); ok {
		t.Error("résolu vers .notes-app")
	}
	if _, ok, _ := s.ResoudreLien(".notes-app/preferences.json", ""); ok {
		t.Error("résolu vers .notes-app (chemin)")
	}
	if r, _ := s.Rechercher(context.Background(), "favoris"); len(r) != 0 {
		t.Errorf("recherche : %+v", r)
	}
	if r, _ := s.Rechercher(context.Background(), "preferences"); len(r) != 1 || r[0].Chemin != "b.md" {
		t.Errorf("recherche par nom : %+v", r)
	}
	// Ni déplaçable, ni renommable, ni à la corbeille, ni modifiable.
	for _, c := range []string{".notes-app", ".notes-app/preferences.json"} {
		if _, err := s.Deplacer(context.Background(), c, "x", false, false); !errors.Is(err, ErrCheminInvalide) {
			t.Errorf("déplacer %s : %v", c, err)
		}
		if _, err := s.Deplacer(context.Background(), "a.md", c, false, false); !errors.Is(err, ErrCheminInvalide) {
			t.Errorf("déplacer vers %s : %v", c, err)
		}
		if _, err := s.MettreALaCorbeille(c); !errors.Is(err, ErrCheminInvalide) {
			t.Errorf("corbeille %s : %v", c, err)
		}
		if _, err := s.Ecrire(c, []byte("x"), ""); !errors.Is(err, ErrCheminInvalide) {
			t.Errorf("écrire %s : %v", c, err)
		}
		if _, _, err := s.Lire(c); !errors.Is(err, ErrCheminInvalide) {
			t.Errorf("lire %s : %v", c, err)
		}
	}
}

func TestPreferencesLienSymbolique(t *testing.T) {
	s, dir := preparer(t, map[string]string{"a.md": "x"})
	ext := t.TempDir()
	if err := os.Symlink(ext, filepath.Join(dir, ".notes-app")); err != nil {
		t.Skip(err)
	}
	if _, err := s.EcrirePreferences([]byte(`{}`), ""); !errors.Is(err, ErrNonPrisEnCharge) {
		t.Errorf("écriture via lien : %v", err)
	}
	if e, _ := os.ReadDir(ext); len(e) != 0 {
		t.Error("écrit hors du dossier des notes")
	}
}

func TestSuivreDeplacement(t *testing.T) {
	base := func() Preferences {
		return Preferences{
			Ordre: map[string][]string{
				"":       {"A", "b.md", "C"},
				"A":      {"n.md", "Sous", "m.md"},
				"A/Sous": {"z.md"},
				"C":      {"c.md"},
			},
			Favoris: []string{"A/n.md", "A/Sous/z.md", "b.md", "C/c.md"},
		}
	}
	cas := []struct {
		nom      string
		de, vers string
		ordre    map[string][]string
		favoris  []string
		change   bool
	}{
		{"renommage fichier même dossier", "A/n.md", "A/N2.md",
			map[string][]string{"": {"A", "b.md", "C"}, "A": {"N2.md", "Sous", "m.md"}, "A/Sous": {"z.md"}, "C": {"c.md"}},
			[]string{"A/N2.md", "A/Sous/z.md", "b.md", "C/c.md"}, true},
		{"déplacement fichier autre dossier", "A/n.md", "C/n.md",
			map[string][]string{"": {"A", "b.md", "C"}, "A": {"Sous", "m.md"}, "A/Sous": {"z.md"}, "C": {"c.md"}},
			[]string{"C/n.md", "A/Sous/z.md", "b.md", "C/c.md"}, true},
		{"renommage dossier", "A", "Été",
			map[string][]string{"": {"Été", "b.md", "C"}, "Été": {"n.md", "Sous", "m.md"}, "Été/Sous": {"z.md"}, "C": {"c.md"}},
			[]string{"Été/n.md", "Été/Sous/z.md", "b.md", "C/c.md"}, true},
		{"déplacement sous-dossier", "A/Sous", "C/Sous",
			map[string][]string{"": {"A", "b.md", "C"}, "A": {"n.md", "m.md"}, "C/Sous": {"z.md"}, "C": {"c.md"}},
			[]string{"A/n.md", "C/Sous/z.md", "b.md", "C/c.md"}, true},
		{"corbeille dossier", "A", "",
			map[string][]string{"": {"b.md", "C"}, "C": {"c.md"}},
			[]string{"b.md", "C/c.md"}, true},
		{"corbeille fichier racine", "b.md", "",
			map[string][]string{"": {"A", "C"}, "A": {"n.md", "Sous", "m.md"}, "A/Sous": {"z.md"}, "C": {"c.md"}},
			[]string{"A/n.md", "A/Sous/z.md", "C/c.md"}, true},
		{"préfixe non dossier (A/n.md2)", "A/n", "A/x",
			base().Ordre, base().Favoris, false},
		{"élément inconnu", "Z.md", "Y.md", base().Ordre, base().Favoris, false},
	}
	for _, c := range cas {
		p := base()
		if ch := p.suivreDeplacement(c.de, c.vers); ch != c.change {
			t.Errorf("%s : changement %v", c.nom, ch)
		}
		if !reflect.DeepEqual(p.Ordre, c.ordre) || !reflect.DeepEqual(p.Favoris, c.favoris) {
			t.Errorf("%s :\n ordre %v\n favoris %v", c.nom, p.Ordre, p.Favoris)
		}
	}
}

func TestPreferencesSuiventDeplacementEtCorbeille(t *testing.T) {
	s, dir := preparer(t, map[string]string{"A/n.md": "[[m]]", "A/m.md": "m", "b.md": "b"})
	if _, err := s.EcrirePreferences([]byte(`{"ordre":{"":["b.md","A"],"A":["n.md","m.md"]},"favoris":["A/n.md","b.md"]}`), ""); err != nil {
		t.Fatal(err)
	}
	avant := lireDisque(t, dir, "A/n.md")
	if _, err := s.Deplacer(context.Background(), "A", "Z", true, false); err != nil {
		t.Fatal(err)
	}
	p, _, _ := s.LirePreferences()
	if !reflect.DeepEqual(p.Favoris, []string{"Z/n.md", "b.md"}) || !reflect.DeepEqual(p.Ordre[""], []string{"b.md", "Z"}) ||
		!reflect.DeepEqual(p.Ordre["Z"], []string{"n.md", "m.md"}) {
		t.Errorf("après déplacement : %+v", p)
	}
	if lireDisque(t, dir, "Z/n.md") != avant {
		t.Error("note non concernée réécrite")
	}
	if _, err := s.MettreALaCorbeille("Z/n.md"); err != nil {
		t.Fatal(err)
	}
	p, _, _ = s.LirePreferences()
	if !reflect.DeepEqual(p.Favoris, []string{"b.md"}) || !reflect.DeepEqual(p.Ordre["Z"], []string{"m.md"}) {
		t.Errorf("après corbeille : %+v", p)
	}
	// Restauration : préférences inchangées.
	_, v, _ := s.LirePreferences()
	if _, err := s.Restaurer(".trash/Z/n.md"); err != nil {
		t.Fatal(err)
	}
	if _, v2, _ := s.LirePreferences(); v2 != v {
		t.Error("préférences modifiées par la restauration")
	}
	// Préférences illisibles : le déplacement réussit quand même.
	_ = os.WriteFile(filepath.Join(dir, ".notes-app", "preferences.json"), []byte("{corrompu"), 0o644)
	if _, err := s.Deplacer(context.Background(), "b.md", "c.md", false, false); err != nil {
		t.Errorf("déplacement avec préférences corrompues : %v", err)
	}
	if lireDisque(t, dir, ".notes-app/preferences.json") != "{corrompu" {
		t.Error("préférences corrompues réécrites")
	}
	// Préférences inaccessibles (dossier remplacé par un fichier) : idem.
	_ = os.RemoveAll(filepath.Join(dir, ".notes-app"))
	_ = os.WriteFile(filepath.Join(dir, ".notes-app"), []byte("x"), 0o644)
	if _, err := s.MettreALaCorbeille("c.md"); err != nil {
		t.Errorf("corbeille avec .notes-app inutilisable : %v", err)
	}
	// Sans fichier de préférences, rien n'est créé.
	s2, dir2 := preparer(t, map[string]string{"a.md": "a"})
	if _, err := s2.Deplacer(context.Background(), "a.md", "b.md", false, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir2, ".notes-app", "preferences.json")); !errors.Is(err, os.ErrNotExist) {
		t.Error("préférences créées par un déplacement")
	}
}

func TestLiensEntrantsOccupe(t *testing.T) {
	s, _ := preparer(t, map[string]string{"a.md": "[[b]]", "b.md": "b"})
	ancien := attenteAnalyse
	attenteAnalyse = 50 * time.Millisecond
	t.Cleanup(func() { attenteAnalyse = ancien })
	s.analyse <- struct{}{} // une analyse « en cours »
	_, err := s.LiensEntrants(context.Background(), "b.md")
	if !errors.Is(err, ErrOccupe) || !strings.Contains(err.Error(), "réessayez") {
		t.Errorf("occupé : %v", err)
	}
	<-s.analyse
	if res, err := s.LiensEntrants(context.Background(), "b.md"); err != nil || len(res) != 1 {
		t.Errorf("après libération : %v %v", res, err)
	}
}

func TestJournalCorbeillePiege(t *testing.T) {
	exterieur := t.TempDir()
	journal := map[string]any{"elements": map[string]string{
		".trash/x.md":       "../x.md",
		".trash/y.md":       ".notes-app/preferences.json",
		".trash/z (2).md":   ".trash/z.md",
		".trash/abs.md":     exterieur + "/abs.md",
		".trash/cache.md":   "A/.cache/cache.md",
		".trash/inverse.md": `..\inverse.md`,
		"../../hors.md":     "hors.md",
		".trash/../a.md":    "pirate.md",
		".trash/ok.md":      "Dossier/ok.md",
	}}
	brut, _ := json.Marshal(journal)
	notes := map[string]string{".notes-app/corbeille.json": string(brut)}
	for _, n := range []string{"x.md", "y.md", "z (2).md", "abs.md", "cache.md", "inverse.md", "ok.md"} {
		notes[".trash/"+n] = n
	}
	s, dir := preparer(t, notes)
	liste, err := s.ListerCorbeille()
	if err != nil {
		t.Fatal(err)
	}
	origines := map[string]string{}
	for _, e := range liste {
		origines[e.Chemin] = e.Origine
	}
	attendu := map[string]string{
		".trash/x.md": "x.md", ".trash/y.md": "y.md", ".trash/z (2).md": "z.md", ".trash/abs.md": "abs.md",
		".trash/cache.md": "cache.md", ".trash/inverse.md": "inverse.md", ".trash/ok.md": "Dossier/ok.md",
	}
	if !reflect.DeepEqual(origines, attendu) {
		t.Errorf("origines : %v", origines)
	}
	for c, o := range attendu {
		if r, err := s.Restaurer(c); err != nil || r != o {
			t.Errorf("restaurer %s : %q %v", c, r, err)
		}
	}
	if e, _ := os.ReadDir(exterieur); len(e) != 0 {
		t.Error("écrit hors du dossier des notes")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "x.md")); err == nil {
		t.Error("écrit dans le dossier parent")
	}
	if _, err := os.Stat(filepath.Join(dir, ".notes-app", "preferences.json")); err == nil {
		t.Error("écrit dans .notes-app")
	}
	if _, err := os.Stat(filepath.Join(dir, "A")); err == nil {
		t.Error("dossier caché créé")
	}
	for _, n := range []string{"x.md", "y.md", "z.md", "abs.md", "cache.md", "inverse.md", "Dossier/ok.md"} {
		if lireDisque(t, dir, n) == "" {
			t.Errorf("%s non restauré", n)
		}
	}
}

func TestJournalCorbeilleTropGrosRepare(t *testing.T) {
	gros := `{"elements":{".trash/x":"` + strings.Repeat("a", tailleMaxJournal) + `"}}`
	for _, c := range []struct{ nom, contenu string }{{"trop gros", gros}, {"corrompu", "{pas du json"}} {
		t.Run(c.nom, func(t *testing.T) {
			s, dir := preparer(t, map[string]string{".notes-app/corbeille.json": c.contenu, "A/R (2).md": "r", "b.md": "b"})
			cible, err := s.MettreALaCorbeille("A/R (2).md")
			if err != nil {
				t.Fatal(err)
			}
			j := lireDisque(t, dir, ".notes-app/corbeille.json")
			if len(j) > 1000 || !strings.Contains(j, "A/R (2).md") {
				t.Fatalf("journal non réparé (%d octets)", len(j))
			}
			// Le journal fonctionne de nouveau : le suffixe d'origine est conservé.
			l, _ := s.ListerCorbeille()
			if len(l) != 1 || l[0].Chemin != cible || l[0].Origine != "A/R (2).md" {
				t.Errorf("liste : %+v", l)
			}
		})
	}
}

func TestSuivrePreferencesNEcritRienDInvalide(t *testing.T) {
	s, dir := preparer(t, map[string]string{"a.md": "a"})
	// Préférences presque pleines : un renommage en nom très long les ferait
	// dépasser 256 Kio.
	favoris := make([]string, 0, 1200)
	for i := range 1200 {
		favoris = append(favoris, "a.md/"+strings.Repeat("x", 200)+itoa(i))
	}
	brut, _ := json.Marshal(map[string]any{"favoris": favoris})
	if _, err := s.EcrirePreferences(brut, ""); err != nil {
		t.Fatal(err)
	}
	avant := lireDisque(t, dir, ".notes-app/preferences.json")
	long := strings.Repeat("é", 120) // 240 octets
	if _, err := s.Deplacer(context.Background(), "a.md", long+".md", false, false); err != nil {
		t.Fatalf("le déplacement doit réussir : %v", err)
	}
	if lireDisque(t, dir, ".notes-app/preferences.json") != avant {
		t.Error("préférences trop volumineuses écrites")
	}
}

func TestCorbeilleDossierEntierEtDateDeSuppression(t *testing.T) {
	s, dir := preparer(t, map[string]string{
		"Projet/a.md":      "a",
		"Projet/sous/b.md": "b",
		"Seul.md":          "s",
	})
	h := avecHorloge(s)
	// Fichiers modifiés bien avant la suppression : la date affichée doit être celle de la suppression.
	ancien := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, p := range []string{"Projet/a.md", "Projet/sous/b.md", "Seul.md"} {
		if err := os.Chtimes(filepath.Join(dir, filepath.FromSlash(p)), ancien, ancien); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.MettreALaCorbeille("Projet"); err != nil {
		t.Fatal(err)
	}
	h.avancer(time.Hour)
	if _, err := s.MettreALaCorbeille("Seul.md"); err != nil {
		t.Fatal(err)
	}
	liste, err := s.ListerCorbeille()
	if err != nil {
		t.Fatal(err)
	}
	if len(liste) != 2 {
		t.Fatalf("attendu 2 éléments (dossier entier + note), obtenu %+v", liste)
	}
	parChemin := map[string]ElementCorbeille{}
	for _, e := range liste {
		parChemin[e.Chemin] = e
	}
	d := parChemin[".trash/Projet"]
	if d.Type != typeDossier || d.Origine != "Projet" || d.Contenu != 2 {
		t.Fatalf("dossier : %+v", d)
	}
	n := parChemin[".trash/Seul.md"]
	if n.Supprime == "" || d.Supprime == "" || n.Supprime <= d.Supprime {
		t.Fatalf("dates de suppression : dossier %q, note %q", d.Supprime, n.Supprime)
	}
	if n.Modifie != ancien.Format(time.RFC3339) {
		t.Fatalf("date de modification conservée : %q", n.Modifie)
	}
	// Journal rétrocompatible : un ancien journal sans dates reste lu.
	brut, err := os.ReadFile(filepath.Join(dir, ".notes-app", "corbeille.json"))
	if err != nil || !strings.Contains(string(brut), `"dates"`) {
		t.Fatalf("journal : %s (%v)", brut, err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".notes-app", "corbeille.json"),
		[]byte(`{"elements":{".trash/Projet":"Projet",".trash/Seul.md":"Seul.md"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	liste, err = s.ListerCorbeille()
	if err != nil || len(liste) != 2 {
		t.Fatalf("ancien journal : %+v (%v)", liste, err)
	}
	for _, e := range liste {
		if e.Supprime != "" {
			t.Errorf("date inventée : %+v", e)
		}
	}
	// Restauration du dossier en entier.
	o, err := s.Restaurer(".trash/Projet")
	if err != nil || o != "Projet" {
		t.Fatalf("restauration : %q, %v", o, err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "Projet", "sous", "b.md")); err != nil || string(b) != "b" {
		t.Fatalf("contenu restauré : %q, %v", b, err)
	}
}
