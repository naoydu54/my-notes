package web

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"notes-app/server/internal/config"
	"notes-app/server/internal/fichiers"
)

// connecteAvec : comme connecte, avec une configuration réglable ; renvoie
// aussi le gestionnaire (requêtes sans session).
func connecteAvec(t *testing.T, notes map[string]string, interf fstest.MapFS, regler func(*config.Config)) (
	func(methode, chemin, corps string) *httpRep, http.Handler, string) {
	t.Helper()
	_, h, dir := nouveauServeurDans(t, t.TempDir(), false, interf, notes, regler)
	w := requete(h, "POST", "/api/connexion", corpsConnexion("moi", "secret très long", ""), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("connexion : %d", w.Code)
	}
	c := cookieSession(t, w)
	return func(methode, chemin, corps string) *httpRep {
		w := requete(h, methode, chemin, corps, func(r *http.Request) { r.AddCookie(c) })
		return &httpRep{code: w.Code, corps: w.Body.Bytes(), entetes: w.Header()}
	}, h, dir
}

func TestRoutesAmeliorations2ExigentSessionEtOrigine(t *testing.T) {
	_, h, _ := nouveauServeurDans(t, t.TempDir(), false, nil, map[string]string{"a.md": "- [ ] a"}, func(c *config.Config) { c.Partage = true })
	for _, rt := range []struct{ methode, chemin, corps string }{
		{"GET", "/api/historique?chemin=a.md", ""},
		{"GET", "/api/historique/version?chemin=a.md&id=20261215-101500-000", ""},
		{"POST", "/api/historique/restaurer", `{"chemin":"a.md","id":"20261215-101500-000","versionAttendue":"x"}`},
		{"POST", "/api/fichier/case", `{"chemin":"a.md","ligne":1,"attendu":"- [ ] a","cochee":true}`},
		{"GET", "/api/taches", ""},
		{"GET", "/api/etiquettes", ""},
		{"GET", "/api/etiquettes/notes?nom=a", ""},
		{"GET", "/api/partages", ""},
		{"POST", "/api/partages", `{"chemin":"a.md","duree":"1j"}`},
		{"POST", "/api/partages/supprimer", `{"id":"x"}`},
		{"POST", "/api/partages/reactiver", `{"id":"x"}`},
	} {
		if w := requete(h, rt.methode, rt.chemin, rt.corps, nil); w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s sans session : %d", rt.methode, rt.chemin, w.Code)
		}
	}
	// Requêtes modifiantes sans Origin : refusées même avec session.
	w := requete(h, "POST", "/api/connexion", corpsConnexion("moi", "secret très long", ""), nil)
	c := cookieSession(t, w)
	for _, chemin := range []string{"/api/historique/restaurer", "/api/fichier/case", "/api/partages", "/api/partages/supprimer", "/api/partages/reactiver"} {
		w := requete(h, "POST", chemin, `{}`, func(r *http.Request) { r.AddCookie(c); r.Header.Set("Origin", "https://pirate.exemple") })
		if w.Code != http.StatusForbidden {
			t.Errorf("POST %s, mauvaise origine : %d", chemin, w.Code)
		}
	}
}

func TestHistoriqueHTTP(t *testing.T) {
	req, _ := connecte(t, map[string]string{"n.md": "v0\r\n"})
	v0 := fichiers.Version([]byte("v0\r\n"))
	rep := req("PUT", "/api/fichier", jsonCorps(map[string]string{"chemin": "n.md", "contenu": "v1", "versionAttendue": v0}))
	if rep.code != http.StatusOK {
		t.Fatalf("écriture : %d %s", rep.code, rep.corps)
	}
	v1 := rep.json(t)["version"].(string)
	rep = req("GET", "/api/historique?chemin=n.md", "")
	var liste struct {
		Versions []fichiers.VersionHistorique `json:"versions"`
	}
	if err := json.Unmarshal(rep.corps, &liste); err != nil || len(liste.Versions) != 1 || liste.Versions[0].Taille != 4 {
		t.Fatalf("liste : %s", rep.corps)
	}
	id := liste.Versions[0].ID
	rep = req("GET", "/api/historique/version?chemin=n.md&id="+id, "")
	if rep.code != http.StatusOK || rep.json(t)["contenu"] != "v0\r\n" {
		t.Fatalf("version : %d %s", rep.code, rep.corps)
	}
	for _, mauvais := range []string{"../x", "20261215", "x" + id} {
		if rep := req("GET", "/api/historique/version?chemin=n.md&id="+q(mauvais), ""); rep.code != http.StatusBadRequest {
			t.Errorf("id %q : %d", mauvais, rep.code)
		}
	}
	if rep := req("GET", "/api/historique?chemin=..%2Fx.md", ""); rep.code != http.StatusBadRequest {
		t.Errorf("chemin piégé : %d", rep.code)
	}
	// Restauration : conflit au même format que PUT /api/fichier.
	rep = req("POST", "/api/historique/restaurer", jsonCorps(map[string]string{"chemin": "n.md", "id": id, "versionAttendue": v0}))
	if m := rep.json(t); rep.code != http.StatusConflict || m["conflit"] != true || m["versionActuelle"] != v1 {
		t.Fatalf("conflit : %d %s", rep.code, rep.corps)
	}
	rep = req("POST", "/api/historique/restaurer", jsonCorps(map[string]string{"chemin": "n.md", "id": id, "versionAttendue": v1}))
	if rep.code != http.StatusOK || rep.json(t)["version"] != v0 {
		t.Fatalf("restauration : %d %s", rep.code, rep.corps)
	}
	if rep := req("GET", "/api/fichier?chemin=n.md", ""); rep.json(t)["contenu"] != "v0\r\n" {
		t.Errorf("contenu restauré : %s", rep.corps)
	}
}

