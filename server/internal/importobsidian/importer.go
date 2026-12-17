// Package importobsidian importe un coffre Obsidian dans le dossier des notes
// (cahier des charges §8, docs/plan-etape-3.md).
//
// Garanties :
//   - le coffre (source) est ouvert avec os.Root et seulement lu : aucune
//     fonction d'écriture n'est appelée sur lui ;
//   - la destination est ouverte avec os.Root ; chaque fichier y est écrit de
//     façon atomique (fichiers.EcrireAtomique), sans jamais écraser un fichier
//     existant différent, sauf option Ecraser ;
//   - le traitement se fait fichier par fichier : seules les listes de chemins
//     et le rapport sont gardés en mémoire ;
//   - une erreur sur un fichier n'interrompt pas l'import : elle est comptée
//     et listée dans le rapport.
package importobsidian

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"notes-app/server/internal/fichiers"
	"notes-app/server/internal/liens"
)

// DossierImport : dossier caché de la destination qui reçoit, pour chaque
// import, le rapport et l'archive des originaux des dessins convertis.
const DossierImport = ".import-obsidian"

const permDossier = 0o755

// dossierArchive : sous-dossier du dossier de l'import qui reçoit les
// originaux des dessins convertis (avec leur chemin relatif).
const dossierArchive = "archive"

// dossierRemplaces : sous-dossier du dossier de l'import qui reçoit les
// versions de la destination remplacées avec --overwrite.
const dossierRemplaces = "remplaces"

// Options de l'import.
type Options struct {
	Source      string // dossier du coffre Obsidian (lecture seule)
	Destination string // dossier des notes (créé s'il n'existe pas)

	Simulation       bool // --dry-run : rien n'est écrit (sauf FichierRapport)
	Ecraser          bool // --overwrite : remplacer les fichiers différents
	InclureCorbeille bool // --include-trash : copier .trash/ tel quel

	// DossierArchive remplace <Destination>/.import-obsidian (--archive).
	DossierArchive string
	// FichierRapport : copie du rapport complet à cet emplacement (--rapport),
	// écrite même en simulation ; il ne peut être ni dans le coffre ni, en
	// simulation, dans la destination.
	FichierRapport string

	// Horloge : heure courante (tests). nil : time.Now.
	Horloge func() time.Time
	// Progression : messages d'avancement (nil : aucun).
	Progression io.Writer
}

// etat : résultat du placement d'un fichier dans la destination.
type etat int

const (
	etatCopie etat = iota
	etatRemplace
	etatDejaAJour
	etatConflit
)

// element : fichier du coffre à importer.
type element struct {
	chemin    string
	genre     Genre
	taille    int64
	date      time.Time
	corbeille bool // dans .trash/ (copié tel quel, --include-trash)
}

type importeur struct {
	o       Options
	r       *Rapport
	src     *os.Root
	dst     *os.Root // nil en simulation si la destination n'existe pas
	archive *os.Root // nil en simulation

	srcAbs    string
	elements  []element
	parChemin map[string]*element
	dossiers  []string
	existants []string // fichiers déjà présents dans la destination

	// Fichiers atteints par un lien symbolique (non suivis, non importés) :
	// pour le résolveur du coffre, et notes correspondantes.
	symFichiers []string
	sousSymlien map[string]bool
	symNotes    []string

	resSource, resDest *liens.Resolveur
	convertis          map[string]string // dessin source → .excalidraw
	cibles             map[string]bool   // .excalidraw produits
	enErreur           map[string]bool
	traites            int
}

