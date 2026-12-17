package fichiers

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Partage d'une note en lecture seule par un lien secret.
//
// Le jeton (32 octets aléatoires, base64url) n'est jamais enregistré : seule
// son empreinte HMAC-SHA256 l'est, dans .notes-app/partages.json (droits
// 0600). La clé HMAC (DefinirClePartages) est dérivée de secrets absents du
// volume des notes : écrire dans ce volume ne permet pas de fabriquer un
// partage valide, et changer le mot de passe ou le TOTP les invalide tous.
// Le lien complet n'est donc connu qu'à sa création. Le partage suit les
// déplacements de la note. Si le fichier est remplacé hors de l'application
// (éditeur externe qui enregistre en remplaçant le fichier, ou note
// supprimée puis recréée), le partage passe « à confirmer » : le lien répond
// comme un lien invalide tant que l'utilisateur ne l'a pas réactivé (voir
// partageStocke.Fichier et ReactiverPartage). Une note créée par
// l'application au même chemin fait oublier les anciens partages. Quand elle part à la corbeille, il est suspendu
// (le lien répond comme un lien invalide) ; il redevient actif si la note est
// restaurée, et disparaît si elle est supprimée définitivement de la corbeille.

const (
	fichierPartages   = DossierApplication + "/partages.json"
	tailleMaxPartages = 1 << 20 // 1 Mio
	// MaxPartages : nombre maximal de partages actifs.
	MaxPartages = 500
	permPrive   = 0o600
)

// États d'un partage (Partage.Statut).
const (
	// PartageActif : créé avec la clé de signature actuelle, le lien fonctionne.
	PartageActif = "actif"
	// PartageInvalide : créé avec une autre clé de signature (autre instance,
	// mot de passe ou TOTP changé…) : le lien ne fonctionne plus.
	PartageInvalide = "invalide"
	// PartageInconnu : créé par une version qui ne notait pas la clé ; sa
	// validité ne peut pas être vérifiée (le jeton n'est jamais conservé).
	PartageInconnu = "inconnu"
	// PartageSuspendu : la note est à la corbeille ; le lien ne fonctionne
	// pas, mais reviendra si la note est restaurée.
	PartageSuspendu = "suspendu"
	// PartageAConfirmer : le fichier de la note a été remplacé hors de
	// l'application (autre identité) ; le lien ne fonctionne pas tant que
	// l'utilisateur ne l'a pas réactivé (ReactiverPartage).
	PartageAConfirmer = "a-confirmer"
)

// Partage : description d'un partage (sans le jeton ni son empreinte).
type Partage struct {
	ID     string  `json:"id"`
	Chemin string  `json:"chemin"`
	Cree   string  `json:"cree"`   // RFC 3339
	Expire *string `json:"expire"` // RFC 3339, ou null (illimité)
	Statut string  `json:"statut"` // PartageActif, PartageInvalide, PartageInconnu, PartageSuspendu ou PartageAConfirmer
}

type partageStocke struct {
	ID        string  `json:"id"`
	Empreinte string  `json:"empreinte"`
	Chemin    string  `json:"chemin"`
	Cree      string  `json:"cree"`
	Expire    *string `json:"expire"`
	// Cle : témoin de la clé de signature en usage à la création (HMAC d'une
	// valeur fixe, tronqué) : ne révèle pas la clé, permet de repérer les
	// partages devenus invalides. Absent des partages plus anciens.
	Cle string `json:"cle,omitempty"`
	// Suspendu : la note est à la corbeille (Chemin est alors son chemin
	// dans la corbeille, « .trash/… »).
	Suspendu bool `json:"suspendu,omitempty"`
	// Fichier : identité du fichier de la note (voir identiteFichier),
	// relevée à la création du partage et suivie lors des écritures de
	// l'application. Un fichier d'une autre identité au même chemin a été
	// remplacé hors de l'application (éditeur externe, ou note supprimée
	// puis recréée) : le partage est alors « à confirmer » (lien inactif
	// jusqu'à sa réactivation). Absent des
	// partages plus anciens (relevé à la prochaine mise à jour des partages)
	// et sur les systèmes qui ne la fournissent pas.
	Fichier string `json:"fichier,omitempty"`
}

