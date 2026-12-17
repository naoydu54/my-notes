package main

import "testing"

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
