package fichiers

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Historique des versions d'une note.
//
// Avant toute modification par l'application du contenu d'une note .md
// existante, son contenu actuel est copié, octet pour octet, dans
// .notes-app/historique/<id>/AAAAMMJJ-HHMMSS-nnn.md (heure UTC), où <id> est
// tiré du chemin de la note. Une copie n'est faite que si la dernière version
// a plus de delaiHistorique (sauf restauration). note.json rappelle le chemin
// de la note. L'historique suit les déplacements et survit à la corbeille.
// Ce sont des fichiers internes : jamais des notes.

const (
	dossierHistorique = DossierApplication + "/historique"
	// delaiHistorique : écart minimal entre deux versions conservées (évite
	// une version à chaque enregistrement automatique).
	delaiHistorique = 10 * time.Minute
	// maxVersions : versions conservées par note (les plus anciennes partent).
	maxVersions       = 100
	formatVersion     = "20060102-150405"
	fichierNoteJSON   = "note.json"
	tailleMaxNoteJSON = 64 << 10
)

// motifIDVersion : identifiant de version accepté par l'API.
var motifIDVersion = regexp.MustCompile(`^\d{8}-\d{6}-\d{3}$`)

// VersionHistorique : version conservée d'une note.
type VersionHistorique struct {
	ID     string `json:"id"`   // AAAAMMJJ-HHMMSS-nnn
	Date   string `json:"date"` // RFC 3339 (UTC)
	Taille int64  `json:"taille"`
}

// estNote : fichier .md (sans tenir compte de la casse de l'extension).
func estNote(chemin string) bool { return strings.HasSuffix(strings.ToLower(chemin), ".md") }

// idHistorique : 32 premiers caractères hexadécimaux de sha256(chemin).
func idHistorique(chemin string) string {
	h := sha256.Sum256([]byte(chemin))
	return hex.EncodeToString(h[:])[:32]
}

func dossierVersions(chemin string) string { return dossierHistorique + "/" + idHistorique(chemin) }

// dateVersion lit la date d'un identifiant de version (UTC).
func dateVersion(id string) (time.Time, bool) {
	if !motifIDVersion.MatchString(id) {
		return time.Time{}, false
	}
	t, err := time.ParseInLocation(formatVersion, id[:15], time.UTC)
	if err != nil {
		return time.Time{}, false
	}
	ms, _ := strconv.Atoi(id[16:])
	return t.Add(time.Duration(ms) * time.Millisecond), true
}

func idDepuisDate(t time.Time) string {
	t = t.UTC()
	return fmt.Sprintf("%s-%03d", t.Format(formatVersion), t.Nanosecond()/int(time.Millisecond))
}

// listerVersions renvoie les identifiants des versions d'un dossier
// d'historique, du plus ancien au plus récent. Dossier absent : liste vide.
// Lien symbolique : ErrNonPrisEnCharge.
func (s *Service) listerVersions(dossier string) ([]string, error) {
	info, err := s.inspecter(dossier)
	if err != nil || info == nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, ErrNonPrisEnCharge
	}
	entrees, err := fs.ReadDir(s.racine.FS(), dossier)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, e := range entrees {
		id, ok := strings.CutSuffix(e.Name(), ".md")
		if ok && e.Type().IsRegular() && motifIDVersion.MatchString(id) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids, nil
}

// sauverVersion copie le contenu actuel de la note chemin (info : son état
// inspecté) dans son historique, si la dernière version a plus de
// delaiHistorique ou si forcer. Au mieux : une erreur est journalisée et ne
// bloque jamais l'écriture de la note. À appeler avec s.ecriture verrouillé.
func (s *Service) sauverVersion(chemin string, info fs.FileInfo, forcer bool) {
	if !estNote(chemin) || info == nil || info.IsDir() {
		return
	}
	if err := s.sauverVersionErr(chemin, info, forcer); err != nil {
		s.journal.Warn("version de l'historique non enregistrée", "chemin", chemin, "erreur", err)
	}
}