// Importer importe le coffre selon o et renvoie le rapport. Une erreur n'est
// renvoyée que si l'import n'a pas pu se faire (emplacements invalides,
// coffre illisible) ou si le rapport n'a pas pu être écrit ; dans ce dernier
// cas le rapport est aussi renvoyé. Les erreurs sur des fichiers sont dans le
// rapport.
func Importer(o Options) (*Rapport, error) {
	if o.Horloge == nil {
		o.Horloge = time.Now
	}
	debut := o.Horloge()
	src, dst, err := verifierEmplacements(&o)
	if err != nil {
		return nil, err
	}
	r := &Rapport{Simulation: o.Simulation, Source: src, Destination: dst, Debut: debut}
	im := &importeur{o: o, r: r, srcAbs: src, parChemin: map[string]*element{}, convertis: map[string]string{},
		cibles: map[string]bool{}, enErreur: map[string]bool{}, sousSymlien: map[string]bool{}}

	if im.src, err = os.OpenRoot(src); err != nil {
		return nil, fmt.Errorf("coffre illisible : %w", err)
	}
	defer im.src.Close()
	if info, err := os.Stat(dst); err == nil {
		if !info.IsDir() {
			return nil, fmt.Errorf("la destination %s n'est pas un dossier", dst)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	} else if !o.Simulation {
		if err := os.MkdirAll(dst, permDossier); err != nil {
			return nil, fmt.Errorf("création de la destination impossible : %w", err)
		}
	}
	if _, err := os.Stat(dst); err == nil {
		if im.dst, err = os.OpenRoot(dst); err != nil {
			return nil, fmt.Errorf("destination inaccessible : %w", err)
		}
		defer im.dst.Close()
	}

	// 1. Inventaire du coffre et de la destination (chemins seulement).
	if err := im.inventaire(); err != nil {
		return nil, err
	}
	im.index()
	im.listerDestination()
	visibles := make([]string, 0, len(im.elements)+len(im.symFichiers))
	for _, e := range im.elements {
		if !e.corbeille {
			visibles = append(visibles, e.chemin)
		}
	}
	im.resSource = liens.NouveauResolveur(append(visibles, im.symFichiers...))
	r.NotesNonImportees = im.symNotes

	// 2. Dossier de l'import (archive + rapport), dossiers de l'arborescence.
	if !o.Simulation {
		if err := im.preparerDossierImport(debut); err != nil {
			return nil, err
		}
		defer im.archive.Close()
	}
	r.Dossiers = len(im.dossiers)
	if !o.Simulation {
		for _, d := range im.dossiers {
			if err := im.dst.MkdirAll(d, permDossier); err != nil {
				im.erreur(d+"/", fmt.Errorf("création du dossier impossible : %w", err))
			}
		}
	}

	// 3. Dessins (avant les notes : leurs références dépendent du résultat).
	im.convertirDessins()

	// 4. Résolveur de la destination : fichiers existants + fichiers importés.
	vus := map[string]bool{}
	var listeDest []string
	ajouter := func(p string) {
		if !vus[p] {
			vus[p] = true
			listeDest = append(listeDest, p)
		}
	}
	for _, p := range im.existants {
		ajouter(p)
	}
	for _, e := range im.elements {
		if !e.corbeille {
			ajouter(im.versDest(e.chemin))
		}
	}
	im.resDest = liens.NouveauResolveur(listeDest)

	// 5. Copie de tous les autres fichiers ; notes : références et liens.
	for i := range im.elements {
		e := &im.elements[i]
		if _, ok := im.convertis[e.chemin]; ok {
			continue
		}
		im.traiter(e)
	}

	// 6. Notes source / destination.
	im.comparerNotes(listeDest)
	sort.Strings(r.Conflits)

	r.Duree = o.Horloge().Sub(debut)
	return r, im.ecrireRapports()
}

// --- Emplacements --------------------------------------------------------------

// cheminReel rend p absolu et résout les liens symboliques de la partie
// existante du chemin (la suite peut ne pas exister encore).
func cheminReel(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	courant, reste := abs, ""
	for {
		r, err := filepath.EvalSymlinks(courant)
		if err == nil {
			return filepath.Join(r, reste), nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(courant)
		if parent == courant {
			return abs, nil
		}
		reste = filepath.Join(filepath.Base(courant), reste)
		courant = parent
	}
}

// dans indique que p est le dossier d ou se trouve à l'intérieur.
func dans(p, d string) bool {
	rel, err := filepath.Rel(d, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// cache indique que p, situé dans d, est dans un dossier caché de d.
func cache(p, d string) bool {
	rel, err := filepath.Rel(d, p)
	if err != nil || rel == "." {
		return false
	}
	for _, c := range strings.Split(rel, string(filepath.Separator)) {
		if strings.HasPrefix(c, ".") {
			return true
		}
	}
	return false
}

// verifierEmplacements contrôle les chemins de o (et les rend réels) :
// coffre existant, destination ni dans le coffre ni le contenant, archive et
// rapport hors du coffre.
func verifierEmplacements(o *Options) (string, string, error) {
	if o.Source == "" || o.Destination == "" {
		return "", "", errors.New("--from et --to sont obligatoires")
	}
	src, err := cheminReel(o.Source)
	if err != nil {
		return "", "", err
	}
	info, err := os.Stat(src)
	if err != nil {
		return "", "", fmt.Errorf("coffre introuvable : %w", err)
	}
	if !info.IsDir() {
		return "", "", fmt.Errorf("le coffre %s n'est pas un dossier", src)
	}
	dst, err := cheminReel(o.Destination)
	if err != nil {
		return "", "", err
	}
	if dans(dst, src) || dans(src, dst) {
		return "", "", errors.New("le coffre et la destination ne doivent pas être l'un dans l'autre (le coffre ne doit jamais être modifié)")
	}
	if o.DossierArchive != "" {
		a, err := cheminReel(o.DossierArchive)
		if err != nil {
			return "", "", err
		}
		if dans(a, src) || dans(src, a) {
			return "", "", errors.New("le dossier d'archive ne doit pas être dans le coffre")
		}
		if dans(a, dst) && !cache(a, dst) {
			return "", "", errors.New("le dossier d'archive ne doit pas être dans la partie visible du dossier des notes (les originaux y apparaîtraient comme des notes) : choisir un dossier extérieur ou caché")
		}
		o.DossierArchive = a
	}
	if o.FichierRapport != "" {
		f, err := cheminReel(o.FichierRapport)
		if err != nil {
			return "", "", err
		}
		if dans(f, src) {
			return "", "", errors.New("le fichier de rapport ne doit pas être dans le coffre")
		}
		if o.Simulation && dans(f, dst) {
			return "", "", errors.New("en simulation, le fichier de rapport ne doit pas être dans la destination (rien n'y est écrit)")
		}
		o.FichierRapport = f
	}
	return src, dst, nil
}

// --- Inventaire ----------------------------------------------------------------

func sousDossier(p, d string) bool { return p == d || strings.HasPrefix(p, d+"/") }

func (im *importeur) inventaire() error {
	r := im.r
	return fs.WalkDir(im.src.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == "." {
				return fmt.Errorf("coffre illisible : %w", err)
			}
			im.erreur(p, fmt.Errorf("illisible : %w", err))
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if p == "." {
			return nil
		}
		nom := d.Name()
		// Zones ignorées en bloc : seuls les fichiers sont comptés.
		if sousDossier(p, dossierConfig) || (!im.o.InclureCorbeille && sousDossier(p, dossierCorbeille)) {
			if !d.IsDir() {
				if sousDossier(p, dossierConfig) {
					r.Ignores.Config++
				} else {
					r.Ignores.Corbeille++
				}
			}
			return nil
		}
		corbeille := sousDossier(p, dossierCorbeille)
		if d.IsDir() {
			switch {
			case estSysteme(nom, true):
				r.Ignores.Systeme++
				return fs.SkipDir
			case strings.HasPrefix(nom, ".") && p != dossierCorbeille:
				r.Ignores.Caches = append(r.Ignores.Caches, p+"/")
				return fs.SkipDir
			}
			im.dossiers = append(im.dossiers, p)
			if !norm.NFC.IsNormalString(p) {
				r.NomsNonNFC = append(r.NomsNonNFC, p+"/")
			}
			return nil
		}
		switch {
		case estSysteme(nom, false):
			r.Ignores.Systeme++
			return nil
		case strings.HasPrefix(nom, "."):
			r.Ignores.Caches = append(r.Ignores.Caches, p)
			return nil
		case d.Type()&fs.ModeSymlink != 0:
			r.Ignores.LiensSymboliques = append(r.Ignores.LiensSymboliques, p)
			if !corbeille {
				im.explorerSymlien(p)
			}
			return nil
		case !d.Type().IsRegular():
			r.Ignores.Speciaux = append(r.Ignores.Speciaux, p)
			return nil
		}
		info, err := d.Info()
		if err != nil {
			im.erreur(p, fmt.Errorf("illisible : %w", err))
			r.Comptes[classer(p)].Erreurs++
			return nil
		}
		genre := classer(p)
		if !corbeille && estMarkdown(p) {
			genre = im.detecter(p, genre)
		}
		if !norm.NFC.IsNormalString(p) {
			r.NomsNonNFC = append(r.NomsNonNFC, p)
		}
		im.elements = append(im.elements, element{chemin: p, genre: genre, taille: info.Size(),
			date: info.ModTime(), corbeille: corbeille})
		return nil
	})
}

// tailleTete : partie lue au début de chaque note pour y chercher le
// frontmatter du greffon Excalidraw.
const tailleTete = 64 << 10

// detecter précise le genre d'un fichier .md du coffre :
//   - frontmatter avec « excalidraw-plugin: » → dessin, quel que soit le nom
//     (réglage du greffon qui n'utilise pas l'extension .excalidraw.md) ;
//   - nom en .excalidraw.md sans ce frontmatter : dessin s'il contient un
//     bloc « Drawing », sinon note ordinaire (avec un avertissement).
func (im *importeur) detecter(p string, genre Genre) Genre {
	f, err := im.src.Open(p)
	if err != nil {
		return genre // l'erreur sera signalée à la copie
	}
	defer f.Close()
	tete, err := io.ReadAll(io.LimitReader(f, tailleTete))
	if err != nil {
		return genre
	}
	if frontmatterExcalidraw(tete) {
		return Dessin
	}
	if genre != Dessin {
		return genre
	}
	reste, err := io.ReadAll(io.LimitReader(f, tailleMaxDessin))
	if err != nil {
		return genre
	}
	if blocDessin(append(tete, reste...)) {
		return Dessin
	}
	im.r.Avertissements = append(im.r.Avertissements, Probleme{Chemin: p,
		Message: "nom en .excalidraw.md mais ni frontmatter « excalidraw-plugin » ni bloc « Drawing » : importé comme une note ordinaire"})
	return Note
}

// explorerSymlien note ce qu'un lien symbolique du coffre rend visible dans
// Obsidian (qui les suit) mais qui n'est pas importé. Lien vers un fichier :
// il est connu du résolveur (les liens vers lui seront signalés) et, si c'est
// une note, comptée comme manquante. Lien vers un dossier : son contenu n'est
// PAS parcouru (il peut pointer n'importe où, /usr/share…) ; le dossier est
// signalé et l'import est « à vérifier ».
func (im *importeur) explorerSymlien(p string) {
	info, err := os.Stat(filepath.Join(im.srcAbs, filepath.FromSlash(p)))
	if err == nil && info.IsDir() {
		im.r.DossiersSymliens = append(im.r.DossiersSymliens, p)
		return
	}
	im.symFichiers = append(im.symFichiers, p)
	im.sousSymlien[p] = true
	if estMarkdown(p) && !estDessin(p) {
		im.symNotes = append(im.symNotes, p)
	}
}

// versDossierSymlien : la cible d'un lien non résolu désigne (par son
// chemin) l'intérieur d'un dossier en lien symbolique non parcouru.
func (im *importeur) versDossierSymlien(cible, depuis string) bool {
	if len(im.r.DossiersSymliens) == 0 {
		return false
	}
	c := strings.TrimSpace(cible)
	var candidats []string
	switch {
	case strings.HasPrefix(c, "./") || strings.HasPrefix(c, "../"):
		candidats = []string{path.Join(path.Dir(depuis), c)}
	case strings.HasPrefix(c, "/"):
		candidats = []string{path.Clean(strings.TrimLeft(c, "/"))}
	case strings.Contains(c, "/"):
		candidats = []string{path.Clean(c), path.Join(path.Dir(depuis), c)}
	}
	cleNom := func(p string) string { return norm.NFC.String(strings.ToLower(p)) }
	for _, x := range candidats {
		for _, d := range im.r.DossiersSymliens {
			if strings.HasPrefix(cleNom(x)+"/", cleNom(d)+"/") {
				return true
			}
		}
	}
	return false
}

// raisonNonImporte : pourquoi un fichier visé par un lien n'est pas importé.
func (im *importeur) raisonNonImporte(f string) string {
	if im.sousSymlien[f] {
		return "vise « " + f + " », atteint par un lien symbolique non suivi"
	}
	return "le fichier visé (« " + f + " ») n'a pas été importé"
}

// index indexe les éléments par chemin (une fois l'inventaire terminé).
func (im *importeur) index() {
	for i := range im.elements {
		im.parChemin[im.elements[i].chemin] = &im.elements[i]
	}
}

// listerDestination relève les fichiers visibles déjà présents.
func (im *importeur) listerDestination() {
	if im.dst == nil {
		return
	}
	_ = fs.WalkDir(im.dst.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == "." {
			return nil
		}
		if fichiers.NomReserve(d.Name()) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !d.IsDir() {
			im.existants = append(im.existants, p)
		}
		return nil
	})
}

// preparerDossierImport crée <archive>/<date> (nom unique) et l'ouvre.
func (im *importeur) preparerDossierImport(debut time.Time) error {
	base, sous, baseAbs := im.dst, DossierImport, im.r.Destination
	if im.o.DossierArchive != "" {
		if err := os.MkdirAll(im.o.DossierArchive, permDossier); err != nil {
			return fmt.Errorf("création du dossier d'archive impossible : %w", err)
		}
		racine, err := os.OpenRoot(im.o.DossierArchive)
		if err != nil {
			return fmt.Errorf("dossier d'archive inaccessible : %w", err)
		}
		defer racine.Close()
		base, sous, baseAbs = racine, ".", im.o.DossierArchive
	}
	if err := base.MkdirAll(sous, permDossier); err != nil {
		return fmt.Errorf("création du dossier d'import impossible : %w", err)
	}
	horodatage := debut.Format("2006-01-02_15h04m05s")
	nom := horodatage
	for i := 2; ; i++ {
		err := base.Mkdir(path.Join(sous, nom), permDossier)
		if err == nil {
			break
		}
		if !errors.Is(err, fs.ErrExist) || i > 1000 {
			return fmt.Errorf("création du dossier d'import impossible : %w", err)
		}
		nom = fmt.Sprintf("%s-%d", horodatage, i)
	}
	var err error
	if im.archive, err = base.OpenRoot(path.Join(sous, nom)); err != nil {
		return err
	}
	im.r.DossierImport = filepath.Join(baseAbs, filepath.FromSlash(path.Join(sous, nom)))
	return nil
}

// --- Traitement -------------------------------------------------------------------

func (im *importeur) erreur(chemin string, err error) {
	im.enErreur[chemin] = true
	im.r.Erreurs = append(im.r.Erreurs, Probleme{Chemin: chemin, Message: err.Error()})
}

func (im *importeur) avancer() {
	im.traites++
	if im.o.Progression != nil && im.traites%500 == 0 {
		fmt.Fprintf(im.o.Progression, "… %d / %d fichiers traités\n", im.traites, len(im.elements))
	}
}

// versDest : chemin dans la destination d'un fichier du coffre ("" s'il
// n'est pas importé).
func (im *importeur) versDest(p string) string {
	if c, ok := im.convertis[p]; ok {
		return c
	}
	if e, ok := im.parChemin[p]; ok && !e.corbeille {
		return p
	}
	return ""
}

// lireSource lit entièrement un fichier régulier du coffre (max octets au plus).
func (im *importeur) lireSource(p string, max int64) ([]byte, error) {
	f, err := im.src.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("n'est plus un fichier ordinaire")
	}
	if info.Size() > max {
		return nil, fmt.Errorf("trop volumineux (%d Mio au plus)", max>>20)
	}
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, fmt.Errorf("trop volumineux (%d Mio au plus)", max>>20)
	}
	return b, nil
}

