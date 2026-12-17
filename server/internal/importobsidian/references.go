package importobsidian

import (
	"notes-app/server/internal/liens"
)

// ajustement : effet de ajusterLiens sur une note.
type ajustement struct {
	dessins int // références vers des dessins convertis réécrites
	autres  int // autres liens réécrits (cible devenue ambiguë dans la destination)
}

// ajusterLiens prépare le contenu d'une note pour la destination.
//
// Pour chaque lien qui se résout dans le coffre (src) vers un fichier F, on
// calcule sa destination D = versDest(F) (le .excalidraw pour un dessin
// converti, F sinon ; "" si F n'est pas importé). Si le lien ne se résout pas
// vers D dans la destination (dst), sa cible est réécrite (liens.NouvelleCible
// garantit la résolution). Un lien wiki vers un dessin converti devient de
// plus une intégration « ![[…]] » (cahier des charges §8.6), sauf dans le
// frontmatter où seule la cible change. Alias, titre,
// bloc, taille (|100) et tout le reste du texte sont conservés au caractère
// près ; les liens dans du code ne sont jamais touchés.
//
// Le résultat est revérifié (mêmes liens, dans le même ordre, chaque lien
// réécrit se résolvant vers sa destination). En cas de doute, le contenu
// d'origine est renvoyé avec liens.ErrReecritureIncertaine.
func ajusterLiens(contenu []byte, chemin string, src, dst *liens.Resolveur,
	versDest func(string) string, estDessinConverti func(string) bool) ([]byte, ajustement, error) {
	var aj ajustement
	type prevu struct {
		dest   string
		cible  bool // cible réécrite
		bang   bool // « ! » ajouté
		texte  string
		dessin bool
	}
	origine := liens.Analyser(contenu)
	finFM := finFrontmatter(contenu)
	var rs []liens.Remplacement
	prevus := map[int]prevu{}
	for k, l := range origine {
		if l.Cible == "" {
			continue
		}
		f, ok := src.Resoudre(l.Cible, chemin)
		if !ok {
			continue
		}
		dest := versDest(f)
		if dest == "" {
			continue
		}
		p := prevu{dest: dest, dessin: estDessinConverti(dest)}
		if g, ok := dst.Resoudre(l.Cible, chemin); !ok || g != dest {
			p.cible = true
			p.texte = dst.NouvelleCible(l, chemin, dest)
			rs = append(rs, liens.Remplacement{Debut: l.CibleDebut, Fin: l.CibleFin, Texte: p.texte})
		}
		// Jamais de « ! » dans le frontmatter : en YAML, « ! » introduit une
		// étiquette de type et rendrait toutes les propriétés illisibles.
		if p.dessin && l.Genre == liens.Wiki && !l.Integration && l.Debut >= finFM {
			p.bang = true
			rs = append(rs, liens.Remplacement{Debut: l.Debut, Fin: l.Debut, Texte: "!"})
		}
		if p.cible || p.bang {
			prevus[k] = p
			if p.dessin {
				aj.dessins++
			} else {
				aj.autres++
			}
		}
	}
	if len(rs) == 0 {
		return contenu, aj, nil
	}
	nouveau := liens.Reecrire(contenu, rs)

	// Vérification du résultat.
	produits := liens.Analyser(nouveau)
	if len(produits) != len(origine) {
		return contenu, ajustement{}, liens.ErrReecritureIncertaine
	}
	for k, l := range origine {
		p := produits[k]
		if p.Genre != l.Genre || p.Titre != l.Titre || p.Alias != l.Alias {
			return contenu, ajustement{}, liens.ErrReecritureIncertaine
		}
		pr, ok := prevus[k]
		if !ok {
			if p.Cible != l.Cible || p.Integration != l.Integration {
				return contenu, ajustement{}, liens.ErrReecritureIncertaine
			}
			continue
		}
		if p.Integration != (l.Integration || pr.bang) {
			return contenu, ajustement{}, liens.ErrReecritureIncertaine
		}
		if pr.cible && string(nouveau[p.CibleDebut:p.CibleFin]) != pr.texte {
			return contenu, ajustement{}, liens.ErrReecritureIncertaine
		}
		if g, ok := dst.Resoudre(p.Cible, chemin); !ok || g != pr.dest {
			return contenu, ajustement{}, liens.ErrReecritureIncertaine
		}
	}
	return nouveau, aj, nil
}

// bilanLiens compte les liens d'une note telle qu'elle sera dans la
// destination (produit) et relève ceux qui ne s'y résolvent pas. Pour chacun,
// on regarde si le lien correspondant de la note d'origine se résolvait dans
// le coffre : sinon il est « préexistant », sinon « introduit par l'import ».
// Un lien qui se résout vers un autre fichier que prévu est aussi signalé
// comme introduit.
func bilanLiens(r *Rapport, chemin string, origine, produit []byte, src, dst *liens.Resolveur,
	versDest func(string) string, raisonNonImporte func(string) string, versDossierSymlien func(cible, depuis string) bool) {
	lo := liens.Analyser(origine)
	lp := liens.Analyser(produit)
	for k, l := range lp {
		if l.Cible == "" {
			continue // ancre dans la note elle-même
		}
		var avant *liens.Lien
		if len(lo) == len(lp) {
			avant = &lo[k]
		}
		g, ok := dst.Resoudre(l.Cible, chemin)
		attendu, resoluAvant, source := "", false, ""
		if avant != nil {
			if f, ok := src.Resoudre(avant.Cible, chemin); ok {
				attendu, resoluAvant, source = versDest(f), true, f
			}
		}
		switch {
		case ok && (!resoluAvant || attendu == "" || g == attendu):
			if l.Integration {
				r.Liens.IntegrationsResolues++
			} else {
				r.Liens.LiensResolus++
			}
			continue
		case l.Integration:
			r.Liens.IntegrationsNonResolues++
		default:
			r.Liens.LiensNonResolus++
		}
		nr := LienNonResolu{Fichier: chemin, Ligne: l.Ligne, Texte: abreger(string(produit[l.Debut:l.Fin])), Introduit: resoluAvant}
		if !resoluAvant && avant != nil && versDossierSymlien(avant.Cible, chemin) {
			// Obsidian le résolvait sans doute (dossier en lien symbolique,
			// non parcouru par l'import) : signalé comme introduit.
			nr.Introduit = true
			nr.Raison = "vers un dossier en lien symbolique (non suivi)"
		}
		switch {
		case ok:
			nr.Raison = "désigne « " + g + " » au lieu de « " + attendu + " »"
		case resoluAvant && attendu == "":
			nr.Raison = raisonNonImporte(source)
		case resoluAvant:
			nr.Raison = "« " + attendu + " » absent de la destination"
		}
		r.Liens.NonResolus = append(r.Liens.NonResolus, nr)
	}
}
