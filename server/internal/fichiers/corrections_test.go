package fichiers

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Noms créés ou renommés : caractères de la syntaxe des liens et caractères
// invisibles refusés ; les fichiers existants qui en contiennent restent
// utilisables.
func TestNomsInterdits(t *testing.T) {
	s, dir := preparer(t, map[string]string{"a.md": "x", "Ancien #1.md": "y", "d[1]/n.md": "z"})
	interdits := []string{"a#b.md", "c|d.md", "x]]y [[z.md", "e^f.md", "g`h.md", "p>q.md", "p<q.md", "[x].md",
		"bidi‮.md", "zero​.md", "c1\u0085.md", "Nouveau#/n.md"}
	for _, nom := range interdits {
		if _, err := s.Ecrire(nom, []byte("x"), ""); !errors.Is(err, ErrNomInterdit) {
			t.Errorf("création %q : %v", nom, err)
		}
		if err := s.CreerDossier(nom); !errors.Is(err, ErrNomInterdit) {
			t.Errorf("dossier %q : %v", nom, err)
		}
		if _, err := s.Deplacer(context.Background(), "a.md", nom, true, false); !errors.Is(err, ErrNomInterdit) {
			t.Errorf("déplacement vers %q : %v", nom, err)
		}
	}
	if !strings.Contains(ErrNomInterdit.Error(), "# | [ ] ^ ` < >") {
		t.Errorf("message : %s", ErrNomInterdit)
	}
	// Fichiers et dossiers existants : lecture, écriture, déplacement dedans.
	_, v, err := s.Lire("Ancien #1.md")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Ecrire("Ancien #1.md", []byte("y2"), v); err != nil {
		t.Errorf("écriture d'un fichier existant : %v", err)
	}
	if _, err := s.Ecrire("d[1]/nouvelle.md", []byte("n"), ""); err != nil {
		t.Errorf("création dans un dossier existant : %v", err)
	}
	if _, err := s.Deplacer(context.Background(), "Ancien #1.md", "Ancien 1.md", true, false); err != nil {
		t.Errorf("renommage vers un nom valide : %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "a.md")); err != nil {
		t.Error("a.md déplacé malgré le refus")
	}
	// Accents, espaces, parenthèses toujours acceptés.
	if _, err := s.Ecrire("Été (2)/Réunion d'équipe.md", []byte("x"), ""); err != nil {
		t.Error(err)
	}
}

func TestRenommerSansEcraser(t *testing.T) {
	s, dir := preparer(t, map[string]string{"src.md": "source", "dst.md": "apparu entre-temps", "d1/x.md": "1", "d2/y.md": "2"})
	if err := s.renommerSansEcraser("src.md", "dst.md", false); !errors.Is(err, ErrExisteDeja) {
		t.Errorf("fichier : %v", err)
	}
	if err := s.renommerSansEcraser("d1", "d2", true); !errors.Is(err, ErrExisteDeja) {
		t.Errorf("dossier : %v", err)
	}
	if lireDisque(t, dir, "dst.md") != "apparu entre-temps" || lireDisque(t, dir, "src.md") != "source" {
		t.Error("fichier écrasé ou perdu")
	}
	if err := s.renommerSansEcraser("src.md", "libre.md", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "src.md")); err == nil || lireDisque(t, dir, "libre.md") != "source" {
		t.Error("renommage")
	}
	// Création atomique : un fichier apparu après la vérification n'est pas écrasé.
	if err := s.ecrireAtomique("dst.md", []byte("PERDU ?"), nil); !errors.Is(err, ErrExisteDeja) {
		t.Errorf("création concurrente : %v", err)
	}
	if lireDisque(t, dir, "dst.md") != "apparu entre-temps" {
		t.Error("fichier écrasé à la création")
	}
	entrees, _ := os.ReadDir(dir)
	for _, e := range entrees {
		if strings.HasPrefix(e.Name(), ".") {
			t.Errorf("temporaire restant : %s", e.Name())
		}
	}
}

func TestOuvertureVerifieMemeFichier(t *testing.T) {
	s, _ := preparer(t, map[string]string{"a.md": "a", "b.md": "b"})
	infoA, err := s.inspecter("a.md")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.lireBrut("b.md", infoA); !errors.Is(err, ErrNonPrisEnCharge) {
		t.Errorf("fichier substitué non détecté : %v", err)
	}
}

