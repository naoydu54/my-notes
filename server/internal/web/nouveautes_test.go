package web

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestNouvellesRoutesExigentSessionEtOrigine(t *testing.T) {
	_, h, dir := nouveauServeurAvecNotes(t, false, nil, map[string]string{"a.md": "secret", ".trash/t.md": "t"})
	routes := []struct{ methode, chemin, corps string }{
		{"GET", "/api/liens/entrants?chemin=a.md", ""},
		{"GET", "/api/corbeille", ""},
		{"POST", "/api/corbeille/restaurer", `{"chemin":".trash/t.md"}`},
		{"GET", "/api/preferences", ""},
		{"PUT", "/api/preferences", `{"preferences":{},"version":""}`},
	}
	for _, rt := range routes {
		if w := requete(h, rt.methode, rt.chemin, rt.corps, nil); w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s sans session : %d", rt.methode, rt.chemin, w.Code)
		}
	}
	w := requete(h, "POST", "/api/connexion", corpsConnexion("moi", "secret très long", ""), nil)
	c := cookieSession(t, w)
	for _, rt := range routes {
		if rt.methode == "GET" {
			continue
		}
		w := requete(h, rt.methode, rt.chemin, rt.corps, func(r *http.Request) {
			r.AddCookie(c)
			r.Header.Set("Origin", "https://attaquant.exemple")
		})
		if w.Code != http.StatusForbidden {
			t.Errorf("%s %s mauvaise origine : %d", rt.methode, rt.chemin, w.Code)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "t.md")); err == nil {
		t.Error("restauré malgré la mauvaise origine")
	}
	if _, err := os.Stat(filepath.Join(dir, ".notes-app", "preferences.json")); err == nil {
		t.Error("préférences écrites malgré la mauvaise origine")
	}
}

func TestLiensEntrantsHTTP(t *testing.T) {
	appel, _ := connecte(t, map[string]string{
		"Cible.md": "[[Cible]]", "A/x.md": "[[Cible]] ![[Cible]]", "B/y.md": "[l](../Cible.md)", "C/z.md": "rien",
	})
	cas := []struct {
		chemin string
		code   int
		corps  string
	}{
		{"Cible.md", 200, `[{"chemin":"A/x.md","liens":2},{"chemin":"B/y.md","liens":1}]`},
		{"C/z.md", 200, `[]`},
		{"absent.md", 404, ""},
		{"../x.md", 400, ""},
		{"", 400, ""},
	}
	for _, c := range cas {
		r := appel("GET", "/api/liens/entrants?chemin="+q(c.chemin), "")
		if r.code != c.code || (c.corps != "" && strings.TrimSpace(string(r.corps)) != c.corps) {
			t.Errorf("%q : %d %s", c.chemin, r.code, r.corps)
		}
	}
}

func TestCorbeilleHTTP(t *testing.T) {
	appel, dir := connecte(t, map[string]string{"A/n.md": "un", "b.md": "b"})
	if r := appel("GET", "/api/corbeille", ""); r.code != 200 || strings.TrimSpace(string(r.corps)) != "[]" {
		t.Fatalf("corbeille vide : %d %s", r.code, r.corps)
	}
	// Route existante inchangée.
	r := appel("POST", "/api/corbeille", jsonCorps(map[string]string{"chemin": "A/n.md"}))
	if r.code != 200 || r.json(t)["chemin"] != ".trash/A/n.md" {
		t.Fatalf("mise à la corbeille : %d %s", r.code, r.corps)
	}
	r = appel("GET", "/api/corbeille", "")
	var liste []map[string]any
	if err := json.Unmarshal(r.corps, &liste); err != nil || len(liste) != 1 {
		t.Fatalf("liste : %s", r.corps)
	}
	e := liste[0]
	if e["chemin"] != ".trash/A/n.md" || e["origine"] != "A/n.md" || e["type"] != "fichier" || e["taille"] != 2.0 || e["modifie"] == "" {
		t.Errorf("élément : %v", e)
	}
	// Origine occupée : 409, rien d'écrasé.
	_ = os.WriteFile(filepath.Join(dir, "A", "n.md"), []byte("nouveau"), 0o644)
	r = appel("POST", "/api/corbeille/restaurer", jsonCorps(map[string]string{"chemin": ".trash/A/n.md"}))
	if r.code != http.StatusConflict || !strings.Contains(r.json(t)["erreur"].(string), "existe déjà") {
		t.Errorf("conflit : %d %s", r.code, r.corps)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "A", "n.md")); string(b) != "nouveau" {
		t.Error("fichier écrasé")
	}
	_ = os.Remove(filepath.Join(dir, "A", "n.md"))
	r = appel("POST", "/api/corbeille/restaurer", jsonCorps(map[string]string{"chemin": ".trash/A/n.md"}))
	if r.code != 200 || r.json(t)["chemin"] != "A/n.md" {
		t.Errorf("restauration : %d %s", r.code, r.corps)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "A", "n.md")); string(b) != "un" {
		t.Error("contenu restauré incorrect")
	}
	for _, c := range []struct {
		chemin string
		code   int
	}{{"b.md", 400}, {".trash/../b.md", 400}, {"/etc/passwd", 400}, {".trash/absent.md", 404}, {".trash", 400}} {
		r := appel("POST", "/api/corbeille/restaurer", jsonCorps(map[string]string{"chemin": c.chemin}))
		if r.code != c.code {
			t.Errorf("restaurer %q : %d %s", c.chemin, r.code, r.corps)
		}
	}
	if r := appel("POST", "/api/corbeille/restaurer", `{"chemin":".trash/x","autre":1}`); r.code != 400 {
		t.Errorf("champ inconnu : %d", r.code)
	}
}