func TestCaseHTTP(t *testing.T) {
	note := "- [ ] a\r\n- [x] b\r\n"
	req, dir := connecte(t, map[string]string{"n.md": note})
	corps := func(ligne int, attendu string, cochee bool) string {
		return jsonCorps(map[string]any{"chemin": "n.md", "ligne": ligne, "attendu": attendu, "cochee": cochee})
	}
	rep := req("POST", "/api/fichier/case", corps(1, "- [ ] a", true))
	if rep.code != http.StatusOK || rep.json(t)["version"] != fichiers.Version([]byte("- [x] a\r\n- [x] b\r\n")) {
		t.Fatalf("cocher : %d %s", rep.code, rep.corps)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "n.md"))
	if string(b) != "- [x] a\r\n- [x] b\r\n" {
		t.Fatalf("disque : %q", b)
	}
	rep = req("POST", "/api/fichier/case", corps(1, "- [ ] a", true))
	if m := rep.json(t); rep.code != http.StatusConflict || m["erreur"] != fichiers.MessageNoteChangee || m["conflit"] != true {
		t.Errorf("ligne changée : %d %s", rep.code, rep.corps)
	}
	for _, c := range []string{
		`{"chemin":"n.md","ligne":1,"attendu":"- [x] a"}`,
		`{"chemin":"n.md","ligne":0,"attendu":"- [x] a","cochee":true}`,
		`{"chemin":"n.md","attendu":"- [x] a","cochee":true}`,
		`{"chemin":"../n.md","ligne":1,"attendu":"- [x] a","cochee":true}`,
		`{"chemin":"n.md","ligne":1,"attendu":"- [x] a","cochee":true,"autre":1}`,
	} {
		if rep := req("POST", "/api/fichier/case", c); rep.code != http.StatusBadRequest {
			t.Errorf("%s : %d", c, rep.code)
		}
	}
	if rep := req("POST", "/api/fichier/case", jsonCorps(map[string]any{"chemin": "absent.md", "ligne": 1, "attendu": "x", "cochee": true})); rep.code != http.StatusNotFound {
		t.Errorf("note absente : %d", rep.code)
	}
}

func TestTachesEtEtiquettesHTTP(t *testing.T) {
	req, _ := connecte(t, map[string]string{
		"a.md": "- [ ] faire #projet/x\n```\n- [ ] code #pas\n```\n",
		"b.md": "---\ntags: [Projet]\n---\n- [x] fait",
	})
	rep := req("GET", "/api/taches", "")
	var taches struct {
		Taches  []fichiers.Tache `json:"taches"`
		Tronque *bool            `json:"tronque"`
	}
	if err := json.Unmarshal(rep.corps, &taches); err != nil || len(taches.Taches) != 2 || taches.Tronque == nil || *taches.Tronque {
		t.Fatalf("tâches : %s", rep.corps)
	}
	if taches.Taches[1] != (fichiers.Tache{Chemin: "b.md", Ligne: 4, Texte: "- [x] fait", Cochee: true}) {
		t.Errorf("tâche : %+v", taches.Taches[1])
	}
	rep = req("GET", "/api/etiquettes", "")
	if !bytes.Contains(rep.corps, []byte(`{"etiquettes":[{"nom":"projet/x","nombre":1},{"nom":"Projet","nombre":1}]}`)) &&
		!bytes.Contains(rep.corps, []byte(`{"etiquettes":[{"nom":"Projet","nombre":1},{"nom":"projet/x","nombre":1}]}`)) {
		t.Errorf("étiquettes : %s", rep.corps)
	}
	rep = req("GET", "/api/etiquettes/notes?nom=projet", "")
	if string(bytes.TrimSpace(rep.corps)) != `{"notes":[{"chemin":"a.md","nom":"a"},{"chemin":"b.md","nom":"b"}]}` {
		t.Errorf("notes : %s", rep.corps)
	}
	if rep := req("GET", "/api/etiquettes/notes?nom=", ""); rep.code != http.StatusBadRequest {
		t.Errorf("nom vide : %d", rep.code)
	}
}

