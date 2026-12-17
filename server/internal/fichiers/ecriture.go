package fichiers

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"notes-app/server/internal/liens"
)

const (
	permFichier = 0o644
	permDossier = 0o755
	// prefixeTemporaire : fichiers temporaires cachés (ignorés par
	// l'arborescence, supprimés au démarrage s'ils ont été abandonnés).
	prefixeTemporaire = ".notes-ecriture-"
)

// Ecrire enregistre contenu dans chemin, octet pour octet.
//
// versionAttendue = "" : création ; ErrExisteDeja si le fichier existe.
// Sinon : ErrIntrouvable si le fichier a disparu, *ErreurConflit si son
// empreinte sur disque diffère. Les dossiers parents manquants sont créés.
// Si le contenu est identique à celui du disque, rien n'est écrit.
func (s *Service) Ecrire(chemin string, contenu []byte, versionAttendue string) (string, error) {
	if err := ValiderChemin(chemin); err != nil {
		return "", err
	}
	if len(contenu) > TailleMaxNote {
		return "", ErrTropGros
	}
	s.ecriture.Lock()
	defer s.ecriture.Unlock()

	info, err := s.inspecter(chemin)
	if err != nil {
		return "", err
	}
	nouvelle := Version(contenu)
	if versionAttendue == "" {
		if info != nil {
			return "", ErrExisteDeja
		}
		if err := s.validerNouveauxNoms(chemin); err != nil {
			return "", err
		}
		if err := s.verifierFormeUnicode(chemin, ""); err != nil {
			return "", err
		}
	} else {
		if info == nil {
			return "", ErrIntrouvable
		}
		if info.IsDir() {
			return "", ErrEstUnDossier
		}
		actuelle, err := s.versionSurDisque(chemin, info)
		if err != nil {
			return "", err
		}
		if actuelle != versionAttendue {
			return "", &ErreurConflit{VersionActuelle: actuelle}
		}
		if actuelle == nouvelle {
			return nouvelle, nil // rien n'a changé : on ne réécrit pas
		}
		s.sauverVersion(chemin, info, false)
	}

	if dossier := path.Dir(chemin); dossier != "." {
		if err := s.racine.MkdirAll(dossier, permDossier); err != nil {
			return "", err
		}
	}
	if err := s.ecrireAtomique(chemin, contenu, info); err != nil {
		return "", err
	}
	s.ajouterIndex(chemin, false)
	s.invaliderEtiquettes()
	return nouvelle, nil
}

// ecrireAtomique écrit contenu dans chemin de façon atomique (voir
// EcrireAtomique), puis tient les partages de la note à jour (voir
// apresEcriturePartages). À appeler avec s.ecriture verrouillé.
func (s *Service) ecrireAtomique(chemin string, contenu []byte, ancien fs.FileInfo) error {
	if err := EcrireAtomique(s.racine, chemin, bytes.NewReader(contenu), ancien, time.Time{}); err != nil {
		return err
	}
	s.apresEcriturePartages(chemin, ancien)
	return nil
}

// EcrireAtomique copie src dans chemin (relatif à racine) : écriture dans un
// fichier temporaire caché du même dossier, synchronisation sur disque, puis
// renommage sur chemin. Le dossier parent doit exister.
//
// Pour une création (ancien == nil), le renommage n'écrase jamais un fichier
// apparu entre-temps (ErrExisteDeja). Sinon le fichier est remplacé et ses
// droits (et si possible son propriétaire) sont conservés. Si dateModif n'est
// pas nulle, elle est appliquée au fichier avant le renommage. Le temporaire
// est supprimé en cas d'échec : chemin n'est jamais laissé à moitié écrit.
func EcrireAtomique(racine *os.Root, chemin string, src io.Reader, ancien fs.FileInfo, dateModif time.Time) error {
	perm := fs.FileMode(permFichier)
	if ancien != nil {
		perm = ancien.Mode().Perm()
	}
	return ecrireAtomiqueDroits(racine, chemin, src, ancien, dateModif, perm)
}

// ecrireAtomiqueDroits : comme EcrireAtomique, avec des droits imposés (par
// exemple 0600 pour les fichiers internes sensibles).
func ecrireAtomiqueDroits(racine *os.Root, chemin string, src io.Reader, ancien fs.FileInfo, dateModif time.Time, perm fs.FileMode) (err error) {
	tmp, err := creerTemporaireDroits(racine, path.Dir(chemin), src, ancien, dateModif, perm)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = racine.Remove(tmp)
		}
	}()
	if ancien == nil {
		err = RenommerSansEcraser(racine, tmp, chemin, false)
	} else {
		err = racine.Rename(tmp, chemin)
	}
	if err != nil {
		return err
	}
	SynchroniserDossier(racine, path.Dir(chemin))
	return nil
}

