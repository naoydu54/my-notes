// Package fichiers donne accès au dossier des notes. Tout accès passe par un
// *os.Root : aucun chemin reçu d'un client ne peut sortir du dossier, même via
// un lien symbolique. Le paquet garantit aussi l'intégrité des notes :
// lecture sans aucune modification, écriture atomique, détection de conflit
// par empreinte SHA-256, suppression = déplacement dans .trash/.
package fichiers

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/text/unicode/norm"

	"notes-app/server/internal/liens"
)

// TailleMaxNote est la taille maximale d'un fichier lu ou écrit comme texte.
const TailleMaxNote = 10 << 20 // 10 Mio

// DossierCorbeille reçoit les éléments mis à la corbeille.
const DossierCorbeille = ".trash"

// Service regroupe l'accès au dossier des notes et l'index des chemins.
type Service struct {
	racine  *os.Root
	journal *slog.Logger

	// ecriture sérialise toutes les opérations qui modifient le disque ou
	// reconstruisent l'index : la vérification de conflit et l'écriture qui
	// suit sont ainsi atomiques vis-à-vis des autres requêtes.
	ecriture sync.Mutex

	// Index des chemins (jamais le contenu), protégé par mu.
	mu        sync.RWMutex
	entrees   map[string]bool // chemin → est un dossier
	resolveur *liens.Resolveur
	// indexLu : date de la dernière relecture complète du dossier (ArbreRecent).
	indexLu time.Time

	// recherche : une seule recherche à la fois (mémoire du NAS limitée).
	recherche chan struct{}
	// analyse : un seul calcul de liens entrants, d'étiquettes ou de tâches à
	// la fois (relit toutes les notes).
	analyse chan struct{}

	// maintenant : horloge (remplaçable par les tests : historique, partages).
	maintenant func() time.Time

	// Index des étiquettes, calculé à la demande (voir etiquettes.go).
	etiquettesMu  sync.Mutex
	etiquettes    *indexEtiquettes
	etiquettesGen uint64

	// Clé HMAC des jetons de partage (voir DefinirClePartages).
	partagesMu  sync.Mutex
	clePartages []byte
	// Clé HMAC des clés de connecteur IA (voir DefinirCleConnecteurs),
	// protégée par partagesMu.
	cleConnecteurs []byte
	// Clés de connecteur gardées en mémoire (voir connecteursEnCache) :
	// invalidées à chaque écriture de connecteurs.json.
	connecteursMu    sync.Mutex
	connecteursCache []connecteurStocke
	connecteursLu    time.Time
}

// Nouveau prépare le service et construit l'index. Les fichiers temporaires
// d'écriture laissés par un arrêt brutal sont supprimés. journal peut être nil.
func Nouveau(racine *os.Root, journal *slog.Logger) (*Service, error) {
	if journal == nil {
		journal = slog.New(slog.DiscardHandler)
	}
	s := &Service{racine: racine, journal: journal, recherche: make(chan struct{}, 1),
		analyse: make(chan struct{}, 1), maintenant: time.Now, clePartages: make([]byte, 32),
		cleConnecteurs: make([]byte, 32)}
	if _, err := rand.Read(s.clePartages); err != nil {
		return nil, err
	}
	if _, err := rand.Read(s.cleConnecteurs); err != nil {
		return nil, err
	}
	s.ecriture.Lock()
	defer s.ecriture.Unlock()
	if err := s.reconstruire(true); err != nil {
		return nil, err
	}
	return s, nil
}

// Version renvoie l'empreinte SHA-256 (hexadécimal) de contenu.
func Version(contenu []byte) string {
	h := sha256.Sum256(contenu)
	return hex.EncodeToString(h[:])
}

// --- Index ------------------------------------------------------------------

// estTemporaire reconnaît les fichiers temporaires créés par ecrireAtomique.
func estTemporaire(nom string) bool {
	return strings.HasPrefix(nom, prefixeTemporaire) && strings.HasSuffix(nom, ".tmp")
}

