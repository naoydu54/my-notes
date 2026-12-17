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
	"unicode"
	"unicode/utf8"
)

// Clés du connecteur IA (serveur MCP) : un assistant IA externe s'en sert
// pour lire (et, si la clé le permet, modifier) les notes.
//
// Même mécanisme que les partages : la clé (32 octets aléatoires, base64url)
// n'est jamais enregistrée ; seule son empreinte HMAC-SHA256 l'est, dans
// .notes-app/connecteurs.json (droits 0600). La clé HMAC
// (DefinirCleConnecteurs) est dérivée des secrets du compte, absents du
// volume des notes : changer le mot de passe ou le TOTP invalide toutes les
// clés. La clé complète n'est connue qu'à sa création.

const (
	fichierConnecteurs   = DossierApplication + "/connecteurs.json"
	tailleMaxConnecteurs = 256 << 10
	// MaxConnecteurs : nombre maximal de clés de connecteur.
	MaxConnecteurs = 20
	// LongueurMaxNomConnecteur : longueur maximale du nom d'une clé (caractères).
	LongueurMaxNomConnecteur = 80
	// intervalleUtilisation : la date de dernière utilisation n'est réécrite
	// qu'au plus une fois par intervalle (pas une écriture par requête).
	intervalleUtilisation = 10 * time.Minute
	// dureeCacheConnecteurs : au-delà, les clés sont relues sur disque même
	// sans écriture par l'application (fichier modifié à la main).
	dureeCacheConnecteurs = 30 * time.Second
)

// Droits d'une clé de connecteur.
const (
	DroitsLecture  = "lecture"
	DroitsEcriture = "ecriture"
)

// Connecteur : description d'une clé (sans la clé ni son empreinte).
type Connecteur struct {
	ID     string `json:"id"`
	Nom    string `json:"nom"`
	Droits string `json:"droits"` // DroitsLecture ou DroitsEcriture
	Cree   string `json:"cree"`   // RFC 3339
	// Dossier : si non vide (clé en écriture seulement), les modifications
	// sont limitées à ce dossier et à ses sous-dossiers ; la lecture reste
	// globale.
	Dossier string `json:"dossier,omitempty"`
	// DerniereUtilisation : RFC 3339, ou null si jamais utilisée (précision
	// de 10 minutes).
	DerniereUtilisation *string `json:"derniereUtilisation"`
	// Statut : renseigné par ListerConnecteurs seulement : PartageActif,
	// PartageInvalide (clé de signature changée, par exemple
	// NOTES_CLE_SECRETE : la clé ne fonctionne plus) ou PartageInconnu
	// (créée par une version qui ne notait pas la clé de signature).
	Statut string `json:"statut,omitempty"`
}

// Ecriture indique si la clé autorise les modifications.
func (c Connecteur) Ecriture() bool { return c.Droits == DroitsEcriture }

// ErreurDemande : demande invalide dont le message se suffit à lui-même
// (affiché tel quel, sans « Demande invalide. » devant). errors.Is(err,
// ErrDemandeInvalide) reste vrai.
type ErreurDemande struct{ Message string }

func (e *ErreurDemande) Error() string { return e.Message }

// Is rattache l'erreur à ErrDemandeInvalide (réponse 400).
func (e *ErreurDemande) Is(cible error) bool { return cible == ErrDemandeInvalide }

type connecteurStocke struct {
	Connecteur
	Empreinte string `json:"empreinte"`
	// Temoin : témoin de la clé de signature en usage à la création (HMAC
	// d'une valeur fixe, tronqué) ; ne révèle pas la clé, permet de repérer
	// les clés devenues invalides. Absent des clés plus anciennes.
	Temoin string `json:"temoin,omitempty"`
}

// temoinConnecteurs : témoin de la clé de signature actuelle des connecteurs.
func (s *Service) temoinConnecteurs() string {
	return s.empreinteConnecteur("notes-app/temoin-cle-connecteurs")[:16]
}

