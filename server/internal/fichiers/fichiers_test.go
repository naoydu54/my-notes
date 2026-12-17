package fichiers

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// preparer crée un dossier des notes temporaire avec les fichiers donnés.
func preparer(t *testing.T, fichiers map[string]string) (*Service, string) {
	t.Helper()
	dir := t.TempDir()
	for p, c := range fichiers {
		complet := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(complet), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(complet, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	racine, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { racine.Close() })
	s, err := Nouveau(racine, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s, dir
}

func lireDisque(t *testing.T, dir, p string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestValiderChemin(t *testing.T) {
	valides := []string{"a.md", "Dossier/Note.md", "Été/ma note (1).md", "a/b/c/d.png", "MAJ.MD", "x..y.md", "C:"}
	for _, c := range valides {
		if err := ValiderChemin(c); err != nil {
			t.Errorf("%q refusé : %v", c, err)
		}
	}
	invalides := []string{"", "/etc/passwd", "../x.md", "a/../../x", "a/./b", "./a", "a//b", "a/",
		`a\b.md`, `..\..\x`, "a\x00b", ".trash/x.md", "a/.obsidian/app.json", ".cache", "a\nb",
		"\xff\xfe.md", strings.Repeat("x", 256), strings.Repeat("a/", 3000) + "b"}
	for _, c := range invalides {
		if err := ValiderChemin(c); !errors.Is(err, ErrCheminInvalide) {
			t.Errorf("%q accepté (%v)", c, err)
		}
		if err := ValiderChemin(c); err != nil && c != "" && strings.Contains(err.Error(), c) {
			t.Errorf("le message d'erreur recopie le chemin : %v", err)
		}
	}
}

func TestCheminsPieges(t *testing.T) {
	s, _ := preparer(t, map[string]string{"a.md": "x", ".trash/b.md": "y", ".obsidian/app.json": "{}"})
	for _, c := range []string{"../a.md", "/etc/passwd", "..", `..\a.md`, "a.md\x00", ".trash/b.md", ".obsidian/app.json"} {
		if _, _, err := s.Lire(c); !errors.Is(err, ErrCheminInvalide) {
			t.Errorf("lecture %q : %v", c, err)
		}
		if _, err := s.Ecrire(c, []byte("z"), ""); !errors.Is(err, ErrCheminInvalide) {
			t.Errorf("écriture %q : %v", c, err)
		}
		if err := s.CreerDossier(c); !errors.Is(err, ErrCheminInvalide) {
			t.Errorf("dossier %q : %v", c, err)
		}
		if _, err := s.Deplacer(context.Background(), "a.md", c, false, false); !errors.Is(err, ErrCheminInvalide) {
			t.Errorf("déplacement vers %q : %v", c, err)
		}
		if _, err := s.MettreALaCorbeille(c); !errors.Is(err, ErrCheminInvalide) {
			t.Errorf("corbeille %q : %v", c, err)
		}
	}
}

func TestLiensSymboliques(t *testing.T) {
	exterieur := t.TempDir()
	if err := os.WriteFile(filepath.Join(exterieur, "secret.md"), []byte("SECRET"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, dir := preparer(t, map[string]string{"vrai.md": "contenu", "dossier/x.md": "x"})
	liens := map[string]string{
		"dehors.md":      filepath.Join(exterieur, "secret.md"),
		"dehors-dossier": exterieur,
		"absent.md":      filepath.Join(exterieur, "inexistant.md"),
		"dedans.md":      filepath.Join(dir, "vrai.md"),
		"dedans-dossier": "dossier",
	}
	for nom, cible := range liens {
		if err := os.Symlink(cible, filepath.Join(dir, nom)); err != nil {
			t.Skipf("liens symboliques indisponibles : %v", err)
		}
	}
	for _, c := range []string{"dehors.md", "dehors-dossier/secret.md", "absent.md", "dedans.md", "dedans-dossier/x.md",
		"dehors-dossier/inexistant.md"} {
		contenu, _, err := s.Lire(c)
		if !errors.Is(err, ErrNonPrisEnCharge) {
			t.Errorf("lecture via %q : %v (%q)", c, err, contenu)
		}
		if f, _, err := s.OuvrirBrut(c); err == nil {
			f.Close()
			t.Errorf("ouverture brute via %q acceptée", c)
		}
		if _, err := s.Ecrire(c, []byte("PIRATE"), ""); !errors.Is(err, ErrNonPrisEnCharge) {
			t.Errorf("écriture via %q : %v", c, err)
		}
		if _, err := s.MettreALaCorbeille(c); !errors.Is(err, ErrNonPrisEnCharge) {
			t.Errorf("corbeille via %q : %v", c, err)
		}
		if _, err := s.Deplacer(context.Background(), c, "ailleurs.md", false, false); !errors.Is(err, ErrNonPrisEnCharge) {
			t.Errorf("déplacement de %q : %v", c, err)
		}
	}
	// Même message quelle que soit la cible : rien n'est révélé sur l'extérieur.
	_, _, e1 := s.Lire("dehors.md")
	_, _, e2 := s.Lire("absent.md")
	if e1.Error() != e2.Error() {
		t.Error("les messages diffèrent selon l'existence de la cible extérieure")
	}
	if b, _ := os.ReadFile(filepath.Join(exterieur, "secret.md")); string(b) != "SECRET" {
		t.Error("fichier extérieur modifié")
	}
	if _, err := os.Stat(filepath.Join(exterieur, "inexistant.md")); err == nil {
		t.Error("fichier créé à l'extérieur")
	}
	// Jamais listés.
	arbre, err := s.Arbre()
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range arbre.Enfants {
		if strings.HasPrefix(n.Nom, "de") && n.Nom != "dossier" {
			t.Errorf("lien symbolique listé : %s", n.Nom)
		}
	}
	if len(arbre.Enfants) != 2 {
		t.Errorf("arbre : %d éléments", len(arbre.Enfants))
	}
	// Résolution : les liens symboliques ne sont pas des cibles.
	if _, ok, _ := s.ResoudreLien("dehors", ""); ok {
		t.Error("lien symbolique résolu")
	}
}

func TestLireNeModifieRien(t *testing.T) {
	contenu := "\xef\xbb\xbf---\r\ntitre: x\r\n---\r\n# Été\r\n\r\n- [ ] a  \r\n\ttab\r\n"
	s, dir := preparer(t, map[string]string{"Été/ma note (1).md": contenu})
	complet := filepath.Join(dir, "Été", "ma note (1).md")
	ancienne := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(complet, ancienne, ancienne); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		b, v, err := s.Lire("Été/ma note (1).md")
		if err != nil {
			t.Fatal(err)
		}
		if string(b) != contenu || v != Version([]byte(contenu)) {
			t.Fatalf("contenu lu différent : %q", b)
		}
	}
	if _, err := s.Rechercher(context.Background(), "été"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Arbre(); err != nil {
		t.Fatal(err)
	}
	// Ré-enregistrer le même contenu ne réécrit pas le fichier.
	if _, err := s.Ecrire("Été/ma note (1).md", []byte(contenu), Version([]byte(contenu))); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(complet)
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(ancienne) {
		t.Errorf("date de modification changée : %v", info.ModTime())
	}
	if lireDisque(t, dir, "Été/ma note (1).md") != contenu {
		t.Error("octets modifiés")
	}
}

func TestEcritureExacteEtAtomique(t *testing.T) {
	s, dir := preparer(t, map[string]string{"n.md": "ancien\r\n"})
	if err := os.Chmod(filepath.Join(dir, "n.md"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, v, _ := s.Lire("n.md")
	nouveau := "\xef\xbb\xbfligne 1\r\nligne 2\r\n\r\nfin sans saut\r"
	v2, err := s.Ecrire("n.md", []byte(nouveau), v)
	if err != nil {
		t.Fatal(err)
	}
	if lireDisque(t, dir, "n.md") != nouveau || v2 != Version([]byte(nouveau)) {
		t.Error("contenu écrit altéré")
	}
	info, _ := os.Stat(filepath.Join(dir, "n.md"))
	if info.Mode().Perm() != 0o600 {
		t.Errorf("droits non conservés : %v", info.Mode().Perm())
	}
	// Création avec dossiers parents, noms accentués.
	if _, err := s.Ecrire("Nouveau dossier/Sous été/Ma note (2).md", []byte("x\n"), ""); err != nil {
		t.Fatal(err)
	}
	info, _ = os.Stat(filepath.Join(dir, "Nouveau dossier", "Sous été", "Ma note (2).md"))
	if info == nil || info.Mode().Perm() != 0o644 {
		t.Errorf("nouveau fichier : %v", info)
	}
	dinfo, _ := os.Stat(filepath.Join(dir, "Nouveau dossier"))
	if dinfo.Mode().Perm() != 0o755 {
		t.Errorf("nouveau dossier : %v", dinfo.Mode().Perm())
	}
	// Aucun fichier temporaire ne subsiste.
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if strings.HasPrefix(d.Name(), prefixeTemporaire) {
			t.Errorf("temporaire restant : %s", p)
		}
		return nil
	})
	// L'index est à jour.
	if p, ok, _ := s.ResoudreLien("Ma note (2)", ""); !ok || p != "Nouveau dossier/Sous été/Ma note (2).md" {
		t.Errorf("index non mis à jour : %q", p)
	}
}

func TestEchecEcritureSupprimeTemporaire(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignore les droits")
	}
	s, dir := preparer(t, map[string]string{"d/n.md": "x"})
	// Le renommage échoue : la cible est un dossier non vide.
	if err := os.MkdirAll(filepath.Join(dir, "d", "cible.md", "sous"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := s.ecrireAtomique("d/cible.md", []byte("x"), nil); err == nil {
		t.Fatal("échec attendu")
	}
	entrees, _ := os.ReadDir(filepath.Join(dir, "d"))
	for _, e := range entrees {
		if strings.HasPrefix(e.Name(), ".") {
			t.Errorf("temporaire non supprimé : %s", e.Name())
		}
	}
}

func TestTemporairesAbandonnesSupprimes(t *testing.T) {
	_, dir := preparer(t, map[string]string{"a/" + prefixeTemporaire + "abc.tmp": "x", "a/.autre": "garder"})
	if _, err := os.Stat(filepath.Join(dir, "a", prefixeTemporaire+"abc.tmp")); err == nil {
		t.Error("temporaire abandonné non supprimé")
	}
	if _, err := os.Stat(filepath.Join(dir, "a", ".autre")); err != nil {
		t.Error("fichier caché de l'utilisateur supprimé")
	}
}

func TestConflitEtCreation(t *testing.T) {
	s, dir := preparer(t, map[string]string{"n.md": "v1"})
	_, v1, _ := s.Lire("n.md")
	// Modification extérieure.
	if err := os.WriteFile(filepath.Join(dir, "n.md"), []byte("v1 modifiée ailleurs"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := s.Ecrire("n.md", []byte("ma version"), v1)
	var c *ErreurConflit
	if !errors.As(err, &c) || c.VersionActuelle != Version([]byte("v1 modifiée ailleurs")) {
		t.Fatalf("conflit attendu : %v", err)
	}
	if lireDisque(t, dir, "n.md") != "v1 modifiée ailleurs" {
		t.Error("fichier écrasé malgré le conflit")
	}
	if _, err := s.Ecrire("n.md", []byte("x"), ""); !errors.Is(err, ErrExisteDeja) {
		t.Errorf("création sur existant : %v", err)
	}
	if _, err := s.Ecrire("disparu.md", []byte("x"), v1); !errors.Is(err, ErrIntrouvable) {
		t.Errorf("fichier disparu : %v", err)
	}
	if _, err := s.Ecrire("n.md/x.md", []byte("x"), ""); !errors.Is(err, ErrCheminInvalide) {
		t.Errorf("parent fichier : %v", err)
	}
	if _, err := s.Ecrire("gros.md", bytes.Repeat([]byte("a"), TailleMaxNote+1), ""); !errors.Is(err, ErrTropGros) {
		t.Errorf("trop gros : %v", err)
	}
}

// Des écritures concurrentes avec la même version attendue : une seule gagne.
func TestEcrituresConcurrentes(t *testing.T) {
	s, _ := preparer(t, map[string]string{"n.md": "v1"})
	_, v1, _ := s.Lire("n.md")
	var wg sync.WaitGroup
	var mu sync.Mutex
	reussites := 0
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.Ecrire("n.md", []byte{byte('a' + i)}, v1); err == nil {
				mu.Lock()
				reussites++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if reussites != 1 {
		t.Errorf("%d écritures acceptées, 1 attendue", reussites)
	}
}

func TestLectureLimites(t *testing.T) {
	s, dir := preparer(t, map[string]string{"d/n.md": "x"})
	if _, _, err := s.Lire("absent.md"); !errors.Is(err, ErrIntrouvable) {
		t.Errorf("absent : %v", err)
	}
	if _, _, err := s.Lire("d"); !errors.Is(err, ErrEstUnDossier) {
		t.Errorf("dossier : %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "gros.md"), bytes.Repeat([]byte("a"), TailleMaxNote+1), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Lire("gros.md"); !errors.Is(err, ErrTropGros) {
		t.Errorf("gros : %v", err)
	}
	f, _, err := s.OuvrirBrut("gros.md")
	if err != nil {
		t.Errorf("brut sans limite : %v", err)
	} else {
		f.Close()
	}
}

func TestCreerDossier(t *testing.T) {
	s, dir := preparer(t, map[string]string{"a.md": "x"})
	if err := s.CreerDossier("Nouveau/Sous dossier é"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(dir, "Nouveau", "Sous dossier é")); err != nil || !info.IsDir() {
		t.Error("dossier absent")
	}
	if err := s.CreerDossier("Nouveau"); !errors.Is(err, ErrExisteDeja) {
		t.Errorf("existant : %v", err)
	}
	if err := s.CreerDossier("a.md"); !errors.Is(err, ErrExisteDeja) {
		t.Errorf("fichier existant : %v", err)
	}
}

func TestArbre(t *testing.T) {
	s, _ := preparer(t, map[string]string{
		"zèbre.md": "", "École.md": "", "abc.md": "", "Été/b.md": "", "dossier/a.md": "",
		".trash/x.md": "", ".obsidian/a.json": "", "vide/.cache": "",
	})
	a, err := s.Arbre()
	if err != nil {
		t.Fatal(err)
	}
	var noms []string
	for _, n := range a.Enfants {
		noms = append(noms, n.Nom+":"+n.Type)
	}
	attendu := "dossier:dossier,Été:dossier,vide:dossier,abc.md:fichier,École.md:fichier,zèbre.md:fichier"
	if strings.Join(noms, ",") != attendu {
		t.Errorf("ordre : %v", noms)
	}
	if a.Nom != "" || a.Chemin != "" || a.Type != "dossier" {
		t.Errorf("racine : %+v", a)
	}
	if a.Enfants[1].Enfants[0].Chemin != "Été/b.md" {
		t.Errorf("chemin enfant : %+v", a.Enfants[1].Enfants[0])
	}
	if a.Enfants[2].Enfants == nil {
		t.Error("un dossier vide doit avoir une liste d'enfants vide")
	}
}

func TestCorbeille(t *testing.T) {
	s, dir := preparer(t, map[string]string{"d/n.md": "1", "d/sous/x.md": "x", "e": "sans ext"})
	p, err := s.MettreALaCorbeille("d/n.md")
	if err != nil || p != ".trash/d/n.md" {
		t.Fatalf("%q %v", p, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "d", "n.md"), []byte("2"), 0o644); err != nil {
		t.Fatal(err)
	}
	if p, err = s.MettreALaCorbeille("d/n.md"); err != nil || p != ".trash/d/n (2).md" {
		t.Fatalf("%q %v", p, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "d", "n.md"), []byte("3"), 0o644); err != nil {
		t.Fatal(err)
	}
	if p, _ = s.MettreALaCorbeille("d/n.md"); p != ".trash/d/n (3).md" {
		t.Fatalf("%q", p)
	}
	if lireDisque(t, dir, ".trash/d/n.md") != "1" || lireDisque(t, dir, ".trash/d/n (2).md") != "2" {
		t.Error("contenu en corbeille incorrect")
	}
	if p, err = s.MettreALaCorbeille("d/sous"); err != nil || p != ".trash/d/sous" {
		t.Fatalf("dossier : %q %v", p, err)
	}
	if lireDisque(t, dir, ".trash/d/sous/x.md") != "x" {
		t.Error("dossier en corbeille")
	}
	if p, _ = s.MettreALaCorbeille("e"); p != ".trash/e" {
		t.Errorf("%q", p)
	}
	if _, err := s.MettreALaCorbeille("absent.md"); !errors.Is(err, ErrIntrouvable) {
		t.Errorf("absent : %v", err)
	}
	a, _ := s.Arbre()
	if len(a.Enfants) != 1 || len(a.Enfants[0].Enfants) != 0 {
		t.Errorf("arbre après corbeille : %+v", a.Enfants)
	}
}

func TestDeplacerAvecLiens(t *testing.T) {
	codeNonTouche := "```\n[[Cible]]\n```\n`[[Cible]]`\n"
	s, dir := preparer(t, map[string]string{
		"Cible.md":        "# Cible\n",
		"Source.md":       "a [[Cible]] b [[Cible|alias]] c [[Cible#Titre]] d [[Cible#^bloc]] e ![[Cible]] f [t](Cible.md#x)\r\n" + codeNonTouche,
		"Autre.md":        "rien ici [[Absent]]",
		"d/Proche.md":     "[[../Cible]] et [[Cible]]",
		"img/p.png":       "PNG",
		"Images.md":       "![[p.png]]",
		"non-utf8.md":     "\xff[[Cible]]",
		"Dossier/Plan.md": "x",
	})
	avant := lireDisque(t, dir, "Autre.md")

	res, err := s.Deplacer(context.Background(), "Cible.md", "Rangé/Nouvelle cible.md", true, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := modifies(res); got != "Source.md:6,d/Proche.md:2" {
		t.Errorf("simulation : %s", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "Cible.md")); err != nil {
		t.Fatal("la simulation a déplacé le fichier")
	}

	res, err = s.Deplacer(context.Background(), "Cible.md", "Rangé/Nouvelle cible.md", true, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := modifies(res); got != "Source.md:6,d/Proche.md:2" || len(res.Echecs) != 0 {
		t.Errorf("déplacement : %s %v", got, res.Echecs)
	}
	attendu := "a [[Nouvelle cible]] b [[Nouvelle cible|alias]] c [[Nouvelle cible#Titre]] d [[Nouvelle cible#^bloc]] " +
		"e ![[Nouvelle cible]] f [t](Nouvelle%20cible.md#x)\r\n" + codeNonTouche
	if got := lireDisque(t, dir, "Source.md"); got != attendu {
		t.Errorf("Source.md :\n%q\nattendu\n%q", got, attendu)
	}
	if got := lireDisque(t, dir, "d/Proche.md"); got != "[[Rangé/Nouvelle cible]] et [[Nouvelle cible]]" {
		t.Errorf("Proche.md : %q", got)
	}
	if lireDisque(t, dir, "Autre.md") != avant || lireDisque(t, dir, "non-utf8.md") != "\xff[[Cible]]" {
		t.Error("note sans lien concerné modifiée")
	}
	if lireDisque(t, dir, "Rangé/Nouvelle cible.md") != "# Cible\n" {
		t.Error("contenu déplacé altéré")
	}

	// Déplacement d'un dossier sans mise à jour des liens.
	res, err = s.Deplacer(context.Background(), "img", "medias/images", false, false)
	if err != nil || len(res.FichiersModifies) != 0 {
		t.Fatalf("%v %v", res, err)
	}
	if lireDisque(t, dir, "Images.md") != "![[p.png]]" || lireDisque(t, dir, "medias/images/p.png") != "PNG" {
		t.Error("déplacement de dossier")
	}
	// Erreurs.
	if _, err := s.Deplacer(context.Background(), "Source.md", "Autre.md", true, false); !errors.Is(err, ErrExisteDeja) {
		t.Errorf("cible existante : %v", err)
	}
	if _, err := s.Deplacer(context.Background(), "absent.md", "x.md", true, false); !errors.Is(err, ErrIntrouvable) {
		t.Errorf("source absente : %v", err)
	}
	if _, err := s.Deplacer(context.Background(), "Dossier", "Dossier/sous", true, false); !errors.Is(err, ErrCheminInvalide) {
		t.Errorf("dossier dans lui-même : %v", err)
	}
}

func TestDeplacerDossierAvecLiens(t *testing.T) {
	s, dir := preparer(t, map[string]string{
		"Accueil.md":             "[[Projets/Plan]] [[Plan]] [[Projets/sous/Détail|d]]",
		"Projets/Plan.md":        "[t](./sous/Détail.md) [[Accueil]]",
		"Projets/sous/Détail.md": "x",
		"Archives/Plan.md":       "y",
	})
	res, err := s.Deplacer(context.Background(), "Projets", "Travail/Projets 2026", true, false)
	if err != nil {
		t.Fatal(err)
	}
	// [[Plan]] désignait Projets/Plan.md (chemin le plus court) ; après le
	// déplacement il désignerait Archives/Plan.md : il est donc réécrit.
	if got := modifies(res); got != "Accueil.md:3" {
		t.Errorf("modifiés : %s", got)
	}
	if got := lireDisque(t, dir, "Accueil.md"); got != "[[Travail/Projets 2026/Plan]] [[Travail/Projets 2026/Plan]] [[Travail/Projets 2026/sous/Détail|d]]" {
		t.Errorf("Accueil : %q", got)
	}
	if got := lireDisque(t, dir, "Travail/Projets 2026/Plan.md"); got != "[t](./sous/Détail.md) [[Accueil]]" {
		t.Errorf("Plan : %q", got)
	}
}

func modifies(r ResultatDeplacement) string {
	var out []string
	for _, f := range r.FichiersModifies {
		out = append(out, f.Chemin+":"+itoa(f.Liens))
	}
	return strings.Join(out, ",")
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

func TestRecherche(t *testing.T) {
	long := strings.Repeat("début ", 50) + "le mot ÉLÉPHANT est ici " + strings.Repeat(" fin", 50)
	s, _ := preparer(t, map[string]string{
		"Réunion.md":        "ordre du jour",
		"notes/a.md":        "ligne 1\r\nUne réunion importante\r\nréunion 2\nREUNION 3\nreunion 4",
		"notes/b.md":        "rien",
		"photo-reunion.png": "PNG",
		"long.md":           long,
		"nfd.md":            "café crème", // forme décomposée
	})
	res, err := s.Rechercher(context.Background(), "REUNIÔN")
	if err != nil {
		t.Fatal(err)
	}
	var chemins []string
	for _, r := range res {
		chemins = append(chemins, r.Chemin)
	}
	if strings.Join(chemins, ",") != "Réunion.md,photo-reunion.png,notes/a.md" {
		t.Errorf("résultats : %v", chemins)
	}
	a := res[2]
	if len(a.Extraits) != 3 || a.Extraits[0].Ligne != 2 || a.Extraits[0].Texte != "Une réunion importante" || a.Nom != "a.md" {
		t.Errorf("extraits : %+v", a)
	}
	res, _ = s.Rechercher(context.Background(), "elephant")
	if len(res) != 1 || !strings.Contains(res[0].Extraits[0].Texte, "ÉLÉPHANT") ||
		len([]rune(res[0].Extraits[0].Texte)) > longueurExtrait+2 || !strings.HasPrefix(res[0].Extraits[0].Texte, "…") {
		t.Errorf("extrait long : %+v", res)
	}
	res, _ = s.Rechercher(context.Background(), "café crème")
	if len(res) != 1 || res[0].Chemin != "nfd.md" {
		t.Errorf("forme décomposée : %+v", res)
	}
	if _, err := s.Rechercher(context.Background(), " é "); !errors.Is(err, ErrCheminInvalide) {
		t.Errorf("recherche trop courte : %v", err)
	}
}

func TestNormaliser(t *testing.T) {
	for e, a := range map[string]string{"Été": "ete", "ŒUVRE": "oeuvre", "Ça": "ca", "naïve": "naive", "Straße": "strasse", "é": "e"} {
		if got := Normaliser(e); got != a {
			t.Errorf("Normaliser(%q) = %q", e, got)
		}
	}
}