// lecteurImages résout et lit les images d'un dessin situé à depuis.
func (im *importeur) lecteurImages(depuis string) lecteurImage {
	return func(cible string) (imageLue, error) {
		p, ok := im.resSource.Resoudre(cible, depuis)
		if !ok {
			return imageLue{}, errIntrouvable
		}
		e, ok := im.parChemin[p]
		if !ok {
			return imageLue{}, errors.New("lien symbolique non suivi")
		}
		if _, image := typeMIMEImage(p); !image {
			return imageLue{chemin: p}, nil // refusé par convertirDessin
		}
		if e.taille > tailleMaxImage {
			return imageLue{}, errImageTropGros
		}
		b, err := im.lireSource(p, tailleMaxImage)
		if err != nil {
			return imageLue{}, err
		}
		return imageLue{chemin: p, donnees: b, date: e.date}, nil
	}
}

// convertirDessins convertit les dessins du greffon (hors corbeille).
func (im *importeur) convertirDessins() {
	r := im.r
	cleNom := func(p string) string { return norm.NFC.String(strings.ToLower(p)) }
	presents := map[string]bool{}
	for _, e := range im.elements {
		presents[cleNom(e.chemin)] = true
	}
	reserves := map[string]string{} // nom produit → dessin qui l'a obtenu
	c := &r.Comptes[Dessin]
	echec := func(e *element, raison string) {
		r.DessinsEchecs = append(r.DessinsEchecs, Probleme{Chemin: e.chemin, Message: raison})
		c.EchecsConversion++
	}

	// 1. Candidats : le nom produit ne doit pas exister ni être pris.
	var candidats []*element
	for i := range im.elements {
		e := &im.elements[i]
		if e.genre != Dessin || e.corbeille {
			continue
		}
		cible := cibleDessin(e.chemin)
		if presents[cleNom(cible)] {
			echec(e, "un fichier « "+path.Base(cible)+" » existe déjà dans le coffre")
			continue
		}
		if autre, ok := reserves[cleNom(cible)]; ok {
			echec(e, "« "+path.Base(cible)+" » est déjà produit par le dessin « "+autre+" »")
			continue
		}
		reserves[cleNom(cible)] = e.chemin
		candidats = append(candidats, e)
	}

	// 2. Simulation de la résolution dans la destination : le fichier produit
	// doit pouvoir être désigné au moins par son chemin complet (sinon les
	// références réécrites seraient cassées, par exemple si une note
	// « N.excalidraw.md » existe à côté de « N.excalidraw »). Sinon : échec
	// propre, le dessin est copié tel quel et ses références restent valides.
	// Un échec ne fait que garder un .md sous son nom : on recommence jusqu'à
	// ce que l'ensemble soit stable.
	for tour := 0; tour < 10 && len(candidats) > 0; tour++ {
		prevus := map[string]string{}
		for _, e := range candidats {
			prevus[e.chemin] = cibleDessin(e.chemin)
		}
		liste := append([]string(nil), im.existants...)
		for _, e := range im.elements {
			if e.corbeille {
				continue
			}
			if cible, ok := prevus[e.chemin]; ok {
				liste = append(liste, cible)
			} else {
				liste = append(liste, e.chemin)
			}
		}
		res := liens.NouveauResolveur(liste)
		var gardes []*element
		for _, e := range candidats {
			cible := prevus[e.chemin]
			if f, ok := res.Resoudre(cible, e.chemin); !ok || f != cible {
				echec(e, "aucun lien ne pourrait désigner « "+path.Base(cible)+" » : « "+cible+
					" » se résoudrait vers « "+f+" » ; dessin copié tel quel pour ne casser aucun lien")
				continue
			}
			gardes = append(gardes, e)
		}
		if len(gardes) == len(candidats) {
			break
		}
		candidats = gardes
	}

	// 3. Conversion.
	for _, e := range candidats {
		echec := func(raison string) { echec(e, raison) }
		cible := cibleDessin(e.chemin)
		contenu, err := im.lireSource(e.chemin, tailleMaxDessin)
		if err != nil {
			echec("lecture impossible : " + err.Error())
			continue
		}
		res, err := convertirDessin(contenu, im.lecteurImages(e.chemin))
		if err != nil {
			echec(err.Error())
			continue
		}
		im.verifierNom(cible, c)
		et, err := im.placer(cible, res.json, "", e.date)
		if err != nil {
			// L'original sera copié tel quel : ses références restent valides.
			im.erreur(cible, fmt.Errorf("écriture du dessin converti impossible (original copié tel quel) : %w", err))
			continue
		}
		im.avancer()
		im.convertis[e.chemin] = cible
		im.cibles[cible] = true
		r.DessinsOK = append(r.DessinsOK, DessinOK{Source: e.chemin, Cible: cible, Elements: res.elements,
			Images: res.images, Avertissements: res.avertissements})
		switch et {
		case etatCopie, etatRemplace:
			r.DessinsEcrits++
			c.Convertis++
			if et == etatRemplace {
				c.Remplaces++
			}
			if !im.o.Simulation {
				im.archiver(e)
			}
		case etatDejaAJour:
			r.DessinsDejaAJour++
			c.DejaAJour++
		case etatConflit:
			r.DessinsEnConflit++
			c.Conflits++
			r.Conflits = append(r.Conflits, cible)
		}
	}
}