func (s *Service) sauverVersionErr(chemin string, info fs.FileInfo, forcer bool) error {
	dossier := dossierVersions(chemin)
	ids, err := s.listerVersions(dossier)
	if err != nil {
		return err
	}
	now := s.maintenant()
	if len(ids) > 0 && !forcer {
		if t, ok := dateVersion(ids[len(ids)-1]); ok {
			if d := now.Sub(t); d >= 0 && d < delaiHistorique {
				return nil
			}
		}
	}
	contenu, _, err := s.lireBrut(chemin, info)
	if err != nil {
		return err
	}
	// Identifiant libre (deux versions dans la même milliseconde : la suivante).
	id := idDepuisDate(now)
	for i := 1; slices.Contains(ids, id) && i < 1000; i++ {
		id = idDepuisDate(now.Add(time.Duration(i) * time.Millisecond))
	}
	if err := s.ecrireInterne(dossier+"/"+id+".md", contenu, nil); err != nil {
		return err
	}
	ids = append(ids, id)
	slices.Sort(ids)
	s.ecrireNoteJSON(dossier, chemin)
	s.elaguerVersions(dossier, ids)
	return nil
}

// ecrireNoteJSON enregistre le chemin de la note dans son dossier
// d'historique s'il n'y est pas déjà. Au mieux.
func (s *Service) ecrireNoteJSON(dossier, chemin string) {
	p := dossier + "/" + fichierNoteJSON
	brut, info, err := s.lireInterne(p, tailleMaxNoteJSON)
	if err != nil && !errors.Is(err, ErrTropGros) {
		s.journal.Warn("note.json de l'historique illisible", "erreur", err)
		return
	}
	var actuel struct {
		Chemin string `json:"chemin"`
	}
	if err == nil && info != nil && json.Unmarshal(brut, &actuel) == nil && actuel.Chemin == chemin {
		return
	}
	if info == nil {
		info, _ = s.inspecter(p) // trop gros : remplacé
	}
	contenu, err := json.Marshal(map[string]string{"chemin": chemin})
	if err == nil {
		err = s.ecrireInterne(p, append(contenu, '\n'), info)
	}
	if err != nil {
		s.journal.Warn("note.json de l'historique non mis à jour", "erreur", err)
	}
}

// elaguerVersions supprime les versions les plus anciennes au-delà de
// maxVersions (ids triés du plus ancien au plus récent).
func (s *Service) elaguerVersions(dossier string, ids []string) {
	for len(ids) > maxVersions {
		if err := s.racine.Remove(dossier + "/" + ids[0] + ".md"); err != nil && !errors.Is(err, fs.ErrNotExist) {
			s.journal.Warn("ancienne version de l'historique non supprimée", "erreur", err)
			return
		}
		ids = ids[1:]
	}
}

// suivreHistorique déplace l'historique des notes déplacées (fichiers : liste
// de l'index avant déplacement ; nouveauChemin : leur nouveau chemin). Si la
// destination a déjà un historique (note de même chemin mise à la
// corbeille…), les versions sont réunies. Au mieux. À appeler avec
// s.ecriture verrouillé, après le déplacement.
func (s *Service) suivreHistorique(fichiers []string, nouveauChemin func(string) string) {
	for _, p := range fichiers {
		n := nouveauChemin(p)
		if n == p || !estNote(p) {
			continue
		}
		if err := s.deplacerHistorique(p, n); err != nil {
			s.journal.Warn("historique non déplacé", "chemin", n, "erreur", err)
		}
	}
}