// creerTemporaire copie src dans un nouveau fichier temporaire caché du
// dossier donné (qui doit exister), le synchronise sur disque, lui donne ses
// droits (ceux d'ancien s'il est fourni) et, si dateModif n'est pas nulle, sa
// date de modification. Renvoie son chemin ; en cas d'échec, rien ne reste.
func creerTemporaire(racine *os.Root, dossier string, src io.Reader, ancien fs.FileInfo, dateModif time.Time) (string, error) {
	perm := fs.FileMode(permFichier)
	if ancien != nil {
		perm = ancien.Mode().Perm()
	}
	return creerTemporaireDroits(racine, dossier, src, ancien, dateModif, perm)
}

// creerTemporaireDroits : comme creerTemporaire, avec des droits imposés.
func creerTemporaireDroits(racine *os.Root, dossier string, src io.Reader, ancien fs.FileInfo, dateModif time.Time, perm fs.FileMode) (string, error) {
	alea := make([]byte, 12)
	if _, err := rand.Read(alea); err != nil {
		return "", err
	}
	tmp := path.Join(dossier, prefixeTemporaire+hex.EncodeToString(alea)+".tmp")

	f, err := racine.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return "", err
	}
	ferme, reussi := false, false
	defer func() {
		if !ferme {
			f.Close()
		}
		if !reussi {
			_ = racine.Remove(tmp)
		}
	}()
	if _, err := io.Copy(f, src); err != nil {
		return "", err
	}
	if err := f.Sync(); err != nil {
		return "", err
	}
	if ancien != nil {
		conserverProprietaire(racine, f, tmp, ancien)
	}
	ferme = true
	if err := f.Close(); err != nil {
		return "", err
	}
	// Les droits demandés à la création sont réduits par l'umask : on les rétablit.
	if err := racine.Chmod(tmp, perm); err != nil {
		return "", err
	}
	if !dateModif.IsZero() {
		if err := racine.Chtimes(tmp, dateModif, dateModif); err != nil {
			return "", err
		}
	}
	reussi = true
	return tmp, nil
}

// EstTemporaire reconnaît un fichier temporaire d'écriture (créé par
// EcrireAtomique) d'après son nom.
func EstTemporaire(nom string) bool { return estTemporaire(nom) }

// renommerSansEcraser : voir RenommerSansEcraser.
func (s *Service) renommerSansEcraser(de, vers string, dossier bool) error {
	return RenommerSansEcraser(s.racine, de, vers, dossier)
}

