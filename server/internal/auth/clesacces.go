package auth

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
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
)

// Clés d'accès (passkeys, WebAuthn) : connexion par Face ID, Touch ID,
// empreinte digitale ou clé de sécurité, sans mot de passe.
//
//   - Vérification de l'utilisateur exigée (userVerification « required ») :
//     la clé d'accès suffit seule, elle vaut mot de passe + second facteur.
//   - Clés « découvrables » (residentKey « required ») : la connexion ne
//     demande pas l'identifiant, et le serveur n'envoie jamais la liste des
//     clés enregistrées à un visiteur anonyme.
//   - Défis aléatoires, à usage unique, valables DureeDefi, gardés en mémoire
//     en nombre borné ; un défi d'enregistrement est lié à la session qui l'a
//     demandé.
//   - Stockage : .notes-app/cles-acces.json (clés publiques, compteurs, noms ;
//     rien de secret), scellé par un HMAC dont la clé est dérivée de
//     l'identifiant et de NOTES_CLE_SECRETE (pas du mot de passe ni du TOTP :
//     les changer ne retire pas les clés d'accès). Avec NOTES_CLE_SECRETE,
//     pouvoir écrire dans le volume ne suffit pas pour ajouter une clé ; la
//     changer rend les clés enregistrées inutilisables (à enregistrer de
//     nouveau).

// DureeDefi : validité d'un défi (enregistrement ou connexion).
const DureeDefi = 2 * time.Minute

// MaxClesAcces : nombre maximal de clés d'accès enregistrées.
const MaxClesAcces = 20

// LongueurMaxNomCleAcces : longueur maximale du nom d'une clé (caractères).
const LongueurMaxNomCleAcces = 60

const (
	maxDefisConnexion      = 64
	maxDefisEnregistrement = 8
)

// Erreurs (messages destinés à l'utilisateur, traduits par le serveur web).
var (
	ErrDefiInconnu            = errors.New("Demande expirée ou déjà utilisée : recommencez.")
	ErrCleAccesRefusee        = errors.New("Clé d'accès refusée.")
	ErrCleAccesIntrouvable    = errors.New("Clé d'accès introuvable.")
	ErrTropDeClesAcces        = fmt.Errorf("Trop de clés d'accès : %d au plus ; supprimez-en d'abord.", MaxClesAcces)
	ErrNomCleAccesInvalide    = fmt.Errorf("Nom invalide : %d caractères au plus, sans caractère invisible.", LongueurMaxNomCleAcces)
	ErrClesAccesIndisponibles = errors.New("Clés d'accès indisponibles sur ce serveur.")
	errFichierClesAltere      = errors.New("fichier des clés d'accès altéré, ou NOTES_CLE_SECRETE / NOTES_UTILISATEUR changés : clés ignorées")
)

// InfoCleAcces : description d'une clé pour l'interface.
type InfoCleAcces struct {
	ID           string    `json:"id"`
	Nom          string    `json:"nom"`
	Creee        time.Time `json:"creee"`
	Utilisee     time.Time `json:"derniereUtilisation,omitzero"`
	Synchronisee bool      `json:"synchronisee"` // copiable entre appareils (trousseau iCloud, Google…)
	Alerte       bool      `json:"alerte"`       // compteur de signatures en régression déjà constaté
}

type cleStockee struct {
	ID          string    `json:"id"`          // identifiant de la clé (base64url)
	ClePublique string    `json:"clePublique"` // clé publique COSE (base64url)
	Compteur    uint32    `json:"compteur"`
	Transports  []string  `json:"transports,omitempty"`
	Nom         string    `json:"nom"`
	Creee       time.Time `json:"creee"`
	Utilisee    time.Time `json:"derniereUtilisation,omitzero"`
	AAGUID      string    `json:"aaguid,omitempty"` // hexadécimal
	Attestation string    `json:"attestation,omitempty"`
	Format      string    `json:"format,omitempty"`
	Drapeaux    uint8     `json:"drapeaux"` // UP, UV, BE, BS (octet de l'authentificateur)
	Attachement string    `json:"attachement,omitempty"`
	Alerte      bool      `json:"alerte,omitempty"`
}

func (c cleStockee) info() InfoCleAcces {
	f := webauthn.CredentialFlagsFromMsgpByte(c.Drapeaux)
	return InfoCleAcces{ID: c.ID, Nom: c.Nom, Creee: c.Creee, Utilisee: c.Utilisee, Synchronisee: f.BackupEligible, Alerte: c.Alerte}
}