// archiver copie l'original d'un dessin converti dans l'archive de l'import
// (<dossier de l'import>/archive/<chemin>), avec sa date de modification.
func (im *importeur) archiver(e *element) {
	err := func() error {
		cible := path.Join(dossierArchive, e.chemin)
		if err := im.archive.MkdirAll(path.Dir(cible), permDossier); err != nil {
			return err
		}
		f, err := im.src.Open(e.chemin)
		if err != nil {
			return err
		}
		defer f.Close()
		return fichiers.EcrireAtomique(im.archive, cible, f, nil, e.date)
	}()
	if err != nil {
		im.erreur(e.chemin, fmt.Errorf("archivage de l'original impossible (il reste dans le coffre) : %w", err))
	}
}

// traiter copie un fichier (note : avec mise à jour des références).
func (im *importeur) traiter(e *element) {
	r := im.r
	c := &r.Comptes[e.genre]
	defer im.avancer()
	if e.corbeille {
		c.DansLaCorbeille++
	} else {
		im.verifierNom(e.chemin, c)
		if e.genre == NonPrisEnCharge {
			r.NonPrisEnCharge = append(r.NonPrisEnCharge, e.chemin)
			if strings.HasSuffix(strings.ToLower(e.chemin), ".canvas") {
				im.verifierCanevas(e)
			}
		}
	}
	var et etat
	var err error
	if e.genre == Note && !e.corbeille {
		et, err = im.traiterNote(e, c)
	} else {
		et, err = im.placer(e.chemin, nil, e.chemin, e.date)
	}
	if err != nil {
		c.Erreurs++
		im.erreur(e.chemin, err)
		return
	}
	switch et {
	case etatCopie:
		c.Copies++
	case etatRemplace:
		c.Copies++
		c.Remplaces++
	case etatDejaAJour:
		c.DejaAJour++
	case etatConflit:
		c.Conflits++
		r.Conflits = append(r.Conflits, e.chemin)
	}
}

