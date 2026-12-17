package fichiers

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// DossierApplication contient les fichiers propres à l'application (dossier
// caché, créé à la demande) : préférences partagées, journal de la corbeille.
// Comme tout nom commençant par « . », il est absent de l'arborescence, de la
// recherche, de la liste des fichiers et de la résolution des liens, et aucun
// chemin reçu d'un client ne peut le désigner (ValiderChemin).
const DossierApplication = ".notes-app"

const (
	fichierPreferences = DossierApplication + "/preferences.json"
	// TailleMaxPreferences : taille maximale du JSON des préférences.
	TailleMaxPreferences = 256 << 10 // 256 Kio
	// maxEntreesPreferences : clés d'ordre + noms + favoris, au total.
	maxEntreesPreferences = 5000
)

// Preferences : ordre manuel des éléments de chaque dossier ("" = racine) et
// favoris, partagés entre appareils.
type Preferences struct {
	Ordre   map[string][]string `json:"ordre"`
	Favoris []string            `json:"favoris"`
	// Journal : note du jour (facultatif).
	Journal *PreferencesJournal `json:"journal,omitempty"`
	// Modeles : modèles de notes (facultatif).
	Modeles *PreferencesModeles `json:"modeles,omitempty"`
}

// PreferencesJournal : dossier des notes du jour et modèle facultatif
// (chemins de notes ; chaîne vide permise).
type PreferencesJournal struct {
	Dossier string `json:"dossier"`
	Modele  string `json:"modele,omitempty"`
}

// PreferencesModeles : dossier des modèles (chaîne vide permise).
type PreferencesModeles struct {
	Dossier string `json:"dossier"`
}

// ErrPreferencesInvalides : préférences refusées (format, chemin, taille…).
var ErrPreferencesInvalides = errors.New("Préférences invalides.")

func prefsInvalides(raison string) error {
	return fmt.Errorf("%w (%s)", ErrPreferencesInvalides, raison)
}

// ErreurConflitPreferences : les préférences ont été modifiées (par un autre
// appareil) depuis leur lecture. Version et Preferences sont l'état actuel,
// pour que l'interface puisse fusionner puis réessayer.
type ErreurConflitPreferences struct {
	Version     string
	Preferences Preferences
}

func (e *ErreurConflitPreferences) Error() string {
	return "Les préférences ont été modifiées depuis un autre appareil."
}

// completer remplace les valeurs nulles par des valeurs vides (JSON « {} » et
// « [] » plutôt que « null »).
func (p *Preferences) completer() {
	if p.Ordre == nil {
		p.Ordre = map[string][]string{}
	}
	if p.Favoris == nil {
		p.Favoris = []string{}
	}
	for k, v := range p.Ordre {
		if v == nil {
			p.Ordre[k] = []string{}
		}
	}
}

// DecoderPreferences analyse et valide strictement un JSON de préférences :
// UTF-8 valide, 256 Kio au plus, uniquement les clés « ordre »,
// « favoris », « journal » et « modeles », chemins relatifs valides (ni absolu, ni « .. », ni nom
// caché), noms d'un seul composant, 5000 entrées au plus au total.
func DecoderPreferences(brut []byte) (Preferences, error) {
	var p Preferences
	if len(brut) > TailleMaxPreferences {
		return p, ErrTropGrosPreferences
	}
	// encoding/json remplacerait silencieusement l'UTF-8 invalide par U+FFFD.
	if !utf8.Valid(brut) {
		return p, prefsInvalides("encodage invalide")
	}
	dec := json.NewDecoder(bytes.NewReader(brut))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return Preferences{}, prefsInvalides("JSON mal formé ou clé inconnue")
	}
	if _, err := dec.Token(); err != io.EOF {
		return Preferences{}, prefsInvalides("données après le JSON")
	}
	if bytes.Equal(bytes.TrimSpace(brut), []byte("null")) {
		return Preferences{}, prefsInvalides("objet attendu")
	}
	p.completer()
	if err := p.valider(); err != nil {
		return Preferences{}, err
	}
	return p, nil
}

// ErrTropGrosPreferences : préférences de plus de 256 Kio.
var ErrTropGrosPreferences = fmt.Errorf("%w (256 Kio au plus)", ErrPreferencesInvalides)

func (p *Preferences) valider() error {
	total := len(p.Favoris)
	for dossier, noms := range p.Ordre {
		total += 1 + len(noms)
		if dossier != "" && ValiderChemin(dossier) != nil {
			return prefsInvalides("dossier d'ordre invalide")
		}
		for _, nom := range noms {
			if strings.Contains(nom, "/") || ValiderChemin(nom) != nil {
				return prefsInvalides("nom invalide dans l'ordre")
			}
		}
	}
	for _, f := range p.Favoris {
		if ValiderChemin(f) != nil {
			return prefsInvalides("favori invalide")
		}
	}
	cheminFacultatif := func(c string) bool { return c == "" || ValiderChemin(c) == nil }
	if p.Journal != nil && (!cheminFacultatif(p.Journal.Dossier) || !cheminFacultatif(p.Journal.Modele)) {
		return prefsInvalides("réglage du journal invalide")
	}
	if p.Modeles != nil && !cheminFacultatif(p.Modeles.Dossier) {
		return prefsInvalides("dossier des modèles invalide")
	}
	if total > maxEntreesPreferences {
		return prefsInvalides("plus de 5000 entrées")
	}
	return nil
}

