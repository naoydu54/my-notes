package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"notes-app/server/internal/fichiers"
)

// Corrections de la deuxième recette (serveur).

// Un corps JSON suivi d'autres données (deuxième objet, texte) est refusé :
// avant, seul le premier objet était lu et la requête exécutée.
func TestCorpsJSONSuiviDeDonneesRefuse(t *testing.T) {
	req, dir := connecte(t, nil)
	for _, corps := range []string{
		`{"chemin":"a.md","contenu":"x","versionAttendue":""}{"chemin":"b.md"}`,
		`{"chemin":"a.md","contenu":"x","versionAttendue":""} x`,
		`{"chemin":"a.md","contenu":"x","versionAttendue":""}}`,
	} {
		if r := req("PUT", "/api/fichier", corps); r.code != http.StatusBadRequest {
			t.Errorf("%q : code %d, attendu 400", corps, r.code)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "a.md")); !os.IsNotExist(err) {
		t.Fatalf("a.md ne doit pas avoir été créé (err=%v)", err)
	}
	// Des blancs après l'objet restent admis.
	if r := req("PUT", "/api/fichier", `{"chemin":"a.md","contenu":"x","versionAttendue":""}`+" \n"); r.code != http.StatusOK {
		t.Fatalf("blancs finaux : code %d (%s)", r.code, r.corps)
	}
}

func TestConnexionCorpsSuiviDeDonneesOuTropGros(t *testing.T) {
	_, h := nouveauServeur(t, false, nil)
	w := requete(h, "POST", "/api/connexion", corpsConnexion("moi", "secret très long", "")+`{"x":1}`, nil)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("données après l'objet : code %d, attendu 400", w.Code)
	}
	w = requete(h, "POST", "/api/connexion", corpsConnexion("moi", strings.Repeat("x", 5000), ""), nil)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("corps de 5 Kio : code %d, attendu 413", w.Code)
	}
}

// Une taille annoncée supérieure à la limite est refusée sans lire le corps.
func TestTailleAnnonceeTropGrandeRefuseeTot(t *testing.T) {
	_, h, _ := nouveauServeurAvecNotes(t, false, nil, nil)
	lecteur := &lecteurCompte{}
	r := requeteBrute(h, "POST", "/api/dossier", lecteur, tailleMaxCorpsDefaut+1)
	if r.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("code %d, attendu 413", r.Code)
	}
	if lecteur.lus != 0 {
		t.Fatalf("%d octets lus avant le refus", lecteur.lus)
	}
	w := requete(h, "POST", "/api/connexion", corpsConnexion("moi", "secret très long", ""), nil)
	session := cookieSession(t, w)
	lecteur = &lecteurCompte{}
	r = requeteBrute(h, "PUT", "/api/fichier", lecteur, tailleMaxCorpsNote+1, session)
	if r.Code != http.StatusRequestEntityTooLarge || lecteur.lus != 0 {
		t.Fatalf("PUT /api/fichier : code %d, %d octets lus", r.Code, lecteur.lus)
	}
	lecteur = &lecteurCompte{}
	r = requeteBrute(h, "POST", "/mcp", lecteur, tailleMaxCorpsDefaut+1)
	if r.Code != http.StatusRequestEntityTooLarge || lecteur.lus != 0 ||
		!strings.Contains(r.Body.String(), "1 Mio") {
		t.Fatalf("/mcp : code %d, %d octets lus, %s", r.Code, lecteur.lus, r.Body)
	}
}

type lecteurCompte struct{ lus int }

func (l *lecteurCompte) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = ' '
	}
	l.lus += len(p)
	return len(p), nil
}

