package liens

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestSansCommentaires(t *testing.T) {
	cas := []struct{ nom, entree, attendu string }{
		{"aucun", "texte simple\n", "texte simple\n"},
		{"en ligne", "a %%secret%% b", "a  b"},
		{"plusieurs", "%%x%%a%%y%%b", "ab"},
		{"bloc", "avant\n%%\nsecret\n![[img.png]]\n%%\naprès", "avant\n\n\n\n\naprès"},
		{"CRLF", "a\r\n%%\r\nsecret\r\n%%\r\nb", "a\r\n\n\n\r\nb"},
		{"non fermé : jusqu'à la fin", "a %% secret\nsuite", "a \n"},
		{"code en ligne", "`%%` visible %%caché%%", "`%%` visible "},
		{"bloc de code", "```\n%% visible %%\n```\n%%caché%%", "```\n%% visible %%\n```\n"},
		{"commentaire contenant du code", "%%\n```\nx\n```\n%%fin", "\n\n\n\nfin"},
		{"frontmatter non concerné", "---\ntitre: 50%%\n---\n%%x%%y", "---\ntitre: 50%%\n---\ny"},
	}
	for _, c := range cas {
		if got := string(SansCommentaires([]byte(c.entree))); got != c.attendu {
			t.Errorf("%s : %q, attendu %q", c.nom, got, c.attendu)
		}
	}
	// Le texte d'origine n'est jamais modifié.
	src := []byte("a %%b%% c")
	SansCommentaires(src)
	if string(src) != "a %%b%% c" {
		t.Error("texte d'origine modifié")
	}
}

// Recette 3 : le texte d'un commentaire que la vue lecture masque ne doit
// jamais être transmis, même quand un accent grave isolé, un titre, une
// liste, une citation, un tableau ou une barrière indentée changent la
// lecture du code en ligne.
func TestSansCommentairesLecturesDivergentes(t *testing.T) {
	fuites := map[string]string{
		"titre":               "# Titre `git\n%% SECRET %% `\n",
		"liste":               "- cmd `ls\n- %% SECRET %%\n- autre `x`\n",
		"citation":            "> a `b\n>\n> %% SECRET %% `\n",
		"barre oblique":       "a `x\\\n\n%% SECRET %% `\n",
		"barrière indentée":   "    ```\n%% SECRET %%\n",
		"tableau":             "| a `b |\n|---|\n| %% SECRET %% ` |\n",
		"titre souligné":      "a `b\n---\n%% SECRET %% `\n",
		"séparateur":          "a `b\n***\n%% SECRET %% `\n",
		"titre après":         "a `b\n## h\n%% SECRET %% `\n",
		"code dans le comm.":  "%% a `%%` b %% X %% SECRET",
		"barrière tabulation": "\t```\n%% SECRET %%\n",
	}
	for nom, texte := range fuites {
		if got := string(SansCommentaires([]byte(texte))); strings.Contains(got, "SECRET") {
			t.Errorf("%s : texte de commentaire transmis : %q", nom, got)
		}
	}
	// Les cas ordinaires ne changent pas.
	visibles := map[string]string{
		"`%%` visible %%caché%%":          "`%%` visible ",
		"```\n%% visible %%\n```\nfin":    "```\n%% visible %%\n```\nfin",
		"a `x %% y` b":                    "a `x %% y` b",
		"   ```\n%% visible %%\n   ```\n": "   ```\n%% visible %%\n   ```\n",
		"pas de commentaire | `a` | b":    "pas de commentaire | `a` | b",
		"``a ` %% b`` %%x%%":              "``a ` %% b`` ",
	}
	for texte, attendu := range visibles {
		if got := string(SansCommentaires([]byte(texte))); got != attendu {
			t.Errorf("%q : %q, attendu %q", texte, got, attendu)
		}
	}
}