// traiterNote : lecture, mise à jour des références, bilan des liens, copie.
func (im *importeur) traiterNote(e *element, c *Compte) (etat, error) {
	r := im.r
	nonAnalysee := func(raison string) (etat, error) {
		r.NonAnalysees = append(r.NonAnalysees, Probleme{Chemin: e.chemin, Message: raison})
		return im.placer(e.chemin, nil, e.chemin, e.date)
	}
	if e.taille > fichiers.TailleMaxNote {
		return nonAnalysee("plus de 10 Mio : copiée telle quelle, liens non analysés")
	}
	contenu, err := im.lireSource(e.chemin, fichiers.TailleMaxNote)
	if err != nil {
		return 0, err
	}
	if !utf8.Valid(contenu) {
		return nonAnalysee("encodage autre qu'UTF-8 : copiée telle quelle, liens non analysés")
	}
	produit, aj, err := ajusterLiens(contenu, e.chemin, im.resSource, im.resDest, im.versDest,
		func(p string) bool { return im.cibles[p] })
	if err != nil {
		im.erreur(e.chemin, errors.New("références non mises à jour (réécriture incertaine) : note copiée telle quelle"))
		produit = contenu
	}
	if aj.dessins+aj.autres > 0 {
		msg := fmt.Sprintf("%d référence(s) vers des dessins convertis", aj.dessins)
		if aj.autres > 0 {
			msg += fmt.Sprintf(", %d autre(s) lien(s) précisé(s) (nom ambigu dans la destination)", aj.autres)
		}
		r.NotesModifiees = append(r.NotesModifiees, Probleme{Chemin: e.chemin, Message: msg})
	}
	bilanLiens(r, e.chemin, contenu, produit, im.resSource, im.resDest, im.versDest, im.raisonNonImporte, im.versDossierSymlien)
	et, err := im.placer(e.chemin, produit, "", e.date)
	if err == nil && (et == etatCopie || et == etatRemplace) && aj.dessins+aj.autres > 0 {
		c.AvecReferences++
	}
	return et, err
}

