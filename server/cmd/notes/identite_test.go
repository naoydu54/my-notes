package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestChoisirIdentite(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	vide := env(nil)
	u := identite{1026, 100}
	cas := []struct {
		nom     string
		getenv  func(string) string
		dossier identite
		contenu []identite
		attendu identite
		erreur  bool
	}{
		{"dossier à l'utilisateur", vide, u, nil, u, false},
		{"dossier Synology à root, contenu à l'utilisateur", vide, identite{0, 0}, []identite{{0, 0}, u, u, {1027, 100}}, u, false},
		{"dossier root vide", vide, identite{0, 0}, nil, identite{}, true},
		{"contenu uniquement root", vide, identite{0, 0}, []identite{{0, 0}}, identite{}, true},
		{"PUID/PGID prioritaires", env(map[string]string{"PUID": "1030", "PGID": "101"}), u, nil, identite{1030, 101}, false},
		{"PUID seul", env(map[string]string{"PUID": "1030"}), u, nil, identite{}, true},
		{"PUID root refusé", env(map[string]string{"PUID": "0", "PGID": "0"}), u, nil, identite{}, true},
		{"PUID non numérique", env(map[string]string{"PUID": "abc", "PGID": "100"}), u, nil, identite{}, true},
	}
	for _, c := range cas {
		id, err := choisirIdentite(c.getenv, c.dossier, c.contenu)
		if (err != nil) != c.erreur || (!c.erreur && id != c.attendu) {
			t.Errorf("%s : obtenu %v, %v", c.nom, id, err)
		}
	}
}

func TestGroupesSupplementaires(t *testing.T) {
	env := func(v string) func(string) string {
		return func(k string) string {
			if k == "PGROUPES" {
				return v
			}
			return ""
		}
	}
	cas := []struct {
		nom      string
		pgroupes string
		gid      int
		attendu  []int
		erreur   bool
	}{
		{"défaut : gid + administrators DSM", "", 100, []int{100, 101}, false},
		{"défaut, gid déjà 101", "", 101, []int{101}, false},
		{"espaces seuls = défaut", "  ", 100, []int{100, 101}, false},
		{"PGROUPES remplace", "100", 100, []int{100}, false},
		{"PGROUPES plusieurs, espaces, doublons", " 100, 65536 ,100", 100, []int{100, 65536}, false},
		{"PGROUPES non numérique", "100,admin", 100, nil, true},
		{"PGROUPES vide entre virgules", "100,,101", 100, nil, true},
		{"PGROUPES négatif", "-1", 100, nil, true},
	}
	for _, c := range cas {
		g, err := groupesSupplementaires(env(c.pgroupes), c.gid)
		if (err != nil) != c.erreur || !slices.Equal(g, c.attendu) {
			t.Errorf("%s : obtenu %v, %v", c.nom, g, err)
		}
		if err != nil && !strings.Contains(err.Error(), "PGROUPES") {
			t.Errorf("%s : message sans PGROUPES : %v", c.nom, err)
		}
	}
	var b strings.Builder
	for i := range nbMaxGroupes + 1 {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Itoa(1000 + i))
	}
	if _, err := groupesSupplementaires(env(b.String()), 100); err == nil {
		t.Error("trop de groupes : erreur attendue")
	}
}

func TestMessageEcritureImpossible(t *testing.T) {
	err := messageEcritureImpossible(1026, 100, []int{100, 101}, "/data/notes", fs.ErrPermission)
	m := err.Error()
	for _, attendu := range []string{"uid=1026", "gid=100", "groupes 100,101", "/data/notes",
		"droits de lecture et d'écriture", "PUID/PGID/PGROUPES"} {
		if !strings.Contains(m, attendu) {
			t.Errorf("message sans %q : %s", attendu, m)
		}
	}
	if !errors.Is(err, fs.ErrPermission) {
		t.Error("la cause doit être conservée")
	}
	if strings.Contains(m, "Synology") || strings.Contains(m, "DSM") {
		t.Errorf("message spécifique à un NAS : %s", m)
	}
	if m := messageEcritureImpossible(1, 2, nil, "/x", fs.ErrPermission).Error(); !strings.Contains(m, "groupes aucun") {
		t.Errorf("sans groupes : %s", m)
	}
}

func TestVerifierEcriture(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "note.md"), []byte("# note\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := verifierEcriture(dir); err != nil {
		t.Fatalf("dossier inscriptible : %v", err)
	}
	// .notes-app créé, sans fichier d'essai restant.
	entrees, err := os.ReadDir(filepath.Join(dir, ".notes-app"))
	if err != nil || len(entrees) != 0 {
		t.Errorf(".notes-app : %v %v", entrees, err)
	}
	// Deuxième passage : .notes-app existe déjà.
	if err := verifierEcriture(dir); err != nil {
		t.Errorf("second essai : %v", err)
	}

	if os.Geteuid() == 0 {
		t.Skip("root ignore les droits : cas non inscriptible non testable")
	}
	ro := t.TempDir()
	if err := os.Chmod(ro, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(ro, 0o755) })
	err = verifierEcriture(ro)
	if err == nil || !strings.Contains(err.Error(), "ne peut pas écrire dans le dossier des notes") ||
		!strings.Contains(err.Error(), "uid="+strconv.Itoa(os.Getuid())) || !errors.Is(err, fs.ErrPermission) {
		t.Errorf("dossier en lecture seule : %v", err)
	}
	// .notes-app présent mais en lecture seule : refus aussi.
	ro2 := t.TempDir()
	if err := os.Mkdir(filepath.Join(ro2, ".notes-app"), 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(ro2, ".notes-app"), 0o755) })
	if err := verifierEcriture(ro2); err == nil {
		t.Error(".notes-app en lecture seule : erreur attendue")
	}
}
