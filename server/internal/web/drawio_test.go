package web

import (
	"bytes"
	"compress/gzip"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

const versionTest = "32.8.8-abc123"

func gzipTexte(t *testing.T, s string) []byte {
	t.Helper()
	var b bytes.Buffer
	zw, err := gzip.NewWriterLevel(&b, gzip.BestCompression)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(zw, s); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// grosScript : plus gros que les tampons de copie, pour vérifier le service en flux.
var grosScript = strings.Repeat("var a = 'draw.io';\n", 200_000) // ≈ 3,8 Mo

func fichiersDrawioTest(t *testing.T) fstest.MapFS {
	return fstest.MapFS{
		"index.html":           {Data: []byte("<!DOCTYPE html><title>draw.io</title>")},
		"VERSION":              {Data: []byte(versionTest + "\n")},
		"js/app.min.js.gz":     {Data: gzipTexte(t, grosScript)},
		"images/logo.png":      {Data: []byte("\x89PNG...")},
		"styles/.cache":        {Data: []byte("caché")},
		"resources/dia_fr.txt": {Data: []byte("a=b")},
	}
}

// serveurDrawio : serveur avec draw.io et une fonction de requête (connectée ou non).
func serveurDrawio(t *testing.T, fichiers fs.FS) (func(chemin string, connecte bool, modif func(*http.Request)) *httptest.ResponseRecorder, *Serveur) {
	t.Helper()
	s, h := nouveauServeur(t, false, nil)
	s.DefinirDrawio(fichiers, versionTest)
	w := requete(h, "POST", "/api/connexion", corpsConnexion("moi", "secret très long", ""), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("connexion : %d", w.Code)
	}
	c := cookieSession(t, w)
	return func(chemin string, connecte bool, modif func(*http.Request)) *httptest.ResponseRecorder {
		return requete(h, "GET", chemin, "", func(r *http.Request) {
			if connecte {
				r.AddCookie(c)
			}
			if modif != nil {
				modif(r)
			}
		})
	}, s
}

const base = "/drawio/" + versionTest + "/"

func TestDrawioSansSession(t *testing.T) {
	get, _ := serveurDrawio(t, fichiersDrawioTest(t))
	// Fichiers publics : servis sans cookie (cadre isolé d'origine opaque),
	// lisibles depuis une autre origine, sans identifiants.
	for _, c := range []string{base + "index.html", base + "js/app.min.js", base + "images/logo.png"} {
		w := get(c, false, func(r *http.Request) {
			r.Header.Set("Origin", "null")
			r.Header.Set("Sec-Fetch-Dest", "iframe")
		})
		if w.Code != http.StatusOK {
			t.Errorf("%s sans session : %d", c, w.Code)
		}
		h := w.Header()
		if h.Get("Access-Control-Allow-Origin") != "*" || h.Get("Access-Control-Allow-Credentials") != "" {
			t.Errorf("%s : CORS %q %q", c, h.Get("Access-Control-Allow-Origin"), h.Get("Access-Control-Allow-Credentials"))
		}
		if h.Get("Cross-Origin-Resource-Policy") != "cross-origin" {
			t.Errorf("%s : CORP %q", c, h.Get("Cross-Origin-Resource-Policy"))
		}
		if h.Get("Set-Cookie") != "" {
			t.Errorf("%s : cookie posé", c)
		}
	}
	// Le reste de l'application reste protégé et en même origine seulement.
	w := get("/api/infos", false, nil)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("/api/infos sans session : %d", w.Code)
	}
	w = get("/api/infos", true, nil)
	if w.Header().Get("Access-Control-Allow-Origin") != "" || w.Header().Get("Cross-Origin-Resource-Policy") != "same-origin" {
		t.Error("en-têtes cross-origin hors de /drawio/")
	}
}

func TestDrawioPageSeulementDansUnCadre(t *testing.T) {
	get, _ := serveurDrawio(t, fichiersDrawioTest(t))
	for dest, attendu := range map[string]int{
		"iframe":   http.StatusOK,
		"":         http.StatusOK, // navigateur ancien : la directive sandbox protège
		"document": http.StatusNotFound,
		"object":   http.StatusNotFound,
		"embed":    http.StatusNotFound,
		"frame":    http.StatusNotFound,
		"script":   http.StatusNotFound,
	} {
		w := get(base+"index.html", false, func(r *http.Request) {
			if dest != "" {
				r.Header.Set("Sec-Fetch-Dest", dest)
			}
		})
		if w.Code != attendu {
			t.Errorf("Sec-Fetch-Dest %q : %d", dest, w.Code)
		}
		if w.Code == http.StatusOK {
			if !strings.Contains(w.Header().Get("Vary"), "Sec-Fetch-Dest") || w.Header().Get("Cache-Control") != "no-cache" {
				t.Errorf("index.html : Vary %q, Cache-Control %q", w.Header().Get("Vary"), w.Header().Get("Cache-Control"))
			}
		}
	}
	// Les autres fichiers ne dépendent pas de Sec-Fetch-Dest.
	w := get(base+"js/app.min.js", false, func(r *http.Request) { r.Header.Set("Sec-Fetch-Dest", "script") })
	if w.Code != http.StatusOK {
		t.Errorf("script : %d", w.Code)
	}
}

func TestDrawioServiceGzipEtCache(t *testing.T) {
	get, _ := serveurDrawio(t, fichiersDrawioTest(t))
	w := get(base+"js/app.min.js", true, func(r *http.Request) { r.Header.Set("Accept-Encoding", "gzip, deflate, br") })
	if w.Code != http.StatusOK {
		t.Fatalf("statut %d", w.Code)
	}
	h := w.Header()
	if h.Get("Content-Encoding") != "gzip" {
		t.Errorf("Content-Encoding = %q", h.Get("Content-Encoding"))
	}
	if !strings.Contains(h.Get("Vary"), "Accept-Encoding") {
		t.Errorf("Vary = %q", h.Get("Vary"))
	}
	if h.Get("Content-Type") != "text/javascript; charset=utf-8" {
		t.Errorf("Content-Type = %q", h.Get("Content-Type"))
	}
	if h.Get("Cache-Control") != CacheDrawio || !strings.Contains(CacheDrawio, "private") {
		t.Errorf("Cache-Control = %q", h.Get("Cache-Control"))
	}
	zr, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	brut, err := io.ReadAll(zr)
	if err != nil || string(brut) != grosScript {
		t.Fatalf("contenu décompressé différent (%d octets, %v)", len(brut), err)
	}

	// Navigateur sans gzip : décompression au fil de l'envoi.
	for _, ae := range []string{"", "identity", "gzip;q=0", "br"} {
		w = get(base+"js/app.min.js", true, func(r *http.Request) { r.Header.Set("Accept-Encoding", ae) })
		if w.Code != http.StatusOK || w.Header().Get("Content-Encoding") != "" || w.Body.String() != grosScript {
			t.Errorf("Accept-Encoding %q : statut %d, codage %q, %d octets", ae, w.Code, w.Header().Get("Content-Encoding"), w.Body.Len())
		}
		if !strings.Contains(w.Header().Get("Vary"), "Accept-Encoding") {
			t.Errorf("Accept-Encoding %q : Vary absent", ae)
		}
	}

	// Fichier non compressé, et index par défaut.
	w = get(base+"images/logo.png", true, nil)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/png" || w.Header().Get("Content-Encoding") != "" {
		t.Errorf("png : %d %q %q", w.Code, w.Header().Get("Content-Type"), w.Header().Get("Content-Encoding"))
	}
	w = get(base, true, nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "<title>draw.io</title>") {
		t.Errorf("index : %d", w.Code)
	}
	// Plage d'octets sur un fichier non compressé (service en flux par ServeContent).
	w = get(base+"images/logo.png", true, func(r *http.Request) { r.Header.Set("Range", "bytes=0-3") })
	if w.Code != http.StatusPartialContent || w.Body.String() != "\x89PNG" {
		t.Errorf("plage : %d %q", w.Code, w.Body.String())
	}
}

