package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"

	"notes-app/server/internal/config"
)

// Notes d'essai du connecteur IA.
var notesConnecteur = map[string]string{
	"Accueil.md":            "# Accueil\n\nVoir [[Projets/Idées]] et #travail\n",
	"Projets/Idées.md":      "# Idées\r\n\r\n- [ ] Écrire le connecteur\r\n- [x] Lire la spécification\r\n#travail/urgent\r\n",
	"Journal/2026-12-15.md": "# Mardi 15 décembre 2026\n\nRéunion avec l'équipe.\n",
	"Grand.md":              strings.Repeat("é", 150<<10), // 300 Kio
	"Pièces jointes/a.png":  "\x89PNG\r\n\x1a\n\x00\x00\xff\xfe",
}

// banc : serveur avec le connecteur IA activé, session ouverte.
type banc struct {
	t       *testing.T
	s       *Serveur
	h       http.Handler
	dir     string
	cookie  *http.Cookie
	journal *bytes.Buffer
}

func nouveauBanc(t *testing.T, regler func(*config.Config)) *banc {
	t.Helper()
	return nouveauBancDans(t, t.TempDir(), notesConnecteur, regler)
}

func nouveauBancDans(t *testing.T, dir string, notes map[string]string, regler func(*config.Config)) *banc {
	t.Helper()
	s, h, dir := nouveauServeurDans(t, dir, false, nil, notes, func(c *config.Config) {
		c.ConnecteurIA = true
		if regler != nil {
			regler(c)
		}
	})
	b := &banc{t: t, s: s, h: h, dir: dir, journal: &bytes.Buffer{}}
	s.journal = slog.New(slog.NewTextHandler(b.journal, &slog.HandlerOptions{Level: slog.LevelDebug}))
	s.connecteur.DefinirJournal(s.journal)
	s.connecteur.DefinirHorloge(func() time.Time { return time.Date(2026, 12, 15, 10, 0, 0, 0, time.Local) })
	if s.cfg.ConnecteurIA {
		// Échoue volontairement si le mot de passe a été changé (regler).
		if w := requete(h, "POST", "/api/connexion", corpsConnexion("moi", "secret très long", ""), nil); w.Code == http.StatusOK {
			b.cookie = cookieSession(t, w)
		}
	}
	return b
}

// api : requête de l'interface (session + Origin).
func (b *banc) api(methode, chemin, corps string) *httptest.ResponseRecorder {
	return requete(b.h, methode, chemin, corps, func(r *http.Request) { r.AddCookie(b.cookie) })
}

// creerCle crée une clé de connecteur et la renvoie.
func (b *banc) creerCle(droits string) (id, cle string) {
	b.t.Helper()
	return b.creerCleDossier(droits, "")
}

// creerCleDossier crée une clé dont les écritures sont limitées à dossier.
func (b *banc) creerCleDossier(droits, dossier string) (id, cle string) {
	b.t.Helper()
	w := b.api("POST", "/api/connecteurs", jsonCorps(map[string]string{"nom": "Assistant " + droits, "droits": droits,
		"dossier": dossier, "motDePasse": "secret très long"}))
	if w.Code != http.StatusOK {
		b.t.Fatalf("création de clé : %d %s", w.Code, w.Body)
	}
	var r struct{ ID, Cle, URL string }
	if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
		b.t.Fatal(err)
	}
	if r.URL != origine+"/mcp" || len(r.Cle) != 43 || r.ID == "" {
		b.t.Fatalf("réponse de création inattendue : %s", w.Body)
	}
	return r.ID, r.Cle
}

// brut : requête MCP sans cookie ni Origin ; modif ajuste la requête.
func (b *banc) brut(methode, chemin, corps string, modif func(*http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(methode, chemin, strings.NewReader(corps))
	r.RemoteAddr = "198.51.100.7:4444"
	if corps != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if modif != nil {
		modif(r)
	}
	w := httptest.NewRecorder()
	b.h.ServeHTTP(w, r)
	return w
}

func bearer(cle string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+cle) }
}

// rpc envoie une requête JSON-RPC et renvoie la réponse décodée.
func (b *banc) rpc(cle, methode string, params any) map[string]any {
	b.t.Helper()
	corps := jsonCorps(map[string]any{"jsonrpc": "2.0", "id": 1, "method": methode, "params": params})
	w := b.brut("POST", "/mcp", corps, bearer(cle))
	if w.Code != http.StatusOK {
		b.t.Fatalf("%s : HTTP %d %s", methode, w.Code, w.Body)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		b.t.Fatalf("type de contenu : %q", ct)
	}
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		b.t.Fatalf("réponse non JSON : %s", w.Body)
	}
	return m
}

// outil appelle un outil et renvoie (texte, isError).
func (b *banc) outil(cle, nom string, args map[string]any) (string, bool) {
	b.t.Helper()
	m := b.rpc(cle, "tools/call", map[string]any{"name": nom, "arguments": args})
	res, ok := m["result"].(map[string]any)
	if !ok {
		b.t.Fatalf("%s : pas de résultat : %v", nom, m)
	}
	contenu := res["content"].([]any)
	texte := contenu[0].(map[string]any)["text"].(string)
	return texte, res["isError"] == true
}

func (b *banc) lireFichier(p string) string {
	b.t.Helper()
	c, err := os.ReadFile(filepath.Join(b.dir, filepath.FromSlash(p)))
	if err != nil {
		b.t.Fatal(err)
	}
	return string(c)
}

func codeErreur(t *testing.T, m map[string]any) float64 {
	t.Helper()
	e, ok := m["error"].(map[string]any)
	if !ok {
		t.Fatalf("erreur JSON-RPC attendue : %v", m)
	}
	return e["code"].(float64)
}

func TestConnecteurInitialize(t *testing.T) {
	b := nouveauBanc(t, nil)
	_, cle := b.creerCle("lecture")
	for _, c := range []struct{ demandee, attendue string }{
		{"2025-11-25", "2025-11-25"},
		{"2025-06-18", "2025-06-18"},
		{"2025-03-26", "2025-03-26"},
		{"2024-11-05", "2025-11-25"},
		{"", "2025-11-25"},
	} {
		m := b.rpc(cle, "initialize", map[string]any{"protocolVersion": c.demandee, "capabilities": map[string]any{},
			"clientInfo": map[string]any{"name": "essai", "version": "1"}})
		res := m["result"].(map[string]any)
		if res["protocolVersion"] != c.attendue {
			t.Errorf("version %q → %v, attendu %q", c.demandee, res["protocolVersion"], c.attendue)
		}
		if res["serverInfo"].(map[string]any)["name"] != "notes" {
			t.Errorf("serverInfo : %v", res["serverInfo"])
		}
		if _, ok := res["capabilities"].(map[string]any)["tools"]; !ok {
			t.Errorf("capabilities : %v", res["capabilities"])
		}
	}
	// notifications/initialized : 202 sans corps.
	w := b.brut("POST", "/mcp", `{"jsonrpc":"2.0","method":"notifications/initialized"}`, bearer(cle))
	if w.Code != http.StatusAccepted || w.Body.Len() != 0 {
		t.Errorf("notification : %d %q", w.Code, w.Body)
	}
	if m := b.rpc(cle, "ping", nil); m["result"] == nil {
		t.Errorf("ping : %v", m)
	}
	// Version de protocole annoncée par l'en-tête : inconnue → 400.
	w = b.brut("POST", "/mcp", `{"jsonrpc":"2.0","id":1,"method":"ping"}`, func(r *http.Request) {
		bearer(cle)(r)
		r.Header.Set("MCP-Protocol-Version", "1999-01-01")
	})
	if w.Code != http.StatusBadRequest {
		t.Errorf("version d'en-tête inconnue : %d", w.Code)
	}
}

