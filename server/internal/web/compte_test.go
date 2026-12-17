package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"notes-app/server/internal/auth"
	"notes-app/server/internal/config"
	"notes-app/server/internal/courriel"
	"notes-app/server/internal/fichiers"
)

// journalTest : journal capturé (sûr en concurrence).
type journalTest struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (j *journalTest) Write(p []byte) (int, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.b.Write(p)
}

func (j *journalTest) String() string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.b.String()
}

// envoisTest : e-mails « envoyés » (fonction d'envoi remplacée).
type envoisTest struct {
	mu       sync.Mutex
	messages []courriel.Message
	confs    []courriel.Config
	erreur   error
}

func (e *envoisTest) envoyer(_ context.Context, c courriel.Config, m courriel.Message) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.erreur != nil {
		return e.erreur
	}
	e.messages = append(e.messages, m)
	e.confs = append(e.confs, c)
	return nil
}

func (e *envoisTest) liste() []courriel.Message {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]courriel.Message(nil), e.messages...)
}

// serveurSansCompte : serveur sans NOTES_UTILISATEUR ni empreinte, dans dir.
func serveurSansCompte(t *testing.T, dir string, regler func(*config.Config)) (*Serveur, http.Handler, *journalTest, *envoisTest, error) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "note.md"), []byte("# Note\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	racine, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { racine.Close() })
	service, err := fichiers.Nouveau(racine, nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		OriginePublique:      origine,
		ProxysConfiance:      []netip.Prefix{netip.MustParsePrefix("172.17.0.1/32")},
		SessionInactivite:    time.Hour,
		SessionMax:           24 * time.Hour,
		TeleversementMaxMo:   20,
		SessionsPersistantes: true,
		Partage:              true,
		ConnecteurIA:         true,
	}
	if regler != nil {
		regler(&cfg)
	}
	j := &journalTest{}
	s, err := Nouveau(cfg, slog.New(slog.NewTextHandler(j, nil)), nil, service)
	if err != nil {
		return nil, nil, j, nil, err
	}
	e := &envoisTest{}
	s.envoi = e.envoyer
	s.hacher = func(m string) (string, error) { return empreinteRapide(m), nil }
	t.Cleanup(s.Fermer)
	return s, s.Routes(), j, e, nil
}

func avecIP(ip string) func(*http.Request) {
	return func(r *http.Request) { r.RemoteAddr = ip + ":5555" }
}

func decoder(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("JSON invalide : %s", w.Body.String())
	}
	return m
}

const mdpInstall = "phrase de passe solide"

func corpsInstallation(code, id, mdp string) string {
	return fmt.Sprintf(`{"code":%q,"identifiant":%q,"motDePasse":%q}`, code, id, mdp)
}

// installer : installation réussie ; renvoie cookie et clé de récupération.
func installerCompte(t *testing.T, s *Serveur, h http.Handler) (*http.Cookie, string) {
	t.Helper()
	w := requete(h, "POST", "/api/installation", corpsInstallation(strings.ToLower(s.codeInstallation), "moi", mdpInstall), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("installation : %d %s", w.Code, w.Body.String())
	}
	cle, _ := decoder(t, w)["cleRecuperation"].(string)
	if !regexp.MustCompile(`^([A-Z2-9]{4}-){5}[A-Z2-9]{4}$`).MatchString(cle) {
		t.Fatalf("clé de récupération inattendue : %q", cle)
	}
	return cookieSession(t, w), cle
}

