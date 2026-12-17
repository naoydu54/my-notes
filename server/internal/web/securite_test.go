package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"

	"notes-app/server/internal/auth"
	"notes-app/server/internal/auth/webauthntest"
	"notes-app/server/internal/config"
)

const (
	uaIPhone  = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1"
	uaWindows = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

// seConnecterDepuis ouvre une session avec un User-Agent et une adresse donnés.
func seConnecterDepuis(t *testing.T, h http.Handler, ua, adresse, mdp string) (*http.Cookie, map[string]any, int) {
	t.Helper()
	w := requete(h, "POST", "/api/connexion", corpsConnexion("moi", mdp, ""), func(r *http.Request) {
		r.Header.Set("User-Agent", ua)
		r.RemoteAddr = adresse
	})
	var rep map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &rep)
	if w.Code != http.StatusOK {
		return nil, rep, w.Code
	}
	return cookieSession(t, w), rep, w.Code
}

func avecCookie(c *http.Cookie) func(*http.Request) {
	return func(r *http.Request) { r.AddCookie(c) }
}

type sessionListee struct {
	ID         string `json:"id"`
	Systeme    string `json:"systeme"`
	Navigateur string `json:"navigateur"`
	IP         string `json:"ip"`
	Courante   bool   `json:"courante"`
}

