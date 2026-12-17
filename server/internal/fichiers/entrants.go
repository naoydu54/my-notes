package fichiers

import (
	"context"
	"slices"
	"strings"
	"time"

	"notes-app/server/internal/liens"
)

// attenteAnalyse : délai maximal d'attente de l'analyse en cours (variable
// pour les tests).
var attenteAnalyse = attenteRecherche

// ErrOccupeAnalyse : une recherche de liens entrants est déjà en cours.
// Équivaut à ErrOccupe (errors.Is) : réponse 503 avec Retry-After.
var ErrOccupeAnalyse = &erreurOccupe{"Une recherche de liens est déjà en cours, réessayez dans un instant."}

type erreurOccupe struct{ message string }

func (e *erreurOccupe) Error() string { return e.message }
func (e *erreurOccupe) Unwrap() error { return ErrOccupe }

// LiensEntrants renvoie, triées par chemin, les notes .md qui contiennent au
// moins un lien ou une intégration ([[…]], ![[…]], [..](..) local) qui se
// résout vers chemin, avec le nombre de ces liens. Les règles d'analyse et de
// résolution sont celles du déplacement (liens.Analyser, liens.Resolveur).
//
// Pour un dossier, sont comptés les liens vers n'importe quel fichier qu'il
// contient ; les notes du dossier lui-même sont exclues (seuls les liens venus
// de l'extérieur sont « entrants »). Pour un fichier, la note elle-même est
// exclue. Les notes illisibles, non UTF-8 ou de plus de 10 Mio sont ignorées.
//
// Lecture seule : le dossier des notes est relu (sans verrou d'écriture ni
// mise à jour de l'index), puis les notes une à une. Une seule analyse
// s'exécute à la fois ; une autre attend au plus quelques secondes (sinon
// ErrOccupe).
func (s *Service) LiensEntrants(ctx context.Context, chemin string) ([]FichierModifie, error) {
	info, err := s.existant(chemin)
	if err != nil {
		return nil, err
	}
	minuteur := time.NewTimer(attenteAnalyse)
	defer minuteur.Stop()
	select {
	case s.analyse <- struct{}{}:
		defer func() { <-s.analyse }()
	case <-minuteur.C:
		return nil, ErrOccupeAnalyse
	case <-ctx.Done():
		return nil, ctx.Err()
	}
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

	dedans := func(p string) bool {
		return p == chemin || info.IsDir() && strings.HasPrefix(p, chemin+"/")
	}
	resolveur := liens.NouveauResolveur(fichiers)
	out := make([]FichierModifie, 0)
	err = s.parcourirNotes(ctx, fichiers, func(note string, contenu []byte, errLecture error) {
		if errLecture != nil || dedans(note) {
			return
		}
		if n := liens.Compter(contenu, note, resolveur, dedans); n > 0 {
			out = append(out, FichierModifie{Chemin: note, Liens: n})
		}
	})
	if err != nil {
		return nil, err
	}
	return out, nil // déjà trié : fichiers l'est
}