// reconstruire parcourt le dossier des notes et remplace l'index. Les noms
// cachés, liens symboliques et fichiers spéciaux sont ignorés. À appeler avec
// s.ecriture verrouillé.
func (s *Service) reconstruire(nettoyer bool) error {
	entrees, err := s.parcourir(nettoyer)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.entrees, s.resolveur, s.indexLu = entrees, nil, s.maintenant()
	s.mu.Unlock()
	return nil
}

// parcourir lit le dossier des notes et renvoie ses entrées (chemin → est un
// dossier) sans toucher à l'index. Sans nettoyage, aucun verrou n'est requis
// (lecture seule) ; avec nettoyage, s.ecriture doit être verrouillé.
func (s *Service) parcourir(nettoyer bool) (map[string]bool, error) {
	entrees := map[string]bool{}
	err := fs.WalkDir(s.racine.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == "." {
				return err
			}
			s.journal.Warn("élément illisible ignoré dans le dossier des notes", "chemin", p, "erreur", err)
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if p == "." {
			return nil
		}
		nom := d.Name()
		if NomReserve(nom) {
			if strings.HasPrefix(nom, ".") && nettoyer && d.Type().IsRegular() && estTemporaire(nom) {
				if err := s.racine.Remove(p); err == nil {
					s.journal.Info("fichier temporaire abandonné supprimé", "chemin", p)
				}
			}
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		switch {
		case d.IsDir():
			entrees[p] = true
		case d.Type().IsRegular():
			entrees[p] = false
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("lecture du dossier des notes impossible : %w", err)
	}
	return entrees, nil
}

// ajouterIndex enregistre un fichier ou dossier et ses dossiers parents.
func (s *Service) ajouterIndex(chemin string, dossier bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.entrees[chemin]; !ok {
		s.resolveur = nil
	}
	s.entrees[chemin] = dossier
	for p := path.Dir(chemin); p != "."; p = path.Dir(p) {
		s.entrees[p] = true
	}
}

// fichiersIndexes renvoie la liste triée des fichiers (pas des dossiers).
func (s *Service) fichiersIndexes() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]string, 0, len(s.entrees))
	for p, dossier := range s.entrees {
		if !dossier {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out
}

// Resolveur renvoie le résolveur de liens de l'index courant (mis en cache
// jusqu'à la prochaine modification de l'index).
func (s *Service) Resolveur() *liens.Resolveur {
	s.mu.RLock()
	r := s.resolveur
	s.mu.RUnlock()
	if r != nil {
		return r
	}
	r = liens.NouveauResolveur(s.fichiersIndexes())
	s.mu.Lock()
	if s.resolveur == nil {
		s.resolveur = r
	}
	s.mu.Unlock()
	return r
}

// --- Inspection des chemins -------------------------------------------------

// inspecter examine chaque composant existant du chemin sans jamais suivre de
// lien symbolique. Il renvoie les informations du dernier composant, ou nil
// s'il n'existe pas. Erreurs : ErrNonPrisEnCharge si un composant est un lien
// symbolique ; ErrCheminInvalide si un composant intermédiaire est un fichier.
func (s *Service) inspecter(chemin string) (fs.FileInfo, error) {
	comps := strings.Split(chemin, "/")
	var info fs.FileInfo
	for i := range comps {
		p := strings.Join(comps[:i+1], "/")
		var err error
		info, err = s.racine.Lstat(p)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return nil, ErrNonPrisEnCharge
		}
		if i < len(comps)-1 && !info.IsDir() {
			return nil, invalide("un élément du chemin n'est pas un dossier")
		}
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return nil, ErrNonPrisEnCharge
	}
	return info, nil
}