func TestConnecteurErreursJSONRPC(t *testing.T) {
	b := nouveauBanc(t, nil)
	_, cle := b.creerCle("lecture")
	cas := []struct {
		nom, corps string
		statut     int
		code       float64
	}{
		{"JSON invalide", `{"jsonrpc":`, http.StatusBadRequest, -32700},
		{"pas un objet", `42`, http.StatusOK, -32600},
		{"lot vide", `[]`, http.StatusOK, -32600},
		{"mauvaise version", `{"jsonrpc":"1.0","id":1,"method":"ping"}`, http.StatusOK, -32600},
		{"sans méthode", `{"jsonrpc":"2.0","id":1}`, http.StatusOK, -32600},
		{"id null", `{"jsonrpc":"2.0","id":null,"method":"ping"}`, http.StatusOK, -32600},
		{"méthode inconnue", `{"jsonrpc":"2.0","id":1,"method":"resources/list"}`, http.StatusOK, -32601},
		{"outil inconnu", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"delete_all"}}`, http.StatusOK, -32602},
		{"outil sans nom", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{}}`, http.StatusOK, -32602},
		{"paramètres non objet", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":[1]}`, http.StatusOK, -32602},
		{"argument inconnu", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"read_note","arguments":{"path":"Accueil.md","mode":"x"}}}`, http.StatusOK, -32602},
		{"argument mal typé", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"search_notes","arguments":{"query":42}}}`, http.StatusOK, -32602},
		{"arguments non objet", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_tags","arguments":"x"}}`, http.StatusOK, -32602},
	}
	for _, c := range cas {
		w := b.brut("POST", "/mcp", c.corps, bearer(cle))
		if w.Code != c.statut {
			t.Errorf("%s : HTTP %d", c.nom, w.Code)
			continue
		}
		var m map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
			t.Errorf("%s : %s", c.nom, w.Body)
			continue
		}
		if got := codeErreur(t, m); got != c.code {
			t.Errorf("%s : code %v, attendu %v", c.nom, got, c.code)
		}
	}
	// Lot : une réponse par requête, rien pour les notifications.
	w := b.brut("POST", "/mcp", `[{"jsonrpc":"2.0","id":"a","method":"ping"},{"jsonrpc":"2.0","method":"notifications/initialized"},`+
		`{"jsonrpc":"2.0","id":2,"method":"inconnue"}]`, bearer(cle))
	var lot []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &lot); err != nil || len(lot) != 2 {
		t.Fatalf("lot : %d %s", w.Code, w.Body)
	}
	if lot[0]["id"] != "a" || lot[0]["result"] == nil || codeErreur(t, lot[1]) != -32601 {
		t.Errorf("lot : %s", w.Body)
	}
	// Lot de notifications seules : 202.
	if w := b.brut("POST", "/mcp", `[{"jsonrpc":"2.0","method":"notifications/initialized"}]`, bearer(cle)); w.Code != http.StatusAccepted {
		t.Errorf("lot de notifications : %d", w.Code)
	}
	// GET et DELETE : 405.
	for _, m := range []string{"GET", "DELETE"} {
		if w := b.brut(m, "/mcp", "", bearer(cle)); w.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s /mcp : %d", m, w.Code)
		}
	}
	// Type de contenu non JSON : 415.
	w = b.brut("POST", "/mcp", `{"jsonrpc":"2.0","id":1,"method":"ping"}`, func(r *http.Request) {
		bearer(cle)(r)
		r.Header.Set("Content-Type", "text/plain")
	})
	if w.Code != http.StatusUnsupportedMediaType {
		t.Errorf("text/plain : %d", w.Code)
	}
}

func nomsOutils(t *testing.T, m map[string]any) map[string]bool {
	t.Helper()
	noms := map[string]bool{}
	for _, o := range m["result"].(map[string]any)["tools"].([]any) {
		om := o.(map[string]any)
		if om["description"] == "" || om["inputSchema"] == nil {
			t.Errorf("outil incomplet : %v", om)
		}
		noms[om["name"].(string)] = true
	}
	return noms
}

func TestConnecteurOutilsSelonDroits(t *testing.T) {
	b := nouveauBanc(t, nil)
	_, lecture := b.creerCle("lecture")
	_, ecriture := b.creerCle("ecriture")
	lectureSeule := []string{"search_notes", "read_note", "list_notes", "list_tags", "notes_with_tag", "list_tasks", "backlinks", "get_daily_note"}
	modif := []string{"create_note", "append_to_note", "set_task"}

	nl := nomsOutils(t, b.rpc(lecture, "tools/list", nil))
	ne := nomsOutils(t, b.rpc(ecriture, "tools/list", nil))
	for _, n := range lectureSeule {
		if !nl[n] || !ne[n] {
			t.Errorf("%s absent", n)
		}
	}
	for _, n := range modif {
		if nl[n] {
			t.Errorf("%s proposé à une clé en lecture seule", n)
		}
		if !ne[n] {
			t.Errorf("%s absent pour une clé en écriture", n)
		}
	}
	if len(nl) != len(lectureSeule) || len(ne) != len(lectureSeule)+len(modif) {
		t.Errorf("nombre d'outils : %d / %d", len(nl), len(ne))
	}

	// Appel d'un outil d'écriture avec la clé en lecture : refusé, rien écrit.
	avant := b.lireFichier("Accueil.md")
	for _, c := range []struct {
		nom  string
		args map[string]any
	}{
		{"create_note", map[string]any{"path": "Nouvelle.md", "content": "x"}},
		{"append_to_note", map[string]any{"path": "Accueil.md", "text": "x"}},
		{"set_task", map[string]any{"path": "Projets/Idées.md", "line": 3, "expected_text": "- [ ] Écrire le connecteur", "done": true}},
	} {
		texte, erreur := b.outil(lecture, c.nom, c.args)
		if !erreur || !strings.Contains(texte, "lecture seule") {
			t.Errorf("%s avec clé en lecture : %v %q", c.nom, erreur, texte)
		}
	}
	if b.lireFichier("Accueil.md") != avant || strings.Contains(b.lireFichier("Projets/Idées.md"), "- [x] Écrire") {
		t.Error("une note a été modifiée par une clé en lecture seule")
	}
	if _, err := os.Stat(filepath.Join(b.dir, "Nouvelle.md")); err == nil {
		t.Error("note créée par une clé en lecture seule")
	}
}

