package fichiers

import (
	"bytes"
	"context"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"

	"notes-app/server/internal/liens"
)

// Cases à cocher, étiquettes et tâches.

// MessageNoteChangee : conflit lorsqu'une ligne visée a changé.
const MessageNoteChangee = "La note a changé : rechargez-la."

// BasculerCase coche (cochee = true) ou décoche la case de la ligne numéro
// ligne (1 = première) de la note, si cette ligne est toujours exactement
// attendu (sans fin de ligne ni BOM ; sinon *ErreurConflit). Seul le caractère entre
// crochets change : tous les autres octets, fins de ligne comprises, restent
// identiques. Si la case est déjà dans l'état demandé, rien n'est écrit.
// Renvoie la version de la note après l'opération.
func (s *Service) BasculerCase(chemin string, ligne int, attendu string, cochee bool) (string, error) {
	if err := ValiderChemin(chemin); err != nil {
		return "", err
	}
	if !estNote(chemin) {
		return "", fmt.Errorf("%w (seules les notes .md ont des cases à cocher)", ErrDemandeInvalide)
	}
	s.ecriture.Lock()
	defer s.ecriture.Unlock()
	info, err := s.inspecter(chemin)
	if err != nil {
		return "", err
	}
	if info == nil {
		return "", ErrIntrouvable
	}
	if info.IsDir() {
		return "", ErrEstUnDossier
	}
	contenu, _, err := s.lireBrut(chemin, info)
	if err != nil {
		return "", err
	}
	version := Version(contenu)
	debut, fin, ok := bornesLigne(contenu, ligne)
	if !ok || string(contenu[debut:fin]) != attendu {
		return "", &ErreurConflit{VersionActuelle: version, Message: MessageNoteChangee}
	}
	pos, dejaCochee, ok := liens.PositionCase(attendu)
	if !ok || liens.LigneDansCode(contenu, ligne) {
		return "", fmt.Errorf("%w (cette ligne n'est pas une case à cocher, ou elle est dans un bloc de code)", ErrDemandeInvalide)
	}
	if dejaCochee == cochee {
		return version, nil
	}
	nouveau := bytes.Clone(contenu)
	if cochee {
		nouveau[debut+pos] = 'x'
	} else {
		nouveau[debut+pos] = ' '
	}
	s.sauverVersion(chemin, info, false)
	if err := s.ecrireAtomique(chemin, nouveau, info); err != nil {
		return "", err
	}
	s.invaliderEtiquettes()
	return Version(nouveau), nil
}

// bornesLigne renvoie les positions [debut, fin) de la ligne numéro n (à
// partir de 1), sans « \n » ni « \r » final, ni BOM UTF-8 initial.
func bornesLigne(s []byte, n int) (int, int, bool) {
	if n < 1 {
		return 0, 0, false
	}
	debut := 0
	if n == 1 && bytes.HasPrefix(s, []byte("\xef\xbb\xbf")) {
		debut = 3 // le BOM ne fait pas partie de la ligne (il est conservé)
	}
	for i := 1; i < n; i++ {
		k := bytes.IndexByte(s[debut:], '\n')
		if k < 0 {
			return 0, 0, false
		}
		debut += k + 1
	}
	fin := len(s)
	if k := bytes.IndexByte(s[debut:], '\n'); k >= 0 {
		fin = debut + k
	}
	if fin > debut && s[fin-1] == '\r' {
		fin--
	}
	return debut, fin, true
}

// --- Analyse de toutes les notes -------------------------------------------------