// statut d'une clé stockée, d'après le témoin de la clé de signature actuelle.
func (c connecteurStocke) statut(temoin string) string {
	switch {
	case c.Temoin == "":
		return PartageInconnu
	case hmac.Equal([]byte(c.Temoin), []byte(temoin)):
		return PartageActif
	default:
		return PartageInvalide
	}
}

type fichierConnecteursJSON struct {
	Connecteurs []connecteurStocke `json:"connecteurs"`
}

// ErrTropDeConnecteurs : limite MaxConnecteurs atteinte.
var ErrTropDeConnecteurs = fmt.Errorf("%w (trop de clés de connecteur : %d au plus ; révoquez-en d'abord)", ErrDemandeInvalide, MaxConnecteurs)

// DefinirCleConnecteurs fixe la clé HMAC des clés de connecteur (à appeler
// au démarrage). Sans elle, une clé aléatoire propre au processus est
// utilisée : les clés ne survivent alors pas à un redémarrage.
func (s *Service) DefinirCleConnecteurs(cle []byte) {
	s.partagesMu.Lock()
	s.cleConnecteurs = bytes.Clone(cle)
	s.partagesMu.Unlock()
}

func (s *Service) empreinteConnecteur(cle string) string {
	s.partagesMu.Lock()
	k := s.cleConnecteurs
	s.partagesMu.Unlock()
	m := hmac.New(sha256.New, k)
	m.Write([]byte(cle))
	return hex.EncodeToString(m.Sum(nil))
}

// ValiderNomConnecteur nettoie et vérifie le nom d'une clé : 1 à 80
// caractères, sans caractère de contrôle ni de mise en forme invisible.
func ValiderNomConnecteur(nom string) (string, error) {
	nom = strings.TrimSpace(nom)
	if nom == "" {
		return "", fmt.Errorf("%w (nom de la clé manquant)", ErrDemandeInvalide)
	}
	if !utf8.ValidString(nom) || utf8.RuneCountInString(nom) > LongueurMaxNomConnecteur {
		return "", fmt.Errorf("%w (nom de la clé trop long : %d caractères au plus)", ErrDemandeInvalide, LongueurMaxNomConnecteur)
	}
	for _, r := range nom {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return "", fmt.Errorf("%w (caractère invisible ou de contrôle dans le nom)", ErrDemandeInvalide)
		}
	}
	return nom, nil
}

// lireConnecteurs lit le fichier des clés. Absent : liste vide. Illisible ou
// invalide : liste vide (journalisé), avec les informations du fichier pour
// que la prochaine écriture le remplace.
func (s *Service) lireConnecteurs() ([]connecteurStocke, fs.FileInfo, error) {
	brut, info, err := s.lireInterne(fichierConnecteurs, tailleMaxConnecteurs)
	if errors.Is(err, ErrTropGros) {
		s.journal.Warn("fichier des clés de connecteur trop volumineux, il sera remplacé")
		info, err = s.inspecter(fichierConnecteurs)
		return nil, info, err
	}
	if err != nil || info == nil {
		return nil, info, err
	}
	var f fichierConnecteursJSON
	if !utf8.Valid(brut) || json.Unmarshal(brut, &f) != nil {
		s.journal.Warn("fichier des clés de connecteur invalide, ignoré")
		return nil, info, nil
	}
	valides := f.Connecteurs[:0]
	for _, c := range f.Connecteurs {
		if c.ID != "" && len(c.Empreinte) == 64 && (c.Droits == DroitsLecture || c.Droits == DroitsEcriture) &&
			(c.Dossier == "" || ValiderChemin(c.Dossier) == nil) {
			valides = append(valides, c)
		}
	}
	return valides, info, nil
}

// ecrireConnecteurs enregistre les clés (droits 0600, écriture atomique). À
// appeler avec s.ecriture verrouillé.
func (s *Service) ecrireConnecteurs(liste []connecteurStocke, ancien fs.FileInfo) error {
	if liste == nil {
		liste = []connecteurStocke{}
	}
	contenu, err := json.Marshal(fichierConnecteursJSON{Connecteurs: liste})
	if err != nil {
		return err
	}
	s.oublierConnecteurs()
	err = s.ecrireInterneDroits(fichierConnecteurs, append(contenu, '\n'), ancien, permPrive)
	s.oublierConnecteurs()
	return err
}