// cheminValide : chemin d'une note, ou chemin dans la corbeille si le partage est suspendu.
func (p partageStocke) cheminValide() bool {
	if p.Suspendu {
		return strings.HasPrefix(p.Chemin, prefixeCorbeille) && ValiderChemin(p.Chemin[len(prefixeCorbeille):]) == nil
	}
	return ValiderChemin(p.Chemin) == nil
}

type fichierPartagesJSON struct {
	Partages []partageStocke `json:"partages"`
}

// ErrTropDePartages : limite MaxPartages atteinte.
var ErrTropDePartages = fmt.Errorf("%w (trop de partages actifs : %d au plus ; arrêtez-en d'abord)", ErrDemandeInvalide, MaxPartages)

// DefinirClePartages fixe la clé HMAC des jetons (à appeler au démarrage).
// Sans elle, une clé aléatoire propre au processus est utilisée : les
// partages ne survivent alors pas à un redémarrage.
func (s *Service) DefinirClePartages(cle []byte) {
	s.partagesMu.Lock()
	s.clePartages = bytes.Clone(cle)
	s.partagesMu.Unlock()
}

func (s *Service) empreinteJeton(jeton string) string {
	s.partagesMu.Lock()
	cle := s.clePartages
	s.partagesMu.Unlock()
	m := hmac.New(sha256.New, cle)
	m.Write([]byte(jeton))
	return hex.EncodeToString(m.Sum(nil))
}

// temoinCle : témoin de la clé de signature actuelle (voir partageStocke.Cle).
func (s *Service) temoinCle() string {
	return s.empreinteJeton("notes-app/temoin-cle-partages")[:16]
}

// statut d'un partage stocké, d'après le témoin de la clé actuelle.
func (p partageStocke) statut(temoin string) string {
	// Une clé de signature changée l'emporte sur la suspension : le lien ne
	// reviendra jamais, même si la note est restaurée (il doit pouvoir être
	// supprimé avec les autres partages invalides).
	switch {
	case p.Cle != "" && !hmac.Equal([]byte(p.Cle), []byte(temoin)):
		return PartageInvalide
	case p.Suspendu:
		return PartageSuspendu
	case p.Cle == "":
		return PartageInconnu
	default:
		return PartageActif
	}
}

// expire indique si le partage a expiré à l'instant now.
func (p partageStocke) expire(now time.Time) bool {
	if p.Expire == nil {
		return false
	}
	t, err := time.Parse(time.RFC3339, *p.Expire)
	return err != nil || !now.Before(t)
}

// lirePartages lit le fichier des partages. Absent : liste vide. Illisible ou
// invalide : liste vide (journalisé), avec les informations du fichier pour
// que la prochaine écriture le remplace.
func (s *Service) lirePartages() ([]partageStocke, fs.FileInfo, error) {
	brut, info, err := s.lireInterne(fichierPartages, tailleMaxPartages)
	if errors.Is(err, ErrTropGros) {
		s.journal.Warn("fichier des partages trop volumineux, il sera remplacé")
		info, err = s.inspecter(fichierPartages)
		return nil, info, err
	}
	if err != nil || info == nil {
		return nil, info, err
	}
	var f fichierPartagesJSON
	if !utf8.Valid(brut) || json.Unmarshal(brut, &f) != nil {
		s.journal.Warn("fichier des partages invalide, ignoré")
		return nil, info, nil
	}
	valides := f.Partages[:0]
	for _, p := range f.Partages {
		if p.ID != "" && len(p.Empreinte) == 64 && p.cheminValide() {
			valides = append(valides, p)
		}
	}
	return valides, info, nil
}