// encoder produit le JSON écrit sur disque (compact, sans échappement HTML).
func (p Preferences) encoder() ([]byte, error) {
	p.completer()
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(p); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// --- Fichiers internes de .notes-app ------------------------------------------

// lireInterne lit un fichier de DossierApplication (max octets au plus).
// Fichier absent : (nil, nil, nil). Lien symbolique ou fichier spécial :
// ErrNonPrisEnCharge.
func (s *Service) lireInterne(chemin string, max int64) ([]byte, fs.FileInfo, error) {
	info, err := s.inspecter(chemin)
	if err != nil || info == nil {
		return nil, nil, err
	}
	if info.IsDir() {
		return nil, nil, ErrNonPrisEnCharge
	}
	f, info, err := s.ouvrirFichier(chemin, info)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	contenu, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, nil, err
	}
	if int64(len(contenu)) > max {
		return nil, nil, ErrTropGros
	}
	return contenu, info, nil
}

// ecrireInterne écrit un fichier de DossierApplication de façon atomique
// (dossier créé si besoin). ancien : informations du fichier lu (nil s'il
// n'existait pas). À appeler avec s.ecriture verrouillé.
func (s *Service) ecrireInterne(chemin string, contenu []byte, ancien fs.FileInfo) error {
	perm := fs.FileMode(permFichier)
	if ancien != nil {
		perm = ancien.Mode().Perm()
	}
	return s.ecrireInterneDroits(chemin, contenu, ancien, perm)
}

// ecrireInterneDroits : comme ecrireInterne, avec des droits imposés.
func (s *Service) ecrireInterneDroits(chemin string, contenu []byte, ancien fs.FileInfo, perm fs.FileMode) error {
	info, err := s.inspecter(path.Dir(chemin))
	if err != nil {
		return err
	}
	if info == nil {
		if err := s.racine.MkdirAll(path.Dir(chemin), permDossier); err != nil {
			return err
		}
	} else if !info.IsDir() {
		return ErrNonPrisEnCharge
	}
	return ecrireAtomiqueDroits(s.racine, chemin, bytes.NewReader(contenu), ancien, time.Time{}, perm)
}

// --- Lecture et écriture des préférences ----------------------------------------

// lirePreferences renvoie les préférences, leur version (empreinte SHA-256 du
// fichier, "" s'il n'existe pas), les informations du fichier, et le fichier
// brut. Un fichier présent mais invalide (modifié à la main) donne des
// préférences vides et une erreur ErrPreferencesInvalides en plus du reste.
func (s *Service) lirePreferences() (Preferences, string, fs.FileInfo, error) {
	brut, info, err := s.lireInterne(fichierPreferences, TailleMaxPreferences)
	if errors.Is(err, ErrTropGros) {
		// Trop gros : illisible, mais remplaçable (on connaît sa version).
		v, errV := s.versionSurDisque(fichierPreferences, nil)
		if errV != nil {
			return Preferences{}, "", nil, errV
		}
		info, errI := s.inspecter(fichierPreferences)
		if errI != nil {
			return Preferences{}, "", nil, errI
		}
		vide := Preferences{}
		vide.completer()
		return vide, v, info, ErrTropGrosPreferences
	}
	if err != nil {
		return Preferences{}, "", nil, err
	}
	if info == nil {
		vide := Preferences{}
		vide.completer()
		return vide, "", nil, nil
	}
	p, errP := DecoderPreferences(brut)
	if errP != nil {
		p = Preferences{}
		p.completer()
	}
	return p, Version(brut), info, errP
}

// LirePreferences renvoie les préférences partagées et leur version ("" si le
// fichier n'existe pas ; préférences vides alors). Un fichier invalide
// (modifié à la main) est signalé dans le journal et lu comme vide : la
// prochaine écriture le remplacera.
func (s *Service) LirePreferences() (Preferences, string, error) {
	p, v, _, err := s.lirePreferences()
	if errors.Is(err, ErrPreferencesInvalides) {
		s.journal.Warn("fichier de préférences invalide, lu comme vide", "erreur", err)
		err = nil
	}
	return p, v, err
}

