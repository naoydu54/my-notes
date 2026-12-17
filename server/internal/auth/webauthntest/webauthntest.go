// Package webauthntest fournit un authentificateur WebAuthn logiciel pour les
// tests (clé ECDSA P-256, attestation « none ») : il fabrique les réponses
// qu'un navigateur enverrait après navigator.credentials.create et .get.
// Il n'est utilisé que par les tests, jamais par le serveur.
package webauthntest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math/big"
	"sort"
)

// Authentificateur : une clé d'accès logicielle.
type Authentificateur struct {
	Cle        *ecdsa.PrivateKey
	IDCle      []byte
	Compteur   uint32
	Synchro    bool   // clé synchronisée (drapeaux BE/BS ; compteur laissé à 0 si Compteur l'est)
	SansUV     bool   // ne déclare pas la vérification de l'utilisateur
	UserHandle []byte // mémorisé à l'enregistrement
}

// Nouveau crée un authentificateur avec une nouvelle clé P-256.
func Nouveau() (*Authentificateur, error) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return nil, err
	}
	return &Authentificateur{Cle: k, IDCle: id}, nil
}

var b64 = base64.RawURLEncoding

// Options : le strict nécessaire des options reçues du serveur.
type Options struct {
	PublicKey struct {
		Challenge string `json:"challenge"`
		RPID      string `json:"rpId"`
		RP        struct {
			ID string `json:"id"`
		} `json:"rp"`
		User struct {
			ID string `json:"id"`
		} `json:"user"`
	} `json:"publicKey"`
}

// LireOptions décode les options (JSON) renvoyées par le serveur.
func LireOptions(brut []byte) (Options, error) {
	var o Options
	err := json.Unmarshal(brut, &o)
	if err == nil && o.PublicKey.Challenge == "" {
		err = errors.New("défi absent des options")
	}
	return o, err
}

func (a *Authentificateur) drapeaux(enregistrement bool) byte {
	f := byte(0x01) // UP
	if !a.SansUV {
		f |= 0x04 // UV
	}
	if a.Synchro {
		f |= 0x08 | 0x10 // BE, BS
	}
	if enregistrement {
		f |= 0x40 // AT
	}
	return f
}

func donneesClient(typ, defi, origine string) []byte {
	b, _ := json.Marshal(map[string]any{"type": typ, "challenge": defi, "origin": origine, "crossOrigin": false})
	return b
}

// Creer fabrique la réponse d'enregistrement (JSON de PublicKeyCredential)
// pour le défi donné, l'identifiant de partie de confiance rpID et
// l'origine (qui peuvent être faux pour les tests de refus).
func (a *Authentificateur) Creer(o Options, rpID, origine string) ([]byte, error) {
	uh, err := b64.DecodeString(o.PublicKey.User.ID)
	if err != nil {
		return nil, err
	}
	a.UserHandle = uh
	rp := sha256.Sum256([]byte(rpID))
	auth := append([]byte{}, rp[:]...)
	auth = append(auth, a.drapeaux(true))
	auth = binary.BigEndian.AppendUint32(auth, a.Compteur)
	auth = append(auth, make([]byte, 16)...) // AAGUID nul
	auth = binary.BigEndian.AppendUint16(auth, uint16(len(a.IDCle)))
	auth = append(auth, a.IDCle...)
	x, y := a.Cle.X.FillBytes(make([]byte, 32)), a.Cle.Y.FillBytes(make([]byte, 32))
	auth = append(auth, cbor(carte{{1, 2}, {3, -7}, {-1, 1}, {-2, x}, {-3, y}})...)
	att := cbor(carte{{"fmt", "none"}, {"attStmt", carte{}}, {"authData", auth}})
	rep := map[string]any{
		"id": b64.EncodeToString(a.IDCle), "rawId": b64.EncodeToString(a.IDCle), "type": "public-key",
		"response": map[string]any{
			"clientDataJSON":    b64.EncodeToString(donneesClient("webauthn.create", o.PublicKey.Challenge, origine)),
			"attestationObject": b64.EncodeToString(att),
			"transports":        []string{"internal", "hybrid"},
		},
		"clientExtensionResults":  map[string]any{},
		"authenticatorAttachment": "platform",
	}
	return json.Marshal(rep)
}

// Signer fabrique la réponse de connexion (assertion) ; le compteur est
// d'abord augmenté de increment (0 : inchangé).
func (a *Authentificateur) Signer(o Options, rpID, origine string, increment uint32) ([]byte, error) {
	a.Compteur += increment
	rp := sha256.Sum256([]byte(rpID))
	auth := append([]byte{}, rp[:]...)
	auth = append(auth, a.drapeaux(false))
	auth = binary.BigEndian.AppendUint32(auth, a.Compteur)
	cdj := donneesClient("webauthn.get", o.PublicKey.Challenge, origine)
	h := sha256.Sum256(cdj)
	msg := sha256.Sum256(append(append([]byte{}, auth...), h[:]...))
	sig, err := ecdsa.SignASN1(rand.Reader, a.Cle, msg[:])
	if err != nil {
		return nil, err
	}
	rep := map[string]any{
		"id": b64.EncodeToString(a.IDCle), "rawId": b64.EncodeToString(a.IDCle), "type": "public-key",
		"response": map[string]any{
			"clientDataJSON":    b64.EncodeToString(cdj),
			"authenticatorData": b64.EncodeToString(auth),
			"signature":         b64.EncodeToString(sig),
			"userHandle":        b64.EncodeToString(a.UserHandle),
		},
		"clientExtensionResults":  map[string]any{},
		"authenticatorAttachment": "platform",
	}
	return json.Marshal(rep)
}

// --- Encodeur CBOR minimal (entiers, chaînes, octets, cartes) -----------------------------

type paire struct {
	cle, valeur any
}

type carte []paire

func entete(majeur byte, n uint64) []byte {
	switch {
	case n < 24:
		return []byte{majeur<<5 | byte(n)}
	case n < 1<<8:
		return []byte{majeur<<5 | 24, byte(n)}
	case n < 1<<16:
		return binary.BigEndian.AppendUint16([]byte{majeur<<5 | 25}, uint16(n))
	default:
		return binary.BigEndian.AppendUint32([]byte{majeur<<5 | 26}, uint32(n))
	}
}

func cbor(v any) []byte {
	switch x := v.(type) {
	case int:
		if x >= 0 {
			return entete(0, uint64(x))
		}
		return entete(1, uint64(-1-x))
	case string:
		return append(entete(3, uint64(len(x))), x...)
	case []byte:
		return append(entete(2, uint64(len(x))), x...)
	case *big.Int:
		return cbor(x.Bytes())
	case carte:
		// Ordre canonique (CTAP2) : clés encodées triées par longueur puis octets.
		type enc struct{ k, v []byte }
		es := make([]enc, 0, len(x))
		for _, p := range x {
			es = append(es, enc{cbor(p.cle), cbor(p.valeur)})
		}
		sort.SliceStable(es, func(i, j int) bool {
			if len(es[i].k) != len(es[j].k) {
				return len(es[i].k) < len(es[j].k)
			}
			return string(es[i].k) < string(es[j].k)
		})
		out := entete(5, uint64(len(x)))
		for _, e := range es {
			out = append(append(out, e.k...), e.v...)
		}
		return out
	}
	panic("type CBOR non pris en charge")
}