func TestDrawioRefus(t *testing.T) {
	get, _ := serveurDrawio(t, fichiersDrawioTest(t))
	for _, c := range []string{
		"/drawio/0.0.1-ancien/index.html", // autre version
		"/drawio/" + versionTest,          // sans fichier ni « / »
		base + "absent.js",
		base + "js/app.min.js.gz", // version compressée : jamais demandée directement
		base + "styles/.cache",    // fichier caché
		base + "js/",              // dossier : jamais listé
		base + "..%2f..%2fVERSION",
	} {
		w := get(c, true, nil)
		if w.Code != http.StatusNotFound {
			t.Errorf("%s : %d", c, w.Code)
		}
	}
	// « .. » ne sort jamais des fichiers de draw.io.
	w := get(base+"../../api/infos", true, nil)
	if w.Code == http.StatusOK && strings.Contains(w.Body.String(), "televersementMaxMo") {
		t.Error("remontée hors de /drawio/")
	}
}

func TestDrawioPolitiqueContenu(t *testing.T) {
	get, _ := serveurDrawio(t, fichiersDrawioTest(t))
	w := get(base+"index.html", true, nil)
	csp := w.Header().Get("Content-Security-Policy")
	if csp != PolitiqueDrawio {
		t.Fatalf("CSP = %q", csp)
	}
	// Aucun domaine externe, aucun script en ligne, pas d'eval.
	if regexp.MustCompile(`https?:|wss?:|\*`).MatchString(csp) {
		t.Errorf("la CSP de draw.io autorise un domaine externe : %q", csp)
	}
	for _, interdit := range []string{"'unsafe-eval'", "'wasm-unsafe-eval'", "script-src 'self' 'unsafe-inline'",
		"allow-same-origin", "allow-top-navigation", "allow-forms", "allow-popups-to-escape-sandbox", "blob:; child", "worker-src 'self' blob:"} {
		if strings.Contains(csp, interdit) {
			t.Errorf("la CSP de draw.io contient %q", interdit)
		}
	}
	for _, attendu := range []string{"connect-src 'self'", "img-src 'self' data: blob:", "frame-ancestors 'self'", "object-src 'none'", "script-src 'self';",
		"worker-src 'none'", "frame-src 'none'", "sandbox allow-scripts allow-popups allow-modals allow-downloads"} {
		if !strings.Contains(csp, attendu) {
			t.Errorf("la CSP de draw.io ne contient pas %q", attendu)
		}
	}
	// Les autres en-têtes de sécurité restent.
	if w.Header().Get("X-Frame-Options") != "SAMEORIGIN" || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("en-têtes de sécurité manquants")
	}
	// L'application garde sa CSP stricte (non affaiblie).
	w = get("/", true, nil)
	if w.Header().Get("Content-Security-Policy") != PolitiqueContenu || strings.Contains(PolitiqueContenu, "unsafe") {
		t.Errorf("CSP de l'application modifiée : %q", w.Header().Get("Content-Security-Policy"))
	}
	if !strings.Contains(PolitiqueContenu, "frame-src 'self'") {
		t.Error("l'application doit pouvoir ouvrir draw.io dans un cadre de la même origine")
	}
	// Même une erreur (version inconnue) porte la CSP de draw.io.
	w = get("/drawio/autre/index.html", true, nil)
	if w.Header().Get("Content-Security-Policy") != PolitiqueDrawio {
		t.Error("CSP absente sur une erreur")
	}
}

