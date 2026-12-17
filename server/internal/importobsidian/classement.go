package importobsidian

import (
	"bytes"
	"path"
	"strings"

	"notes-app/server/internal/fichiers"
)

// Genre : catégorie d'un fichier du coffre, pour le rapport et le traitement.
type Genre int

const (
	// Note : fichier .md (hors dessins).
	Note Genre = iota
	// Dessin : dessin du greffon Obsidian Excalidraw (*.excalidraw.md).
	Dessin
	// Image : png, jpg, svg…
	Image
	// PDF : document PDF.
	PDF
	// NonPrisEnCharge : format propre à Obsidian (.base, .canvas), copié tel quel.
	NonPrisEnCharge
	// Autre : tout autre fichier (pièces jointes diverses), copié tel quel.
	Autre
	nbGenres
)

// Nom renvoie le libellé du genre dans le rapport.
func (g Genre) Nom() string {
	switch g {
	case Note:
		return "Notes (.md)"
	case Dessin:
		return "Dessins Excalidraw"
	case Image:
		return "Images"
	case PDF:
		return "PDF"
	case NonPrisEnCharge:
		return "Formats Obsidian non pris en charge (.base, .canvas)"
	default:
		return "Autres fichiers"
	}
}

// SuffixeDessin : suffixe des dessins du greffon Obsidian Excalidraw.
const SuffixeDessin = ".excalidraw.md"

// estDessin reconnaît le nom d'un dessin du greffon (casse ignorée). Le nom
// seul ne suffit pas : voir detecterDessin.
func estDessin(chemin string) bool {
	return len(chemin) > len(SuffixeDessin) && strings.HasSuffix(strings.ToLower(chemin), SuffixeDessin)
}

// estMarkdown : fichier .md (note ou dessin du greffon).
func estMarkdown(chemin string) bool { return strings.HasSuffix(strings.ToLower(chemin), ".md") }

// cibleDessin : nom du dessin converti, à côté de l'original, avec
// l'extension toujours en minuscules (le nom de base reste à l'identique) :
// « X.excalidraw.md » → « X.excalidraw », « X.EXCALIDRAW.MD » →
// « X.excalidraw », « X.md » → « X.excalidraw ».
func cibleDessin(chemin string) string {
	if estDessin(chemin) {
		return chemin[:len(chemin)-len(SuffixeDessin)] + ".excalidraw"
	}
	return chemin[:len(chemin)-len(".md")] + ".excalidraw"
}

// finFrontmatter renvoie la position de fin du frontmatter YAML initial
// (après la ligne « --- » de fermeture), ou 0 s'il n'y en a pas. Une marque
// d'ordre des octets (BOM) en tête est admise.
func finFrontmatter(b []byte) int {
	debut := 0
	if bytes.HasPrefix(b, []byte("\xef\xbb\xbf")) {
		debut = 3
	}
	premiere := true
	for pos := debut; pos < len(b); {
		fin := len(b)
		if k := bytes.IndexByte(b[pos:], '\n'); k >= 0 {
			fin = pos + k + 1
		}
		ligne := strings.TrimRight(string(b[pos:fin]), " \t\r\n")
		switch {
		case premiere && ligne != "---":
			return 0
		case !premiere && (ligne == "---" || ligne == "..."):
			return fin
		}
		premiere = false
		pos = fin
	}
	return 0 // frontmatter non fermé : Obsidian ne le reconnaît pas
}

// frontmatterExcalidraw : le frontmatter contient la propriété
// « excalidraw-plugin » (quelle que soit sa valeur) : c'est un dessin du
// greffon, quel que soit le nom du fichier.
func frontmatterExcalidraw(b []byte) bool {
	fin := finFrontmatter(b)
	for _, l := range strings.Split(string(b[:fin]), "\n") {
		if strings.HasPrefix(l, "excalidraw-plugin:") {
			return true
		}
	}
	return false
}

// blocDessin : le texte contient un bloc de dessin (titre « Drawing » ou bloc
// ```compressed-json).
func blocDessin(b []byte) bool {
	for _, l := range lignes(b) {
		t := strings.TrimSpace(l)
		if reTitreDessin.MatchString(t) || t == "```compressed-json" {
			return true
		}
	}
	return false
}

var typesImage = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".jfif": "image/jpeg",
	".gif": "image/gif", ".webp": "image/webp", ".svg": "image/svg+xml", ".bmp": "image/bmp",
	".ico": "image/x-icon", ".avif": "image/avif",
}

// Autres images reconnues pour le classement (non intégrables à Excalidraw).
var autresImages = map[string]bool{".heic": true, ".heif": true, ".tif": true, ".tiff": true}

// typeMIMEImage renvoie le type MIME d'une image qu'Excalidraw sait afficher.
func typeMIMEImage(chemin string) (string, bool) {
	t, ok := typesImage[strings.ToLower(path.Ext(chemin))]
	return t, ok
}

// classer renvoie le genre d'un fichier d'après son nom.
func classer(chemin string) Genre {
	if estDessin(chemin) {
		return Dessin
	}
	ext := strings.ToLower(path.Ext(chemin))
	switch {
	case ext == ".md":
		return Note
	case ext == ".pdf":
		return PDF
	case ext == ".base" || ext == ".canvas":
		return NonPrisEnCharge
	case typesImage[ext] != "" || autresImages[ext]:
		return Image
	}
	return Autre
}

// Dossiers et fichiers ignorés.
const (
	dossierConfig    = ".obsidian"
	dossierCorbeille = ".trash"
)

// estSysteme reconnaît les fichiers et dossiers créés par les systèmes
// d'exploitation, le NAS ou des outils (ignorés sans être listés un à un).
func estSysteme(nom string, dossier bool) bool {
	if dossier {
		switch nom {
		case ".git", ".stfolder", ".stversions", "@eaDir", "#recycle", "#snapshot", ".Spotlight-V100", ".fseventsd":
			return true
		}
		// Dossiers techniques Synology, quelle que soit la casse : ignorés
		// aussi par le serveur de notes (fichiers.NomReserve).
		return !strings.HasPrefix(nom, ".") && fichiers.NomReserve(nom)
	}
	switch strings.ToLower(nom) {
	case ".ds_store", "thumbs.db", "desktop.ini", ".stignore", ".directory":
		return true
	}
	return strings.HasPrefix(nom, "._") || strings.HasPrefix(nom, ".syncthing.")
}
