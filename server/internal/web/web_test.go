package web

import (
	"encoding/base64"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/pquerna/otp/totp"
	"golang.org/x/crypto/argon2"

	"notes-app/server/internal/config"
	"notes-app/server/internal/fichiers"
)

const (
	origine   = "https://notes.exemple.fr"
	secretOTP = "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"
)

// empreinteRapide produit une empreinte argon2id valide mais peu coûteuse (tests).
func empreinteRapide(mdp string) string {
	sel := []byte("selselselselsel!")
	cle := argon2.IDKey([]byte(mdp), sel, 1, 8*1024, 1, 32)
	b := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=19$m=8192,t=1,p=1$%s$%s", b.EncodeToString(sel), b.EncodeToString(cle))
}

func nouveauServeur(t *testing.T, avecTOTP bool, interf fstest.MapFS) (*Serveur, http.Handler) {
	t.Helper()
	s, h, _ := nouveauServeurAvecNotes(t, avecTOTP, interf, nil)
	return s, h
}

// nouveauServeurAvecNotes prépare un serveur dont le dossier des notes est un
// dossier temporaire contenant les fichiers donnés ; renvoie aussi ce dossier.
func nouveauServeurAvecNotes(t *testing.T, avecTOTP bool, interf fstest.MapFS, notes map[string]string) (*Serveur, http.Handler, string) {
	t.Helper()
	return nouveauServeurDans(t, t.TempDir(), avecTOTP, interf, notes, nil)
}

