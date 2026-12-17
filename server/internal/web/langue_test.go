package web

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"notes-app/server/internal/fichiers"
)

// Chaque entrée du catalogue a ses quatre langues, sans doublon, et la même
// variable « %s » dans chaque traduction.
func TestCatalogueErreursComplet(t *testing.T) {
	vus := map[string]bool{}
	for _, e := range catalogueErreurs {
		if vus[e.fr] {
			t.Errorf("message en double : %q", e.fr)
		}
		vus[e.fr] = true
		n := strings.Count(e.fr, "%s")
		if n > 1 {
			t.Errorf("une seule variable autorisée : %q", e.fr)
		}
		for _, l := range languesConnues {
			m := e.dans(l)
			if strings.TrimSpace(m) == "" {
				t.Errorf("%s manquant pour %q", l, e.fr)
			}
			if strings.Count(m, "%s") != n {
				t.Errorf("%s : variable « %%s » différente pour %q : %q", l, e.fr, m)
			}
		}
	}
}

func TestLangueRequete(t *testing.T) {
	for _, c := range []struct{ xLangue, accept, attendu string }{
		{"", "", "fr"},
		{"en", "", "en"},
		{"es", "de-DE", "es"},
		{"DE", "", "de"},
		{"en-GB", "", "en"},
		{"it", "", "fr"},        // X-Langue inconnue, pas d'Accept-Language
		{"klingon", "de", "de"}, // X-Langue inconnue : Accept-Language
		{"", "de-AT,de;q=0.9", "de"},
		{"", "ja,es;q=0.8,en;q=0.9", "en"}, // meilleure préférence prise en charge
		{"", "nl,it", "fr"},                // aucune langue prise en charge
		{"", "en;q=0", "fr"},               // q=0 : refusée
		{"", "en;q=abc", "fr"},             // q illisible : ignorée
		{"", "*", "fr"},
	} {
		r, _ := http.NewRequest("GET", "/api/x", nil)
		if c.xLangue != "" {
			r.Header.Set("X-Langue", c.xLangue)
		}
		if c.accept != "" {
			r.Header.Set("Accept-Language", c.accept)
		}
		if got := langueRequete(r); got != c.attendu {
			t.Errorf("X-Langue=%q Accept-Language=%q : %q, attendu %q", c.xLangue, c.accept, got, c.attendu)
		}
	}
	if langueRequete(nil) != "fr" {
		t.Error("requête absente : français attendu")
	}
}

func TestTraduireMessage(t *testing.T) {
	for _, c := range []struct{ langue, fr, attendu string }{
		{"en", "Requête invalide.", "Invalid request."},
		{"de", "Requête invalide.", "Ungültige Anfrage."},
		{"fr", "Requête invalide.", "Requête invalide."},
		{"zz", "Requête invalide.", "Requête invalide."}, // langue inconnue : français
		{"en", "Message inconnu.", "Message inconnu."},   // absent du catalogue : tel quel
		{"es", "Trop de tentatives. Réessayez dans 3 min.", "Demasiados intentos. Vuelve a intentarlo en 3 min."},
		{"en", fichiers.ErrDemandeInvalide.Error() + " (nom de la clé manquant)", "Invalid request. (key name missing)"},
		{"en", fichiers.ErrDemandeInvalide.Error() + " (précision inconnue)", fichiers.ErrDemandeInvalide.Error() + " (précision inconnue)"},
		{"de", fichiers.ErrTropDeConnecteurs.Error(), "Ungültige Anfrage. (zu viele Connector-Schlüssel: höchstens 20; widerrufen Sie zuerst einige)"},
		{"en", "Fichier trop volumineux (25 Mo au plus).", "File too large (25 MB at most)."},
		{"en", fichiers.ErrTropGros.Error(), "File too large (10 MiB at most)."},
	} {
		if got := traduireMessage(c.langue, c.fr); got != c.attendu {
			t.Errorf("%s %q : %q, attendu %q", c.langue, c.fr, got, c.attendu)
		}
	}
}

// Les erreurs du service de fichiers renvoyées telles quelles à l'interface
// sont toutes traduites.
func TestErreursFichiersTraduites(t *testing.T) {
	for _, err := range []error{
		fichiers.ErrCheminInvalide, fichiers.ErrIntrouvable, fichiers.ErrExisteDeja, fichiers.ErrTropGros,
		fichiers.ErrEstUnDossier, fichiers.ErrNonPrisEnCharge, fichiers.ErrNomInterdit, fichiers.ErrOccupe,
		fichiers.ErrDemandeInvalide, fichiers.ErrPreferencesInvalides, fichiers.ErrTropGrosPreferences,
		fichiers.ErrTropDeConnecteurs, fichiers.ErrTropDePartages,
		&fichiers.ErreurConflit{}, &fichiers.ErreurConflit{Message: fichiers.MessageNoteChangee},
		&fichiers.ErreurConflitPreferences{},
	} {
		verifierTraduit(t, err.Error())
	}
	verifierTraduit(t, messagePartageInconnu)
}