// purge indique si un partage est à oublier : note d'un partage suspendu
// sortie de la corbeille sans être restaurée par l'application (suppression
// définitive).
func (s *Service) purge(p partageStocke) bool {
	if p.Suspendu {
		info, err := s.inspecter(p.Chemin)
		if err == nil && info == nil {
			return true
		}
	}
	return false
}

// statutPartage : statut d'un partage stocké, en tenant compte du fichier
// présent à son chemin (PartageAConfirmer s'il a été remplacé hors de
// l'application).
func (s *Service) statutPartage(p partageStocke, temoin string) string {
	st := p.statut(temoin)
	if (st == PartageActif || st == PartageInconnu) && s.remplace(p) {
		return PartageAConfirmer
	}
	return st
}

// remplace indique si le fichier présent au chemin du partage n'est plus
// celui qui a été partagé (remplacé par un éditeur externe, ou note
// supprimée puis recréée hors de l'application, par exemple depuis File
// Station) : le lien ne doit pas montrer ce fichier sans confirmation.
func (s *Service) remplace(p partageStocke) bool {
	if p.Fichier == "" {
		return false
	}
	info, err := s.inspecter(p.Chemin)
	if err != nil || info == nil {
		return false // note absente : le lien ne fonctionne pas, le partage reste listé
	}
	id := identiteFichier(info)
	return id != "" && !memeFichier(id, p.Fichier)
}

// memeFichier compare deux identités de fichier (voir identiteFichier) sur
// le numéro d'inode seulement : une identité enregistrée par une version
// antérieure, « périphérique:inode », reste reconnue même si le numéro de
// périphérique a changé (redémarrage du NAS).
func memeFichier(a, b string) bool {
	inode := func(x string) string { return x[strings.LastIndexByte(x, ':')+1:] }
	return inode(a) == inode(b)
}

// identifier relève l'identité du fichier d'un partage qui n'en a pas encore
// (partage créé par une version antérieure).
func (s *Service) identifier(p *partageStocke) {
	if p.Fichier != "" {
		return
	}
	if info, err := s.inspecter(p.Chemin); err == nil && info != nil && !info.IsDir() {
		p.Fichier = identiteFichier(info)
	}
}

// ecrirePartages enregistre les partages non expirés (droits 0600), sauf ceux
// dont la note a été supprimée définitivement de la corbeille. À appeler
// avec s.ecriture verrouillé.
func (s *Service) ecrirePartages(liste []partageStocke, ancien fs.FileInfo) error {
	now := s.maintenant()
	garder := make([]partageStocke, 0, len(liste))
	for _, p := range liste {
		if !p.expire(now) && !s.purge(p) {
			s.identifier(&p)
			garder = append(garder, p)
		}
	}
	contenu, err := json.Marshal(fichierPartagesJSON{Partages: garder})
	if err != nil {
		return err
	}
	return s.ecrireInterneDroits(fichierPartages, append(contenu, '\n'), ancien, permPrive)
}

// CreerPartage crée un lien de partage pour la note .md chemin, valable duree
// (0 = illimité). Renvoie l'identifiant du partage et le jeton secret (à
// montrer une seule fois).
func (s *Service) CreerPartage(chemin string, duree time.Duration) (id, jeton string, err error) {
	if err := ValiderChemin(chemin); err != nil {
		return "", "", err
	}
	if !estNote(chemin) {
		return "", "", fmt.Errorf("%w (seules les notes .md peuvent être partagées)", ErrDemandeInvalide)
	}
	brut := make([]byte, 32)
	idBrut := make([]byte, 8)
	if _, err := rand.Read(brut); err != nil {
		return "", "", err
	}
	if _, err := rand.Read(idBrut); err != nil {
		return "", "", err
	}
	jeton = base64.RawURLEncoding.EncodeToString(brut)
	id = hex.EncodeToString(idBrut)

	s.ecriture.Lock()
	defer s.ecriture.Unlock()
	info, err := s.existant(chemin)
	if err != nil {
		return "", "", err
	}
	if info.IsDir() {
		return "", "", ErrEstUnDossier
	}
	liste, infoF, err := s.lirePartages()
	if err != nil {
		return "", "", err
	}
	now := s.maintenant().UTC()
	temoin := s.temoinCle()
	actifs := 0
	for _, p := range liste {
		// Les partages invalides (autre clé) ne comptent pas.
		if !p.expire(now) && p.statut(temoin) != PartageInvalide {
			actifs++
		}
	}
	if actifs >= MaxPartages {
		return "", "", ErrTropDePartages
	}
	p := partageStocke{ID: id, Empreinte: s.empreinteJeton(jeton), Chemin: chemin, Cree: now.Format(time.RFC3339), Cle: temoin, Fichier: identiteFichier(info)}
	if duree > 0 {
		e := now.Add(duree).Format(time.RFC3339)
		p.Expire = &e
	}
	if err := s.ecrirePartages(append(liste, p), infoF); err != nil {
		return "", "", err
	}
	return id, jeton, nil
}

