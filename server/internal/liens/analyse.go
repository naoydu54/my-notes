// Package liens analyse, résout et réécrit les liens internes des notes à la
// manière d'Obsidian : [[cible]], [[cible|alias]], [[cible#Titre]],
// [[cible#^bloc]], ![[intégration]] et liens Markdown [texte](chemin.md).
//
// Le paquet ne dépend ni de HTTP ni du système de fichiers : il travaille sur
// des octets et sur une liste de chemins relatifs (séparateur « / »). Il est
// utilisé par le serveur (renommage, résolution) et par l'import Obsidian.
package liens

import (
	"bytes"
	"net/url"
	"slices"
	"strings"
)

// Genre distingue la syntaxe d'un lien.
type Genre int

const (
	// Wiki : [[cible]] ou ![[cible]].
	Wiki Genre = iota
	// Markdown : [texte](cible) ou ![texte](cible).
	Markdown
)

// Lien décrit un lien trouvé dans une note. Les positions sont des index
// d'octets dans le contenu analysé ; [Debut, Fin) couvre toute la syntaxe du
// lien, [CibleDebut, CibleFin) uniquement le texte brut de la cible (sans
// « #… » ni « |… »), c'est-à-dire la seule partie modifiée lors d'un renommage.
type Lien struct {
	Genre       Genre
	Integration bool // ![[…]] ou ![…](…)
	Debut, Fin  int
	Ligne       int // numéro de ligne (à partir de 1) du début du lien

	// Cible utilisée pour la résolution : texte de la cible sans espaces
	// autour ; pour un lien Markdown, décodée (%20 → espace).
	Cible                string
	CibleDebut, CibleFin int
	// Brut : texte de la cible tel qu'écrit ([CibleDebut, CibleFin)), sans
	// décodage (« Ma%20note.md »).
	Brut string

	// Titre : ce qui suit « # » (titre, ou « ^bloc »), sans le « # ».
	Titre string
	// Alias : ce qui suit « | » dans un lien wiki.
	Alias string
	// Chevrons : cible Markdown écrite entre < >.
	Chevrons bool
}

// fenetre borne la recherche de la fin d'un lien : aucune analyse ne relit
// plus de quelques Kio, ce qui garde Analyser linéaire même sur une ligne
// piégée de plusieurs Mio (« [a[a[a… », « [x]([x](… »).
const fenetre = 4096

// profondeurMax : parenthèses imbriquées admises dans une cible Markdown.
const profondeurMax = 32

// Analyser renvoie les liens internes de la note, dans l'ordre du texte.
// Les blocs de code délimités (``` et ~~~) et le code en ligne sont ignorés.
// Les liens Markdown externes (http:, mailto:…) et les ancres seules (#titre)
// ne sont pas renvoyés. Le temps d'analyse est linéaire en la taille du texte.
func Analyser(contenu []byte) []Lien {
	s := contenu
	n := len(s)
	zones := zonesCode(s)
	var liens []Lien
	type ouvrant struct {
		pos   int
		integ bool
	}
	var pile []ouvrant // crochets ouvrants en attente (liens Markdown)
	z := 0
	ligne := 1
	finLigne := -1
	aller := func(i, j int) int {
		if k := bytes.Count(s[i:j], []byte{'\n'}); k > 0 {
			ligne += k
			pile = pile[:0]
		}
		return j
	}
	for i := 0; i < n; {
		for z < len(zones) && zones[z][1] <= i {
			z++
		}
		if z < len(zones) && zones[z][0] <= i {
			i = aller(i, zones[z][1])
			continue
		}
		if finLigne < i {
			if k := bytes.IndexByte(s[i:], '\n'); k >= 0 {
				finLigne = i + k
			} else {
				finLigne = n
			}
		}
		lim := finLigne
		if z < len(zones) && zones[z][0] < lim {
			lim = zones[z][0]
		}
		switch s[i] {
		case '\n':
			ligne++
			pile = pile[:0]
			i++
		case '\\':
			i = aller(i, min(i+2, n))
		case '[':
			integ := i > 0 && s[i-1] == '!' && (i < 2 || s[i-2] != '\\')
			if i+1 < lim && s[i+1] == '[' {
				if l, ok := analyserWiki(s, i, lim); ok {
					l.Integration = integ
					if integ {
						l.Debut = i - 1
					}
					l.Ligne = ligne
					liens = append(liens, l)
					i = l.Fin
					continue
				}
			}
			pile = append(pile, ouvrant{i, integ})
			i++
		case ']':
			if len(pile) > 0 {
				o := pile[len(pile)-1]
				pile = pile[:len(pile)-1]
				if i+1 < lim && s[i+1] == '(' {
					if l, ok := analyserMarkdown(s, o.pos, i, lim); ok {
						l.Integration = o.integ
						if o.integ {
							l.Debut = o.pos - 1
						}
						l.Ligne = ligne
						liens = append(liens, l)
						pile = pile[:0] // un lien ne contient pas d'autre lien Markdown
						i = l.Fin
						continue
					}
				}
			}
			i++
		default:
			i++
		}
	}
	// Un lien Markdown dont le texte contient un lien wiki est trouvé après lui.
	slices.SortStableFunc(liens, func(a, b Lien) int { return a.Debut - b.Debut })
	return liens
}

