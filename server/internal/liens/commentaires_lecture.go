package liens

import (
	"bytes"
	"regexp"
	"slices"
)

// Portage exact de la définition commune des commentaires « %% … %% » de
// l'interface (web/src/commentaires.ts) : même repérage du code (comme le
// lit la vue lecture), mêmes commentaires, même masquage. Les deux sont
// vérifiés sur les mêmes cas (testdata/commentaires/). Toute modification
// de l'un doit être reportée dans l'autre.
//
// Seuls des caractères ASCII guident l'analyse : travailler sur des octets
// (ici) ou sur des unités UTF-16 (navigateur) donne les mêmes zones.

// MarqueCommentaire remplace, ligne par ligne, le texte d'un commentaire
// dans le texte transmis à une page de partage (caractère non attribué,
// retiré du rendu par l'interface).
const MarqueCommentaire = "﷐"

var reFrontmatterLecture = regexp.MustCompile(`^\x{FEFF}?---[ \t]*\r?\n(?:(?s:.*?)\r?\n)?(?:---|\.\.\.)[ \t]*(?:\r?\n|$)`)

// finFrontmatterLecture : fin (exclue) du frontmatter tel que le voit la vue
// lecture, ou 0.
func finFrontmatterLecture(s []byte) int {
	if !bytes.HasPrefix(s, []byte("---")) && !bytes.HasPrefix(s, []byte("\xef\xbb\xbf---")) {
		return 0
	}
	if m := reFrontmatterLecture.FindIndex(s); m != nil {
		return m[1]
	}
	return 0
}

func estPonctuation(c byte) bool {
	return (c >= 0x21 && c <= 0x2f) || (c >= 0x3a && c <= 0x40) || (c >= 0x5b && c <= 0x60) || (c >= 0x7b && c <= 0x7e)
}

// octet renvoie s[i], ou 0 hors du texte.
func octet(s []byte, i int) byte {
	if i < 0 || i >= len(s) {
		return 0
	}
	return s[i]
}

type ligneLue struct {
	debut, finContenu, suivante int
	q                           int // marques de citation « > »
	contenu                     int // premier caractère non blanc après les « > »
	retrait                     int // colonnes entre les « > » et le contenu
	vide                        bool
}

func lireLigneLecture(s []byte, pos int) ligneLue {
	fin := len(s)
	suivante := len(s)
	if k := bytes.IndexByte(s[pos:], '\n'); k >= 0 {
		fin, suivante = pos+k, pos+k+1
	}
	finContenu := fin
	if finContenu > pos && s[finContenu-1] == '\r' {
		finContenu--
	}
	k, q, colK, reste := pos, 0, 0, 0
	for {
		j, sp := k, 0
		for j < finContenu && s[j] == ' ' && sp < 3 {
			j++
			sp++
		}
		if j < finContenu && s[j] == '>' {
			q++
			colK += sp + 1
			k = j + 1
			reste = 0
			if k < finContenu && s[k] == ' ' {
				k++
				colK++
			} else if k < finContenu && s[k] == '\t' {
				largeur := 4 - colK%4
				k++
				colK += largeur
				reste = largeur - 1
			}
		} else {
			break
		}
	}
	j, col := k, colK
	for j < finContenu && estEspace(s[j]) {
		if s[j] == '\t' {
			col += 4 - col%4
		} else {
			col++
		}
		j++
	}
	return ligneLue{debut: pos, finContenu: finContenu, suivante: suivante, q: q, contenu: j, retrait: col - colK + reste, vide: j >= finContenu}
}

func ouvertureBarriere(s []byte, p, fin int) (byte, int, bool) {
	c := octet(s, p)
	if p >= fin || (c != '`' && c != '~') {
		return 0, 0, false
	}
	lg := 0
	for p+lg < fin && s[p+lg] == c {
		lg++
	}
	if lg < 3 {
		return 0, 0, false
	}
	if c == '`' && bytes.IndexByte(s[p+lg:fin], '`') >= 0 {
		return 0, 0, false
	}
	return c, lg, true
}