func TestCompteParVariablesInchange(t *testing.T) {
	_, h := nouveauServeur(t, false, nil)
	m := decoder(t, requete(h, "GET", "/api/session", "", nil))
	if m["installation"] != nil || m["compteModifiable"] != false {
		t.Errorf("session : %v", m)
	}
	if w := requete(h, "POST", "/api/installation", corpsInstallation("AAAA-AAAA", "x", mdpInstall), nil); w.Code != http.StatusConflict {
		t.Errorf("installation avec compte par variables : %d", w.Code)
	}
	w := requete(h, "POST", "/api/connexion", corpsConnexion("moi", "secret très long", ""), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("connexion : %d", w.Code)
	}
	c := cookieSession(t, w)
	w = requete(h, "POST", "/api/compte/mot-de-passe", `{"ancien":"secret très long","nouveau":"nouveau mot de passe"}`, avecCookie(c))
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "configuration") {
		t.Errorf("changement de mot de passe (variables) : %d %s", w.Code, w.Body.String())
	}
	if m := decoder(t, requete(h, "GET", "/api/compte", "", avecCookie(c))); m["modifiable"] != false {
		t.Errorf("compte : %v", m)
	}
	// Mot de passe oublié : sans effet (pas de compte.json).
	if w := requete(h, "POST", "/api/recuperation/cle", `{"cle":"x","nouveau":"nouveau mot de passe"}`, nil); w.Code != http.StatusForbidden {
		t.Errorf("récupération (variables) : %d", w.Code)
	}
}

