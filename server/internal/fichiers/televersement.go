package fichiers

import (
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"
	"time"
)

// maxDoublons : nombre maximal de suffixes « (n) » essayés pour un nom déjà pris.
const maxDoublons = 10000

// Televerser enregistre le contenu de src sous le nom nom (un seul composant)
// dans dossier ("" = racine), créé au besoin, et renvoie le chemin obtenu.
//
// Le nom et les dossiers à créer sont validés comme une création
// (ValiderChemin, ValiderNouveauNom). Si le nom est déjà pris, un suffixe
// « (2) », « (3) »… est inséré avant l'extension. Rien n'est jamais écrasé :
// le contenu est d'abord écrit dans un fichier temporaire caché du dossier
// (hors du verrou d'écriture, la réception pouvant être longue), puis renommé
// sans écrasement. En cas d'erreur de lecture de src (client parti, taille
// dépassée), le temporaire est supprimé et l'erreur de src est renvoyée telle
// quelle.
func (s *Service) Televerser(dossier, nom string, src io.Reader) (string, error) {
	if strings.Contains(nom, "/") {
		return "", invalide("le nom ne doit pas contenir « / »")
	}
	if err := ValiderChemin(joindre(dossier, nom)); err != nil {
		return "", err
	}
	if err := ValiderNouveauNom(nom); err != nil {
		return "", err
	}

	// 1. Dossier de destination (sous verrou, bref).
	s.ecriture.Lock()
	err := s.preparerDossier(dossier)
	s.ecriture.Unlock()
	if err != nil {
		return "", err
	}

	// 2. Réception dans un temporaire (hors verrou).
	dossierTmp := dossier
	if dossierTmp == "" {
		dossierTmp = "."
	}
	tmp, err := creerTemporaire(s.racine, dossierTmp, src, nil, time.Time{})
	if err != nil {
		return "", err
	}
	garde := false
	defer func() {
		if !garde {
			_ = s.racine.Remove(tmp)
		}
	}()

	// 3. Choix d'un nom libre et renommage sans écrasement (sous verrou).
	s.ecriture.Lock()
	defer s.ecriture.Unlock()
	ext := path.Ext(nom)
	base := strings.TrimSuffix(nom, ext)
	for i := 1; i <= maxDoublons; i++ {
		candidat := nom
		if i > 1 {
			candidat = fmt.Sprintf("%s (%d)%s", base, i, ext)
		}
		chemin := joindre(dossier, candidat)
		if err := ValiderChemin(chemin); err != nil {
			return "", err // nom devenu trop long avec le suffixe
		}
		info, err := s.inspecter(chemin)
		switch {
		case errors.Is(err, ErrNonPrisEnCharge):
			continue // lien symbolique ou fichier spécial : nom occupé
		case err != nil:
			return "", err
		case info != nil:
			continue
		}
		err = RenommerSansEcraser(s.racine, tmp, chemin, false)
		if errors.Is(err, ErrExisteDeja) {
			continue // apparu entre-temps (synchronisation du NAS…)
		}
		if err != nil {
			return "", err
		}
		garde = true
		SynchroniserDossier(s.racine, dossierTmp)
		s.apresEcriturePartages(chemin, nil) // création : un ancien partage de ce chemin est oublié
		s.ajouterIndex(chemin, false)
		return chemin, nil
	}
	return "", ErrExisteDeja
}

// preparerDossier vérifie que dossier ("" = racine) est un dossier, ou le
// crée (avec ses parents) s'il n'existe pas, après validation des nouveaux
// noms. À appeler avec s.ecriture verrouillé.
func (s *Service) preparerDossier(dossier string) error {
	if dossier == "" {
		return nil
	}
	info, err := s.inspecter(dossier)
	if err != nil {
		return err
	}
	if info != nil {
		if !info.IsDir() {
			return invalide("la destination n'est pas un dossier")
		}
		return nil
	}
	if err := s.validerNouveauxNoms(dossier); err != nil {
		return err
	}
	if err := s.racine.MkdirAll(dossier, permDossier); err != nil {
		return err
	}
	s.ajouterIndex(dossier, true)
	return nil
}

// Fichiers relit le dossier des notes et renvoie la liste triée des chemins
// de tous les fichiers visibles (ni dossiers, ni éléments cachés, ni liens
// symboliques). Lecture seule : ni verrou d'écriture, ni mise à jour de
// l'index, pour qu'une liste demandée souvent ne bloque jamais les écritures.
func (s *Service) Fichiers() ([]string, error) {
	entrees, err := s.parcourir(false)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(entrees))
	for p, dossier := range entrees {
		if !dossier {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out, nil
}

// joindre assemble un dossier ("" = racine) et un nom.
func joindre(dossier, nom string) string {
	if dossier == "" {
		return nom
	}
	return dossier + "/" + nom
}
