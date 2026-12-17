package fichiers

import (
	"bytes"
	"context"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"notes-app/server/internal/liens"
)

const (
	// RechercheMinCaracteres : longueur minimale d'une recherche.
	RechercheMinCaracteres = 2
	rechercheMaxResultats  = 50
	rechercheMaxExtraits   = 3
	longueurExtrait        = 160 // caractères
	// attenteRecherche : délai maximal d'attente de la recherche en cours.
	attenteRecherche = 3 * time.Second
)

// Extrait : ligne d'une note contenant le texte cherché.
type Extrait struct {
	Ligne int    `json:"ligne"`
	Texte string `json:"texte"`
}

// ResultatRecherche : fichier correspondant à une recherche.
type ResultatRecherche struct {
	Chemin   string    `json:"chemin"`
	Nom      string    `json:"nom"`
	Extraits []Extrait `json:"extraits"`
	// Modifie : date de dernière modification (RFC 3339, UTC) ; vide si le
	// fichier n'a pas pu être examiné.
	Modifie string `json:"modifie"`
}

// Ordres de tri des résultats de recherche.
const (
	TriPertinence = "pertinence" // noms d'abord, puis contenu (par défaut)
	TriDate       = "date"       // plus récemment modifiés d'abord
	TriNom        = "nom"        // par nom, sans casse ni accents
)

// FiltresRecherche : filtres facultatifs d'une recherche.
type FiltresRecherche struct {
	// Dossier : limite la recherche à ce dossier et à ses sous-dossiers.
	Dossier string
	// Etiquette : seules les notes portant cette étiquette ou une de ses
	// sous-étiquettes.
	Etiquette string
	// Tri : TriPertinence (ou vide), TriDate ou TriNom.
	Tri string
}

// Rechercher cherche q (sans casse ni accents) dans les noms de tous les
// fichiers puis dans le contenu des notes .md (voir RechercherAvec).
func (s *Service) Rechercher(ctx context.Context, q string) ([]ResultatRecherche, error) {
	return s.RechercherAvec(ctx, q, FiltresRecherche{})
}