// RenommerSansEcraser renomme de en vers (relatifs à racine) sans jamais
// écraser un élément existant (un processus extérieur, comme la
// synchronisation du NAS, a pu le créer depuis la vérification). Pour un
// fichier : lien physique (échoue si vers existe) puis suppression de
// l'ancien nom. Si le système de fichiers ne gère pas les liens physiques, et
// pour un dossier : nouvelle vérification juste avant le renommage.
func RenommerSansEcraser(racine *os.Root, de, vers string, dossier bool) error {
	if !dossier {
		err := racine.Link(de, vers)
		if err == nil {
			if err := racine.Remove(de); err != nil {
				_ = racine.Remove(vers) // même fichier : on revient à l'état initial
				return err
			}
			return nil
		}
		if errors.Is(err, fs.ErrExist) {
			return ErrExisteDeja
		}
		// Liens physiques non pris en charge (EPERM, ENOTSUP…) : repli.
	}
	if _, err := racine.Lstat(vers); err == nil {
		return ErrExisteDeja
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return racine.Rename(de, vers)
}

// validerNouveauxNoms applique ValiderNouveauNom aux composants de chemin qui
// n'existent pas encore (ceux que l'opération va créer).
func (s *Service) validerNouveauxNoms(chemin string) error {
	comps := strings.Split(chemin, "/")
	for i := range comps {
		if _, err := s.racine.Lstat(strings.Join(comps[:i+1], "/")); err == nil {
			continue
		}
		for _, c := range comps[i:] {
			if err := ValiderNouveauNom(c); err != nil {
				return err
			}
		}
		return nil
	}
	return nil
}

// synchroniserDossier force l'écriture du renommage sur disque (au mieux).
func (s *Service) synchroniserDossier(dossier string) { SynchroniserDossier(s.racine, dossier) }

// SynchroniserDossier force l'écriture sur disque des entrées du dossier
// (au mieux : une erreur est ignorée).
func SynchroniserDossier(racine *os.Root, dossier string) {
	if d, err := racine.Open(dossier); err == nil {
		_ = d.Sync()
		d.Close()
	}
}

// CreerDossier crée un dossier (et ses parents manquants).
func (s *Service) CreerDossier(chemin string) error {
	if err := ValiderChemin(chemin); err != nil {
		return err
	}
	s.ecriture.Lock()
	defer s.ecriture.Unlock()
	info, err := s.inspecter(chemin)
	if err != nil {
		return err
	}
	if info != nil {
		return ErrExisteDeja
	}
	if err := s.validerNouveauxNoms(chemin); err != nil {
		return err
	}
	if err := s.verifierFormeUnicode(chemin, ""); err != nil {
		return err
	}
	if err := s.racine.MkdirAll(chemin, permDossier); err != nil {
		return err
	}
	s.ajouterIndex(chemin, true)
	return nil
}

// --- Déplacement --------------------------------------------------------------

// FichierModifie : note dont des liens ont été (ou seraient) mis à jour.
type FichierModifie struct {
	Chemin string `json:"chemin"`
	Liens  int    `json:"liens"`
}

// ResultatDeplacement décrit l'effet (prévu ou réel) d'un déplacement.
type ResultatDeplacement struct {
	// Notes dont les liens ont été (ou seraient) mis à jour.
	FichiersModifies []FichierModifie
	// Notes qui contiennent des liens à mettre à jour mais qui sont laissées
	// intactes (réécriture incertaine, note modifiée pendant l'opération,
	// erreur d'écriture).
	Echecs []string
	// Notes .md non analysées (plus de 10 Mio, non UTF-8 ou illisibles) :
	// leurs liens éventuels ne sont pas mis à jour.
	NonAnalysees []string
}

// majPrevue : note à réécrire, avec l'empreinte lue au moment du calcul.
type majPrevue struct {
	chemin  string // avant déplacement
	version string
	liens   int
}

// Deplacer renomme ou déplace un fichier ou un dossier de « de » vers « vers »
// (ErrExisteDeja si « vers » existe ; les dossiers parents sont créés ; les
// nouveaux noms sont soumis à ValiderNouveauNom).
//
// Avec majLiens, les liens des notes qui désignaient un fichier déplacé sont
// réécrits (seule la cible change ; voir liens.MettreAJour), chaque note de
// façon atomique. Le calcul (lecture et analyse de toutes les notes) se fait
// hors du verrou d'écriture et s'interrompt si ctx est annulé ; chaque note
// est relue et son empreinte revérifiée avant d'être réécrite.
//
// Avec simulation, rien n'est écrit : le résultat liste les notes qui seraient
// modifiées, sous leur chemin actuel. Sinon, les chemins renvoyés sont ceux
// d'après le déplacement.
func (s *Service) Deplacer(ctx context.Context, de, vers string, majLiens, simulation bool) (ResultatDeplacement, error) {
	var res ResultatDeplacement
	if err := ValiderChemin(vers); err != nil {
		return res, err
	}

	// 1. Vérifications et index à jour (sous verrou, bref).
	s.ecriture.Lock()
	infoDe, err := s.verifierDeplacement(de, vers)
	if err == nil {
		err = s.reconstruire(false)
	}
	fichiers := s.fichiersIndexes()
	s.ecriture.Unlock()
	if err != nil {
		return res, err
	}

	nouveauChemin := func(p string) string {
		if p == de {
			return vers
		}
		if infoDe.IsDir() && strings.HasPrefix(p, de+"/") {
			return vers + p[len(de):]
		}
		return p
	}

	// 2. Calcul des mises à jour de liens (hors verrou).
	var prevues []majPrevue
	var avant, apres *liens.Resolveur
	if majLiens {
		apresListe := make([]string, len(fichiers))
		for i, f := range fichiers {
			apresListe[i] = nouveauChemin(f)
		}
		avant, apres = liens.NouveauResolveur(fichiers), liens.NouveauResolveur(apresListe)
		err := s.parcourirNotes(ctx, fichiers, func(note string, contenu []byte, errLecture error) {
			nom := note
			if !simulation {
				nom = nouveauChemin(note)
			}
			if errLecture != nil {
				res.NonAnalysees = append(res.NonAnalysees, nom)
				return
			}
			_, n, err := liens.MettreAJour(contenu, note, nouveauChemin(note), avant, apres, nouveauChemin)
			switch {
			case err != nil:
				res.Echecs = append(res.Echecs, nom)
			case n > 0:
				prevues = append(prevues, majPrevue{chemin: note, version: Version(contenu), liens: n})
			}
		})
		if err != nil {
			return ResultatDeplacement{}, err
		}
	}
	res.FichiersModifies = make([]FichierModifie, 0, len(prevues))
	if simulation {
		for _, m := range prevues {
			res.FichiersModifies = append(res.FichiersModifies, FichierModifie{Chemin: m.chemin, Liens: m.liens})
		}
		return res, nil
	}
	if err := ctx.Err(); err != nil {
		return ResultatDeplacement{}, err
	}

	// 3. Déplacement et réécritures (sous verrou ; plus d'interruption).
	s.ecriture.Lock()
	defer s.ecriture.Unlock()
	infoDe2, err := s.verifierDeplacement(de, vers)
	if err != nil {
		return ResultatDeplacement{}, err
	}
	if !os.SameFile(infoDe, infoDe2) {
		return ResultatDeplacement{}, ErrIntrouvable // remplacé entre-temps
	}
	if dossier := path.Dir(vers); dossier != "." {
		if err := s.racine.MkdirAll(dossier, permDossier); err != nil {
			return ResultatDeplacement{}, err
		}
	}
	if err := s.renommerSansEcraser(de, vers, infoDe.IsDir()); err != nil {
		return ResultatDeplacement{}, err
	}
	s.synchroniserDossier(path.Dir(vers))
	s.suivrePreferences(de, vers)
	s.suivreHistorique(fichiers, nouveauChemin)
	s.suivrePartages(de, vers)
	defer s.invaliderEtiquettes()

	for _, m := range prevues {
		p := nouveauChemin(m.chemin)
		if err := s.reecrireLiens(p, m, avant, apres, nouveauChemin); err != nil {
			s.journal.Warn("mise à jour des liens impossible", "chemin", p, "erreur", err)
			res.Echecs = append(res.Echecs, p)
			continue
		}
		res.FichiersModifies = append(res.FichiersModifies, FichierModifie{Chemin: p, Liens: m.liens})
	}
	if err := s.reconstruire(false); err != nil {
		return res, err
	}
	return res, nil
}

// verifierDeplacement : « de » existe, « vers » est libre et acceptable.
func (s *Service) verifierDeplacement(de, vers string) (fs.FileInfo, error) {
	infoDe, err := s.existant(de)
	if err != nil {
		return nil, err
	}
	infoVers, err := s.inspecter(vers)
	if err != nil {
		return nil, err
	}
	if infoVers != nil {
		return nil, ErrExisteDeja
	}
	if infoDe.IsDir() && strings.HasPrefix(vers, de+"/") {
		return nil, invalide("un dossier ne peut pas être déplacé dans lui-même")
	}
	if err := s.validerNouveauxNoms(vers); err != nil {
		return nil, err
	}
	if err := s.verifierFormeUnicode(vers, de); err != nil {
		return nil, err
	}
	return infoDe, nil
}

// verifierFormeUnicode refuse de créer chemin si un élément existant (ou l'un
// de ses dossiers parents) ne s'en distingue que par la normalisation Unicode
// (« é » composé ou « e » + accent) : deux notes au nom identique à l'écran,
// et des liens ambigus. ignore (facultatif) : élément en cours de
// déplacement, qui peut changer de forme lui-même (ses descendants aussi).
func (s *Service) verifierFormeUnicode(chemin, ignore string) error {
	e, ok := s.FormeExistante(chemin)
	if !ok || (ignore != "" && (e == ignore || strings.HasPrefix(e, ignore+"/"))) {
		return nil
	}
	return fmt.Errorf("%w (%s)", ErrExisteDeja, PrecisionFormeUnicode)
}

// parcourirNotes lit une à une les notes .md de fichiers (jamais toutes en
// mémoire) et appelle fn pour chacune, avec son contenu ou l'erreur de
// lecture (note de plus de 10 Mio, non UTF-8, illisible). S'interrompt et
// renvoie l'erreur du contexte si ctx est annulé. Lecture seule.
func (s *Service) parcourirNotes(ctx context.Context, fichiers []string, fn func(note string, contenu []byte, err error)) error {
	for _, note := range fichiers {
		if !strings.HasSuffix(strings.ToLower(note), ".md") {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		contenu, err := s.lireNote(note)
		fn(note, contenu, err)
	}
	return nil
}

// lireNote lit une note pour l'analyse de ses liens : fichier régulier,
// 10 Mio au plus, UTF-8 valide.
func (s *Service) lireNote(chemin string) ([]byte, error) {
	info, err := s.inspecter(chemin)
	if err != nil {
		return nil, err
	}
	if info == nil || info.IsDir() {
		return nil, ErrIntrouvable
	}
	contenu, _, err := s.lireBrut(chemin, info)
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(contenu) {
		return nil, errors.New("note non UTF-8")
	}
	return contenu, nil
}

// reecrireLiens relit la note (déjà déplacée en p), vérifie qu'elle n'a pas
// changé depuis le calcul, puis la réécrit de façon atomique.
func (s *Service) reecrireLiens(p string, m majPrevue, avant, apres *liens.Resolveur, nouveauChemin func(string) string) error {
	info, err := s.inspecter(p)
	if err != nil {
		return err
	}
	if info == nil || info.IsDir() {
		return ErrIntrouvable
	}
	contenu, _, err := s.lireBrut(p, info)
	if err != nil {
		return err
	}
	if Version(contenu) != m.version {
		return errors.New("note modifiée pendant le déplacement")
	}
	nouveau, n, err := liens.MettreAJour(contenu, m.chemin, p, avant, apres, nouveauChemin)
	if err != nil {
		return err
	}
	if n == 0 || bytes.Equal(nouveau, contenu) {
		return nil
	}
	s.sauverVersion(p, info, false)
	return s.ecrireAtomique(p, nouveau, info)
}

// --- Corbeille ------------------------------------------------------------------

// MettreALaCorbeille déplace un fichier ou dossier vers .trash/<chemin> et
// renvoie son chemin dans la corbeille. Si la cible existe, ou si un dossier
// intermédiaire de la corbeille est occupé par un fichier, le premier
// composant en conflit reçoit un suffixe « (2) », « (3) »… (avant
// l'extension pour un fichier). Rien n'est jamais supprimé définitivement.
func (s *Service) MettreALaCorbeille(chemin string) (string, error) {
	s.ecriture.Lock()
	defer s.ecriture.Unlock()
	info, err := s.existant(chemin)
	if err != nil {
		return "", err
	}
	cible, err := s.cibleCorbeille(chemin, info.IsDir())
	if err != nil {
		return "", err
	}
	if err := s.racine.MkdirAll(path.Dir(cible), permDossier); err != nil {
		return "", err
	}
	if err := s.renommerSansEcraser(chemin, cible, info.IsDir()); err != nil {
		return "", err
	}
	s.synchroniserDossier(path.Dir(cible))
	s.suivrePreferences(chemin, "")
	s.suivrePartages(chemin, cible) // suspendus jusqu'à une éventuelle restauration
	s.noterCorbeille(cible, chemin)
	s.invaliderEtiquettes()
	if err := s.reconstruire(false); err != nil {
		return "", err
	}
	return cible, nil
}

// cibleCorbeille choisit un emplacement libre dans .trash pour chemin.
func (s *Service) cibleCorbeille(chemin string, dossier bool) (string, error) {
	inutilisable := fmt.Errorf("%w (« %s » n'est pas un dossier)", ErrExisteDeja, DossierCorbeille)
	info, err := s.racine.Lstat(DossierCorbeille)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return path.Join(DossierCorbeille, chemin), nil
	case err != nil:
		return "", err
	case !info.IsDir():
		return "", inutilisable
	}
	comps := strings.Split(chemin, "/")
	courant := DossierCorbeille
	for k, c := range comps {
		dernier := k == len(comps)-1
		reste := strings.Join(comps[k+1:], "/")
		p := courant + "/" + c
		info, err := s.racine.Lstat(p)
		if errors.Is(err, fs.ErrNotExist) {
			return path.Join(p, reste), nil
		}
		if err != nil {
			return "", err
		}
		if !dernier && info.IsDir() {
			courant = p
			continue
		}
		// Conflit : suffixer ce composant.
		ext := ""
		if dernier && !dossier {
			ext = path.Ext(c)
		}
		base := strings.TrimSuffix(c, ext)
		for i := 2; i <= 10000; i++ {
			q := fmt.Sprintf("%s/%s (%d)%s", courant, base, i, ext)
			if _, err := s.racine.Lstat(q); errors.Is(err, fs.ErrNotExist) {
				return path.Join(q, reste), nil
			} else if err != nil {
				return "", err
			}
		}
		return "", errors.New("corbeille : trop de doublons")
	}
	return "", errors.New("corbeille : chemin vide")
}