// nouveauServeurDans : comme nouveauServeurAvecNotes, dans le dossier dir
// (réutilisable pour simuler un redémarrage), avec une configuration
// modifiable par regler.
func nouveauServeurDans(t *testing.T, dir string, avecTOTP bool, interf fstest.MapFS, notes map[string]string,
	regler func(*config.Config)) (*Serveur, http.Handler, string) {
	t.Helper()
	for p, c := range notes {
		complet := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(complet), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(complet, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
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
		Utilisateur:         "moi",
		EmpreinteMotDePasse: empreinteRapide("secret très long"),
		OriginePublique:     origine,
		ProxysConfiance:     []netip.Prefix{netip.MustParsePrefix("172.17.0.1/32")},
		SessionInactivite:   time.Hour,
		SessionMax:          24 * time.Hour,
		TeleversementMaxMo:  20,
	}
	if avecTOTP {
		cfg.SecretTOTP = secretOTP
	}
	if regler != nil {
		regler(&cfg)
	}
	journal := slog.New(slog.NewTextHandler(io.Discard, nil))
	var s *Serveur
	if interf == nil {
		s, err = Nouveau(cfg, journal, nil, service)
	} else {
		s, err = Nouveau(cfg, journal, interf, service)
	}
	if err != nil {
		t.Fatal(err)
	}
	return s, s.Routes(), dir
}

func requete(h http.Handler, methode, chemin, corps string, modif func(*http.Request)) *httptest.ResponseRecorder {
	var r *http.Request
	if corps != "" {
		r = httptest.NewRequest(methode, chemin, strings.NewReader(corps))
		r.Header.Set("Content-Type", "application/json")
	} else {
		r = httptest.NewRequest(methode, chemin, nil)
	}
	r.RemoteAddr = "203.0.113.5:5555"
	if !methodeSure(methode) {
		r.Header.Set("Origin", origine)
	}
	if modif != nil {
		modif(r)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func corpsConnexion(id, mdp, code string) string {
	return fmt.Sprintf(`{"identifiant":%q,"motDePasse":%q,"code":%q}`, id, mdp, code)
}

func cookieSession(t *testing.T, w *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range w.Result().Cookies() {
		if c.Name == NomCookie {
			return c
		}
	}
	t.Fatal("pas de cookie de session")
	return nil
}

func TestConnexionEtDeconnexion(t *testing.T) {
	_, h := nouveauServeur(t, false, nil)

	// Non connecté : API protégée refusée.
	if w := requete(h, "GET", "/api/infos", "", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("infos sans session : %d", w.Code)
	}

	w := requete(h, "POST", "/api/connexion", corpsConnexion("moi", "secret très long", ""), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("connexion : %d %s", w.Code, w.Body)
	}
	c := cookieSession(t, w)
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode || c.Path != "/" {
		t.Errorf("attributs du cookie incorrects : %+v", c)
	}
	if c.MaxAge != int((24 * time.Hour).Seconds()) {
		t.Errorf("durée du cookie : %d", c.MaxAge)
	}
	avecCookie := func(r *http.Request) { r.AddCookie(c) }

	if w := requete(h, "GET", "/api/infos", "", avecCookie); w.Code != http.StatusOK {
		t.Fatalf("infos avec session : %d", w.Code)
	}
	if w := requete(h, "GET", "/api/session", "", avecCookie); !strings.Contains(w.Body.String(), `"connecte":true`) {
		t.Errorf("état de session : %s", w.Body)
	}

	w = requete(h, "POST", "/api/deconnexion", "", avecCookie)
	if w.Code != http.StatusOK {
		t.Fatalf("déconnexion : %d", w.Code)
	}
	if cookieSession(t, w).MaxAge >= 0 {
		t.Error("le cookie doit être effacé à la déconnexion")
	}
	// Le même cookie, rejoué, ne doit plus fonctionner.
	if w := requete(h, "GET", "/api/infos", "", avecCookie); w.Code != http.StatusUnauthorized {
		t.Errorf("session encore valide après déconnexion : %d", w.Code)
	}
}

func TestConnexionRefusee(t *testing.T) {
	_, h := nouveauServeur(t, false, nil)
	for _, c := range []struct{ nom, corps string }{
		{"mauvais mot de passe", corpsConnexion("moi", "faux", "")},
		{"mauvais identifiant", corpsConnexion("lui", "secret très long", "")},
		{"vide", corpsConnexion("", "", "")},
	} {
		w := requete(h, "POST", "/api/connexion", c.corps, nil)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s : %d", c.nom, w.Code)
		}
		if len(w.Result().Cookies()) != 0 {
			t.Errorf("%s : cookie posé malgré l'échec", c.nom)
		}
	}
	// Message identique quel que soit l'élément erroné.
	a := requete(h, "POST", "/api/connexion", corpsConnexion("moi", "faux", ""), func(r *http.Request) { r.RemoteAddr = "198.51.100.1:1" })
	b := requete(h, "POST", "/api/connexion", corpsConnexion("lui", "secret très long", ""), func(r *http.Request) { r.RemoteAddr = "198.51.100.2:1" })
	if a.Body.String() != b.Body.String() {
		t.Error("les messages d'erreur révèlent quel élément est faux")
	}
}

func TestConnexionRequeteInvalide(t *testing.T) {
	_, h := nouveauServeur(t, false, nil)
	if w := requete(h, "POST", "/api/connexion", `{"identifiant":`, nil); w.Code != http.StatusBadRequest {
		t.Errorf("JSON tronqué : %d", w.Code)
	}
	if w := requete(h, "POST", "/api/connexion", `{"x":1}`, nil); w.Code != http.StatusBadRequest {
		t.Errorf("champ inconnu : %d", w.Code)
	}
	gros := `{"identifiant":"` + strings.Repeat("a", 10_000) + `"}`
	// 413 depuis la deuxième recette (avant : 400 générique).
	if w := requete(h, "POST", "/api/connexion", gros, nil); w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("corps trop gros : %d", w.Code)
	}
	w := requete(h, "POST", "/api/connexion", corpsConnexion("moi", "secret très long", ""),
		func(r *http.Request) { r.Header.Set("Content-Type", "application/x-www-form-urlencoded") })
	if w.Code != http.StatusUnsupportedMediaType {
		t.Errorf("formulaire classique : %d", w.Code)
	}
}

func TestLimitationDesTentatives(t *testing.T) {
	_, h := nouveauServeur(t, false, nil)
	viaProxy := func(ip string) func(*http.Request) {
		return func(r *http.Request) {
			r.RemoteAddr = "172.17.0.1:1234"
			r.Header.Set("X-Forwarded-For", ip)
		}
	}
	for i := 0; i < 5; i++ {
		requete(h, "POST", "/api/connexion", corpsConnexion("moi", "faux", ""), viaProxy("198.51.100.7"))
	}
	// Bloqué, même avec le bon mot de passe.
	w := requete(h, "POST", "/api/connexion", corpsConnexion("moi", "secret très long", ""), viaProxy("198.51.100.7"))
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" {
		t.Fatalf("blocage attendu : %d %s", w.Code, w.Body)
	}
	// Une autre IP réelle derrière le même proxy n'est pas bloquée.
	w = requete(h, "POST", "/api/connexion", corpsConnexion("moi", "secret très long", ""), viaProxy("198.51.100.8"))
	if w.Code != http.StatusOK {
		t.Errorf("autre IP bloquée à tort : %d", w.Code)
	}
	// Un client direct ne peut pas contourner le blocage en forgeant X-Forwarded-For.
	for i := 0; i < 5; i++ {
		requete(h, "POST", "/api/connexion", corpsConnexion("moi", "faux", ""),
			func(r *http.Request) { r.Header.Set("X-Forwarded-For", fmt.Sprintf("10.0.0.%d", i)) })
	}
	w = requete(h, "POST", "/api/connexion", corpsConnexion("moi", "secret très long", ""),
		func(r *http.Request) { r.Header.Set("X-Forwarded-For", "10.9.9.9") })
	if w.Code != http.StatusTooManyRequests {
		t.Errorf("contournement par X-Forwarded-For forgé possible : %d", w.Code)
	}
}