func listerSessionsHTTP(t *testing.T, h http.Handler, c *http.Cookie) ([]sessionListee, map[string]int64, string) {
	t.Helper()
	w := requete(h, "GET", "/api/sessions", "", avecCookie(c))
	if w.Code != http.StatusOK {
		t.Fatalf("liste des sessions : %d %s", w.Code, w.Body)
	}
	var rep struct {
		Sessions  []sessionListee  `json:"sessions"`
		Politique map[string]int64 `json:"politique"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	return rep.Sessions, rep.Politique, w.Body.String()
}

func TestAppareilsConnectes(t *testing.T) {
	_, h, _ := nouveauServeurDans(t, t.TempDir(), false, nil, nil, func(c *config.Config) {
		c.SessionsPersistantes = true
		c.SessionInactivite = 0
		c.SessionMax = 30 * 24 * time.Hour
	})
	iphone, _, _ := seConnecterDepuis(t, h, uaIPhone, "203.0.113.57:1234", "secret très long")
	windows, _, _ := seConnecterDepuis(t, h, uaWindows, "198.51.100.9:999", "secret très long")

	liste, politique, brut := listerSessionsHTTP(t, h, iphone)
	if len(liste) != 2 {
		t.Fatalf("sessions : %+v", liste)
	}
	if politique["dureeMaxSecondes"] != 30*24*3600 || politique["inactiviteSecondes"] != 0 {
		t.Errorf("politique : %v", politique)
	}
	if strings.Contains(brut, iphone.Value) || strings.Contains(brut, windows.Value) || strings.Contains(brut, "empreinte") {
		t.Error("jeton de session dans la réponse")
	}
	var autre string
	for _, s := range liste {
		switch {
		case s.Courante:
			if s.Systeme != "iPhone" || s.Navigateur != "Safari" || s.IP != "203.0.113.x" {
				t.Errorf("session courante : %+v", s)
			}
		default:
			autre = s.ID
			if s.Systeme != "Windows" || s.Navigateur != "Chrome" || s.IP != "198.51.100.x" {
				t.Errorf("autre session : %+v", s)
			}
		}
	}
	// L'adresse complète n'est enregistrée nulle part.
	if strings.Contains(brut, "203.0.113.57") {
		t.Error("adresse IP complète dans la liste")
	}

	// Mauvaise origine : refusé.
	if w := requete(h, "POST", "/api/sessions/supprimer", fmt.Sprintf(`{"id":%q}`, autre), func(r *http.Request) {
		r.AddCookie(iphone)
		r.Header.Set("Origin", "https://attaquant.exemple")
	}); w.Code != http.StatusForbidden {
		t.Errorf("mauvaise origine : %d", w.Code)
	}
	// Déconnexion de l'autre appareil.
	if w := requete(h, "POST", "/api/sessions/supprimer", fmt.Sprintf(`{"id":%q}`, autre), avecCookie(iphone)); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), `"courante":false`) {
		t.Fatalf("suppression : %d %s", w.Code, w.Body)
	}
	if w := requete(h, "GET", "/api/infos", "", avecCookie(windows)); w.Code != http.StatusUnauthorized {
		t.Errorf("session supprimée encore valide : %d", w.Code)
	}
	if w := requete(h, "POST", "/api/sessions/supprimer", fmt.Sprintf(`{"id":%q}`, autre), avecCookie(iphone)); w.Code != http.StatusNotFound {
		t.Errorf("deuxième suppression : %d", w.Code)
	}
	// Le jeton lui-même n'est pas un identifiant accepté.
	if w := requete(h, "POST", "/api/sessions/supprimer", fmt.Sprintf(`{"id":%q}`, iphone.Value), avecCookie(iphone)); w.Code != http.StatusNotFound {
		t.Errorf("jeton accepté comme identifiant : %d", w.Code)
	}

	// Toutes les autres.
	c3, _, _ := seConnecterDepuis(t, h, uaWindows, "198.51.100.9:999", "secret très long")
	c4, _, _ := seConnecterDepuis(t, h, "curl/8.0", "192.0.2.1:1", "secret très long")
	w := requete(h, "POST", "/api/sessions/supprimer-autres", "", avecCookie(iphone))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"supprimees":2`) {
		t.Fatalf("supprimer-autres : %d %s", w.Code, w.Body)
	}
	for _, c := range []*http.Cookie{c3, c4} {
		if w := requete(h, "GET", "/api/infos", "", avecCookie(c)); w.Code != http.StatusUnauthorized {
			t.Error("autre session encore valide")
		}
	}
	if l, _, _ := listerSessionsHTTP(t, h, iphone); len(l) != 1 || !l[0].Courante {
		t.Errorf("après : %+v", l)
	}
	// Fermer sa propre session : cookie effacé.
	l, _, _ := listerSessionsHTTP(t, h, iphone)
	w = requete(h, "POST", "/api/sessions/supprimer", fmt.Sprintf(`{"id":%q}`, l[0].ID), avecCookie(iphone))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"courante":true`) || cookieSession(t, w).MaxAge >= 0 {
		t.Errorf("suppression de la courante : %d %s", w.Code, w.Body)
	}

	// Sans session : 401.
	for _, rt := range []struct{ m, c string }{
		{"GET", "/api/sessions"}, {"POST", "/api/sessions/supprimer"}, {"POST", "/api/sessions/supprimer-autres"},
		{"GET", "/api/connexions"}, {"GET", "/api/cles-acces"}, {"POST", "/api/cles-acces/enregistrement/debut"},
		{"POST", "/api/cles-acces/enregistrement/fin"}, {"POST", "/api/cles-acces/renommer"}, {"POST", "/api/cles-acces/supprimer"},
	} {
		if w := requete(h, rt.m, rt.c, `{}`, nil); w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s sans session : %d", rt.m, rt.c, w.Code)
		}
	}
}

// Bandeau après connexion : connexion précédente et échecs depuis.
func TestHistoriqueConnexionsHTTP(t *testing.T) {
	_, h, dir := nouveauServeurDans(t, t.TempDir(), false, nil, nil, nil)
	_, rep, _ := seConnecterDepuis(t, h, uaWindows, "198.51.100.9:999", "secret très long")
	if rep["precedente"] != nil || rep["echecs"] != nil {
		t.Errorf("première connexion : %v", rep)
	}
	for range 3 {
		if _, _, code := seConnecterDepuis(t, h, "curl/8", "192.0.2.77:1", "mauvais"); code != http.StatusUnauthorized {
			t.Fatalf("échec attendu : %d", code)
		}
	}
	c, rep, _ := seConnecterDepuis(t, h, uaIPhone, "203.0.113.57:1234", "secret très long")
	prec, _ := rep["precedente"].(map[string]any)
	echecs, _ := rep["echecs"].(map[string]any)
	if prec["systeme"] != "Windows" || prec["methode"] != "mot-de-passe" || echecs["nombre"] != float64(3) || echecs["ip"] != "192.0.2.x" {
		t.Errorf("bandeau : %v / %v", prec, echecs)
	}
	w := requete(h, "GET", "/api/connexions", "", avecCookie(c))
	var hist struct {
		Connexions []map[string]any `json:"connexions"`
		Echecs     map[string]any   `json:"echecs"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &hist)
	if len(hist.Connexions) != 2 || hist.Connexions[0]["systeme"] != "iPhone" || hist.Echecs["nombre"] != float64(0) {
		t.Errorf("historique : %s", w.Body)
	}
	info, err := os.Stat(filepath.Join(dir, ".notes-app", "connexions.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("fichier de l'historique : %v %v", info, err)
	}
	brut, _ := os.ReadFile(filepath.Join(dir, ".notes-app", "connexions.json"))
	if strings.Contains(string(brut), "203.0.113.57") || strings.Contains(string(brut), "Mozilla") {
		t.Error("adresse complète ou User-Agent enregistrés")
	}
}