// existant valide le chemin et exige qu'il existe.
func (s *Service) existant(chemin string) (fs.FileInfo, error) {
	if err := ValiderChemin(chemin); err != nil {
		return nil, err
	}
	info, err := s.inspecter(chemin)
	if err != nil {
		return nil, err
	}
	if info == nil {
		return nil, ErrIntrouvable
	}
	return info, nil
}

// --- Lecture ----------------------------------------------------------------

// ouvrirFichier ouvre en lecture seule un fichier régulier déjà inspecté.
//
// attendu est l'information obtenue par inspecter : après ouverture, on
// vérifie qu'il s'agit bien du même fichier (os.SameFile). Un élément du
// chemin remplacé entre-temps par un lien symbolique (vers un autre fichier
// du dossier) est ainsi détecté ; os.Root empêche de toute façon d'en sortir.
//
// Limite côté écriture : entre inspecter et le renommage final, un processus
// local pourrait remplacer un dossier parent par un lien symbolique interne ;
// l'écriture resterait confinée au dossier des notes (os.Root) mais pourrait
// viser un autre dossier de celui-ci. Seul un accès local au NAS le permet.
func (s *Service) ouvrirFichier(chemin string, attendu fs.FileInfo) (*os.File, fs.FileInfo, error) {
	f, err := s.racine.Open(chemin)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil, ErrIntrouvable
		}
		return nil, nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	if attendu != nil && !os.SameFile(attendu, info) {
		f.Close()
		return nil, nil, ErrNonPrisEnCharge
	}
	if !info.Mode().IsRegular() {
		f.Close()
		if info.IsDir() {
			return nil, nil, ErrEstUnDossier
		}
		return nil, nil, ErrNonPrisEnCharge
	}
	return f, info, nil
}

// lireBrut lit un fichier inspecté, limité à TailleMaxNote. Lecture seule :
// aucun octet ni aucune date de modification ne change.
func (s *Service) lireBrut(chemin string, attendu fs.FileInfo) ([]byte, fs.FileInfo, error) {
	f, info, err := s.ouvrirFichier(chemin, attendu)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	if info.Size() > TailleMaxNote {
		return nil, nil, ErrTropGros
	}
	// Tampon à la taille annoncée (une seule allocation dans le cas courant).
	var tampon bytes.Buffer
	tampon.Grow(int(info.Size()) + bytes.MinRead)
	if _, err := tampon.ReadFrom(io.LimitReader(f, TailleMaxNote+1)); err != nil {
		return nil, nil, err
	}
	contenu := tampon.Bytes()
	if len(contenu) > TailleMaxNote {
		return nil, nil, ErrTropGros
	}
	return contenu, info, nil
}

// Lire renvoie le contenu exact d'un fichier (10 Mio au plus) et sa version.
func (s *Service) Lire(chemin string) ([]byte, string, error) {
	info, err := s.existant(chemin)
	if err != nil {
		return nil, "", err
	}
	if info.IsDir() {
		return nil, "", ErrEstUnDossier
	}
	contenu, _, err := s.lireBrut(chemin, info)
	if err != nil {
		return nil, "", err
	}
	return contenu, Version(contenu), nil
}

// OuvrirBrut ouvre un fichier en lecture seule, sans limite de taille (images,
// PDF…). L'appelant doit le fermer.
func (s *Service) OuvrirBrut(chemin string) (*os.File, fs.FileInfo, error) {
	info, err := s.existant(chemin)
	if err != nil {
		return nil, nil, err
	}
	if info.IsDir() {
		return nil, nil, ErrEstUnDossier
	}
	return s.ouvrirFichier(chemin, info)
}

