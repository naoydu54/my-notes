package liens

import (
	"bytes"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Ce fichier analyse les autres « marques » d'une note que les liens :
// frontmatter, étiquettes (#tags) et cases à cocher (tâches). Comme pour les
// liens, l'analyse travaille sur des octets, en lecture seule.

// --- Frontmatter ------------------------------------------------------------------

// Frontmatter renvoie la zone du frontmatter YAML : [debut, fin) couvre son
// contenu (entre les lignes « --- »), finTotale l'ensemble, lignes de
// délimitation comprises. ok = false s'il n'y en a pas : la première ligne
// (après un éventuel BOM) doit être « --- » et une ligne « --- » ou « ... »
// doit le fermer.
func Frontmatter(s []byte) (debut, fin, finTotale int, ok bool) {
	pos := 0
	if bytes.HasPrefix(s, []byte("\xef\xbb\xbf")) {
		pos = 3
	}
	ligne, suivante := lireLigne(s, pos)
	if string(ligne) != "---" || suivante >= len(s) && !bytes.HasSuffix(s, []byte("\n")) {
		return 0, 0, 0, false
	}
	debut = suivante
	for p := debut; p < len(s); {
		ligne, suivante := lireLigne(s, p)
		if l := strings.TrimRight(string(ligne), " \t"); l == "---" || l == "..." {
			return debut, p, suivante, true
		}
		p = suivante
	}
	return 0, 0, 0, false
}

// lireLigne renvoie la ligne commençant en pos, sans fin de ligne (« \n » ou
// « \r\n »), et la position de la ligne suivante.
func lireLigne(s []byte, pos int) ([]byte, int) {
	fin, suivante := len(s), len(s)
	if k := bytes.IndexByte(s[pos:], '\n'); k >= 0 {
		fin, suivante = pos+k, pos+k+1
	}
	return bytes.TrimSuffix(s[pos:fin], []byte("\r")), suivante
}

// --- Cases à cocher -------------------------------------------------------------

// motifCase : élément de liste avec case à cocher (« - [ ] », « 1. [x] »…).
var motifCase = regexp.MustCompile(`^\s*(?:[-*+]|\d+[.)])\s+\[( |x|X)\]`)

// PositionCase examine une ligne (sans fin de ligne). Si c'est un élément de
// liste avec case à cocher, renvoie la position (en octets) du caractère
// entre crochets et l'état de la case.
func PositionCase(ligne string) (pos int, cochee bool, ok bool) {
	m := motifCase.FindStringSubmatchIndex(ligne)
	if m == nil {
		return 0, false, false
	}
	return m[2], ligne[m[2]] != ' ', true
}

// Tache : case à cocher trouvée dans une note.
type Tache struct {
	Ligne  int    // à partir de 1
	Texte  string // ligne complète, sans fin de ligne
	Cochee bool
}

// LongueurMaxTache : les lignes plus longues ne sont pas renvoyées comme
// tâches (le texte sert de « attendu » : il n'est jamais tronqué).
const LongueurMaxTache = 2000

// Nature d'une ligne exclue de l'analyse.
const (
	horsCode = iota
	dansFrontmatter
	dansBlocDelimite
	dansBlocIndente
)

// motifElementListe : début d'élément de liste (« - », « * », « + », « 1. », « 1) »).
var motifElementListe = regexp.MustCompile(`^[ \t]*(?:[-*+]|\d{1,9}[.)])(?:[ \t]|$)`)

// indentation : nombre de colonnes d'indentation (tabulation = jusqu'au
// prochain multiple de 4) ; vide si la ligne n'a que des blancs.
func indentation(l []byte) (int, bool) {
	cols := 0
	for _, c := range l {
		switch c {
		case ' ':
			cols++
		case '\t':
			cols += 4 - cols%4
		default:
			return cols, false
		}
	}
	return cols, true
}

// parcourirLignes appelle fn pour chaque ligne (numéro à partir de 1,
// position de début et de la ligne suivante, texte sans fin de ligne ni
// BOM, nature : horsCode ou zone
// exclue). fn renvoie false pour arrêter. Linéaire en la taille du texte.
//
// Blocs indentés (simplifié de CommonMark) : une ligne indentée d'au moins
// 4 colonnes commence un bloc de code si elle suit une ligne vide et n'est
// pas dans une liste ; le bloc continue tant que les lignes non vides sont
// indentées de 4 colonnes au moins. Une liste se termine par une ligne vide
// suivie d'une ligne non indentée qui n'est pas un élément de liste.
func parcourirLignes(s []byte, fn func(num, debut, suivante int, ligne []byte, nature int) bool) {
	blocs := blocsDelimites(s)
	finFM := 0
	if _, _, fin, ok := Frontmatter(s); ok {
		finFM = fin
	}
	z := 0
	precedenteVide, dansListe, codeIndente := true, false, false
	for pos, num := 0, 1; pos < len(s); num++ {
		ligne, suivante := lireLigne(s, pos)
		if num == 1 {
			ligne = bytes.TrimPrefix(ligne, []byte("\xef\xbb\xbf"))
		}
		for z < len(blocs) && blocs[z][1] <= pos {
			z++
		}
		nature := horsCode
		switch {
		case pos < finFM:
			nature = dansFrontmatter
		case z < len(blocs) && blocs[z][0] <= pos:
			nature = dansBlocDelimite
		}
		if nature != horsCode {
			precedenteVide, codeIndente = true, false
		} else if cols, vide := indentation(ligne); vide {
			precedenteVide = true
			if codeIndente {
				nature = dansBlocIndente
			}
		} else {
			switch {
			case cols >= 4 && (codeIndente || precedenteVide && !dansListe):
				codeIndente = true
				nature = dansBlocIndente
			default:
				codeIndente = false
				if motifElementListe.Match(ligne) {
					dansListe = true
				} else if precedenteVide && cols < 2 {
					dansListe = false
				}
			}
			precedenteVide = false
		}
		if !fn(num, pos, suivante, ligne, nature) {
			return
		}
		pos = suivante
	}
}

// LigneDansCode indique si la ligne numéro n (à partir de 1) est dans le
// frontmatter ou dans un bloc de code (délimité ou indenté).
func LigneDansCode(s []byte, n int) bool {
	dans := false
	parcourirLignes(s, func(num, _, _ int, _ []byte, nature int) bool {
		if num == n {
			dans = nature != horsCode
			return false
		}
		return true
	})
	return dans
}

// Taches renvoie les cases à cocher de la note, hors frontmatter et hors
// blocs de code (délimités ou indentés), dans l'ordre (max au plus ; max ≤ 0 :
// sans limite). Les lignes de plus de LongueurMaxTache octets sont ignorées.
// tronque indique que la limite a été atteinte.
func Taches(s []byte, max int) (taches []Tache, tronque bool) {
	parcourirLignes(s, func(num, _, _ int, ligne []byte, nature int) bool {
		if nature != horsCode || len(ligne) > LongueurMaxTache || bytes.IndexByte(ligne, '[') < 0 {
			return true
		}
		if _, cochee, ok := PositionCase(string(ligne)); ok {
			if max > 0 && len(taches) >= max {
				tronque = true
				return false
			}
			taches = append(taches, Tache{Ligne: num, Texte: string(ligne), Cochee: cochee})
		}
		return true
	})
	return taches, tronque
}

// --- Étiquettes -------------------------------------------------------------------

// caractereEtiquette : lettres (accents compris, y compris en forme
// décomposée), chiffres, « _ », « - » et « / » (hiérarchie).
func caractereEtiquette(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || r == '_' || r == '-' || r == '/'
}

// LongueurMaxEtiquette : longueur maximale d'une étiquette, en octets.
const LongueurMaxEtiquette = 256

// etiquetteValide : nom non vide (256 octets au plus), uniquement des caractères permis, au moins
// un caractère non numérique, sans « / » au début ni à la fin.
func etiquetteValide(nom string) bool {
	if nom == "" || len(nom) > LongueurMaxEtiquette || strings.HasPrefix(nom, "/") || strings.HasSuffix(nom, "/") || !utf8.ValidString(nom) {
		return false
	}
	nonNumerique := false
	for _, r := range nom {
		if !caractereEtiquette(r) {
			return false
		}
		if !unicode.IsDigit(r) {
			nonNumerique = true
		}
	}
	return nonNumerique
}

// Etiquettes renvoie les étiquettes de la note (sans « # »), dans l'ordre
// d'apparition, sans doublon exact :
//   - frontmatter : clés « tags » ou « tag », en liste YAML (« - a » ou
//     « [a, b] ») ou en chaîne séparée par des virgules ou des espaces, avec
//     ou sans « # » ;
//   - texte : « #nom » en début de ligne ou après un espace, hors blocs de
//     code, code en ligne et liens. « # Titre » n'est pas une étiquette (il
//     faut un caractère permis juste après « # ») ; une étiquette écrite dans
//     le texte d'un titre compte, comme dans Obsidian.
//
// Les noms purement numériques (« #123 ») sont exclus.
func Etiquettes(s []byte) []string {
	var out []string
	vues := map[string]bool{}
	ajouter := func(nom string) {
		if etiquetteValide(nom) && !vues[nom] {
			vues[nom] = true
			out = append(out, nom)
		}
	}

	corps := 0
	if bytes.HasPrefix(s, []byte("\xef\xbb\xbf")) {
		corps = 3
	}
	if debut, fin, finTotale, ok := Frontmatter(s); ok {
		for _, e := range etiquettesFrontmatter(s[debut:fin]) {
			ajouter(e)
		}
		corps = finTotale
	}

	// Zones exclues : code (blocs délimités ou indentés, code en ligne) et
	// liens internes, triées.
	exclues := zonesCode(s)
	for _, l := range Analyser(s) {
		exclues = append(exclues, [2]int{l.Debut, l.Fin})
	}
	parcourirLignes(s, func(_, debut, suivante int, _ []byte, nature int) bool {
		if nature == dansBlocIndente {
			exclues = append(exclues, [2]int{debut, suivante})
		}
		return true
	})
	slices.SortFunc(exclues, func(a, b [2]int) int { return a[0] - b[0] })

	z := 0
	for i := corps; i < len(s); {
		for z < len(exclues) && exclues[z][1] <= i {
			z++
		}
		if z < len(exclues) && exclues[z][0] <= i {
			i = exclues[z][1]
			continue
		}
		if s[i] != '#' {
			i++
			continue
		}
		if i > corps && !estSeparateur(s[i-1]) {
			i++
			continue
		}
		j := i + 1
		for j < len(s) {
			r, n := utf8.DecodeRune(s[j:])
			if r == utf8.RuneError && n <= 1 || !caractereEtiquette(r) {
				break
			}
			j += n
		}
		if z < len(exclues) && exclues[z][0] < j {
			j = exclues[z][0] // une étiquette s'arrête au début d'une zone exclue
		}
		ajouter(string(s[i+1 : j]))
		i = max(j, i+1)
	}
	return out
}

func estSeparateur(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }

// etiquettesFrontmatter lit les clés « tags » / « tag » du frontmatter.
func etiquettesFrontmatter(fm []byte) []string {
	var out []string
	lignes := strings.Split(string(fm), "\n")
	for i := 0; i < len(lignes); i++ {
		l := strings.TrimSuffix(lignes[i], "\r")
		k := strings.IndexByte(l, ':')
		if k < 0 {
			continue
		}
		cle := strings.ToLower(strings.TrimSpace(l[:k]))
		if (cle != "tags" && cle != "tag") || l[0] == ' ' || l[0] == '\t' {
			continue
		}
		valeur := strings.TrimSpace(l[k+1:])
		if valeur != "" {
			valeur = strings.TrimSuffix(strings.TrimPrefix(valeur, "["), "]")
			out = append(out, morceauxEtiquettes(valeur)...)
			continue
		}
		// Liste YAML en bloc : lignes « - a » (indentées ou non).
		for i+1 < len(lignes) {
			suiv := strings.TrimSuffix(lignes[i+1], "\r")
			t := strings.TrimSpace(suiv)
			if t == "" {
				i++
				continue
			}
			if !strings.HasPrefix(t, "-") || (suiv[0] != ' ' && suiv[0] != '\t' && suiv[0] != '-') {
				break
			}
			out = append(out, morceauxEtiquettes(strings.TrimPrefix(t, "-"))...)
			i++
		}
	}
	return out
}

// morceauxEtiquettes découpe une valeur aux virgules et aux espaces, retire
// guillemets et « # ».
func morceauxEtiquettes(v string) []string {
	var out []string
	for _, m := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || unicode.IsSpace(r) }) {
		m = strings.Trim(m, `"'`)
		m = strings.TrimPrefix(m, "#")
		if m != "" {
			out = append(out, m)
		}
	}
	return out
}
