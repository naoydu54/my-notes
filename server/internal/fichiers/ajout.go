package fichiers

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// FinDeLigne renvoie la fin de ligne d'un contenu : « \r\n » si sa première
// fin de ligne est « \r\n », sinon « \n » (aussi pour un contenu sans saut de
// ligne).
func FinDeLigne(contenu []byte) string {
	if k := bytes.IndexByte(contenu, '\n'); k > 0 && contenu[k-1] == '\r' {
		return "\r\n"
	}
	return "\n"
}

// AjouterALaFin ajoute texte à la fin de la note .md chemin, sans toucher à
// aucun octet existant. Les sauts de ligne du texte prennent la fin de ligne
// du fichier (LF ou CRLF) ; si le fichier ne se termine pas par un saut de
// ligne, un saut de ligne est d'abord ajouté, et le texte ajouté se termine
// par un saut de ligne. L'écriture passe par Ecrire (détection de conflit,
// version précédente conservée dans l'historique, écriture atomique) ; si la
// note change entre la lecture et l'écriture, l'opération est retentée une
// fois, puis l'erreur de conflit est renvoyée. Renvoie la nouvelle version.
func (s *Service) AjouterALaFin(chemin, texte string) (string, error) {
	if err := ValiderChemin(chemin); err != nil {
		return "", err
	}
	if !estNote(chemin) {
		return "", fmt.Errorf("%w (seules les notes .md peuvent être complétées)", ErrDemandeInvalide)
	}
	if !utf8.ValidString(texte) {
		return "", fmt.Errorf("%w (texte non UTF-8)", ErrDemandeInvalide)
	}
	if texte == "" {
		return "", fmt.Errorf("%w (texte à ajouter vide)", ErrDemandeInvalide)
	}
	var err error
	for range 2 {
		var contenu []byte
		var version string
		contenu, version, err = s.Lire(chemin)
		if err != nil {
			return "", err
		}
		nouveau := ContenuAvecAjout(contenu, texte)
		var v string
		v, err = s.Ecrire(chemin, nouveau, version)
		var conflit *ErreurConflit
		if errors.As(err, &conflit) {
			continue
		}
		return v, err
	}
	return "", err
}

// ContenuAvecAjout renvoie contenu suivi de texte (voir AjouterALaFin) :
// contenu est recopié tel quel, octet pour octet.
func ContenuAvecAjout(contenu []byte, texte string) []byte {
	fin := FinDeLigne(contenu)
	t := strings.ReplaceAll(texte, "\r\n", "\n")
	t = strings.ReplaceAll(t, "\r", "\n")
	if !strings.HasSuffix(t, "\n") {
		t += "\n"
	}
	if fin != "\n" {
		t = strings.ReplaceAll(t, "\n", fin)
	}
	out := make([]byte, 0, len(contenu)+len(fin)+len(t))
	out = append(out, contenu...)
	if len(contenu) > 0 && !bytes.HasSuffix(contenu, []byte("\n")) && !bytes.Equal(contenu, []byte("\xef\xbb\xbf")) {
		out = append(out, fin...)
	}
	return append(out, t...)
}
