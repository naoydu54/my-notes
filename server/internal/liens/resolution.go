package liens

import (
	"path"
	"sort"
	"strings"

	// Normalisation Unicode NFC : module officiel de l'équipe Go (même
	// famille que golang.org/x/crypto, déjà utilisé), maintenu et sans
	// dépendance. Indispensable pour les coffres venus d'un Mac, dont les noms
	// de fichiers sont souvent en forme décomposée (NFD) alors que les liens
	// tapés sont en forme composée (NFC) : Obsidian les considère égaux.
	"golang.org/x/text/unicode/norm"
)

// cle : forme de comparaison d'un chemin ou d'un nom (minuscules + NFC). Les
// noms de fichiers eux-mêmes ne sont jamais modifiés.
func cle(s string) string { return norm.NFC.String(strings.ToLower(s)) }

// Resolveur résout les cibles de liens à partir de la liste des fichiers du
// dossier des notes (chemins relatifs, séparateur « / »). Il est immuable une
// fois construit et peut être partagé entre goroutines. Les comparaisons
// ignorent la casse et la forme Unicode (NFC/NFD).
type Resolveur struct {
	parChemin map[string]string   // cle(chemin) → chemin réel
	parNom    map[string][]string // cle(nom de fichier) → chemins réels
}

// NouveauResolveur construit un résolveur pour ces fichiers (pas les dossiers).
func NouveauResolveur(fichiers []string) *Resolveur {
	r := &Resolveur{
		parChemin: make(map[string]string, len(fichiers)),
		parNom:    make(map[string][]string, len(fichiers)),
	}
	for _, f := range fichiers {
		bas := cle(f)
		if _, deja := r.parChemin[bas]; !deja || f < r.parChemin[bas] {
			r.parChemin[bas] = f
		}
		nom := cle(path.Base(f))
		r.parNom[nom] = append(r.parNom[nom], f)
	}
	return r
}

// Resoudre renvoie le fichier désigné par cible dans une note située à depuis,
// selon les règles d'Obsidian (insensible à la casse) :
//   - cible sans « / » : par nom de fichier (avec « .md » ajouté pour les
//     notes, ou extension écrite pour les autres fichiers) ; plusieurs
//     candidats → celui du dossier de la note, sinon le chemin le moins
//     profond, puis le plus court, puis l'ordre alphabétique ;
//   - cible commençant par « ./ » ou « ../ » : relative au dossier de la note ;
//   - cible commençant par « / » : depuis la racine ;
//   - autre cible avec « / » : chemin complet depuis la racine, puis relatif au
//     dossier de la note, puis suffixe de chemin.
//
// La cible ne doit contenir ni « #… » ni « |… » (voir Lien.Cible).
func (r *Resolveur) Resoudre(cible, depuis string) (string, bool) {
	c := strings.TrimSpace(cible)
	if c == "" {
		return "", false
	}
	dossier := path.Dir(depuis)
	switch {
	case strings.HasPrefix(c, "./") || strings.HasPrefix(c, "../"):
		return r.exact(path.Join(dossier, c))
	case strings.HasPrefix(c, "/"):
		return r.exact(path.Clean(strings.TrimLeft(c, "/")))
	case !strings.Contains(c, "/"):
		return r.parNomDeFichier(c, dossier)
	}
	if p, ok := r.exact(path.Clean(c)); ok {
		return p, true
	}
	if p, ok := r.exact(path.Join(dossier, c)); ok {
		return p, true
	}
	return r.parSuffixe(path.Clean(c), dossier)
}

// exact cherche le chemin p (avec « .md » ajouté d'abord, puis tel quel).
func (r *Resolveur) exact(p string) (string, bool) {
	if p == "." || p == ".." || strings.HasPrefix(p, "../") || strings.HasPrefix(p, "/") {
		return "", false
	}
	bas := cle(p)
	if f, ok := r.parChemin[bas+".md"]; ok {
		return f, true
	}
	f, ok := r.parChemin[bas]
	return f, ok
}

func (r *Resolveur) parNomDeFichier(nom, dossier string) (string, bool) {
	bas := cle(nom)
	if c := r.parNom[bas+".md"]; len(c) > 0 {
		return choisir(c, dossier), true
	}
	if c := r.parNom[bas]; len(c) > 0 {
		return choisir(c, dossier), true
	}
	return "", false
}

func (r *Resolveur) parSuffixe(c, dossier string) (string, bool) {
	bas := cle(c)
	base := path.Base(bas)
	for _, ext := range []string{".md", ""} {
		var cands []string
		for _, f := range r.parNom[base+ext] {
			if strings.HasSuffix(cle(f), "/"+bas+ext) {
				cands = append(cands, f)
			}
		}
		if len(cands) > 0 {
			return choisir(cands, dossier), true
		}
	}
	return "", false
}

// choisir départage plusieurs candidats.
func choisir(cands []string, dossier string) string {
	if len(cands) == 1 {
		return cands[0]
	}
	tries := append([]string(nil), cands...)
	sort.Slice(tries, func(i, j int) bool {
		a, b := tries[i], tries[j]
		ma, mb := path.Dir(a) == dossier, path.Dir(b) == dossier
		if ma != mb {
			return ma
		}
		pa, pb := strings.Count(a, "/"), strings.Count(b, "/")
		if pa != pb {
			return pa < pb
		}
		if len(a) != len(b) {
			return len(a) < len(b)
		}
		return a < b
	})
	return tries[0]
}

// nomUnique indique qu'aucun autre fichier ne porte le même nom (casse ignorée).
func (r *Resolveur) nomUnique(fichier string) bool {
	return len(r.parNom[cle(path.Base(fichier))]) == 1
}

// Compter renvoie le nombre de liens et d'intégrations de la note (située à
// depuis) qui se résolvent, avec r, vers un fichier accepté par vise. Les
// règles sont exactement celles de MettreAJour : mêmes liens analysés (le code
// est ignoré), même résolution.
func Compter(contenu []byte, depuis string, r *Resolveur, vise func(string) bool) int {
	n := 0
	for _, l := range Analyser(contenu) {
		if l.Cible == "" {
			continue
		}
		if f, ok := r.Resoudre(l.Cible, depuis); ok && vise(f) {
			n++
		}
	}
	return n
}
