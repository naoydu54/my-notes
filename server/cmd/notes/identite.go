package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// Identité du processus : l'image démarre en root uniquement pour lire à qui
// appartient le dossier des notes, puis prend aussitôt ce compte. Le passage
// de root à un autre compte retire toutes les capacités Linux, et
// no-new-privileges empêche de les retrouver. Ainsi les fichiers créés
// appartiennent à l'utilisateur du NAS, sans réglage « user: » à deviner.

// compteNobody : compte sans droits, pour la vérification de santé.
const compteNobody = 65534

// groupeAdministrateursDSM : GID du groupe « administrators » de Synology
// DSM. Sous un dossier partagé, DSM pose des ACL qui accordent souvent
// l'écriture via ce groupe plutôt que via le groupe principal de
// l'utilisateur (users, 100) : sans lui, le serveur lit les notes mais ne
// peut rien créer (« mkdirat .notes-app: permission denied »). Le garder
// comme groupe supplémentaire est sans effet ailleurs : le conteneur ne
// voit que le volume des notes, et un GID inconnu n'ouvre aucun droit.
const groupeAdministrateursDSM = 101

// nbMaxGroupes : au-delà, PGROUPES est sans doute une erreur de saisie.
const nbMaxGroupes = 32

// identite est un couple UID/GID.
type identite struct{ uid, gid int }

// groupesSupplementaires renvoie les groupes supplémentaires à prendre avec
// le groupe principal gid : PGROUPES (GID séparés par des virgules) s'il est
// donné, sinon {gid, 101} (voir groupeAdministrateursDSM).
func groupesSupplementaires(getenv func(string) string, gid int) ([]int, error) {
	brut := strings.TrimSpace(getenv("PGROUPES"))
	if brut == "" {
		if gid == groupeAdministrateursDSM {
			return []int{gid}, nil
		}
		return []int{gid, groupeAdministrateursDSM}, nil
	}
	var groupes []int
	for _, champ := range strings.Split(brut, ",") {
		g, err := strconv.Atoi(strings.TrimSpace(champ))
		if err != nil || g < 0 {
			return nil, fmt.Errorf("PGROUPES invalide (%q) : liste de GID séparés par des virgules, ex. « 100,101 »", brut)
		}
		if !slices.Contains(groupes, g) {
			groupes = append(groupes, g)
		}
	}
	if len(groupes) > nbMaxGroupes {
		return nil, fmt.Errorf("PGROUPES : %d groupes au plus", nbMaxGroupes)
	}
	return groupes, nil
}

// proprietaire renvoie le propriétaire d'une entrée, s'il est lisible.
func proprietaire(info fs.FileInfo) (identite, bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return identite{}, false
	}
	return identite{int(st.Uid), int(st.Gid)}, true
}

// choisirIdentite déduit le compte à prendre : PUID/PGID s'ils sont donnés,
// sinon le propriétaire du dossier, sinon (dossier partagé Synology, qui
// appartient à root) le propriétaire le plus fréquent de son contenu.
func choisirIdentite(getenv func(string) string, dossier identite, contenu []identite) (identite, error) {
	if u, g := getenv("PUID"), getenv("PGID"); u != "" || g != "" {
		uid, err1 := strconv.Atoi(u)
		gid, err2 := strconv.Atoi(g)
		if err1 != nil || err2 != nil || uid <= 0 || gid < 0 {
			return identite{}, errors.New("PUID et PGID doivent être donnés ensemble, en nombres (PUID différent de 0)")
		}
		return identite{uid, gid}, nil
	}
	if dossier.uid != 0 {
		return dossier, nil
	}
	compte := map[identite]int{}
	var meilleur identite
	for _, id := range contenu {
		if id.uid == 0 {
			continue
		}
		compte[id]++
		if n := compte[id]; n > compte[meilleur] || (n == compte[meilleur] && id.uid < meilleur.uid) {
			meilleur = id
		}
	}
	if meilleur.uid == 0 {
		return identite{}, errors.New("impossible de savoir à quel compte appartiennent les notes " +
			"(dossier vide et appartenant à root) : copiez-y vos notes, ou indiquez PUID et PGID")
	}
	return meilleur, nil
}