func verifierTraduit(t *testing.T, fr string) {
	t.Helper()
	for _, l := range languesConnues[1:] {
		if got := traduireMessage(l, fr); got == fr {
			t.Errorf("non traduit en %s : %q", l, fr)
		}
	}
}

// Analyse du code : tout message littéral passé à erreurJSON / texteErreur,
// et toute précision d'erreur du service de fichiers, figure au catalogue.
// Un message ajouté plus tard sans traduction fait échouer ce test.
func TestMessagesDuCodeAuCatalogue(t *testing.T) {
	fset := token.NewFileSet()
	analyser := func(motif string, fonctions map[string]int, enveloppe func(string) string) {
		fichiersGo, _ := filepath.Glob(motif)
		for _, chemin := range fichiersGo {
			if strings.HasSuffix(chemin, "_test.go") {
				continue
			}
			f, err := parser.ParseFile(fset, chemin, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(f, func(n ast.Node) bool {
				appel, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				nom := ""
				switch fn := appel.Fun.(type) {
				case *ast.Ident:
					nom = fn.Name
				case *ast.SelectorExpr:
					if x, ok := fn.X.(*ast.Ident); ok {
						nom = x.Name + "." + fn.Sel.Name
					}
				}
				pos, ok := fonctions[nom]
				if !ok || len(appel.Args) <= pos {
					return true
				}
				arg := appel.Args[pos]
				// fmt.Sprintf("modèle %d", …) : le modèle compte.
				if sp, ok := arg.(*ast.CallExpr); ok && len(sp.Args) > 0 {
					arg = sp.Args[0]
				}
				lit, ok := arg.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				texte, err := strconv.Unquote(lit.Value)
				if err != nil {
					t.Fatal(err)
				}
				if nom == "fmt.Errorf" {
					if !strings.HasPrefix(texte, "%w (") || texte == "%w (%s)" {
						// Erreur interne jamais montrée telle quelle, ou forme
						// générique dont la précision est vérifiée à l'appel.
						return true
					}
					texte = strings.Replace(texte, "%w", fichiers.ErrDemandeInvalide.Error(), 1)
				}
				exemple := strings.NewReplacer("%s", "7", "%d", "7").Replace(enveloppe(texte))
				if nom == "fmt.Errorf" {
					exemple = strings.NewReplacer("%s", "7", "%d", "7").Replace(texte)
				}
				for _, l := range languesConnues[1:] {
					if traduireMessage(l, exemple) == exemple {
						t.Errorf("%s : message absent du catalogue (%s) : %q", fset.Position(lit.Pos()), l, exemple)
						break
					}
				}
				return true
			})
		}
	}
	analyser("*.go", map[string]int{"erreurJSON": 3, "texteErreur": 3}, func(s string) string { return s })
	// Précisions du service de fichiers, présentées « Message. (précision) ».
	base := fichiers.ErrDemandeInvalide.Error()
	analyser(filepath.Join("..", "fichiers", "*.go"), map[string]int{"invalide": 0, "prefsInvalides": 0, "fmt.Errorf": 0},
		func(s string) string { return base + " (" + s + ")" })
}

// De bout en bout : même erreur, langue selon l'en-tête ; code HTTP inchangé.
func TestErreurAPISelonLangue(t *testing.T) {
	_, h := nouveauServeur(t, false, nil)
	for _, c := range []struct{ langue, attendu string }{
		{"", "Ressource inconnue."},
		{"en", "Unknown resource."},
		{"es", "Recurso desconocido."},
		{"de", "Unbekannte Ressource."},
		{"pt", "Ressource inconnue."},
	} {
		w := requete(h, "GET", "/api/inexistante", "", func(r *http.Request) {
			if c.langue != "" {
				r.Header.Set("X-Langue", c.langue)
			}
		})
		var corps map[string]string
		if err := json.Unmarshal(w.Body.Bytes(), &corps); err != nil {
			t.Fatal(err)
		}
		if w.Code != http.StatusNotFound || corps["erreur"] != c.attendu {
			t.Errorf("%q : %d %q", c.langue, w.Code, corps["erreur"])
		}
	}
	// Connexion requise, demandée via Accept-Language.
	w := requete(h, "GET", "/api/arbre", "", func(r *http.Request) { r.Header.Set("Accept-Language", "de-DE,de;q=0.9") })
	if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), "Anmeldung erforderlich.") {
		t.Errorf("Accept-Language : %d %s", w.Code, w.Body.String())
	}
}
