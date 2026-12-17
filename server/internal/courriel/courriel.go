// Package courriel envoie les e-mails de récupération et d'alerte du compte
// par SMTP (bibliothèque standard : net/smtp et crypto/tls). Le certificat
// du serveur est toujours vérifié ; délais d'attente courts.
package courriel

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

// Sécurité de la connexion au serveur SMTP.
const (
	SecuriteTLS      = "tls"      // TLS dès la connexion (port 465 en général)
	SecuriteStartTLS = "starttls" // STARTTLS obligatoire (port 587 en général)
	SecuriteAucune   = "aucune"   // en clair (relais local uniquement)
)

// DelaiEnvoi : durée maximale d'un envoi complet (connexion comprise).
const DelaiEnvoi = 15 * time.Second

// Config : serveur SMTP et expéditeur. MotDePasse n'est jamais sérialisé
// (voir Chiffrer pour son stockage).
type Config struct {
	Serveur     string `json:"serveur"`
	Port        int    `json:"port"`
	Securite    string `json:"securite"`
	Utilisateur string `json:"utilisateur,omitempty"`
	MotDePasse  string `json:"-"`
	Expediteur  string `json:"expediteur"`
}

// Erreurs de configuration (messages destinés à l'utilisateur).
var (
	ErrServeurInvalide    = errors.New("Serveur d'e-mail invalide (nom d'hôte attendu, ex. smtp.exemple.fr).")
	ErrPortInvalide       = errors.New("Port invalide (1 à 65535 ; en général 465 ou 587).")
	ErrSecuriteInvalide   = errors.New("Sécurité invalide : tls, starttls ou aucune.")
	ErrAdresseInvalide    = errors.New("Adresse e-mail invalide.")
	ErrExpediteurInvalide = errors.New("Adresse de l'expéditeur invalide.")
	ErrChampInvalide      = errors.New("Valeur invalide (trop longue ou caractère interdit).")
)

// Etape d'un envoi en échec, pour un message lisible.
type Etape int

const (
	EtapeConnexion Etape = iota
	EtapeCertificat
	EtapeIdentification
	EtapeEnvoi
)

// Erreur d'envoi : étape et détail technique (message du serveur).
type Erreur struct {
	Etape Etape
	Err   error
}

func (e *Erreur) Error() string { return e.Err.Error() }
func (e *Erreur) Unwrap() error { return e.Err }

