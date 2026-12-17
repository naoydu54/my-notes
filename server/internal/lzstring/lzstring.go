// Package lzstring décompresse les données produites par la fonction
// compressToBase64 de la bibliothèque JavaScript LZ-String (1.4/1.5), utilisée
// par le greffon Obsidian Excalidraw pour le bloc « compressed-json ».
//
// Seule la décompression est fournie (l'application n'écrit jamais ce format).
// La mémoire utilisée est proportionnelle à la taille du résultat : le
// dictionnaire ne stocke que des positions dans le texte déjà produit.
package lzstring

import (
	"errors"
	"unicode/utf16"
)

// Erreurs renvoyées par DecompresserBase64.
var (
	ErrVide           = errors.New("données compressées vides")
	ErrCaractere      = errors.New("caractère invalide dans les données compressées (base64 attendu)")
	ErrTronque        = errors.New("données compressées tronquées")
	ErrCorrompu       = errors.New("données compressées corrompues")
	ErrTropVolumineux = errors.New("résultat de décompression trop volumineux")
)

const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/="

var valeurs = func() [256]int8 {
	var t [256]int8
	for i := range t {
		t[i] = -1
	}
	for i := 0; i < len(alphabet); i++ {
		t[alphabet[i]] = int8(i)
	}
	return t
}()

// DecompresserBase64 est l'équivalent de LZString.decompressFromBase64.
//
// Les blancs (espaces, tabulations, retours à la ligne) sont ignorés : le
// greffon Excalidraw coupe les données en plusieurs lignes. Tout autre
// caractère hors de l'alphabet base64 est une erreur (la bibliothèque
// JavaScript le traiterait silencieusement comme zéro). maxUnites borne la
// taille du résultat en unités UTF-16 (0 : pas de limite).
//
// Le résultat est converti d'UTF-16 en UTF-8 ; une demi-paire de substitution
// isolée devient U+FFFD.
func DecompresserBase64(entree string, maxUnites int) (string, error) {
	donnees := make([]byte, 0, len(entree))
	for i := 0; i < len(entree); i++ {
		c := entree[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v':
			continue
		case valeurs[c] < 0:
			return "", ErrCaractere
		}
		donnees = append(donnees, byte(valeurs[c]))
	}
	if len(donnees) == 0 {
		return "", ErrVide
	}
	unites, err := decompresser(donnees, 32, maxUnites)
	if err != nil {
		return "", err
	}
	return string(utf16.Decode(unites)), nil
}

// lecteur lit les bits des valeurs successives, du poids fort au poids
// faible, resetValue bits par valeur. Au-delà de la fin, il lit des zéros
// (comme la bibliothèque de référence).
type lecteur struct {
	donnees  []byte
	val      int
	position int
	index    int
	reset    int
}

func (l *lecteur) suivante(i int) int {
	if i < len(l.donnees) {
		return int(l.donnees[i])
	}
	return 0
}

func (l *lecteur) lire(nbBits int) int {
	bits := 0
	puissance := 1
	for k := 0; k < nbBits; k++ {
		b := l.val & l.position
		l.position >>= 1
		if l.position == 0 {
			l.position = l.reset
			l.val = l.suivante(l.index)
			l.index++
		}
		if b > 0 {
			bits |= puissance
		}
		puissance <<= 1
	}
	return bits
}

// entree : chaîne du dictionnaire, désignée par sa position dans le résultat.
type entree struct{ debut, long int }

// decompresser suit pas à pas _decompress de LZ-String.
func decompresser(donnees []byte, reset, maxUnites int) ([]uint16, error) {
	l := &lecteur{donnees: donnees, reset: reset, position: reset, index: 1}
	l.val = l.suivante(0)

	// Les codes 0, 1 et 2 sont réservés (caractère 8 bits, caractère 16 bits, fin).
	dico := make([]entree, 3, 1024)
	agrandir := 4
	nbBits := 3
	var res []uint16

	ajouter := func(u ...uint16) error {
		if maxUnites > 0 && len(res)+len(u) > maxUnites {
			return ErrTropVolumineux
		}
		res = append(res, u...)
		return nil
	}

	var c uint16
	switch l.lire(2) {
	case 0:
		c = uint16(l.lire(8))
	case 1:
		c = uint16(l.lire(16))
	case 2:
		return res, nil // chaîne vide
	default:
		return nil, ErrCorrompu
	}
	if err := ajouter(c); err != nil {
		return nil, err
	}
	dico = append(dico, entree{0, 1})
	w := entree{0, 1} // dernière chaîne produite

	for {
		if l.index > len(donnees) {
			return nil, ErrTronque
		}
		code := l.lire(nbBits)
		switch code {
		case 0, 1:
			taille := 8
			if code == 1 {
				taille = 16
			}
			car := uint16(l.lire(taille))
			// Le caractère est produit juste après : son entrée pointe sur sa
			// future position dans le résultat.
			dico = append(dico, entree{len(res), 1})
			if err := ajouter(car); err != nil {
				return nil, err
			}
			code = len(dico) - 1
			agrandir--
			if agrandir == 0 {
				agrandir = 1 << nbBits
				nbBits++
			}
			// Comme la bibliothèque : l'entrée est ensuite traitée comme une
			// référence au dictionnaire (déjà produite ci-dessus).
			e := dico[code]
			dico = append(dico, entree{w.debut, w.long + 1})
			agrandir--
			w = e
			if agrandir == 0 {
				agrandir = 1 << nbBits
				nbBits++
			}
			continue
		case 2:
			return res, nil
		}
		var e entree
		switch {
		case code < len(dico) && code >= 3:
			e = dico[code]
			debut := len(res)
			if maxUnites > 0 && len(res)+e.long > maxUnites {
				return nil, ErrTropVolumineux
			}
			res = append(res, res[e.debut:e.debut+e.long]...)
			e = entree{debut, e.long}
		case code == len(dico):
			// Cas particulier LZW : w + premier caractère de w.
			debut := len(res)
			if maxUnites > 0 && len(res)+w.long+1 > maxUnites {
				return nil, ErrTropVolumineux
			}
			res = append(res, res[w.debut:w.debut+w.long]...)
			res = append(res, res[w.debut])
			e = entree{debut, w.long + 1}
		default:
			return nil, ErrCorrompu
		}
		// w + premier caractère de e : w est immédiatement suivi de e dans le
		// résultat, donc c'est la tranche [w.debut, w.debut+w.long+1).
		dico = append(dico, entree{w.debut, w.long + 1})
		agrandir--
		w = e
		if agrandir == 0 {
			agrandir = 1 << nbBits
			nbBits++
		}
	}
}