func TestPreferencesJournalHTTP(t *testing.T) {
	req, _ := connecte(t, nil)
	brut := `{"journal":{"dossier":"Journal","modele":"Modèles/J.md"},"modeles":{"dossier":"Modèles"}}`
	rep := req("PUT", "/api/preferences", `{"preferences":`+brut+`,"version":""}`)
	if rep.code != http.StatusOK {
		t.Fatalf("écriture : %d %s", rep.code, rep.corps)
	}
	rep = req("GET", "/api/preferences", "")
	if !bytes.Contains(rep.corps, []byte(`"journal":{"dossier":"Journal","modele":"Modèles/J.md"},"modeles":{"dossier":"Modèles"}`)) {
		t.Errorf("relecture : %s", rep.corps)
	}
	rep = req("PUT", "/api/preferences", `{"preferences":{"journal":{"dossier":"../x"}},"version":"`+rep.json(t)["version"].(string)+`"}`)
	if rep.code != http.StatusBadRequest {
		t.Errorf("chemin piégé : %d", rep.code)
	}
}

func TestSessionsPersistantesHTTP(t *testing.T) {
	dir := t.TempDir()
	persistant := func(c *config.Config) { c.SessionsPersistantes = true }
	s1, h1, _ := nouveauServeurDans(t, dir, false, nil, nil, persistant)
	w := requete(h1, "POST", "/api/connexion", corpsConnexion("moi", "secret très long", ""), nil)
	c := cookieSession(t, w)
	s1.Fermer()
	brut, err := os.ReadFile(filepath.Join(dir, ".notes-app", "sessions.json"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(brut, []byte(c.Value)) {
		t.Fatal("identifiant de session en clair dans le fichier")
	}
	if info, _ := os.Stat(filepath.Join(dir, ".notes-app", "sessions.json")); info.Mode().Perm() != 0o600 {
		t.Errorf("droits : %v", info.Mode().Perm())
	}
	avecCookie := func(r *http.Request) { r.AddCookie(c) }

	// Redémarrage : toujours connecté.
	_, h2, _ := nouveauServeurDans(t, dir, false, nil, nil, persistant)
	if w := requete(h2, "GET", "/api/infos", "", avecCookie); w.Code != http.StatusOK {
		t.Fatalf("après redémarrage : %d", w.Code)
	}
	// Persistance désactivée : en mémoire seulement.
	_, h3, _ := nouveauServeurDans(t, dir, false, nil, nil, nil)
	if w := requete(h3, "GET", "/api/infos", "", avecCookie); w.Code != http.StatusUnauthorized {
		t.Errorf("persistance désactivée : %d", w.Code)
	}
	// Mot de passe changé : toutes les sessions abandonnées.
	_, h4, _ := nouveauServeurDans(t, dir, false, nil, nil, func(c *config.Config) {
		c.SessionsPersistantes = true
		c.EmpreinteMotDePasse = empreinteRapide("un autre secret long")
	})
	if w := requete(h4, "GET", "/api/infos", "", avecCookie); w.Code != http.StatusUnauthorized {
		t.Errorf("après changement de mot de passe : %d", w.Code)
	}
	_, h5, _ := nouveauServeurDans(t, dir, false, nil, nil, persistant)
	if w := requete(h5, "GET", "/api/infos", "", avecCookie); w.Code != http.StatusUnauthorized {
		t.Errorf("sessions revenues après le changement : %d", w.Code)
	}
	// Déconnexion persistée.
	w = requete(h5, "POST", "/api/connexion", corpsConnexion("moi", "secret très long", ""), nil)
	c2 := cookieSession(t, w)
	requete(h5, "POST", "/api/deconnexion", "", func(r *http.Request) { r.AddCookie(c2) })
	_, h6, _ := nouveauServeurDans(t, dir, false, nil, nil, persistant)
	if w := requete(h6, "GET", "/api/infos", "", func(r *http.Request) { r.AddCookie(c2) }); w.Code != http.StatusUnauthorized {
		t.Errorf("session déconnectée rechargée : %d", w.Code)
	}
}

func TestSessionsNonPersistantesSansFichier(t *testing.T) {
	_, _, dir := connecteAvec(t, nil, nil, nil)
	if _, err := os.Stat(filepath.Join(dir, ".notes-app", "sessions.json")); !os.IsNotExist(err) {
		t.Errorf("fichier de sessions créé sans persistance : %v", err)
	}
}

const pageIndex = "<!DOCTYPE html><title>interface</title>"

func TestPartageHTTP(t *testing.T) {
	interf := fstest.MapFS{"index.html": {Data: []byte(pageIndex)}}
	notes := map[string]string{
		"A/n.md":                   "# Note\n![[img.png]] ![](<../Pièces jointes/photo.jpg>) [[autre]] [[doc.pdf]] [[script.js]]",
		"A/img.png":                "\x89PNG\r\n\x1a\nimage",
		"Pièces jointes/photo.jpg": "\xff\xd8\xffjpeg",
		"A/doc.pdf":                "%PDF-1.4",
		"A/script.js":              "alert(1)",
		"autre.md":                 "secret de l'autre note",
		"secret.png":               "\x89PNG\r\n\x1a\nsecret",
	}
	req, h, _ := connecteAvec(t, notes, interf, func(c *config.Config) { c.Partage = true })
	if rep := req("GET", "/api/infos", ""); rep.json(t)["partage"] != true {
		t.Errorf("infos : %s", rep.corps)
	}
	if rep := req("POST", "/api/partages", `{"chemin":"A/n.md","duree":"2j"}`); rep.code != http.StatusBadRequest {
		t.Errorf("durée invalide : %d", rep.code)
	}
	for _, c := range []string{"A/img.png", "A", "../x.md", "absente.md"} {
		if rep := req("POST", "/api/partages", jsonCorps(map[string]string{"chemin": c, "duree": "1j"})); rep.code < 400 {
			t.Errorf("partage de %q : %d", c, rep.code)
		}
	}
	rep := req("POST", "/api/partages", `{"chemin":"A/n.md","duree":"7j"}`)
	m := rep.json(t)
	url, _ := m["url"].(string)
	if rep.code != http.StatusOK || !strings.HasPrefix(url, origine+"/partage/") || len(m["id"].(string)) != 16 {
		t.Fatalf("création : %d %s", rep.code, rep.corps)
	}
	jeton := strings.TrimPrefix(url, origine+"/partage/")
	public := func(chemin string) *httpRep {
		w := requete(h, "GET", chemin, "", func(r *http.Request) { r.RemoteAddr = "198.51.100.7:1" })
		return &httpRep{code: w.Code, corps: w.Body.Bytes(), entetes: w.Header()}
	}
	verifierEntetes := func(nom string, r *httpRep) {
		t.Helper()
		if r.entetes.Get("X-Robots-Tag") != "noindex, nofollow" || r.entetes.Get("Cache-Control") != "no-store" {
			t.Errorf("%s : en-têtes %v", nom, r.entetes)
		}
	}

	// Page publique : index.html.
	r := public("/partage/" + jeton)
	if r.code != http.StatusOK || string(r.corps) != pageIndex {
		t.Fatalf("page : %d %s", r.code, r.corps)
	}
	verifierEntetes("page", r)
	// Note publique.
	r = public("/api/public/" + jeton)
	if r.code != http.StatusOK || r.json(t)["nom"] != "n" || !strings.HasPrefix(r.json(t)["contenu"].(string), "# Note") {
		t.Fatalf("note : %d %s", r.code, r.corps)
	}
	verifierEntetes("note", r)
	// Pièces jointes : intégrées ou liées, images ou PDF seulement.
	for _, c := range []struct {
		chemin string
		code   int
	}{
		{"A/img.png", 200},
		{"img.png", 200}, // cible telle qu'écrite
		{"Pièces jointes/photo.jpg", 200},
		{"A/doc.pdf", 200},
		{"secret.png", 404},  // non référencée
		{"autre.md", 404},    // autre note
		{"autre", 404},       // autre note, par sa cible
		{"A/n.md", 404},      // la note elle-même
		{"A/script.js", 404}, // type refusé
		{"../secret.png", 404},
		{"/secret.png", 404},
		{".notes-app/partages.json", 404},
		{"", 404},
	} {
		r := public("/api/public/" + jeton + "/brut?chemin=" + q(c.chemin))
		if r.code != c.code {
			t.Errorf("brut %q : %d", c.chemin, r.code)
		}
		if c.code == 200 {
			verifierEntetes("brut", r)
			if r.entetes.Get("Content-Security-Policy") != politiqueBrut || r.entetes.Get("X-Content-Type-Options") != "nosniff" {
				t.Errorf("brut %q : en-têtes protecteurs absents", c.chemin)
			}
		} else if bytes.Contains(r.corps, []byte("secret")) {
			t.Errorf("brut %q : contenu divulgué", c.chemin)
		}
	}
	// Liste et suivi au déplacement.
	rep = req("GET", "/api/partages", "")
	if !bytes.Contains(rep.corps, []byte(`"chemin":"A/n.md"`)) || bytes.Contains(rep.corps, []byte(jeton)) || bytes.Contains(rep.corps, []byte("empreinte")) {
		t.Errorf("liste : %s", rep.corps)
	}
	if rep := req("POST", "/api/deplacer", `{"de":"A","vers":"B","majLiens":false}`); rep.code != http.StatusOK {
		t.Fatalf("déplacement : %d", rep.code)
	}
	if r := public("/api/public/" + jeton); r.code != http.StatusOK {
		t.Errorf("après déplacement : %d", r.code)
	}
	if r := public("/api/public/" + jeton + "/brut?chemin=img.png"); r.code != http.StatusOK {
		t.Errorf("image après déplacement : %d", r.code)
	}
	// Corbeille : partage supprimé.
	if rep := req("POST", "/api/corbeille", `{"chemin":"B/n.md"}`); rep.code != http.StatusOK {
		t.Fatal("corbeille")
	}
	if r := public("/api/public/" + jeton); r.code != http.StatusNotFound || r.json(t)["erreur"] != messagePartageInconnu {
		t.Errorf("après corbeille : %d %s", r.code, r.corps)
	}
	// Suppression explicite.
	rep = req("POST", "/api/partages", `{"chemin":"autre.md","duree":"illimite"}`)
	id := rep.json(t)["id"].(string)
	jeton2 := strings.TrimPrefix(rep.json(t)["url"].(string), origine+"/partage/")
	if rep := req("POST", "/api/partages/supprimer", jsonCorps(map[string]string{"id": id})); rep.code != http.StatusOK {
		t.Errorf("suppression : %d", rep.code)
	}
	if rep := req("POST", "/api/partages/supprimer", jsonCorps(map[string]string{"id": id})); rep.code != http.StatusNotFound {
		t.Errorf("suppression répétée : %d", rep.code)
	}
	if r := public("/api/public/" + jeton2); r.code != http.StatusNotFound {
		t.Errorf("partage supprimé : %d", r.code)
	}
}

func TestPartageJetonInconnuLimite(t *testing.T) {
	_, h, _ := connecteAvec(t, map[string]string{"n.md": "x"}, nil, func(c *config.Config) { c.Partage = true })
	essai := func(ip string) *httptestRep {
		w := requete(h, "GET", "/api/public/inconnu"+ip, "", func(r *http.Request) { r.RemoteAddr = ip + ":1" })
		return &httptestRep{w.Code, w.Header()}
	}
	for i := range 5 {
		r := essai("192.0.2.9")
		if r.code != http.StatusNotFound {
			t.Fatalf("essai %d : %d", i, r.code)
		}
		if r.h.Get("X-Robots-Tag") == "" {
			t.Error("en-têtes publics absents sur 404")
		}
	}
	if r := essai("192.0.2.9"); r.code != http.StatusTooManyRequests || r.h.Get("Retry-After") == "" {
		t.Errorf("après 5 échecs : %d", r.code)
	}
	if r := essai("192.0.2.10"); r.code != http.StatusNotFound {
		t.Errorf("autre IP : %d", r.code)
	}
}

type httptestRep struct {
	code int
	h    http.Header
}

func TestPartageDesactive(t *testing.T) {
	interf := fstest.MapFS{"index.html": {Data: []byte(pageIndex)}}
	req, h, _ := connecteAvec(t, map[string]string{"n.md": "x"}, interf, nil) // Partage = false
	if rep := req("GET", "/api/infos", ""); rep.json(t)["partage"] != false {
		t.Errorf("infos : %s", rep.corps)
	}
	for _, rt := range []struct{ methode, chemin, corps string }{
		{"GET", "/api/partages", ""},
		{"POST", "/api/partages", `{"chemin":"n.md","duree":"1j"}`},
		{"POST", "/api/partages/supprimer", `{"id":"x"}`},
	} {
		if rep := req(rt.methode, rt.chemin, rt.corps); rep.code != http.StatusNotFound {
			t.Errorf("%s %s : %d", rt.methode, rt.chemin, rep.code)
		}
	}
	for _, chemin := range []string{"/partage/abc", "/partage/", "/api/public/abc", "/api/public/abc/brut?chemin=n.md"} {
		w := requete(h, "GET", chemin, "", nil)
		if w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), pageIndex) {
			t.Errorf("%s : %d", chemin, w.Code)
		}
	}
}