func TestConnecteurOutilsLecture(t *testing.T) {
	b := nouveauBanc(t, nil)
	_, cle := b.creerCle("lecture")
	cas := []struct {
		nom       string
		args      map[string]any
		contient  []string
		absent    []string
		estErreur bool
	}{
		{"search_notes", map[string]any{"query": "idees"}, []string{"Projets/Idées.md"}, nil, false},
		{"search_notes", map[string]any{"query": "equipe", "folder": "Journal", "sort": "date"}, []string{"Journal/2026-12-15.md", "Réunion"}, []string{"Accueil"}, false},
		{"search_notes", map[string]any{"query": "", "tag": "travail"}, []string{"Accueil.md", "Projets/Idées.md"}, nil, false},
		{"search_notes", map[string]any{"query": "x"}, []string{"2 caractères"}, nil, true},
		{"search_notes", map[string]any{"query": "idees", "sort": "hasard"}, []string{"sort"}, nil, true},
		{"read_note", map[string]any{"path": "Projets/Idées.md"}, []string{"# Idées\r\n\r\n- [ ] Écrire"}, nil, false},
		{"read_note", map[string]any{"path": "Absente.md"}, []string{"introuvable"}, nil, true},
		{"read_note", map[string]any{"path": "Pièces jointes/a.png"}, []string{"pas du texte"}, nil, true},
		{"read_note", map[string]any{"path": "Projets"}, []string{"dossier"}, nil, true},
		{"read_note", map[string]any{}, []string{"path"}, nil, true},
		{"list_notes", nil, []string{"Accueil.md\n", "Projets/\n", "Projets/Idées.md\n", "Pièces jointes/a.png\n"}, nil, false},
		{"list_notes", map[string]any{"folder": "Projets"}, []string{"Projets/Idées.md"}, []string{"Accueil"}, false},
		{"list_notes", map[string]any{"folder": "Inexistant"}, []string{"introuvable"}, nil, true},
		{"list_tags", nil, []string{`"travail"`, `"travail/urgent"`}, nil, false},
		{"notes_with_tag", map[string]any{"tag": "#travail"}, []string{"Accueil.md", "Projets/Idées.md"}, nil, false},
		{"notes_with_tag", map[string]any{"tag": "rien"}, []string{"Aucune note"}, nil, false},
		{"list_tasks", nil, []string{`"texte": "- [ ] Écrire le connecteur"`, `"ligne": 3`}, []string{"Lire la spécification"}, false},
		{"list_tasks", map[string]any{"include_done": true}, []string{"Écrire le connecteur", "- [x] Lire la spécification"}, nil, false},
		{"backlinks", map[string]any{"path": "Projets/Idées.md"}, []string{`"chemin": "Accueil.md"`}, nil, false},
		{"get_daily_note", nil, []string{"Journal/2026-12-15.md", "Réunion avec l'équipe."}, nil, false},
		{"get_daily_note", map[string]any{"date": "2026-12-14"}, []string{"Aucune note du jour", "Journal/2026-12-14.md"}, nil, false},
		{"get_daily_note", map[string]any{"date": "15/12/2026"}, []string{"AAAA-MM-JJ"}, nil, true},
	}
	for _, c := range cas {
		texte, erreur := b.outil(cle, c.nom, c.args)
		if erreur != c.estErreur {
			t.Errorf("%s %v : isError = %v (%q)", c.nom, c.args, erreur, texte)
			continue
		}
		for _, s := range c.contient {
			if !strings.Contains(texte, s) {
				t.Errorf("%s %v : %q absent de %q", c.nom, c.args, s, texte)
			}
		}
		for _, s := range c.absent {
			if strings.Contains(texte, s) {
				t.Errorf("%s %v : %q ne devrait pas apparaître", c.nom, c.args, s)
			}
		}
	}

	// Lecture tronquée au-delà de 200 Kio, sans couper un caractère.
	texte, erreur := b.outil(cle, "read_note", map[string]any{"path": "Grand.md"})
	if erreur || !strings.Contains(texte, "[Contenu tronqué : 200 Kio affichés sur 300 Kio.]") {
		t.Errorf("troncature : %v %q", erreur, texte[len(texte)-80:])
	}
	if !strings.HasPrefix(texte, strings.Repeat("é", 100<<10)) {
		t.Error("contenu tronqué incorrect")
	}

	// Dossier du journal réglé dans les préférences.
	w := b.api("PUT", "/api/preferences", `{"preferences":{"ordre":{},"favoris":[],"journal":{"dossier":"Projets"}},"version":""}`)
	if w.Code != http.StatusOK {
		t.Fatalf("préférences : %d %s", w.Code, w.Body)
	}
	if texte, _ := b.outil(cle, "get_daily_note", nil); !strings.Contains(texte, "Projets/2026-12-15.md") {
		t.Errorf("dossier du journal ignoré : %q", texte)
	}

	// Aucune lecture n'a modifié de fichier.
	for p, c := range notesConnecteur {
		if b.lireFichier(p) != c {
			t.Errorf("%s modifié par une lecture", p)
		}
	}
}