// Les fichiers de draw.io ne sont jamais lus en entier en mémoire : ils sont
// ouverts et copiés en flux (lectures limitées en taille).
type fsSurveille struct {
	fs.FS
	plusGrandeLecture int
	lecturesComplete  int
}

type fichierSurveille struct {
	fs.File
	io.Seeker
	parent *fsSurveille
}

func (f *fichierSurveille) Read(p []byte) (int, error) {
	if len(p) > f.parent.plusGrandeLecture {
		f.parent.plusGrandeLecture = len(p)
	}
	return f.File.Read(p)
}

func (s *fsSurveille) Open(nom string) (fs.File, error) {
	f, err := s.FS.Open(nom)
	if err != nil {
		return nil, err
	}
	sk, ok := f.(io.Seeker)
	if !ok {
		return f, nil
	}
	return &fichierSurveille{File: f, Seeker: sk, parent: s}, nil
}

// ReadFile n'est jamais utilisé pour draw.io (il chargerait tout le fichier).
func (s *fsSurveille) ReadFile(nom string) ([]byte, error) {
	s.lecturesComplete++
	return fs.ReadFile(s.FS, nom)
}

func TestDrawioServiEnFlux(t *testing.T) {
	gros := strings.Repeat("x", 3<<20)
	surv := &fsSurveille{FS: fstest.MapFS{
		"index.html":  {Data: []byte("<!DOCTYPE html>")},
		"js/gros.png": {Data: []byte(gros)},
	}}
	get, _ := serveurDrawio(t, surv)
	w := get(base+"js/gros.png", true, nil)
	if w.Code != http.StatusOK || w.Body.Len() != len(gros) {
		t.Fatalf("statut %d, %d octets", w.Code, w.Body.Len())
	}
	if surv.lecturesComplete != 0 {
		t.Error("fichier lu en entier en mémoire (ReadFile)")
	}
	if surv.plusGrandeLecture == 0 || surv.plusGrandeLecture > 1<<20 {
		t.Errorf("lectures de %d octets : le fichier n'est pas servi en flux", surv.plusGrandeLecture)
	}
}

func TestDrawioAbsent(t *testing.T) {
	_, h := nouveauServeur(t, false, nil)
	w := requete(h, "POST", "/api/connexion", corpsConnexion("moi", "secret très long", ""), nil)
	c := cookieSession(t, w)
	w = requete(h, "GET", "/drawio/x/index.html", "", func(r *http.Request) { r.AddCookie(c) })
	if w.Code != http.StatusNotFound {
		t.Errorf("draw.io absent : %d", w.Code)
	}
	w = requete(h, "GET", "/api/infos", "", func(r *http.Request) { r.AddCookie(c) })
	if !strings.Contains(w.Body.String(), `"drawio":""`) {
		t.Errorf("infos : %s", w.Body.String())
	}
}

func TestDrawioVersionDansInfos(t *testing.T) {
	get, _ := serveurDrawio(t, fichiersDrawioTest(t))
	w := get("/api/infos", true, nil)
	if !strings.Contains(w.Body.String(), `"drawio":"`+versionTest+`"`) {
		t.Errorf("infos : %s", w.Body.String())
	}
}

func TestAccepteGzip(t *testing.T) {
	cas := map[string]bool{
		"":                      false,
		"gzip":                  true,
		"GZIP":                  true,
		"deflate, gzip;q=0.5":   true,
		"gzip;q=0":              false,
		"gzip; q=0.0":           false,
		"br, x-gzip":            true,
		"*":                     true,
		"*;q=0":                 false,
		"identity":              false,
		"gzip;q=0, *":           false,
		"br;q=1.0, gzip;q=0.8 ": true,
	}
	for entete, attendu := range cas {
		if got := accepteGzip(entete); got != attendu {
			t.Errorf("accepteGzip(%q) = %v", entete, got)
		}
	}
}
