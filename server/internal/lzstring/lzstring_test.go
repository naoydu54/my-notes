package lzstring

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
)

// vecteurs.json est produit par la bibliothèque JavaScript de référence
// (voir testdata/generer.js à la racine du dépôt).
func chargerVecteurs(t *testing.T) []struct{ Nom, Texte, Compresse string } {
	t.Helper()
	b, err := os.ReadFile("testdata/vecteurs.json")
	if err != nil {
		t.Fatal(err)
	}
	var v []struct{ Nom, Texte, Compresse string }
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	if len(v) < 10 {
		t.Fatalf("seulement %d vecteurs", len(v))
	}
	return v
}

func TestVecteursDeReference(t *testing.T) {
	for _, v := range chargerVecteurs(t) {
		t.Run(v.Nom, func(t *testing.T) {
			got, err := DecompresserBase64(v.Compresse, 0)
			if err != nil {
				t.Fatalf("erreur : %v", err)
			}
			if got != v.Texte {
				t.Fatalf("résultat différent (%d octets au lieu de %d)", len(got), len(v.Texte))
			}
			// Coupé en lignes comme dans le greffon Excalidraw.
			var b strings.Builder
			for i := 0; i < len(v.Compresse); i += 7 {
				b.WriteString(v.Compresse[i:min(i+7, len(v.Compresse))])
				b.WriteString("\n\n ")
			}
			if got, err := DecompresserBase64(b.String(), 0); err != nil || got != v.Texte {
				t.Fatalf("avec retours à la ligne : err=%v, identique=%v", err, got == v.Texte)
			}
		})
	}
}

func TestErreurs(t *testing.T) {
	cas := []struct {
		nom, entree string
		err         error
	}{
		{"vide", "", ErrVide},
		{"blancs seuls", " \n\t", ErrVide},
		{"caractère invalide", "N4Ig*", ErrCaractere},
		{"texte quelconque", "Ce texte n'est pas du LZ-String valide !", ErrCaractere},
		{"accent", "été", ErrCaractere},
	}
	for _, c := range cas {
		t.Run(c.nom, func(t *testing.T) {
			if _, err := DecompresserBase64(c.entree, 0); !errors.Is(err, c.err) {
				t.Fatalf("err = %v, attendu %v", err, c.err)
			}
		})
	}
}

func TestTronqueOuCorrompu(t *testing.T) {
	for _, v := range chargerVecteurs(t) {
		if len(v.Compresse) < 40 {
			continue
		}
		// Données coupées : jamais de panique, une erreur ou un résultat différent.
		for _, n := range []int{1, 5, len(v.Compresse) / 2, len(v.Compresse) * 3 / 4} {
			got, err := DecompresserBase64(v.Compresse[:n], 0)
			if err == nil && got == v.Texte {
				t.Errorf("%s coupé à %d : résultat complet inattendu", v.Nom, n)
			}
		}
		// Données modifiées : jamais de panique.
		b := []byte(v.Compresse)
		for i := 3; i < len(b); i += 11 {
			b[i] = alphabet[(strings.IndexByte(alphabet, b[i])+17)%64]
		}
		_, _ = DecompresserBase64(string(b), 0)
	}
}

func TestLimite(t *testing.T) {
	for _, v := range chargerVecteurs(t) {
		if v.Nom != "long" {
			continue
		}
		if _, err := DecompresserBase64(v.Compresse, 1000); !errors.Is(err, ErrTropVolumineux) {
			t.Fatalf("err = %v, attendu ErrTropVolumineux", err)
		}
		if _, err := DecompresserBase64(v.Compresse, 100000); err != nil {
			t.Fatal(err)
		}
		return
	}
	t.Fatal("vecteur « long » absent")
}

// FuzzDecompresser : aucune entrée ne doit provoquer de panique.
func FuzzDecompresser(f *testing.F) {
	f.Add("BYUwNmD2Q===")
	f.Add("N4KAkARALgngDgUwgLgAQQQDwMYEMA2AlgCYBOuA7hADTgQBuCpAzoQPYB2KqATLZMzYBXUtiRoIA")
	f.Fuzz(func(t *testing.T, s string) {
		_, _ = DecompresserBase64(s, 1<<16)
	})
}