func (c cleStockee) credential() (webauthn.Credential, bool) {
	id, err1 := base64.RawURLEncoding.DecodeString(c.ID)
	pk, err2 := base64.RawURLEncoding.DecodeString(c.ClePublique)
	aaguid, err3 := hex.DecodeString(c.AAGUID)
	if err1 != nil || err2 != nil || err3 != nil || len(id) == 0 || len(pk) == 0 {
		return webauthn.Credential{}, false
	}
	tr := make([]protocol.AuthenticatorTransport, 0, len(c.Transports))
	for _, t := range c.Transports {
		tr = append(tr, protocol.AuthenticatorTransport(t))
	}
	return webauthn.Credential{
		ID: id, PublicKey: pk, AttestationType: c.Attestation, AttestationFormat: c.Format, Transport: tr,
		Flags: webauthn.CredentialFlagsFromMsgpByte(c.Drapeaux),
		Authenticator: webauthn.Authenticator{
			AAGUID: aaguid, SignCount: c.Compteur, Attachment: protocol.AuthenticatorAttachment(c.Attachement),
		},
	}, true
}

// fichierClesAcces : format du fichier. Sceau = HMAC-SHA256 (hexadécimal)
// de la forme compacte de Cles.
type fichierClesAcces struct {
	Version int             `json:"version"`
	Cles    json.RawMessage `json:"cles"`
	Sceau   string          `json:"sceau"`
}

type typeDefi int

const (
	defiConnexion typeDefi = iota
	defiEnregistrement
)

type defi struct {
	type_   typeDefi
	donnees webauthn.SessionData
	expire  time.Time
	session string // identifiant public de la session (enregistrement)
}

// ClesAcces : magasin des clés d'accès et cérémonies WebAuthn en cours.
type ClesAcces struct {
	wa          *webauthn.WebAuthn
	stockage    StockageFichier // nil : en mémoire seulement (tests)
	cle         []byte          // clé HMAC du fichier
	handle      []byte          // identifiant WebAuthn du compte (user handle)
	utilisateur string

	mu         sync.Mutex
	cles       []cleStockee
	defis      map[string]*defi
	maintenant func() time.Time
}

// RPID renvoie l'identifiant de la partie de confiance (RP ID) tiré de
// l'origine publique : son nom d'hôte, sans port. Une adresse IP ne convient
// pas (WebAuthn exige un nom de domaine ; « localhost » est admis).
func RPID(origine string) (string, error) {
	u, err := url.Parse(origine)
	if err != nil || u.Hostname() == "" {
		return "", errors.New("origine publique invalide")
	}
	h := strings.ToLower(u.Hostname())
	if _, err := netip.ParseAddr(h); err == nil {
		return "", errors.New("l'origine publique est une adresse IP : les clés d'accès exigent un nom de domaine (ou localhost)")
	}
	if err := protocol.ValidateRPID(h); err != nil {
		return "", fmt.Errorf("nom d'hôte inutilisable pour les clés d'accès : %w", err)
	}
	return h, nil
}

// NouvellesClesAcces prépare le magasin : origine publique (ex.
// https://notes.exemple.fr), identifiant du compte, clé HMAC (voir
// DeriverCle, libellé « cles-acces », sans mot de passe ni TOTP) et
// stockage. Appeler ensuite Charger.
func NouvellesClesAcces(origine, utilisateur string, cle []byte, st StockageFichier) (*ClesAcces, error) {
	rpid, err := RPID(origine)
	if err != nil {
		return nil, err
	}
	delai := webauthn.TimeoutConfig{Enforce: true, Timeout: DureeDefi, TimeoutUVD: DureeDefi}
	wa, err := webauthn.New(&webauthn.Config{
		RPID:                  rpid,
		RPDisplayName:         "Notes",
		RPOrigins:             []string{origine},
		AttestationPreference: protocol.PreferNoAttestation,
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey:        protocol.ResidentKeyRequirementRequired,
			RequireResidentKey: protocol.ResidentKeyRequired(),
			UserVerification:   protocol.VerificationRequired,
		},
		Timeouts: webauthn.TimeoutsConfig{Login: delai, Registration: delai},
	})
	if err != nil {
		return nil, err
	}
	m := hmac.New(sha256.New, cle)
	m.Write([]byte("identifiant-webauthn"))
	return &ClesAcces{
		wa: wa, stockage: st, cle: bytes.Clone(cle), handle: m.Sum(nil), utilisateur: utilisateur,
		defis: make(map[string]*defi), maintenant: time.Now,
	}, nil
}

