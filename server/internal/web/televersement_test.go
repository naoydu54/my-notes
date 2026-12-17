package web

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// Contenus minimaux portant la bonne signature.
var (
	sigPNG  = "\x89PNG\r\n\x1a\n" + "donnees"
	sigJPEG = "\xff\xd8\xff\xe0" + "donnees"
	sigGIF  = "GIF89a" + "donnees"
	sigWEBP = "RIFF\x10\x00\x00\x00WEBPVP8 "
	sigPDF  = "%PDF-1.7\n"
	sigSVG  = `<svg xmlns="http://www.w3.org/2000/svg"></svg>`
)

type televerseur struct {
	t      *testing.T
	s      *Serveur
	h      http.Handler
	cookie *http.Cookie
	dir    string
}

func nouveauTeleverseur(t *testing.T, notes map[string]string) *televerseur {
	t.Helper()
	s, h, dir := nouveauServeurAvecNotes(t, false, nil, notes)
	w := requete(h, "POST", "/api/connexion", corpsConnexion("moi", "secret très long", ""), nil)
	return &televerseur{t: t, s: s, h: h, cookie: cookieSession(t, w), dir: dir}
}

// envoyer : nom et dossier sont encodés comme par encodeURIComponent ;
// dossier "" = en-tête absent.
func (tv *televerseur) envoyer(nom, dossier string, corps io.Reader, modif func(*http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/api/televerser", corps)
	r.RemoteAddr = "203.0.113.5:5555"
	r.Header.Set("Origin", origine)
	r.Header.Set("Content-Type", "application/octet-stream")
	r.Header.Set("X-Nom-Fichier", url.PathEscape(nom))
	if dossier != "" {
		r.Header.Set("X-Dossier", url.PathEscape(dossier))
	}
	r.AddCookie(tv.cookie)
	if modif != nil {
		modif(r)
	}
	w := httptest.NewRecorder()
	tv.h.ServeHTTP(w, r)
	return w
}

func cheminRepondu(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var rep map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &rep); err != nil {
		t.Fatalf("JSON invalide (%d) : %s", w.Code, w.Body)
	}
	return rep["chemin"]
}

func TestTeleverserTypesAcceptes(t *testing.T) {
	tv := nouveauTeleverseur(t, nil)
	for nom, contenu := range map[string]string{
		"a.png": sigPNG, "b.jpg": sigJPEG, "c.JPEG": sigJPEG, "d.gif": sigGIF, "e.webp": sigWEBP,
		"f.pdf": sigPDF, "g.svg": sigSVG, "h.pdf": "\xef\xbb\xbf%PDF-1.4",
	} {
		w := tv.envoyer(nom, "", strings.NewReader(contenu), nil)
		if w.Code != http.StatusCreated {
			t.Errorf("%s : %d %s", nom, w.Code, w.Body)
			continue
		}
		p := cheminRepondu(t, w)
		if p != "Pièces jointes/"+nom {
			t.Errorf("%s : chemin %q", nom, p)
		}
		if b, _ := os.ReadFile(filepath.Join(tv.dir, filepath.FromSlash(p))); string(b) != contenu {
			t.Errorf("%s : contenu altéré", nom)
		}
	}
}

