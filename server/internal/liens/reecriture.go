package liens

import (
	"errors"
	"path"
	"sort"
	"strings"
)

// Remplacement remplace les octets [Debut, Fin) par Texte.
type Remplacement struct {
	Debut, Fin int
	Texte      string
}

// Reecrire applique des remplacements disjoints ; tout le reste du contenu est
// recopié à l'identique. Les remplacements qui se chevauchent ou sortent du
// contenu sont ignorés.
func Reecrire(contenu []byte, remplacements []Remplacement) []byte {
	rs := append([]Remplacement(nil), remplacements...)
	sort.Slice(rs, func(i, j int) bool { return rs[i].Debut < rs[j].Debut })
	out := make([]byte, 0, len(contenu)+64)
	pos := 0
	for _, r := range rs {
		if r.Debut < pos || r.Fin < r.Debut || r.Fin > len(contenu) {
			continue
		}
		out = append(out, contenu[pos:r.Debut]...)
		out = append(out, r.Texte...)
		pos = r.Fin
	}
	return append(out, contenu[pos:]...)
}

// ErrReecritureIncertaine : la réécriture produirait des liens qui ne
// désignent pas exactement les fichiers voulus (nom de fichier contenant des
// caractères spéciaux pour la syntaxe des liens, par exemple). La note doit
// alors être laissée intacte.
var ErrReecritureIncertaine = errors.New("mise à jour des liens incertaine : note laissée intacte")

// MettreAJour réécrit les liens d'une note après un déplacement de fichiers.
//
//   - depuisAvant / depuisApres : chemin de la note avant et après le
//     déplacement (identiques si la note elle-même ne bouge pas) ;
//   - avant / apres : résolveurs construits sur la liste des fichiers avant et
//     après le déplacement ;
//   - nouveauChemin : donne le chemin après déplacement d'un fichier (renvoie
//     le chemin inchangé pour un fichier qui ne bouge pas).
//
// Un lien est réécrit seulement s'il se résolvait vers un fichier F avant et
// qu'il ne se résoudrait plus vers nouveauChemin(F) après. Seule la cible est
// modifiée ; alias, « #titre », « #^bloc », « ! » et tout le reste du texte sont
// conservés au caractère près. Les liens dans du code ne sont jamais touchés.
//
// Le résultat est vérifié : le texte produit est réanalysé ; il doit contenir
// les mêmes liens, dans le même ordre, chaque lien réécrit se résolvant vers sa
// destination et les autres restant identiques. Sinon ErrReecritureIncertaine
// est renvoyée avec le contenu d'origine.
// Renvoie le nouveau contenu et le nombre de liens réécrits (0 : contenu
// renvoyé tel quel).
func MettreAJour(contenu []byte, depuisAvant, depuisApres string, avant, apres *Resolveur,
	nouveauChemin func(string) string) ([]byte, int, error) {
	type reecrit struct {
		dest  string
		texte string
	}
	origine := Analyser(contenu)
	var rs []Remplacement
	prevus := map[int]reecrit{}
	for k, l := range origine {
		if l.Cible == "" {
			continue
		}
		f, ok := avant.Resoudre(l.Cible, depuisAvant)
		if !ok {
			continue
		}
		dest := nouveauChemin(f)
		if g, ok := apres.Resoudre(l.Cible, depuisApres); ok && g == dest {
			continue
		}
		texte := apres.NouvelleCible(l, depuisApres, dest)
		rs = append(rs, Remplacement{Debut: l.CibleDebut, Fin: l.CibleFin, Texte: texte})
		prevus[k] = reecrit{dest, texte}
	}
	if len(rs) == 0 {
		return contenu, 0, nil
	}
	nouveau := Reecrire(contenu, rs)

	// Vérification du résultat.
	produits := Analyser(nouveau)
	if len(produits) != len(origine) {
		return contenu, 0, ErrReecritureIncertaine
	}
	for k, l := range origine {
		p := produits[k]
		if p.Genre != l.Genre || p.Integration != l.Integration || p.Titre != l.Titre || p.Alias != l.Alias {
			return contenu, 0, ErrReecritureIncertaine
		}
		r, ok := prevus[k]
		if !ok {
			if p.Cible != l.Cible {
				return contenu, 0, ErrReecritureIncertaine
			}
			continue
		}
		if string(nouveau[p.CibleDebut:p.CibleFin]) != r.texte {
			return contenu, 0, ErrReecritureIncertaine
		}
		if g, ok := apres.Resoudre(p.Cible, depuisApres); !ok || g != r.dest {
			return contenu, 0, ErrReecritureIncertaine
		}
	}
	return nouveau, len(rs), nil
}

