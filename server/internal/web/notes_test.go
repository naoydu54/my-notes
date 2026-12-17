package web

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// connecte prépare un serveur avec des notes et renvoie une fonction de requête
// authentifiée.
func connecte(t *testing.T, notes map[string]string) (func(methode, chemin, corps string) *httpRep, string) {
	t.Helper()
	_, h, dir := nouveauServeurAvecNotes(t, false, nil, notes)
	w := requete(h, "POST", "/api/connexion", corpsConnexion("moi", "secret très long", ""), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("connexion : %d", w.Code)
	}
	c := cookieSession(t, w)
	return func(methode, chemin, corps string) *httpRep {
		w := requete(h, methode, chemin, corps, func(r *http.Request) { r.AddCookie(c) })
		return &httpRep{code: w.Code, corps: w.Body.Bytes(), entetes: w.Header()}
	}, dir
}

type httpRep struct {
	code    int
	corps   []byte
	entetes http.Header
}

func (r *httpRep) json(t *testing.T) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(r.corps, &m); err != nil {
		t.Fatalf("JSON invalide (%d) : %s", r.code, r.corps)
	}
	return m
}

func jsonCorps(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func q(chemin string) string { return url.QueryEscape(chemin) }

func TestRoutesNotesExigentSession(t *testing.T) {
	_, h, _ := nouveauServeurAvecNotes(t, false, nil, map[string]string{"a.md": "secret"})
	routes := []struct{ methode, chemin, corps string }{
		{"GET", "/api/arbre", ""},
		{"GET", "/api/fichier?chemin=a.md", ""},
		{"PUT", "/api/fichier", `{"chemin":"a.md","contenu":"x","versionAttendue":""}`},
		{"GET", "/api/brut?chemin=a.md", ""},
		{"POST", "/api/dossier", `{"chemin":"d"}`},
		{"POST", "/api/deplacer", `{"de":"a.md","vers":"b.md"}`},
		{"POST", "/api/corbeille", `{"chemin":"a.md"}`},
		{"GET", "/api/recherche?q=secret", ""},
		{"GET", "/api/liens/resoudre?cible=a", ""},
	}
	for _, rt := range routes {
		w := requete(h, rt.methode, rt.chemin, rt.corps, nil)
		if w.Code != http.StatusUnauthorized || strings.Contains(w.Body.String(), "secret\"") {
			t.Errorf("%s %s sans session : %d", rt.methode, rt.chemin, w.Code)
		}
	}
}

func TestRoutesNotesExigentOrigine(t *testing.T) {
	_, h, dir := nouveauServeurAvecNotes(t, false, nil, map[string]string{"a.md": "x"})
	w := requete(h, "POST", "/api/connexion", corpsConnexion("moi", "secret très long", ""), nil)
	c := cookieSession(t, w)
	for _, rt := range []struct{ methode, chemin, corps string }{
		{"PUT", "/api/fichier", `{"chemin":"b.md","contenu":"x","versionAttendue":""}`},
		{"POST", "/api/dossier", `{"chemin":"d"}`},
		{"POST", "/api/deplacer", `{"de":"a.md","vers":"c.md"}`},
		{"POST", "/api/corbeille", `{"chemin":"a.md"}`},
	} {
		w := requete(h, rt.methode, rt.chemin, rt.corps, func(r *http.Request) {
			r.AddCookie(c)
			r.Header.Set("Origin", "https://attaquant.exemple")
		})
		if w.Code != http.StatusForbidden {
			t.Errorf("%s %s mauvaise origine : %d", rt.methode, rt.chemin, w.Code)
		}
	}
	// (.notes-app/connexions.json : historique des connexions, écrit par la connexion.)
	entrees, _ := os.ReadDir(dir)
	n := 0
	for _, e := range entrees {
		if e.Name() != ".notes-app" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("le dossier a été modifié : %d entrées", n)
	}
}

func TestLectureEcritureHTTP(t *testing.T) {
	original := "\xef\xbb\xbf# Titre\r\n\r\nligne «é» \"guillemets\" \\ \t\r\n"
	appel, dir := connecte(t, map[string]string{"Dossier été/Ma note (1).md": original, "bin.md": "\xff\xfe\x00"})
	complet := filepath.Join(dir, "Dossier été", "Ma note (1).md")
	t0 := time.Date(2021, 5, 6, 7, 8, 9, 0, time.UTC)
	_ = os.Chtimes(complet, t0, t0)

	r := appel("GET", "/api/fichier?chemin="+q("Dossier été/Ma note (1).md"), "")
	if r.code != 200 {
		t.Fatalf("lecture : %d %s", r.code, r.corps)
	}
	m := r.json(t)
	if m["contenu"] != original || m["modifiable"] != true || m["chemin"] != "Dossier été/Ma note (1).md" {
		t.Fatalf("lecture : %v", m)
	}
	version := m["version"].(string)
	if info, _ := os.Stat(complet); !info.ModTime().Equal(t0) {
		t.Error("la lecture a modifié la date")
	}

	// Aller-retour exact (CRLF + BOM) via JSON.
	modifie := original + "ajout\r\n"
	r = appel("PUT", "/api/fichier", jsonCorps(map[string]string{
		"chemin": "Dossier été/Ma note (1).md", "contenu": modifie, "versionAttendue": version}))
	if r.code != 200 {
		t.Fatalf("écriture : %d %s", r.code, r.corps)
	}
	nouvelle := r.json(t)["version"].(string)
	if b, _ := os.ReadFile(complet); string(b) != modifie {
		t.Errorf("octets écrits : %q", b)
	}

	// Conflit : ancienne version.
	r = appel("PUT", "/api/fichier", jsonCorps(map[string]string{
		"chemin": "Dossier été/Ma note (1).md", "contenu": "écrase", "versionAttendue": version}))
	m = r.json(t)
	if r.code != http.StatusConflict || m["conflit"] != true || m["versionActuelle"] != nouvelle || m["erreur"] == "" {
		t.Errorf("conflit : %d %v", r.code, m)
	}
	// Création sur un fichier existant.
	r = appel("PUT", "/api/fichier", jsonCorps(map[string]string{
		"chemin": "Dossier été/Ma note (1).md", "contenu": "x", "versionAttendue": ""}))
	if r.code != http.StatusConflict || r.json(t)["conflit"] == true {
		t.Errorf("création existante : %d %s", r.code, r.corps)
	}
	// Fichier disparu.
	r = appel("PUT", "/api/fichier", jsonCorps(map[string]string{"chemin": "absent.md", "contenu": "x", "versionAttendue": version}))
	if r.code != http.StatusNotFound {
		t.Errorf("disparu : %d", r.code)
	}
	// Création.
	r = appel("PUT", "/api/fichier", jsonCorps(map[string]string{"chemin": "Nouveau/n.md", "contenu": "x", "versionAttendue": ""}))
	if r.code != 200 {
		t.Errorf("création : %d %s", r.code, r.corps)
	}
	// Non UTF-8 : lisible mais non modifiable.
	m = appel("GET", "/api/fichier?chemin=bin.md", "").json(t)
	if m["modifiable"] != false || m["contenu"] != "" {
		t.Errorf("non UTF-8 : %v", m)
	}
	// Absent, dossier.
	if r := appel("GET", "/api/fichier?chemin=absent.md", ""); r.code != 404 {
		t.Errorf("absent : %d", r.code)
	}
	if r := appel("GET", "/api/fichier?chemin="+q("Dossier été"), ""); r.code != 400 {
		t.Errorf("dossier : %d", r.code)
	}
}

func TestCheminsPiegesHTTP(t *testing.T) {
	exterieur := t.TempDir()
	_ = os.WriteFile(filepath.Join(exterieur, "secret.md"), []byte("SECRET"), 0o644)
	appel, dir := connecte(t, map[string]string{"a.md": "x", ".trash/t.md": "t"})
	if err := os.Symlink(filepath.Join(exterieur, "secret.md"), filepath.Join(dir, "lien.md")); err != nil {
		t.Skip(err)
	}
	_ = os.Symlink(exterieur, filepath.Join(dir, "lienDossier"))
	_ = os.Symlink(filepath.Join(dir, "a.md"), filepath.Join(dir, "interne.md"))

	for _, c := range []string{"../a.md", "/etc/passwd", "a/../../x", `..\x`, "a\x00.md", ".trash/t.md", "",
		"lien.md", "lienDossier/secret.md", "lienDossier/absent.md", "interne.md", exterieur + "/secret.md"} {
		for _, r := range []*httpRep{
			appel("GET", "/api/fichier?chemin="+q(c), ""),
			appel("GET", "/api/brut?chemin="+q(c), ""),
			appel("PUT", "/api/fichier", jsonCorps(map[string]string{"chemin": c, "contenu": "PIRATE", "versionAttendue": ""})),
			appel("POST", "/api/corbeille", jsonCorps(map[string]string{"chemin": c})),
			appel("POST", "/api/deplacer", jsonCorps(map[string]any{"de": "a.md", "vers": c})),
		} {
			if r.code != 400 && r.code != 403 && r.code != 409 {
				t.Errorf("%q accepté : %d %s", c, r.code, r.corps)
			}
			corps := string(r.corps)
			if strings.Contains(corps, "SECRET") || strings.Contains(corps, dir) || strings.Contains(corps, exterieur) {
				t.Errorf("%q : fuite dans la réponse %s", c, corps)
			}
		}
	}
	if b, _ := os.ReadFile(filepath.Join(exterieur, "secret.md")); string(b) != "SECRET" {
		t.Error("fichier extérieur modifié")
	}
	// Mêmes réponses pour un lien vers un fichier extérieur existant ou absent.
	a := appel("GET", "/api/fichier?chemin=lienDossier/secret.md", "")
	b := appel("GET", "/api/fichier?chemin=lienDossier/absent.md", "")
	if a.code != b.code || string(a.corps) != string(b.corps) {
		t.Error("les réponses révèlent l'existence d'un fichier extérieur")
	}
	// L'arbre ne liste ni liens symboliques ni noms cachés.
	arbre := string(appel("GET", "/api/arbre", "").corps)
	for _, n := range []string{"lien", "interne", ".trash"} {
		if strings.Contains(arbre, n) {
			t.Errorf("arbre contient %q : %s", n, arbre)
		}
	}
}

func TestLimiteCorpsEcriture(t *testing.T) {
	appel, dir := connecte(t, nil)
	deuxMio := strings.Repeat("a", 2<<20)
	r := appel("PUT", "/api/fichier", jsonCorps(map[string]string{"chemin": "gros.md", "contenu": deuxMio, "versionAttendue": ""}))
	if r.code != 200 {
		t.Fatalf("PUT de 2 Mio refusé : %d %s", r.code, r.corps)
	}
	if info, _ := os.Stat(filepath.Join(dir, "gros.md")); info == nil || info.Size() != 2<<20 {
		t.Error("taille écrite")
	}
	// Les autres routes gardent la limite de 1 Mio.
	r = appel("POST", "/api/dossier", `{"chemin":"`+deuxMio+`"}`)
	if r.code != http.StatusRequestEntityTooLarge {
		t.Errorf("POST de 2 Mio : %d", r.code)
	}
	// Contenu de plus de 10 Mio refusé.
	r = appel("PUT", "/api/fichier", jsonCorps(map[string]string{"chemin": "trop.md", "contenu": strings.Repeat("a", 10<<20+1), "versionAttendue": ""}))
	if r.code != http.StatusRequestEntityTooLarge {
		t.Errorf("contenu > 10 Mio : %d", r.code)
	}
	// Corps au-delà de la limite de la route.
	r = appel("PUT", "/api/fichier", `{"chemin":"x.md","contenu":"`+strings.Repeat("a", tailleMaxCorpsNote)+`","versionAttendue":""}`)
	if r.code != http.StatusRequestEntityTooLarge {
		t.Errorf("corps trop gros : %d", r.code)
	}
	if _, err := os.Stat(filepath.Join(dir, "trop.md")); err == nil {
		t.Error("fichier trop gros écrit")
	}
}

func TestBrutHTTP(t *testing.T) {
	appel, _ := connecte(t, map[string]string{
		"img/dessin.svg":  `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`,
		"doc.pdf":         "%PDF-1.4",
		"page.html":       "<script>alert(1)</script>",
		"Données été.bin": "\x00\x01",
	})
	r := appel("GET", "/api/brut?chemin="+q("img/dessin.svg"), "")
	if r.code != 200 || r.entetes.Get("Content-Type") != "image/svg+xml" ||
		r.entetes.Get("Content-Security-Policy") != politiqueBrut || r.entetes.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("svg : %d %v", r.code, r.entetes)
	}
	if r := appel("GET", "/api/brut?chemin=doc.pdf", ""); r.entetes.Get("Content-Type") != "application/pdf" ||
		!strings.HasPrefix(r.entetes.Get("Content-Disposition"), "attachment") || r.entetes.Get("Content-Security-Policy") != politiqueBrut {
		t.Errorf("pdf : %v", r.entetes)
	}
	if !strings.Contains(politiqueBrut, "frame-ancestors 'self'") {
		t.Error("CSP des fichiers bruts sans frame-ancestors")
	}
	r = appel("GET", "/api/brut?chemin=page.html", "")
	if r.entetes.Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(r.entetes.Get("Content-Disposition"), "attachment") ||
		r.entetes.Get("Content-Security-Policy") != politiqueBrut {
		t.Errorf("html : %v", r.entetes)
	}
	r = appel("GET", "/api/brut?chemin="+q("Données été.bin"), "")
	if r.code != 200 || string(r.corps) != "\x00\x01" || !strings.Contains(r.entetes.Get("Content-Disposition"), "filename*=utf-8''Donn%C3%A9es") {
		t.Errorf("nom accentué : %d %v", r.code, r.entetes)
	}
}

