package web

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestRechercheFiltresHTTP(t *testing.T) {
	appel, _ := connecte(t, map[string]string{
		"Projets/a.md":   "réunion #projet\n",
		"Projets/b.md":   "réunion\n",
		"Autre/c.md":     "réunion #projet/x\n",
		"Autre/Été.md":   "#projet\n",
		"secret/rien.md": "x",
	})
	type rep struct {
		Resultats []struct {
			Chemin   string
			Extraits []struct{ Ligne int }
			Modifie  *string
		}
	}
	for _, c := range []struct {
		nom      string
		params   url.Values
		code     int
		attendus string
	}{
		{"q seul", url.Values{"q": {"réunion"}}, 200, "Autre/c.md,Projets/a.md,Projets/b.md"},
		{"dossier", url.Values{"q": {"réunion"}, "dossier": {"Projets"}}, 200, "Projets/a.md,Projets/b.md"},
		{"étiquette", url.Values{"q": {"réunion"}, "etiquette": {"projet"}}, 200, "Autre/c.md,Projets/a.md"},
		{"étiquette sans q", url.Values{"etiquette": {"#projet"}, "tri": {"nom"}}, 200, "Projets/a.md,Autre/c.md,Autre/Été.md"},
		{"q vide sans étiquette", url.Values{"q": {""}, "dossier": {"Projets"}}, 400, ""},
		{"q court", url.Values{"q": {"r"}, "etiquette": {"projet"}}, 400, ""},
		{"tri inconnu", url.Values{"q": {"réunion"}, "tri": {"hasard"}}, 400, ""},
		{"dossier piégé ..", url.Values{"q": {"réunion"}, "dossier": {"../.."}}, 400, ""},
		{"dossier absolu", url.Values{"q": {"réunion"}, "dossier": {"/etc"}}, 400, ""},
		{"dossier nul", url.Values{"q": {"réunion"}, "dossier": {"a\x00b"}}, 400, ""},
	} {
		t.Run(c.nom, func(t *testing.T) {
			r := appel("GET", "/api/recherche?"+c.params.Encode(), "")
			if r.code != c.code {
				t.Fatalf("code %d, attendu %d : %s", r.code, c.code, r.corps)
			}
			if c.code != 200 {
				if strings.Contains(string(r.corps), "/etc") || strings.Contains(string(r.corps), "../") {
					t.Errorf("le message recopie le chemin : %s", r.corps)
				}
				return
			}
			var v rep
			if err := json.Unmarshal(r.corps, &v); err != nil {
				t.Fatal(err)
			}
			var chemins []string
			for _, x := range v.Resultats {
				chemins = append(chemins, x.Chemin)
				if x.Modifie == nil {
					t.Fatalf("modifie absent : %s", r.corps)
				}
				if _, err := time.Parse(time.RFC3339, *x.Modifie); err != nil {
					t.Errorf("modifie %q : %v", *x.Modifie, err)
				}
				if c.params.Get("q") == "" && len(x.Extraits) != 0 {
					t.Errorf("extraits inattendus : %s", r.corps)
				}
			}
			if got := strings.Join(chemins, ","); got != c.attendus {
				t.Errorf("obtenus %s, attendus %s", got, c.attendus)
			}
		})
	}
}