func TestConnecteurCheminsPieges(t *testing.T) {
	b := nouveauBanc(t, nil)
	_, cle := b.creerCle("ecriture")
	if err := os.MkdirAll(filepath.Join(b.dir, ".trash"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(b.dir, ".trash", "Vieille.md"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	pieges := []string{
		"../etc/passwd", "../../x.md", "/etc/passwd", "/tmp/x.md", "Projets/../../x.md", "./Accueil.md",
		".notes-app/connecteurs.json", ".notes-app/preferences.json", ".trash/Vieille.md", "Projets/.cache.md",
		"a\\..\\b.md", "",
	}
	for _, p := range pieges {
		for _, c := range []struct {
			nom  string
			args map[string]any
		}{
			{"read_note", map[string]any{"path": p}},
			{"backlinks", map[string]any{"path": p}},
			{"list_notes", map[string]any{"folder": p + "/x"}},
			{"search_notes", map[string]any{"query": "secret", "folder": p + "/x"}},
			{"create_note", map[string]any{"path": p, "content": "x"}},
			{"append_to_note", map[string]any{"path": p, "text": "x"}},
			{"set_task", map[string]any{"path": p, "line": 1, "expected_text": "x", "done": true}},
		} {
			texte, erreur := b.outil(cle, c.nom, c.args)
			if !erreur || strings.Contains(texte, "secret") || strings.Contains(texte, "empreinte") {
				t.Errorf("%s(%q) accepté : %q", c.nom, p, texte)
			}
		}
	}
	if b.lireFichier(".trash/Vieille.md") != "secret" {
		t.Error(".trash modifié")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(b.dir), "x.md")); err == nil {
		t.Error("fichier écrit hors du dossier des notes")
	}
}

func TestConnecteurEcriture(t *testing.T) {
	b := nouveauBanc(t, nil)
	_, cle := b.creerCle("ecriture")

	// create_note : crée les dossiers, n'écrase jamais.
	texte, erreur := b.outil(cle, "create_note", map[string]any{"path": "Inbox/Sous dossier/Idée (1).md", "content": "# Idée\r\nligne\n"})
	if erreur {
		t.Fatalf("création : %q", texte)
	}
	if b.lireFichier("Inbox/Sous dossier/Idée (1).md") != "# Idée\r\nligne\n" {
		t.Error("contenu créé différent")
	}
	avant := b.lireFichier("Accueil.md")
	texte, erreur = b.outil(cle, "create_note", map[string]any{"path": "Accueil.md", "content": "écrasé"})
	if !erreur || !strings.Contains(texte, "rien n'a été écrasé") {
		t.Errorf("écrasement : %v %q", erreur, texte)
	}
	if b.lireFichier("Accueil.md") != avant {
		t.Fatal("create_note a écrasé une note")
	}
	for _, p := range []string{"Note.txt", "Image.png", "Nom#interdit.md"} {
		if _, erreur := b.outil(cle, "create_note", map[string]any{"path": p, "content": "x"}); !erreur {
			t.Errorf("create_note(%q) accepté", p)
		}
	}
	if _, erreur := b.outil(cle, "create_note", map[string]any{"path": "Sans contenu.md"}); !erreur {
		t.Error("create_note sans contenu accepté")
	}

	// append_to_note : CRLF respecté, reste du fichier identique octet pour octet.
	origIdees := notesConnecteur["Projets/Idées.md"]
	if _, erreur := b.outil(cle, "append_to_note", map[string]any{"path": "Projets/Idées.md", "text": "- [ ] Nouvelle tâche\nDeuxième ligne"}); erreur {
		t.Fatal("ajout refusé")
	}
	attendu := origIdees + "- [ ] Nouvelle tâche\r\nDeuxième ligne\r\n"
	if got := b.lireFichier("Projets/Idées.md"); got != attendu {
		t.Errorf("ajout CRLF :\n%q\nattendu\n%q", got, attendu)
	}
	// Historique : la version précédente est conservée.
	w := b.api("GET", "/api/historique?chemin="+q("Projets/Idées.md"), "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"id"`) {
		t.Errorf("historique après ajout : %d %s", w.Code, w.Body)
	}
	// Fichier LF sans saut de ligne final.
	if err := os.WriteFile(filepath.Join(b.dir, "SansFin.md"), []byte("a\nb"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, erreur := b.outil(cle, "append_to_note", map[string]any{"path": "SansFin.md", "text": "c\r\n"}); erreur {
		t.Fatal("ajout refusé")
	}
	if got := b.lireFichier("SansFin.md"); got != "a\nb\nc\n" {
		t.Errorf("ajout LF : %q", got)
	}
	if _, erreur := b.outil(cle, "append_to_note", map[string]any{"path": "Absente.md", "text": "x"}); !erreur {
		t.Error("ajout à une note absente accepté")
	}

	// set_task : coche la bonne ligne, un seul octet change.
	avant = b.lireFichier("Projets/Idées.md")
	if texte, erreur := b.outil(cle, "set_task", map[string]any{"path": "Projets/Idées.md", "line": 3,
		"expected_text": "- [ ] Écrire le connecteur", "done": true}); erreur {
		t.Fatalf("set_task : %q", texte)
	}
	apres := b.lireFichier("Projets/Idées.md")
	if apres != strings.Replace(avant, "- [ ] Écrire", "- [x] Écrire", 1) {
		t.Errorf("set_task : %q", apres)
	}
	// Ligne qui a changé : conflit, rien écrit.
	texte, erreur = b.outil(cle, "set_task", map[string]any{"path": "Projets/Idées.md", "line": 3,
		"expected_text": "- [ ] Autre chose", "done": true})
	if !erreur || !strings.Contains(texte, "changé") {
		t.Errorf("set_task en conflit : %v %q", erreur, texte)
	}
	if b.lireFichier("Projets/Idées.md") != apres {
		t.Error("set_task en conflit a écrit")
	}
	// Ligne inexistante, ou qui n'est pas une tâche : message clair (pas « la note a changé »).
	for _, ligne := range []int{1, 999} {
		texte, erreur = b.outil(cle, "set_task", map[string]any{"path": "Projets/Idées.md", "line": ligne,
			"expected_text": "- [ ] x", "done": true})
		if !erreur || !strings.Contains(texte, "Tâche introuvable à la ligne") || strings.Contains(texte, "changé") {
			t.Errorf("set_task ligne %d : %v %q", ligne, erreur, texte)
		}
	}
	if b.lireFichier("Projets/Idées.md") != apres {
		t.Error("set_task sur une ligne inexistante a écrit")
	}
	if _, erreur := b.outil(cle, "set_task", map[string]any{"path": "Projets/Idées.md", "line": 3}); !erreur {
		t.Error("set_task incomplet accepté")
	}
}

func TestConnecteurAuthentification(t *testing.T) {
	b := nouveauBanc(t, nil)
	id, cle := b.creerCle("lecture")
	ping := `{"jsonrpc":"2.0","id":1,"method":"ping"}`

	w := b.brut("POST", "/mcp", ping, nil)
	if w.Code != http.StatusUnauthorized || !strings.HasPrefix(w.Header().Get("WWW-Authenticate"), "Bearer") {
		t.Errorf("sans clé : %d %q", w.Code, w.Header().Get("WWW-Authenticate"))
	}
	// Un cookie de session ne suffit pas.
	w = b.brut("POST", "/mcp", ping, func(r *http.Request) { r.AddCookie(b.cookie) })
	if w.Code != http.StatusUnauthorized {
		t.Errorf("avec cookie seul : %d", w.Code)
	}
	if w := b.brut("POST", "/mcp", ping, bearer(cle)); w.Code != http.StatusOK {
		t.Fatalf("clé valide : %d", w.Code)
	}
	// Clé dans le chemin.
	if w := b.brut("POST", "/mcp/"+cle, ping, nil); w.Code != http.StatusOK {
		t.Errorf("clé dans le chemin : %d %s", w.Code, w.Body)
	}
	// Schéma « bearer » en minuscules accepté.
	if w := b.brut("POST", "/mcp", ping, func(r *http.Request) { r.Header.Set("Authorization", "bearer "+cle) }); w.Code != http.StatusOK {
		t.Errorf("bearer minuscule : %d", w.Code)
	}
	// La clé n'apparaît jamais dans le journal.
	if strings.Contains(b.journal.String(), cle) {
		t.Error("clé présente dans le journal")
	}
	if !strings.Contains(b.journal.String(), "/mcp/…") {
		t.Errorf("chemin masqué absent du journal : %s", b.journal)
	}

	// Révocation.
	if w := b.api("POST", "/api/connecteurs/supprimer", jsonCorps(map[string]string{"id": id})); w.Code != http.StatusOK {
		t.Fatalf("révocation : %d", w.Code)
	}
	if w := b.brut("POST", "/mcp", ping, bearer(cle)); w.Code != http.StatusUnauthorized ||
		!strings.Contains(w.Header().Get("WWW-Authenticate"), "invalid_token") {
		t.Errorf("clé révoquée : %d", w.Code)
	}
	if w := b.api("POST", "/api/connecteurs/supprimer", jsonCorps(map[string]string{"id": id})); w.Code != http.StatusNotFound {
		t.Errorf("double révocation : %d", w.Code)
	}

	// Limiteur dédié : après 5 échecs (dont la clé révoquée ci-dessus),
	// l'adresse est bloquée…
	_, cle2 := b.creerCle("lecture")
	faux := strings.Repeat("A", 43)
	for i := range 4 {
		if w := b.brut("POST", "/mcp", ping, bearer(faux)); w.Code != http.StatusUnauthorized {
			t.Fatalf("essai %d : %d", i, w.Code)
		}
	}
	w = b.brut("POST", "/mcp", ping, bearer(faux))
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" {
		t.Errorf("adresse non bloquée : %d", w.Code)
	}
	// … mais une clé valide passe toujours, même depuis cette adresse…
	if w := b.brut("POST", "/mcp", ping, bearer(cle2)); w.Code != http.StatusOK {
		t.Errorf("clé valide refusée depuis une adresse bloquée : %d", w.Code)
	}
	// … sans bloquer une autre adresse, ni la connexion depuis la même adresse.
	if w := b.brut("POST", "/mcp", ping, func(r *http.Request) { bearer(cle2)(r); r.RemoteAddr = "192.0.2.9:1" }); w.Code != http.StatusOK {
		t.Errorf("autre adresse bloquée : %d", w.Code)
	}
	w = requete(b.h, "POST", "/api/connexion", corpsConnexion("moi", "secret très long", ""), func(r *http.Request) { r.RemoteAddr = "198.51.100.7:1" })
	if w.Code != http.StatusOK {
		t.Errorf("connexion bloquée par le limiteur du connecteur : %d", w.Code)
	}
	if strings.Contains(b.journal.String(), faux) {
		t.Error("clé fausse présente dans le journal")
	}
}

func TestConnecteurOrigine(t *testing.T) {
	b := nouveauBanc(t, nil)
	_, cle := b.creerCle("lecture")
	ping := `{"jsonrpc":"2.0","id":1,"method":"ping"}`
	for _, c := range []struct {
		origine string
		statut  int
	}{
		{"", http.StatusOK},
		{origine, http.StatusOK},
		{"https://attaquant.exemple", http.StatusForbidden},
		{"http://localhost:8080", http.StatusForbidden},
		{"null", http.StatusForbidden},
	} {
		w := b.brut("POST", "/mcp", ping, func(r *http.Request) {
			bearer(cle)(r)
			if c.origine != "" {
				r.Header.Set("Origin", c.origine)
			}
		})
		if w.Code != c.statut {
			t.Errorf("Origin %q : %d, attendu %d", c.origine, w.Code, c.statut)
		}
	}
	// L'exemption ne vaut que pour /mcp : le reste de l'API exige toujours Origin.
	w := requete(b.h, "POST", "/api/connecteurs", jsonCorps(map[string]string{"nom": "x", "droits": "lecture"}), func(r *http.Request) {
		r.AddCookie(b.cookie)
		r.Header.Del("Origin")
	})
	if w.Code != http.StatusForbidden {
		t.Errorf("gestion des clés sans Origin : %d", w.Code)
	}
	if !estCheminMCP("/mcp") || !estCheminMCP("/mcp/"+cle) || estCheminMCP("/mcp/../api/fichier") ||
		estCheminMCP("/mcp/a/b") || estCheminMCP("/mcpx") || estCheminMCP("/api/mcp") {
		t.Error("estCheminMCP")
	}
}

func TestConnecteurGestion(t *testing.T) {
	b := nouveauBanc(t, nil)
	// Session requise.
	for _, c := range []struct{ m, p, corps string }{
		{"GET", "/api/connecteurs", ""},
		{"POST", "/api/connecteurs", `{"nom":"x","droits":"lecture","motDePasse":"secret très long"}`},
		{"POST", "/api/connecteurs/supprimer", `{"id":"x"}`},
	} {
		if w := requete(b.h, c.m, c.p, c.corps, nil); w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s sans session : %d", c.m, c.p, w.Code)
		}
	}
	// Validation.
	for _, corps := range []string{
		`{"nom":"","droits":"lecture","motDePasse":"secret très long"}`,
		`{"nom":"x","droits":"admin","motDePasse":"secret très long"}`,
		`{"nom":"` + strings.Repeat("a", 81) + `","droits":"lecture","motDePasse":"secret très long"}`,
		`{"nom":"a\u0000b","droits":"lecture","motDePasse":"secret très long"}`,
		`{"nom":"x","droits":"lecture","dossier":"Inbox","motDePasse":"secret très long"}`,
		`{"nom":"x","droits":"ecriture","dossier":"../x","motDePasse":"secret très long"}`,
		`{"nom":"x","droits":"ecriture","dossier":".notes-app","motDePasse":"secret très long"}`,
	} {
		if w := b.api("POST", "/api/connecteurs", corps); w.Code != http.StatusBadRequest {
			t.Errorf("%s : %d", corps, w.Code)
		}
	}
	_, cle := b.creerCle("ecriture")
	// Liste : ni clé ni empreinte ; dernière utilisation notée.
	b.rpc(cle, "ping", nil)
	w := b.api("GET", "/api/connecteurs", "")
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), cle) || strings.Contains(w.Body.String(), "empreinte") {
		t.Fatalf("liste : %d %s", w.Code, w.Body)
	}
	var l struct {
		Connecteurs []struct {
			Nom, Droits, Cree   string
			DerniereUtilisation *string
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &l); err != nil || len(l.Connecteurs) != 1 {
		t.Fatalf("liste : %s", w.Body)
	}
	if c := l.Connecteurs[0]; c.Nom != "Assistant ecriture" || c.Droits != "ecriture" || c.DerniereUtilisation == nil {
		t.Errorf("liste : %+v", c)
	}
	// Fichier 0600, sans la clé.
	info, err := os.Stat(filepath.Join(b.dir, ".notes-app", "connecteurs.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("droits du fichier : %v %v", info, err)
	}
	if strings.Contains(b.lireFichier(".notes-app/connecteurs.json"), cle) {
		t.Error("clé enregistrée en clair")
	}
	// Infos.
	if w := b.api("GET", "/api/infos", ""); !strings.Contains(w.Body.String(), `"connecteurIA":true`) {
		t.Errorf("infos : %s", w.Body)
	}
}

func TestConnecteurDesactive(t *testing.T) {
	_, h, _ := nouveauServeurDans(t, t.TempDir(), false, nil, notesConnecteur, nil) // ConnecteurIA = false
	for _, c := range []struct{ m, p string }{
		{"POST", "/mcp"}, {"GET", "/mcp"}, {"POST", "/mcp/" + strings.Repeat("A", 43)}, {"GET", "/mcp/x/y"},
	} {
		w := requete(h, c.m, c.p, `{"jsonrpc":"2.0","id":1,"method":"ping"}`, func(r *http.Request) { r.Header.Del("Origin") })
		if w.Code != http.StatusNotFound {
			t.Errorf("%s %s désactivé : %d", c.m, c.p, w.Code)
		}
	}
	w := requete(h, "POST", "/api/connexion", corpsConnexion("moi", "secret très long", ""), nil)
	ck := cookieSession(t, w)
	avec := func(r *http.Request) { r.AddCookie(ck) }
	if w := requete(h, "GET", "/api/connecteurs", "", avec); w.Code != http.StatusNotFound {
		t.Errorf("gestion désactivée : %d", w.Code)
	}
	if w := requete(h, "GET", "/api/infos", "", avec); !strings.Contains(w.Body.String(), `"connecteurIA":false`) {
		t.Errorf("infos : %s", w.Body)
	}
}

func TestConnecteurMotDePasseChange(t *testing.T) {
	dir := t.TempDir()
	b := nouveauBancDans(t, dir, notesConnecteur, nil)
	_, cle := b.creerCle("lecture")
	ping := `{"jsonrpc":"2.0","id":1,"method":"ping"}`
	if w := b.brut("POST", "/mcp", ping, bearer(cle)); w.Code != http.StatusOK {
		t.Fatalf("avant : %d", w.Code)
	}
	// Redémarrage avec le même mot de passe : la clé reste valable.
	b2 := nouveauBancDans(t, dir, nil, nil)
	if w := b2.brut("POST", "/mcp", ping, bearer(cle)); w.Code != http.StatusOK {
		t.Errorf("après redémarrage : %d", w.Code)
	}
	// Nouveau mot de passe : toutes les clés sont invalides.
	b3 := nouveauBancDans(t, dir, nil, func(c *config.Config) {
		c.EmpreinteMotDePasse = empreinteRapide("autre mot de passe")
	})
	if w := b3.brut("POST", "/mcp", ping, bearer(cle)); w.Code != http.StatusUnauthorized {
		t.Errorf("après changement de mot de passe : %d", w.Code)
	}
}

func TestConnecteurCorpsTropGros(t *testing.T) {
	b := nouveauBanc(t, nil)
	_, cle := b.creerCle("ecriture")
	contenu := strings.Repeat("a", 1<<20)
	corps := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"create_note","arguments":{"path":"Gros.md","content":%q}}}`, contenu)
	w := b.brut("POST", "/mcp", corps, bearer(cle))
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("corps trop gros : %d", w.Code)
	}
	if _, err := os.Stat(filepath.Join(b.dir, "Gros.md")); err == nil {
		t.Error("note créée malgré un corps trop gros")
	}
	// Même limite avec la clé dans le chemin.
	if w := b.brut("POST", "/mcp/"+cle, corps, nil); w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("corps trop gros (clé dans le chemin) : %d", w.Code)
	}
}

func TestConnecteurConcurrenceBornee(t *testing.T) {
	b := nouveauBanc(t, nil)
	_, cle := b.creerCle("lecture")
	ancien := attenteConnecteur
	attenteConnecteur = 10 * time.Millisecond
	t.Cleanup(func() { attenteConnecteur = ancien })
	for range maxRequetesConnecteur {
		b.s.placesConnecteur <- struct{}{}
	}
	w := b.brut("POST", "/mcp", `{"jsonrpc":"2.0","id":1,"method":"ping"}`, bearer(cle))
	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("serveur saturé : %d", w.Code)
	}
	for range maxRequetesConnecteur {
		<-b.s.placesConnecteur
	}
	if w := b.brut("POST", "/mcp", `{"jsonrpc":"2.0","id":1,"method":"ping"}`, bearer(cle)); w.Code != http.StatusOK {
		t.Errorf("après libération : %d", w.Code)
	}
}

func TestConnecteurJournalVariantesChemin(t *testing.T) {
	b := nouveauBanc(t, func(c *config.Config) { c.Partage = true })
	_, cle := b.creerCle("lecture")
	jeton := "AbCdEf0123456789_-AbCdEf0123456789_-abcdefg"
	ping := `{"jsonrpc":"2.0","id":1,"method":"ping"}`
	for _, secret := range []string{cle, jeton} {
		for _, p := range []string{"mcp", "MCP", "partage", "PARTAGE", "api/public"} {
			for _, chemin := range []string{
				"/" + p + "//" + secret, "//" + p + "/" + secret, "/x/../" + p + "/" + secret, "/" + p + "/" + secret,
			} {
				for _, m := range []string{"GET", "POST"} {
					b.brut(m, chemin, ping, nil) // POST sans Origin : refus 403 journalisé (WARN)
				}
			}
		}
	}
	if j := b.journal.String(); strings.Contains(j, cle) || strings.Contains(j, jeton) {
		t.Errorf("secret présent dans le journal :\n%s", j)
	}
	if !strings.Contains(b.journal.String(), "level=WARN") {
		t.Error("le refus d'origine aurait dû être journalisé")
	}
	for entree, attendu := range map[string]string{
		"/mcp//" + cle:         "/mcp//…",
		"//mcp/" + cle:         "//mcp/…",
		"/x/../mcp/" + cle:     "/x/../mcp/…",
		"/MCP/" + cle:          "/MCP/…",
		"/Partage/court":       "/Partage/…",
		"/api/x/" + cle + "/y": "/api/x/…/y",
		"/api/fichier":         "/api/fichier",
		"/mcp":                 "/mcp",
	} {
		if got := cheminJournal(entree); got != attendu {
			t.Errorf("cheminJournal(%q) = %q, attendu %q", entree, got, attendu)
		}
	}
}

func TestConnecteurCreationExigeMotDePasse(t *testing.T) {
	b := nouveauBanc(t, nil)
	for _, corps := range []string{
		`{"nom":"x","droits":"lecture"}`,
		`{"nom":"x","droits":"lecture","motDePasse":"faux"}`,
	} {
		w := b.api("POST", "/api/connecteurs", corps)
		if w.Code != http.StatusForbidden {
			t.Errorf("%s : %d", corps, w.Code)
		}
	}
	if w := b.api("GET", "/api/connecteurs", ""); strings.Contains(w.Body.String(), `"nom":"x"`) {
		t.Error("clé créée sans mot de passe")
	}
	// Échecs comptés par le limiteur de la connexion (2 déjà, 3 de plus → bloqué).
	for range 3 {
		b.api("POST", "/api/connecteurs", `{"nom":"x","droits":"lecture","motDePasse":"faux"}`)
	}
	if w := b.api("POST", "/api/connecteurs", `{"nom":"x","droits":"lecture","motDePasse":"secret très long"}`); w.Code != http.StatusTooManyRequests {
		t.Errorf("limiteur de connexion non appliqué : %d", w.Code)
	}
	if w := requete(b.h, "POST", "/api/connexion", corpsConnexion("moi", "secret très long", ""), nil); w.Code != http.StatusTooManyRequests {
		t.Errorf("connexion depuis la même adresse : %d", w.Code)
	}
	if strings.Contains(b.journal.String(), "secret très long") || strings.Contains(b.journal.String(), "faux") {
		t.Error("mot de passe dans le journal")
	}
}

func TestConnecteurCreationAvecTOTP(t *testing.T) {
	s, h, _ := nouveauServeurDans(t, t.TempDir(), true, nil, nil, func(c *config.Config) { c.ConnecteurIA = true })
	t0 := time.Unix(1_800_000_000, 0)
	s.maintenant = func() time.Time { return t0 }
	code, _ := totp.GenerateCode(secretOTP, t0)
	w := requete(h, "POST", "/api/connexion", corpsConnexion("moi", "secret très long", code), nil)
	ck := cookieSession(t, w)
	avec := func(r *http.Request) { r.AddCookie(ck) }
	if w := requete(h, "POST", "/api/connecteurs", `{"nom":"x","droits":"lecture","motDePasse":"secret très long"}`, avec); w.Code != http.StatusForbidden {
		t.Errorf("sans code TOTP : %d", w.Code)
	}
	if w := requete(h, "POST", "/api/connecteurs", `{"nom":"x","droits":"lecture","motDePasse":"secret très long","code":"000000"}`, avec); w.Code != http.StatusForbidden {
		t.Errorf("mauvais code TOTP : %d", w.Code)
	}
	// Le code de la connexion ne peut pas être rejoué : message distinct,
	// traduit, avec un code d'erreur reconnu par l'interface.
	w = requete(h, "POST", "/api/connecteurs", `{"nom":"x","droits":"lecture","motDePasse":"secret très long","code":"`+code+`"}`, func(r *http.Request) {
		r.AddCookie(ck)
		r.Header.Set("X-Langue", "de")
	})
	var e map[string]string
	_ = json.Unmarshal(w.Body.Bytes(), &e)
	if w.Code != http.StatusForbidden || e["code"] != codeErreurCodeDejaUtilise || !strings.Contains(e["erreur"], "nächsten Code") {
		t.Errorf("code déjà utilisé : %d %s", w.Code, w.Body)
	}
	// Mauvais mot de passe avec ce code : message générique (pas d'indice).
	w = requete(h, "POST", "/api/connecteurs", `{"nom":"x","droits":"lecture","motDePasse":"faux","code":"`+code+`"}`, avec)
	if w.Code != http.StatusForbidden || strings.Contains(w.Body.String(), codeErreurCodeDejaUtilise) {
		t.Errorf("mauvais mot de passe, code déjà utilisé : %d %s", w.Code, w.Body)
	}
	// Code de la période suivante : accepté.
	t1 := t0.Add(30 * time.Second)
	s.maintenant = func() time.Time { return t1 }
	code, _ = totp.GenerateCode(secretOTP, t1)
	if w := requete(h, "POST", "/api/connecteurs", `{"nom":"x","droits":"lecture","motDePasse":"secret très long","code":"`+code+`"}`, avec); w.Code != http.StatusOK {
		t.Errorf("bon code TOTP : %d %s", w.Code, w.Body)
	}
}

func TestConnecteurLotsEtTailleReponse(t *testing.T) {
	notes := map[string]string{"Guillemets.md": strings.Repeat(`"`, 200<<10), "Accueil.md": "x\n"}
	b := nouveauBancDans(t, t.TempDir(), notes, nil)
	_, cle := b.creerCle("lecture")
	appel := func(id int) string {
		return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":"read_note","arguments":{"path":"Guillemets.md"}}}`, id)
	}
	// Plus de 5 appels d'outils dans un lot : refusé.
	var six []string
	for i := range 6 {
		six = append(six, appel(i))
	}
	w := b.brut("POST", "/mcp", "["+strings.Join(six, ",")+"]", bearer(cle))
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil || codeErreur(t, m) != -32600 {
		t.Errorf("lot de 6 appels : %s", w.Body.String()[:min(200, w.Body.Len())])
	}
	// 5 lectures de ~400 Kio une fois encodées : la réponse reste sous 1 Mio,
	// les réponses en trop sont remplacées par une erreur claire.
	w = b.brut("POST", "/mcp", "["+strings.Join(six[:5], ",")+"]", bearer(cle))
	if w.Body.Len() > 1<<20 {
		t.Errorf("réponse de %d octets", w.Body.Len())
	}
	var lot []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &lot); err != nil || len(lot) != 5 {
		t.Fatalf("lot : %v", err)
	}
	trop := 0
	for _, r := range lot {
		if e, ok := r["error"].(map[string]any); ok && strings.Contains(e["message"].(string), "Réponse trop grande") {
			trop++
		}
	}
	if trop != 3 {
		t.Errorf("%d réponses remplacées, 3 attendues", trop)
	}
}

