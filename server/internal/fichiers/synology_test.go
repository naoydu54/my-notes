package fichiers

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// Les dossiers techniques du NAS Synology (@eaDir, #recycle, #snapshot) sont
// ignorés comme les noms cachés : ni listés, ni cherchés, ni accessibles, ni
// créables.
func TestDossiersSynologyIgnores(t *testing.T) {
	s, _ := preparer(t, map[string]string{
		"Note.md":                     "secret visible",
		"@eaDir/Note.md@SynoEAStream": "secret miniature",
		"Images/@eaDir/photo.jpg/SYNOPHOTO_THUMB_S.jpg": "x",
		"#recycle/ancienne.md":                          "secret corbeille",
		"#snapshot/GMT+01/Note.md":                      "secret instantané",
		"Images/photo.jpg":                              "jpeg",
	})
	for _, nom := range []string{"@eaDir", "@EADIR", "#recycle", "#Recycle", "#snapshot", ".trash"} {
		if !NomReserve(nom) {
			t.Errorf("NomReserve(%q) = faux", nom)
		}
	}
	for _, nom := range []string{"eaDir", "recycle", "Note.md", "@eaDir2", "#recycler"} {
		if NomReserve(nom) {
			t.Errorf("NomReserve(%q) = vrai", nom)
		}
	}

	liste, err := s.Fichiers()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(liste, ",") != "Images/photo.jpg,Note.md" {
		t.Errorf("fichiers listés : %v", liste)
	}
	arbre, err := s.Arbre()
	if err != nil {
		t.Fatal(err)
	}
	var parcourir func(n *Noeud)
	parcourir = func(n *Noeud) {
		if NomReserve(n.Nom) {
			t.Errorf("arbre contient %q", n.Chemin)
		}
		for _, e := range n.Enfants {
			parcourir(e)
		}
	}
	parcourir(arbre)

	res, err := s.Rechercher(context.Background(), "secret")
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 || res[0].Chemin != "Note.md" {
		t.Errorf("recherche : %+v", res)
	}

	for _, c := range []string{"@eaDir/Note.md@SynoEAStream", "#recycle/ancienne.md", "#snapshot/GMT+01/Note.md",
		"Images/@eaDir/photo.jpg/SYNOPHOTO_THUMB_S.jpg", "#RECYCLE/ancienne.md"} {
		if _, _, err := s.Lire(c); !errors.Is(err, ErrCheminInvalide) {
			t.Errorf("Lire(%q) : %v", c, err)
		}
		if err := ValiderChemin(c); err == nil {
			t.Errorf("ValiderChemin(%q) accepté", c)
		}
	}
	if _, err := s.Ecrire("#recycle/nouvelle.md", []byte("x"), ""); !errors.Is(err, ErrCheminInvalide) {
		t.Errorf("écriture dans #recycle : %v", err)
	}
	if err := s.CreerDossier("Images/@eaDir"); !errors.Is(err, ErrCheminInvalide) {
		t.Errorf("création de @eaDir : %v", err)
	}
	if _, err := s.Deplacer(context.Background(), "Note.md", "#snapshot/Note.md", false, false); !errors.Is(err, ErrCheminInvalide) {
		t.Errorf("déplacement vers #snapshot : %v", err)
	}
}
