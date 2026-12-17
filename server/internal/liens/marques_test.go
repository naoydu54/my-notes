package liens

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestEtiquettes(t *testing.T) {
	cas := []struct {
		nom, texte string
		attendu    []string
	}{
		{"simple", "Du texte #projet et #idée.", []string{"projet", "idée"}},
		{"début de ligne", "#a\n#b/c", []string{"a", "b/c"}},
		{"titres", "# Titre\n## Sous-titre #dans-titre\n###\n", []string{"dans-titre"}},
		{"numérique pur exclu", "#123 #2024 #a1 #1a", []string{"a1", "1a"}},
		{"code en ligne ignoré", "`#pas` ok #oui", []string{"oui"}},
		{"bloc de code ignoré", "```\n#pas\n```\n~~~\n#non\n~~~\n#oui", []string{"oui"}},
		{"URL ignorée", "https://ex.fr/page#ancre et http://a.b/#x", nil},
		{"liens ignorés", "[[note#titre]] [t](autre.md#sec) [[a|#alias]]", nil},
		{"collé à un mot", "a#b c#d", nil},
		{"échappé", `\#pas`, nil},
		{"caractères permis", "#a_b-c/d.suite", []string{"a_b-c/d"}},
		{"barre finale retirée", "#a/ #/b", nil},
		{"doublons exacts", "#a #a #A", []string{"a", "A"}},
		{"frontmatter liste en bloc", "---\ntags:\n  - un\n  - \"#deux\"\n- trois\ntitre: x\n---\n#corps", []string{"un", "deux", "trois", "corps"}},
		{"frontmatter liste en ligne", "---\ntags: [a, \"#b\", 12]\n---\n", []string{"a", "b"}},
		{"frontmatter chaîne", "---\r\ntag: a, b c #d\r\n---\r\n", []string{"a", "b", "c", "d"}},
		{"frontmatter autre clé", "---\nmotcles: a\n  tags: b\n---\n", nil},
		{"frontmatter non fermé", "---\ntags: a\n#b", []string{"b"}},
		{"BOM", "\xef\xbb\xbf#tag", []string{"tag"}},
		{"bloc indenté ignoré", "texte\n\n    #pas\n\tnon #plus\n\n#oui", []string{"oui"}},
		{"liste indentée gardée", "- a\n\n    #dans-liste", []string{"dans-liste"}},
		{"trop longue", "#" + strings.Repeat("a", 257) + " #" + strings.Repeat("b", 256), []string{strings.Repeat("b", 256)}},
	}
	for _, c := range cas {
		t.Run(c.nom, func(t *testing.T) {
			got := Etiquettes([]byte(c.texte))
			if !slices.Equal(got, c.attendu) {
				t.Errorf("Etiquettes(%q) = %q, attendu %q", c.texte, got, c.attendu)
			}
		})
	}
}

func TestPositionCase(t *testing.T) {
	cas := []struct {
		ligne  string
		pos    int
		cochee bool
		ok     bool
	}{
		{"- [ ] a", 3, false, true},
		{"  * [x] a", 5, true, true},
		{"+ [X]", 3, true, true},
		{"1. [ ] a", 4, false, true},
		{"12) [x] a", 5, true, true},
		{"\t- [ ] a", 4, false, true},
		{"-[ ] a", 0, false, false},
		{"- [y] a", 0, false, false},
		{"texte - [ ] a", 0, false, false},
		{"- [] a", 0, false, false},
	}
	for _, c := range cas {
		pos, cochee, ok := PositionCase(c.ligne)
		if ok != c.ok || ok && (pos != c.pos || cochee != c.cochee) {
			t.Errorf("PositionCase(%q) = %d %v %v", c.ligne, pos, cochee, ok)
		}
	}
}

func TestTaches(t *testing.T) {
	texte := "---\r\nliste:\r\n- [ ] pas une tâche\r\n---\r\n- [ ] a\r\n```\r\n- [ ] code\r\n```\r\n  - [x] b\r\ntexte\r\n1. [X] c"
	got, tronque := Taches([]byte(texte), 0)
	attendu := []Tache{{5, "- [ ] a", false}, {9, "  - [x] b", true}, {11, "1. [X] c", true}}
	if tronque || !slices.Equal(got, attendu) {
		t.Fatalf("Taches = %+v (tronqué %v)", got, tronque)
	}
	got, tronque = Taches([]byte(strings.Repeat("- [ ] t\n", 10)), 4)
	if !tronque || len(got) != 4 {
		t.Errorf("limite : %d tâches, tronqué %v", len(got), tronque)
	}
	if got, _ := Taches([]byte("~~~\n- [ ] non fermé"), 0); len(got) != 0 {
		t.Errorf("bloc non fermé : %+v", got)
	}
}

func TestTachesBlocsIndentesEtLongueur(t *testing.T) {
	cas := []struct {
		nom, texte string
		lignes     []int
	}{
		{"bloc indenté après ligne vide", "texte\n\n    - [ ] code\n\t- [ ] code\n\n    - [ ] code\nfin\n- [ ] oui", []int{8}},
		{"liste imbriquée", "- [ ] a\n    - [ ] b\n\n    - [ ] c\n\t- [x] d", []int{1, 2, 4, 5}},
		{"fin de liste puis bloc", "- [ ] a\n\npara\n\n    - [ ] code", []int{1}},
		{"continuation de paragraphe", "texte\n    - [ ] suite", []int{2}},
		{"début de fichier", "    - [ ] code\n- [ ] oui", []int{2}},
		{"ligne trop longue ignorée", "- [ ] " + strings.Repeat("x", LongueurMaxTache) + "\n- [ ] oui", []int{2}},
		{"BOM retiré du texte", "\xef\xbb\xbf- [ ] a", []int{1}},
	}
	for _, c := range cas {
		got, _ := Taches([]byte(c.texte), 0)
		var lignes []int
		for _, x := range got {
			lignes = append(lignes, x.Ligne)
			if strings.HasPrefix(x.Texte, "\xef\xbb\xbf") {
				t.Errorf("%s : BOM dans le texte", c.nom)
			}
		}
		if !slices.Equal(lignes, c.lignes) {
			t.Errorf("%s : lignes %v, attendu %v", c.nom, lignes, c.lignes)
		}
	}
	if !LigneDansCode([]byte("a\n\n    - [ ] x"), 3) || LigneDansCode([]byte("- [ ] x"), 1) ||
		!LigneDansCode([]byte("```\n- [ ] x\n```"), 2) || !LigneDansCode([]byte("---\nt: - [ ] x\n---\n"), 2) {
		t.Error("LigneDansCode")
	}
}

// Analyse linéaire des étiquettes : motif qui multiplie les zones exclues.
func TestEtiquettesPerformance(t *testing.T) {
	motif := "`a` [[b]] #t "
	texte := []byte(strings.Repeat(motif, (1<<20)/len(motif)))
	debut := time.Now()
	got := Etiquettes(texte)
	if d := time.Since(debut); d > time.Second {
		t.Errorf("note de 1 Mio analysée en %v", d)
	}
	if !slices.Equal(got, []string{"t"}) {
		t.Errorf("étiquettes : %v", got)
	}
	debut = time.Now()
	Taches([]byte(strings.Repeat("    - [ ] x\n\n", (1<<20)/14)), 0)
	if d := time.Since(debut); d > time.Second {
		t.Errorf("tâches : %v", d)
	}
}