// Reinitialiser change l'identifiant du compte et la clé HMAC (compte créé
// depuis l'interface pendant que le serveur tourne), oublie les défis en
// cours, puis relit le fichier avec la nouvelle clé (des clés scellées avec
// une autre clé sont ignorées, voir Charger).
func (c *ClesAcces) Reinitialiser(utilisateur string, cle []byte) error {
	m := hmac.New(sha256.New, cle)
	m.Write([]byte("identifiant-webauthn"))
	c.mu.Lock()
	c.utilisateur, c.cle, c.handle = utilisateur, bytes.Clone(cle), m.Sum(nil)
	clear(c.defis)
	c.mu.Unlock()
	return c.Charger()
}

func (c *ClesAcces) sceau(cles []byte) string {
	m := hmac.New(sha256.New, c.cle)
	m.Write([]byte("cles-acces/v1\n"))
	m.Write(cles)
	return hex.EncodeToString(m.Sum(nil))
}

// Charger lit le fichier des clés. Fichier absent : aucune clé. Fichier
// illisible ou sceau incorrect : aucune clé, et une erreur (à journaliser) ;
// le prochain enregistrement remplacera le fichier.
func (c *ClesAcces) Charger() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cles = nil
	if c.stockage == nil {
		return nil
	}
	brut, err := c.stockage.Lire()
	if err != nil || brut == nil {
		return err
	}
	var f fichierClesAcces
	if err := json.Unmarshal(brut, &f); err != nil || f.Version != 1 {
		return errors.New("fichier des clés d'accès illisible : clés ignorées")
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, f.Cles); err != nil {
		return errFichierClesAltere
	}
	if !hmac.Equal([]byte(c.sceau(compact.Bytes())), []byte(f.Sceau)) {
		return errFichierClesAltere
	}
	var cles []cleStockee
	if err := json.Unmarshal(compact.Bytes(), &cles); err != nil {
		return errFichierClesAltere
	}
	for _, k := range cles {
		if _, ok := k.credential(); ok && len(c.cles) < MaxClesAcces {
			c.cles = append(c.cles, k)
		}
	}
	return nil
}

// enregistrerVerrouille écrit le fichier (c.mu verrouillé).
func (c *ClesAcces) enregistrerVerrouille(cles []cleStockee) error {
	if cles == nil {
		cles = []cleStockee{}
	}
	if c.stockage == nil {
		c.cles = cles
		return nil
	}
	brut, err := json.Marshal(cles)
	if err != nil {
		return err
	}
	f, err := json.MarshalIndent(fichierClesAcces{Version: 1, Cles: brut, Sceau: c.sceau(brut)}, "", " ")
	if err != nil {
		return err
	}
	if err := c.stockage.Ecrire(append(f, '\n')); err != nil {
		return err
	}
	c.cles = cles
	return nil
}

// Nombre : nombre de clés enregistrées.
func (c *ClesAcces) Nombre() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.cles)
}

// Lister renvoie les clés, de la plus ancienne à la plus récente.
func (c *ClesAcces) Lister() []InfoCleAcces {
	c.mu.Lock()
	defer c.mu.Unlock()
	liste := make([]InfoCleAcces, 0, len(c.cles))
	for _, k := range c.cles {
		liste = append(liste, k.info())
	}
	return liste
}

// ValiderNomCleAcces nettoie et vérifie un nom de clé.
func ValiderNomCleAcces(nom string) (string, error) {
	nom = strings.TrimSpace(nom)
	if nom == "" || !utf8.ValidString(nom) || utf8.RuneCountInString(nom) > LongueurMaxNomCleAcces {
		return "", ErrNomCleAccesInvalide
	}
	for _, r := range nom {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return "", ErrNomCleAccesInvalide
		}
	}
	return nom, nil
}

// Renommer change le nom d'une clé.
func (c *ClesAcces) Renommer(id, nom string) error {
	nom, err := ValiderNomCleAcces(nom)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	i := slices.IndexFunc(c.cles, func(k cleStockee) bool { return k.ID == id })
	if i < 0 {
		return ErrCleAccesIntrouvable
	}
	cles := slices.Clone(c.cles)
	cles[i].Nom = nom
	return c.enregistrerVerrouille(cles)
}

// Supprimer retire une clé.
func (c *ClesAcces) Supprimer(id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	i := slices.IndexFunc(c.cles, func(k cleStockee) bool { return k.ID == id })
	if i < 0 {
		return ErrCleAccesIntrouvable
	}
	return c.enregistrerVerrouille(slices.Delete(slices.Clone(c.cles), i, i+1))
}

// --- Utilisateur au sens de la bibliothèque WebAuthn ------------------------------------

type utilisateurWA struct {
	handle []byte
	nom    string
	creds  []webauthn.Credential
}