func TestDossierDeplacementCorbeilleHTTP(t *testing.T) {
	appel, dir := connecte(t, map[string]string{
		"Cible.md":  "c",
		"Source.md": "[[Cible|alias]] `[[Cible]]` [[Cible#T]]",
	})
	r := appel("POST", "/api/dossier", `{"chemin":"Rangé/Sous"}`)
	if r.code != http.StatusCreated || r.json(t)["chemin"] != "Rangé/Sous" {
		t.Errorf("dossier : %d %s", r.code, r.corps)
	}
	if r := appel("POST", "/api/dossier", `{"chemin":"Rangé/Sous"}`); r.code != http.StatusConflict {
		t.Errorf("dossier existant : %d", r.code)
	}

	r = appel("POST", "/api/deplacer", `{"de":"Cible.md","vers":"Rangé/Sous/Nouvelle.md","majLiens":true,"simulation":true}`)
	if r.code != 200 || !strings.Contains(string(r.corps), `"fichiersModifies":[{"chemin":"Source.md","liens":2}]`) {
		t.Errorf("simulation : %d %s", r.code, r.corps)
	}
	r = appel("POST", "/api/deplacer", `{"de":"Cible.md","vers":"Rangé/Sous/Nouvelle.md","majLiens":true,"simulation":false}`)
	if r.code != 200 || !strings.Contains(string(r.corps), `"fichiersModifies":[{"chemin":"Source.md","liens":2}]`) {
		t.Errorf("déplacement : %d %s", r.code, r.corps)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "Source.md")); string(b) != "[[Nouvelle|alias]] `[[Cible]]` [[Nouvelle#T]]" {
		t.Errorf("liens : %q", b)
	}
	if r := appel("POST", "/api/deplacer", `{"de":"Source.md","vers":"Rangé/Sous/Nouvelle.md","majLiens":false,"simulation":false}`); r.code != http.StatusConflict {
		t.Errorf("cible existante : %d", r.code)
	}
	r = appel("POST", "/api/deplacer", `{"de":"Source.md","vers":"S.md","majLiens":false,"simulation":false}`)
	if r.code != 200 || !strings.Contains(string(r.corps), `"fichiersModifies":[]`) {
		t.Errorf("sans liens : %d %s", r.code, r.corps)
	}

	r = appel("POST", "/api/corbeille", `{"chemin":"S.md"}`)
	if r.code != 200 || r.json(t)["chemin"] != ".trash/S.md" {
		t.Errorf("corbeille : %d %s", r.code, r.corps)
	}
	if r := appel("POST", "/api/corbeille", `{"chemin":"S.md"}`); r.code != 404 {
		t.Errorf("corbeille absent : %d", r.code)
	}
	if r := appel("POST", "/api/corbeille", `{"chemin":"x","inconnu":1}`); r.code != 400 {
		t.Errorf("champ inconnu : %d", r.code)
	}
}