func TestPermissionsPolicyClesAcces(t *testing.T) {
	_, h := nouveauServeur(t, false, nil)
	w := requete(h, "GET", "/api/session", "", nil)
	pp := w.Header().Get("Permissions-Policy")
	if !strings.Contains(pp, "publickey-credentials-get=(self)") || !strings.Contains(pp, "publickey-credentials-create=(self)") {
		t.Errorf("Permissions-Policy : %q", pp)
	}
	// Clés d'accès utilisables avec l'origine publique (sans dire s'il en
	// existe d'enregistrées).
	if !strings.Contains(w.Body.String(), `"clesAcces":true`) {
		t.Errorf("état : %s", w.Body)
	}
}

// Clés d'accès par HTTP : enregistrement (mot de passe exigé), connexion,
// historique, renommage, suppression.
func TestClesAccesHTTP(t *testing.T) {
	srv, h, dir := nouveauServeurDans(t, t.TempDir(), true, nil, nil, func(c *config.Config) {
		c.CleSecrete = "une clé secrète de test assez longue pour passer"
	})
	t0 := time.Unix(1_800_000_000, 0)
	srv.maintenant = func() time.Time { return t0 }
	code0, _ := totp.GenerateCode(secretOTP, t0)
	code1, _ := totp.GenerateCode(secretOTP, t0.Add(30*time.Second))
	w := requete(h, "POST", "/api/connexion", corpsConnexion("moi", "secret très long", code0), func(r *http.Request) {
		r.Header.Set("User-Agent", uaWindows)
	})
	if w.Code != http.StatusOK {
		t.Fatalf("connexion : %d %s", w.Code, w.Body)
	}
	c := cookieSession(t, w)

	// Sans mot de passe, ou avec un mauvais : refusé (403).
	for _, corps := range []string{`{}`, `{"motDePasse":"faux","code":"000000"}`, `{"motDePasse":"secret très long"}`} {
		if w := requete(h, "POST", "/api/cles-acces/enregistrement/debut", corps, avecCookie(c)); w.Code != http.StatusForbidden {
			t.Errorf("début sans bon mot de passe (%s) : %d %s", corps, w.Code, w.Body)
		}
	}
	// Connexion par clé sans clé enregistrée : défi normal (la réponse ne
	// révèle pas à un anonyme s'il existe des clés), puis échec générique.
	if w := requete(h, "GET", "/api/session", "", nil); !strings.Contains(w.Body.String(), `"clesAcces":true`) {
		t.Errorf("état sans clé : %s", w.Body)
	}
	w0 := requete(h, "POST", "/api/connexion/cle-acces/debut", "", nil)
	if w0.Code != http.StatusOK || strings.Contains(w0.Body.String(), "allowCredentials") {
		t.Fatalf("début de connexion sans clé : %d %s", w0.Code, w0.Body)
	}
	{
		var d struct {
			Ceremonie string          `json:"ceremonie"`
			Options   json.RawMessage `json:"options"`
		}
		_ = json.Unmarshal(w0.Body.Bytes(), &d)
		o, err := webauthntest.LireOptions(d.Options)
		if err != nil || o.PublicKey.Challenge == "" || d.Ceremonie == "" {
			t.Fatalf("options sans clé : %v %s", err, w0.Body)
		}
		inconnu, _ := webauthntest.Nouveau()
		inconnu.UserHandle = []byte("compte-inconnu")
		rep, _ := inconnu.Signer(o, "notes.exemple.fr", origine, 1)
		b, _ := json.Marshal(map[string]any{"ceremonie": d.Ceremonie, "reponse": json.RawMessage(rep)})
		w := requete(h, "POST", "/api/connexion/cle-acces/fin", string(b), func(r *http.Request) { r.RemoteAddr = "198.51.100.200:1" })
		if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), auth.ErrCleAccesRefusee.Error()) {
			t.Errorf("fin de connexion sans clé : %d %s", w.Code, w.Body)
		}
	}

	// Code TOTP suivant (un code n'est accepté qu'une fois).
	w = requete(h, "POST", "/api/cles-acces/enregistrement/debut",
		fmt.Sprintf(`{"motDePasse":"secret très long","code":%q}`, code1), avecCookie(c))
	if w.Code != http.StatusOK {
		t.Fatalf("début d'enregistrement : %d %s", w.Code, w.Body)
	}
	var debut struct {
		Ceremonie string          `json:"ceremonie"`
		Options   json.RawMessage `json:"options"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &debut)
	o, err := webauthntest.LireOptions(debut.Options)
	if err != nil || o.PublicKey.RP.ID != "notes.exemple.fr" {
		t.Fatalf("options : %v %s", err, debut.Options)
	}
	if !strings.Contains(string(debut.Options), `"userVerification":"required"`) ||
		!strings.Contains(string(debut.Options), `"residentKey":"required"`) {
		t.Errorf("options : %s", debut.Options)
	}
	a, _ := webauthntest.Nouveau()
	rep, _ := a.Creer(o, "notes.exemple.fr", origine)
	corpsFin := func(cer, nom string, rep []byte) string {
		b, _ := json.Marshal(map[string]any{"ceremonie": cer, "nom": nom, "reponse": json.RawMessage(rep)})
		return string(b)
	}
	// Mauvaise origine (CSRF) : refusé.
	if w := requete(h, "POST", "/api/cles-acces/enregistrement/fin", corpsFin(debut.Ceremonie, "x", rep), func(r *http.Request) {
		r.AddCookie(c)
		r.Header.Set("Origin", "https://attaquant.exemple")
	}); w.Code != http.StatusForbidden {
		t.Errorf("fin, mauvaise origine : %d", w.Code)
	}
	w = requete(h, "POST", "/api/cles-acces/enregistrement/fin", corpsFin(debut.Ceremonie, "Mon iPhone", rep), avecCookie(c))
	if w.Code != http.StatusOK {
		t.Fatalf("fin d'enregistrement : %d %s", w.Code, w.Body)
	}
	if w := requete(h, "POST", "/api/cles-acces/enregistrement/fin", corpsFin(debut.Ceremonie, "Mon iPhone", rep), avecCookie(c)); w.Code != http.StatusBadRequest {
		t.Errorf("rejeu de l'enregistrement : %d", w.Code)
	}
	info, err := os.Stat(filepath.Join(dir, ".notes-app", "cles-acces.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("fichier des clés : %v %v", info, err)
	}
	if w := requete(h, "GET", "/api/session", "", nil); !strings.Contains(w.Body.String(), `"clesAcces":true`) {
		t.Errorf("état : %s", w.Body)
	}

	// Connexion par clé d'accès (sans mot de passe ni code).
	connexionCle := func(rpid, ori string) *http.Response {
		w := requete(h, "POST", "/api/connexion/cle-acces/debut", "", nil)
		if w.Code != http.StatusOK {
			t.Fatalf("début de connexion : %d %s", w.Code, w.Body)
		}
		var d struct {
			Ceremonie string          `json:"ceremonie"`
			Options   json.RawMessage `json:"options"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &d)
		if strings.Contains(string(d.Options), "allowCredentials") {
			t.Errorf("liste des clés envoyée à un anonyme : %s", d.Options)
		}
		o, _ := webauthntest.LireOptions(d.Options)
		rep, _ := a.Signer(o, rpid, ori, 1)
		b, _ := json.Marshal(map[string]any{"ceremonie": d.Ceremonie, "reponse": json.RawMessage(rep)})
		return requete(h, "POST", "/api/connexion/cle-acces/fin", string(b), func(r *http.Request) {
			r.Header.Set("User-Agent", uaIPhone)
		}).Result()
	}
	if r := connexionCle("autre.exemple", origine); r.StatusCode != http.StatusUnauthorized {
		t.Errorf("mauvais RP ID : %d", r.StatusCode)
	}
	r := connexionCle("notes.exemple.fr", origine)
	if r.StatusCode != http.StatusOK {
		t.Fatalf("connexion par clé : %d", r.StatusCode)
	}
	var cleSession *http.Cookie
	for _, k := range r.Cookies() {
		if k.Name == NomCookie {
			cleSession = k
		}
	}
	var repCnx map[string]any
	_ = json.NewDecoder(r.Body).Decode(&repCnx)
	if cleSession == nil || repCnx["connecte"] != true {
		t.Fatalf("pas de session : %v", repCnx)
	}
	if e, _ := repCnx["echecs"].(map[string]any); e == nil || e["nombre"] != float64(2) { // sans clé enregistrée, puis mauvais RP ID
		t.Errorf("échec par clé non compté : %v", repCnx["echecs"])
	}
	w = requete(h, "GET", "/api/connexions", "", avecCookie(cleSession))
	if !strings.Contains(w.Body.String(), `"methode":"cle-acces"`) || !strings.Contains(w.Body.String(), `"methode":"mot-de-passe+code"`) {
		t.Errorf("historique : %s", w.Body)
	}

	// Liste, renommage, suppression.
	w = requete(h, "GET", "/api/cles-acces", "", avecCookie(cleSession))
	var liste struct {
		Disponible bool `json:"disponible"`
		Cles       []struct {
			ID, Nom string
		} `json:"cles"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &liste)
	if !liste.Disponible || len(liste.Cles) != 1 || liste.Cles[0].Nom != "Mon iPhone" {
		t.Fatalf("liste : %s", w.Body)
	}
	id := liste.Cles[0].ID
	if w := requete(h, "POST", "/api/cles-acces/renommer", fmt.Sprintf(`{"id":%q,"nom":"Téléphone"}`, id), avecCookie(cleSession)); w.Code != http.StatusOK {
		t.Errorf("renommer : %d %s", w.Code, w.Body)
	}
	if w := requete(h, "POST", "/api/cles-acces/renommer", fmt.Sprintf(`{"id":%q,"nom":""}`, id), func(r *http.Request) {
		r.AddCookie(cleSession)
		r.Header.Set("X-Langue", "en")
	}); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "Invalid name") {
		t.Errorf("nom vide : %d %s", w.Code, w.Body)
	}
	if w := requete(h, "POST", "/api/cles-acces/supprimer", `{"id":"inconnue"}`, avecCookie(cleSession)); w.Code != http.StatusNotFound {
		t.Errorf("suppression inconnue : %d", w.Code)
	}
	if w := requete(h, "POST", "/api/cles-acces/supprimer", fmt.Sprintf(`{"id":%q}`, id), avecCookie(cleSession)); w.Code != http.StatusOK {
		t.Errorf("suppression : %d %s", w.Code, w.Body)
	}
	// Après suppression : l'état public ne change pas (aucune fuite), et le
	// début de connexion répond toujours un défi.
	if w := requete(h, "GET", "/api/session", "", nil); !strings.Contains(w.Body.String(), `"clesAcces":true`) {
		t.Errorf("état après suppression : %s", w.Body)
	}
	if w := requete(h, "POST", "/api/connexion/cle-acces/debut", "", nil); w.Code != http.StatusOK {
		t.Errorf("début de connexion après suppression : %d %s", w.Code, w.Body)
	}
}

// Origine publique en adresse IP : clés d'accès indisponibles, le reste fonctionne.
func TestClesAccesIndisponiblesSurIP(t *testing.T) {
	_, h, _ := nouveauServeurDans(t, t.TempDir(), false, nil, nil, func(c *config.Config) {
		c.OriginePublique = "http://127.0.0.1:8080"
	})
	w := requete(h, "POST", "/api/connexion/cle-acces/debut", "", func(r *http.Request) { r.Header.Set("Origin", "http://127.0.0.1:8080") })
	if w.Code != http.StatusNotFound {
		t.Errorf("début : %d %s", w.Code, w.Body)
	}
}
