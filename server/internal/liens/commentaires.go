package liens

import (
	"bytes"
	"slices"
)

// Commentaires Obsidian « %% … %% » (sur une ligne ou sur plusieurs) : ils
// ne sont pas affichés en lecture ni sur une page partagée. Les « %% » placés
// dans un bloc de code ou du code en ligne ne sont que du texte. Comme dans
// Obsidian, un « %% » jamais refermé masque tout le reste de la note. Le
// frontmatter n'est pas concerné.

// ZonesCommentaires renvoie les zones [début, fin) des commentaires « %% … %% »
// (marques comprises), triées et disjointes.
//
// Ce repérage sert à ne rien laisser sortir d'un commentaire (page de
// partage) : il doit masquer AU MOINS tout ce que la vue lecture masque. Il
// comprend donc la définition commune à la vue lecture et à l'éditeur
// (zonesCommentairesLecture, portage exact de web/src/commentaires.ts,
// vérifié sur les mêmes cas), à laquelle s'ajoutent, par prudence, deux
// lectures plus simples du code en ligne (apparié par paragraphe sans tenir
// compte des titres, listes, citations ou tableaux ; ou ligne par ligne).
// Pour un texte ordinaire, toutes coïncident.
//
// (Une lecture qui fermait un commentaire au premier « %% » venu, même dans
// du code, n'est plus utile : la vue lecture ne le fait plus, et elle
// masquait toute la fin de la note pour « %% a `%%` b %% X %%c%% ».)
func ZonesCommentaires(s []byte) [][2]int {
	debut := finFrontmatterLecture(s)
	if bytes.Index(s[debut:], []byte("%%")) < 0 {
		return nil
	}
	return fusionnerZones(
		commentairesSelon(s, debut, zonesCodeLecture(s, debut)),
		commentairesSelon(s, debut, zonesCode(s)),
		commentairesSelon(s, debut, zonesCodeParLigne(s)),
	)
}

// MasquerCommentaires renvoie le texte à transmettre à une page de partage :
// chaque commentaire (au sens de ZonesCommentaires) est remplacé, ligne par
// ligne, par MarqueCommentaire, en conservant les fins de ligne et les « > »
// de citation, comme le fait la vue lecture : la page partagée a la même
// structure (encadrés, citations, listes) que la vue lecture, sans le texte
// des commentaires. Le texte d'origine n'est pas modifié.
func MasquerCommentaires(s []byte) []byte {
	return masquer(s, ZonesCommentaires(s))
}

// commentairesSelon repère les commentaires à partir de debut, le code étant
// donné par zones (triées) : « %% » ouvrant et fermant sont cherchés hors code.
func commentairesSelon(s []byte, debut int, zones [][2]int) [][2]int {
	var res [][2]int
	z := 0
	// prochain renvoie la position du prochain « %% » hors code à partir de i, ou -1.
	prochain := func(i int) int {
		for i < len(s) {
			k := bytes.Index(s[i:], []byte("%%"))
			if k < 0 {
				return -1
			}
			p := i + k
			for z < len(zones) && zones[z][1] <= p {
				z++
			}
			if z < len(zones) && zones[z][0] <= p {
				i = zones[z][1]
				continue
			}
			return p
		}
		return -1
	}
	for i := debut; i < len(s); {
		o := prochain(i)
		if o < 0 {
			break
		}
		f := prochain(o + 2)
		if f < 0 {
			res = append(res, [2]int{o, len(s)})
			break
		}
		res = append(res, [2]int{o, f + 2})
		i = f + 2
	}
	return res
}

// fusionnerZones réunit des listes de zones triées en une liste triée de
// zones disjointes.
func fusionnerZones(listes ...[][2]int) [][2]int {
	var toutes [][2]int
	for _, l := range listes {
		toutes = append(toutes, l...)
	}
	if len(toutes) == 0 {
		return nil
	}
	slices.SortFunc(toutes, func(a, b [2]int) int { return a[0] - b[0] })
	res := [][2]int{toutes[0]}
	for _, z := range toutes[1:] {
		if d := &res[len(res)-1]; z[0] <= d[1] {
			d[1] = max(d[1], z[1])
		} else {
			res = append(res, z)
		}
	}
	return res
}

// zonesCodeParLigne : code au sens le plus restrictif, pour la réunion
// ci-dessus : blocs délimités dont la barrière est indentée de 3 espaces au
// plus (au-delà, c'est un bloc indenté, où « ``` » n'ouvre rien), et code en
// ligne apparié sur une même ligne, sans franchir une barre « | » (cellule
// de tableau). Linéaire.
func zonesCodeParLigne(s []byte) [][2]int {
	var blocs [][2]int
	for _, b := range blocsDelimites(s) {
		ligne := s[b[0]:]
		if b[0] == 0 {
			ligne = bytes.TrimPrefix(ligne, []byte("\xef\xbb\xbf"))
		}
		retrait := 0
		for retrait < len(ligne) && ligne[retrait] == ' ' {
			retrait++
		}
		if retrait <= 3 && retrait < len(ligne) && ligne[retrait] != '\t' {
			blocs = append(blocs, b)
		}
	}
	return zonesCodeAvec(s, blocs, true)
}

// SansCommentaires renvoie le texte privé de ses commentaires « %% … %% »
// (copie ; le texte d'origine n'est pas modifié). Les fins de ligne
// contenues dans un commentaire sont conservées, pour que le reste du texte
// garde sa structure (paragraphes, listes).
func SansCommentaires(s []byte) []byte {
	zones := ZonesCommentaires(s)
	if len(zones) == 0 {
		return s
	}
	out := make([]byte, 0, len(s))
	pos := 0
	for _, z := range zones {
		out = append(out, s[pos:z[0]]...)
		for _, c := range s[z[0]:z[1]] {
			if c == '\n' {
				out = append(out, '\n')
			}
		}
		pos = z[1]
	}
	return append(out, s[pos:]...)
}