func TestArbreRechercheResolutionHTTP(t *testing.T) {
	appel, _ := connecte(t, map[string]string{
		"Été/Réunion.md": "x",
		"b.md":           "compte rendu de la REUNION\r\n",
	})
	r := appel("GET", "/api/arbre", "")
	want := `{"racine":{"nom":"","chemin":"","type":"dossier","enfants":[{"nom":"Été","chemin":"Été","type":"dossier","enfants":[{"nom":"Réunion.md","chemin":"Été/Réunion.md","type":"fichier"}]},{"nom":"b.md","chemin":"b.md","type":"fichier"}]}}`
	if strings.TrimSpace(string(r.corps)) != want {
		t.Errorf("arbre : %s", r.corps)
	}

	r = appel("GET", "/api/recherche?q="+q("réunion"), "")
	var rep struct {
		Resultats []struct {
			Chemin   string
			Nom      string
			Extraits []struct {
				Ligne int
				Texte string
			}
		}
	}
	_ = json.Unmarshal(r.corps, &rep)
	if r.code != 200 || len(rep.Resultats) != 2 || rep.Resultats[0].Chemin != "Été/Réunion.md" ||
		rep.Resultats[1].Extraits[0].Texte != "compte rendu de la REUNION" || rep.Resultats[1].Extraits[0].Ligne != 1 {
		t.Errorf("recherche : %d %s", r.code, r.corps)
	}
	if r := appel("GET", "/api/recherche?q=a", ""); r.code != 400 {
		t.Errorf("recherche courte : %d", r.code)
	}
	if r := appel("GET", "/api/recherche?q=introuvable", ""); string(r.corps) != "{\"resultats\":[]}\n" {
		t.Errorf("aucun résultat : %s", r.corps)
	}

	if r := appel("GET", "/api/liens/resoudre?cible="+q("réunion#Titre")+"&depuis=b.md", ""); r.json(t)["chemin"] != "Été/Réunion.md" {
		t.Errorf("résolution : %s", r.corps)
	}
	if r := appel("GET", "/api/liens/resoudre?cible=absent&depuis=b.md", ""); string(r.corps) != "{\"chemin\":null}\n" {
		t.Errorf("non résolu : %s", r.corps)
	}
	if r := appel("GET", "/api/liens/resoudre?cible=x&depuis=../b.md", ""); r.code != 400 {
		t.Errorf("depuis invalide : %d", r.code)
	}
}