// verifierCanevas signale un canevas (.canvas, copié tel quel) qui fait
// référence à un dessin converti : cette référence ne sera plus valide.
func (im *importeur) verifierCanevas(e *element) {
	b, err := im.lireSource(e.chemin, fichiers.TailleMaxNote)
	if err != nil {
		return
	}
	var canevas struct {
		Nodes []struct {
			Type string `json:"type"`
			File string `json:"file"`
		} `json:"nodes"`
	}
	if json.Unmarshal(b, &canevas) != nil {
		return
	}
	for _, n := range canevas.Nodes {
		if c, ok := im.convertis[n.File]; ok {
			im.r.Avertissements = append(im.r.Avertissements, Probleme{Chemin: e.chemin,
				Message: "canevas copié tel quel : il fait référence à « " + n.File + " », converti en « " + c + " »"})
		}
	}
}

// verifierNom signale un nom que l'application refuserait de créer.
func (im *importeur) verifierNom(p string, c *Compte) {
	var raison string
	if err := fichiers.ValiderChemin(p); err != nil {
		raison = err.Error()
	} else {
		for _, comp := range strings.Split(p, "/") {
			if fichiers.ValiderNouveauNom(comp) != nil {
				raison = "caractère réservé (" + fichiers.CaracteresInterdits + ") ou invisible, ou espace au début ou à la fin du nom"
				break
			}
		}
	}
	if raison != "" {
		c.NomsAvertissement++
		im.r.Noms = append(im.r.Noms, Probleme{Chemin: p, Message: raison})
	}
}