// EcrirePreferences remplace les préférences (JSON brut, validé strictement)
// si versionAttendue est toujours la version sur disque ("" : le fichier ne
// doit pas exister). Sinon *ErreurConflitPreferences. Écriture atomique ;
// rien n'est écrit si le contenu est identique. Renvoie la nouvelle version.
func (s *Service) EcrirePreferences(brut []byte, versionAttendue string) (string, error) {
	p, err := DecoderPreferences(brut)
	if err != nil {
		return "", err
	}
	contenu, err := p.encoder()
	if err != nil {
		return "", err
	}
	if len(contenu) > TailleMaxPreferences {
		return "", ErrTropGrosPreferences
	}
	s.ecriture.Lock()
	defer s.ecriture.Unlock()
	actuelles, version, info, err := s.lirePreferences()
	if err != nil && !errors.Is(err, ErrPreferencesInvalides) {
		return "", err
	}
	if version != versionAttendue {
		return "", &ErreurConflitPreferences{Version: version, Preferences: actuelles}
	}
	nouvelle := Version(contenu)
	if nouvelle == version {
		return version, nil
	}
	if err := s.ecrireInterne(fichierPreferences, contenu, info); err != nil {
		return "", err
	}
	return nouvelle, nil
}

// suivrePreferences met à jour les préférences après le déplacement de « de »
// vers « vers » ("" = mise à la corbeille). Au mieux : un échec est seulement
// journalisé (sans contenu), l'opération sur les notes reste valide. À
// appeler avec s.ecriture verrouillé, après un déplacement réussi.
func (s *Service) suivrePreferences(de, vers string) {
	p, version, info, err := s.lirePreferences()
	if err != nil {
		if !errors.Is(err, ErrPreferencesInvalides) {
			s.journal.Warn("préférences non mises à jour après un déplacement", "erreur", err)
		}
		return
	}
	if version == "" || !p.suivreDeplacement(de, vers) {
		return
	}
	// Mêmes garanties qu'une écriture par l'API : jamais de préférences
	// invalides ou trop volumineuses sur disque.
	err = p.valider()
	var contenu []byte
	if err == nil {
		contenu, err = p.encoder()
	}
	if err == nil && len(contenu) > TailleMaxPreferences {
		err = ErrTropGrosPreferences
	}
	if err == nil {
		err = s.ecrireInterne(fichierPreferences, contenu, info)
	}
	if err != nil {
		s.journal.Warn("préférences non mises à jour après un déplacement", "erreur", err)
	}
}

// suivreDeplacement applique le déplacement de « de » vers « vers » ("" =
// suppression) ; renvoie true si quelque chose a changé.
func (p *Preferences) suivreDeplacement(de, vers string) bool {
	change := false
	// nouveau : chemin après déplacement ; ok = false si l'élément disparaît.
	nouveau := func(c string) (string, bool, bool) {
		if c != de && !strings.HasPrefix(c, de+"/") {
			return c, true, false
		}
		if vers == "" {
			return "", false, true
		}
		return vers + c[len(de):], true, true
	}

	favoris := make([]string, 0, len(p.Favoris))
	for _, f := range p.Favoris {
		n, ok, touche := nouveau(f)
		change = change || touche
		if ok && !slices.Contains(favoris, n) {
			favoris = append(favoris, n)
		}
	}
	p.Favoris = favoris

	ordre := make(map[string][]string, len(p.Ordre))
	for k, v := range p.Ordre {
		if _, touche := ordre[k]; touche {
			continue // déjà remplacé par une clé renommée
		}
		n, ok, touche := nouveau(k)
		change = change || touche
		if ok {
			ordre[n] = v
		}
	}
	// Le nom de l'élément dans l'ordre de son ancien dossier.
	parent := cleDossier(path.Dir(de))
	if noms, ok := ordre[parent]; ok {
		ancien := path.Base(de)
		if i := slices.Index(noms, ancien); i >= 0 {
			change = true
			noms = slices.Clone(noms)
			if vers != "" && path.Dir(vers) == path.Dir(de) && !slices.Contains(noms, path.Base(vers)) {
				noms[i] = path.Base(vers)
			} else {
				noms = slices.Delete(noms, i, i+1)
			}
			ordre[parent] = noms
		}
	}
	p.Ordre = ordre

	// Réglages du journal et des modèles (comme les favoris : vidés si
	// l'élément part à la corbeille).
	suivre := func(c *string) {
		if *c == "" {
			return
		}
		n, ok, touche := nouveau(*c)
		if !touche {
			return
		}
		change = true
		if !ok {
			n = ""
		}
		*c = n
	}
	if p.Journal != nil {
		j := *p.Journal
		suivre(&j.Dossier)
		suivre(&j.Modele)
		p.Journal = &j
	}
	if p.Modeles != nil {
		m := *p.Modeles
		suivre(&m.Dossier)
		p.Modeles = &m
	}
	return change
}

// cleDossier : clé d'ordre d'un dossier (path.Dir renvoie « . » pour la racine).
func cleDossier(d string) string {
	if d == "." {
		return ""
	}
	return d
}