func estFermetureBarriere(s []byte, p, fin int, car byte, lgMin int) bool {
	lg := 0
	for p+lg < fin && s[p+lg] == car {
		lg++
	}
	if lg < lgMin {
		return false
	}
	for i := p + lg; i < fin; i++ {
		if !estEspace(s[i]) {
			return false
		}
	}
	return true
}

func titreAtx(s []byte, p, fin int) int {
	n := 0
	for p+n < fin && s[p+n] == '#' && n < 7 {
		n++
	}
	if n < 1 || n > 6 {
		return -1
	}
	if p+n < fin && !estEspace(s[p+n]) {
		return -1
	}
	return p + n
}

func estLigneSeparateur(s []byte, p, fin int) bool {
	if p >= fin {
		return false
	}
	c := s[p]
	if c != '*' && c != '-' && c != '_' {
		return false
	}
	n := 0
	for i := p; i < fin; i++ {
		if s[i] == c {
			n++
		} else if !estEspace(s[i]) {
			return false
		}
	}
	return n >= 3
}

func estSoulignement(s []byte, p, fin int) bool {
	if p >= fin || (s[p] != '=' && s[p] != '-') {
		return false
	}
	c, i := s[p], p
	for i < fin && s[i] == c {
		i++
	}
	for i < fin && estEspace(s[i]) {
		i++
	}
	return i >= fin
}

// marqueListe : fin de la marque, ordonnée, numéro ; ok faux si aucune.
func marqueListe(s []byte, p, fin int) (m int, ordonnee bool, numero int, ok bool) {
	if p >= fin {
		return 0, false, 0, false
	}
	c := s[p]
	if c == '-' || c == '*' || c == '+' {
		m = p + 1
	} else {
		i := p
		for i < fin && i-p < 9 && s[i] >= '0' && s[i] <= '9' {
			numero = numero*10 + int(s[i]-'0')
			i++
		}
		if i == p || i >= fin {
			return 0, false, 0, false
		}
		if s[i] != '.' && s[i] != ')' {
			return 0, false, 0, false
		}
		ordonnee = true
		m = i + 1
	}
	if m < fin && !estEspace(s[m]) {
		return 0, false, 0, false
	}
	return m, ordonnee, numero, true
}

func definitionNoteLecture(s []byte, p, fin int) int {
	if octet(s, p) != '[' || octet(s, p+1) != '^' {
		return -1
	}
	i := p + 2
	for i < fin {
		c := s[i]
		if c == ']' {
			break
		}
		if c == ' ' || c == '\t' {
			return -1
		}
		i++
	}
	if i == p+2 || i >= fin || octet(s, i+1) != ':' {
		return -1
	}
	return i + 2
}

func cellulesTableau(s []byte, debut, fin int) [][2]int {
	var res [][2]int
	a, echappe := debut, false
	for i := debut; i < fin; i++ {
		c := s[i]
		if c == '|' && !echappe {
			res = append(res, [2]int{a, i})
			a = i + 1
		}
		echappe = c == '\\'
	}
	res = append(res, [2]int{a, fin})
	vide := func(z [2]int) bool {
		for i := z[0]; i < z[1]; i++ {
			if !estEspace(s[i]) {
				return false
			}
		}
		return true
	}
	if len(res) > 0 && vide(res[0]) {
		res = res[1:]
	}
	if len(res) > 0 && vide(res[len(res)-1]) {
		res = res[:len(res)-1]
	}
	return res
}

