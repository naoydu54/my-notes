package fichiers

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// journalCorbeille associe chaque élément mis à la corbeille par
	// l'application à son chemin d'origine. Sans lui, un suffixe « (2) »
	// ajouté en cas de collision serait indiscernable d'un nom qui le
	// contenait déjà (« Rapport (2).pdf »). Au mieux : en son absence, le
	// chemin d'origine est déduit du nom (voir origineDeduite).
	journalCorbeille         = DossierApplication + "/corbeille.json"
	tailleMaxJournal         = 4 << 20 // 4 Mio
	maxElementsCorbeille     = 2000
	prefixeCorbeille         = DossierCorbeille + "/"
	typeFichier, typeDossier = "fichier", "dossier"
)

// ElementCorbeille : fichier, dossier vide, ou dossier mis à la corbeille en
// entier par l'application (restaurable d'un coup), présent dans la corbeille.
type ElementCorbeille struct {
	Chemin  string `json:"chemin"`  // dans la corbeille : « .trash/A/n.md »
	Origine string `json:"origine"` // chemin de restauration : « A/n.md »
	Type    string `json:"type"`    // "fichier" ou "dossier"
	Taille  int64  `json:"taille"`
	Modifie string `json:"modifie"` // RFC 3339 (date de modification de l'élément)
	// Supprime : date de la mise à la corbeille (RFC 3339), si l'application
	// l'a notée (éléments supprimés depuis cette version) ; sinon absente.
	Supprime string `json:"supprime,omitempty"`
	// Contenu : nombre de fichiers d'un dossier listé en entier.
	Contenu int `json:"contenu,omitempty"`
}

// ErreurRestauration : l'emplacement d'origine est occupé. Équivaut à
// ErrExisteDeja (errors.Is), avec un message qui nomme l'emplacement.
type ErreurRestauration struct{ Origine string }

func (e *ErreurRestauration) Error() string {
	return "Impossible de restaurer : « " + e.Origine + " » existe déjà. " +
		"Renommez ou déplacez d'abord l'élément existant, puis réessayez."
}

func (e *ErreurRestauration) Unwrap() error { return ErrExisteDeja }

// --- Journal ----------------------------------------------------------------------

type journalCorb struct {
	Elements map[string]string `json:"elements"` // chemin dans la corbeille → origine
	// Dates : chemin dans la corbeille → date de mise à la corbeille (RFC 3339).
	// Ajouté ensuite : absent des anciens journaux (rétrocompatible).
	Dates map[string]string `json:"dates,omitempty"`
}

// lireJournalCorbeille renvoie le journal (vide s'il est absent ou illisible)
// et les informations du fichier.
func (s *Service) lireJournalCorbeille() (journalCorb, fs.FileInfo) {
	j := journalCorb{Elements: map[string]string{}, Dates: map[string]string{}}
	brut, info, err := s.lireInterne(journalCorbeille, tailleMaxJournal)
	if err != nil {
		// Trop gros ou illisible : repartir d'un journal vide, mais renvoyer
		// les informations du fichier existant pour que la prochaine écriture
		// le remplace (sinon elle échouerait toujours et le journal resterait
		// figé). Lien symbolique ou chemin occupé : info nil, rien ne sera écrit.
		s.journal.Warn("journal de la corbeille illisible, il sera remplacé", "erreur", err)
		if info, errI := s.inspecter(journalCorbeille); errI == nil && info != nil && info.Mode().IsRegular() {
			return j, info
		}
		return j, nil
	}
	if info == nil {
		return j, nil
	}
	var lu journalCorb
	if !utf8.Valid(brut) || json.Unmarshal(brut, &lu) != nil {
		s.journal.Warn("journal de la corbeille invalide, ignoré")
		return j, info
	}
	for k, v := range lu.Elements {
		if strings.HasPrefix(k, prefixeCorbeille) && ValiderChemin(k[len(prefixeCorbeille):]) == nil && ValiderChemin(v) == nil {
			j.Elements[k] = v
			if d, ok := lu.Dates[k]; ok {
				if _, err := time.Parse(time.RFC3339, d); err == nil {
					j.Dates[k] = d
				}
			}
		}
	}
	return j, info
}