func TestConnecteurQuotaEcriture(t *testing.T) {
	b := nouveauBanc(t, nil)
	_, cle := b.creerCle("ecriture")
	_, autre := b.creerCle("ecriture")
	for i := range 30 {
		if texte, erreur := b.outil(cle, "append_to_note", map[string]any{"path": "Accueil.md", "text": fmt.Sprint(i)}); erreur {
			t.Fatalf("écriture %d : %q", i, texte)
		}
	}
	texte, erreur := b.outil(cle, "append_to_note", map[string]any{"path": "Accueil.md", "text": "trop"})
	if !erreur || !strings.Contains(texte, "trop de modifications") {
		t.Errorf("quota non appliqué : %q", texte)
	}
	if strings.Contains(b.lireFichier("Accueil.md"), "trop") {
		t.Error("écriture faite malgré le quota")
	}
	// La lecture et les autres clés ne sont pas concernées.
	if _, erreur := b.outil(cle, "read_note", map[string]any{"path": "Accueil.md"}); erreur {
		t.Error("lecture bloquée par le quota d'écriture")
	}
	if _, erreur := b.outil(autre, "append_to_note", map[string]any{"path": "Accueil.md", "text": "autre"}); erreur {
		t.Error("quota partagé entre clés")
	}
}

func TestConnecteurDossierEcriture(t *testing.T) {
	b := nouveauBanc(t, nil)
	// Dossier absent, fichier, ou lien symbolique : refusés à la création de la clé.
	if err := os.WriteFile(filepath.Join(b.dir, "Fichier.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("Projets", filepath.Join(b.dir, "Lien")); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ dossier, message string }{
		{"Inbox", "n'existe pas"},
		{"Fichier.md", "n'est pas un dossier"},
		{"Lien", "n'est pas un dossier"},
	} {
		w := b.api("POST", "/api/connecteurs", jsonCorps(map[string]string{"nom": "x", "droits": "ecriture",
			"dossier": c.dossier, "motDePasse": "secret très long"}))
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), c.message) {
			t.Errorf("dossier %q : %d %s", c.dossier, w.Code, w.Body)
		}
	}
	if w := b.api("POST", "/api/dossier", `{"chemin":"Inbox"}`); w.Code != http.StatusOK && w.Code != http.StatusCreated {
		t.Fatalf("création du dossier : %d %s", w.Code, w.Body)
	}
	_, cle := b.creerCleDossier("ecriture", "Inbox/")
	if texte, erreur := b.outil(cle, "create_note", map[string]any{"path": "Inbox/Idée.md", "content": "- [ ] a\n"}); erreur {
		t.Fatalf("création dans le dossier : %q", texte)
	}
	if _, erreur := b.outil(cle, "append_to_note", map[string]any{"path": "Inbox/Idée.md", "text": "b"}); erreur {
		t.Error("ajout dans le dossier refusé")
	}
	if _, erreur := b.outil(cle, "set_task", map[string]any{"path": "Inbox/Idée.md", "line": 1, "expected_text": "- [ ] a", "done": true}); erreur {
		t.Error("tâche dans le dossier refusée")
	}
	avant := b.lireFichier("Projets/Idées.md")
	for _, c := range []struct {
		nom  string
		args map[string]any
	}{
		{"create_note", map[string]any{"path": "Ailleurs.md", "content": "x"}},
		{"create_note", map[string]any{"path": "Inboxe/x.md", "content": "x"}},
		{"append_to_note", map[string]any{"path": "Projets/Idées.md", "text": "x"}},
		{"set_task", map[string]any{"path": "Projets/Idées.md", "line": 3, "expected_text": "- [ ] Écrire le connecteur", "done": true}},
	} {
		texte, erreur := b.outil(cle, c.nom, c.args)
		if !erreur || !strings.Contains(texte, "« Inbox »") {
			t.Errorf("%s %v hors du dossier : %v %q", c.nom, c.args, erreur, texte)
		}
	}
	if b.lireFichier("Projets/Idées.md") != avant {
		t.Error("note hors du dossier modifiée")
	}
	// Les refus hors du dossier ne consomment pas le quota d'écriture.
	for range 35 { // plus que le quota (30 par minute)
		b.outil(cle, "append_to_note", map[string]any{"path": "Projets/Idées.md", "text": "x"})
	}
	if texte, erreur := b.outil(cle, "append_to_note", map[string]any{"path": "Inbox/Idée.md", "text": "c"}); erreur {
		t.Errorf("quota consommé par des refus : %q", texte)
	}
	// Lecture globale.
	if _, erreur := b.outil(cle, "read_note", map[string]any{"path": "Projets/Idées.md"}); erreur {
		t.Error("lecture hors du dossier refusée")
	}
	if w := b.api("GET", "/api/connecteurs", ""); !strings.Contains(w.Body.String(), `"dossier":"Inbox"`) {
		t.Errorf("dossier absent de la liste : %s", w.Body)
	}
	m := b.rpc(cle, "initialize", map[string]any{"protocolVersion": "2025-11-25"})
	if !strings.Contains(m["result"].(map[string]any)["instructions"].(string), "« Inbox »") {
		t.Error("instructions sans le dossier")
	}
}