// --- Placement dans la destination -----------------------------------------------

// placer écrit chemin dans la destination, avec soit octets, soit le contenu
// du fichier cheminSource du coffre (lu en flux). Fichier déjà présent :
// identique → déjà à jour ; différent → conflit (ou remplacement si Ecraser).
// En simulation, rien n'est écrit mais l'état renvoyé est celui qu'aurait eu
// l'import réel.
func (im *importeur) placer(chemin string, octets []byte, cheminSource string, date time.Time) (etat, error) {
	var ancien fs.FileInfo
	if im.dst != nil {
		info, err := im.dst.Lstat(chemin)
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			return 0, fmt.Errorf("destination inaccessible : %w", err)
		case info.IsDir():
			return 0, errors.New("un dossier occupe déjà cet emplacement dans la destination")
		case !info.Mode().IsRegular():
			return 0, errors.New("un lien symbolique ou un fichier spécial occupe déjà cet emplacement dans la destination")
		default:
			identique, err := im.identique(chemin, info, octets, cheminSource)
			if err != nil {
				return 0, err
			}
			if identique {
				return etatDejaAJour, nil
			}
			if !im.o.Ecraser {
				return etatConflit, nil
			}
			ancien = info
		}
	}
	resultat := etatCopie
	if ancien != nil {
		resultat = etatRemplace
	}
	if im.o.Simulation {
		if ancien != nil {
			im.r.Remplaces = append(im.r.Remplaces, chemin)
		}
		return resultat, nil
	}
	if d := path.Dir(chemin); d != "." {
		if err := im.dst.MkdirAll(d, permDossier); err != nil {
			return 0, err
		}
	}
	if ancien != nil {
		// Rien n'est perdu : la version remplacée est sauvegardée d'abord.
		if err := im.sauvegarderRemplace(chemin, ancien); err != nil {
			return 0, fmt.Errorf("sauvegarde de la version remplacée impossible (fichier laissé tel quel) : %w", err)
		}
	}
	var lecteur io.Reader = bytes.NewReader(octets)
	if octets == nil {
		f, err := im.src.Open(cheminSource)
		if err != nil {
			return 0, err
		}
		defer f.Close()
		lecteur = f
	}
	err := fichiers.EcrireAtomique(im.dst, chemin, lecteur, ancien, date)
	if errors.Is(err, fichiers.ErrExisteDeja) {
		return etatConflit, nil // apparu entre-temps : jamais écrasé
	}
	if err != nil {
		return 0, err
	}
	if ancien != nil {
		im.r.Remplaces = append(im.r.Remplaces, chemin)
	}
	return resultat, nil
}

