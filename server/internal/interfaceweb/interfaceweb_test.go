package interfaceweb

import (
	"os"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

func TestDrawioDepuis(t *testing.T) {
	ok := fstest.MapFS{
		"dist/drawio/VERSION":    {Data: []byte("32.8.8-0123abcd\n")},
		"dist/drawio/index.html": {Data: []byte("<!DOCTYPE html>")},
	}
	fichiers, version, present := drawioDepuis(ok)
	if !present || version != "32.8.8-0123abcd" || fichiers == nil {
		t.Fatalf("draw.io non trouvé : %v %q", present, version)
	}

	cas := map[string]fstest.MapFS{
		"absent":         {"dist/LISEZMOI.txt": {Data: []byte("x")}},
		"sans index":     {"dist/drawio/VERSION": {Data: []byte("1.0")}},
		"sans version":   {"dist/drawio/index.html": {Data: []byte("x")}},
		"version vide":   {"dist/drawio/VERSION": {Data: []byte("\n")}, "dist/drawio/index.html": {Data: []byte("x")}},
		"version piégée": {"dist/drawio/VERSION": {Data: []byte("../x")}, "dist/drawio/index.html": {Data: []byte("x")}},
	}
	for nom, f := range cas {
		if _, _, present := drawioDepuis(f); present {
			t.Errorf("%s : draw.io ne devrait pas être disponible", nom)
		}
	}
}

// Les fichiers de configuration de draw.io (scripts/drawio/) ne chargent rien
// depuis Internet et désactivent les services en ligne.
func TestConfigurationDrawioSansAppelExterne(t *testing.T) {
	lire := func(nom string) string {
		t.Helper()
		b, err := os.ReadFile("../../../scripts/drawio/" + nom)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	index := lire("index.html")
	if regexp.MustCompile(`(?i)(src|href)\s*=\s*"(https?:)?//`).MatchString(index) {
		t.Error("index.html charge une ressource externe")
	}
	if regexp.MustCompile(`(?i)<script>|<style|\son[a-z]+\s*=`).MatchString(index) {
		t.Error("index.html contient un script ou un style en ligne (refusés par la CSP)")
	}
	pre := lire("PreConfig.js")
	for _, attendu := range []string{
		`p['lockdown'] = '1'`, `p['stealth'] = '1'`, `p['pwa'] = '0'`, `p['plugins'] = '0'`,
		`p['gapi'] = '0'`, `p['od'] = '0'`, `p['gh'] = '0'`, `p['gl'] = '0'`, `p['tr'] = '0'`,
		"var langues = { 'en': 1, 'fr': 1, 'es': 1, 'de': 1 };", `window.EXPORT_URL = null`, `enableAi: false`, `compact: true`,
		`window.ALLOW_CUSTOM_PLUGINS = false`,
	} {
		if !strings.Contains(pre, attendu) {
			t.Errorf("PreConfig.js : %q manquant", attendu)
		}
	}
	post := lire("PostConfig.js")
	for _, attendu := range []string{"Editor.enableWebFonts = false", "Editor.enableServiceWorker = false", "window.ICONSEARCH_PATH = null"} {
		if !strings.Contains(post, attendu) {
			t.Errorf("PostConfig.js : %q manquant", attendu)
		}
	}
	// Feuille de style propre : lien vers GitHub de l'interface masqué, aucune ressource chargée.
	css := lire("notes-app.css")
	if !strings.Contains(index, `href="styles/notes-app.css"`) {
		t.Error("index.html ne charge pas styles/notes-app.css")
	}
	if !strings.Contains(css, `a[href="https://github.com/jgraph/drawio"]`) || !strings.Contains(css, "display: none !important") {
		t.Error("notes-app.css : lien GitHub non masqué")
	}
	if regexp.MustCompile(`(?i)url\s*\(|@import`).MatchString(css) {
		t.Error("notes-app.css charge une ressource")
	}
	// Aucune adresse externe dans la configuration (hors commentaires d'exemple).
	for nom, texte := range map[string]string{"PreConfig.js": pre, "PostConfig.js": post} {
		for _, ligne := range strings.Split(texte, "\n") {
			l := strings.TrimSpace(ligne)
			if strings.HasPrefix(l, "//") || strings.HasPrefix(l, "*") || strings.HasPrefix(l, "/*") {
				continue
			}
			if regexp.MustCompile(`https?://`).MatchString(l) {
				t.Errorf("%s : adresse externe : %s", nom, l)
			}
		}
	}
}