// analyserWiki analyse un lien [[…]] commençant en i ; lim borne la recherche.
// La fin « ]] » est cherchée dans une fenêtre bornée, avant tout autre « [[ ».
func analyserWiki(s []byte, i, lim int) (Lien, bool) {
	debut := i + 2
	finFenetre := min(lim, debut+fenetre)
	if debut > finFenetre {
		return Lien{}, false
	}
	f := s[debut:finFenetre]
	fermeture := bytes.Index(f, []byte("]]"))
	if fermeture < 0 {
		return Lien{}, false
	}
	if k := bytes.Index(f[:fermeture], []byte("[[")); k >= 0 {
		return Lien{}, false
	}
	fin := debut + fermeture
	interieur := s[debut:fin]
	l := Lien{Genre: Wiki, Debut: i, Fin: fin + 2}

	// Fin de la cible : premier « | » ou « # ». Dans un tableau Markdown,
	// Obsidian accepte « \| » : la barre oblique inverse n'appartient pas à la cible.
	finCible := len(interieur)
	if k := bytes.IndexAny(interieur, "|#"); k >= 0 {
		finCible = k
	}
	finCibleTexte := finCible
	if finCible < len(interieur) && interieur[finCible] == '|' && finCible > 0 && interieur[finCible-1] == '\\' {
		finCibleTexte = finCible - 1
	}
	reste := interieur[finCible:]
	if len(reste) > 0 && reste[0] == '#' {
		titre := reste[1:]
		if k := bytes.IndexByte(titre, '|'); k >= 0 {
			titre = titre[:k]
			reste = reste[1+k:]
		} else {
			reste = nil
		}
		l.Titre = strings.TrimSuffix(string(titre), "\\")
	}
	if len(reste) > 0 && reste[0] == '|' {
		l.Alias = string(reste[1:])
	}

	// Cible sans espaces autour.
	a, b := 0, finCibleTexte
	for a < b && estEspace(interieur[a]) {
		a++
	}
	for b > a && estEspace(interieur[b-1]) {
		b--
	}
	l.CibleDebut, l.CibleFin = debut+a, debut+b
	l.Cible = string(interieur[a:b])
	l.Brut = l.Cible
	if l.Cible == "" && l.Titre == "" {
		return Lien{}, false
	}
	return l, true
}

// analyserMarkdown analyse un lien [texte](cible) dont le crochet ouvrant est
// en o et le crochet fermant en j (suivi de « ( »). Recherches bornées.
func analyserMarkdown(s []byte, o, j, lim int) (Lien, bool) {
	k := j + 2
	limDest := min(lim, k+2*fenetre)
	for k < limDest && (s[k] == ' ' || s[k] == '\t') {
		k++
	}
	l := Lien{Genre: Markdown, Debut: o}
	var dDebut, dFin int
	if k < limDest && s[k] == '<' {
		f := bytes.IndexByte(s[k+1:limDest], '>')
		if f < 0 {
			return Lien{}, false
		}
		dDebut, dFin = k+1, k+1+f
		k = dFin + 1
		l.Chevrons = true
	} else {
		dDebut = k
		par := 0
	boucle:
		for ; k < limDest; k++ {
			switch s[k] {
			case '\\':
				k++
			case '(':
				par++
				if par > profondeurMax {
					return Lien{}, false
				}
			case ')':
				if par == 0 {
					break boucle
				}
				par--
			case ' ', '\t':
				break boucle
			}
		}
		if k >= limDest {
			return Lien{}, false
		}
		dFin = k
	}
	// Titre facultatif puis parenthèse fermante.
	limTitre := min(lim, k+fenetre)
	for k < limTitre && (s[k] == ' ' || s[k] == '\t') {
		k++
	}
	if k < limTitre && (s[k] == '"' || s[k] == '\'' || s[k] == '(') {
		fermant := s[k]
		if fermant == '(' {
			fermant = ')'
		}
		f := bytes.IndexByte(s[k+1:limTitre], fermant)
		if f < 0 {
			return Lien{}, false
		}
		k = k + 1 + f + 1
		for k < limTitre && (s[k] == ' ' || s[k] == '\t') {
			k++
		}
	}
	if k >= lim || s[k] != ')' {
		return Lien{}, false
	}
	l.Fin = k + 1

	dest := string(s[dDebut:dFin])
	if dest == "" || dest[0] == '#' || estExterne(dest) {
		return Lien{}, false
	}
	brut := dest
	if h := strings.IndexByte(dest, '#'); h >= 0 {
		brut = dest[:h]
		l.Titre = dest[h+1:]
	}
	l.CibleDebut, l.CibleFin = dDebut, dDebut+len(brut)
	l.Brut = brut
	if dec, err := url.PathUnescape(brut); err == nil {
		l.Cible = dec
	} else {
		l.Cible = brut
	}
	l.Cible = strings.TrimSpace(l.Cible)
	if l.Cible == "" {
		return Lien{}, false
	}
	return l, true
}

