// Package interfaceweb intègre l'interface compilée (sortie de Vite) et
// l'éditeur de diagrammes draw.io au binaire.
//
// Vite écrit dans dist/app (voir web/vite.config.ts) ; scripts/drawio.sh écrit
// dans dist/drawio. Le fichier dist/LISEZMOI.txt, versionné, garantit que le
// binaire compile même sans eux : le serveur affiche alors une page
// d'avertissement (interface) ou refuse d'ouvrir les diagrammes (draw.io).
package interfaceweb

import (
	"embed"
	"io/fs"
	"regexp"
	"strings"
)

//go:embed all:dist
var dist embed.FS

// Fichiers renvoie l'interface compilée, ou ok=false si elle n'a pas été construite.
func Fichiers() (fs.FS, bool) {
	sous, err := fs.Sub(dist, "dist/app")
	if err != nil {
		return nil, false
	}
	if _, err := fs.Stat(sous, "index.html"); err != nil {
		return nil, false
	}
	return sous, true
}

// FichierVersionDrawio : fichier écrit par scripts/drawio.sh, qui contient
// l'identifiant des fichiers de draw.io (version + empreinte), utilisé dans
// l'adresse des fichiers pour qu'un cache long ne serve jamais un mélange
// d'anciens et de nouveaux fichiers après une mise à jour.
const FichierVersionDrawio = "VERSION"

var versionValide = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.\-]{0,63}$`)

// Drawio renvoie les fichiers de draw.io et leur identifiant de version, ou
// ok=false s'ils n'ont pas été préparés (make drawio).
func Drawio() (fichiers fs.FS, version string, ok bool) {
	return drawioDepuis(dist)
}

func drawioDepuis(racine fs.FS) (fs.FS, string, bool) {
	sous, err := fs.Sub(racine, "dist/drawio")
	if err != nil {
		return nil, "", false
	}
	brut, err := fs.ReadFile(sous, FichierVersionDrawio)
	if err != nil {
		return nil, "", false
	}
	version := strings.TrimSpace(string(brut))
	if !versionValide.MatchString(version) {
		return nil, "", false
	}
	if _, err := fs.Stat(sous, "index.html"); err != nil {
		return nil, "", false
	}
	return sous, version, true
}