func TestJetonAbsentDuJournal(t *testing.T) {
	cas := map[string]string{
		"/partage/abcDEF_-123":         "/partage/…",
		"/api/public/abcDEF_-123":      "/api/public/…",
		"/api/public/abcDEF_-123/brut": "/api/public/…/brut",
		"/api/fichier":                 "/api/fichier",
	}
	for entree, attendu := range cas {
		if got := cheminJournal(entree); got != attendu {
			t.Errorf("cheminJournal(%q) = %q", entree, got)
		}
	}
	// Journal au niveau debug : le jeton n'y apparaît jamais.
	var tampon bytes.Buffer
	s, _, _ := nouveauServeurDans(t, t.TempDir(), false, nil, map[string]string{"n.md": "x"}, func(c *config.Config) { c.Partage = true })
	s.journal = slog.New(slog.NewTextHandler(&tampon, &slog.HandlerOptions{Level: slog.LevelDebug}))
	h := s.Routes()
	requete(h, "GET", "/api/public/jetonSecretXYZ", "", nil)
	requete(h, "GET", "/partage/jetonSecretXYZ", "", nil)
	requete(h, "POST", "/api/public/jetonSecretXYZ", "", func(r *http.Request) { r.Header.Del("Origin") })
	if strings.Contains(tampon.String(), "jetonSecretXYZ") || tampon.Len() == 0 {
		t.Errorf("journal : %s", tampon.String())
	}
}

