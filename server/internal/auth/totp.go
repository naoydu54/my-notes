package auth

import (
	"crypto/subtle"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
)

// TOTP vérifie les codes de double authentification (RFC 6238 : 6 chiffres,
// 30 s, SHA-1, compatible avec les applications d'authentification courantes).
// Un code déjà accepté ne peut pas être réutilisé (protection contre le rejeu).
type TOTP struct {
	secret     string
	mu         sync.Mutex
	dernierPas int64 // dernier pas de temps accepté
}

const totpPeriode = 30

// NouveauTOTP prépare la vérification ; le secret est en base32.
func NouveauTOTP(secret string) (*TOTP, error) {
	t := &TOTP{secret: secret}
	// Vérifie que le secret est utilisable en générant un code.
	if _, err := t.codePour(time.Now()); err != nil {
		return nil, fmt.Errorf("NOTES_TOTP_SECRET invalide : %w", err)
	}
	if len(strings.TrimRight(secret, "=")) < 32 {
		return nil, fmt.Errorf("NOTES_TOTP_SECRET trop court : au moins 32 caractères base32 (160 bits)")
	}
	return t, nil
}

func (t *TOTP) codePour(instant time.Time) (string, error) {
	return totp.GenerateCodeCustom(t.secret, instant, totp.ValidateOpts{
		Period: totpPeriode, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1,
	})
}

// Verifier accepte le code du pas de temps courant, du précédent ou du suivant
// (tolérance de décalage d'horloge), une seule fois chacun.
func (t *TOTP) Verifier(code string, maintenant time.Time) bool {
	ok, _ := t.VerifierDetail(code, maintenant)
	return ok
}

// VerifierDetail est Verifier ; refuse indique en plus si le code refusé
// est exact mais a déjà été accepté (rejeu : il faut attendre le code
// suivant). À ne signaler à l'utilisateur qu'après un mot de passe vérifié.
func (t *TOTP) VerifierDetail(code string, maintenant time.Time) (ok, dejaUtilise bool) {
	code = strings.TrimSpace(code)
	if len(code) != 6 {
		return false, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	pasCourant := maintenant.Unix() / totpPeriode
	var pasAccepte int64
	for _, d := range []int64{-1, 0, 1} {
		pas := pasCourant + d
		attendu, err := t.codePour(time.Unix(pas*totpPeriode, 0))
		if err != nil {
			return false, false
		}
		// Comparaison en temps constant, sans sortie anticipée.
		exact := subtle.ConstantTimeCompare([]byte(attendu), []byte(code)) == 1
		if exact && pas > t.dernierPas {
			ok = true
			pasAccepte = pas
		} else if exact {
			dejaUtilise = true
		}
	}
	if ok {
		t.dernierPas = pasAccepte
		return true, false
	}
	return false, dejaUtilise
}