// oublierConnecteurs vide le cache des clés.
func (s *Service) oublierConnecteurs() {
	s.connecteursMu.Lock()
	s.connecteursCache, s.connecteursLu = nil, time.Time{}
	s.connecteursMu.Unlock()
}

// connecteursEnCache renvoie les clés gardées en mémoire (relues sur disque
// si le cache est vide ou a plus de 30 secondes). Ne pas modifier le résultat.
func (s *Service) connecteursEnCache() ([]connecteurStocke, error) {
	s.connecteursMu.Lock()
	liste, lu := s.connecteursCache, s.connecteursLu
	s.connecteursMu.Unlock()
	now := s.maintenant()
	if !lu.IsZero() && now.Sub(lu) >= 0 && now.Sub(lu) < dureeCacheConnecteurs {
		return liste, nil
	}
	// Relecture sous le verrou d'écriture : aucune écriture ne peut
	// s'intercaler entre la lecture et la mise en cache.
	s.ecriture.Lock()
	defer s.ecriture.Unlock()
	liste, _, err := s.lireConnecteurs()
	if err != nil {
		return nil, err
	}
	liste = slices.Clone(liste)
	s.connecteursMu.Lock()
	s.connecteursCache, s.connecteursLu = liste, now
	s.connecteursMu.Unlock()
	return liste, nil
}

// CreerConnecteur crée une clé de connecteur nommée nom, avec les droits
// DroitsLecture ou DroitsEcriture. dossier (facultatif, clé en écriture
// seulement) limite les modifications à ce dossier. Renvoie sa description et
// la clé secrète (à montrer une seule fois).
func (s *Service) CreerConnecteur(nom, droits, dossier string) (Connecteur, string, error) {
	nom, err := ValiderNomConnecteur(nom)
	if err != nil {
		return Connecteur{}, "", err
	}
	if droits != DroitsLecture && droits != DroitsEcriture {
		return Connecteur{}, "", fmt.Errorf("%w (droits : lecture ou ecriture)", ErrDemandeInvalide)
	}
	dossier = strings.TrimSuffix(strings.TrimSpace(dossier), "/")
	if dossier != "" {
		if droits != DroitsEcriture {
			return Connecteur{}, "", fmt.Errorf("%w (le dossier ne concerne que les clés en écriture)", ErrDemandeInvalide)
		}
		if err := ValiderChemin(dossier); err != nil {
			return Connecteur{}, "", err
		}
		// Le dossier doit exister et être un vrai dossier : une clé limitée à
		// un dossier absent (faute de frappe) ne pourrait rien modifier.
		info, err := s.inspecter(dossier)
		switch {
		case err == nil && info == nil:
			return Connecteur{}, "", &ErreurDemande{fmt.Sprintf("Le dossier « %s » n'existe pas : créez-le d'abord.", dossier)}
		case err != nil && !errors.Is(err, ErrNonPrisEnCharge) && !errors.Is(err, ErrCheminInvalide):
			return Connecteur{}, "", err
		case err != nil || !info.IsDir():
			return Connecteur{}, "", &ErreurDemande{fmt.Sprintf("« %s » n'est pas un dossier.", dossier)}
		}
	}
	brut := make([]byte, 32)
	idBrut := make([]byte, 8)
	if _, err := rand.Read(brut); err != nil {
		return Connecteur{}, "", err
	}
	if _, err := rand.Read(idBrut); err != nil {
		return Connecteur{}, "", err
	}
	cle := base64.RawURLEncoding.EncodeToString(brut)

	s.ecriture.Lock()
	defer s.ecriture.Unlock()
	liste, info, err := s.lireConnecteurs()
	if err != nil {
		return Connecteur{}, "", err
	}
	if len(liste) >= MaxConnecteurs {
		return Connecteur{}, "", ErrTropDeConnecteurs
	}
	c := Connecteur{ID: hex.EncodeToString(idBrut), Nom: nom, Droits: droits, Dossier: dossier,
		Cree: s.maintenant().UTC().Format(time.RFC3339)}
	stocke := connecteurStocke{Connecteur: c, Empreinte: s.empreinteConnecteur(cle), Temoin: s.temoinConnecteurs()}
	if err := s.ecrireConnecteurs(append(liste, stocke), info); err != nil {
		return Connecteur{}, "", err
	}
	return c, cle, nil
}