// versionSurDisque calcule l'empreinte du fichier sans limite de taille.
func (s *Service) versionSurDisque(chemin string, attendu fs.FileInfo) (string, error) {
	f, _, err := s.ouvrirFichier(chemin, attendu)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// --- Arborescence -------------------------------------------------------------

// Noeud est un élément de l'arborescence renvoyée à l'interface.
type Noeud struct {
	Nom     string   `json:"nom"`
	Chemin  string   `json:"chemin"`
	Type    string   `json:"type"` // "dossier" ou "fichier"
	Enfants []*Noeud `json:"enfants,omitzero"`
}

// Arbre relit le dossier des notes (pour tenir compte des changements faits
// hors de l'application), met l'index à jour et renvoie l'arborescence :
// dossiers d'abord, puis ordre alphabétique sans casse ni accents.
func (s *Service) Arbre() (*Noeud, error) {
	s.ecriture.Lock()
	err := s.reconstruire(false)
	s.ecriture.Unlock()
	if err != nil {
		return nil, err
	}
	return s.arbreDepuisIndex(), nil
}

// ArbreRecent renvoie l'arborescence comme Arbre, mais sans relire le dossier
// des notes si l'index a été relu il y a moins de age (les écritures faites
// par l'application le tiennent à jour) : un appel fréquent (connecteur IA)
// ne monopolise pas le verrou d'écriture.
func (s *Service) ArbreRecent(age time.Duration) (*Noeud, error) {
	s.mu.RLock()
	recent := s.maintenant().Sub(s.indexLu) < age
	s.mu.RUnlock()
	if !recent {
		return s.Arbre()
	}
	return s.arbreDepuisIndex(), nil
}

// FormeExistante cherche dans l'index un fichier ou dossier dont le chemin
// (ou celui d'un de ses dossiers parents) ne diffère de chemin que par la
// normalisation Unicode (NFC / NFD : « é » composé ou « e » + accent).
// Renvoie le chemin existant concerné.
func (s *Service) FormeExistante(chemin string) (string, bool) {
	comps := strings.Split(chemin, "/")
	cibles := make(map[string]string, len(comps))
	for i := range comps {
		p := strings.Join(comps[:i+1], "/")
		cibles[norm.NFC.String(p)] = p
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for e := range s.entrees {
		if p, ok := cibles[norm.NFC.String(e)]; ok && p != e {
			return e, true
		}
	}
	return "", false
}

// arbreDepuisIndex construit l'arborescence à partir de l'index courant.
func (s *Service) arbreDepuisIndex() *Noeud {
	s.mu.RLock()
	chemins := make([]string, 0, len(s.entrees))
	for p := range s.entrees {
		chemins = append(chemins, p)
	}
	dossiers := make(map[string]*Noeud, len(s.entrees))
	racine := &Noeud{Nom: "", Chemin: "", Type: "dossier", Enfants: []*Noeud{}}
	dossiers["."] = racine
	for _, p := range chemins {
		if s.entrees[p] {
			dossiers[p] = &Noeud{Nom: path.Base(p), Chemin: p, Type: "dossier", Enfants: []*Noeud{}}
		}
	}
	s.mu.RUnlock()

	for _, p := range chemins {
		n := dossiers[p]
		if n == nil {
			n = &Noeud{Nom: path.Base(p), Chemin: p, Type: "fichier"}
		}
		if parent := dossiers[path.Dir(p)]; parent != nil {
			parent.Enfants = append(parent.Enfants, n)
		}
	}
	for _, d := range dossiers {
		slices.SortFunc(d.Enfants, func(a, b *Noeud) int {
			if a.Type != b.Type {
				if a.Type == "dossier" {
					return -1
				}
				return 1
			}
			return comparerNoms(a.Nom, b.Nom)
		})
	}
	return racine
}

// ResoudreLien résout une cible de lien Obsidian depuis une note. depuis peut
// être vide (racine). Les parties « #… » et « |… » de la cible sont ignorées.
func (s *Service) ResoudreLien(cible, depuis string) (string, bool, error) {
	if depuis != "" {
		if err := ValiderChemin(depuis); err != nil {
			return "", false, err
		}
	}
	if k := strings.IndexAny(cible, "#|"); k >= 0 {
		cible = cible[:k]
	}
	p, ok := s.Resolveur().Resoudre(cible, depuis)
	return p, ok, nil
}