// ListerPartages renvoie les partages non expirés, par chemin puis date,
// chacun avec son statut (actif, invalide car créé avec une autre clé de
// signature, ou inconnu pour les partages créés par une version antérieure).
func (s *Service) ListerPartages() ([]Partage, error) {
	liste, _, err := s.lirePartages()
	if err != nil {
		return nil, err
	}
	now := s.maintenant()
	temoin := s.temoinCle()
	out := make([]Partage, 0, len(liste))
	for _, p := range liste {
		if !p.expire(now) && !s.purge(p) {
			out = append(out, Partage{ID: p.ID, Chemin: p.Chemin, Cree: p.Cree, Expire: p.Expire, Statut: s.statutPartage(p, temoin)})
		}
	}
	slices.SortFunc(out, func(a, b Partage) int {
		if c := strings.Compare(a.Chemin, b.Chemin); c != 0 {
			return c
		}
		return strings.Compare(a.Cree, b.Cree)
	})
	return out, nil
}

// SupprimerPartage arrête un partage (ErrIntrouvable s'il n'existe pas).
func (s *Service) SupprimerPartage(id string) error {
	s.ecriture.Lock()
	defer s.ecriture.Unlock()
	liste, info, err := s.lirePartages()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(liste, func(p partageStocke) bool { return p.ID == id })
	if id == "" || i < 0 {
		return ErrIntrouvable
	}
	return s.ecrirePartages(slices.Delete(liste, i, i+1), info)
}

// ErrPartageNonAConfirmer : le partage à réactiver n'est pas « à confirmer ».
var ErrPartageNonAConfirmer = fmt.Errorf("%w (ce partage n'est pas à confirmer)", ErrDemandeInvalide)

// ReactiverPartage confirme un partage « à confirmer » : il enregistre
// l'identité du fichier actuellement présent au chemin de la note, et le lien
// fonctionne de nouveau (ErrIntrouvable si le partage ou la note n'existe
// pas, ErrPartageNonAConfirmer s'il n'est pas à confirmer).
func (s *Service) ReactiverPartage(id string) error {
	s.ecriture.Lock()
	defer s.ecriture.Unlock()
	liste, info, err := s.lirePartages()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(liste, func(p partageStocke) bool { return p.ID == id })
	if id == "" || i < 0 || liste[i].expire(s.maintenant()) {
		return ErrIntrouvable
	}
	p := &liste[i]
	if s.statutPartage(*p, s.temoinCle()) != PartageAConfirmer {
		return ErrPartageNonAConfirmer
	}
	note, err := s.existant(p.Chemin)
	if err != nil {
		return err
	}
	if note.IsDir() {
		return ErrEstUnDossier
	}
	p.Fichier = identiteFichier(note)
	return s.ecrirePartages(liste, info)
}

