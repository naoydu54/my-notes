package courriel

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"errors"
	"math/big"
	"mime/quotedprintable"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// fauxSMTP : serveur SMTP minimal pour les tests (EHLO, STARTTLS, AUTH
// PLAIN, MAIL, RCPT, DATA, QUIT).
type fauxSMTP struct {
	ln       net.Listener
	certTLS  *tls.Config // non nil : STARTTLS proposé
	exigeTLS bool        // TLS implicite
	mu       sync.Mutex
	recus    []string
	auth     string
	refuser  bool // refuse l'identification
}

func demarrerFaux(t *testing.T, f *fauxSMTP) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if f.exigeTLS {
		ln = tls.NewListener(ln, f.certTLS)
	}
	f.ln = ln
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go f.servir(c)
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

func (f *fauxSMTP) servir(c net.Conn) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	r, w := bufio.NewReader(c), bufio.NewWriter(c)
	dire := func(s string) { w.WriteString(s + "\r\n"); w.Flush() }
	dire("220 faux ESMTP")
	enTLS := f.exigeTLS
	for {
		ligne, err := r.ReadString('\n')
		if err != nil {
			return
		}
		ligne = strings.TrimRight(ligne, "\r\n")
		cmd := strings.ToUpper(strings.SplitN(ligne, " ", 2)[0])
		switch cmd {
		case "EHLO", "HELO":
			w.WriteString("250-faux\r\n")
			if f.certTLS != nil && !enTLS {
				w.WriteString("250-STARTTLS\r\n")
			}
			dire("250 AUTH PLAIN")
		case "STARTTLS":
			dire("220 go")
			tc := tls.Server(c, f.certTLS)
			if err := tc.Handshake(); err != nil {
				return
			}
			c, enTLS = tc, true
			r, w = bufio.NewReader(tc), bufio.NewWriter(tc)
			dire = func(s string) { w.WriteString(s + "\r\n"); w.Flush() }
		case "AUTH":
			b, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(ligne, "AUTH PLAIN "))
			f.mu.Lock()
			f.auth = string(b)
			f.mu.Unlock()
			if f.refuser {
				dire("535 5.7.8 Authentication credentials invalid")
			} else {
				dire("235 ok")
			}
		case "MAIL", "RCPT", "RSET", "NOOP":
			dire("250 ok")
		case "DATA":
			dire("354 go")
			var corps strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				corps.WriteString(l)
			}
			f.mu.Lock()
			f.recus = append(f.recus, corps.String())
			f.mu.Unlock()
			dire("250 reçu")
		case "QUIT":
			dire("221 bye")
			return
		default:
			dire("502 non")
		}
	}
}

// certificatTest : certificat auto-signé pour 127.0.0.1 et sa racine.
func certificatTest(t *testing.T) (*tls.Config, *x509.CertPool) {
	t.Helper()
	cle, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	modele := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, modele, modele, &cle.PublicKey, cle)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: cle}}}, pool
}

func configTest(port int, securite string) Config {
	return Config{Serveur: "127.0.0.1", Port: port, Securite: securite, Expediteur: "notes@exemple.fr"}
}

func message() Message {
	return Message{A: "moi@exemple.fr", Sujet: "Récupération du compte", Texte: "Bonjour,\nlien : https://notes.exemple.fr/#recuperation=abc\n"}
}

func TestEnvoiEnClairAvecIdentification(t *testing.T) {
	f := &fauxSMTP{}
	port := demarrerFaux(t, f)
	c := configTest(port, SecuriteAucune)
	c.Utilisateur, c.MotDePasse = "compte", "secret-smtp"
	if err := Envoyer(context.Background(), c, message()); err != nil {
		t.Fatal(err)
	}
	if len(f.recus) != 1 || f.auth != "\x00compte\x00secret-smtp" {
		t.Fatalf("reçus %d, auth %q", len(f.recus), f.auth)
	}
	m := f.recus[0]
	if !strings.Contains(m, "To: <moi@exemple.fr>") || !strings.Contains(m, "Subject: =?utf-8?q?R=C3=A9cup") {
		t.Errorf("en-têtes inattendus :\n%s", m)
	}
	_, corps, _ := strings.Cut(m, "\r\n\r\n")
	texte, _ := readAllQP(corps)
	if !strings.Contains(texte, "#recuperation=abc") {
		t.Errorf("corps : %q", texte)
	}
}

func readAllQP(s string) (string, error) {
	var b strings.Builder
	r := quotedprintable.NewReader(strings.NewReader(s))
	buf := make([]byte, 512)
	for {
		n, err := r.Read(buf)
		b.Write(buf[:n])
		if err != nil {
			return b.String(), nil
		}
	}
}

func TestIdentificationRefusee(t *testing.T) {
	f := &fauxSMTP{refuser: true}
	port := demarrerFaux(t, f)
	c := configTest(port, SecuriteAucune)
	c.Utilisateur, c.MotDePasse = "compte", "faux"
	err := Envoyer(context.Background(), c, message())
	var e *Erreur
	if !errors.As(err, &e) || e.Etape != EtapeIdentification || !strings.Contains(err.Error(), "535") {
		t.Fatalf("erreur d'identification attendue, obtenu %v", err)
	}
}

