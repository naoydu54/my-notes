package fichiers

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRechercheFiltres(t *testing.T) {
	s, dir := preparer(t, map[string]string{
		"Projets/alpha.md":          "réunion #projet\n",
		"Projets/Sous/beta.md":      "réunion #projet/beta\n",
		"Projets/Sous/zeta.md":      "réunion sans étiquette\n",
		"Projets-bis/gamma.md":      "réunion #projet\n",
		"Été/Réunion.md":            "#perso\n",
		"Été/delta.md":              "rien #Projet\n",
		"racine.md":                 "réunion\n",
		"Projets/image-réunion.png": "PNG",
	})
	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	dates := map[string]int{ // jours après base
		"Projets/alpha.md": 1, "Projets/Sous/beta.md": 5, "Projets/Sous/zeta.md": 3,
		"Projets-bis/gamma.md": 4, "Été/Réunion.md": 2, "Été/delta.md": 6, "racine.md": 0,
		"Projets/image-réunion.png": 7,
	}
	for p, j := range dates {
		d := base.AddDate(0, 0, j)
		if err := os.Chtimes(filepath.Join(dir, filepath.FromSlash(p)), d, d); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		nom      string
		q        string
		f        FiltresRecherche
		attendus string // chemins séparés par des virgules
		erreur   error
	}{
		{"sans filtre", "réunion", FiltresRecherche{},
			"Projets/image-réunion.png,Été/Réunion.md,Projets-bis/gamma.md,Projets/Sous/beta.md,Projets/Sous/zeta.md,Projets/alpha.md,racine.md", nil},
		{"pertinence explicite", "réunion", FiltresRecherche{Tri: "pertinence"},
			"Projets/image-réunion.png,Été/Réunion.md,Projets-bis/gamma.md,Projets/Sous/beta.md,Projets/Sous/zeta.md,Projets/alpha.md,racine.md", nil},
		{"dossier (pas Projets-bis)", "réunion", FiltresRecherche{Dossier: "Projets"},
			"Projets/image-réunion.png,Projets/Sous/beta.md,Projets/Sous/zeta.md,Projets/alpha.md", nil},
		{"dossier avec / final", "réunion", FiltresRecherche{Dossier: "Projets/Sous/"},
			"Projets/Sous/beta.md,Projets/Sous/zeta.md", nil},
		{"dossier accentué", "réunion", FiltresRecherche{Dossier: "Été"}, "Été/Réunion.md", nil},
		{"dossier absent", "réunion", FiltresRecherche{Dossier: "Inconnu"}, "", nil},
		{"étiquette et sous-étiquettes", "réunion", FiltresRecherche{Etiquette: "#projet"},
			"Projets-bis/gamma.md,Projets/Sous/beta.md,Projets/alpha.md", nil},
		{"étiquette + dossier", "réunion", FiltresRecherche{Etiquette: "PROJET", Dossier: "Projets"},
			"Projets/Sous/beta.md,Projets/alpha.md", nil},
		{"sous-étiquette seule", "réunion", FiltresRecherche{Etiquette: "projet/beta"}, "Projets/Sous/beta.md", nil},
		{"étiquette sans texte", "", FiltresRecherche{Etiquette: "projet"},
			"Projets-bis/gamma.md,Projets/Sous/beta.md,Projets/alpha.md,Été/delta.md", nil},
		{"étiquette sans texte, par date", "  ", FiltresRecherche{Etiquette: "projet", Tri: "date"},
			"Été/delta.md,Projets/Sous/beta.md,Projets-bis/gamma.md,Projets/alpha.md", nil},
		{"étiquette sans texte, dossier", "", FiltresRecherche{Etiquette: "projet", Dossier: "Été"}, "Été/delta.md", nil},
		{"tri par date", "réunion", FiltresRecherche{Tri: "date"},
			"Projets/image-réunion.png,Projets/Sous/beta.md,Projets-bis/gamma.md,Projets/Sous/zeta.md,Été/Réunion.md,Projets/alpha.md,racine.md", nil},
		{"tri par nom", "réunion", FiltresRecherche{Tri: "nom"},
			"Projets/alpha.md,Projets/Sous/beta.md,Projets-bis/gamma.md,Projets/image-réunion.png,racine.md,Été/Réunion.md,Projets/Sous/zeta.md", nil},
		{"tri inconnu", "réunion", FiltresRecherche{Tri: "taille"}, "", ErrDemandeInvalide},
		{"dossier ..", "réunion", FiltresRecherche{Dossier: "../x"}, "", ErrCheminInvalide},
		{"dossier absolu", "réunion", FiltresRecherche{Dossier: "/etc"}, "", ErrCheminInvalide},
		{"dossier caché", "réunion", FiltresRecherche{Dossier: ".trash"}, "", ErrCheminInvalide},
		{"dossier antislash", "réunion", FiltresRecherche{Dossier: `Projets\Sous`}, "", ErrCheminInvalide},
		{"texte vide sans étiquette", "", FiltresRecherche{Dossier: "Projets"}, "", ErrCheminInvalide},
		{"texte trop court avec étiquette", "r", FiltresRecherche{Etiquette: "projet"}, "", ErrCheminInvalide},
		{"étiquette vide (#)", "", FiltresRecherche{Etiquette: "#"}, "", ErrDemandeInvalide},
	} {
		t.Run(c.nom, func(t *testing.T) {
			res, err := s.RechercherAvec(context.Background(), c.q, c.f)
			if c.erreur != nil {
				if !errors.Is(err, c.erreur) {
					t.Fatalf("erreur %v, attendu %v", err, c.erreur)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var chemins []string
			for _, r := range res {
				chemins = append(chemins, r.Chemin)
				want := base.AddDate(0, 0, dates[r.Chemin]).Format(time.RFC3339)
				if r.Modifie != want {
					t.Errorf("%s : modifie = %q, attendu %q", r.Chemin, r.Modifie, want)
				}
				if c.q == "" || strings.TrimSpace(c.q) == "" {
					if r.Extraits == nil || len(r.Extraits) != 0 {
						t.Errorf("%s : extraits inattendus %+v", r.Chemin, r.Extraits)
					}
				}
			}
			if got := strings.Join(chemins, ","); got != c.attendus {
				t.Errorf("résultats\n  obtenus  %s\n  attendus %s", got, c.attendus)
			}
		})
	}
}

// La limite de 50 résultats s'applique aussi aux notes d'une étiquette.
func TestRechercheEtiquetteLimite(t *testing.T) {
	notes := map[string]string{}
	for i := range 60 {
		notes["n"+itoa(i)+".md"] = "#tag"
	}
	s, _ := preparer(t, notes)
	res, err := s.RechercherAvec(context.Background(), "", FiltresRecherche{Etiquette: "tag", Tri: "nom"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != rechercheMaxResultats || res[0].Chemin != "n0.md" {
		t.Errorf("%d résultats, premier %q", len(res), res[0].Chemin)
	}
}
