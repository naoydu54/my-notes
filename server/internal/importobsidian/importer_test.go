package importobsidian

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

const coffreExemple = "../../../testdata/coffre-exemple"

// --- Outils -------------------------------------------------------------------

type empreinteFichier struct {
	hash   [32]byte
	date   time.Time
	mode   fs.FileMode
	lien   string
	taille int64
}

// photographier relève tout le contenu d'un dossier (fichiers cachés compris) :
// empreinte, date de modification, droits, cible des liens symboliques.
func photographier(t *testing.T, dir string) map[string]empreinteFichier {
	t.Helper()
	m := map[string]empreinteFichier{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		e := empreinteFichier{date: info.ModTime(), mode: info.Mode(), taille: info.Size()}
		switch {
		case info.Mode()&fs.ModeSymlink != 0:
			e.lien, _ = os.Readlink(p)
		case info.Mode().IsRegular():
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			e.hash = sha256.Sum256(b)
		}
		m[filepath.ToSlash(rel)] = e
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// fichiersVisibles : fichiers hors éléments cachés, chemins relatifs triés.
func fichiersVisibles(t *testing.T, dir string) []string {
	t.Helper()
	var l []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p != dir && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !d.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			l = append(l, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(l)
	return l
}

func lire(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func importer(t *testing.T, o Options) *Rapport {
	t.Helper()
	if o.Source == "" {
		o.Source = coffreExemple
	}
	r, err := Importer(o)
	if err != nil {
		t.Fatalf("Importer : %v", err)
	}
	return r
}

// ecrire crée les fichiers d'un coffre de test.
func ecrire(t *testing.T, dir string, fichiers map[string]string) {
	t.Helper()
	for p, c := range fichiers {
		f := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// Fichiers visibles attendus dans la destination après import du coffre d'exemple.
var attendusExemple = []string{
	"Accueil.md",
	"Ancien encodage latin1.md",
	"Avec BOM.md",
	"Carte mentale.canvas",
	"Collision.md",
	"Dessins/Ancien dessin.excalidraw",
	"Dessins/Croquis rapide.excalidraw",
	"Dessins/Dessin cassé.excalidraw.md",
	"Dessins/Drawing 2024-01-01 10.00.00.excalidraw",
	"Dessins/Massif.excalidraw.md",
	"Dessins/Massif.md",
	"Dessins/Non compressé.excalidraw",
	"Dessins/Plan existant.excalidraw",
	"Dessins/Références aux dessins.md",
	"Dessins/Schéma.excalidraw",
	"Dossier A/Note commune.md",
	"Dossier B/Note commune.md",
	"Faux dessin.excalidraw.md",
	"Jardin.md",
	"MAJUSCULES et minuscules.md",
	"Notes [archive].md",
	"Projet Été.md",
	"Propriétés.md",
	"Sous dossier/Notes Windows (CRLF).md",
	"Sous dossier/Réunion (2024).md",
	"Tableau de suivi.base",
	"documents/Rapport annuel 2024.pdf",
	"images/croquis.png",
	"images/photo été.png",
}

// Notes dont le contenu change (références vers les dessins).
var reecritesExemple = map[string]bool{
	"Dessins/Références aux dessins.md":    true,
	"Projet Été.md":                        true,
	"Sous dossier/Notes Windows (CRLF).md": true,
	"Avec BOM.md":                          true,
	"Propriétés.md":                        true,
	"Jardin.md":                            true,
	"Sous dossier/Réunion (2024).md":       true,
}

// sourceDe : fichier du coffre d'où vient un fichier de la destination.
func sourceDe(p string) string {
	switch {
	case p == "Dessins/Plan existant.excalidraw":
		return p
	case p == "Dessins/Drawing 2024-01-01 10.00.00.excalidraw":
		return "Dessins/Drawing 2024-01-01 10.00.00.md"
	case strings.HasSuffix(p, ".excalidraw"):
		return p + ".md"
	}
	return p
}

const referencesAttendues = "# Toutes les façons de désigner un dessin\n\n" +
	"1. ![[Schéma.excalidraw]]\n" +
	"2. ![[Schéma.excalidraw]]\n" +
	"3. ![[Schéma.excalidraw]]\n" +
	"4. ![[Schéma.excalidraw|mon schéma]]\n" +
	"5. ![[Schéma.excalidraw|400]]\n" +
	"6. ![[Dessins/Schéma.excalidraw]]\n" +
	"7. ![[Dessins/Schéma.excalidraw#^txt1Ab2C]]\n" +
	"8. [voir le schéma](Sch%C3%A9ma.excalidraw)\n" +
	"9. ![[Ancien dessin.excalidraw]]\n" +
	"10. ![[Croquis rapide.excalidraw]]\n" +
	"11. Dessin en échec (laissé tel quel) : ![[Dessin cassé.excalidraw]]\n" +
	"12. Dessin déjà au format standard : ![[Plan existant.excalidraw]]\n\n" +
	"Dans du code, rien ne change :\n\n" +
	"~~~\n![[Schéma.excalidraw.md]]\n~~~\n\n" +
	"`[[Ancien dessin.excalidraw.md]]`\n"

// --- Import complet --------------------------------------------------------------

func TestImportComplet(t *testing.T) {
	avant := photographier(t, coffreExemple)
	dst := filepath.Join(t.TempDir(), "notes")
	r := importer(t, Options{Destination: dst, Horloge: func() time.Time { return time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC) }})

	// Source strictement inchangée (contenu, dates, droits).
	if apres := photographier(t, coffreExemple); !reflect.DeepEqual(avant, apres) {
		t.Fatal("le coffre source a été modifié")
	}

	// Comptes.
	attendu := [nbGenres]Compte{
		Note:            {Copies: 16, AvecReferences: 7, NomsAvertissement: 1},
		Dessin:          {Copies: 2, Convertis: 5, EchecsConversion: 2},
		Image:           {Copies: 2},
		PDF:             {Copies: 1},
		NonPrisEnCharge: {Copies: 2},
		Autre:           {Copies: 1},
	}
	if r.Comptes != attendu {
		t.Errorf("comptes :\n%+v\nattendu :\n%+v", r.Comptes, attendu)
	}
	if r.Ignores.Config != 2 || r.Ignores.Corbeille != 1 || r.Ignores.Systeme != 6 ||
		!slices.Equal(r.Ignores.Caches, []string{".cache-perso/", ".note-cachee.md"}) {
		t.Errorf("ignorés : %+v", r.Ignores)
	}
	if !slices.Equal(r.NonPrisEnCharge, []string{"Carte mentale.canvas", "Tableau de suivi.base"}) {
		t.Errorf("non pris en charge : %v", r.NonPrisEnCharge)
	}
	if len(r.Noms) != 1 || r.Noms[0].Chemin != "Notes [archive].md" {
		t.Errorf("noms signalés : %+v", r.Noms)
	}
	if len(r.NonAnalysees) != 1 || r.NonAnalysees[0].Chemin != "Ancien encodage latin1.md" {
		t.Errorf("non analysées : %+v", r.NonAnalysees)
	}
	if len(r.Erreurs) != 0 || len(r.Conflits) != 0 {
		t.Errorf("erreurs %v, conflits %v", r.Erreurs, r.Conflits)
	}

	// Dessins.
	if len(r.DessinsEchecs) != 2 || r.DessinsEchecs[0].Chemin != "Dessins/Massif.md" ||
		!strings.Contains(r.DessinsEchecs[0].Message, "aucun lien ne pourrait désigner") ||
		r.DessinsEchecs[1].Chemin != "Dessins/Dessin cassé.excalidraw.md" {
		t.Errorf("dessins en échec : %+v", r.DessinsEchecs)
	}
	if r.NbErreurs() != 2 || r.Reussi() {
		t.Errorf("NbErreurs = %d (dessin cassé et Massif attendus)", r.NbErreurs())
	}
	if len(r.DessinsOK) != 5 {
		t.Fatalf("dessins convertis : %+v", r.DessinsOK)
	}
	for _, d := range r.DessinsOK {
		n := 0
		if d.Source == "Dessins/Croquis rapide.excalidraw.md" {
			n = 2 // image absente + note intégrée
		}
		if len(d.Avertissements) != n {
			t.Errorf("%s : avertissements %v", d.Source, d.Avertissements)
		}
	}

	// Liens : seuls les deux liens cassés préexistants.
	nr := r.Liens.NonResolus
	if r.Liens.Introduits() != 0 || len(nr) != 2 ||
		nr[0] != (LienNonResolu{Fichier: "Accueil.md", Ligne: 22, Texte: "[[Note inexistante]]"}) ||
		nr[1] != (LienNonResolu{Fichier: "Accueil.md", Ligne: 23, Texte: "[[Vieille note]]"}) {
		t.Errorf("liens non résolus : %+v", nr)
	}
	if r.Liens.LiensResolus == 0 || r.Liens.IntegrationsResolues == 0 || r.Liens.IntegrationsNonResolues != 0 {
		t.Errorf("bilan des liens : %+v", r.Liens)
	}

	// Notes.
	if r.NotesSource != 16 || r.NotesDestination != 16 || len(r.NotesManquantes) != 0 {
		t.Errorf("notes : source %d, destination %d, manquantes %v", r.NotesSource, r.NotesDestination, r.NotesManquantes)
	}

	// Arborescence exacte.
	if got := fichiersVisibles(t, dst); !slices.Equal(got, attendusExemple) {
		t.Errorf("fichiers de la destination :\n%q\nattendu :\n%q", got, attendusExemple)
	}

	// Octets identiques et dates conservées.
	for _, p := range attendusExemple {
		info, err := os.Stat(filepath.Join(dst, p))
		if err != nil {
			t.Fatal(err)
		}
		srcP := sourceDe(p)
		srcInfo, err := os.Stat(filepath.Join(coffreExemple, srcP))
		if err != nil {
			t.Fatal(err)
		}
		if !info.ModTime().Equal(srcInfo.ModTime()) {
			t.Errorf("%s : date %v au lieu de %v", p, info.ModTime(), srcInfo.ModTime())
		}
		if srcP != p || reecritesExemple[p] {
			continue
		}
		if !bytes.Equal(lire(t, filepath.Join(dst, p)), lire(t, filepath.Join(coffreExemple, p))) {
			t.Errorf("%s : contenu différent de la source", p)
		}
	}

	// Références réécrites exactement.
	if got := string(lire(t, filepath.Join(dst, "Dessins/Références aux dessins.md"))); got != referencesAttendues {
		t.Errorf("Références aux dessins.md :\n%s", got)
	}
	remplacer := func(p, ancien, nouveau string) {
		t.Helper()
		src := string(lire(t, filepath.Join(coffreExemple, p)))
		if !strings.Contains(src, ancien) {
			t.Fatalf("%s ne contient pas %q", p, ancien)
		}
		want := strings.Replace(src, ancien, nouveau, 1)
		if got := string(lire(t, filepath.Join(dst, p))); got != want {
			t.Errorf("%s :\n%q\nattendu :\n%q", p, got, want)
		}
	}
	remplacer("Projet Été.md", "![[Dessins/Schéma.excalidraw.md|400]]", "![[Dessins/Schéma.excalidraw|400]]")
	remplacer("Sous dossier/Notes Windows (CRLF).md", "![[Schéma.excalidraw.md]]\r\n", "![[Schéma.excalidraw]]\r\n")
	remplacer("Avec BOM.md", "[[Croquis rapide.excalidraw]]", "![[Croquis rapide.excalidraw]]")
	if !bytes.HasPrefix(lire(t, filepath.Join(dst, "Avec BOM.md")), []byte("\xef\xbb\xbf---\n")) {
		t.Error("BOM perdu")
	}
	// Frontmatter : cible seule réécrite, jamais de « ! » (YAML).
	if got := string(lire(t, filepath.Join(dst, "Propriétés.md"))); got != "---\n"+
		"schema: [[Schéma.excalidraw]]\n"+
		"croquis: \"[[Croquis rapide.excalidraw]]\"\n"+
		"liste:\n  - \"[[Dessins/Ancien dessin.excalidraw|ancien]]\"\n  - \"[[Projet Été]]\"\n"+
		"tags: [propriétés]\n---\n\n# Liens vers des dessins dans les propriétés\n\n"+
		"Dans le corps, le lien devient une intégration : ![[Schéma.excalidraw]]\n" {
		t.Errorf("Propriétés.md :\n%s", got)
	}
	// Dessin reconnu par son frontmatter (nom sans .excalidraw.md).
	if got := string(lire(t, filepath.Join(dst, "Jardin.md"))); !strings.Contains(got,
		"- ![[Drawing 2024-01-01 10.00.00.excalidraw]]\n"+
			"- ![[Drawing 2024-01-01 10.00.00.excalidraw|300]]\n"+
			"- ![[Dessins/Drawing 2024-01-01 10.00.00.excalidraw|plan du jardin]]\n"+
			"- [plan](Dessins/Drawing%202024-01-01%2010.00.00.excalidraw)\n") ||
		!strings.Contains(got, ": [[Faux dessin.excalidraw]]\n") {
		t.Errorf("Jardin.md :\n%s", got)
	}
	// Lien Markdown depuis un sous-dossier : chemin relatif à la note.
	remplacer("Sous dossier/Réunion (2024).md", "[schéma](Dessins/Schéma.excalidraw.md)", "[schéma](../Dessins/Schéma.excalidraw)")
	// Avertissements : faux dessin et canevas.
	if len(r.Avertissements) != 3 || r.Avertissements[0].Chemin != "Dessins/Massif.excalidraw.md" ||
		r.Avertissements[1].Chemin != "Faux dessin.excalidraw.md" || r.Avertissements[2].Chemin != "Carte mentale.canvas" {
		t.Errorf("avertissements : %+v", r.Avertissements)
	}

	// Dessins produits.
	for _, p := range []string{"Dessins/Schéma.excalidraw", "Dessins/Croquis rapide.excalidraw", "Dessins/Ancien dessin.excalidraw",
		"Dessins/Non compressé.excalidraw", "Dessins/Drawing 2024-01-01 10.00.00.excalidraw"} {
		var sc struct {
			Type     string
			Version  int
			Elements []map[string]any
			AppState map[string]any
			Files    map[string]struct{ MimeType, ID, DataURL string }
		}
		if err := json.Unmarshal(lire(t, filepath.Join(dst, p)), &sc); err != nil {
			t.Fatalf("%s : JSON invalide : %v", p, err)
		}
		if sc.Type != "excalidraw" || sc.Version != 2 || len(sc.Elements) == 0 || sc.AppState == nil {
			t.Errorf("%s : scène incorrecte (%s, %d éléments)", p, sc.Type, len(sc.Elements))
		}
		switch p {
		case "Dessins/Schéma.excalidraw":
			f, ok := sc.Files["7d8e9f0a1b2c3d4e5f60718293a4b5c6d7e8f901"]
			png := lire(t, filepath.Join(coffreExemple, "images/croquis.png"))
			if !ok || f.MimeType != "image/png" || f.ID != "7d8e9f0a1b2c3d4e5f60718293a4b5c6d7e8f901" ||
				f.DataURL != "data:image/png;base64,"+base64.StdEncoding.EncodeToString(png) {
				t.Errorf("image intégrée absente ou incorrecte : %+v", sc.Files)
			}
			if sc.Elements[1]["text"] != "Bonjour l'été ✏️" {
				t.Errorf("texte : %v", sc.Elements[1]["text"])
			}
		case "Dessins/Non compressé.excalidraw":
			if len(sc.Files) != 2 || !strings.HasPrefix(sc.Files["1111aaaa2222bbbb3333cccc4444dddd5555eeee"].DataURL, "data:image/png;base64,") ||
				sc.Files["9999ffff8888eeee7777dddd6666cccc5555bbbb"].DataURL != "data:image/png;base64,"+
					base64.StdEncoding.EncodeToString(lire(t, filepath.Join(coffreExemple, "images/croquis.png"))) {
				t.Errorf("images de Non compressé : %+v", sc.Files)
			}
		case "Dessins/Croquis rapide.excalidraw":
			if len(sc.Files) != 1 || sc.Files["0a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d"].MimeType != "image/png" {
				t.Errorf("images de Croquis rapide : %+v", sc.Files)
			}
		}
	}

	// Archive des originaux et rapport, dans le dossier caché de l'import.
	imp := filepath.Join(dst, DossierImport, "2026-12-14_10h00m00s")
	if r.DossierImport != imp {
		t.Errorf("dossier de l'import : %s", r.DossierImport)
	}
	for _, d := range r.DessinsOK {
		if !bytes.Equal(lire(t, filepath.Join(imp, "archive", d.Source)), lire(t, filepath.Join(coffreExemple, d.Source))) {
			t.Errorf("archive de %s incorrecte", d.Source)
		}
	}
	rapport := string(lire(t, filepath.Join(imp, "rapport.md")))
	for _, s := range []string{"Cassés par l'import : 0", "[[Note inexistante]]", "Dessin cassé.excalidraw.md", "Tableau de suivi.base", "Notes manquantes : 0"} {
		if !strings.Contains(rapport, s) {
			t.Errorf("rapport.md ne contient pas %q", s)
		}
	}
	// Aucun fichier temporaire laissé.
	for p := range photographier(t, dst) {
		if strings.Contains(p, ".notes-ecriture-") {
			t.Errorf("fichier temporaire laissé : %s", p)
		}
	}
}

// --- Simulation -------------------------------------------------------------------

func comptesEtLiens(r *Rapport) any {
	return struct {
		C        [nbGenres]Compte
		L        BilanLiens
		OK, KO   int
		Ns, Nd   int
		Ign      Ignores
		Modifiee []Probleme
	}{r.Comptes, r.Liens, len(r.DessinsOK), len(r.DessinsEchecs), r.NotesSource, r.NotesDestination, r.Ignores, r.NotesModifiees}
}

func TestSimulation(t *testing.T) {
	avant := photographier(t, coffreExemple)
	base := t.TempDir()
	dst := filepath.Join(base, "notes")
	rapportExterne := filepath.Join(base, "rapport-simulation.md")
	sim := importer(t, Options{Destination: dst, Simulation: true, FichierRapport: rapportExterne})
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatal("la simulation a créé la destination")
	}
	if b := lire(t, rapportExterne); !bytes.Contains(b, []byte("simulation")) {
		t.Error("rapport de simulation incomplet")
	}
	if sim.DossierImport != "" {
		t.Errorf("dossier d'import annoncé en simulation : %s", sim.DossierImport)
	}
	reel := importer(t, Options{Destination: dst})
	if !reflect.DeepEqual(comptesEtLiens(sim), comptesEtLiens(reel)) {
		t.Errorf("simulation différente de l'import réel :\n%+v\n%+v", comptesEtLiens(sim), comptesEtLiens(reel))
	}

	// Simulation sur une destination existante : rien ne change.
	photo := photographier(t, dst)
	sim2 := importer(t, Options{Destination: dst, Simulation: true})
	if !reflect.DeepEqual(photo, photographier(t, dst)) {
		t.Fatal("la simulation a modifié la destination")
	}
	if n := sim2.total(); n.DejaAJour != 29 || n.Copies+n.Convertis != 0 {
		t.Errorf("simulation après import : %+v", n)
	}
	if !reflect.DeepEqual(avant, photographier(t, coffreExemple)) {
		t.Fatal("le coffre source a été modifié")
	}

	// En simulation, le rapport ne peut pas aller dans la destination.
	if _, err := Importer(Options{Source: coffreExemple, Destination: dst, Simulation: true,
		FichierRapport: filepath.Join(dst, "r.md")}); err == nil {
		t.Error("rapport dans la destination accepté en simulation")
	}
}

// --- Idempotence --------------------------------------------------------------------

func TestIdempotence(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "notes")
	importer(t, Options{Destination: dst})
	premier := photographier(t, dst)
	visibles := fichiersVisibles(t, dst)

	r := importer(t, Options{Destination: dst})
	tot := r.total()
	if tot.DejaAJour != 29 || tot.Copies+tot.Convertis+tot.Conflits+tot.Erreurs != 0 {
		t.Errorf("second import : %+v", tot)
	}
	if got := fichiersVisibles(t, dst); !slices.Equal(got, visibles) {
		t.Errorf("fichiers en plus après le second import : %v", got)
	}
	for p, e := range premier {
		if strings.HasPrefix(p, DossierImport) {
			continue
		}
		apres, ok := photographier(t, dst)[p]
		if !ok || apres.hash != e.hash || !apres.date.Equal(e.date) {
			t.Errorf("%s modifié par le second import", p)
		}
	}
	if r.Liens.Introduits() != 0 || len(r.NotesManquantes) != 0 {
		t.Error("second import : liens ou notes")
	}
	var console bytes.Buffer
	r.Resume(&console)
	if !strings.Contains(console.String(), "Dessins Excalidraw : 0 convertis, 5 déjà à jour, 0 en conflit, 2 en échec") ||
		strings.Contains(console.String(), "Notes avec références mises à jour") {
		t.Errorf("résumé du second import :\n%s", console.String())
	}

	// Modification locale : conflit, non écrasée.
	note := filepath.Join(dst, "Projet Été.md")
	dessin := filepath.Join(dst, "Dessins/Schéma.excalidraw")
	if err := os.WriteFile(note, []byte("modifié localement\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dessin, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	r = importer(t, Options{Destination: dst})
	if !slices.Equal(r.Conflits, []string{"Dessins/Schéma.excalidraw", "Projet Été.md"}) {
		t.Errorf("conflits : %v", r.Conflits)
	}
	if string(lire(t, note)) != "modifié localement\n" || string(lire(t, dessin)) != "{}" {
		t.Fatal("fichier modifié localement écrasé sans --overwrite")
	}

	// --overwrite : remplacés.
	r = importer(t, Options{Destination: dst, Ecraser: true})
	if r.total().Remplaces != 2 || len(r.Conflits) != 0 {
		t.Errorf("--overwrite : %+v, conflits %v", r.total(), r.Conflits)
	}
	if !bytes.Equal(lire(t, note), lire(t, filepath.Join(filepath.Dir(dessin), "..", "Projet Été.md"))) ||
		!bytes.Contains(lire(t, note), []byte("![[Dessins/Schéma.excalidraw|400]]")) {
		t.Error("note non remplacée")
	}
	if !bytes.Contains(lire(t, dessin), []byte(`"type": "excalidraw"`)) {
		t.Error("dessin non remplacé")
	}
	// Les versions remplacées sont sauvegardées dans le dossier de l'import.
	if !slices.Equal(r.Remplaces, []string{"Dessins/Schéma.excalidraw", "Projet Été.md"}) {
		t.Errorf("remplacés : %v", r.Remplaces)
	}
	if string(lire(t, filepath.Join(r.DossierImport, "remplaces", "Projet Été.md"))) != "modifié localement\n" ||
		string(lire(t, filepath.Join(r.DossierImport, "remplaces", "Dessins", "Schéma.excalidraw"))) != "{}" {
		t.Error("versions remplacées non sauvegardées")
	}
}

// --- Corbeille --------------------------------------------------------------------

func TestInclureCorbeille(t *testing.T) {
	dst := t.TempDir()
	r := importer(t, Options{Destination: dst, InclureCorbeille: true})
	if r.Ignores.Corbeille != 0 || r.Comptes[Note].DansLaCorbeille != 1 {
		t.Errorf("corbeille : ignorés %d, copiés %d", r.Ignores.Corbeille, r.Comptes[Note].DansLaCorbeille)
	}
	if !bytes.Equal(lire(t, filepath.Join(dst, ".trash/Vieille note.md")), lire(t, filepath.Join(coffreExemple, ".trash/Vieille note.md"))) {
		t.Error(".trash/Vieille note.md absent ou différent")
	}
	// Les notes de la corbeille ne comptent pas parmi les notes ni les liens.
	if r.NotesSource != 16 || r.Liens.Introduits() != 0 {
		t.Errorf("notes %d, liens introduits %d", r.NotesSource, r.Liens.Introduits())
	}
}

// --- Emplacements ------------------------------------------------------------------

func TestEmplacementsRefuses(t *testing.T) {
	base := t.TempDir()
	coffre := filepath.Join(base, "coffre")
	ecrire(t, coffre, map[string]string{"a.md": "a"})
	avant := photographier(t, coffre)
	cas := []Options{
		{Source: coffre, Destination: coffre},
		{Source: coffre, Destination: filepath.Join(coffre, "notes")},
		{Source: coffre, Destination: base},
		{Source: coffre, Destination: filepath.Join(base, "notes"), DossierArchive: filepath.Join(coffre, "arch")},
		{Source: coffre, Destination: filepath.Join(base, "notes"), FichierRapport: filepath.Join(coffre, "r.md")},
		{Source: coffre, Destination: filepath.Join(base, "notes"), DossierArchive: filepath.Join(base, "notes", "archives")},
		{Source: coffre, Destination: filepath.Join(base, "notes"), DossierArchive: filepath.Join(base, "notes")},
		{Source: filepath.Join(base, "absent"), Destination: filepath.Join(base, "notes")},
		{Source: filepath.Join(coffre, "a.md"), Destination: filepath.Join(base, "notes")},
		{Source: "", Destination: filepath.Join(base, "notes")},
	}
	for i, o := range cas {
		if _, err := Importer(o); err == nil {
			t.Errorf("cas %d accepté : %+v", i, o)
		}
	}
	// Destination désignée via un lien symbolique vers l'intérieur du coffre.
	if err := os.Symlink(coffre, filepath.Join(base, "raccourci")); err != nil {
		t.Fatal(err)
	}
	if _, err := Importer(Options{Source: coffre, Destination: filepath.Join(base, "raccourci", "notes")}); err == nil {
		t.Error("destination dans le coffre via un lien symbolique acceptée")
	}
	if err := os.Remove(filepath.Join(base, "raccourci")); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(avant, photographier(t, coffre)) {
		t.Error("un import refusé a modifié le coffre")
	}
	if l, _ := os.ReadDir(base); len(l) != 1 {
		t.Errorf("un import refusé a créé quelque chose : %v", l)
	}
}

// --- Cas particuliers sur des coffres de test ------------------------------------------

func TestLiensSymboliquesEtFichierCible(t *testing.T) {
	base := t.TempDir()
	coffre := filepath.Join(base, "coffre")
	ecrire(t, coffre, map[string]string{
		"note.md":       "Voir [[lien]] et [[cible]].\n",
		"cible.md":      "cible\n",
		"dossier/x.txt": "x",
	})
	if err := os.Symlink("cible.md", filepath.Join(coffre, "lien.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("dossier", filepath.Join(coffre, "lien-dossier")); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(base, "notes")
	r := importer(t, Options{Source: coffre, Destination: dst})
	if !slices.Equal(r.Ignores.LiensSymboliques, []string{"lien-dossier", "lien.md"}) {
		t.Errorf("liens symboliques : %v", r.Ignores.LiensSymboliques)
	}
	if _, err := os.Lstat(filepath.Join(dst, "lien.md")); !os.IsNotExist(err) {
		t.Error("lien symbolique copié ou suivi")
	}
	// [[lien]] se résolvait dans Obsidian (lien symbolique) : cassé par l'import, et signalé comme tel.
	if r.Liens.Introduits() != 1 || r.Liens.NonResolus[0].Texte != "[[lien]]" || r.Reussi() {
		t.Errorf("liens : %+v", r.Liens)
	}
}

func TestErreurSurUnFichierNInterromptPas(t *testing.T) {
	base := t.TempDir()
	coffre := filepath.Join(base, "coffre")
	ecrire(t, coffre, map[string]string{"a.md": "a\n", "b.md": "b\n", "c/d.png": "png"})
	dst := filepath.Join(base, "notes")
	// Un dossier occupe la place de b.md dans la destination.
	if err := os.MkdirAll(filepath.Join(dst, "b.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := importer(t, Options{Source: coffre, Destination: dst})
	if len(r.Erreurs) != 1 || r.Erreurs[0].Chemin != "b.md" || r.Comptes[Note].Erreurs != 1 {
		t.Errorf("erreurs : %+v", r.Erreurs)
	}
	if !slices.Equal(r.NotesManquantes, []string{"b.md"}) || r.Reussi() {
		t.Errorf("notes manquantes : %v", r.NotesManquantes)
	}
	if string(lire(t, filepath.Join(dst, "a.md"))) != "a\n" || string(lire(t, filepath.Join(dst, "c/d.png"))) != "png" {
		t.Error("les autres fichiers n'ont pas été copiés")
	}
}

func TestLienDevenuAmbiguDansLaDestination(t *testing.T) {
	base := t.TempDir()
	coffre := filepath.Join(base, "coffre")
	ecrire(t, coffre, map[string]string{
		"note.md":         "Voir [[X]], [[X|alias]] et `[[X]]`.\n",
		"Sous/X.md":       "x\n",
		"Sous/n2.md":      "[[X]]\n",
		"dessin.md":       "![[D.excalidraw.md]]\n",
		"D.excalidraw.md": "## Drawing\n```json\n{\"type\":\"excalidraw\",\"elements\":[]}\n```\n",
	})
	dst := filepath.Join(base, "notes")
	// La destination contient déjà une autre note « X.md » à la racine.
	ecrire(t, dst, map[string]string{"X.md": "autre\n"})
	r := importer(t, Options{Source: coffre, Destination: dst})
	if got := string(lire(t, filepath.Join(dst, "note.md"))); got != "Voir [[Sous/X]], [[Sous/X|alias]] et `[[X]]`.\n" {
		t.Errorf("note.md : %q", got)
	}
	if got := string(lire(t, filepath.Join(dst, "Sous/n2.md"))); got != "[[X]]\n" {
		t.Errorf("Sous/n2.md modifiée inutilement : %q", got)
	}
	if got := string(lire(t, filepath.Join(dst, "dessin.md"))); got != "![[D.excalidraw]]\n" {
		t.Errorf("dessin.md : %q", got)
	}
	if string(lire(t, filepath.Join(dst, "X.md"))) != "autre\n" {
		t.Error("fichier existant de la destination modifié")
	}
	if r.Liens.Introduits() != 0 || len(r.Liens.NonResolus) != 0 || !r.Reussi() {
		t.Errorf("liens : %+v ; erreurs %v", r.Liens, r.Erreurs)
	}
}

func TestDessinAvecFichierStandardDejaPresent(t *testing.T) {
	base := t.TempDir()
	coffre := filepath.Join(base, "coffre")
	scene := "## Drawing\n```json\n{\"type\":\"excalidraw\",\"elements\":[]}\n```\n"
	ecrire(t, coffre, map[string]string{
		"D.excalidraw.md": scene,
		"D.excalidraw":    "{\"type\":\"excalidraw\",\"elements\":[]}",
		"n.md":            "![[D.excalidraw.md]] ![[D.excalidraw]]\n",
	})
	dst := filepath.Join(base, "notes")
	r := importer(t, Options{Source: coffre, Destination: dst})
	if len(r.DessinsEchecs) != 1 || !strings.Contains(r.DessinsEchecs[0].Message, "existe déjà") {
		t.Errorf("échecs : %+v", r.DessinsEchecs)
	}
	if string(lire(t, filepath.Join(dst, "D.excalidraw.md"))) != scene || string(lire(t, filepath.Join(dst, "n.md"))) != "![[D.excalidraw.md]] ![[D.excalidraw]]\n" {
		t.Error("dessin en échec ou références modifiés")
	}
	if r.Liens.Introduits() != 0 {
		t.Errorf("liens : %+v", r.Liens)
	}
}

func TestArchiveAilleurs(t *testing.T) {
	base := t.TempDir()
	dst := filepath.Join(base, "notes")
	arch := filepath.Join(base, "archives")
	r := importer(t, Options{Destination: dst, DossierArchive: arch, Horloge: func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) }})
	imp := filepath.Join(arch, "2026-01-02_03h04m05s")
	if r.DossierImport != imp {
		t.Errorf("dossier de l'import : %s", r.DossierImport)
	}
	if _, err := os.Stat(filepath.Join(imp, "archive", "Dessins", "Schéma.excalidraw.md")); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(filepath.Join(imp, "rapport.md")); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(filepath.Join(dst, DossierImport)); !os.IsNotExist(err) {
		t.Error("dossier d'import créé dans la destination malgré --archive")
	}
	// Deux imports dans la même seconde : deux dossiers distincts.
	r2 := importer(t, Options{Destination: dst, DossierArchive: arch, Horloge: func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) }})
	if r2.DossierImport != imp+"-2" {
		t.Errorf("second dossier d'import : %s", r2.DossierImport)
	}
}

// --- Corrections de la vérification indépendante ---------------------------------------

func TestFrontmatterJamaisDIntegration(t *testing.T) {
	base := t.TempDir()
	coffre := filepath.Join(base, "coffre")
	dessin := "---\nexcalidraw-plugin: parsed\n---\n%%\n## Drawing\n```json\n{\"type\":\"excalidraw\",\"elements\":[]}\n```\n%%\n"
	fm := "---\r\nschema: [[Multi.excalidraw.md]]\r\nautre: [[Multi.excalidraw]]\r\nliste:\r\n  - \"[[Multi.excalidraw]]\"\r\n  - '[[Multi.excalidraw.md|m]]'\r\n---\r\n"
	ecrire(t, coffre, map[string]string{
		"D/Multi.excalidraw.md": dessin,
		"n.md":                  "\xef\xbb\xbf" + fm + "Corps : [[Multi.excalidraw]]\r\n---\r\n[[Multi.excalidraw]]\r\n",
		"sans fm.md":            "---\nCe n'est pas un frontmatter : [[Multi.excalidraw]]\n",
	})
	dst := filepath.Join(base, "notes")
	r := importer(t, Options{Source: coffre, Destination: dst})
	got := string(lire(t, filepath.Join(dst, "n.md")))
	wantFM := "---\r\nschema: [[Multi.excalidraw]]\r\nautre: [[Multi.excalidraw]]\r\nliste:\r\n  - \"[[Multi.excalidraw]]\"\r\n  - '[[Multi.excalidraw|m]]'\r\n---\r\n"
	want := "\xef\xbb\xbf" + wantFM + "Corps : ![[Multi.excalidraw]]\r\n---\r\n![[Multi.excalidraw]]\r\n"
	if got != want {
		t.Errorf("n.md :\n%q\nattendu :\n%q", got, want)
	}
	// Structure du frontmatter : mêmes lignes, mêmes clés, aucun « ! ».
	fmGot := got[3:strings.Index(got, "Corps")]
	if strings.Contains(fmGot, "!") || strings.Count(fmGot, "\r\n") != strings.Count(fm, "\r\n") {
		t.Errorf("frontmatter modifié : %q", fmGot)
	}
	// Frontmatter non fermé : ce n'est pas un frontmatter, le lien devient une intégration.
	if got := string(lire(t, filepath.Join(dst, "sans fm.md"))); got != "---\nCe n'est pas un frontmatter : ![[Multi.excalidraw]]\n" {
		t.Errorf("sans fm.md : %q", got)
	}
	if !r.Reussi() {
		t.Errorf("import non réussi : %+v %+v", r.Erreurs, r.DessinsEchecs)
	}
}

func TestDessinReconnuParSonFrontmatter(t *testing.T) {
	base := t.TempDir()
	coffre := filepath.Join(base, "coffre")
	dessin := func(id string) string {
		return "---\n\nexcalidraw-plugin: parsed\ntags: [excalidraw]\n\n---\n==⚠  Switch to EXCALIDRAW VIEW ⚠==\n\n# Excalidraw Data\n## Text Elements\n%%\n## Drawing\n```json\n" +
			`{"type":"excalidraw","elements":[{"id":"` + id + `","type":"rectangle"}]}` + "\n```\n%%"
	}
	ecrire(t, coffre, map[string]string{
		"Perso/Jardin/2026.md":            dessin("a"),
		"Perso/Jardin/Original jardin.md": strings.Replace(dessin("b"), "parsed", "raw", 1),
		"Liens.md": "[[2026]] ![[2026]] [[2026.md]] [[Perso/Jardin/2026|jardin]] [[Original jardin]]\n" +
			"[m](Perso/Jardin/2026.md)\n",
		// Deux dessins qui produiraient le même nom : le second échoue proprement.
		"A/X.excalidraw.md": dessin("c"),
		"A/X.md":            dessin("d"),
		// Un dessin dont le nom produit existe déjà dans le coffre.
		"B/Y.md":         dessin("e"),
		"B/Y.excalidraw": `{"type":"excalidraw","elements":[]}`,
		// Nom en .excalidraw.md mais simple note.
		"Faux.excalidraw.md": "# Faux\n[[Liens]]\n",
		"Ref faux.md":        "[[Faux.excalidraw]] ![[Faux.excalidraw.md]]\n",
		// Nom en .excalidraw.md sans frontmatter mais avec un bloc de dessin : dessin.
		"Sans fm.excalidraw.md": "## Drawing\n```json\n{\"type\":\"excalidraw\",\"elements\":[{\"id\":\"f\"}]}\n```\n",
	})
	dst := filepath.Join(base, "notes")
	r := importer(t, Options{Source: coffre, Destination: dst})
	for _, p := range []string{"Perso/Jardin/2026.excalidraw", "Perso/Jardin/Original jardin.excalidraw", "A/X.excalidraw", "Sans fm.excalidraw"} {
		var sc struct {
			Type     string
			Elements []any
		}
		if err := json.Unmarshal(lire(t, filepath.Join(dst, p)), &sc); err != nil || sc.Type != "excalidraw" || len(sc.Elements) != 1 {
			t.Errorf("%s : %v %+v", p, err, sc)
		}
	}
	for _, p := range []string{"Perso/Jardin/2026.md", "Perso/Jardin/Original jardin.md", "A/X.excalidraw.md", "Sans fm.excalidraw.md"} {
		if _, err := os.Stat(filepath.Join(dst, p)); !os.IsNotExist(err) {
			t.Errorf("%s : l'original converti ne doit pas être dans les notes", p)
		}
	}
	if got := string(lire(t, filepath.Join(dst, "Liens.md"))); got != "![[2026.excalidraw]] ![[2026.excalidraw]] ![[2026.excalidraw]] "+
		"![[Perso/Jardin/2026.excalidraw|jardin]] ![[Original jardin.excalidraw]]\n[m](Perso/Jardin/2026.excalidraw)\n" {
		t.Errorf("Liens.md : %q", got)
	}
	// Échecs propres : copiés tels quels.
	var echecs []string
	for _, e := range r.DessinsEchecs {
		echecs = append(echecs, e.Chemin)
	}
	if !slices.Equal(echecs, []string{"A/X.md", "B/Y.md"}) {
		t.Errorf("échecs : %+v", r.DessinsEchecs)
	}
	if string(lire(t, filepath.Join(dst, "A/X.md"))) != dessin("d") || string(lire(t, filepath.Join(dst, "B/Y.md"))) != dessin("e") {
		t.Error("dessins en échec non copiés tels quels")
	}
	// Faux dessin : note ordinaire, avertissement, références inchangées.
	if string(lire(t, filepath.Join(dst, "Ref faux.md"))) != "[[Faux.excalidraw]] ![[Faux.excalidraw.md]]\n" {
		t.Error("références au faux dessin modifiées")
	}
	if len(r.Avertissements) != 1 || r.Avertissements[0].Chemin != "Faux.excalidraw.md" {
		t.Errorf("avertissements : %+v", r.Avertissements)
	}
	// Notes : Liens, Faux, Ref faux (les dessins ne comptent pas).
	if r.NotesSource != 3 || r.NotesDestination != 3 || len(r.NotesManquantes) != 0 || r.Liens.Introduits() != 0 {
		t.Errorf("notes %d/%d, manquantes %v, liens %+v", r.NotesSource, r.NotesDestination, r.NotesManquantes, r.Liens)
	}

	// Seul cas « faux dessin » : pas d'erreur, code de sortie 0.
	coffre2 := filepath.Join(base, "coffre2")
	ecrire(t, coffre2, map[string]string{"Faux.excalidraw.md": "# Faux\n", "n.md": "[[Faux.excalidraw]]\n"})
	r2 := importer(t, Options{Source: coffre2, Destination: filepath.Join(base, "notes2")})
	if !r2.Reussi() || r2.NotesSource != 2 || len(r2.Avertissements) != 1 {
		t.Errorf("faux dessin seul : réussi=%v, notes %d, %+v", r2.Reussi(), r2.NotesSource, r2.Avertissements)
	}
}

func TestNomsDecomposesNFD(t *testing.T) {
	base := t.TempDir()
	coffre := filepath.Join(base, "coffre")
	ete := "E\u0301te\u0301"                 // « Été » en NFD (macOS)
	dessin := "Dessin e\u0301.excalidraw.md" // « Dessin é » en NFD
	ecrire(t, coffre, map[string]string{
		ete + ".md":          "# Été\n",
		"D/" + dessin:        "## Drawing\n```json\n{\"type\":\"excalidraw\",\"elements\":[{\"id\":\"a\"}]}\n```\n",
		"Liens NFC.md":       "[[Été]] et ![[Dessin é.excalidraw]] et [[été]]\n",
		"Dossier\u0301/a.md": "[[Liens NFC]]\n",
	})
	dst := filepath.Join(base, "notes")
	r := importer(t, Options{Source: coffre, Destination: dst})
	// Noms copiés octet pour octet, jamais renommés.
	if string(lire(t, filepath.Join(dst, ete+".md"))) != "# Été\n" {
		t.Error("note NFD absente ou renommée")
	}
	if _, err := os.Stat(filepath.Join(dst, "D", "Dessin e\u0301.excalidraw")); err != nil {
		t.Error("dessin NFD non converti sous son nom d'origine")
	}
	if got := string(lire(t, filepath.Join(dst, "Liens NFC.md"))); got != "[[Été]] et ![[Dessin é.excalidraw]] et [[été]]\n" {
		t.Errorf("Liens NFC.md : %q", got)
	}
	if len(r.Liens.NonResolus) != 0 || r.Liens.LiensResolus != 3 || r.Liens.IntegrationsResolues != 1 {
		t.Errorf("liens : %+v", r.Liens)
	}
	want := []string{"D/" + dessin, "Dossier\u0301/", "Dossier\u0301/a.md", ete + ".md"}
	got := append([]string(nil), r.NomsNonNFC...)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("noms NFD : %q", got)
	}
}

func TestDossierEnLienSymbolique(t *testing.T) {
	base := t.TempDir()
	coffre := filepath.Join(base, "coffre")
	ailleurs := filepath.Join(base, "ailleurs")
	ecrire(t, ailleurs, map[string]string{"Note lointaine.md": "loin\n", "sous/Autre.md": "x\n", "img.png": "png"})
	ecrire(t, coffre, map[string]string{
		"a.md":     "[[Partagé/Note lointaine]] ![[Partagé/img.png]] [[Inexistante]] [[Lien note]]\n",
		"cible.md": "c\n",
	})
	if err := os.Symlink(ailleurs, filepath.Join(coffre, "Partagé")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("cible.md", filepath.Join(coffre, "Lien note.md")); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(base, "notes")
	r := importer(t, Options{Source: coffre, Destination: dst})
	// Dossier : signalé, contenu non parcouru (ses notes ne sont pas comptées).
	if !slices.Equal(r.DossiersSymliens, []string{"Partagé"}) || r.Reussi() {
		t.Errorf("dossiers en lien symbolique : %v (réussi=%v)", r.DossiersSymliens, r.Reussi())
	}
	// Fichier : note comptée et manquante.
	if !slices.Equal(r.NotesNonImportees, []string{"Lien note.md"}) || r.NotesSource != 3 ||
		!slices.Equal(r.NotesManquantes, []string{"Lien note.md"}) {
		t.Errorf("notes : non importées %v, source %d, manquantes %v", r.NotesNonImportees, r.NotesSource, r.NotesManquantes)
	}
	nr := r.Liens.NonResolus
	if len(nr) != 4 ||
		!nr[0].Introduit || !strings.Contains(nr[0].Raison, "dossier en lien symbolique") ||
		!nr[1].Introduit || !strings.Contains(nr[1].Raison, "dossier en lien symbolique") ||
		nr[2].Introduit ||
		!nr[3].Introduit || !strings.Contains(nr[3].Raison, "lien symbolique non suivi") {
		t.Errorf("liens : %+v", nr)
	}
	for _, p := range []string{"Partagé", "Lien note.md"} {
		if _, err := os.Lstat(filepath.Join(dst, p)); !os.IsNotExist(err) {
			t.Errorf("%s copié ou suivi", p)
		}
	}
	var console bytes.Buffer
	r.Resume(&console)
	if !strings.Contains(console.String(), "Dossiers en lien symbolique non importés (contenu non parcouru)") {
		t.Errorf("console : %s", console.String())
	}
}

func TestCollisionsDuNomProduit(t *testing.T) {
	base := t.TempDir()
	coffre := filepath.Join(base, "coffre")
	dessin := func(id string) string {
		return "---\nexcalidraw-plugin: parsed\n---\n%%\n## Drawing\n```json\n" +
			`{"type":"excalidraw","elements":[{"id":"` + id + `","type":"rectangle"}]}` + "\n```\n%%\n"
	}
	fichiersCoffre := map[string]string{
		// a : X.excalidraw existe déjà.
		"a/X.md": dessin("a"), "a/X.excalidraw": `{"type":"excalidraw","elements":[]}`,
		"a/Refs.md": "[[X]] ![[X]] [[X.excalidraw]] [[X.md]]\n",
		// b : une note ordinaire Y.excalidraw.md masquerait Y.excalidraw.
		"b/Y.md": dessin("b"), "b/Y.excalidraw.md": "# note ordinaire\n",
		"b/Refs.md": "[[Y]] ![[Y]] [[Y.excalidraw]] [[Y.md]]\n",
		// c : deux dessins produiraient le même nom.
		"c/Z.excalidraw.md": dessin("c1"), "c/Z.md": dessin("c2"),
		"c/Refs.md": "[[Z]] [[Z.excalidraw]] [[Z.md]] [[Z.excalidraw.md]]\n",
		// d : note homonyme ailleurs : converti, liens précisés par le chemin.
		"d/W.md": dessin("d"), "autre/W.excalidraw.md": "# note ailleurs\n",
		"d/Refs.md": "[[W]] [[W.md]] [[W.excalidraw]]\n",
		// e : dessin à la racine, note homonyme ailleurs : aucun lien sans « / » possible.
		"V.md": dessin("e"), "autre/V.excalidraw.md": "# note\n",
		"Refs V.md": "[[V]]\n",
		// f : extension en majuscules → extension produite en minuscules.
		"f/Maj.EXCALIDRAW.MD": dessin("f"), "f/Refs.md": "[[Maj.EXCALIDRAW]] ![[Maj.EXCALIDRAW.MD|200]]\n",
	}
	ecrire(t, coffre, fichiersCoffre)
	avant := photographier(t, coffre)
	dst := filepath.Join(base, "notes")
	r := importer(t, Options{Source: coffre, Destination: dst})
	if !reflect.DeepEqual(avant, photographier(t, coffre)) {
		t.Fatal("coffre modifié")
	}
	var echecs []string
	for _, e := range r.DessinsEchecs {
		echecs = append(echecs, e.Chemin)
	}
	slices.Sort(echecs)
	if want := []string{"V.md", "a/X.md", "b/Y.md", "c/Z.md"}; !slices.Equal(echecs, want) {
		t.Errorf("échecs : %+v", r.DessinsEchecs)
	}
	// Aucun lien cassé introduit, et les dessins en échec sont intacts avec leurs références.
	if r.Liens.Introduits() != 0 || len(r.Liens.NonResolus) != 0 {
		t.Errorf("liens : %+v", r.Liens.NonResolus)
	}
	for _, p := range []string{"a/X.md", "b/Y.md", "c/Z.md", "V.md", "a/Refs.md", "b/Refs.md", "Refs V.md"} {
		if string(lire(t, filepath.Join(dst, p))) != fichiersCoffre[p] {
			t.Errorf("%s modifié", p)
		}
	}
	if got := string(lire(t, filepath.Join(dst, "c/Refs.md"))); got != "[[Z]] ![[Z.excalidraw]] [[Z.md]] ![[Z.excalidraw]]\n" {
		t.Errorf("c/Refs.md : %q", got)
	}
	if got := string(lire(t, filepath.Join(dst, "d/Refs.md"))); got != "![[d/W.excalidraw]] ![[d/W.excalidraw]] [[W.excalidraw]]\n" {
		t.Errorf("d/Refs.md : %q", got)
	}
	if _, err := os.Stat(filepath.Join(dst, "f/Maj.excalidraw")); err != nil {
		t.Error("Maj.EXCALIDRAW.MD : extension produite non en minuscules")
	}
	if got := string(lire(t, filepath.Join(dst, "f/Refs.md"))); got != "![[Maj.EXCALIDRAW]] ![[Maj.excalidraw|200]]\n" {
		t.Errorf("f/Refs.md : %q", got)
	}
}

// Les dossiers techniques Synology (@eaDir, #recycle, #snapshot), à la racine
// ou plus bas et quelle que soit la casse, ne sont pas copiés ; ceux déjà
// présents dans la destination ne sont pas comptés.
func TestDossiersSynologyNonCopies(t *testing.T) {
	src := t.TempDir()
	ecrire(t, src, map[string]string{
		"A.md":                                  "# A",
		"Images/photo.jpg":                      "jpeg",
		"Images/@eaDir/photo.jpg/SYNOPHOTO.jpg": "miniature",
		"#recycle/vieille.md":                   "# vieille",
		"#Recycle/autre.md":                     "# autre",
		"#snapshot/GMT+01/A.md":                 "# A",
	})
	dst := filepath.Join(t.TempDir(), "notes")
	ecrire(t, dst, map[string]string{"@eaDir/B.md@SynoEAStream": "x"})
	r := importer(t, Options{Source: src, Destination: dst})
	if got := fichiersVisibles(t, dst); !slices.Equal(got, []string{"@eaDir/B.md@SynoEAStream", "A.md", "Images/photo.jpg"}) {
		t.Errorf("destination : %v", got)
	}
	if r.Ignores.Systeme != 4 {
		t.Errorf("fichiers système ignorés : %d, attendu 4", r.Ignores.Systeme)
	}
	if r.NotesSource != 1 || r.NotesDestination != 1 {
		t.Errorf("notes source/destination : %d/%d", r.NotesSource, r.NotesDestination)
	}
}