func requeteBrute(h http.Handler, methode, chemin string, corps *lecteurCompte, taille int64, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	r, _ := http.NewRequest(methode, "http://exemple"+chemin, corps)
	r.ContentLength = taille
	r.RemoteAddr = "203.0.113.5:5555"
	r.Header.Set("Origin", origine)
	r.Header.Set("Content-Type", "application/json")
	for _, c := range cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// Noms commençant ou finissant par un espace : refusés à la création, au
// déplacement et pour un dossier (l'interface l'annonçait déjà).
func TestNomAvecEspacesAuxBordsRefuse(t *testing.T) {
	req, dir := connecte(t, map[string]string{"a.md": "a"})
	for _, c := range []string{" note.md", "note.md ", "dossier /n.md", " dossier/n.md", "d/ n.md"} {
		r := req("PUT", "/api/fichier", jsonCorps(map[string]string{"chemin": c, "contenu": "x", "versionAttendue": ""}))
		if r.code != http.StatusBadRequest {
			t.Errorf("création %q : code %d, attendu 400", c, r.code)
		}
	}
	if r := req("POST", "/api/dossier", jsonCorps(map[string]string{"chemin": "d "})); r.code != http.StatusBadRequest {
		t.Errorf("dossier « d  » : code %d", r.code)
	}
	if r := req("POST", "/api/deplacer", jsonCorps(map[string]any{"de": "a.md", "vers": "a.md "})); r.code != http.StatusBadRequest {
		t.Errorf("renommage en « a.md  » : code %d", r.code)
	}
	entrees, _ := os.ReadDir(dir)
	if len(entrees) != 2 || entrees[0].Name() != ".notes-app" || entrees[1].Name() != "a.md" {
		t.Fatalf("seul a.md doit exister : %v", entrees)
	}
	// Message traduit (précision comprise).
	r := req("PUT", "/api/fichier", jsonCorps(map[string]string{"chemin": "x.md ", "contenu": "x", "versionAttendue": ""}))
	if !strings.Contains(string(r.corps), fichiers.PrecisionEspaces) {
		t.Fatalf("précision absente : %s", r.corps)
	}
	verifierTraduit(t, fichiers.PrecisionEspaces)
	// Un espace au milieu reste admis.
	if r := req("PUT", "/api/fichier", jsonCorps(map[string]string{"chemin": "une note.md", "contenu": "x", "versionAttendue": ""})); r.code != http.StatusOK {
		t.Fatalf("« une note.md » : code %d (%s)", r.code, r.corps)
	}
}

// Deux noms qui ne diffèrent que par la normalisation Unicode (NFC / NFD)
// s'afficheraient à l'identique : la création du second est refusée (409),
// comme le faisait déjà le connecteur IA.
func TestCreationFormeUnicodeDoublonRefusee(t *testing.T) {
	nfd := "Café.md"
	nfc := "Café.md"
	req, dir := connecte(t, map[string]string{nfd: "nfd", "Résumé/a.md": "a"})
	if r := req("PUT", "/api/fichier", jsonCorps(map[string]string{"chemin": nfc, "contenu": "x", "versionAttendue": ""})); r.code != http.StatusConflict {
		t.Fatalf("création NFC à côté de NFD : code %d (%s)", r.code, r.corps)
	} else if !strings.Contains(string(r.corps), fichiers.PrecisionFormeUnicode) {
		t.Fatalf("précision absente : %s", r.corps)
	}
	// Dossier parent sous une autre forme.
	if r := req("PUT", "/api/fichier", jsonCorps(map[string]string{"chemin": "Résumé/b.md", "contenu": "x", "versionAttendue": ""})); r.code != http.StatusConflict {
		t.Fatalf("création dans le dossier NFC : code %d", r.code)
	}
	if r := req("POST", "/api/dossier", jsonCorps(map[string]string{"chemin": "Résumé"})); r.code != http.StatusConflict {
		t.Fatalf("dossier NFC : code %d", r.code)
	}
	if r := req("POST", "/api/deplacer", jsonCorps(map[string]any{"de": "Résumé/a.md", "vers": nfc})); r.code != http.StatusConflict {
		t.Fatalf("déplacement vers la forme NFC d'une note existante : code %d", r.code)
	}
	// Changer la forme d'un élément lui-même reste possible (NFD → NFC).
	if r := req("POST", "/api/deplacer", jsonCorps(map[string]any{"de": nfd, "vers": nfc})); r.code != http.StatusOK {
		t.Fatalf("renommage NFD → NFC du même fichier : code %d (%s)", r.code, r.corps)
	}
	if r := req("POST", "/api/deplacer", jsonCorps(map[string]any{"de": "Résumé", "vers": "Résumé"})); r.code != http.StatusOK {
		t.Fatalf("renommage NFD → NFC du dossier : code %d (%s)", r.code, r.corps)
	}
	// Le chemin exact existant (même forme) reste utilisable normalement.
	if r := req("PUT", "/api/fichier", jsonCorps(map[string]string{"chemin": "Résumé/c.md", "contenu": "x", "versionAttendue": ""})); r.code != http.StatusOK {
		t.Fatalf("création dans le dossier existant : code %d (%s)", r.code, r.corps)
	}
	entrees, _ := os.ReadDir(dir)
	noms := []string{}
	for _, e := range entrees {
		noms = append(noms, e.Name())
	}
	if len(noms) != 3 {
		t.Fatalf("contenu inattendu : %q", noms)
	}
	verifierTraduit(t, fichiers.PrecisionFormeUnicode)
}