// RechercherAvec cherche q (sans casse ni accents) dans les noms des fichiers
// retenus par les filtres, puis dans le contenu des notes .md. Les fichiers
// dont le nom correspond viennent d'abord. Les notes sont relues une à une :
// leur contenu n'est jamais gardé en mémoire. Une seule recherche s'exécute à
// la fois ; une autre attend au plus quelques secondes (sinon ErrOccupe).
// Au plus 50 résultats : avec un tri par date ou par nom, ce sont les 50
// premiers trouvés qui sont triés. Si q est vide et qu'une étiquette est
// donnée, renvoie les notes de l'étiquette (sans extraits ; le tri porte
// alors sur toutes ces notes avant la limite).
func (s *Service) RechercherAvec(ctx context.Context, q string, f FiltresRecherche) ([]ResultatRecherche, error) {
	switch f.Tri {
	case "", TriPertinence, TriDate, TriNom:
	default:
		return nil, fmt.Errorf("%w (tri inconnu : pertinence, date ou nom)", ErrDemandeInvalide)
	}
	dossier := strings.TrimSuffix(f.Dossier, "/")
	if dossier != "" {
		if err := ValiderChemin(dossier); err != nil {
			return nil, err
		}
	}
	q = strings.TrimSpace(q)
	motif := []byte(Normaliser(q))
	etiquette := strings.TrimSpace(f.Etiquette)
	if (q != "" || etiquette == "") && utf8.RuneCount(motif) < RechercheMinCaracteres {
		return nil, invalide("recherche trop courte")
	}
	var etiquetees map[string]bool
	if etiquette != "" {
		var err error
		if etiquetees, err = s.cheminsEtiquette(ctx, etiquette); err != nil {
			return nil, err
		}
	}
	retenu := func(p string) bool {
		if dossier != "" && !strings.HasPrefix(p, dossier+"/") {
			return false
		}
		return etiquetees == nil || etiquetees[p]
	}

	minuteur := time.NewTimer(attenteRecherche)
	defer minuteur.Stop()
	select {
	case s.recherche <- struct{}{}:
		defer func() { <-s.recherche }()
	case <-minuteur.C:
		return nil, ErrOccupe
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	fichiers := make([]string, 0)
	for _, p := range s.fichiersIndexes() {
		if retenu(p) {
			fichiers = append(fichiers, p)
		}
	}
	resultats := make([]ResultatRecherche, 0)

	if q == "" { // notes de l'étiquette, sans extraits
		for _, p := range fichiers {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			resultats = append(resultats, ResultatRecherche{Chemin: p, Nom: path.Base(p),
				Extraits: []Extrait{}, Modifie: s.dateModification(p)})
		}
		trierResultats(resultats, f.Tri)
		if len(resultats) > rechercheMaxResultats {
			resultats = resultats[:rechercheMaxResultats]
		}
		return resultats, nil
	}

	parNom := map[string]bool{}
	var tampon []byte
	// 1. Correspondances sur le nom.
	for _, p := range fichiers {
		if len(resultats) >= rechercheMaxResultats {
			break
		}
		tampon = normaliserDans(tampon[:0], []byte(path.Base(p)))
		if bytes.Contains(tampon, motif) {
			parNom[p] = true
			ex, err := s.extraits(ctx, p, motif)
			if err != nil {
				return nil, err
			}
			resultats = append(resultats, ResultatRecherche{Chemin: p, Nom: path.Base(p), Extraits: ex})
		}
	}
	// 2. Correspondances sur le contenu.
	for _, p := range fichiers {
		if len(resultats) >= rechercheMaxResultats {
			break
		}
		if parNom[p] {
			continue
		}
		ex, err := s.extraits(ctx, p, motif)
		if err != nil {
			return nil, err
		}
		if len(ex) > 0 {
			resultats = append(resultats, ResultatRecherche{Chemin: p, Nom: path.Base(p), Extraits: ex})
		}
	}
	for i := range resultats {
		resultats[i].Modifie = s.dateModification(resultats[i].Chemin)
	}
	trierResultats(resultats, f.Tri)
	return resultats, nil
}

// dateModification renvoie la date de modification du fichier (RFC 3339,
// UTC), ou "" s'il ne peut être examiné.
func (s *Service) dateModification(chemin string) string {
	info, err := s.inspecter(chemin)
	if err != nil || info == nil {
		return ""
	}
	return info.ModTime().UTC().Format(time.RFC3339)
}

// trierResultats trie sur place selon tri. TriPertinence (ou vide) garde
// l'ordre de découverte ; TriDate met les plus récents d'abord (dates
// inconnues à la fin) ; TriNom trie par nom sans casse ni accents. À égalité,
// l'ordre des chemins départage.
func trierResultats(r []ResultatRecherche, tri string) {
	switch tri {
	case TriDate:
		slices.SortStableFunc(r, func(a, b ResultatRecherche) int {
			// RFC 3339 en UTC, longueur fixe : l'ordre des chaînes est
			// l'ordre chronologique.
			if c := strings.Compare(b.Modifie, a.Modifie); c != 0 {
				return c
			}
			return strings.Compare(a.Chemin, b.Chemin)
		})
	case TriNom:
		slices.SortStableFunc(r, func(a, b ResultatRecherche) int {
			// Nom affiché, sans « .md » : « Test » avant « Test (conflit…) ».
			if c := comparerNoms(sansExtensionNote(a.Nom), sansExtensionNote(b.Nom)); c != 0 {
				return c
			}
			return strings.Compare(a.Chemin, b.Chemin)
		})
	}
}

// extraits renvoie au plus 3 lignes de la note contenant motif (déjà
// normalisé). Mémoire : le contenu, plus sa forme normalisée (au plus la même
// taille) pour le préfiltre, plus un tampon d'une ligne.
func (s *Service) extraits(ctx context.Context, chemin string, motif []byte) ([]Extrait, error) {
	out := make([]Extrait, 0)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !strings.HasSuffix(strings.ToLower(chemin), ".md") {
		return out, nil
	}
	info, err := s.inspecter(chemin)
	if err != nil || info == nil || info.IsDir() {
		return out, nil
	}
	contenu, _, err := s.lireBrut(chemin, info)
	if err != nil || !utf8.Valid(contenu) {
		return out, nil
	}
	// Préfiltre : le motif apparaît-il quelque part ?
	norm := normaliserDans(make([]byte, 0, len(contenu)), contenu)
	if !bytes.Contains(norm, motif) {
		return out, nil
	}
	// Les commentaires « %% … %% » sont masqués comme en lecture : ni leur
	// texte dans un extrait, ni une correspondance qui n'y figure que là.
	// Les fins de ligne sont conservées (numéros de ligne inchangés).
	if bytes.Contains(contenu, []byte("%%")) {
		contenu = liens.SansCommentaires(contenu)
	}
	contenu = bytes.TrimPrefix(contenu, []byte("\xef\xbb\xbf"))

	var tampon []byte
	for num, debut := 1, 0; debut <= len(contenu); num++ {
		if num%1024 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		fin := len(contenu)
		if k := bytes.IndexByte(contenu[debut:], '\n'); k >= 0 {
			fin = debut + k
		}
		ligne := contenu[debut:fin]
		debut = fin + 1
		tampon = normaliserDans(tampon[:0], ligne)
		k := bytes.Index(tampon, motif)
		if k < 0 {
			continue
		}
		a, b := positionsOrigine(ligne, k, k+len(motif))
		out = append(out, Extrait{Ligne: num, Texte: couper(ligne, a, b)})
		if len(out) >= rechercheMaxExtraits {
			break
		}
	}
	return out, nil
}

// positionsOrigine convertit une plage [debut, fin) d'octets de la forme
// normalisée en plage d'octets de la ligne d'origine (runes entières).
func positionsOrigine(ligne []byte, debut, fin int) (int, int) {
	a, b := -1, len(ligne)
	cumul := 0
	for i := 0; i < len(ligne); {
		r, t := utf8.DecodeRune(ligne[i:])
		l := longueurPliee(r)
		if a < 0 && l > 0 && cumul+l > debut {
			a = i
		}
		cumul += l
		i += t
		if a >= 0 && cumul >= fin {
			b = i
			break
		}
	}
	if a < 0 {
		a = 0
	}
	return a, b
}

// couper réduit la ligne à environ longueurExtrait caractères autour de la
// correspondance [a, b) (octets), sans copier toute la ligne.
func couper(ligne []byte, a, b int) string {
	ligne = bytes.TrimRight(ligne, "\r")
	b = min(b, len(ligne))
	a = min(a, b)
	if utf8.RuneCount(ligne) <= longueurExtrait {
		return strings.TrimSpace(string(ligne))
	}
	budget := max(0, longueurExtrait-utf8.RuneCount(ligne[a:b]))
	gauche := budget / 2
	droite := budget - gauche
	// Recul de « gauche » caractères, avance de « droite » caractères ; le
	// budget non utilisé d'un côté profite à l'autre.
	debut, n := a, 0
	for ; n < gauche && debut > 0; n++ {
		_, t := utf8.DecodeLastRune(ligne[:debut])
		debut -= t
	}
	droite += gauche - n
	fin, m := b, 0
	for ; m < droite && fin < len(ligne); m++ {
		_, t := utf8.DecodeRune(ligne[fin:])
		fin += t
	}
	for reste := droite - m; reste > 0 && debut > 0; reste-- {
		_, t := utf8.DecodeLastRune(ligne[:debut])
		debut -= t
	}
	texte := strings.TrimSpace(string(ligne[debut:fin]))
	if debut > 0 {
		texte = "…" + texte
	}
	if fin < len(ligne) {
		texte += "…"
	}
	return texte
}

// sansExtensionNote retire l'extension « .md » (toute casse) d'un nom de fichier.
func sansExtensionNote(nom string) string {
	if len(nom) > 3 && strings.EqualFold(nom[len(nom)-3:], ".md") {
		return nom[:len(nom)-3]
	}
	return nom
}
