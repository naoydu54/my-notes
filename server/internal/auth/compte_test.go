package auth

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"
)

type stockageCompte struct{ b []byte }

func (s *stockageCompte) Lire() ([]byte, error) { return s.b, nil }
func (s *stockageCompte) Ecrire(b []byte) error { s.b = bytes.Clone(b); return nil }

func TestCompteScelle(t *testing.T) {
	st := &stockageCompte{}
	cle := CleSceauCompte("")
	if c, err := LireCompte(st, cle); c != nil || err != nil {
		t.Fatal("absent : nil, nil attendu")
	}
	emp, _ := GenererEmpreinte("phrase de passe solide")
	graine, _ := NouvelleGraine()
	c := Compte{Utilisateur: "moi", Empreinte: emp, Graine: graine, Cree: time.Now().UTC()}
	if err := EcrireCompte(st, cle, c); err != nil {
		t.Fatal(err)
	}
	lu, err := LireCompte(st, cle)
	if err != nil || lu.Utilisateur != "moi" || lu.Empreinte != emp {
		t.Fatalf("%+v %v", lu, err)
	}
	if _, err := LireCompte(st, CleSceauCompte(strings.Repeat("x", 40))); !errors.Is(err, ErrCompteAltere) {
		t.Errorf("autre clé : %v", err)
	}
	st.b = bytes.Replace(st.b, []byte(`"moi"`), []byte(`"toi"`), 1)
	if _, err := LireCompte(st, cle); !errors.Is(err, ErrCompteAltere) {
		t.Errorf("altéré : %v", err)
	}
}

func TestCodesEtCles(t *testing.T) {
	vus := map[string]bool{}
	for range 200 {
		c, err := GenererCodeInstallation()
		if err != nil || len(c) != 9 || c[4] != '-' || strings.ContainsAny(c, "IOL01") || vus[c] {
			t.Fatalf("code %q %v", c, err)
		}
		vus[c] = true
	}
	if !CodeInstallationCorrect("abcd efgh", "ABCD-EFGH") || CodeInstallationCorrect("ABCD-EFGJ", "ABCD-EFGH") || CodeInstallationCorrect("", "") {
		t.Error("comparaison du code")
	}
	cle, emp, err := GenererCleRecuperation()
	if err != nil || len(cle) != 29 || strings.Contains(emp, cle) {
		t.Fatalf("%q %v", cle, err)
	}
	if !CleRecuperationCorrecte(strings.ToLower(cle), emp) || CleRecuperationCorrecte(cle, "") || CleRecuperationCorrecte("x", emp) {
		t.Error("comparaison de la clé")
	}
	for _, id := range []string{"", " ", "a b", strings.Repeat("a", 65), "a​b"} {
		if _, err := ValiderIdentifiant(id); err == nil {
			t.Errorf("%q accepté", id)
		}
	}
	if err := ValiderNouveauMotDePasse("onze carac"); err == nil {
		t.Error("trop court accepté")
	}
}