func TestPartageInvalideParChangementDeMotDePasse(t *testing.T) {
	dir := t.TempDir()
	partage := func(c *config.Config) { c.Partage = true }
	_, h, _ := nouveauServeurDans(t, dir, false, nil, map[string]string{"n.md": "x"}, partage)
	w := requete(h, "POST", "/api/connexion", corpsConnexion("moi", "secret très long", ""), nil)
	c := cookieSession(t, w)
	w = requete(h, "POST", "/api/partages", `{"chemin":"n.md","duree":"illimite"}`, func(r *http.Request) { r.AddCookie(c) })
	var rep map[string]string
	_ = json.Unmarshal(w.Body.Bytes(), &rep)
	jeton := strings.TrimPrefix(rep["url"], origine+"/partage/")
	// Redémarrage avec les mêmes secrets : le partage fonctionne.
	_, h2, _ := nouveauServeurDans(t, dir, false, nil, nil, partage)
	if w := requete(h2, "GET", "/api/public/"+jeton, "", nil); w.Code != http.StatusOK {
		t.Fatalf("après redémarrage : %d", w.Code)
	}
	// Mot de passe changé : partage invalidé.
	_, h3, _ := nouveauServeurDans(t, dir, false, nil, nil, func(c *config.Config) {
		c.Partage = true
		c.EmpreinteMotDePasse = empreinteRapide("un autre secret long")
	})
	if w := requete(h3, "GET", "/api/public/"+jeton, "", nil); w.Code != http.StatusNotFound {
		t.Errorf("après changement de mot de passe : %d", w.Code)
	}
}