// NouvelleCible renvoie le texte à écrire à la place de la cible de l (telle
// qu'écrite dans la note située à depuis) pour qu'elle désigne destination.
//
// Règle : si l'ancienne cible était un simple nom (sans « / ») et que le nom de
// destination est unique, on garde un simple nom ; sinon chemin complet depuis
// la racine pour un lien wiki, et chemin relatif à la note pour un lien
// Markdown (sauf note à la racine, où les deux sont identiques). L'extension
// « .md » n'est écrite que si l'ancienne cible l'avait ; les autres extensions
// sont toujours écrites. Un lien Markdown dont la cible était encodée en %XX
// est réécrit encodé de la même façon.
func (r *Resolveur) NouvelleCible(l Lien, depuis, destination string) string {
	ancienne := l.Cible
	estNote := strings.HasSuffix(strings.ToLower(destination), ".md")
	garderMd := !estNote || strings.HasSuffix(strings.ToLower(ancienne), ".md")
	sansExt := func(p string) string {
		if !garderMd {
			return p[:len(p)-len(".md")]
		}
		return p
	}

	var texte string
	switch {
	case l.Genre == Markdown && (strings.HasPrefix(ancienne, "./") || strings.HasPrefix(ancienne, "../")):
		texte = sansExt(relatif(path.Dir(depuis), destination))
	case !strings.Contains(ancienne, "/") && r.nomUnique(destination):
		texte = sansExt(path.Base(destination))
	case l.Genre == Markdown && path.Dir(depuis) != ".":
		// Le Markdown standard lit les chemins comme relatifs à la note.
		texte = sansExt(relatif(path.Dir(depuis), destination))
	default:
		texte = sansExt(destination)
	}
	// Garde-fou : si le texte retenu ne se résout pas vers la destination,
	// le chemin complet est toujours sans ambiguïté.
	if f, ok := r.Resoudre(texte, depuis); !ok || f != destination {
		texte = sansExt(destination)
	}
	if l.Genre == Markdown && !l.Chevrons {
		if pourcentEncode(l.Brut) {
			return encoderComplet(texte) // même style que la cible d'origine
		}
		return encoderMarkdown(texte)
	}
	return texte
}

// pourcentEncode : la cible contient au moins une séquence « %XX ».
func pourcentEncode(s string) bool {
	for i := 0; i+2 < len(s); i++ {
		if s[i] == '%' && estHexa(s[i+1]) && estHexa(s[i+2]) {
			return true
		}
	}
	return false
}

func estHexa(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

// encoderComplet encode en %XX tout octet hors [A-Za-z0-9-._~/] (lettres
// accentuées comprises), comme les liens Markdown écrits par Obsidian.
func encoderComplet(p string) string {
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		c := p[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', strings.IndexByte("-._~/", c) >= 0:
			b.WriteByte(c)
		default:
			b.WriteString("%")
			b.WriteByte("0123456789ABCDEF"[c>>4])
			b.WriteByte("0123456789ABCDEF"[c&15])
		}
	}
	return b.String()
}

// relatif renvoie le chemin de cible relatif au dossier dossier, préfixé par
// « ./ » ou « ../ ».
func relatif(dossier, cible string) string {
	var de []string
	if dossier != "." {
		de = strings.Split(dossier, "/")
	}
	vers := strings.Split(cible, "/")
	i := 0
	for i < len(de) && i < len(vers)-1 && de[i] == vers[i] {
		i++
	}
	var b strings.Builder
	if i == len(de) {
		b.WriteString("./")
	}
	for range de[i:] {
		b.WriteString("../")
	}
	b.WriteString(strings.Join(vers[i:], "/"))
	return b.String()
}

// encoderMarkdown encode les caractères qui ne peuvent pas figurer tels quels
// dans la destination d'un lien Markdown (espaces, parenthèses…). Les lettres
// accentuées sont conservées.
func encoderMarkdown(p string) string {
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		c := p[i]
		switch {
		case c < 0x20 || c == 0x7f || strings.IndexByte(" %()<>#`", c) >= 0:
			b.WriteString("%")
			b.WriteByte("0123456789ABCDEF"[c>>4])
			b.WriteByte("0123456789ABCDEF"[c&15])
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}
