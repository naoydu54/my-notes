//go:build !unix

package fichiers

import (
	"io/fs"
	"os"
)

func conserverProprietaire(*os.Root, *os.File, string, fs.FileInfo) {}

// identiteFichier : non disponible sur ce système.
func identiteFichier(fs.FileInfo) string { return "" }