func TestPartageRequetesPubliquesBornees(t *testing.T) {
	s, h, _ := nouveauServeurDans(t, t.TempDir(), false, nil, map[string]string{"n.md": "x"}, func(c *config.Config) { c.Partage = true })
	ancienne := attentePublique
	attentePublique = 20 * time.Millisecond
	t.Cleanup(func() { attentePublique = ancienne })
	// Toutes les places sont prises : 503 avec Retry-After.
	for range maxRequetesPubliques {
		s.publiques <- struct{}{}
	}
	w := requete(h, "GET", "/api/public/inconnu", "", nil)
	if w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") == "" || w.Header().Get("X-Robots-Tag") == "" {
		t.Errorf("places prises : %d", w.Code)
	}
	w = requete(h, "GET", "/api/public/inconnu/brut?chemin=a.png", "", nil)
	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("brut, places prises : %d", w.Code)
	}
	// Une place libérée : la requête passe.
	<-s.publiques
	if w := requete(h, "GET", "/api/public/inconnu", "", nil); w.Code != http.StatusNotFound {
		t.Errorf("place libre : %d", w.Code)
	}
	if len(s.publiques) != maxRequetesPubliques-1 {
		t.Errorf("place non rendue : %d", len(s.publiques))
	}
}

// NOTES_CLE_SECRETE : la session survit à un redémarrage avec la même clé ;
// définir puis changer la clé invalide les sessions enregistrées.
func TestCleSecreteSessionsHTTP(t *testing.T) {
	dir := t.TempDir()
	avecCle := func(cle string) func(*config.Config) {
		return func(c *config.Config) { c.SessionsPersistantes = true; c.CleSecrete = cle }
	}
	cleA, cleB := strings.Repeat("a", 48), strings.Repeat("b", 48)

	// Session créée sans clé secrète, puis la clé est définie : déconnecté.
	s1, h1, _ := nouveauServeurDans(t, dir, false, nil, nil, avecCle(""))
	c := cookieSession(t, requete(h1, "POST", "/api/connexion", corpsConnexion("moi", "secret très long", ""), nil))
	s1.Fermer()
	_, h2, _ := nouveauServeurDans(t, dir, false, nil, nil, avecCle(cleA))
	if w := requete(h2, "GET", "/api/infos", "", func(r *http.Request) { r.AddCookie(c) }); w.Code != http.StatusUnauthorized {
		t.Errorf("session valide après définition de la clé secrète : %d", w.Code)
	}

	// Session créée avec la clé A : valide après redémarrage avec A, pas avec B.
	s3, h3, _ := nouveauServeurDans(t, dir, false, nil, nil, avecCle(cleA))
	c = cookieSession(t, requete(h3, "POST", "/api/connexion", corpsConnexion("moi", "secret très long", ""), nil))
	s3.Fermer()
	s4, h4, _ := nouveauServeurDans(t, dir, false, nil, nil, avecCle(cleA))
	if w := requete(h4, "GET", "/api/infos", "", func(r *http.Request) { r.AddCookie(c) }); w.Code != http.StatusOK {
		t.Errorf("session perdue au redémarrage avec la même clé : %d", w.Code)
	}
	s4.Fermer()
	_, h5, _ := nouveauServeurDans(t, dir, false, nil, nil, avecCle(cleB))
	if w := requete(h5, "GET", "/api/infos", "", func(r *http.Request) { r.AddCookie(c) }); w.Code != http.StatusUnauthorized {
		t.Errorf("session valide après changement de clé secrète : %d", w.Code)
	}
}