func TestConnecteurAuditEcritures(t *testing.T) {
	b := nouveauBanc(t, nil)
	id, cle := b.creerCle("ecriture")
	b.outil(cle, "create_note", map[string]any{"path": "Audit.md", "content": "x"})
	b.outil(cle, "append_to_note", map[string]any{"path": "Audit.md", "text": "y"})
	j := b.journal.String()
	for _, outil := range []string{"create_note", "append_to_note"} {
		if !strings.Contains(j, `msg="connecteur IA : modification" cle=`+id+" outil="+outil+" chemin=Audit.md") {
			t.Errorf("%s non journalisé :\n%s", outil, j)
		}
	}
	if strings.Contains(j, cle) {
		t.Error("clé dans le journal")
	}
}

func TestConnecteurNormalisationUnicode(t *testing.T) {
	notes := map[string]string{
		"Café.md":   "nfd\n",
		"Été/a.md": "nfd\n",
	}
	b := nouveauBancDans(t, t.TempDir(), notes, nil)
	_, cle := b.creerCle("ecriture")
	for _, p := range []string{"Café.md", "Été/b.md"} {
		texte, erreur := b.outil(cle, "create_note", map[string]any{"path": p, "content": "x"})
		if !erreur || !strings.Contains(texte, "codage des accents") {
			t.Errorf("%q : %v %q", p, erreur, texte)
		}
		if _, err := os.Stat(filepath.Join(b.dir, p)); err == nil {
			t.Errorf("%q créé en double", p)
		}
	}
	// Même forme que l'existant : le dossier NFD est réutilisé.
	if texte, erreur := b.outil(cle, "create_note", map[string]any{"path": "Été/b.md", "content": "x"}); erreur {
		t.Errorf("création dans le dossier existant : %q", texte)
	}
}