func TestNomInterditEtChampsDeplacementHTTP(t *testing.T) {
	appel, _ := connecte(t, map[string]string{"a.md": "x", "bin.md": "\xff[[a]]", "n.md": "[[a]]"})
	for _, r := range []*httpRep{
		appel("PUT", "/api/fichier", jsonCorps(map[string]string{"chemin": "a#b.md", "contenu": "x", "versionAttendue": ""})),
		appel("POST", "/api/dossier", `{"chemin":"x|y"}`),
		appel("POST", "/api/deplacer", `{"de":"a.md","vers":"[a].md","majLiens":true,"simulation":true}`),
	} {
		if r.code != 400 || !strings.Contains(r.json(t)["erreur"].(string), "# | [ ] ^ ` < >") {
			t.Errorf("nom interdit : %d %s", r.code, r.corps)
		}
	}
	r := appel("POST", "/api/deplacer", `{"de":"a.md","vers":"b.md","majLiens":true,"simulation":true}`)
	want := `{"echecs":[],"fichiersModifies":[{"chemin":"n.md","liens":1}],"nonAnalysees":["bin.md"]}`
	if strings.TrimSpace(string(r.corps)) != want {
		t.Errorf("champs : %s", r.corps)
	}
}

// Les écritures volumineuses (> 1 Mio) sont limitées à 2 simultanées : au-delà,
// attente bornée puis 503 ; les petites écritures ne sont pas concernées.
func TestEcrituresVolumineusesLimitees(t *testing.T) {
	s, h, dir := nouveauServeurAvecNotes(t, false, nil, nil)
	w := requete(h, "POST", "/api/connexion", corpsConnexion("moi", "secret très long", ""), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("connexion : %d", w.Code)
	}
	c := cookieSession(t, w)
	appel := func(chemin, contenu string) *httpRep {
		w := requete(h, "PUT", "/api/fichier", jsonCorps(map[string]string{"chemin": chemin, "contenu": contenu, "versionAttendue": ""}),
			func(r *http.Request) { r.AddCookie(c) })
		return &httpRep{code: w.Code, corps: w.Body.Bytes(), entetes: w.Header()}
	}
	s.attenteEcriture = 50 * time.Millisecond
	gros := strings.Repeat("a", 2<<20)

	// Deux écritures volumineuses déjà en cours.
	s.placesEcriture <- struct{}{}
	s.placesEcriture <- struct{}{}
	r := appel("gros.md", gros)
	if r.code != http.StatusServiceUnavailable || r.entetes.Get("Retry-After") == "" ||
		!strings.Contains(string(r.corps), "réessayez") {
		t.Fatalf("écriture volumineuse sans place : %d %s", r.code, r.corps)
	}
	if _, err := os.Stat(filepath.Join(dir, "gros.md")); err == nil {
		t.Error("fichier écrit malgré le refus")
	}
	if r := appel("petit.md", "x"); r.code != http.StatusOK {
		t.Errorf("petite écriture bloquée : %d %s", r.code, r.corps)
	}

	// Une place se libère pendant l'attente : l'écriture passe.
	<-s.placesEcriture
	s.attenteEcriture = 5 * time.Second
	if r := appel("gros.md", gros); r.code != http.StatusOK {
		t.Fatalf("écriture volumineuse avec une place libre : %d %s", r.code, r.corps)
	}
	if len(s.placesEcriture) != 1 {
		t.Errorf("place non rendue : %d occupées", len(s.placesEcriture))
	}
}

