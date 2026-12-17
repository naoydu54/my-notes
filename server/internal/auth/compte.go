package auth

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"notes-app/server/internal/courriel"
)

// Compte créé depuis l'interface, à la première installation, quand
// NOTES_UTILISATEUR et NOTES_MOT_DE_PASSE_EMPREINTE ne sont pas définies.
//
// Stockage : .notes-app/compte.json (droits 0600, écriture atomique),
// scellé par un HMAC dont la clé est dérivée de NOTES_CLE_SECRETE si elle est
// définie (voir CleSceauCompte). Un fichier illisible ou au sceau incorrect
// empêche le démarrage : le serveur ne repasse jamais seul en mode
// installation.
//
// Limite assumée : sans NOTES_CLE_SECRETE, le sceau ne protège que contre
// une altération accidentelle. Pouvoir écrire dans le dossier des notes
// équivaut alors à pouvoir prendre le compte (supprimer compte.json puis
// redémarrer rend l'installation de nouveau possible, avec le code affiché
// dans le journal), comme c'était déjà le cas pour sessions.json. Avec
// NOTES_CLE_SECRETE, un compte.json fabriqué ou modifié est refusé.

// LongueurMinMotDePasse : longueur minimale d'un mot de passe choisi dans
// l'interface (comme « notes hash-password »).
const LongueurMinMotDePasse = 12

// LongueurMaxMotDePasse : au-delà, refus (argon2id accepte tout, mais une
// saisie démesurée n'est pas un mot de passe).
const LongueurMaxMotDePasse = 512

// LongueurMaxIdentifiant : longueur maximale de l'identifiant (caractères).
const LongueurMaxIdentifiant = 64

// Erreurs (messages destinés à l'utilisateur, traduits par le serveur web).
var (
	ErrIdentifiantInvalide = errors.New("Identifiant invalide : 1 à 64 caractères, sans espace ni caractère invisible.")
	ErrMotDePasseCourt     = errors.New("Mot de passe trop court : 12 caractères au moins (une phrase de passe est idéale).")
	ErrMotDePasseLong      = errors.New("Mot de passe trop long : 512 caractères au plus.")
	// ErrCompteAltere : compte.json modifié hors de l'application, ou
	// NOTES_CLE_SECRETE changée depuis sa création.
	ErrCompteAltere = errors.New("le fichier du compte (.notes-app/compte.json) est illisible ou a été modifié " +
		"(ou NOTES_CLE_SECRETE a changé depuis sa création) : démarrage refusé. Restaurez-le depuis une sauvegarde, " +
		"remettez l'ancienne NOTES_CLE_SECRETE, ou supprimez-le pour recréer le compte avec un nouveau code d'installation")
)

// Compte : identifiant, empreinte argon2id du mot de passe et graine des clés
// dérivées (sessions, partages, connecteurs, clés d'accès ; voir
// CleDeriveeCompte), tirée au hasard à la création : recréer le compte
// invalide tout ce qui dépendait de l'ancien.
type Compte struct {
	Utilisateur string    `json:"utilisateur"`
	Empreinte   string    `json:"empreinte"`
	Graine      string    `json:"graine"`
	Cree        time.Time `json:"cree"`
	Modifie     time.Time `json:"modifie"`
	// Recuperation : empreinte de la clé de récupération (jamais la clé).
	Recuperation *Recuperation `json:"recuperation,omitempty"`
	// Email : envoi des liens de récupération et des alertes, configuré
	// dans l'interface (les variables NOTES_SMTP_* priment).
	Email *EmailCompte `json:"email,omitempty"`
}

// Recuperation : clé de récupération du mot de passe (empreinte SHA-256 ;
// la clé, tirée au hasard, compte environ 119 bits).
type Recuperation struct {
	Empreinte string    `json:"empreinte"`
	Creee     time.Time `json:"creee"`
}

// EmailCompte : serveur SMTP (mot de passe chiffré, voir courriel.Chiffrer),
// adresse de récupération et langue des e-mails.
type EmailCompte struct {
	courriel.Config
	MotDePasseChiffre string `json:"motDePasseChiffre,omitempty"`
	Adresse           string `json:"adresse"`
	Langue            string `json:"langue,omitempty"`
}

// fichierCompte : format du fichier. Sceau = HMAC-SHA256 (hexadécimal) de la
// forme compacte de Compte.
type fichierCompte struct {
	Version int             `json:"version"`
	Compte  json.RawMessage `json:"compte"`
	Sceau   string          `json:"sceau"`
}

// CleSceauCompte : clé HMAC du sceau de compte.json. Elle ne peut dépendre
// que de ce qui est hors du fichier : NOTES_CLE_SECRETE (vide : valeur fixe).
func CleSceauCompte(cleSecrete string) []byte {
	return DeriverCle("compte", "compte.json", "", "", cleSecrete)
}

// CleDeriveeCompte : clé HMAC de libellé libelle (sessions, partages…) pour
// un compte enregistré dans compte.json. Elle dépend de la graine du compte
// (et du secret TOTP si avecTOTP, et de NOTES_CLE_SECRETE), pas de
// l'identifiant ni du mot de passe : changer le mot de passe ne casse ni les
// partages ni les clés de connecteur (les autres sessions sont fermées
// explicitement), mais recréer le compte change tout.
func CleDeriveeCompte(libelle, graine, secretTOTP, cleSecrete string, avecTOTP bool) []byte {
	if !avecTOTP {
		secretTOTP = ""
	}
	return DeriverCle(libelle, "compte.json/"+graine, "", secretTOTP, cleSecrete)
}

func sceauCompte(cle, compte []byte) string {
	m := hmac.New(sha256.New, cle)
	m.Write([]byte("compte/v1\n"))
	m.Write(compte)
	return hex.EncodeToString(m.Sum(nil))
}