func TestTOTPObligatoireSiActive(t *testing.T) {
	s, h := nouveauServeur(t, true, nil)
	t0 := time.Unix(1_800_000_000, 0)
	s.maintenant = func() time.Time { return t0 }

	if w := requete(h, "GET", "/api/session", "", nil); !strings.Contains(w.Body.String(), `"totp":true`) {
		t.Errorf("l'interface doit savoir que le code est demandé : %s", w.Body)
	}
	if w := requete(h, "POST", "/api/connexion", corpsConnexion("moi", "secret très long", ""), nil); w.Code != http.StatusUnauthorized {
		t.Errorf("sans code : %d", w.Code)
	}
	if w := requete(h, "POST", "/api/connexion", corpsConnexion("moi", "secret très long", "123456"), nil); w.Code != http.StatusUnauthorized {
		t.Errorf("mauvais code : %d", w.Code)
	}
	code, _ := totp.GenerateCode(secretOTP, t0)
	if w := requete(h, "POST", "/api/connexion", corpsConnexion("moi", "secret très long", code), nil); w.Code != http.StatusOK {
		t.Errorf("bon code : %d %s", w.Code, w.Body)
	}
	// Code juste mais mot de passe faux : refusé.
	code2, _ := totp.GenerateCode(secretOTP, t0.Add(30*time.Second))
	s.maintenant = func() time.Time { return t0.Add(30 * time.Second) }
	if w := requete(h, "POST", "/api/connexion", corpsConnexion("moi", "faux", code2), nil); w.Code != http.StatusUnauthorized {
		t.Errorf("mot de passe faux avec bon code : %d", w.Code)
	}
}

func TestVerificationOrigine(t *testing.T) {
	_, h := nouveauServeur(t, false, nil)
	cas := []struct {
		nom, origine string
	}{
		{"absente", ""},
		{"autre site", "https://attaquant.exemple"},
		{"http au lieu de https", "http://notes.exemple.fr"},
		{"null", "null"},
	}
	for _, c := range cas {
		w := requete(h, "POST", "/api/connexion", corpsConnexion("moi", "secret très long", ""),
			func(r *http.Request) {
				r.Header.Del("Origin")
				if c.origine != "" {
					r.Header.Set("Origin", c.origine)
				}
			})
		if w.Code != http.StatusForbidden {
			t.Errorf("origine %s : %d", c.nom, w.Code)
		}
	}
	// Les lectures ne sont pas concernées.
	if w := requete(h, "GET", "/api/session", "", nil); w.Code != http.StatusOK {
		t.Errorf("GET refusé : %d", w.Code)
	}
}

func TestEnTetesDeSecurite(t *testing.T) {
	_, h := nouveauServeur(t, false, nil)
	for _, chemin := range []string{"/", "/api/session", "/api/inconnu", "/sante"} {
		w := requete(h, "GET", chemin, "", nil)
		attendus := map[string]string{
			"Content-Security-Policy": PolitiqueContenu,
			"X-Content-Type-Options":  "nosniff",
			"Referrer-Policy":         "no-referrer",
			"X-Frame-Options":         "SAMEORIGIN",
		}
		for k, v := range attendus {
			if got := w.Header().Get(k); got != v {
				t.Errorf("%s : %s = %q", chemin, k, got)
			}
		}
	}
	csp := PolitiqueContenu
	for _, interdit := range []string{"unsafe-inline", "unsafe-eval", "http:", "https:", "*"} {
		if strings.Contains(csp, interdit) {
			t.Errorf("la CSP contient %q", interdit)
		}
	}
	if !strings.Contains(csp, "frame-ancestors 'self'") {
		t.Error("frame-ancestors manquant")
	}
}

