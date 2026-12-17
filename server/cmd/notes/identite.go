package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"syscall"
)

// Identité du processus : l'image démarre en root uniquement pour lire à qui
// appartient le dossier des notes, puis prend aussitôt ce compte. Le passage
// de root à un autre compte retire toutes les capacités Linux, et
// no-new-privileges empêche de les retrouver. Ainsi les fichiers créés
// appartiennent à l'utilisateur du NAS, sans réglage « user: » à deviner.

// compteNobody : compte sans droits, pour la vérification de santé.
const compteNobody = 65534

// identite est un couple UID/GID.
type identite struct{ uid, gid int }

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
	if err := changerCompte(id); err != nil {
		return identite{}, false, err
	}
	return id, true, nil
}

// changerCompte abandonne root pour le compte donné (tous les fils d'exécution).
func changerCompte(id identite) error {
	if err := syscall.Setgroups([]int{id.gid}); err != nil {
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