// ListerConnecteurs renvoie les clés, de la plus ancienne à la plus récente.
func (s *Service) ListerConnecteurs() ([]Connecteur, error) {
	liste, _, err := s.lireConnecteurs()
	if err != nil {
		return nil, err
	}
	temoin := s.temoinConnecteurs()
	out := make([]Connecteur, 0, len(liste))
	for _, c := range liste {
		d := c.Connecteur
		d.Statut = c.statut(temoin)
		out = append(out, d)
	}
	slices.SortStableFunc(out, func(a, b Connecteur) int { return strings.Compare(a.Cree, b.Cree) })
	return out, nil
}

// SupprimerConnecteur révoque une clé (ErrIntrouvable si elle n'existe pas).
func (s *Service) SupprimerConnecteur(id string) error {
	s.ecriture.Lock()
	defer s.ecriture.Unlock()
	liste, info, err := s.lireConnecteurs()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(liste, func(c connecteurStocke) bool { return c.ID == id })
	if id == "" || i < 0 {
		return ErrIntrouvable
	}
	return s.ecrireConnecteurs(slices.Delete(liste, i, i+1), info)
}

// VerifierConnecteur renvoie la description de la clé cle si elle existe, et
// note sa date d'utilisation (au plus une écriture toutes les 10 minutes,
// au mieux : un échec d'écriture n'empêche pas l'accès).
func (s *Service) VerifierConnecteur(cle string) (Connecteur, bool) {
	if len(cle) < 32 || len(cle) > 100 {
		return Connecteur{}, false
	}
	liste, err := s.connecteursEnCache()
	if err != nil {
		s.journal.Warn("fichier des clés de connecteur illisible", "erreur", err)
		return Connecteur{}, false
	}
	e := []byte(s.empreinteConnecteur(cle))
	i := slices.IndexFunc(liste, func(c connecteurStocke) bool { return hmac.Equal([]byte(c.Empreinte), e) })
	if i < 0 {
		return Connecteur{}, false
	}
	c := liste[i].Connecteur
	now := s.maintenant().UTC()
	if aNoter(c, now) {
		s.noterUtilisation(c.ID, now)
		d := now.Format(time.RFC3339)
		c.DerniereUtilisation = &d
	}
	return c, true
}

// aNoter indique si la date de dernière utilisation doit être réécrite.
func aNoter(c Connecteur, now time.Time) bool {
	if c.DerniereUtilisation == nil {
		return true
	}
	t, err := time.Parse(time.RFC3339, *c.DerniereUtilisation)
	return err != nil || now.Sub(t) >= intervalleUtilisation || t.After(now.Add(intervalleUtilisation))
}

// noterUtilisation enregistre la date d'utilisation de la clé id.
func (s *Service) noterUtilisation(id string, now time.Time) {
	s.ecriture.Lock()
	defer s.ecriture.Unlock()
	liste, info, err := s.lireConnecteurs()
	if err != nil {
		return
	}
	i := slices.IndexFunc(liste, func(c connecteurStocke) bool { return c.ID == id })
	if i < 0 || !aNoter(liste[i].Connecteur, now) { // révoquée ou déjà notée entre-temps
		return
	}
	d := now.Format(time.RFC3339)
	liste[i].DerniereUtilisation = &d
	if err := s.ecrireConnecteurs(liste, info); err != nil {
		s.journal.Warn("date d'utilisation d'une clé de connecteur non enregistrée", "erreur", err)
	}
}