// estExterne reconnaît une adresse avec schéma (http:, mailto:, obsidian:…)
// ou une adresse réseau (//hôte).
func estExterne(d string) bool {
	if strings.HasPrefix(d, "//") {
		return true
	}
	for i := 0; i < len(d); i++ {
		c := d[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z':
		case i > 0 && (c >= '0' && c <= '9' || c == '+' || c == '-' || c == '.'):
		case i > 0 && c == ':':
			return true
		default:
			return false
		}
	}
	return false
}

func estEspace(c byte) bool { return c == ' ' || c == '\t' }

// zonesCode renvoie les zones [début, fin) de code (blocs délimités et code en
// ligne), triées et disjointes. Linéaire en la taille du texte.
func zonesCode(s []byte) [][2]int {
	return zonesCodeAvec(s, blocsDelimites(s), false)
}

// zonesCodeAvec : code en ligne hors des blocs donnés (triés), plus ces
// blocs. Si parLigne, le code en ligne ne franchit ni une fin de ligne ni une
// barre « | » (lecture la plus restrictive, voir ZonesCommentaires).
func zonesCodeAvec(s []byte, blocs [][2]int, parLigne bool) [][2]int {
	n := len(s)

	// 2. Code en ligne hors des blocs : une suite de N accents graves se
	// ferme par la prochaine suite d'exactement N accents graves du même
	// paragraphe (une ligne vide ou un bloc l'interrompt). On relève toutes
	// les suites en un passage, puis on apparie avec une table « suivante de
	// même longueur » calculée à rebours.
	type serie struct{ debut, lg, para int }
	var series []serie
	para := 0
	b := 0
	for i := 0; i < n; {
		if b < len(blocs) && blocs[b][0] <= i {
			i = blocs[b][1]
			b++
			para++
			continue
		}
		switch s[i] {
		case '\\':
			// « \ » en fin de ligne n'échappe pas le saut de ligne : la ligne
			// suivante doit encore être examinée (ligne vide = fin de paragraphe).
			if i+1 < n && s[i+1] == '\n' {
				i++
			} else {
				i += 2
			}
		case '|':
			if parLigne {
				para++
			}
			i++
		case '\n':
			if parLigne {
				para++
				i++
				continue
			}
			k := i + 1
			for k < n && (s[k] == ' ' || s[k] == '\t' || s[k] == '\r') {
				k++
			}
			if k >= n || s[k] == '\n' {
				para++
			}
			i++
		case '`':
			lg := 0
			for i+lg < n && s[i+lg] == '`' {
				lg++
			}
			series = append(series, serie{i, lg, para})
			i += lg
		default:
			i++
		}
	}
	suivante := make([]int, len(series))
	type cle struct{ para, lg int }
	derniere := map[cle]int{}
	for k := len(series) - 1; k >= 0; k-- {
		c := cle{series[k].para, series[k].lg}
		if d, ok := derniere[c]; ok {
			suivante[k] = d
		} else {
			suivante[k] = -1
		}
		derniere[c] = k
	}
	zones := append([][2]int(nil), blocs...)
	for k := 0; k < len(series); {
		if f := suivante[k]; f >= 0 {
			zones = append(zones, [2]int{series[k].debut, series[f].debut + series[f].lg})
			k = f + 1
		} else {
			k++
		}
	}
	slices.SortFunc(zones, func(a, b [2]int) int { return a[0] - b[0] })
	return zones
}

// blocsDelimites renvoie les zones [début, fin) des blocs de code délimités
// (``` ou ~~~), lignes de clôture comprises, dans l'ordre. Un bloc non fermé
// court jusqu'à la fin du texte. Linéaire en la taille du texte.
func blocsDelimites(s []byte) [][2]int {
	n := len(s)
	var blocs [][2]int
	ouvert := false
	var carFence byte
	var lgFence, debutBloc int
	for pos := 0; pos < n; {
		fin := n
		if k := bytes.IndexByte(s[pos:], '\n'); k >= 0 {
			fin = pos + k + 1
		}
		ligne := s[pos:fin]
		if pos == 0 {
			ligne = bytes.TrimPrefix(ligne, []byte("\xef\xbb\xbf"))
		}
		t := bytes.TrimLeft(ligne, " \t")
		if len(t) >= 3 && (t[0] == '`' || t[0] == '~') {
			c := t[0]
			lg := 0
			for lg < len(t) && t[lg] == c {
				lg++
			}
			reste := bytes.TrimRight(t[lg:], " \t\r\n")
			if !ouvert && lg >= 3 && !(c == '`' && bytes.IndexByte(reste, '`') >= 0) {
				ouvert, carFence, lgFence, debutBloc = true, c, lg, pos
			} else if ouvert && c == carFence && lg >= lgFence && len(reste) == 0 {
				ouvert = false
				blocs = append(blocs, [2]int{debutBloc, fin})
			}
		}
		pos = fin
	}
	if ouvert { // bloc non fermé : jusqu'à la fin du fichier
		blocs = append(blocs, [2]int{debutBloc, n})
	}
	return blocs
}