func TestPreferencesHTTP(t *testing.T) {
	appel, dir := connecte(t, map[string]string{"A/n.md": "n", "b.md": "b"})
	r := appel("GET", "/api/preferences", "")
	if r.code != 200 || strings.TrimSpace(string(r.corps)) != `{"preferences":{"ordre":{},"favoris":[]},"version":""}` {
		t.Fatalf("absentes : %d %s", r.code, r.corps)
	}
	prefs := map[string]any{"ordre": map[string]any{"": []string{"b.md", "A"}}, "favoris": []string{"A/n.md"}}
	r = appel("PUT", "/api/preferences", jsonCorps(map[string]any{"preferences": prefs, "version": ""}))
	if r.code != 200 {
		t.Fatalf("écriture : %d %s", r.code, r.corps)
	}
	v1 := r.json(t)["version"].(string)
	m := appel("GET", "/api/preferences", "").json(t)
	if m["version"] != v1 || !reflect.DeepEqual(m["preferences"].(map[string]any)["favoris"], []any{"A/n.md"}) {
		t.Errorf("relecture : %v", m)
	}
	// Conflit : version périmée → état actuel renvoyé.
	r = appel("PUT", "/api/preferences", jsonCorps(map[string]any{"preferences": map[string]any{}, "version": ""}))
	m = r.json(t)
	if r.code != http.StatusConflict || m["conflit"] != true || m["version"] != v1 || m["erreur"] == "" ||
		!reflect.DeepEqual(m["preferences"].(map[string]any)["favoris"], []any{"A/n.md"}) {
		t.Errorf("conflit : %d %v", r.code, m)
	}
	cas := []struct {
		nom, corps string
		code       int
	}{
		{"clé inconnue", `{"preferences":{"autre":1},"version":"` + v1 + `"}`, 400},
		{"chemin absolu", `{"preferences":{"favoris":["/etc/passwd"]},"version":"` + v1 + `"}`, 400},
		{"remontée", `{"preferences":{"ordre":{"../x":[]}},"version":"` + v1 + `"}`, 400},
		{"nom avec /", `{"preferences":{"ordre":{"":["a/b"]}},"version":"` + v1 + `"}`, 400},
		{"UTF-8 invalide", "{\"preferences\":{\"favoris\":[\"\xff\"]},\"version\":\"" + v1 + "\"}", 400},
		{"version manquante", `{"preferences":{}}`, 400},
		{"preferences manquantes", `{"version":""}`, 400},
		{"preferences nulles", `{"preferences":null,"version":"` + v1 + `"}`, 400},
		{"champ inconnu", `{"preferences":{},"version":"` + v1 + `","x":1}`, 400},
		{"JSON mal formé", `{"preferences":{`, 400},
		{"trop gros", `{"preferences":{"favoris":["` + strings.Repeat("a", 300<<10) + `"]},"version":"` + v1 + `"}`, 413},
	}
	for _, c := range cas {
		if r := appel("PUT", "/api/preferences", c.corps); r.code != c.code {
			t.Errorf("%s : %d %s", c.nom, r.code, r.corps)
		}
	}
	if m := appel("GET", "/api/preferences", "").json(t); m["version"] != v1 {
		t.Error("préférences modifiées par une requête refusée")
	}
	// Suivi d'un renommage par le serveur.
	if r := appel("POST", "/api/deplacer", jsonCorps(map[string]any{"de": "A", "vers": "Z"})); r.code != 200 {
		t.Fatalf("déplacement : %d %s", r.code, r.corps)
	}
	p := appel("GET", "/api/preferences", "").json(t)["preferences"].(map[string]any)
	if !reflect.DeepEqual(p["favoris"], []any{"Z/n.md"}) || !reflect.DeepEqual(p["ordre"].(map[string]any)[""], []any{"b.md", "Z"}) {
		t.Errorf("après déplacement : %v", p)
	}
	// Dossier caché : absent de l'arbre et de la liste des fichiers.
	if strings.Contains(string(appel("GET", "/api/arbre", "").corps), ".notes-app") ||
		strings.Contains(string(appel("GET", "/api/fichiers", "").corps), ".notes-app") {
		t.Error(".notes-app visible")
	}
	if _, err := os.Stat(filepath.Join(dir, ".notes-app", "preferences.json")); err != nil {
		t.Error("fichier de préférences absent")
	}
}