func delimitationTableau(s []byte, l ligneLue) int {
	if l.vide {
		return -1
	}
	p := l.contenu
	c0 := s[p]
	if c0 != '|' && c0 != '-' && c0 != ':' {
		return -1
	}
	if p+1 >= l.finContenu {
		return -1
	}
	c1 := s[p+1]
	if c1 != '|' && c1 != '-' && c1 != ':' && !estEspace(c1) {
		return -1
	}
	if c0 == '-' && estEspace(c1) {
		return -1
	}
	cs := cellulesTableau(s, p, l.finContenu)
	if len(cs) == 0 {
		return -1
	}
	for _, z := range cs {
		i, j := z[0], z[1]
		for i < j && estEspace(s[i]) {
			i++
		}
		for j > i && estEspace(s[j-1]) {
			j--
		}
		if i < j && s[i] == ':' {
			i++
		}
		if j > i && s[j-1] == ':' {
			j--
		}
		if i >= j {
			return -1
		}
		for k := i; k < j; k++ {
			if s[k] != '-' {
				return -1
			}
		}
	}
	return len(cs)
}

func finLienWikiLecture(s []byte, p, fin int) int {
	limite := min(fin-1, p+2+1024)
	nonBlanc := false
	for i := p + 2; i < limite; i++ {
		c := s[i]
		if c == '[' && octet(s, i+1) == '[' {
			return -1
		}
		if c == ']' && octet(s, i+1) == ']' {
			if nonBlanc {
				return i + 2
			}
			return -1
		}
		if c > 0x20 {
			nonBlanc = true
		}
	}
	return -1
}

// codeEnLigneLecture : code en ligne d'un bloc de texte fait des segments
// donnés (une ligne chacun), comme le moteur Markdown de la vue lecture.
func codeEnLigneLecture(s []byte, segments [][2]int, zones [][2]int) [][2]int {
	type suite struct{ p, lg, seg int }
	var suites []suite
	for si, z := range segments {
		for i := z[0]; i < z[1]; {
			if s[i] != '`' {
				i++
				continue
			}
			lg := 0
			for i+lg < z[1] && s[i+lg] == '`' {
				lg++
			}
			suites = append(suites, suite{i, lg, si})
			i += lg
		}
	}
	if len(suites) == 0 {
		return zones
	}
	parLongueur := map[int][]int{}
	for k, x := range suites {
		parLongueur[x.lg] = append(parLongueur[x.lg], k)
	}
	suivanteDeLongueur := func(lg, k int) int {
		l := parLongueur[lg]
		i, _ := slices.BinarySearch(l, k+1)
		if i < len(l) {
			return l[i]
		}
		return -1
	}
	k, si, i := 0, 0, segments[0][0]
	for si < len(segments) {
		b := segments[si][1]
		if i >= b {
			si++
			if si < len(segments) {
				i = segments[si][0]
			}
			continue
		}
		c := s[i]
		switch {
		case c == '\\':
			if i+1 < b && estPonctuation(s[i+1]) {
				i += 2
			} else {
				i++
			}
		case c == '[' && octet(s, i+1) == '[':
			if f := finLienWikiLecture(s, i, b); f >= 0 {
				i = f
			} else {
				i++
			}
		case c != '`':
			i++
		default:
			for k < len(suites) && suites[k].p+suites[k].lg <= i {
				k++
			}
			x := suites[k]
			lg := x.p + x.lg - i
			f := suivanteDeLongueur(lg, k)
			if f < 0 {
				i += lg
				continue
			}
			y := suites[f]
			zones = append(zones, [2]int{i, y.p + y.lg})
			si, i, k = y.seg, y.p+y.lg, f+1
		}
	}
	return zones
}