// prendreIdentite fait passer le processus sur le compte des notes, s'il
// tourne en root (sinon, « user: » a été fixé à la main : rien à faire).
func prendreIdentite(dossier string) (identite, bool, error) {
	if os.Geteuid() != 0 {
		return identite{}, false, nil
	}
	info, err := os.Stat(dossier)
	if err != nil {
		return identite{}, false, fmt.Errorf("dossier des notes inaccessible (%s) : %w", dossier, err)
	}
	idDossier, _ := proprietaire(info)
	var contenu []identite
	if entrees, err := os.ReadDir(dossier); err == nil {
		for _, e := range entrees {
			if i, err := e.Info(); err == nil {
				if id, ok := proprietaire(i); ok {
					contenu = append(contenu, id)
				}
			}
		}
	}
	id, err := choisirIdentite(os.Getenv, idDossier, contenu)
	if err != nil {
		return identite{}, false, err
	}
	groupes, err := groupesSupplementaires(os.Getenv, id.gid)
	if err != nil {
		return identite{}, false, err
	}
	if err := changerCompte(id, groupes); err != nil {
		return identite{}, false, err
	}
	return id, true, nil
}

// changerCompte abandonne root pour le compte donné, avec ses groupes
// supplémentaires (tous les fils d'exécution).
func changerCompte(id identite, groupes []int) error {
	if err := syscall.Setgroups(groupes); err != nil {
		return fmt.Errorf("changement de groupes : %w", err)
	}
	if err := syscall.Setgid(id.gid); err != nil {
		return fmt.Errorf("changement de groupe : %w", err)
	}
	if err := syscall.Setuid(id.uid); err != nil {
		return fmt.Errorf("changement de compte : %w", err)
	}
	if os.Geteuid() == 0 || os.Getegid() == 0 && id.gid != 0 {
		return errors.New("le compte root n'a pas pu être abandonné")
	}
	return nil
}

// verifierEcriture s'assure, juste après le changement de compte, que le
// processus peut écrire dans le dossier des notes : crée si besoin
// .notes-app (par os.Root), y crée puis supprime un fichier temporaire.
// Sinon, refus de démarrer avec un message clair, plutôt qu'un échec plus
// tard (par exemple à la création du compte).
func verifierEcriture(dossier string) error {
	err := essayerEcriture(dossier)
	if err == nil {
		return nil
	}
	groupes, _ := os.Getgroups()
	return messageEcritureImpossible(os.Getuid(), os.Getgid(), groupes, dossier, err)
}

// essayerEcriture : l'essai lui-même, sans le message.
func essayerEcriture(dossier string) error {
	racine, err := os.OpenRoot(dossier)
	if err != nil {
		return err
	}
	defer racine.Close()
	const sousDossier = ".notes-app" // fichiers.DossierApplication
	if err := racine.MkdirAll(sousDossier, 0o755); err != nil {
		return err
	}
	var alea [8]byte
	if _, err := rand.Read(alea[:]); err != nil {
		return err
	}
	nom := sousDossier + "/.essai-ecriture-" + hex.EncodeToString(alea[:])
	f, err := racine.OpenFile(nom, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, errEcriture := f.Write([]byte("ok\n"))
	errFermeture := f.Close()
	errSuppression := racine.Remove(nom)
	return errors.Join(errEcriture, errFermeture, errSuppression)
}

// messageEcritureImpossible : message générique (valable sur tout système)
// quand le compte adopté ne peut pas écrire dans le dossier des notes.
func messageEcritureImpossible(uid, gid int, groupes []int, dossier string, cause error) error {
	g := make([]string, len(groupes))
	for i, n := range groupes {
		g[i] = strconv.Itoa(n)
	}
	liste := strings.Join(g, ",")
	if liste == "" {
		liste = "aucun"
	}
	return fmt.Errorf("le compte uid=%d gid=%d (groupes %s) ne peut pas écrire dans le dossier des notes (%s) : "+
		"donnez-lui les droits de lecture et d'écriture sur ce dossier, ou indiquez PUID/PGID/PGROUPES "+
		"(détail : %w)", uid, gid, liste, dossier, cause)
}