// Une barre oblique inverse en fin de ligne n'efface pas la ligne vide qui
// suit : le code en ligne ne franchit pas la fin du paragraphe.
func TestZonesCodeBarreObliqueFinDeLigne(t *testing.T) {
	s := []byte("a `x\\\n\nb `y")
	for _, z := range zonesCode(s) {
		t.Errorf("zone de code inattendue %v (%q)", z, s[z[0]:z[1]])
	}
}

// Batterie partagée avec l'interface (testdata/commentaires/, lue aussi par
// web/src/commentaires.test.ts) : le portage Go de la définition commune
// trouve exactement les mêmes commentaires que la vue lecture et l'éditeur,
// et le texte transmis à une page de partage masque au moins autant.
func TestCommentairesCasPartages(t *testing.T) {
	type cas struct {
		Nom          string   `json:"nom"`
		Texte        string   `json:"texte"`
		Commentaires []string `json:"commentaires"`
		Masque       []string `json:"masque"`
	}
	lire := func(nom string) []cas {
		t.Helper()
		b, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "commentaires", nom))
		if err != nil {
			t.Fatal(err)
		}
		var f struct {
			Cas []cas `json:"cas"`
		}
		if err := json.Unmarshal(b, &f); err != nil {
			t.Fatal(err)
		}
		if len(f.Cas) == 0 {
			t.Fatalf("%s : aucun cas", nom)
		}
		return f.Cas
	}
	textes := func(s string, zones [][2]int) []string {
		res := []string{}
		for _, z := range zones {
			res = append(res, s[z[0]:z[1]])
		}
		return res
	}
	couvre := func(union [][2]int, z [2]int) bool {
		for _, u := range union {
			if u[0] <= z[0] && z[1] <= u[1] {
				return true
			}
		}
		return false
	}
	for _, c := range append(lire("cas.json"), lire("aleatoires.json")...) {
		nom := c.Nom
		if nom == "" {
			nom = strconv.Quote(c.Texte)
		}
		s := []byte(c.Texte)
		attendu := c.Commentaires
		if attendu == nil {
			attendu = []string{}
		}
		if got := textes(c.Texte, zonesCommentairesLecture(s)); !slices.Equal(got, attendu) {
			t.Errorf("%s : commentaires %q, attendu %q (même définition que l'interface)", nom, got, attendu)
			continue
		}
		union := ZonesCommentaires(s)
		for _, z := range zonesCommentairesLecture(s) {
			if !couvre(union, z) {
				t.Errorf("%s : commentaire %q non masqué dans un partage", nom, c.Texte[z[0]:z[1]])
			}
		}
		partage := string(MasquerCommentaires(s))
		analyse := string(SansCommentaires(s))
		for _, m := range c.Masque {
			if strings.Contains(partage, m) || strings.Contains(analyse, m) {
				t.Errorf("%s : %q transmis", nom, m)
			}
		}
		// Le masquage garde toutes les fins de ligne (structure et numéros de ligne).
		if strings.Count(partage, "\n") != strings.Count(c.Texte, "\n") {
			t.Errorf("%s : fins de ligne modifiées : %q", nom, partage)
		}
	}
}

// Le texte partagé garde la structure : un commentaire dans un encadré ne le
// coupe pas (les « > » sont conservés), le texte d'origine n'est pas modifié.
func TestMasquerCommentaires(t *testing.T) {
	m := MarqueCommentaire
	cas := map[string]string{
		"a %%x\r\n> y\n> > z%% b":         "a " + m + "\r\n" + m + "\n" + m + " b",
		"> a %%x\n> y\n>> z%% b":          "> a " + m + "\n>" + m + "\n>" + m + " b",
		"> [!note]\n> %%\n> s\n> %%\n> v": "> [!note]\n> " + m + "\n>" + m + "\n>" + m + "\n> v",
		"rien":                            "rien",
	}
	for entree, attendu := range cas {
		src := []byte(entree)
		if got := string(MasquerCommentaires(src)); got != attendu {
			t.Errorf("%q : %q, attendu %q", entree, got, attendu)
		}
		if string(src) != entree {
			t.Errorf("%q : texte d'origine modifié", entree)
		}
	}
}