// zonesCodeLecture : zones [début, fin) de code (blocs délimités, blocs
// indentés, code en ligne), triées et disjointes, à partir de depuis.
// Portage de zonesCode (web/src/commentaires.ts).
func zonesCodeLecture(s []byte, depuis int) [][2]int {
	var zones, unite [][2]int
	finirUnite := func() {
		if len(unite) > 0 {
			zones = codeEnLigneLecture(s, unite, zones)
		}
		unite = nil
	}
	seul := func(a, b int) {
		if a < b {
			zones = codeEnLigneLecture(s, [][2]int{{a, b}}, zones)
		}
	}
	type barriereOuverte struct {
		car             byte
		lg, q, base, db int
	}
	type tableauOuvert struct{ q, base, colonnes int }
	paragraphe, qCourant := false, 0
	var barriere *barriereOuverte
	var tableau *tableauOuvert
	var pile []int
	itemVide := false

	for pos := depuis; pos < len(s); {
		l := lireLigneLecture(s, pos)
		pos = l.suivante

		if barriere != nil {
			if l.q < barriere.q || (!l.vide && l.retrait < barriere.base) {
				zones = append(zones, [2]int{barriere.db, l.debut})
				barriere = nil
				pile = slices.DeleteFunc(pile, func(c int) bool { return c > l.retrait })
			} else {
				if !l.vide && l.retrait-barriere.base <= 3 && estFermetureBarriere(s, l.contenu, l.finContenu, barriere.car, barriere.lg) {
					zones = append(zones, [2]int{barriere.db, l.suivante})
					barriere = nil
				}
				continue
			}
		}

		if l.vide {
			finirUnite()
			paragraphe = false
			tableau = nil
			if itemVide && len(pile) > 0 {
				pile = pile[:len(pile)-1]
			}
			itemVide = false
			if l.q < qCourant {
				qCourant = l.q
				pile = nil
			}
			continue
		}

		itemVide = false
		paresseuse := false
		if l.q > qCourant {
			finirUnite()
			paragraphe = false
			tableau = nil
			pile = nil
			qCourant = l.q
		} else if l.q < qCourant {
			if paragraphe {
				paresseuse = true
			} else {
				tableau = nil
				pile = nil
				qCourant = l.q
			}
		}

		nPile := len(pile)
		for nPile > 0 && l.retrait < pile[nPile-1] {
			nPile--
		}
		if nPile < len(pile) && paragraphe {
			paresseuse = true
		}
		base := 0
		if nPile > 0 {
			base = pile[nPile-1]
		}
		p, colP := l.contenu, l.retrait
		rel := colP - base

		debutDeLigne := true
		nouveauBloc := func() {
			finirUnite()
			paragraphe = false
			if debutDeLigne {
				pile = pile[:nPile]
				qCourant = l.q
				tableau = nil
			}
		}
	analyse:
		for {
			fin := l.finContenu
			if rel >= 4 {
				if paragraphe && debutDeLigne {
					unite = append(unite, [2]int{p, fin})
				} else {
					nouveauBloc()
					zones = append(zones, [2]int{p, fin})
				}
				break
			}
			if tableau != nil && debutDeLigne && l.q == tableau.q && !paresseuse {
				_, _, barr := ouvertureBarriere(s, p, fin)
				_, _, _, liste := marqueListe(s, p, fin)
				if !barr && titreAtx(s, p, fin) < 0 && !estLigneSeparateur(s, p, fin) && !liste {
					cs := cellulesTableau(s, p, fin)
					if len(cs) > tableau.colonnes {
						cs = cs[:tableau.colonnes]
					}
					for _, z := range cs {
						seul(z[0], z[1])
					}
					break
				}
			}
			if !paresseuse && bytes.IndexByte(s[p:fin], '|') >= 0 && pos < len(s) {
				suiv := lireLigneLecture(s, pos)
				if suiv.q == l.q && suiv.retrait >= base && suiv.retrait-base < 4 {
					cols := delimitationTableau(s, suiv)
					entete := cellulesTableau(s, p, fin)
					if cols > 0 && len(entete) == cols {
						nouveauBloc()
						for _, z := range entete {
							seul(z[0], z[1])
						}
						tableau = &tableauOuvert{l.q, base, cols}
						pos = suiv.suivante
						break
					}
				}
			}
			if car, lg, ok := ouvertureBarriere(s, p, fin); ok {
				nouveauBloc()
				db := p
				if debutDeLigne {
					db = l.debut
				}
				barriere = &barriereOuverte{car: car, lg: lg, q: l.q, base: base, db: db}
				break
			}
			if atx := titreAtx(s, p, fin); atx >= 0 {
				nouveauBloc()
				seul(atx, fin)
				break
			}
			if debutDeLigne && paragraphe && !paresseuse && estSoulignement(s, p, fin) {
				nouveauBloc()
				break
			}
			if estLigneSeparateur(s, p, fin) {
				nouveauBloc()
				break
			}
			if m, ordonnee, numero, ok := marqueListe(s, p, fin); ok {
				c := m
				colApres := colP + (m - p)
				col := colApres
				for c < fin && estEspace(s[c]) {
					if s[c] == '\t' {
						col += 4 - col%4
					} else {
						col++
					}
					c++
				}
				esp := col - colApres
				videApres := c >= fin
				if !paragraphe || !debutDeLigne || paresseuse || (!videApres && (!ordonnee || numero == 1)) {
					nouveauBloc()
					largeur := esp
					if videApres || esp > 4 {
						largeur = 1
					}
					base = colApres + largeur
					pile = append(pile, base)
					nPile = len(pile)
					paresseuse = false
					debutDeLigne = false
					if videApres {
						itemVide = true
						break analyse
					}
					p, colP = c, base
					rel = 0
					if esp > 4 {
						rel = 4
					}
					continue
				}
			}
			if note := definitionNoteLecture(s, p, fin); note >= 0 {
				nouveauBloc()
				seul(note, fin)
				break
			}
			if !paragraphe || !debutDeLigne {
				nouveauBloc()
			} else {
				tableau = nil
			}
			unite = append(unite, [2]int{p, fin})
			paragraphe = true
			break
		}
	}
	finirUnite()
	if barriere != nil {
		zones = append(zones, [2]int{barriere.db, len(s)})
	}
	slices.SortFunc(zones, func(a, b [2]int) int { return a[0] - b[0] })
	return zones
}