// Recette 3 : les lectures volumineuses (> 1 Mio) sont aussi limitées
// (30 lectures parallèles d'une note de 4 Mio dépassaient 250 Mo) ; les
// petites lectures ne sont pas concernées et la place est rendue.
func TestLecturesVolumineusesLimitees(t *testing.T) {
	s, h, dir := nouveauServeurAvecNotes(t, false, nil, nil)
	if err := os.WriteFile(filepath.Join(dir, "gros.md"), []byte(strings.Repeat("a", 2<<20)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "petit.md"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	w := requete(h, "POST", "/api/connexion", corpsConnexion("moi", "secret très long", ""), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("connexion : %d", w.Code)
	}
	c := cookieSession(t, w)
	lire := func(chemin string) int {
		return requete(h, "GET", "/api/fichier?chemin="+chemin, "", func(r *http.Request) { r.AddCookie(c) }).Code
	}
	s.attenteEcriture = 50 * time.Millisecond
	for range placesLecturesVolumineuses {
		s.placesLecture <- struct{}{}
	}
	if code := lire("gros.md"); code != http.StatusServiceUnavailable {
		t.Errorf("lecture volumineuse sans place : %d", code)
	}
	if code := lire("petit.md"); code != http.StatusOK {
		t.Errorf("petite lecture bloquée : %d", code)
	}
	if code := lire("absent.md"); code != http.StatusNotFound {
		t.Errorf("note absente : %d", code)
	}
	<-s.placesLecture
	if code := lire("gros.md"); code != http.StatusOK {
		t.Errorf("lecture volumineuse avec une place libre : %d", code)
	}
	if len(s.placesLecture) != placesLecturesVolumineuses-1 {
		t.Errorf("place non rendue : %d occupées", len(s.placesLecture))
	}
}