func (u utilisateurWA) WebAuthnID() []byte                         { return u.handle }
func (u utilisateurWA) WebAuthnName() string                       { return u.nom }
func (u utilisateurWA) WebAuthnDisplayName() string                { return u.nom }
func (u utilisateurWA) WebAuthnCredentials() []webauthn.Credential { return u.creds }

func (c *ClesAcces) utilisateurVerrouille() utilisateurWA {
	u := utilisateurWA{handle: c.handle, nom: c.utilisateur}
	for _, k := range c.cles {
		if cr, ok := k.credential(); ok {
			u.creds = append(u.creds, cr)
		}
	}
	return u
}

// --- Défis ------------------------------------------------------------------------------

func nouvelleCeremonie() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// ajouterDefiVerrouille garde le défi en mémoire ; au-delà de la limite de
// son type, les défis expirés puis les plus anciens sont oubliés.
func (c *ClesAcces) ajouterDefiVerrouille(d *defi) (string, error) {
	now := c.maintenant()
	limite := maxDefisConnexion
	if d.type_ == defiEnregistrement {
		limite = maxDefisEnregistrement
	}
	n := 0
	for k, v := range c.defis {
		if !now.Before(v.expire) {
			delete(c.defis, k)
		} else if v.type_ == d.type_ {
			n++
		}
	}
	for ; n >= limite; n-- {
		var plusAncien string
		var t time.Time
		for k, v := range c.defis {
			if v.type_ == d.type_ && (plusAncien == "" || v.expire.Before(t)) {
				plusAncien, t = k, v.expire
			}
		}
		delete(c.defis, plusAncien)
	}
	id, err := nouvelleCeremonie()
	if err != nil {
		return "", err
	}
	c.defis[id] = d
	return id, nil
}

// prendreDefiVerrouille retire et renvoie le défi (usage unique), s'il existe,
// est du bon type et n'a pas expiré.
func (c *ClesAcces) prendreDefiVerrouille(id string, t typeDefi) (*defi, bool) {
	d, ok := c.defis[id]
	if !ok {
		return nil, false
	}
	delete(c.defis, id)
	if d.type_ != t || !c.maintenant().Before(d.expire) {
		return nil, false
	}
	return d, true
}

// --- Enregistrement ---------------------------------------------------------------------

// DebutEnregistrement prépare l'enregistrement d'une nouvelle clé pour la
// session sessionID (identifiant public). L'appelant a déjà vérifié la
// session ET le mot de passe (et le code TOTP). Renvoie les options à
// passer à navigator.credentials.create et l'identifiant de la cérémonie.
func (c *ClesAcces) DebutEnregistrement(sessionID string) (*protocol.CredentialCreation, string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.cles) >= MaxClesAcces {
		return nil, "", ErrTropDeClesAcces
	}
	u := c.utilisateurVerrouille()
	var exclure []protocol.CredentialDescriptor
	for _, cr := range u.creds {
		exclure = append(exclure, cr.Descriptor())
	}
	options, donnees, err := c.wa.BeginRegistration(u,
		webauthn.WithExclusions(exclure),
		webauthn.WithConveyancePreference(protocol.PreferNoAttestation))
	if err != nil {
		return nil, "", err
	}
	id, err := c.ajouterDefiVerrouille(&defi{
		type_: defiEnregistrement, donnees: *donnees, expire: c.maintenant().Add(DureeDefi), session: sessionID,
	})
	if err != nil {
		return nil, "", err
	}
	return options, id, nil
}