// zonesCommentairesLecture : commentaires selon la définition commune (vue
// lecture et éditeur), à partir de la fin du frontmatter.
func zonesCommentairesLecture(s []byte) [][2]int {
	debut := finFrontmatterLecture(s)
	if bytes.Index(s[debut:], []byte("%%")) < 0 {
		return nil
	}
	return commentairesSelon(s, debut, zonesCodeLecture(s, debut))
}

// masquer remplace chaque zone par MarqueCommentaire sur chacune de ses
// lignes, en conservant les fins de ligne et, sur les lignes suivant la
// première, les « > » de citation jusqu'à la profondeur où la zone commence.
// Portage de masquerCommentaires (web/src/commentaires.ts).
func masquer(s []byte, zones [][2]int) []byte {
	if len(zones) == 0 {
		return s
	}
	out := make([]byte, 0, len(s))
	pos := 0
	for _, z := range zones {
		a, b := z[0], z[1]
		out = append(out, s[pos:a]...)
		debutLigne := bytes.LastIndexByte(s[:a], '\n') + 1
		profondeur := 0
		for i := debutLigne; i < a; i++ {
			if s[i] == '>' {
				profondeur++
			} else if !estEspace(s[i]) {
				break
			}
		}
		out = append(out, MarqueCommentaire...)
		for i := a; ; {
			k := bytes.IndexByte(s[i:b], '\n')
			if k < 0 {
				break
			}
			nl := i + k
			if nl > a && s[nl-1] == '\r' {
				out = append(out, '\r')
			}
			out = append(out, '\n')
			j, garde, n := nl+1, nl+1, 0
			for j < b && n < profondeur {
				if s[j] == '>' {
					n++
					garde = j + 1
				} else if !estEspace(s[j]) {
					break
				}
				j++
			}
			out = append(out, s[nl+1:garde]...)
			out = append(out, MarqueCommentaire...)
			i = nl + 1
		}
		pos = b
	}
	return append(out, s[pos:]...)
}