// SupprimerPartagesInvalides supprime les partages créés avec une autre clé
// de signature (ils ne fonctionnent plus) ; renvoie leur nombre.
func (s *Service) SupprimerPartagesInvalides() (int, error) {
	s.ecriture.Lock()
	defer s.ecriture.Unlock()
	liste, info, err := s.lirePartages()
	if err != nil {
		return 0, err
	}
	temoin := s.temoinCle()
	garder := make([]partageStocke, 0, len(liste))
	for _, p := range liste {
		if p.statut(temoin) != PartageInvalide {
			garder = append(garder, p)
		}
	}
	n := len(liste) - len(garder)
	if n == 0 {
		return 0, nil
	}
	return n, s.ecrirePartages(garder, info)
}

// NotePartagee renvoie le chemin de la note partagée par jeton, si le partage
// existe, n'a pas expiré et que la note existe toujours.
func (s *Service) NotePartagee(jeton string) (string, bool) {
	if jeton == "" || len(jeton) > 100 {
		return "", false
	}
	liste, _, err := s.lirePartages()
	if err != nil {
		s.journal.Warn("fichier des partages illisible", "erreur", err)
		return "", false
	}
	e := []byte(s.empreinteJeton(jeton))
	now := s.maintenant()
	for _, p := range liste {
		if hmac.Equal([]byte(p.Empreinte), e) && !p.expire(now) {
			if p.Suspendu {
				return "", false // note à la corbeille : lien invalide
			}
			info, err := s.existant(p.Chemin)
			if err != nil || info.IsDir() {
				return "", false
			}
			if id := identiteFichier(info); p.Fichier != "" && id != "" && !memeFichier(id, p.Fichier) {
				return "", false // fichier remplacé hors de l'application : partage à confirmer
			}
			return p.Chemin, true
		}
	}
	return "", false
}

// suivrePartages met à jour les partages après le déplacement de « de » vers
// « vers ». Vers la corbeille (« .trash/… »), les partages sont suspendus ;
// au retour (restauration), ils redeviennent actifs. Au mieux. À appeler
// avec s.ecriture verrouillé.
//
// « vers » était libre avant le déplacement : un partage qui y pointait
// encore (note supprimée ou déplacée hors de l'application, par exemple la
// corbeille vidée depuis le NAS) est périmé. Il est oublié : sinon son lien
// afficherait la note qui vient d'arriver à cet emplacement.
func (s *Service) suivrePartages(de, vers string) {
	liste, info, err := s.lirePartages()
	if err != nil || info == nil {
		if err != nil {
			s.journal.Warn("partages non mis à jour après un déplacement", "erreur", err)
		}
		return
	}
	change := false
	garder := liste[:0]
	for _, p := range liste {
		if p.Chemin == vers || strings.HasPrefix(p.Chemin, vers+"/") {
			change = true
			continue // périmé (voir plus haut)
		}
		if p.Chemin == de || strings.HasPrefix(p.Chemin, de+"/") {
			change = true
			p.Chemin = vers + p.Chemin[len(de):]
			p.Suspendu = strings.HasPrefix(p.Chemin, prefixeCorbeille)
		}
		garder = append(garder, p)
	}
	if !change {
		return
	}
	if err := s.ecrirePartages(garder, info); err != nil {
		s.journal.Warn("partages non mis à jour après un déplacement", "erreur", err)
	}
}

// apresEcriturePartages tient les partages à jour après une écriture de
// l'application dans chemin (l'écriture atomique remplace le fichier, donc
// son identité). ancien : le fichier remplacé (nil pour une création). À
// appeler avec s.ecriture verrouillé.
//
//   - Création : un partage qui pointait encore vers ce chemin visait une
//     note supprimée hors de l'application ; il est oublié (sinon son lien
//     montrerait la nouvelle note).
//   - Modification : les partages de la note suivent sa nouvelle identité,
//     s'ils avaient celle du fichier remplacé (sinon ils sont déjà « à
//     confirmer » et le restent).
func (s *Service) apresEcriturePartages(chemin string, ancien fs.FileInfo) {
	if !estNote(chemin) {
		return
	}
	liste, info, err := s.lirePartages()
	if err != nil || info == nil || len(liste) == 0 {
		if err != nil {
			s.journal.Warn("partages non mis à jour après une écriture", "erreur", err)
		}
		return
	}
	change := false
	garder := liste[:0]
	if ancien == nil {
		for _, p := range liste {
			if p.Chemin == chemin {
				change = true
				continue
			}
			garder = append(garder, p)
		}
	} else {
		avant := identiteFichier(ancien)
		apres := ""
		if nouveau, err := s.inspecter(chemin); err == nil {
			apres = identiteFichier(nouveau)
		}
		for _, p := range liste {
			if p.Chemin == chemin && avant != "" && apres != "" && memeFichier(p.Fichier, avant) && !memeFichier(apres, avant) {
				p.Fichier = apres
				change = true
			}
			garder = append(garder, p)
		}
	}
	if !change {
		return
	}
	if err := s.ecrirePartages(garder, info); err != nil {
		s.journal.Warn("partages non mis à jour après une écriture", "erreur", err)
	}
}

