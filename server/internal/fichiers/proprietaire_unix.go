//go:build unix

package fichiers

import (
	"io/fs"
	"os"
	"strconv"
	"syscall"
)

// conserverProprietaire redonne au fichier temporaire le propriétaire et le
// groupe du fichier qu'il remplace, si le processus en a le droit (au mieux :
// une erreur est ignorée, le contenu reste prioritaire).
func conserverProprietaire(racine *os.Root, f *os.File, tmp string, ancien fs.FileInfo) {
	a, ok := ancien.Sys().(*syscall.Stat_t)
	if !ok {
		return
	}
	info, err := f.Stat()
	if err != nil {
		return
	}
	n, ok := info.Sys().(*syscall.Stat_t)
	if !ok || (n.Uid == a.Uid && n.Gid == a.Gid) {
		return
	}
	_ = racine.Lchown(tmp, int(a.Uid), int(a.Gid))
}

// identiteFichier : identité du fichier (numéro d'inode), stable tant qu'il
// n'est que renommé ou déplacé, différente pour un fichier recréé. "" si elle
// n'est pas disponible.
//
// Le numéro de périphérique n'en fait pas partie : il n'est pas stable d'un
// démarrage à l'autre (sous-volume btrfs d'un dossier partagé Synology,
// volume device-mapper), et tous les partages seraient sinon oubliés comme
// orphelins après un redémarrage du NAS. Les identités enregistrées par une
// version antérieure (« périphérique:inode ») sont comparées sur l'inode
// seulement (voir memeFichier).
func identiteFichier(info fs.FileInfo) string {
	if info == nil {
		return ""
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Ino == 0 {
		return ""
	}
	return strconv.FormatUint(uint64(st.Ino), 10)
}