func TestTeleverserDossierEtCollisions(t *testing.T) {
	tv := nouveauTeleverseur(t, map[string]string{"Été/Photos/Plage été.png": "ancien"})

	// Dossier par défaut créé au premier envoi.
	if _, err := os.Stat(filepath.Join(tv.dir, "Pièces jointes")); err == nil {
		t.Fatal("le dossier par défaut ne doit pas exister avant le premier envoi")
	}
	w := tv.envoyer("Capture d'écran (1).png", "", strings.NewReader(sigPNG), nil)
	if w.Code != 201 || cheminRepondu(t, w) != "Pièces jointes/Capture d'écran (1).png" {
		t.Fatalf("défaut : %d %s", w.Code, w.Body)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type : %q", ct)
	}

	// Dossier explicite (accents), collision → suffixe, original intact.
	for i, attendu := range []string{"Été/Photos/Plage été (2).png", "Été/Photos/Plage été (3).png"} {
		w := tv.envoyer("Plage été.png", "Été/Photos", strings.NewReader(sigPNG+string(rune('a'+i))), nil)
		if w.Code != 201 || cheminRepondu(t, w) != attendu {
			t.Errorf("collision %d : %d %s", i, w.Code, w.Body)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(tv.dir, "Été", "Photos", "Plage été.png")); string(b) != "ancien" {
		t.Error("fichier existant écrasé")
	}

	// Dossier configuré.
	tv.s.cfg.DossierPiecesJointes = "Ressources/Images"
	w = tv.envoyer("x.gif", "", strings.NewReader(sigGIF), nil)
	if w.Code != 201 || cheminRepondu(t, w) != "Ressources/Images/x.gif" {
		t.Errorf("dossier configuré : %d %s", w.Code, w.Body)
	}

	// Le fichier envoyé apparaît dans la liste plate et se résout.
	r := requete(tv.h, "GET", "/api/liens/resoudre?cible="+q("x.gif"), "", func(r *http.Request) { r.AddCookie(tv.cookie) })
	if !strings.Contains(r.Body.String(), "Ressources/Images/x.gif") {
		t.Errorf("résolution après envoi : %s", r.Body)
	}
}

func TestTeleverserRefus(t *testing.T) {
	tv := nouveauTeleverseur(t, map[string]string{"note.md": "x"})
	exterieur := t.TempDir()
	if err := os.Symlink(exterieur, filepath.Join(tv.dir, "lien")); err != nil {
		t.Fatal(err)
	}
	brut := func(entete string) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set("X-Nom-Fichier", entete) }
	}
	cas := []struct {
		nom, dossier, corps string
		modif               func(*http.Request)
		code                int
	}{
		// Extensions hors liste blanche.
		{"x.exe", "", sigPNG, nil, 415},
		{"x.html", "", "<html>", nil, 415},
		{"x.md", "", "texte", nil, 415},
		{"x.png.php", "", sigPNG, nil, 415},
		{"sansextension", "", sigPNG, nil, 415},
		{"x.excalidraw", "", "{}", nil, 415},
		// Signature incohérente avec l'extension.
		{"x.png", "", sigGIF, nil, 415},
		{"x.jpg", "", sigPNG, nil, 415},
		{"x.gif", "", "GIF90a", nil, 415},
		{"x.webp", "", "RIFF\x00\x00\x00\x00WAVE", nil, 415},
		{"x.pdf", "", "<html><script>", nil, 415},
		{"x.png", "", "<svg onload=alert(1)>", nil, 415},
		// Noms piégés.
		{"../x.png", "", sigPNG, nil, 400},
		{"a/b.png", "", sigPNG, nil, 400},
		{".cache.png", "", sigPNG, nil, 400},
		{"x#1.png", "", sigPNG, nil, 400},
		{"x.png", "", sigPNG, brut("%2E%2E%2Fx.png"), 400},
		{"x.png", "", sigPNG, brut("x%00.png"), 400},
		{"x.png", "", sigPNG, brut("x%ZZ.png"), 400},
		{"x.png", "", sigPNG, brut(""), 400},
		// Dossiers piégés.
		{"x.png", "../dehors", sigPNG, nil, 400},
		{"x.png", "/etc", sigPNG, nil, 400},
		{"x.png", ".trash", sigPNG, nil, 400},
		{"x.png", ".obsidian/plugins", sigPNG, nil, 400},
		{"x.png", "a/../..", sigPNG, nil, 400},
		{"x.png", "note.md", sigPNG, nil, 400},
		{"x.png", "lien", sigPNG, nil, 403},
		{"x.png", "", sigPNG, func(r *http.Request) { r.Header.Set("X-Dossier", "%ZZ") }, 400},
		// Corps vide.
		{"x.png", "", "", nil, 400},
	}
	for _, c := range cas {
		w := tv.envoyer(c.nom, c.dossier, strings.NewReader(c.corps), c.modif)
		if w.Code != c.code || !strings.Contains(w.Body.String(), "erreur") {
			t.Errorf("%q dans %q : %d %s (attendu %d)", c.nom, c.dossier, w.Code, w.Body, c.code)
		}
	}
	if entrees, _ := os.ReadDir(exterieur); len(entrees) != 0 {
		t.Error("écriture hors du dossier des notes")
	}
	// Rien n'a été créé (pas même le dossier par défaut).
	entrees, _ := os.ReadDir(tv.dir)
	var noms []string
	for _, e := range entrees {
		if e.Name() != ".notes-app" { // historique des connexions
			noms = append(noms, e.Name())
		}
	}
	if !slices.Equal(noms, []string{"lien", "note.md"}) {
		t.Errorf("dossier des notes modifié : %v", noms)
	}
}