// ecrireJournalCorbeille enregistre le journal, après avoir oublié les
// éléments qui ne sont plus dans la corbeille. Au mieux (erreur journalisée).
// À appeler avec s.ecriture verrouillé.
func (s *Service) ecrireJournalCorbeille(j journalCorb, ancien fs.FileInfo) {
	for k := range j.Elements {
		if _, err := s.racine.Lstat(k); errors.Is(err, fs.ErrNotExist) {
			delete(j.Elements, k)
		}
	}
	for k := range j.Dates {
		if _, ok := j.Elements[k]; !ok {
			delete(j.Dates, k)
		}
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	err := enc.Encode(j)
	if err == nil && b.Len() > tailleMaxJournal {
		err = errors.New("journal de la corbeille trop volumineux")
	}
	if err == nil {
		err = s.ecrireInterne(journalCorbeille, b.Bytes(), ancien)
	}
	if err != nil {
		s.journal.Warn("journal de la corbeille non mis à jour", "erreur", err)
	}
}

// noterCorbeille enregistre l'origine d'un élément mis à la corbeille.
func (s *Service) noterCorbeille(cible, origine string) {
	j, info := s.lireJournalCorbeille()
	for k := range j.Elements {
		if k == cible || strings.HasPrefix(k, cible+"/") {
			delete(j.Elements, k) // reste d'un élément sorti de la corbeille hors application
		}
	}
	j.Elements[cible] = origine
	if j.Dates == nil {
		j.Dates = map[string]string{}
	}
	j.Dates[cible] = s.maintenant().UTC().Format(time.RFC3339)
	s.ecrireJournalCorbeille(j, info)
}

// origine renvoie le chemin d'origine de p (dans la corbeille) : d'après
// l'entrée du journal la plus précise qui le couvre, sinon déduit du nom.
func (j journalCorb) origine(p string, dossier bool) string {
	meilleure := ""
	for k := range j.Elements {
		if (p == k || strings.HasPrefix(p, k+"/")) && len(k) > len(meilleure) {
			meilleure = k
		}
	}
	if meilleure != "" {
		return j.Elements[meilleure] + p[len(meilleure):]
	}
	return origineDeduite(p, dossier)
}

// origineDeduite retire « .trash/ » et le suffixe de collision « (n) »
// (n ≥ 2) que MettreALaCorbeille ajoute au premier composant en conflit :
// avant l'extension pour le dernier composant s'il s'agit d'un fichier, en fin
// de nom sinon. Un seul composant reçoit un suffixe ; c'est le premier qui en
// porte un qui est corrigé. Ambiguïté inévitable sans journal : un nom qui
// contenait déjà « (2) » perd ce suffixe.
func origineDeduite(p string, dossier bool) string {
	comps := strings.Split(strings.TrimPrefix(p, prefixeCorbeille), "/")
	for i, c := range comps {
		ext := ""
		if i == len(comps)-1 && !dossier {
			ext = path.Ext(c)
		}
		if base, ok := sansSuffixe(strings.TrimSuffix(c, ext)); ok {
			comps[i] = base + ext
			break
		}
	}
	return strings.Join(comps, "/")
}

// sansSuffixe : « nom (n) » avec n ≥ 2 → « nom ».
func sansSuffixe(c string) (string, bool) {
	if !strings.HasSuffix(c, ")") {
		return "", false
	}
	i := strings.LastIndex(c, " (")
	if i <= 0 {
		return "", false
	}
	chiffres := c[i+2 : len(c)-1]
	if chiffres == "" || chiffres[0] == '0' || strings.Trim(chiffres, "0123456789") != "" {
		return "", false
	}
	if n, err := strconv.Atoi(chiffres); err != nil || n < 2 {
		return "", false
	}
	return c[:i], true
}

// --- Liste ------------------------------------------------------------------------

// ListerCorbeille renvoie les fichiers de la corbeille et ses dossiers vides
// (2000 au plus, dans l'ordre alphabétique des chemins). Un dossier mis à la
// corbeille en entier par l'application (noté dans le journal) est listé
// comme un seul élément, restaurable d'un coup, avec le nombre de ses
// fichiers. Les éléments cachés, liens symboliques et fichiers spéciaux sont
// ignorés. Lecture seule.
func (s *Service) ListerCorbeille() ([]ElementCorbeille, error) {
	out := make([]ElementCorbeille, 0)
	info, err := s.racine.Lstat(DossierCorbeille)
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return out, nil // ni dossier ni lien suivi
	}
	j, _ := s.lireJournalCorbeille()
	fsys := s.racine.FS()
	ajouter := func(p string, info fs.FileInfo) {
		e := ElementCorbeille{Chemin: p, Type: typeFichier, Taille: info.Size(),
			Modifie: info.ModTime().UTC().Format(time.RFC3339)}
		if info.IsDir() {
			e.Type, e.Taille = typeDossier, 0
		}
		e.Origine = j.origine(p, info.IsDir())
		e.Supprime = j.Dates[p]
		out = append(out, e)
	}
	visible := func(d fs.DirEntry) bool {
		return !NomReserve(d.Name()) && (d.IsDir() || d.Type().IsRegular())
	}
	err = fs.WalkDir(fsys, DossierCorbeille, func(p string, d fs.DirEntry, err error) error {
		if len(out) >= maxElementsCorbeille {
			return fs.SkipAll
		}
		if err != nil {
			if p == DossierCorbeille {
				return err
			}
			s.journal.Warn("élément illisible ignoré dans la corbeille", "erreur", err)
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if p == DossierCorbeille {
			return nil
		}
		if !visible(d) || ValiderChemin(p[len(prefixeCorbeille):]) != nil {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if !d.IsDir() {
			ajouter(p, info)
			return nil
		}
		if _, entier := j.Elements[p]; entier {
			// Dossier supprimé en entier : un seul élément, ses fichiers comptés (borné).
			n := 0
			_ = fs.WalkDir(fsys, p, func(q string, e fs.DirEntry, err error) error {
				if err != nil || n >= maxElementsCorbeille {
					return fs.SkipDir
				}
				if q != p && !visible(e) {
					if e.IsDir() {
						return fs.SkipDir
					}
					return nil
				}
				if !e.IsDir() {
					n++
				}
				return nil
			})
			ajouter(p, info)
			out[len(out)-1].Contenu = n
			return fs.SkipDir
		}
		enfants, err := fs.ReadDir(fsys, p)
		if err != nil {
			return fs.SkipDir
		}
		for _, e := range enfants {
			if visible(e) {
				return nil // non vide : ses enfants seront listés
			}
		}
		ajouter(p, info)
		return fs.SkipDir
	})
	if err != nil {
		return nil, fmt.Errorf("lecture de la corbeille impossible : %w", err)
	}
	return out, nil
}

// --- Restauration -----------------------------------------------------------------

// Restaurer remet un fichier ou un dossier de la corbeille (chemin de la forme
// « .trash/… ») à son emplacement d'origine, en créant les dossiers parents
// manquants. N'écrase jamais rien : si l'origine existe, *ErreurRestauration
// (ErrExisteDeja). Les dossiers de la corbeille devenus vides sont retirés.
// Renvoie le chemin restauré.
func (s *Service) Restaurer(chemin string) (string, error) {
	if !strings.HasPrefix(chemin, prefixeCorbeille) {
		return "", invalide("l'élément doit être dans la corbeille")
	}
	if err := ValiderChemin(chemin[len(prefixeCorbeille):]); err != nil {
		return "", err
	}
	s.ecriture.Lock()
	defer s.ecriture.Unlock()

	info, err := s.inspecter(chemin)
	if err != nil {
		return "", err
	}
	if info == nil {
		return "", ErrIntrouvable
	}
	j, infoJ := s.lireJournalCorbeille()
	origine := j.origine(chemin, info.IsDir())
	if err := ValiderChemin(origine); err != nil {
		return "", err
	}
	infoO, err := s.inspecter(origine)
	if err != nil {
		return "", err
	}
	if infoO != nil {
		return "", &ErreurRestauration{Origine: origine}
	}
	if dossier := path.Dir(origine); dossier != "." {
		if err := s.racine.MkdirAll(dossier, permDossier); err != nil {
			return "", err
		}
	}
	if err := s.renommerSansEcraser(chemin, origine, info.IsDir()); err != nil {
		if errors.Is(err, ErrExisteDeja) {
			return "", &ErreurRestauration{Origine: origine}
		}
		return "", err
	}
	s.synchroniserDossier(path.Dir(origine))

	// Dossiers de la corbeille devenus vides (Remove échoue sur un dossier
	// non vide : rien d'autre ne peut être supprimé).
	for d := path.Dir(chemin); d != DossierCorbeille && d != "."; d = path.Dir(d) {
		if s.racine.Remove(d) != nil {
			break
		}
	}
	if infoJ != nil {
		s.ecrireJournalCorbeille(j, infoJ) // oublie les entrées restaurées
	}
	s.suivrePartages(chemin, origine) // partages suspendus : de nouveau actifs
	s.invaliderEtiquettes()
	if err := s.reconstruire(false); err != nil {
		return "", err
	}
	return origine, nil
}