// sauvegarderRemplace copie la version actuelle de chemin (destination)
// dans <dossier de l'import>/remplaces/<chemin>, avec sa date.
func (im *importeur) sauvegarderRemplace(chemin string, ancien fs.FileInfo) error {
	cible := path.Join(dossierRemplaces, chemin)
	if err := im.archive.MkdirAll(path.Dir(cible), permDossier); err != nil {
		return err
	}
	f, err := im.dst.Open(chemin)
	if err != nil {
		return err
	}
	defer f.Close()
	return fichiers.EcrireAtomique(im.archive, cible, f, nil, ancien.ModTime())
}

// identique compare le fichier de la destination au contenu à écrire.
func (im *importeur) identique(chemin string, info fs.FileInfo, octets []byte, cheminSource string) (bool, error) {
	if octets != nil {
		if info.Size() != int64(len(octets)) {
			return false, nil
		}
		h, err := empreinte(im.dst, chemin)
		if err != nil {
			return false, err
		}
		return h == sha256.Sum256(octets), nil
	}
	if e := im.parChemin[cheminSource]; e != nil && e.taille != info.Size() {
		return false, nil
	}
	a, err := empreinte(im.dst, chemin)
	if err != nil {
		return false, err
	}
	b, err := empreinte(im.src, cheminSource)
	if err != nil {
		return false, err
	}
	return a == b, nil
}

func empreinte(racine *os.Root, chemin string) ([32]byte, error) {
	var h [32]byte
	f, err := racine.Open(chemin)
	if err != nil {
		return h, err
	}
	defer f.Close()
	s := sha256.New()
	if _, err := io.Copy(s, f); err != nil {
		return h, err
	}
	copy(h[:], s.Sum(nil))
	return h, nil
}

// --- Fin ---------------------------------------------------------------------------

// comparerNotes : notes du coffre vs destination, notes manquantes. Les notes
// atteintes par un lien symbolique (non importées) comptent dans le coffre et
// sont donc manquantes.
func (im *importeur) comparerNotes(prevus []string) {
	r := im.r
	dessins := map[string]bool{} // fichiers .md du coffre qui sont des dessins
	for _, e := range im.elements {
		if e.genre == Dessin {
			dessins[e.chemin] = true
		}
		if e.genre != Note || e.corbeille {
			continue
		}
		r.NotesSource++
		if im.o.Simulation || im.dst == nil {
			if im.enErreur[e.chemin] {
				r.NotesManquantes = append(r.NotesManquantes, e.chemin)
			}
			continue
		}
		if info, err := im.dst.Lstat(e.chemin); err != nil || !info.Mode().IsRegular() {
			r.NotesManquantes = append(r.NotesManquantes, e.chemin)
		}
	}
	r.NotesSource += len(im.symNotes)
	r.NotesManquantes = append(r.NotesManquantes, im.symNotes...)
	estNoteDest := func(p string) bool { return estMarkdown(p) && !dessins[p] }
	if im.o.Simulation || im.dst == nil {
		for _, p := range prevus {
			if estNoteDest(p) {
				r.NotesDestination++
			}
		}
		return
	}
	_ = fs.WalkDir(im.dst.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == "." {
			return nil
		}
		if fichiers.NomReserve(d.Name()) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() && estNoteDest(p) {
			r.NotesDestination++
		}
		return nil
	})
}

// ecrireRapports écrit rapport.md dans le dossier de l'import et, si demandé,
// la copie du rapport.
func (im *importeur) ecrireRapports() error {
	var b bytes.Buffer
	im.r.Markdown(&b)
	if im.archive != nil {
		if err := fichiers.EcrireAtomique(im.archive, "rapport.md", bytes.NewReader(b.Bytes()), nil, time.Time{}); err != nil {
			return im.r.echecRapport(err)
		}
	}
	if f := im.o.FichierRapport; f != "" {
		if err := os.MkdirAll(filepath.Dir(f), permDossier); err != nil {
			return im.r.echecRapport(err)
		}
		racine, err := os.OpenRoot(filepath.Dir(f))
		if err != nil {
			return im.r.echecRapport(err)
		}
		defer racine.Close()
		ancien, err := racine.Lstat(filepath.Base(f))
		if errors.Is(err, fs.ErrNotExist) {
			ancien = nil
		} else if err != nil {
			return im.r.echecRapport(err)
		} else if !ancien.Mode().IsRegular() {
			return im.r.echecRapport(errors.New("l'emplacement du rapport n'est pas un fichier ordinaire"))
		}
		if err := fichiers.EcrireAtomique(racine, filepath.Base(f), bytes.NewReader(b.Bytes()), ancien, time.Time{}); err != nil {
			return im.r.echecRapport(err)
		}
	}
	return nil
}

func (r *Rapport) echecRapport(err error) error {
	return fmt.Errorf("écriture du rapport impossible : %w", err)
}