func TestStartTLSEtCertificat(t *testing.T) {
	certTLS, pool := certificatTest(t)
	f := &fauxSMTP{certTLS: certTLS}
	port := demarrerFaux(t, f)

	// Certificat inconnu : refusé (jamais d'InsecureSkipVerify).
	err := Envoyer(context.Background(), configTest(port, SecuriteStartTLS), message())
	var e *Erreur
	if !errors.As(err, &e) || e.Etape != EtapeCertificat {
		t.Fatalf("certificat inconnu : refus attendu, obtenu %v", err)
	}

	racinesTest = pool
	defer func() { racinesTest = nil }()
	if err := Envoyer(context.Background(), configTest(port, SecuriteStartTLS), message()); err != nil {
		t.Fatal(err)
	}
	if len(f.recus) != 1 {
		t.Fatalf("reçus : %d", len(f.recus))
	}

	// TLS implicite.
	f2 := &fauxSMTP{certTLS: certTLS, exigeTLS: true}
	port2 := demarrerFaux(t, f2)
	if err := Envoyer(context.Background(), configTest(port2, SecuriteTLS), message()); err != nil {
		t.Fatal(err)
	}
}

func TestStartTLSAbsent(t *testing.T) {
	port := demarrerFaux(t, &fauxSMTP{})
	err := Envoyer(context.Background(), configTest(port, SecuriteStartTLS), message())
	if err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Fatalf("STARTTLS exigé : %v", err)
	}
}

func TestServeurInjoignableEtDelai(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	err := Envoyer(context.Background(), configTest(port, SecuriteAucune), message())
	var e *Erreur
	if !errors.As(err, &e) || e.Etape != EtapeConnexion {
		t.Fatalf("connexion refusée attendue : %v", err)
	}
	// Serveur muet : l'annulation du contexte coupe l'attente.
	muet, _ := net.Listen("tcp", "127.0.0.1:0")
	defer muet.Close()
	go func() {
		for {
			c, err := muet.Accept()
			if err != nil {
				return
			}
			defer c.Close()
		}
	}()
	ctx, annuler := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer annuler()
	debut := time.Now()
	if err := Envoyer(ctx, configTest(muet.Addr().(*net.TCPAddr).Port, SecuriteAucune), message()); err == nil {
		t.Fatal("erreur attendue")
	}
	if time.Since(debut) > 3*time.Second {
		t.Fatal("délai non respecté")
	}
}

func TestValidation(t *testing.T) {
	bonne := Config{Serveur: "smtp.exemple.fr", Port: 587, Securite: "STARTTLS", Expediteur: "a@exemple.fr"}
	if _, err := bonne.Valider(); err != nil {
		t.Fatal(err)
	}
	for _, c := range []Config{
		{Serveur: "", Port: 587, Securite: "tls", Expediteur: "a@exemple.fr"},
		{Serveur: "smtp.exemple.fr", Port: 0, Securite: "tls", Expediteur: "a@exemple.fr"},
		{Serveur: "smtp.exemple.fr", Port: 587, Securite: "ssl", Expediteur: "a@exemple.fr"},
		{Serveur: "smtp.exemple.fr", Port: 587, Securite: "tls", Expediteur: "a@exemple.fr\r\nBcc: x@y.z"},
		{Serveur: "smtp.exemple.fr", Port: 587, Securite: "tls", Expediteur: "Nom <a@exemple.fr>"},
		{Serveur: "smtp.exemple.fr", Port: 587, Securite: "tls", Expediteur: "a@exemple.fr", Utilisateur: "x\ny"},
	} {
		if _, err := c.Valider(); err == nil {
			t.Errorf("refus attendu : %+v", c)
		}
	}
	for _, a := range []string{"moi@exemple", "pas une adresse", "a@b.fr\nBcc: c@d.fr", ""} {
		if _, err := ValiderAdresse(a); err == nil {
			t.Errorf("%q accepté", a)
		}
	}
}

func TestChiffrement(t *testing.T) {
	cle := make([]byte, 32)
	_, _ = rand.Read(cle)
	c, err := Chiffrer(cle, "mot de passe SMTP")
	if err != nil || c == "" || strings.Contains(c, "SMTP") {
		t.Fatalf("%q %v", c, err)
	}
	c2, _ := Chiffrer(cle, "mot de passe SMTP")
	if c == c2 {
		t.Error("nonce aléatoire attendu")
	}
	if v, err := Dechiffrer(cle, c); err != nil || v != "mot de passe SMTP" {
		t.Fatalf("%q %v", v, err)
	}
	autre := make([]byte, 32)
	if _, err := Dechiffrer(autre, c); err == nil {
		t.Error("une autre clé ne doit pas déchiffrer")
	}
	if v, err := Dechiffrer(cle, ""); err != nil || v != "" {
		t.Error("vide → vide")
	}
}