// Commentaires « %% … %% » : jamais transmis sur la page partagée, et les
// pièces jointes qu'ils citent ne sont pas servies.
func TestPartageSansCommentaires(t *testing.T) {
	notes := map[string]string{
		"n.md":       "# Note\nvisible %%secret en ligne%% fin\n%%\nsecret en bloc\n![[cache.png]]\n%%\n`%%code%%`\n![[vue.png]]\n",
		"cache.png":  "\x89PNG\r\n\x1a\ncache",
		"vue.png":    "\x89PNG\r\n\x1a\nvue",
		"autre.md":   "x",
		"suite.md":   "x",
		"partage.md": "y",
	}
	req, h, _ := connecteAvec(t, notes, nil, func(c *config.Config) { c.Partage = true })
	rep := req("POST", "/api/partages", `{"chemin":"n.md","duree":"7j"}`)
	jeton := strings.TrimPrefix(rep.json(t)["url"].(string), origine+"/partage/")
	public := func(chemin string) *httptest.ResponseRecorder {
		return requete(h, "GET", chemin, "", func(r *http.Request) { r.RemoteAddr = "198.51.100.9:1" })
	}
	w := public("/api/public/" + jeton)
	var m map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil || w.Code != http.StatusOK {
		t.Fatalf("note : %d %s", w.Code, w.Body)
	}
	if strings.Contains(m["contenu"], "secret") || strings.Contains(m["contenu"], "cache.png") ||
		!strings.Contains(m["contenu"], "visible ") || !strings.Contains(m["contenu"], "`%%code%%`") || !strings.Contains(m["contenu"], "vue.png") {
		t.Errorf("contenu public : %q", m["contenu"])
	}
	if w := public("/api/public/" + jeton + "/brut?chemin=cache.png"); w.Code != http.StatusNotFound {
		t.Errorf("pièce jointe citée dans un commentaire servie : %d", w.Code)
	}
	if w := public("/api/public/" + jeton + "/brut?chemin=vue.png"); w.Code != http.StatusOK {
		t.Errorf("pièce jointe visible refusée : %d", w.Code)
	}
	// Le fichier de la note n'est pas modifié.
	if w := req("GET", "/api/fichier?chemin=n.md", ""); !strings.Contains(string(w.corps), "secret en bloc") {
		t.Errorf("note modifiée : %s", w.corps)
	}
}