// prendreAnalyse réserve le droit de relire toutes les notes (une analyse à
// la fois ; attente bornée, sinon ErrOccupeAnalyse). Appeler la fonction
// renvoyée pour libérer.
func (s *Service) prendreAnalyse(ctx context.Context) (func(), error) {
	minuteur := time.NewTimer(attenteAnalyse)
	defer minuteur.Stop()
	select {
	case s.analyse <- struct{}{}:
		return func() { <-s.analyse }, nil
	case <-minuteur.C:
		return nil, ErrOccupeAnalyse
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// fichiersSurDisque relit le dossier des notes (sans toucher à l'index) et
// renvoie la liste triée des fichiers.
func (s *Service) fichiersSurDisque() ([]string, error) {
	entrees, err := s.parcourir(false)
	if err != nil {
		return nil, err
	}
	fichiers := make([]string, 0, len(entrees))
	for p, dossier := range entrees {
		if !dossier {
			fichiers = append(fichiers, p)
		}
	}
	slices.Sort(fichiers)
	return fichiers, nil
}

// --- Tâches -------------------------------------------------------------------------

const (
	// MaxTaches : nombre maximal de tâches renvoyées.
	MaxTaches = 3000
	// volumeMaxTaches : volume total approximatif (textes et chemins) des
	// tâches renvoyées, pour borner la réponse.
	volumeMaxTaches = 2 << 20
)

// Tache : case à cocher d'une note.
type Tache struct {
	Chemin string `json:"chemin"`
	Ligne  int    `json:"ligne"`
	Texte  string `json:"texte"`
	Cochee bool   `json:"cochee"`
}

// Taches renvoie les cases à cocher de toutes les notes (hors blocs de code et
// frontmatter), par chemin puis par ligne, MaxTaches au plus et environ 2 Mio
// au total (tronque = true si une limite est atteinte). Lecture seule.
func (s *Service) Taches(ctx context.Context) ([]Tache, bool, error) {
	liberer, err := s.prendreAnalyse(ctx)
	if err != nil {
		return nil, false, err
	}
	defer liberer()
	fichiers, err := s.fichiersSurDisque()
	if err != nil {
		return nil, false, err
	}
	out := make([]Tache, 0)
	tronque := false
	volume := 0
	err = s.parcourirNotes(ctx, fichiers, func(note string, contenu []byte, errLecture error) {
		if errLecture != nil || tronque {
			return
		}
		ts, t := liens.Taches(contenu, MaxTaches-len(out)+1)
		for _, x := range ts {
			volume += len(x.Texte) + len(note) + 64
			if len(out) >= MaxTaches || volume > volumeMaxTaches {
				tronque = true
				return
			}
			out = append(out, Tache{Chemin: note, Ligne: x.Ligne, Texte: x.Texte, Cochee: x.Cochee})
		}
		tronque = tronque || t
	})
	if err != nil {
		return nil, false, err
	}
	return out, tronque, nil
}

// --- Étiquettes ---------------------------------------------------------------------

// dureeIndexEtiquettes : au-delà, l'index est recalculé même sans écriture
// par l'application (notes modifiées par la synchronisation du NAS…).
const dureeIndexEtiquettes = time.Minute

// indexEtiquettes : clé (minuscules, NFC) → étiquette. Ne contient que des
// chemins, jamais de contenu.
type indexEtiquettes struct {
	parCle  map[string]*entreeEtiquette
	calcule time.Time
}

type entreeEtiquette struct {
	nom     string   // première forme rencontrée
	chemins []string // triés, sans doublon
}

// Etiquette : nom et nombre de notes qui la portent.
type Etiquette struct {
	Nom    string `json:"nom"`
	Nombre int    `json:"nombre"`
}

// NoteEtiquetee : note portant une étiquette.
type NoteEtiquetee struct {
	Chemin string `json:"chemin"`
	Nom    string `json:"nom"`
}

func cleEtiquette(nom string) string { return norm.NFC.String(strings.ToLower(nom)) }

// invaliderEtiquettes oublie l'index des étiquettes (après une écriture).
func (s *Service) invaliderEtiquettes() {
	s.etiquettesMu.Lock()
	s.etiquettes = nil
	s.etiquettesGen++
	s.etiquettesMu.Unlock()
}

// indexDesEtiquettes renvoie l'index en cache, ou le calcule.
func (s *Service) indexDesEtiquettes(ctx context.Context) (*indexEtiquettes, error) {
	s.etiquettesMu.Lock()
	idx, gen := s.etiquettes, s.etiquettesGen
	s.etiquettesMu.Unlock()
	if idx != nil && s.maintenant().Sub(idx.calcule) < dureeIndexEtiquettes {
		return idx, nil
	}
	liberer, err := s.prendreAnalyse(ctx)
	if err != nil {
		return nil, err
	}
	defer liberer()
	fichiers, err := s.fichiersSurDisque()
	if err != nil {
		return nil, err
	}
	idx = &indexEtiquettes{parCle: map[string]*entreeEtiquette{}, calcule: s.maintenant()}
	err = s.parcourirNotes(ctx, fichiers, func(note string, contenu []byte, errLecture error) {
		if errLecture != nil {
			return
		}
		for _, e := range liens.Etiquettes(contenu) {
			c := cleEtiquette(e)
			en := idx.parCle[c]
			if en == nil {
				en = &entreeEtiquette{nom: e}
				idx.parCle[c] = en
			}
			if n := len(en.chemins); n == 0 || en.chemins[n-1] != note {
				en.chemins = append(en.chemins, note)
			}
		}
	})
	if err != nil {
		return nil, err
	}
	s.etiquettesMu.Lock()
	if s.etiquettesGen == gen { // aucune écriture pendant le calcul
		s.etiquettes = idx
	}
	s.etiquettesMu.Unlock()
	return idx, nil
}

// Etiquettes renvoie toutes les étiquettes (sans distinction de casse), avec
// le nombre de notes qui les portent, triées par nom.
func (s *Service) Etiquettes(ctx context.Context) ([]Etiquette, error) {
	idx, err := s.indexDesEtiquettes(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Etiquette, 0, len(idx.parCle))
	for _, e := range idx.parCle {
		out = append(out, Etiquette{Nom: e.nom, Nombre: len(e.chemins)})
	}
	slices.SortFunc(out, func(a, b Etiquette) int {
		if c := comparerNoms(a.Nom, b.Nom); c != 0 {
			return c
		}
		return strings.Compare(a.Nom, b.Nom)
	})
	return out, nil
}

// NotesEtiquetees renvoie les notes qui portent l'étiquette nom (« # »
// facultatif, sans distinction de casse) ou une de ses sous-étiquettes
// (« projet » inclut « projet/x »), triées par chemin.
func (s *Service) NotesEtiquetees(ctx context.Context, nom string) ([]NoteEtiquetee, error) {
	vus, err := s.cheminsEtiquette(ctx, nom)
	if err != nil {
		return nil, err
	}
	out := make([]NoteEtiquetee, 0, len(vus))
	for p := range vus {
		out = append(out, NoteEtiquetee{Chemin: p, Nom: strings.TrimSuffix(path.Base(p), path.Ext(p))})
	}
	slices.SortFunc(out, func(a, b NoteEtiquetee) int { return strings.Compare(a.Chemin, b.Chemin) })
	return out, nil
}

// cheminsEtiquette renvoie l'ensemble des notes qui portent l'étiquette nom
// (« # » facultatif, sans distinction de casse) ou une de ses
// sous-étiquettes, d'après l'index des étiquettes.
func (s *Service) cheminsEtiquette(ctx context.Context, nom string) (map[string]bool, error) {
	nom = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(nom), "#"), "/")
	if nom == "" || len(nom) > 1024 {
		return nil, fmt.Errorf("%w (étiquette manquante)", ErrDemandeInvalide)
	}
	idx, err := s.indexDesEtiquettes(ctx)
	if err != nil {
		return nil, err
	}
	c := cleEtiquette(nom)
	vus := map[string]bool{}
	for k, e := range idx.parCle {
		if k == c || strings.HasPrefix(k, c+"/") {
			for _, p := range e.chemins {
				vus[p] = true
			}
		}
	}
	return vus, nil
}
