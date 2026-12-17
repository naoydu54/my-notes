package web

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

// delaiTeleversementDefaut remplace, pour POST /api/televerser seulement, les
// délais globaux de lecture et d'écriture du serveur (2 min) : un gros fichier
// envoyé par une connexion lente doit pouvoir arriver.
const delaiTeleversementDefaut = 15 * time.Minute

// verificationsTeleversement : liste blanche des extensions acceptées au
// téléversement, avec la vérification des premiers octets du contenu. Une
// vérification nil (SVG : format texte sans signature fixe) n'impose rien ;
// les SVG ne sont de toute façon servis qu'avec la CSP « sandbox » de
// /api/brut, et ne sont jamais exécutés par l'interface.
var verificationsTeleversement = map[string]func(debut []byte) bool{
	".png":  commencePar("\x89PNG\r\n\x1a\n"),
	".jpg":  commencePar("\xff\xd8\xff"),
	".jpeg": commencePar("\xff\xd8\xff"),
	".gif": func(d []byte) bool {
		return bytes.HasPrefix(d, []byte("GIF87a")) || bytes.HasPrefix(d, []byte("GIF89a"))
	},
	".webp": func(d []byte) bool {
		return len(d) >= 12 && string(d[:4]) == "RIFF" && string(d[8:12]) == "WEBP"
	},
	".svg": nil,
	// Les lecteurs PDF tolèrent quelques octets avant l'en-tête « %PDF- »
	// (au plus 1024) : on fait de même, sans aller au-delà.
	".pdf": func(d []byte) bool { return bytes.Contains(d, []byte("%PDF-")) },
}

// tailleDebutVerifie : octets lus avant l'écriture pour vérifier le type.
const tailleDebutVerifie = 1024

func commencePar(signature string) func([]byte) bool {
	return func(d []byte) bool { return bytes.HasPrefix(d, []byte(signature)) }
}

// televerser reçoit un fichier en corps brut (POST /api/televerser).
//
//   - X-Nom-Fichier (obligatoire) : nom du fichier, encodé comme par
//     encodeURIComponent ; un seul composant, extension de la liste blanche.
//   - X-Dossier (facultatif, même encodage) : dossier de destination relatif
//     au dossier des notes ; absent ou vide = dossier des pièces jointes.
//
// Réponse 201 {"chemin": "<chemin créé>"} ; le nom reçoit un suffixe « (2) »…
// s'il est déjà pris. Aucun fichier existant n'est jamais écrasé.
func (s *Serveur) televerser(w http.ResponseWriter, r *http.Request) {
	// Délais propres à cette requête (sans effet si non pris en charge, par
	// exemple avec httptest.ResponseRecorder ; tout intermédiaire qui enveloppe
	// le ResponseWriter doit fournir Unwrap).
	rc := http.NewResponseController(w)
	delai := s.delaiTeleversement
	if delai == 0 {
		delai = delaiTeleversementDefaut
	}
	echeance := time.Now().Add(delai)
	_ = rc.SetReadDeadline(echeance)
	_ = rc.SetWriteDeadline(echeance)

	nom, err := url.PathUnescape(r.Header.Get("X-Nom-Fichier"))
	if err != nil || nom == "" {
		erreurJSON(w, r, http.StatusBadRequest, "Nom de fichier manquant ou mal encodé (en-tête X-Nom-Fichier).")
		return
	}
	dossier := s.dossierPiecesJointes()
	if v := r.Header.Get("X-Dossier"); v != "" {
		if dossier, err = url.PathUnescape(v); err != nil || dossier == "" {
			erreurJSON(w, r, http.StatusBadRequest, "Dossier mal encodé (en-tête X-Dossier).")
			return
		}
	}
	ext := strings.ToLower(path.Ext(nom))
	verifier, accepte := verificationsTeleversement[ext]
	if !accepte {
		erreurJSON(w, r, http.StatusUnsupportedMediaType,
			"Type de fichier non accepté : png, jpg, jpeg, gif, webp, svg ou pdf uniquement.")
		return
	}
	limite := s.limiteTeleversement()
	if r.ContentLength > limite {
		s.tropGros(w, r)
		return
	}

	corps := bufio.NewReaderSize(r.Body, tailleDebutVerifie)
	debut, err := corps.Peek(tailleDebutVerifie)
	if err != nil && !errors.Is(err, io.EOF) {
		var trop *http.MaxBytesError
		if errors.As(err, &trop) {
			s.tropGros(w, r)
		} else if r.Context().Err() == nil {
			erreurJSON(w, r, http.StatusBadRequest, "Lecture du fichier envoyé impossible.")
		}
		return
	}
	if len(debut) == 0 {
		erreurJSON(w, r, http.StatusBadRequest, "Le fichier envoyé est vide.")
		return
	}
	if verifier != nil && !verifier(debut) {
		erreurJSON(w, r, http.StatusUnsupportedMediaType,
			fmt.Sprintf("Le contenu du fichier ne correspond pas à son extension (%s).", ext))
		return
	}

	chemin, err := s.notes.Televerser(dossier, nom, corps)
	if err != nil {
		var trop *http.MaxBytesError
		switch {
		case errors.As(err, &trop):
			s.tropGros(w, r)
		case r.Context().Err() != nil:
			// client parti : le temporaire a été supprimé, rien n'est créé
		default:
			s.erreurFichiers(w, r, err)
		}
		return
	}
	ecrireJSON(w, http.StatusCreated, map[string]string{"chemin": chemin})
}

func (s *Serveur) tropGros(w http.ResponseWriter, r *http.Request) {
	erreurJSON(w, r, http.StatusRequestEntityTooLarge,
		fmt.Sprintf("Fichier trop volumineux (%d Mo au plus).", s.cfg.TeleversementMaxMo))
}