func TestInstallation(t *testing.T) {
	dir := t.TempDir()
	s, h, journal, _, err := serveurSansCompte(t, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	code := s.codeInstallation
	if !regexp.MustCompile(`^[A-Z2-9]{4}-[A-Z2-9]{4}$`).MatchString(code) || strings.ContainsAny(code, "IOL01") {
		t.Fatalf("code : %q", code)
	}
	if !strings.Contains(journal.String(), "Première installation : ouvrez l'application et saisissez le code "+code) {
		t.Errorf("code absent du journal :\n%s", journal.String())
	}
	m := decoder(t, requete(h, "GET", "/api/session", "", nil))
	if m["installation"] != true || m["connecte"] != false || m["clesAcces"] != false {
		t.Errorf("session : %v", m)
	}
	// Tout le reste est fermé.
	for _, c := range []struct {
		methode, chemin, corps string
		statut                 int
	}{
		{"GET", "/api/arbre", "", 401},
		{"GET", "/api/infos", "", 401},
		{"POST", "/api/connexion", corpsConnexion("moi", mdpInstall, ""), 401},
		{"POST", "/api/connexion/cle-acces/debut", "{}", 401},
		{"POST", "/mcp", `{"jsonrpc":"2.0","id":1,"method":"ping"}`, 401},
		{"GET", "/partage/abc", "", 404},
		{"GET", "/api/public/abc", "", 404},
	} {
		if w := requete(h, c.methode, c.chemin, c.corps, nil); w.Code != c.statut {
			t.Errorf("%s %s : %d, attendu %d", c.methode, c.chemin, w.Code, c.statut)
		}
	}
	// Origine vérifiée.
	w := requete(h, "POST", "/api/installation", corpsInstallation(code, "moi", mdpInstall), func(r *http.Request) { r.Header.Set("Origin", "https://pirate.exemple") })
	if w.Code != http.StatusForbidden || !s.enInstallation() {
		t.Fatalf("origine étrangère : %d", w.Code)
	}
	// Saisie invalide : 400, sans consommer de tentative.
	for _, corps := range []string{
		corpsInstallation(code, "moi", "court"),
		corpsInstallation(code, "", mdpInstall),
		corpsInstallation(code, "moi toi", mdpInstall),
	} {
		if w := requete(h, "POST", "/api/installation", corps, nil); w.Code != http.StatusBadRequest {
			t.Errorf("%s : %d", corps, w.Code)
		}
	}
	// Code faux : 403, puis blocage par le limiteur.
	bloque := false
	for i := range 12 {
		w := requete(h, "POST", "/api/installation", corpsInstallation("ZZZZ-ZZZZ", "moi", mdpInstall), avecIP("198.51.100.7"))
		if w.Code == http.StatusTooManyRequests {
			bloque = true
			break
		}
		if w.Code != http.StatusForbidden {
			t.Fatalf("tentative %d : %d", i, w.Code)
		}
	}
	if !bloque {
		t.Error("le limiteur doit bloquer les codes faux répétés")
	}
	// Bloqué même avec le bon code depuis cette adresse.
	if w := requete(h, "POST", "/api/installation", corpsInstallation(code, "moi", mdpInstall), avecIP("198.51.100.7")); w.Code != http.StatusTooManyRequests {
		t.Errorf("adresse bloquée : %d", w.Code)
	}

	cookie, _ := installerCompte(t, s, h)
	if s.enInstallation() || s.codeInstallation != "" {
		t.Error("le code doit être invalidé")
	}
	if w := requete(h, "GET", "/api/infos", "", avecCookie(cookie)); w.Code != http.StatusOK {
		t.Errorf("session après installation : %d", w.Code)
	}
	// Second POST : 409, même avec l'ancien code.
	if w := requete(h, "POST", "/api/installation", corpsInstallation(code, "autre", mdpInstall), nil); w.Code != http.StatusConflict {
		t.Errorf("seconde installation : %d", w.Code)
	}
	// Historique des connexions : connexion enregistrée, échecs comptés.
	m = decoder(t, requete(h, "GET", "/api/connexions", "", avecCookie(cookie)))
	if l, _ := m["connexions"].([]any); len(l) != 1 {
		t.Errorf("historique : %v", m)
	}
	// compte.json : 0600, scellé, sans mot de passe en clair.
	brut, err := os.ReadFile(filepath.Join(dir, ".notes-app", "compte.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(filepath.Join(dir, ".notes-app", "compte.json")); info.Mode().Perm() != 0o600 {
		t.Errorf("droits : %v", info.Mode().Perm())
	}
	if strings.Contains(string(brut), mdpInstall) || !strings.Contains(string(brut), `"sceau"`) {
		t.Errorf("compte.json :\n%s", brut)
	}
	// Journal : ni mot de passe ni empreinte ni cookie.
	j := journal.String()
	if strings.Contains(j, mdpInstall) || strings.Contains(j, "argon2id") || strings.Contains(j, cookie.Value) {
		t.Error("secret dans le journal")
	}
	// Connexion normale avec le compte créé.
	if w := requete(h, "POST", "/api/connexion", corpsConnexion("moi", mdpInstall, ""), nil); w.Code != http.StatusOK {
		t.Errorf("connexion : %d", w.Code)
	}
	if m := decoder(t, requete(h, "GET", "/api/session", "", nil)); m["installation"] != nil || m["compteModifiable"] != true {
		t.Errorf("session : %v", m)
	}
}

func TestCompteApresRedemarrage(t *testing.T) {
	dir := t.TempDir()
	s, h, _, _, err := serveurSansCompte(t, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	cookie, _ := installerCompte(t, s, h)
	// Partage créé avant le redémarrage : doit rester valable (clés dérivées stables).
	w := requete(h, "POST", "/api/partages", `{"chemin":"note.md","duree":"7j"}`, avecCookie(cookie))
	if w.Code != http.StatusOK && w.Code != http.StatusCreated {
		t.Fatalf("partage : %d %s", w.Code, w.Body.String())
	}
	url, _ := decoder(t, w)["url"].(string)
	jeton := url[strings.LastIndex(url, "/")+1:]
	s.Fermer()

	s2, h2, journal2, _, err := serveurSansCompte(t, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if s2.enInstallation() || strings.Contains(journal2.String(), "Première installation") {
		t.Fatal("le compte doit persister")
	}
	if w := requete(h2, "GET", "/api/infos", "", avecCookie(cookie)); w.Code != http.StatusOK {
		t.Errorf("session persistante après redémarrage : %d", w.Code)
	}
	if w := requete(h2, "GET", "/api/public/"+jeton, "", nil); w.Code != http.StatusOK {
		t.Errorf("partage après redémarrage : %d", w.Code)
	}
	if w := requete(h2, "POST", "/api/connexion", corpsConnexion("moi", mdpInstall, ""), nil); w.Code != http.StatusOK {
		t.Errorf("connexion après redémarrage : %d", w.Code)
	}
	if w := requete(h2, "POST", "/api/connexion", corpsConnexion("moi", "mauvais mot de passe", ""), nil); w.Code != http.StatusUnauthorized {
		t.Errorf("mauvais mot de passe : %d", w.Code)
	}
}

func TestCompteAltere(t *testing.T) {
	secret := strings.Repeat("s", 40)
	avecSecret := func(c *config.Config) { c.CleSecrete = secret }
	dir := t.TempDir()
	s, h, _, _, err := serveurSansCompte(t, dir, avecSecret)
	if err != nil {
		t.Fatal(err)
	}
	installerCompte(t, s, h)
	s.Fermer()
	chemin := filepath.Join(dir, ".notes-app", "compte.json")
	brut, _ := os.ReadFile(chemin)

	// Clé secrète changée : refus de démarrer (pas de retour en installation).
	if _, _, _, _, err := serveurSansCompte(t, dir, func(c *config.Config) { c.CleSecrete = strings.Repeat("t", 40) }); !errors.Is(err, auth.ErrCompteAltere) {
		t.Errorf("clé secrète changée : %v", err)
	}
	// Identifiant modifié à la main : sceau incorrect.
	if !bytes.Contains(brut, []byte(`"moi"`)) {
		t.Fatalf("compte.json :\n%s", brut)
	}
	if err := os.WriteFile(chemin, bytes.Replace(brut, []byte(`"moi"`), []byte(`"pirate"`), 1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, err := serveurSansCompte(t, dir, avecSecret); !errors.Is(err, auth.ErrCompteAltere) {
		t.Errorf("compte.json modifié : %v", err)
	}
	// Illisible.
	_ = os.WriteFile(chemin, []byte("{pas du json"), 0o600)
	if _, _, _, _, err := serveurSansCompte(t, dir, avecSecret); !errors.Is(err, auth.ErrCompteAltere) {
		t.Errorf("compte.json illisible : %v", err)
	}
	// Restauré : démarre.
	_ = os.WriteFile(chemin, brut, 0o600)
	if _, _, _, _, err := serveurSansCompte(t, dir, avecSecret); err != nil {
		t.Errorf("compte.json restauré : %v", err)
	}
}

func TestChangementMotDePasse(t *testing.T) {
	s, h, journal, _, err := serveurSansCompte(t, t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	courant, _ := installerCompte(t, s, h)
	w := requete(h, "POST", "/api/connexion", corpsConnexion("moi", mdpInstall, ""), nil)
	autre := cookieSession(t, w)

	nouveau := "nouvelle phrase de passe"
	corps := func(ancien, n string) string { return fmt.Sprintf(`{"ancien":%q,"nouveau":%q}`, ancien, n) }
	if w := requete(h, "POST", "/api/compte/mot-de-passe", corps("faux mot de passe", nouveau), avecCookie(courant)); w.Code != http.StatusForbidden {
		t.Errorf("ancien faux : %d", w.Code)
	}
	if w := requete(h, "POST", "/api/compte/mot-de-passe", corps(mdpInstall, "court"), avecCookie(courant)); w.Code != http.StatusBadRequest {
		t.Errorf("nouveau trop court : %d", w.Code)
	}
	if w := requete(h, "POST", "/api/compte/mot-de-passe", corps(mdpInstall, nouveau), nil); w.Code != http.StatusUnauthorized {
		t.Errorf("sans session : %d", w.Code)
	}
	w = requete(h, "POST", "/api/compte/mot-de-passe", corps(mdpInstall, nouveau), avecCookie(courant))
	if w.Code != http.StatusOK || decoder(t, w)["autresDeconnectes"] != float64(1) {
		t.Fatalf("changement : %d %s", w.Code, w.Body.String())
	}
	if w := requete(h, "GET", "/api/infos", "", avecCookie(autre)); w.Code != http.StatusUnauthorized {
		t.Errorf("l'autre session doit être fermée : %d", w.Code)
	}
	if w := requete(h, "GET", "/api/infos", "", avecCookie(courant)); w.Code != http.StatusOK {
		t.Errorf("la session courante reste ouverte : %d", w.Code)
	}
	if w := requete(h, "POST", "/api/connexion", corpsConnexion("moi", mdpInstall, ""), nil); w.Code != http.StatusUnauthorized {
		t.Errorf("ancien mot de passe : %d", w.Code)
	}
	if w := requete(h, "POST", "/api/connexion", corpsConnexion("moi", nouveau, ""), nil); w.Code != http.StatusOK {
		t.Errorf("nouveau mot de passe : %d", w.Code)
	}
	if strings.Contains(journal.String(), nouveau) {
		t.Error("mot de passe dans le journal")
	}
}

func TestChangementMotDePasseAvecTOTP(t *testing.T) {
	s, h, _, _, err := serveurSansCompte(t, t.TempDir(), func(c *config.Config) { c.SecretTOTP = secretOTP })
	if err != nil {
		t.Fatal(err)
	}
	cookie, _ := installerCompte(t, s, h)
	w := requete(h, "POST", "/api/compte/mot-de-passe", fmt.Sprintf(`{"ancien":%q,"nouveau":"nouvelle phrase de passe"}`, mdpInstall), avecCookie(cookie))
	if w.Code != http.StatusForbidden {
		t.Errorf("TOTP actif, code absent : %d", w.Code)
	}
}

func TestRecuperationParCle(t *testing.T) {
	s, h, _, envois, err := serveurSansCompte(t, t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	cookie, cle := installerCompte(t, s, h)
	nouveau := "phrase de secours longue"
	corps := func(c string) string { return fmt.Sprintf(`{"cle":%q,"nouveau":%q}`, c, nouveau) }
	if w := requete(h, "POST", "/api/recuperation/cle", corps("AAAA-BBBB-CCCC-DDDD-EEEE-FFFF"), nil); w.Code != http.StatusForbidden {
		t.Errorf("mauvaise clé : %d", w.Code)
	}
	// Bonne clé (casse et tirets indifférents).
	w := requete(h, "POST", "/api/recuperation/cle", corps(strings.ToLower(strings.ReplaceAll(cle, "-", " "))), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("bonne clé : %d %s", w.Code, w.Body.String())
	}
	nouvelleCle, _ := decoder(t, w)["cleRecuperation"].(string)
	if nouvelleCle == "" || nouvelleCle == cle {
		t.Error("une nouvelle clé doit être donnée")
	}
	if w := requete(h, "GET", "/api/infos", "", avecCookie(cookie)); w.Code != http.StatusUnauthorized {
		t.Error("toutes les sessions doivent être fermées")
	}
	if w := requete(h, "GET", "/api/infos", "", avecCookie(cookieSession(t, w))); w.Code != http.StatusOK {
		t.Error("nouvelle session ouverte")
	}
	// Clé consommée.
	if w := requete(h, "POST", "/api/recuperation/cle", corps(cle), nil); w.Code != http.StatusForbidden {
		t.Errorf("clé déjà utilisée : %d", w.Code)
	}
	if w := requete(h, "POST", "/api/connexion", corpsConnexion("moi", nouveau, ""), nil); w.Code != http.StatusOK {
		t.Errorf("connexion avec le nouveau mot de passe : %d", w.Code)
	}
	// Limiteur.
	bloque := false
	for range 12 {
		if w := requete(h, "POST", "/api/recuperation/cle", corps("ZZZZ-ZZZZ-ZZZZ-ZZZZ-ZZZZ-ZZZZ"), avecIP("198.51.100.9")); w.Code == http.StatusTooManyRequests {
			bloque = true
			break
		}
	}
	if !bloque {
		t.Error("limiteur attendu")
	}
	// Sans e-mail configuré : aucune alerte.
	s.envoisEnCours.Wait()
	if len(envois.liste()) != 0 {
		t.Error("aucun e-mail sans configuration")
	}
}

func TestRegenererCleRecuperation(t *testing.T) {
	s, h, _, _, err := serveurSansCompte(t, t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	cookie, ancienne := installerCompte(t, s, h)
	if w := requete(h, "POST", "/api/compte/cle-recuperation", `{"motDePasse":"faux"}`, avecCookie(cookie)); w.Code != http.StatusForbidden {
		t.Errorf("mot de passe faux : %d", w.Code)
	}
	w := requete(h, "POST", "/api/compte/cle-recuperation", fmt.Sprintf(`{"motDePasse":%q}`, mdpInstall), avecCookie(cookie))
	nouvelle, _ := decoder(t, w)["cle"].(string)
	if w.Code != http.StatusOK || nouvelle == "" || nouvelle == ancienne {
		t.Fatalf("régénération : %d %s", w.Code, w.Body.String())
	}
	corps := func(c string) string { return fmt.Sprintf(`{"cle":%q,"nouveau":"phrase de secours longue"}`, c) }
	if w := requete(h, "POST", "/api/recuperation/cle", corps(ancienne), nil); w.Code != http.StatusForbidden {
		t.Errorf("ancienne clé : %d", w.Code)
	}
	if w := requete(h, "POST", "/api/recuperation/cle", corps(nouvelle), nil); w.Code != http.StatusOK {
		t.Errorf("nouvelle clé : %d", w.Code)
	}
}

func corpsEmail(mdp string, extra string) string {
	return fmt.Sprintf(`{"motDePasse":%q,"serveur":"smtp.exemple.fr","port":587,"securite":"starttls","utilisateur":"moi@exemple.fr",`+
		`"expediteur":"notes@exemple.fr","adresse":"moi@exemple.fr"%s}`, mdp, extra)
}

func TestConfigurationEmail(t *testing.T) {
	dir := t.TempDir()
	s, h, journal, envois, err := serveurSansCompte(t, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	cookie, _ := installerCompte(t, s, h)
	mdpSMTP := "mot-de-passe-smtp-secret"
	if w := requete(h, "POST", "/api/compte/email", corpsEmail("faux", `,"motDePasseSmtp":"x"`), avecCookie(cookie)); w.Code != http.StatusForbidden {
		t.Errorf("mot de passe faux : %d", w.Code)
	}
	if w := requete(h, "POST", "/api/compte/email", strings.Replace(corpsEmail(mdpInstall, ""), "moi@exemple.fr\"}", "pas-une-adresse\"}", 1), avecCookie(cookie)); w.Code != http.StatusBadRequest {
		t.Errorf("adresse invalide : %d", w.Code)
	}
	w := requete(h, "POST", "/api/compte/email", corpsEmail(mdpInstall, fmt.Sprintf(`,"motDePasseSmtp":%q`, mdpSMTP)), func(r *http.Request) {
		r.AddCookie(cookie)
		r.Header.Set("X-Langue", "de")
	})
	if w.Code != http.StatusOK {
		t.Fatalf("configuration : %d %s", w.Code, w.Body.String())
	}
	// Mot de passe SMTP chiffré, jamais renvoyé ni journalisé.
	brut, _ := os.ReadFile(filepath.Join(dir, ".notes-app", "compte.json"))
	m := decoder(t, requete(h, "GET", "/api/compte", "", avecCookie(cookie)))
	e, _ := m["email"].(map[string]any)
	if strings.Contains(string(brut), mdpSMTP) || strings.Contains(fmt.Sprint(m), mdpSMTP) || e["motDePasseDefini"] != true || e["source"] != "interface" {
		t.Errorf("mot de passe SMTP exposé ou état inattendu : %v", m)
	}
	// Test : envoyé avec le mot de passe déchiffré, dans la langue choisie.
	w = requete(h, "POST", "/api/compte/email/test", "{}", avecCookie(cookie))
	if w.Code != http.StatusOK {
		t.Fatalf("test : %d %s", w.Code, w.Body.String())
	}
	if l := envois.liste(); len(l) != 1 || l[0].A != "moi@exemple.fr" || !strings.Contains(l[0].Sujet, "Test-E-Mail") || envois.confs[0].MotDePasse != mdpSMTP {
		t.Errorf("e-mail de test : %+v", l)
	}
	// Mot de passe SMTP « inchangé ».
	w = requete(h, "POST", "/api/compte/email", corpsEmail(mdpInstall, `,"motDePasseSmtpInchange":true`), avecCookie(cookie))
	if w.Code != http.StatusOK {
		t.Fatal(w.Body.String())
	}
	requete(h, "POST", "/api/compte/email/test", "{}", avecCookie(cookie))
	if envois.confs[len(envois.confs)-1].MotDePasse != mdpSMTP {
		t.Error("le mot de passe SMTP doit être conservé")
	}
	// Erreur SMTP lisible.
	envois.erreur = &courriel.Erreur{Etape: courriel.EtapeIdentification, Err: errors.New("535 5.7.8 Authentication failed")}
	w = requete(h, "POST", "/api/compte/email/test", "{}", func(r *http.Request) { r.AddCookie(cookie); r.Header.Set("X-Langue", "en") })
	if w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), "Sign-in refused by the email server: 535") {
		t.Errorf("erreur SMTP : %d %s", w.Code, w.Body.String())
	}
	envois.erreur = nil
	if strings.Contains(journal.String(), mdpSMTP) {
		t.Error("mot de passe SMTP dans le journal")
	}
	// Désactivation.
	if w := requete(h, "POST", "/api/compte/email", fmt.Sprintf(`{"motDePasse":%q,"desactiver":true}`, mdpInstall), avecCookie(cookie)); w.Code != http.StatusOK {
		t.Errorf("désactivation : %d", w.Code)
	}
	if w := requete(h, "POST", "/api/compte/email/test", "{}", avecCookie(cookie)); w.Code != http.StatusConflict {
		t.Errorf("test sans configuration : %d", w.Code)
	}
}

func TestEmailParVariables(t *testing.T) {
	s, h, _, envois, err := serveurSansCompte(t, t.TempDir(), func(c *config.Config) {
		c.SMTP = &courriel.Config{Serveur: "smtp.exemple.fr", Port: 465, Securite: "tls", Expediteur: "notes@exemple.fr", MotDePasse: "env-secret"}
		c.EmailRecuperation = "proprio@exemple.fr"
	})
	if err != nil {
		t.Fatal(err)
	}
	cookie, _ := installerCompte(t, s, h)
	m := decoder(t, requete(h, "GET", "/api/compte", "", avecCookie(cookie)))
	e, _ := m["email"].(map[string]any)
	if e["source"] != "variables" || e["adresse"] != "proprio@exemple.fr" || strings.Contains(fmt.Sprint(m), "env-secret") {
		t.Errorf("compte : %v", m)
	}
	if w := requete(h, "POST", "/api/compte/email", corpsEmail(mdpInstall, ""), avecCookie(cookie)); w.Code != http.StatusConflict {
		t.Errorf("configuration par variables en lecture seule : %d", w.Code)
	}
	if w := requete(h, "POST", "/api/compte/email/test", "{}", avecCookie(cookie)); w.Code != http.StatusOK {
		t.Errorf("test : %d", w.Code)
	}
	if l := envois.liste(); len(l) != 1 || l[0].A != "proprio@exemple.fr" {
		t.Errorf("envoi : %+v", l)
	}
}

var lienRecup = regexp.MustCompile(`https://notes\.exemple\.fr/#recuperation=([A-Za-z0-9_-]+)`)

func TestRecuperationParEmail(t *testing.T) {
	s, h, _, envois, err := serveurSansCompte(t, t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	cookie, _ := installerCompte(t, s, h)

	// Pas encore d'e-mail : même réponse, rien n'est envoyé.
	w := requete(h, "POST", "/api/recuperation/email", "{}", nil)
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"ok":true}` {
		t.Fatalf("sans e-mail : %d %s", w.Code, w.Body.String())
	}
	s.envoisEnCours.Wait()
	if len(envois.liste()) != 0 {
		t.Fatal("rien ne doit partir")
	}
	if w := requete(h, "POST", "/api/compte/email", corpsEmail(mdpInstall, `,"motDePasseSmtp":"x"`), avecCookie(cookie)); w.Code != http.StatusOK {
		t.Fatal(w.Body.String())
	}
	// Le lien est construit avec l'origine publique, jamais avec Host.
	w = requete(h, "POST", "/api/recuperation/email", "{}", func(r *http.Request) { r.Host = "pirate.exemple" })
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"ok":true}` {
		t.Fatalf("demande : %d %s", w.Code, w.Body.String())
	}
	s.envoisEnCours.Wait()
	l := envois.liste()
	if len(l) != 1 || strings.Contains(l[0].Texte, "pirate") {
		t.Fatalf("e-mail : %+v", l)
	}
	jeton := lienRecup.FindStringSubmatch(l[0].Texte)[1]

	nouveau := "phrase venue par e-mail"
	corps := func(j string) string { return fmt.Sprintf(`{"jeton":%q,"nouveau":%q}`, j, nouveau) }
	if w := requete(h, "POST", "/api/recuperation/lien", corps("faux-jeton"), nil); w.Code != http.StatusForbidden {
		t.Errorf("faux jeton : %d", w.Code)
	}
	w = requete(h, "POST", "/api/recuperation/lien", corps(jeton), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("bon jeton : %d %s", w.Code, w.Body.String())
	}
	if w := requete(h, "GET", "/api/infos", "", avecCookie(cookie)); w.Code != http.StatusUnauthorized {
		t.Error("toutes les sessions doivent être fermées")
	}
	if w := requete(h, "POST", "/api/recuperation/lien", corps(jeton), nil); w.Code != http.StatusForbidden {
		t.Errorf("jeton réutilisé : %d", w.Code)
	}
	if w := requete(h, "POST", "/api/connexion", corpsConnexion("moi", nouveau, ""), nil); w.Code != http.StatusOK {
		t.Errorf("connexion : %d", w.Code)
	}
	// Alerte « mot de passe changé » envoyée.
	s.envoisEnCours.Wait()
	if l := envois.liste(); len(l) != 2 || !strings.Contains(l[1].Sujet, "mot de passe changé") {
		t.Errorf("alerte : %+v", l)
	}

	// Jeton expiré.
	requete(h, "POST", "/api/recuperation/email", "{}", nil)
	s.envoisEnCours.Wait()
	l = envois.liste()
	jeton = lienRecup.FindStringSubmatch(l[len(l)-1].Texte)[1]
	avance := time.Now().Add(DureeLienRecuperation + time.Minute)
	s.maintenant = func() time.Time { return avance }
	if w := requete(h, "POST", "/api/recuperation/lien", corps(jeton), nil); w.Code != http.StatusForbidden {
		t.Errorf("jeton expiré : %d", w.Code)
	}
	s.maintenant = time.Now

	// Au plus 3 envois par heure (2 déjà faits dans l'heure : 1 de plus).
	avant := len(envois.liste())
	for range 4 {
		requete(h, "POST", "/api/recuperation/email", "{}", nil)
	}
	s.envoisEnCours.Wait()
	if n := len(envois.liste()) - avant; n != 1 {
		t.Errorf("envois supplémentaires : %d, attendu 1", n)
	}
}

func TestCodeInstallationNouveauAChaqueDemarrage(t *testing.T) {
	dir := t.TempDir()
	s1, _, _, _, err := serveurSansCompte(t, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	s2, _, _, _, err := serveurSansCompte(t, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if s1.codeInstallation == s2.codeInstallation {
		t.Error("nouveau code attendu à chaque démarrage")
	}
}