func (s *Service) deplacerHistorique(de, vers string) error {
	src, dst := dossierVersions(de), dossierVersions(vers)
	idsSrc, err := s.listerVersions(src)
	if err != nil {
		return err
	}
	infoSrc, err := s.inspecter(src)
	if err != nil || infoSrc == nil {
		return err
	}
	infoDst, err := s.inspecter(dst)
	if err != nil {
		return err
	}
	if infoDst == nil {
		if err := s.racine.Rename(src, dst); err != nil {
			return err
		}
		s.ecrireNoteJSON(dst, vers)
		return nil
	}
	// Réunion : chaque version rejoint la destination (sans rien écraser).
	idsDst, err := s.listerVersions(dst)
	if err != nil {
		return err
	}
	for _, id := range idsSrc {
		if slices.Contains(idsDst, id) {
			continue
		}
		if err := RenommerSansEcraser(s.racine, src+"/"+id+".md", dst+"/"+id+".md", false); err != nil {
			return err
		}
		idsDst = append(idsDst, id)
	}
	slices.Sort(idsDst)
	_ = s.racine.Remove(src + "/" + fichierNoteJSON)
	_ = s.racine.Remove(src) // échoue s'il reste une version en double : conservée
	s.ecrireNoteJSON(dst, vers)
	s.elaguerVersions(dst, idsDst)
	return nil
}

// Historique renvoie les versions conservées de la note, la plus récente
// d'abord (liste vide s'il n'y en a pas).
func (s *Service) Historique(chemin string) ([]VersionHistorique, error) {
	if err := ValiderChemin(chemin); err != nil {
		return nil, err
	}
	dossier := dossierVersions(chemin)
	ids, err := s.listerVersions(dossier)
	if err != nil {
		return nil, err
	}
	out := make([]VersionHistorique, 0, len(ids))
	for _, id := range slices.Backward(ids) {
		info, err := s.racine.Lstat(dossier + "/" + id + ".md")
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		t, _ := dateVersion(id)
		out = append(out, VersionHistorique{ID: id, Date: t.Format(time.RFC3339), Taille: info.Size()})
	}
	return out, nil
}

// LireVersion renvoie le contenu exact d'une version de la note.
func (s *Service) LireVersion(chemin, id string) ([]byte, error) {
	if err := ValiderChemin(chemin); err != nil {
		return nil, err
	}
	if !motifIDVersion.MatchString(id) {
		return nil, fmt.Errorf("%w (identifiant de version invalide)", ErrDemandeInvalide)
	}
	contenu, info, err := s.lireInterne(dossierVersions(chemin)+"/"+id+".md", TailleMaxNote)
	if err != nil {
		return nil, err
	}
	if info == nil {
		return nil, ErrIntrouvable
	}
	return contenu, nil
}

// RestaurerVersion remplace le contenu de la note par celui de la version id,
// si la note est toujours à versionAttendue (sinon *ErreurConflit). L'état
// actuel est d'abord copié dans l'historique, sans délai minimal. Rien n'est
// écrit si le contenu est déjà identique. Renvoie la nouvelle version.
func (s *Service) RestaurerVersion(chemin, id, versionAttendue string) (string, error) {
	if err := ValiderChemin(chemin); err != nil {
		return "", err
	}
	if !motifIDVersion.MatchString(id) {
		return "", fmt.Errorf("%w (identifiant de version invalide)", ErrDemandeInvalide)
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
	actuel, _, err := s.lireBrut(chemin, info)
	if err != nil {
		return "", err
	}
	if v := Version(actuel); v != versionAttendue {
		return "", &ErreurConflit{VersionActuelle: v}
	}
	ancienne, infoV, err := s.lireInterne(dossierVersions(chemin)+"/"+id+".md", TailleMaxNote)
	if err != nil {
		return "", err
	}
	if infoV == nil {
		return "", ErrIntrouvable
	}
	nouvelle := Version(ancienne)
	if nouvelle == versionAttendue {
		return nouvelle, nil
	}
	s.sauverVersion(chemin, info, true)
	if err := s.ecrireAtomique(chemin, ancienne, info); err != nil {
		return "", err
	}
	s.invaliderEtiquettes()
	return nouvelle, nil
}