func TestTeleverserTaille(t *testing.T) {
	tv := nouveauTeleverseur(t, nil)
	// Au-delà de la limite par défaut des requêtes (1 Mio) : accepté.
	trois := sigPNG + strings.Repeat("x", 3<<20)
	if w := tv.envoyer("grand.png", "", strings.NewReader(trois), nil); w.Code != 201 {
		t.Fatalf("3 Mio refusés : %d %s", w.Code, w.Body)
	}
	if info, _ := os.Stat(filepath.Join(tv.dir, "Pièces jointes", "grand.png")); info == nil || info.Size() != int64(len(trois)) {
		t.Error("taille écrite")
	}

	// Limite réglée à 1 Mo.
	tv.s.cfg.TeleversementMaxMo = 1
	tv.h = tv.s.Routes()
	pile := sigPNG + strings.Repeat("x", 1<<20-len(sigPNG))
	if w := tv.envoyer("pile.png", "", strings.NewReader(pile), nil); w.Code != 201 {
		t.Errorf("exactement 1 Mo : %d %s", w.Code, w.Body)
	}
	trop := pile + "x"
	// Taille annoncée (Content-Length) trop grande : refus immédiat.
	if w := tv.envoyer("trop.png", "", strings.NewReader(trop), nil); w.Code != 413 || !strings.Contains(w.Body.String(), "1 Mo") {
		t.Errorf("Content-Length trop grand : %d %s", w.Code, w.Body)
	}
	// Taille non annoncée (envoi par morceaux) : coupé pendant la réception.
	sansTaille := func(r *http.Request) {
		r.ContentLength = -1
		r.Body = io.NopCloser(io.MultiReader(strings.NewReader(trop)))
	}
	if w := tv.envoyer("trop.png", "", nil, sansTaille); w.Code != 413 {
		t.Errorf("corps trop gros sans taille : %d %s", w.Code, w.Body)
	}
	entrees, _ := os.ReadDir(filepath.Join(tv.dir, "Pièces jointes"))
	for _, e := range entrees {
		if e.Name() != "grand.png" && e.Name() != "pile.png" {
			t.Errorf("reste après refus : %s", e.Name())
		}
	}
}

func TestTeleverserSessionEtOrigine(t *testing.T) {
	tv := nouveauTeleverseur(t, nil)
	sansSession := func(r *http.Request) { r.Header.Del("Cookie") }
	if w := tv.envoyer("x.png", "", strings.NewReader(sigPNG), sansSession); w.Code != http.StatusUnauthorized {
		t.Errorf("sans session : %d", w.Code)
	}
	for _, o := range []string{"https://evil.example", "", "null", origine + ".evil.example"} {
		mauvaise := func(r *http.Request) { r.Header.Set("Origin", o) }
		if w := tv.envoyer("x.png", "", strings.NewReader(sigPNG), mauvaise); w.Code != http.StatusForbidden {
			t.Errorf("origine %q : %d", o, w.Code)
		}
	}
	// Méthode autre que POST : pas de téléversement (404 JSON de l'API).
	w := requete(tv.h, "PUT", "/api/televerser", sigPNG, func(r *http.Request) { r.AddCookie(tv.cookie) })
	if w.Code != http.StatusNotFound && w.Code != http.StatusMethodNotAllowed {
		t.Errorf("PUT : %d", w.Code)
	}
	if _, err := os.Stat(filepath.Join(tv.dir, "Pièces jointes")); err == nil {
		t.Error("dossier créé par une requête refusée")
	}
}