// FinEnregistrement vérifie la réponse de l'authentificateur (JSON de
// PublicKeyCredential) et enregistre la clé sous le nom donné.
func (c *ClesAcces) FinEnregistrement(sessionID, ceremonie, nom string, reponse []byte) (InfoCleAcces, error) {
	nom, err := ValiderNomCleAcces(nom)
	if err != nil {
		return InfoCleAcces{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	d, ok := c.prendreDefiVerrouille(ceremonie, defiEnregistrement)
	if !ok || sessionID == "" || d.session != sessionID {
		return InfoCleAcces{}, ErrDefiInconnu
	}
	if len(c.cles) >= MaxClesAcces {
		return InfoCleAcces{}, ErrTropDeClesAcces
	}
	analyse, err := protocol.ParseCredentialCreationResponseBytes(reponse)
	if err != nil {
		return InfoCleAcces{}, fmt.Errorf("%w (%v)", ErrCleAccesRefusee, err)
	}
	cr, err := c.wa.CreateCredential(c.utilisateurVerrouille(), d.donnees, analyse)
	if err != nil {
		return InfoCleAcces{}, fmt.Errorf("%w (%v)", ErrCleAccesRefusee, err)
	}
	id := base64.RawURLEncoding.EncodeToString(cr.ID)
	if slices.ContainsFunc(c.cles, func(k cleStockee) bool { return k.ID == id }) {
		return InfoCleAcces{}, fmt.Errorf("%w (clé déjà enregistrée)", ErrCleAccesRefusee)
	}
	k := cleStockee{
		ID: id, ClePublique: base64.RawURLEncoding.EncodeToString(cr.PublicKey), Compteur: cr.Authenticator.SignCount,
		Nom: nom, Creee: c.maintenant().UTC(), AAGUID: hex.EncodeToString(cr.Authenticator.AAGUID),
		Attestation: cr.AttestationType, Format: cr.AttestationFormat, Drapeaux: cr.Flags.MsgpByte(),
		Attachement: string(cr.Authenticator.Attachment),
	}
	for _, t := range cr.Transport {
		if len(k.Transports) < 8 && len(t) <= 32 {
			k.Transports = append(k.Transports, string(t))
		}
	}
	if err := c.enregistrerVerrouille(append(slices.Clone(c.cles), k)); err != nil {
		return InfoCleAcces{}, err
	}
	return k.info(), nil
}

// --- Connexion --------------------------------------------------------------------------

// DebutConnexion prépare une connexion par clé d'accès (clé découvrable :
// aucune liste de clés n'est envoyée). Renvoie les options pour
// navigator.credentials.get et l'identifiant de la cérémonie.
func (c *ClesAcces) DebutConnexion() (*protocol.CredentialAssertion, string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	options, donnees, err := c.wa.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return nil, "", err
	}
	id, err := c.ajouterDefiVerrouille(&defi{type_: defiConnexion, donnees: *donnees, expire: c.maintenant().Add(DureeDefi)})
	if err != nil {
		return nil, "", err
	}
	return options, id, nil
}

// ResultatConnexionCle : clé utilisée ; Alerte est vrai si son compteur de
// signatures a régressé (possible copie de la clé, à signaler).
type ResultatConnexionCle struct {
	Cle    InfoCleAcces
	Alerte bool
}

// FinConnexion vérifie la réponse de l'authentificateur. Toute erreur est un
// échec de connexion (à compter par le limiteur).
func (c *ClesAcces) FinConnexion(ceremonie string, reponse []byte) (ResultatConnexionCle, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, ok := c.prendreDefiVerrouille(ceremonie, defiConnexion)
	if !ok {
		return ResultatConnexionCle{}, ErrDefiInconnu
	}
	analyse, err := protocol.ParseCredentialRequestResponseBytes(reponse)
	if err != nil {
		return ResultatConnexionCle{}, fmt.Errorf("%w (%v)", ErrCleAccesRefusee, err)
	}
	u := c.utilisateurVerrouille()
	if len(u.creds) == 0 {
		return ResultatConnexionCle{}, fmt.Errorf("%w (aucune clé enregistrée)", ErrCleAccesRefusee)
	}
	trouver := func(_, handle []byte) (webauthn.User, error) {
		if !hmac.Equal(handle, u.handle) {
			return nil, errors.New("compte inconnu")
		}
		return u, nil
	}
	_, cr, err := c.wa.ValidatePasskeyLogin(trouver, d.donnees, analyse)
	if err != nil {
		return ResultatConnexionCle{}, fmt.Errorf("%w (%v)", ErrCleAccesRefusee, err)
	}
	id := base64.RawURLEncoding.EncodeToString(cr.ID)
	i := slices.IndexFunc(c.cles, func(k cleStockee) bool { return k.ID == id })
	if i < 0 {
		return ResultatConnexionCle{}, ErrCleAccesRefusee
	}
	cles := slices.Clone(c.cles)
	k := &cles[i]
	// Compteur : une régression (hors clés synchronisées, dont le compteur
	// reste à 0) peut signaler une copie de la clé. On le signale sans
	// bloquer (recommandation WebAuthn) ; le compteur n'est pas reculé.
	alerte := cr.Authenticator.CloneWarning
	if alerte {
		k.Alerte = true
	} else {
		k.Compteur = cr.Authenticator.SignCount
	}
	k.Drapeaux = cr.Flags.MsgpByte()
	k.Utilisee = c.maintenant().UTC()
	if err := c.enregistrerVerrouille(cles); err != nil {
		// La connexion est valide ; seule la mise à jour du compteur échoue.
		c.cles = cles
		return ResultatConnexionCle{Cle: k.info(), Alerte: alerte}, nil
	}
	return ResultatConnexionCle{Cle: k.info(), Alerte: alerte}, nil
}