// LireCompte lit compte.json. Absent : nil, nil. Illisible, sceau incorrect
// ou contenu invalide : ErrCompteAltere.
func LireCompte(st StockageFichier, cle []byte) (*Compte, error) {
	brut, err := st.Lire()
	if err != nil {
		return nil, err
	}
	if brut == nil {
		return nil, nil
	}
	var f fichierCompte
	if err := json.Unmarshal(brut, &f); err != nil || f.Version != 1 {
		return nil, ErrCompteAltere
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, f.Compte); err != nil {
		return nil, ErrCompteAltere
	}
	if !hmac.Equal([]byte(sceauCompte(cle, compact.Bytes())), []byte(f.Sceau)) {
		return nil, ErrCompteAltere
	}
	var c Compte
	if err := json.Unmarshal(compact.Bytes(), &c); err != nil {
		return nil, ErrCompteAltere
	}
	if _, err := ValiderIdentifiant(c.Utilisateur); err != nil || len(c.Graine) < 32 {
		return nil, ErrCompteAltere
	}
	if _, err := LireEmpreinte(c.Empreinte); err != nil {
		return nil, ErrCompteAltere
	}
	return &c, nil
}

// EcrireCompte enregistre le compte (scellé) dans st.
func EcrireCompte(st StockageFichier, cle []byte, c Compte) error {
	brut, err := json.Marshal(c)
	if err != nil {
		return err
	}
	f, err := json.MarshalIndent(fichierCompte{Version: 1, Compte: brut, Sceau: sceauCompte(cle, brut)}, "", " ")
	if err != nil {
		return err
	}
	return st.Ecrire(append(f, '\n'))
}

// NouvelleGraine : 32 octets aléatoires (base64url).
func NouvelleGraine() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// ValiderIdentifiant nettoie (espaces autour) et vérifie un identifiant.
func ValiderIdentifiant(id string) (string, error) {
	id = strings.TrimSpace(id)
	if id == "" || !utf8.ValidString(id) || utf8.RuneCountInString(id) > LongueurMaxIdentifiant {
		return "", ErrIdentifiantInvalide
	}
	for _, r := range id {
		if unicode.IsSpace(r) || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return "", ErrIdentifiantInvalide
		}
	}
	return id, nil
}

// ValiderNouveauMotDePasse vérifie la longueur d'un nouveau mot de passe.
func ValiderNouveauMotDePasse(mdp string) error {
	n := utf8.RuneCountInString(mdp)
	if n < LongueurMinMotDePasse {
		return ErrMotDePasseCourt
	}
	if n > LongueurMaxMotDePasse {
		return ErrMotDePasseLong
	}
	return nil
}

// --- Code d'installation ------------------------------------------------------------------

// alphabetCode : lettres et chiffres sans ambiguïté à la lecture (ni I, L, O,
// 0, 1). 8 caractères : environ 40 bits, avec le limiteur de tentatives.
const alphabetCode = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"

// GenererCodeInstallation renvoie un code aléatoire au format XXXX-XXXX.
func GenererCodeInstallation() (string, error) {
	var b strings.Builder
	limite := byte(256 - 256%len(alphabetCode)) // tirage sans biais
	tampon := make([]byte, 16)
	for n := 0; n < 8; {
		if _, err := rand.Read(tampon); err != nil {
			return "", err
		}
		for _, o := range tampon {
			if o >= limite || n == 8 {
				continue
			}
			if n == 4 {
				b.WriteByte('-')
			}
			b.WriteByte(alphabetCode[int(o)%len(alphabetCode)])
			n++
		}
	}
	return b.String(), nil
}

// normaliserCode : majuscules, sans espace ni tiret.
func normaliserCode(c string) string {
	c = strings.ToUpper(c)
	return strings.Map(func(r rune) rune {
		if r == '-' || unicode.IsSpace(r) {
			return -1
		}
		return r
	}, c)
}

// CodeInstallationCorrect compare un code saisi au code attendu, en temps
// constant (empreintes de même longueur) ; tirets, espaces et casse ignorés.
// Un code attendu vide n'est jamais correct.
func CodeInstallationCorrect(saisi, attendu string) bool {
	if attendu == "" || len(saisi) > 64 {
		return false
	}
	a := sha256.Sum256([]byte(normaliserCode(saisi)))
	b := sha256.Sum256([]byte(normaliserCode(attendu)))
	return subtle.ConstantTimeCompare(a[:], b[:]) == 1
}

// --- Clé de récupération ------------------------------------------------------------------

// GenererCleRecuperation renvoie une clé aléatoire (6 groupes de 4
// caractères sans ambiguïté, environ 119 bits) et son empreinte.
func GenererCleRecuperation() (cle, empreinte string, err error) {
	var b strings.Builder
	for i := range 3 {
		groupe, err := GenererCodeInstallation() // XXXX-XXXX
		if err != nil {
			return "", "", err
		}
		if i > 0 {
			b.WriteByte('-')
		}
		b.WriteString(groupe)
	}
	cle = b.String()
	return cle, EmpreinteCleRecuperation(cle), nil
}

// EmpreinteCleRecuperation : SHA-256 (hexadécimal) de la clé normalisée.
func EmpreinteCleRecuperation(cle string) string {
	h := sha256.Sum256([]byte("notes-app/recuperation\n" + normaliserCode(cle)))
	return hex.EncodeToString(h[:])
}

// CleRecuperationCorrecte compare une clé saisie à l'empreinte enregistrée,
// en temps constant. Empreinte vide : jamais correcte.
func CleRecuperationCorrecte(saisie, empreinte string) bool {
	if empreinte == "" || len(saisie) > 128 {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(EmpreinteCleRecuperation(saisie)), []byte(empreinte)) == 1
}