// --- Sessions persistantes ---------------------------------------------------------

const (
	fichierSessions   = DossierApplication + "/sessions.json"
	tailleMaxSessions = 1 << 20
)

// LireSessions renvoie le contenu brut du fichier des sessions (nil s'il
// n'existe pas). Il ne contient que des empreintes d'identifiants.
func (s *Service) LireSessions() ([]byte, error) {
	brut, _, err := s.lireInterne(fichierSessions, tailleMaxSessions)
	return brut, err
}

// EcrireSessions remplace le fichier des sessions de façon atomique, avec
// les droits 0600.
func (s *Service) EcrireSessions(contenu []byte) error {
	if len(contenu) > tailleMaxSessions {
		return ErrTropGros
	}
	s.ecriture.Lock()
	defer s.ecriture.Unlock()
	info, err := s.inspecter(fichierSessions)
	if err != nil {
		return err
	}
	if info != nil && info.IsDir() {
		return ErrNonPrisEnCharge
	}
	return s.ecrireInterneDroits(fichierSessions, contenu, info, permPrive)
}

// --- Autres fichiers internes privés (historique des connexions, clés d'accès) ---

// Noms des fichiers internes privés de DossierApplication (droits 0600).
const (
	FichierConnexions = "connexions.json"
	FichierClesAcces  = "cles-acces.json"
	// FichierCompte : compte créé depuis l'interface (première installation),
	// quand il n'est pas défini par les variables d'environnement.
	FichierCompte = "compte.json"
)

const tailleMaxFichierPrive = 1 << 20

// FichierPrive : un fichier interne de DossierApplication, lu et écrit en
// entier (écriture atomique, droits 0600).
type FichierPrive struct {
	s      *Service
	chemin string
}

// FichierPrive renvoie l'accès au fichier interne nom (FichierConnexions,
// FichierClesAcces ou FichierCompte) ; tout autre nom est refusé à l'usage.
func (s *Service) FichierPrive(nom string) FichierPrive {
	switch nom {
	case FichierConnexions, FichierClesAcces, FichierCompte:
		return FichierPrive{s: s, chemin: DossierApplication + "/" + nom}
	}
	return FichierPrive{s: s}
}

// Lire renvoie le contenu du fichier (nil s'il n'existe pas).
func (f FichierPrive) Lire() ([]byte, error) {
	if f.chemin == "" {
		return nil, ErrCheminInvalide
	}
	brut, _, err := f.s.lireInterne(f.chemin, tailleMaxFichierPrive)
	return brut, err
}

// Ecrire remplace le fichier de façon atomique, avec les droits 0600.
func (f FichierPrive) Ecrire(contenu []byte) error {
	if f.chemin == "" {
		return ErrCheminInvalide
	}
	if len(contenu) > tailleMaxFichierPrive {
		return ErrTropGros
	}
	f.s.ecriture.Lock()
	defer f.s.ecriture.Unlock()
	info, err := f.s.inspecter(f.chemin)
	if err != nil {
		return err
	}
	if info != nil && info.IsDir() {
		return ErrNonPrisEnCharge
	}
	return f.s.ecrireInterneDroits(f.chemin, contenu, info, permPrive)
}