func TestInterfaceStatique(t *testing.T) {
	interf := fstest.MapFS{
		"index.html":          {Data: []byte("<!doctype html><title>Notes</title>")},
		"assets/app-abc12.js": {Data: []byte("console.log(1)")},
		"assets/sous/x.css":   {Data: []byte("a{}")},
	}
	_, h := nouveauServeur(t, false, interf)

	w := requete(h, "GET", "/", "", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "<title>Notes") || w.Header().Get("Cache-Control") != "no-cache" {
		t.Errorf("index : %d %q", w.Code, w.Header().Get("Cache-Control"))
	}
	w = requete(h, "GET", "/assets/app-abc12.js", "", nil)
	if w.Code != 200 || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("asset : %d", w.Code)
	}
	// Navigation de l'interface : renvoie index.html.
	if w := requete(h, "GET", "/notes/Dossier/Ma%20note%20%C3%A9t%C3%A9", "", nil); w.Code != 200 || !strings.Contains(w.Body.String(), "<title>Notes") {
		t.Errorf("route d'interface : %d", w.Code)
	}
	// Fichier manquant avec extension : 404.
	if w := requete(h, "GET", "/assets/absent.js", "", nil); w.Code != 404 {
		t.Errorf("fichier absent : %d", w.Code)
	}
	// Aucun listage de dossier.
	if w := requete(h, "GET", "/assets/", "", nil); strings.Contains(w.Body.String(), "app-abc12.js") {
		t.Error("listage de dossier")
	}
	// Remontée de dossier.
	for _, p := range []string{"/../../etc/passwd", "/assets/../../go.mod", "/%2e%2e/%2e%2e/etc/passwd"} {
		w := requete(h, "GET", p, "", nil)
		if strings.Contains(w.Body.String(), "root:") || strings.Contains(w.Body.String(), "module ") {
			t.Errorf("remontée possible via %s", p)
		}
	}
	// Méthode modifiante sur l'interface.
	if w := requete(h, "POST", "/", "", nil); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST sur l'interface : %d", w.Code)
	}
	// Route d'API inconnue : JSON 404, jamais l'interface.
	if w := requete(h, "GET", "/api/inconnu", "", nil); w.Code != 404 || !strings.Contains(w.Body.String(), "erreur") {
		t.Errorf("API inconnue : %d %s", w.Code, w.Body)
	}
}

func TestSansInterface(t *testing.T) {
	_, h := nouveauServeur(t, false, nil)
	w := requete(h, "GET", "/", "", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Interface non compilée") {
		t.Errorf("page de secours : %d", w.Code)
	}
}

func TestSante(t *testing.T) {
	_, h := nouveauServeur(t, false, nil)
	if w := requete(h, "GET", "/sante", "", nil); w.Code != 200 || w.Body.String() != "ok\n" {
		t.Errorf("santé : %d %q", w.Code, w.Body)
	}
}

// Des tentatives envoyées en parallèle depuis une même IP ne doivent pas
// dépasser le seuil de blocage (5 mots de passe réellement vérifiés au plus).
func TestLimiteurRequetesParalleles(t *testing.T) {
	_, h := nouveauServeur(t, false, nil)
	const n = 40
	codes := make(chan int, n)
	var depart sync.WaitGroup
	depart.Add(1)
	for i := 0; i < n; i++ {
		go func() {
			depart.Wait()
			codes <- requete(h, "POST", "/api/connexion", corpsConnexion("moi", "faux", ""), nil).Code
		}()
	}
	depart.Done()
	verifies := 0
	for i := 0; i < n; i++ {
		switch c := <-codes; c {
		case http.StatusUnauthorized:
			verifies++
		case http.StatusTooManyRequests, http.StatusServiceUnavailable:
		default:
			t.Errorf("code inattendu : %d", c)
		}
	}
	if verifies > 5 {
		t.Fatalf("%d mots de passe vérifiés en parallèle, 5 au plus attendus", verifies)
	}
}

// En IPv6, changer d'adresse dans le même /64 ne contourne pas le blocage.
func TestLimiteurIPv6ParPrefixe(t *testing.T) {
	_, h := nouveauServeur(t, false, nil)
	for i := 1; i <= 6; i++ {
		ip := fmt.Sprintf("[2001:db8:1:2::%x]:443", i)
		w := requete(h, "POST", "/api/connexion", corpsConnexion("moi", "faux", ""), func(r *http.Request) { r.RemoteAddr = ip })
		if i <= 5 && w.Code != http.StatusUnauthorized {
			t.Fatalf("essai %d : %d", i, w.Code)
		}
		if i == 6 && w.Code != http.StatusTooManyRequests {
			t.Fatalf("6e essai dans le même /64 : %d, 429 attendu", w.Code)
		}
	}
}

func TestHSTSEtNomCookie(t *testing.T) {
	_, h := nouveauServeur(t, false, nil)
	w := requete(h, "GET", "/api/session", "", nil)
	if w.Header().Get("Strict-Transport-Security") == "" {
		t.Error("HSTS absent alors que l'origine est en https")
	}
	if !strings.HasPrefix(NomCookie, "__Host-") {
		t.Error("le cookie doit porter le préfixe __Host-")
	}
}

func TestCorpsTropGrosRefuse(t *testing.T) {
	_, h := nouveauServeur(t, false, nil)
	gros := `{"identifiant":"` + strings.Repeat("a", 2<<20) + `"}`
	if w := requete(h, "POST", "/api/connexion", gros, nil); w.Code == http.StatusOK || w.Code == http.StatusUnauthorized {
		t.Fatalf("corps de 2 Mio accepté : %d", w.Code)
	}
}
