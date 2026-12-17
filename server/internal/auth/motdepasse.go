// Package auth regroupe la connexion : empreinte du mot de passe (argon2id),
// double authentification TOTP, sessions, limitation des tentatives et
// détermination de l'adresse IP réelle du client.
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// Paramètres argon2id utilisés pour les nouvelles empreintes.
// 64 Mo / 2 passes / 1 fil : au-dessus des minimums OWASP, raisonnable pour le NAS
// (les vérifications sont de plus sérialisées, voir Verificateur).
const (
	argonMemoireKo = 64 * 1024
	argonPasses    = 2
	argonFils      = 1
	argonSel       = 16
	argonCle       = 32
)

// Limites acceptées à la lecture d'une empreinte (protège contre une
// configuration qui épuiserait la mémoire du NAS).
const (
	argonMemoireMaxKo = 256 * 1024
	argonPassesMax    = 10
	argonFilsMax      = 8
)

// ErrEmpreinteInvalide signale une empreinte mal formée.
var ErrEmpreinteInvalide = errors.New("empreinte argon2id invalide (format attendu : $argon2id$v=19$m=…,t=…,p=…$sel$clé)")

// Empreinte est une empreinte argon2id décodée.
type Empreinte struct {
	memoire uint32
	passes  uint32
	fils    uint8
	sel     []byte
	cle     []byte
}

// GenererEmpreinte calcule l'empreinte argon2id d'un mot de passe, au format PHC.
func GenererEmpreinte(motDePasse string) (string, error) {
	sel := make([]byte, argonSel)
	if _, err := rand.Read(sel); err != nil {
		return "", fmt.Errorf("génération du sel : %w", err)
	}
	cle := argon2.IDKey([]byte(motDePasse), sel, argonPasses, argonMemoireKo, argonFils, argonCle)
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemoireKo, argonPasses, argonFils, b64.EncodeToString(sel), b64.EncodeToString(cle)), nil
}

// LireEmpreinte décode une empreinte au format PHC.
func LireEmpreinte(s string) (*Empreinte, error) {
	parties := strings.Split(s, "$")
	// "", "argon2id", "v=19", "m=..,t=..,p=..", sel, clé
	if len(parties) != 6 || parties[0] != "" || parties[1] != "argon2id" {
		return nil, ErrEmpreinteInvalide
	}
	var version int
	if _, err := fmt.Sscanf(parties[2], "v=%d", &version); err != nil || version != argon2.Version {
		return nil, ErrEmpreinteInvalide
	}
	e := &Empreinte{}
	var fils uint32
	if n, err := fmt.Sscanf(parties[3], "m=%d,t=%d,p=%d", &e.memoire, &e.passes, &fils); err != nil || n != 3 {
		return nil, ErrEmpreinteInvalide
	}
	if e.memoire < 8*1024 || e.memoire > argonMemoireMaxKo || e.passes < 1 || e.passes > argonPassesMax ||
		fils < 1 || fils > argonFilsMax {
		return nil, fmt.Errorf("%w : paramètres hors limites", ErrEmpreinteInvalide)
	}
	e.fils = uint8(fils)
	var err error
	b64 := base64.RawStdEncoding
	if e.sel, err = b64.DecodeString(parties[4]); err != nil || len(e.sel) < 8 {
		return nil, ErrEmpreinteInvalide
	}
	if e.cle, err = b64.DecodeString(parties[5]); err != nil || len(e.cle) < 16 {
		return nil, ErrEmpreinteInvalide
	}
	return e, nil
}

// Verifier compare un mot de passe à l'empreinte, en temps constant.
func (e *Empreinte) Verifier(motDePasse string) bool {
	calc := argon2.IDKey([]byte(motDePasse), e.sel, e.passes, e.memoire, e.fils, uint32(len(e.cle)))
	return subtle.ConstantTimeCompare(calc, e.cle) == 1
}