func TestCorbeilleConflitIntermediaire(t *testing.T) {
	s, dir := preparer(t, map[string]string{".trash/x": "fichier", "x/y.md": "y", ".trash/x (2)": "autre"})
	p, err := s.MettreALaCorbeille("x/y.md")
	if err != nil || p != ".trash/x (3)/y.md" {
		t.Fatalf("%q %v", p, err)
	}
	if lireDisque(t, dir, ".trash/x") != "fichier" || lireDisque(t, dir, ".trash/x (3)/y.md") != "y" {
		t.Error("contenu")
	}
	s2, _ := preparer(t, map[string]string{".trash": "pas un dossier", "z.md": "z"})
	if _, err := s2.MettreALaCorbeille("z.md"); !errors.Is(err, ErrExisteDeja) {
		t.Errorf(".trash fichier : %v", err)
	}
}

func TestDeplacerNonAnalyseesEtAnnulation(t *testing.T) {
	s, dir := preparer(t, map[string]string{
		"Cible.md": "c", "ok.md": "[[Cible]]", "bin.md": "\xff[[Cible]]",
		"d/g`h.md": "g", "code.md": "[t](d/g%60h.md) `code`",
	})
	res, err := s.Deplacer(context.Background(), "Cible.md", "Autre.md", true, true)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(res.NonAnalysees, ",") != "bin.md" || modifies(res) != "ok.md:1" || len(res.Echecs) != 0 {
		t.Errorf("simulation : %+v", res)
	}
	// Le nom avec accent grave est encodé (%60) : la réécriture reste sûre.
	res, err = s.Deplacer(context.Background(), "d", "e", true, false)
	if err != nil || modifies(res) != "code.md:1" {
		t.Fatalf("%+v %v", res, err)
	}
	if got := lireDisque(t, dir, "code.md"); got != "[t](e/g%60h.md) `code`" {
		t.Errorf("%q", got)
	}
	// Annulation : rien n'est déplacé.
	ctx, annuler := context.WithCancel(context.Background())
	annuler()
	if _, err := s.Deplacer(ctx, "Cible.md", "Autre.md", true, false); !errors.Is(err, context.Canceled) {
		t.Errorf("annulation : %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "Cible.md")); err != nil {
		t.Error("déplacé malgré l'annulation")
	}
	// Une simulation ne bloque pas les écritures : le verrou n'est pas tenu
	// pendant l'analyse (vérifié indirectement : écriture pendant une simulation).
	fini := make(chan struct{})
	go func() {
		defer close(fini)
		_, _ = s.Deplacer(context.Background(), "Cible.md", "Autre.md", true, true)
	}()
	if _, err := s.Ecrire("pendant.md", []byte("x"), ""); err != nil {
		t.Error(err)
	}
	<-fini
}

func TestRechercheMemoireEtExclusion(t *testing.T) {
	s, _ := preparer(t, map[string]string{"gros.md": strings.Repeat("é", 5<<20-10), "petit.md": "le mot zz"})
	var m1, m2 runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m1)
	res, err := s.Rechercher(context.Background(), "zz")
	runtime.ReadMemStats(&m2)
	if err != nil || len(res) != 1 {
		t.Fatalf("%v %v", res, err)
	}
	if alloue := (m2.TotalAlloc - m1.TotalAlloc) >> 20; alloue > 40 {
		t.Errorf("%d Mio alloués pour une note de 10 Mio", alloue)
	}
	// Ligne géante qui correspond : extrait court, mémoire bornée.
	s2, _ := preparer(t, map[string]string{"g.md": strings.Repeat("é", 2<<20) + " CIBLE " + strings.Repeat("à", 2<<20)})
	runtime.GC()
	runtime.ReadMemStats(&m1)
	res, err = s2.Rechercher(context.Background(), "cible")
	runtime.ReadMemStats(&m2)
	if err != nil || len(res) != 1 || len([]rune(res[0].Extraits[0].Texte)) > longueurExtrait+2 ||
		!strings.Contains(res[0].Extraits[0].Texte, "CIBLE") {
		t.Fatalf("%v", err)
	}
	if alloue := (m2.TotalAlloc - m1.TotalAlloc) >> 20; alloue > 60 {
		t.Errorf("%d Mio alloués (ligne géante)", alloue)
	}
	// Une seule recherche à la fois : une requête annulée pendant l'attente s'arrête.
	s.recherche <- struct{}{}
	ctx, annuler := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer annuler()
	if _, err := s.Rechercher(ctx, "zz"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("attente : %v", err)
	}
	<-s.recherche
}
