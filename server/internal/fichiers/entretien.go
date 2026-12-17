package fichiers

import (
	"context"
	"encoding/json"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Entretien périodique de l'historique : quota global et dossiers orphelins.

var (
	// quotaHistorique : taille totale maximale des versions conservées, toutes
	// notes confondues ; au-delà, les plus anciennes sont supprimées.
	quotaHistorique int64 = 500 << 20
	// intervalleEntretien : délai entre deux entretiens.
	intervalleEntretien = 24 * time.Hour
)

// ageOrphelin : un historique dont la note n'existe plus (ni à sa place ni
// dans la corbeille) est supprimé quand sa dernière version a cet âge.
const ageOrphelin = 90 * 24 * time.Hour

var motifIDHistorique = regexp.MustCompile(`^[0-9a-f]{32}$`)

// versionConnue : version relevée par l'entretien (peu de mémoire par version).
type versionConnue struct {
	dossier int32 // indice dans la liste des dossiers
	date    int64 // Unix, millisecondes
	taille  int64
	id      string
}

// BilanEntretien : résultat d'un entretien de l'historique.
type BilanEntretien struct {
	VersionsSupprimees int
	DossiersOrphelins  int
	Taille             int64 // taille totale restante des versions
}

// EntretenirHistorique supprime les historiques orphelins de plus de 90 jours
// et, si le total dépasse le quota (500 Mo), les versions les plus anciennes,
// toutes notes confondues. Seuls les fichiers internes de l'historique sont
// touchés, jamais une note. Le relevé se fait sans verrou ; les suppressions
// sous le verrou d'écriture.
func (s *Service) EntretenirHistorique(ctx context.Context) (BilanEntretien, error) {
	var bilan BilanEntretien
	info, err := s.inspecter(dossierHistorique)
	if err != nil || info == nil {
		return bilan, err
	}
	if !info.IsDir() {
		return bilan, ErrNonPrisEnCharge
	}
	entrees, err := fs.ReadDir(s.racine.FS(), dossierHistorique)
	if err != nil {
		return bilan, err
	}
	now := s.maintenant()
	var dossiers []string
	var versions []versionConnue
	var orphelins []int32        // indices des dossiers candidats
	var notesOrphelines []string // chemin de leur note
	for _, e := range entrees {
		if err := ctx.Err(); err != nil {
			return bilan, err
		}
		if !e.IsDir() || !motifIDHistorique.MatchString(e.Name()) {
			continue
		}
		d := dossierHistorique + "/" + e.Name()
		fichiers, err := fs.ReadDir(s.racine.FS(), d)
		if err != nil {
			continue
		}
		var derniere int64
		var vs []versionConnue
		for _, f := range fichiers {
			id, ok := strings.CutSuffix(f.Name(), ".md")
			if !ok || !f.Type().IsRegular() {
				continue
			}
			t, ok := dateVersion(id)
			if !ok {
				continue
			}
			fi, err := f.Info()
			if err != nil {
				continue
			}
			ms := t.UnixMilli()
			derniere = max(derniere, ms)
			vs = append(vs, versionConnue{dossier: int32(len(dossiers)), date: ms, taille: fi.Size(), id: id})
		}
		if now.Sub(time.UnixMilli(derniere)) > ageOrphelin {
			if chemin, absente := s.noteAbsente(d); absente {
				orphelins = append(orphelins, int32(len(dossiers)))
				notesOrphelines = append(notesOrphelines, chemin)
			}
		}
		dossiers = append(dossiers, d)
		versions = append(versions, vs...)
	}

	// Les notes dans la corbeille gardent leur historique.
	if len(orphelins) > 0 {
		origines := map[string]bool{}
		if corbeille, err := s.ListerCorbeille(); err == nil {
			for _, e := range corbeille {
				origines[e.Origine] = true
			}
		} else {
			orphelins = nil // dans le doute, on ne supprime rien
		}
		k := 0
		for i, d := range orphelins {
			if notesOrphelines[i] == "" || !origines[notesOrphelines[i]] {
				orphelins[k], notesOrphelines[k] = d, notesOrphelines[i]
				k++
			}
		}
		orphelins, notesOrphelines = orphelins[:k], notesOrphelines[:k]
	}

	s.ecriture.Lock()
	defer s.ecriture.Unlock()
	supprime := make([]bool, len(dossiers))
	for _, i := range orphelins {
		d := dossiers[i]
		// La note a pu réapparaître entre-temps.
		if _, absente := s.noteAbsente(d); !absente {
			continue
		}
		if err := s.racine.RemoveAll(d); err != nil {
			s.journal.Warn("historique orphelin non supprimé", "erreur", err)
			continue
		}
		supprime[i] = true
		bilan.DossiersOrphelins++
	}

	k := 0
	for _, v := range versions {
		if !supprime[v.dossier] {
			versions[k] = v
			k++
			bilan.Taille += v.taille
		}
	}
	versions = versions[:k]
	if bilan.Taille > quotaHistorique {
		slices.SortFunc(versions, func(a, b versionConnue) int { return int(a.date - b.date) })
		for _, v := range versions {
			if bilan.Taille <= quotaHistorique {
				break
			}
			if err := s.racine.Remove(dossiers[v.dossier] + "/" + v.id + ".md"); err != nil {
				continue
			}
			bilan.Taille -= v.taille
			bilan.VersionsSupprimees++
		}
	}
	return bilan, nil
}

// noteAbsente lit le chemin de la note d'un dossier d'historique (note.json)
// et indique si elle n'existe plus. note.json illisible : chemin "" et
// absente.
func (s *Service) noteAbsente(dossier string) (string, bool) {
	brut, info, err := s.lireInterne(dossier+"/"+fichierNoteJSON, tailleMaxNoteJSON)
	var n struct {
		Chemin string `json:"chemin"`
	}
	if err != nil || info == nil || json.Unmarshal(brut, &n) != nil || ValiderChemin(n.Chemin) != nil {
		return "", true
	}
	infoNote, err := s.inspecter(n.Chemin)
	if err != nil {
		return n.Chemin, false // dans le doute, conservé
	}
	return n.Chemin, infoNote == nil
}

// DemarrerEntretien lance l'entretien de l'historique tout de suite puis
// toutes les 24 h, jusqu'à l'annulation de ctx.
func (s *Service) DemarrerEntretien(ctx context.Context) {
	go func() {
		minuteur := time.NewTimer(0)
		defer minuteur.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-minuteur.C:
			}
			bilan, err := s.EntretenirHistorique(ctx)
			switch {
			case err != nil && ctx.Err() == nil:
				s.journal.Warn("entretien de l'historique impossible", "erreur", err)
			case bilan.VersionsSupprimees > 0 || bilan.DossiersOrphelins > 0:
				s.journal.Info("entretien de l'historique", "versions_supprimees", bilan.VersionsSupprimees,
					"historiques_orphelins", bilan.DossiersOrphelins, "taille", bilan.Taille)
			}
			minuteur.Reset(intervalleEntretien)
		}
	}()
}
