package importobsidian

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// sceneCompressee : vecteur « scène Excalidraw » produit par la bibliothèque
// LZ-String de référence (voir testdata/generer.js).
func sceneCompressee(t *testing.T) (texte, compresse string) {
	t.Helper()
	b, err := os.ReadFile("../lzstring/testdata/vecteurs.json")
	if err != nil {
		t.Fatal(err)
	}
	var v []struct{ Nom, Texte, Compresse string }
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	for _, x := range v {
		if x.Nom == "scène Excalidraw" {
			return x.Texte, x.Compresse
		}
	}
	t.Fatal("vecteur absent")
	return "", ""
}

// couper découpe en lignes de n caractères séparées par une ligne vide.
func couper(s string, n int, fin string) string {
	var b strings.Builder
	for i := 0; i < len(s); i += n {
		b.WriteString(s[i:min(i+n, len(s))])
		b.WriteString(fin + fin)
	}
	return strings.TrimSpace(b.String())
}

const enTeteTest = "---\n\nexcalidraw-plugin: parsed\ntags: [excalidraw]\n\n---\n==⚠  Switch to EXCALIDRAW VIEW ⚠==\n\n\n# Excalidraw Data\n\n## Text Elements\n"

func TestConvertirDessinFormats(t *testing.T) {
	_, comp := sceneCompressee(t)
	jsonSimple := `{"type":"excalidraw","version":2,"source":"x","elements":[{"id":"a","type":"rectangle","x":1,"y":2}],"appState":{"gridSize":null},"files":{}}`
	sansRien := func(string) (imageLue, error) { return imageLue{}, errIntrouvable }
	cas := []struct {
		nom, contenu string
		erreur       string // "" : conversion attendue
	}{
		{"compressé, %% autour de ## Drawing", enTeteTest + "%%\n## Drawing\n```compressed-json\n" + couper(comp, 16, "\n") + "\n```\n%%", ""},
		{"compressé sans %%", enTeteTest + "## Drawing\n```compressed-json\n" + comp + "\n```\n", ""},
		{"compressé, fins de ligne CRLF", strings.ReplaceAll(enTeteTest+"%%\n## Drawing\n```compressed-json\n"+couper(comp, 10, "\n")+"\n```\n%%\n", "\n", "\r\n"), ""},
		{"# Drawing au lieu de ## Drawing", enTeteTest + "%%\n# Drawing\n```compressed-json\n" + comp + "\n```\n%%", ""},
		{"ancien format json", "---\nexcalidraw-plugin: parsed\n---\n# Drawing\n```json\n" + jsonSimple + "\n```\n", ""},
		{"JSON brut sans bloc", "# Drawing\n" + jsonSimple + "\n%%\n", ""},
		{"sans titre, bloc compressed-json", "texte\n```compressed-json\n" + comp + "\n```\n", ""},
		{"titre « Drawing » dans les textes puis vrai bloc", enTeteTest + "## Drawing\ntexte ^abc\n\n%%\n## Drawing\n```json\n" + jsonSimple + "\n```\n%%", ""},
		{"BOM", "\ufeff# Drawing\n```json\n" + jsonSimple + "\n```\n", ""},
		{"aucun bloc", enTeteTest + "Bonjour ^a\n", "introuvable"},
		{"compressé invalide", "## Drawing\n```compressed-json\nCeci n'est pas du LZ-String !\n```\n", "décompression"},
		{"compressé tronqué", "## Drawing\n```compressed-json\n" + comp[:len(comp)/2] + "\n```\n", "tronquées"},
		{"JSON invalide", "## Drawing\n```json\n{\"type\":\"excalidraw\",\n```\n", "JSON"},
		{"pas un objet", "## Drawing\n```json\n[1,2]\n```\n", "JSON"},
		{"type différent", "## Drawing\n```json\n{\"type\":\"autre\",\"elements\":[]}\n```\n", "type"},
		{"elements absent", "## Drawing\n```json\n{\"type\":\"excalidraw\"}\n```\n", "elements"},
		{"bloc non fermé", "## Drawing\n```json\n" + jsonSimple + "\n", "non fermé"},
		{"langue inconnue", "## Drawing\n```yaml\na: 1\n```\n", "inconnu"},
	}
	for _, c := range cas {
		t.Run(c.nom, func(t *testing.T) {
			res, err := convertirDessin([]byte(c.contenu), sansRien)
			if c.erreur != "" {
				if err == nil || !strings.Contains(err.Error(), c.erreur) {
					t.Fatalf("erreur %v, attendu %q", err, c.erreur)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var sc map[string]json.RawMessage
			if err := json.Unmarshal(res.json, &sc); err != nil {
				t.Fatalf("JSON produit invalide : %v", err)
			}
			if string(sc["type"]) != `"excalidraw"` || res.elements != 1 {
				t.Fatalf("scène : %s", res.json)
			}
			for _, k := range []string{"version", "source", "elements", "appState", "files"} {
				if _, ok := sc[k]; !ok {
					t.Errorf("clé %s absente", k)
				}
			}
			if !strings.HasPrefix(string(res.json), "{\n  \"type\": \"excalidraw\",\n  \"version\": 2,") {
				t.Errorf("ordre des clés : %.60s", res.json)
			}
		})
	}
}

func TestConvertirDessinImages(t *testing.T) {
	scene := `{"type":"excalidraw","elements":[` +
		`{"id":"1","type":"image","fileId":"img1"},` +
		`{"id":"2","type":"image","fileId":"img2"},` +
		`{"id":"3","type":"image","fileId":"absente"},` +
		`{"id":"4","type":"image","fileId":"note"},` +
		`{"id":"5","type":"image","fileId":"donnee"},` +
		`{"id":"6","type":"image","fileId":"deja"},` +
		`{"id":"7","type":"image","fileId":"latex"},` +
		`{"id":"8","type":"image","fileId":"url"},` +
		`{"id":"9","type":"image","fileId":"inconnu"},` +
		`{"id":"10","type":"image","fileId":"supprime","isDeleted":true},` +
		`{"id":"11","type":"image","fileId":"heic"}` +
		`],"files":{"deja":{"mimeType":"image/png","id":"deja","dataURL":"data:image/png;base64,AA=="}},"autreCle":{"x":1}}`
	contenu := enTeteTest + "## Embedded Files\n" +
		"img1: [[photo.png|100]]\n\n" +
		"img2: [[dossier/schéma.svg]]\n\n" +
		"absente: [[absente.png]]\n\n" +
		"note: [[Ma note]]\n\n" +
		"donnee: ![](data:image/jpeg;base64,/9j/AA==)\n\n" +
		"latex: $$x^2$$\n\n" +
		"url: https://exemple.org/a.png\n\n" +
		"heic: [[photo.heic]]\n\n" +
		"%%\n## Drawing\n```json\n" + scene + "\n```\n%%\n"
	date := time.UnixMilli(1700000000000)
	lire := func(cible string) (imageLue, error) {
		switch cible {
		case "photo.png":
			return imageLue{chemin: "images/photo.png", donnees: []byte{1, 2, 3}, date: date}, nil
		case "dossier/schéma.svg":
			return imageLue{chemin: "dossier/schéma.svg", donnees: []byte("<svg/>"), date: date}, nil
		case "Ma note":
			return imageLue{chemin: "Ma note.md"}, nil
		case "photo.heic":
			return imageLue{chemin: "photo.heic"}, nil
		}
		return imageLue{}, errIntrouvable
	}
	res, err := convertirDessin([]byte(contenu), lire)
	if err != nil {
		t.Fatal(err)
	}
	var sc struct {
		Files    map[string]map[string]any
		AutreCle map[string]int `json:"autreCle"`
	}
	if err := json.Unmarshal(res.json, &sc); err != nil {
		t.Fatal(err)
	}
	attendus := map[string]string{
		"img1":   "data:image/png;base64,AQID",
		"img2":   "data:image/svg+xml;base64,PHN2Zy8+",
		"donnee": "data:image/jpeg;base64,/9j/AA==",
		"deja":   "data:image/png;base64,AA==",
	}
	if len(sc.Files) != len(attendus) {
		t.Errorf("files : %v", sc.Files)
	}
	for id, url := range attendus {
		if sc.Files[id]["dataURL"] != url || sc.Files[id]["id"] != id {
			t.Errorf("files[%s] = %v", id, sc.Files[id])
		}
	}
	if sc.Files["img1"]["created"] != float64(1700000000000) || sc.Files["img1"]["mimeType"] != "image/png" {
		t.Errorf("img1 : %v", sc.Files["img1"])
	}
	if sc.AutreCle["x"] != 1 {
		t.Error("clé inconnue de la scène perdue")
	}
	if res.images != 4 || len(res.avertissements) != 6 {
		t.Errorf("images %d, avertissements %q", res.images, res.avertissements)
	}
	tout := strings.Join(res.avertissements, "\n")
	for _, s := range []string{"absente.png", "Ma note.md", "LaTeX", "distante", "inconnu", "photo.heic"} {
		if !strings.Contains(tout, s) {
			t.Errorf("avertissement sur %q absent : %s", s, tout)
		}
	}
	if strings.Contains(tout, "supprime") {
		t.Error("image d'un élément supprimé signalée")
	}
}