func TestResolutionParLotEtListePlate(t *testing.T) {
	appel, dir := connecte(t, map[string]string{
		"Été/Réunion.md": "x", "b.md": "x", "img/photo.png": "x", ".trash/vieux.md": "x", ".obsidian/app.json": "{}",
	})
	if err := os.Symlink(filepath.Join(dir, "b.md"), filepath.Join(dir, "lien.md")); err != nil {
		t.Fatal(err)
	}

	// Lot : clés = cibles telles qu'envoyées, null si non résolue, doublons fusionnés.
	r := appel("GET", "/api/liens/resoudre?depuis=b.md&cible="+q("réunion#Titre")+"&cible=photo.png&cible=absent&cible=photo.png", "")
	var lot struct {
		Resultats map[string]*string `json:"resultats"`
	}
	if err := json.Unmarshal(r.corps, &lot); err != nil || r.code != 200 || len(lot.Resultats) != 3 {
		t.Fatalf("lot : %d %s", r.code, r.corps)
	}
	if p := lot.Resultats["réunion#Titre"]; p == nil || *p != "Été/Réunion.md" {
		t.Errorf("réunion : %v", p)
	}
	if p := lot.Resultats["photo.png"]; p == nil || *p != "img/photo.png" {
		t.Errorf("photo : %v", p)
	}
	if p, ok := lot.Resultats["absent"]; !ok || p != nil {
		t.Errorf("absent : %v %v", p, ok)
	}
	if !bytes.Contains(r.corps, []byte(`"absent":null`)) {
		t.Errorf("null attendu : %s", r.corps)
	}
	// Forme à une cible inchangée.
	if r := appel("GET", "/api/liens/resoudre?cible=b", ""); string(r.corps) != "{\"chemin\":\"b.md\"}\n" {
		t.Errorf("une cible : %s", r.corps)
	}
	// Limite de 200 cibles.
	cibles := strings.Repeat("&cible=a", 200)
	if r := appel("GET", "/api/liens/resoudre?"+cibles[1:], ""); r.code != 200 {
		t.Errorf("200 cibles : %d", r.code)
	}
	if r := appel("GET", "/api/liens/resoudre?"+cibles[1:]+"&cible=b", ""); r.code != 400 {
		t.Errorf("201 cibles : %d", r.code)
	}
	if r := appel("GET", "/api/liens/resoudre?cible=a&cible=b&depuis=../b.md", ""); r.code != 400 {
		t.Errorf("lot, depuis invalide : %d", r.code)
	}

	// Liste plate : fichiers visibles seulement, triés, y compris ajoutés hors de l'application.
	if err := os.WriteFile(filepath.Join(dir, "ajout.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	r = appel("GET", "/api/fichiers", "")
	if want := `{"fichiers":["ajout.md","b.md","img/photo.png","Été/Réunion.md"]}` + "\n"; r.code != 200 || string(r.corps) != want {
		t.Errorf("liste : %d %s", r.code, r.corps)
	}
}

func TestListeFichiersVideEtSession(t *testing.T) {
	appel, _ := connecte(t, nil)
	if r := appel("GET", "/api/fichiers", ""); string(r.corps) != "{\"fichiers\":[]}\n" {
		t.Errorf("liste vide : %s", r.corps)
	}
	_, h, _ := nouveauServeurAvecNotes(t, false, nil, map[string]string{"a.md": "x"})
	if w := requete(h, "GET", "/api/fichiers", "", nil); w.Code != http.StatusUnauthorized || strings.Contains(w.Body.String(), "a.md") {
		t.Errorf("sans session : %d", w.Code)
	}
}

func TestTypesMIMEStatiques(t *testing.T) {
	interf := fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}}
	types := map[string]string{
		"assets/police.woff2":        "font/woff2",
		"assets/police.woff":         "font/woff",
		"assets/police.ttf":          "font/ttf",
		"assets/donnees.json":        "application/json",
		"assets/module.wasm":         "application/wasm",
		"assets/app.js":              "text/javascript; charset=utf-8",
		"assets/app.css":             "text/css; charset=utf-8",
		"manifest.webmanifest":       "application/manifest+json",
		"assets/Police-MAJ.WOFF2":    "font/woff2",
		"excalidraw/fonts/x.woff2":   "font/woff2",
		"icones/icone-192.png":       "image/png",
		"assets/excalidraw.svg":      "image/svg+xml",
		"assets/inconnu.zzz":         "", // déduit du contenu par net/http
		"excalidraw/locales/fr.json": "application/json",
	}
	for p := range types {
		interf[p] = &fstest.MapFile{Data: []byte("contenu")}
	}
	_, h := nouveauServeur(t, false, interf)
	for p, attendu := range types {
		w := requete(h, "GET", "/"+p, "", nil)
		if w.Code != 200 {
			t.Errorf("%s : %d", p, w.Code)
			continue
		}
		if attendu != "" && w.Header().Get("Content-Type") != attendu {
			t.Errorf("%s : %q, attendu %q", p, w.Header().Get("Content-Type"), attendu)
		}
		if w.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s : nosniff manquant", p)
		}
	}
}