// Corbeille puis restauration : le lien de partage est suspendu (réponse
// « lien invalide »), puis fonctionne de nouveau.
func TestPartageSuspenduPuisRestaure(t *testing.T) {
	req, h, _ := connecteAvec(t, map[string]string{"A/n.md": "# Note"}, nil, func(c *config.Config) { c.Partage = true })
	rep := req("POST", "/api/partages", `{"chemin":"A/n.md","duree":"illimite"}`)
	jeton := strings.TrimPrefix(rep.json(t)["url"].(string), origine+"/partage/")
	public := func() *httptest.ResponseRecorder {
		return requete(h, "GET", "/api/public/"+jeton, "", func(r *http.Request) { r.RemoteAddr = "198.51.100.10:1" })
	}
	rep = req("POST", "/api/corbeille", `{"chemin":"A"}`)
	if rep.code != http.StatusOK {
		t.Fatalf("corbeille : %d %s", rep.code, rep.corps)
	}
	if w := public(); w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), messagePartageInconnu) {
		t.Errorf("partage suspendu : %d %s", w.Code, w.Body)
	}
	if l := req("GET", "/api/partages", ""); !strings.Contains(string(l.corps), `"statut":"suspendu"`) {
		t.Errorf("liste : %s", l.corps)
	}
	if r := req("POST", "/api/corbeille/restaurer", `{"chemin":".trash/A"}`); r.code != http.StatusOK {
		t.Fatalf("restauration : %d %s", r.code, r.corps)
	}
	if w := public(); w.Code != http.StatusOK {
		t.Errorf("partage non rétabli : %d %s", w.Code, w.Body)
	}
	if l := req("GET", "/api/partages", ""); !strings.Contains(string(l.corps), `"statut":"actif"`) {
		t.Errorf("liste après restauration : %s", l.corps)
	}
}

// Recette 3 : un accent grave isolé (titre, liste) ne fait pas sortir le
// texte d'un commentaire, ni la pièce jointe qu'il cite, par le partage.
func TestPartageCommentaireApresAccentGraveIsole(t *testing.T) {
	notes := map[string]string{
		"n.md":      "# Commande `git\n%% secret ![[cache.png]] %% `\n- cmd `ls\n- %% autre secret %%\n- fin `x`\n",
		"cache.png": "\x89PNG\r\n\x1a\ncache",
	}
	req, h, _ := connecteAvec(t, notes, nil, func(c *config.Config) { c.Partage = true })
	rep := req("POST", "/api/partages", `{"chemin":"n.md","duree":"7j"}`)
	jeton := strings.TrimPrefix(rep.json(t)["url"].(string), origine+"/partage/")
	public := func(chemin string) *httptest.ResponseRecorder {
		return requete(h, "GET", chemin, "", func(r *http.Request) { r.RemoteAddr = "198.51.100.11:1" })
	}
	w := public("/api/public/" + jeton)
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "secret") || strings.Contains(w.Body.String(), "cache.png") {
		t.Errorf("contenu public : %d %s", w.Code, w.Body)
	}
	if w := public("/api/public/" + jeton + "/brut?chemin=cache.png"); w.Code != http.StatusNotFound {
		t.Errorf("pièce jointe citée dans un commentaire servie : %d", w.Code)
	}
}

// Recette finale, point 1 : note remplacée par un éditeur externe → partage
// « à confirmer » (lien 404, sans fuite de la nouvelle note) ; réactivation
// par l'utilisateur connecté → actif.
func TestPartageAConfirmerHTTP(t *testing.T) {
	req, h, dir := connecteAvec(t, map[string]string{"A/n.md": "# Note"}, nil, func(c *config.Config) { c.Partage = true })
	rep := req("POST", "/api/partages", `{"chemin":"A/n.md","duree":"illimite"}`)
	m := rep.json(t)
	jeton := strings.TrimPrefix(m["url"].(string), origine+"/partage/")
	id := m["id"].(string)
	public := func() *httptest.ResponseRecorder {
		return requete(h, "GET", "/api/public/"+jeton, "", func(r *http.Request) { r.RemoteAddr = "198.51.100.11:1" })
	}
	complet := filepath.Join(dir, "A", "n.md")
	if err := os.WriteFile(complet+".tmp", []byte("SECRET remplacé"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(complet+".tmp", complet); err != nil {
		t.Fatal(err)
	}
	l := req("GET", "/api/partages", "")
	if !strings.Contains(string(l.corps), `"statut":"a-confirmer"`) {
		t.Skipf("identité de fichier non disponible ? liste : %s", l.corps)
	}
	if w := public(); w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "SECRET") || !strings.Contains(w.Body.String(), messagePartageInconnu) {
		t.Errorf("lien d'un partage à confirmer : %d %s", w.Code, w.Body)
	}
	if r := req("POST", "/api/partages/reactiver", jsonCorps(map[string]string{"id": "inconnu"})); r.code != http.StatusNotFound {
		t.Errorf("réactivation d'un partage inexistant : %d", r.code)
	}
	if r := req("POST", "/api/partages/reactiver", jsonCorps(map[string]string{"id": id})); r.code != http.StatusOK {
		t.Fatalf("réactivation : %d %s", r.code, r.corps)
	}
	if w := public(); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "SECRET remplacé") {
		t.Errorf("lien après réactivation : %d %s", w.Code, w.Body)
	}
	if r := req("POST", "/api/partages/reactiver", jsonCorps(map[string]string{"id": id})); r.code != http.StatusBadRequest {
		t.Errorf("réactivation d'un partage actif : %d %s", r.code, r.corps)
	}
}