// champSur : ni retour à la ligne ni caractère de contrôle (injection d'en-têtes).
func champSur(s string, max int) bool {
	if len(s) > max {
		return false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// ValiderAdresse : une adresse e-mail simple (a@b.c), sans nom affiché.
func ValiderAdresse(a string) (string, error) {
	a = strings.TrimSpace(a)
	if !champSur(a, 254) {
		return "", ErrAdresseInvalide
	}
	p, err := mail.ParseAddress(a)
	if err != nil || p.Address != a || p.Name != "" || !strings.Contains(a[strings.LastIndex(a, "@")+1:], ".") {
		return "", ErrAdresseInvalide
	}
	return a, nil
}

// Valider nettoie et vérifie la configuration.
func (c Config) Valider() (Config, error) {
	c.Serveur = strings.ToLower(strings.TrimSpace(c.Serveur))
	c.Utilisateur = strings.TrimSpace(c.Utilisateur)
	c.Securite = strings.ToLower(strings.TrimSpace(c.Securite))
	if c.Serveur == "" || !champSur(c.Serveur, 253) || strings.ContainsAny(c.Serveur, " /:@") {
		return c, ErrServeurInvalide
	}
	if c.Port < 1 || c.Port > 65535 {
		return c, ErrPortInvalide
	}
	switch c.Securite {
	case SecuriteTLS, SecuriteStartTLS, SecuriteAucune:
	default:
		return c, ErrSecuriteInvalide
	}
	if !champSur(c.Utilisateur, 254) || !champSur(c.MotDePasse, 512) {
		return c, ErrChampInvalide
	}
	exp, err := ValiderAdresse(c.Expediteur)
	if err != nil {
		return c, ErrExpediteurInvalide
	}
	c.Expediteur = exp
	return c, nil
}

// Message : destinataire, sujet et texte brut (UTF-8).
type Message struct {
	A     string
	Sujet string
	Texte string
}

// racinesTest : autorités de certification des tests (nil : celles du système).
var racinesTest *x509.CertPool

func configTLS(hote string) *tls.Config {
	return &tls.Config{ServerName: hote, MinVersion: tls.VersionTLS12, RootCAs: racinesTest}
}

// classer : étape d'une erreur réseau ou TLS (certificat refusé à part).
func classer(etape Etape, err error) error {
	var inconnu x509.UnknownAuthorityError
	var nom x509.HostnameError
	var invalide x509.CertificateInvalidError
	var verif *tls.CertificateVerificationError
	if errors.As(err, &inconnu) || errors.As(err, &nom) || errors.As(err, &invalide) || errors.As(err, &verif) {
		return &Erreur{EtapeCertificat, err}
	}
	return &Erreur{etape, err}
}

// Envoyer envoie m avec la configuration c, en DelaiEnvoi au plus.
func Envoyer(ctx context.Context, c Config, m Message) error {
	c, err := c.Valider()
	if err != nil {
		return err
	}
	a, err := ValiderAdresse(m.A)
	if err != nil {
		return err
	}
	ctx, annuler := context.WithTimeout(ctx, DelaiEnvoi)
	defer annuler()
	echeance, _ := ctx.Deadline()
	adresse := net.JoinHostPort(c.Serveur, strconv.Itoa(c.Port))
	d := &net.Dialer{Timeout: 10 * time.Second}
	var conn net.Conn
	if c.Securite == SecuriteTLS {
		conn, err = (&tls.Dialer{NetDialer: d, Config: configTLS(c.Serveur)}).DialContext(ctx, "tcp", adresse)
	} else {
		conn, err = d.DialContext(ctx, "tcp", adresse)
	}
	if err != nil {
		return classer(EtapeConnexion, err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(echeance)
	// Annulation : la connexion est coupée, l'appel bloqué échoue aussitôt.
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	defer stop()

	cl, err := smtp.NewClient(conn, c.Serveur)
	if err != nil {
		return &Erreur{EtapeConnexion, err}
	}
	defer cl.Close()
	if err := cl.Hello("localhost"); err != nil {
		return &Erreur{EtapeConnexion, err}
	}
	if c.Securite == SecuriteStartTLS {
		if ok, _ := cl.Extension("STARTTLS"); !ok {
			return &Erreur{EtapeConnexion, errors.New("le serveur ne propose pas STARTTLS")}
		}
		if err := cl.StartTLS(configTLS(c.Serveur)); err != nil {
			return classer(EtapeConnexion, err)
		}
	}
	if c.Utilisateur != "" {
		// net/smtp refuse d'envoyer le mot de passe en clair hors TLS (sauf
		// vers localhost).
		if err := cl.Auth(smtp.PlainAuth("", c.Utilisateur, c.MotDePasse, c.Serveur)); err != nil {
			return &Erreur{EtapeIdentification, err}
		}
	}
	if err := cl.Mail(c.Expediteur); err != nil {
		return &Erreur{EtapeEnvoi, err}
	}
	if err := cl.Rcpt(a); err != nil {
		return &Erreur{EtapeEnvoi, err}
	}
	w, err := cl.Data()
	if err != nil {
		return &Erreur{EtapeEnvoi, err}
	}
	if _, err := w.Write(composer(c.Expediteur, a, m, time.Now())); err != nil {
		return &Erreur{EtapeEnvoi, err}
	}
	if err := w.Close(); err != nil {
		return &Erreur{EtapeEnvoi, err}
	}
	_ = cl.Quit()
	return nil
}

// composer produit le message complet (en-têtes + texte quoted-printable).
func composer(de, a string, m Message, maintenant time.Time) []byte {
	var b bytes.Buffer
	id := make([]byte, 12)
	_, _ = rand.Read(id)
	domaine := de[strings.LastIndex(de, "@")+1:]
	sujet := strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, m.Sujet)
	fmt.Fprintf(&b, "From: Notes <%s>\r\n", de)
	fmt.Fprintf(&b, "To: <%s>\r\n", a)
	fmt.Fprintf(&b, "Subject: %s\r\n", mime.QEncoding.Encode("utf-8", sujet))
	fmt.Fprintf(&b, "Date: %s\r\n", maintenant.Format(time.RFC1123Z))
	fmt.Fprintf(&b, "Message-ID: <%s@%s>\r\n", base64.RawURLEncoding.EncodeToString(id), domaine)
	b.WriteString("MIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\nAuto-Submitted: auto-generated\r\n\r\n")
	qp := quotedprintable.NewWriter(&b)
	_, _ = qp.Write([]byte(strings.ReplaceAll(strings.ReplaceAll(m.Texte, "\r\n", "\n"), "\n", "\r\n")))
	_ = qp.Close()
	b.WriteString("\r\n")
	return b.Bytes()
}

// --- Chiffrement du mot de passe SMTP stocké ---------------------------------------------

// Chiffrer chiffre clair (AES-256-GCM, nonce aléatoire) avec une clé de 32
// octets ; résultat en base64url. "" → "".
func Chiffrer(cle []byte, clair string) (string, error) {
	if clair == "" {
		return "", nil
	}
	aead, err := aeadPour(cle)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(aead.Seal(nonce, nonce, []byte(clair), []byte("notes-app/smtp"))), nil
}

// Dechiffrer : inverse de Chiffrer ; erreur si la clé ne correspond pas.
func Dechiffrer(cle []byte, chiffre string) (string, error) {
	if chiffre == "" {
		return "", nil
	}
	aead, err := aeadPour(cle)
	if err != nil {
		return "", err
	}
	brut, err := base64.RawURLEncoding.DecodeString(chiffre)
	if err != nil || len(brut) < aead.NonceSize() {
		return "", errors.New("mot de passe SMTP enregistré illisible")
	}
	clair, err := aead.Open(nil, brut[:aead.NonceSize()], brut[aead.NonceSize():], []byte("notes-app/smtp"))
	if err != nil {
		return "", errors.New("mot de passe SMTP enregistré illisible (NOTES_CLE_SECRETE changée ?)")
	}
	return string(clair), nil
}

func aeadPour(cle []byte) (cipher.AEAD, error) {
	if len(cle) != 32 {
		return nil, errors.New("clé de chiffrement invalide")
	}
	bloc, err := aes.NewCipher(cle)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(bloc)
}