// Le délai de lecture global du serveur (2 min en production) ne doit pas
// couper un téléversement lent : la route prolonge ses propres délais.
func TestTeleverserDelaiProlonge(t *testing.T) {
	envoyerLentement := func(tv *televerseur, nom string) (int, error) {
		srv := httptest.NewUnstartedServer(tv.h)
		srv.Config.ReadTimeout = 300 * time.Millisecond
		srv.Config.WriteTimeout = 300 * time.Millisecond
		srv.Start()
		defer srv.Close() // attend la fin du gestionnaire

		lecteur, ecrivain := io.Pipe()
		go func() {
			_, _ = ecrivain.Write([]byte(sigPNG))
			for range 8 {
				time.Sleep(100 * time.Millisecond) // 800 ms au total > 300 ms
				_, _ = ecrivain.Write([]byte("xxxx"))
			}
			_ = ecrivain.Close()
		}()
		r, _ := http.NewRequest("POST", srv.URL+"/api/televerser", lecteur)
		r.Header.Set("Origin", origine)
		r.Header.Set("Content-Type", "application/octet-stream")
		r.Header.Set("X-Nom-Fichier", nom)
		r.AddCookie(tv.cookie)
		rep, err := srv.Client().Do(r)
		if err != nil {
			return 0, err
		}
		_, _ = io.Copy(io.Discard, rep.Body)
		rep.Body.Close()
		return rep.StatusCode, nil
	}

	tv := nouveauTeleverseur(t, nil)
	if code, err := envoyerLentement(tv, "lent.png"); err != nil || code != http.StatusCreated {
		t.Fatalf("téléversement lent coupé : %d %v", code, err)
	}
	if info, _ := os.Stat(filepath.Join(tv.dir, "Pièces jointes", "lent.png")); info == nil || info.Size() != int64(len(sigPNG)+32) {
		t.Error("fichier lent incomplet")
	}

	// Témoin : avec un délai propre trop court, le même envoi est bien coupé.
	temoin := nouveauTeleverseur(t, nil)
	temoin.s.delaiTeleversement = 200 * time.Millisecond
	if code, err := envoyerLentement(temoin, "coupe.png"); err == nil && code == http.StatusCreated {
		t.Error("témoin : envoi lent accepté malgré un délai trop court")
	}
}