func TestConnecteurRafaleParallele(t *testing.T) {
	b := nouveauBanc(t, nil)
	ping := `{"jsonrpc":"2.0","id":1,"method":"ping"}`
	faux := strings.Repeat("B", 43)
	codes := make(chan int, 40)
	var wg sync.WaitGroup
	for range 40 {
		wg.Go(func() { codes <- b.brut("POST", "/mcp", ping, bearer(faux)).Code })
	}
	wg.Wait()
	close(codes)
	refus := 0
	for c := range codes {
		if c == http.StatusUnauthorized {
			refus++
		}
	}
	if refus > 5 {
		t.Errorf("%d essais traités en rafale (5 au plus attendus)", refus)
	}
}

// Recette 3 : messages directs (sans « Demande invalide. ») pour un dossier
// de clé absent ou qui n'est pas un dossier, et durée de partage lisible,
// dans les quatre langues.
func TestMessagesDossierCleEtDuree(t *testing.T) {
	b := nouveauBanc(t, nil)
	w := b.api("POST", "/api/connecteurs", jsonCorps(map[string]string{"nom": "x", "droits": "ecriture",
		"dossier": "Inbox", "motDePasse": "secret très long"}))
	var m map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil || w.Code != http.StatusBadRequest ||
		m["erreur"] != "Le dossier « Inbox » n'existe pas : créez-le d'abord." {
		t.Errorf("dossier absent : %d %s", w.Code, w.Body)
	}
	attendus := map[string][2]string{
		"en": {"The folder “Inbox” does not exist: create it first.", "“30j” (30 days)"},
		"es": {"La carpeta «Inbox» no existe: créala primero.", "«30j» (30 días)"},
		"de": {"Der Ordner „Inbox“ existiert nicht: Legen Sie ihn zuerst an.", "„30j“ (30 Tage)"},
	}
	for langue, a := range attendus {
		if got := traduireMessage(langue, "Le dossier « Inbox » n'existe pas : créez-le d'abord."); got != a[0] {
			t.Errorf("%s : %q", langue, got)
		}
		if got := traduireMessage(langue, "« Note.md » n'est pas un dossier."); !strings.Contains(got, "Note.md") || strings.Contains(got, "n'est pas") {
			t.Errorf("%s (pas un dossier) : %q", langue, got)
		}
		duree := traduireMessage(langue, "Durée invalide : choisissez « 1j » (1 jour), « 7j » (7 jours), « 30j » (30 jours) ou « illimite » (sans limite).")
		if !strings.Contains(duree, a[1]) {
			t.Errorf("%s (durée) : %q", langue, duree)
		}
	}
}
