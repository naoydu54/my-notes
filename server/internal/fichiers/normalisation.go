package fichiers

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// replis : lettres accentuées latines courantes → lettres de base (en
// minuscules). Une table maison suffit ici et évite une dépendance.
var replis = func() map[rune]string {
	m := map[rune]string{}
	groupes := map[string]string{
		"a": "àáâãäåāăą", "c": "çćĉċč", "d": "ďđ", "e": "èéêëēĕėęě", "g": "ĝğġģ",
		"h": "ĥħ", "i": "ìíîïĩīĭįı", "j": "ĵ", "k": "ķ", "l": "ĺļľŀł", "n": "ñńņňŉ",
		"o": "òóôõöøōŏő", "r": "ŕŗř", "s": "śŝşšș", "t": "ţťŧț", "u": "ùúûüũūŭůűų",
		"w": "ŵ", "y": "ýÿŷ", "z": "źżž",
	}
	for base, accents := range groupes {
		for _, r := range accents {
			m[r] = base
		}
	}
	m['œ'], m['æ'], m['ß'], m['ð'], m['þ'] = "oe", "ae", "ss", "d", "th"
	return m
}()

// Normaliser met le texte en minuscules et retire les accents, pour comparer
// et rechercher sans tenir compte de la casse ni des accents. Les marques
// combinantes (forme décomposée, ex. noms venant de macOS) sont supprimées.
func Normaliser(s string) string {
	return string(normaliserDans(make([]byte, 0, len(s)), []byte(s)))
}

// normaliserDans ajoute à dst la forme normalisée de b (sans allocation
// au-delà de dst) et la renvoie.
func normaliserDans(dst, b []byte) []byte {
	for i := 0; i < len(b); {
		r, t := utf8.DecodeRune(b[i:])
		dst = plier(dst, r)
		i += t
	}
	return dst
}

// plier ajoute à dst la forme normalisée d'une rune (rien pour une marque
// combinante).
func plier(dst []byte, r rune) []byte {
	if r < utf8.RuneSelf {
		if 'A' <= r && r <= 'Z' {
			r += 'a' - 'A'
		}
		return append(dst, byte(r))
	}
	if unicode.Is(unicode.Mn, r) {
		return dst
	}
	r = unicode.ToLower(r)
	if rep, ok := replis[r]; ok {
		return append(dst, rep...)
	}
	return utf8.AppendRune(dst, r)
}

// longueurPliee : nombre d'octets produits par plier pour r.
func longueurPliee(r rune) int {
	var tampon [8]byte
	return len(plier(tampon[:0], r))
}

// comparerNoms : ordre alphabétique insensible à la casse et aux accents,
// départagé par l'ordre des octets pour rester déterministe.
func comparerNoms(a, b string) int {
	if c := strings.Compare(Normaliser(a), Normaliser(b)); c != 0 {
		return c
	}
	return strings.Compare(a, b)
}
