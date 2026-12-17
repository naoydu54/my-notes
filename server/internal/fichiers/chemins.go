package fichiers

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Erreurs renvoyées par le service. Leurs messages sont en français, sans
// chemin absolu, et peuvent être montrés tels quels à l'utilisateur.
var (
	ErrCheminInvalide = errors.New("Chemin invalide.")
	ErrIntrouvable    = errors.New("Fichier ou dossier introuvable.")
	ErrExisteDeja     = errors.New("Un fichier ou un dossier existe déjà à cet emplacement.")
	ErrTropGros       = errors.New("Fichier trop volumineux (10 Mio au plus).")
	ErrEstUnDossier   = errors.New("Ce chemin désigne un dossier, pas un fichier.")
	// ErrNonPrisEnCharge : lien symbolique ou fichier spécial. La réponse est
	// la même quelle que soit la cible du lien (intérieure, extérieure ou
	// absente) : rien n'est révélé sur ce qui existe hors du dossier des notes.
	ErrNonPrisEnCharge = errors.New("Les liens symboliques et les fichiers spéciaux ne sont pas pris en charge.")
	// ErrNomInterdit : nom refusé à la création ou au renommage (les fichiers
	// existants qui en contiennent restent lisibles et modifiables).
	ErrNomInterdit = errors.New("Nom refusé : les caractères " + CaracteresInterdits +
		" et les caractères invisibles ne sont pas autorisés dans un nom (ils casseraient les liens entre notes).")
	// ErrOccupe : une recherche est déjà en cours.
	ErrOccupe = errors.New("Une recherche est déjà en cours, réessayez dans un instant.")
	// ErrDemandeInvalide : paramètre refusé (autre qu'un chemin), précisé par
	// fmt.Errorf("%w (…)").
	ErrDemandeInvalide = errors.New("Demande invalide.")
)

// CaracteresInterdits : caractères refusés dans un nom créé ou renommé par
// l'application, car ils ont un sens dans la syntaxe des liens
// ([[nom#titre|alias]], [texte](<chemin>), code en ligne).
const CaracteresInterdits = "# | [ ] ^ ` < >"

// ValiderNouveauNom vérifie un nom (un seul composant) avant de le créer :
// ni caractère de CaracteresInterdits, ni caractère de mise en forme invisible
// (catégorie Unicode Cf : contrôle de direction, largeur nulle…), ni
// caractère de contrôle C1 (U+0080 à U+009F), ni espace au début ou à la fin
// (même règle que l'interface ; un tel nom est aussi inaccessible depuis
// Windows par le partage réseau du NAS).
func ValiderNouveauNom(nom string) error {
	premier, _ := utf8.DecodeRuneInString(nom)
	dernier, _ := utf8.DecodeLastRuneInString(nom)
	if nom != "" && (unicode.IsSpace(premier) || unicode.IsSpace(dernier)) {
		return fmt.Errorf("%w (%s)", ErrNomInterdit, PrecisionEspaces)
	}
	for _, r := range nom {
		switch {
		case strings.ContainsRune("#|[]^`<>", r),
			r >= 0x80 && r <= 0x9f,
			unicode.Is(unicode.Cf, r):
			return ErrNomInterdit
		}
	}
	return nil
}

// PrecisionEspaces : précision ajoutée à ErrNomInterdit pour un nom qui
// commence ou finit par un espace.
const PrecisionEspaces = "un nom ne peut ni commencer ni finir par un espace"

// PrecisionFormeUnicode : précision ajoutée à ErrExisteDeja quand un élément
// existant ne diffère du nom demandé que par le codage Unicode des accents
// (NFC / NFD) : les deux noms s'afficheraient à l'identique.
const PrecisionFormeUnicode = "un élément au nom identique existe déjà, avec les accents codés autrement"

// ErreurConflit signale que le fichier sur disque a changé depuis son chargement.
type ErreurConflit struct {
	VersionActuelle string
	Message         string // facultatif : remplace le message par défaut
}

func (e *ErreurConflit) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return "La note a été modifiée ailleurs depuis son ouverture."
}

const (
	longueurMaxChemin = 4096
	longueurMaxNom    = 255
)

// invalide précise la raison d'un refus sans jamais recopier le chemin reçu.
func invalide(raison string) error {
	return fmt.Errorf("%w (%s)", ErrCheminInvalide, raison)
}

// NomReserve indique si un nom (un seul composant) est ignoré partout par
// l'application : noms cachés (commençant par « . » : corbeille, historique,
// réglages…) et dossiers techniques du NAS Synology (« @eaDir » pour les
// miniatures, « #recycle » pour sa corbeille, « #snapshot » pour les
// instantanés). Ces éléments ne sont ni listés, ni indexés, ni accessibles,
// et ne peuvent pas être créés depuis l'application.
func NomReserve(nom string) bool {
	if strings.HasPrefix(nom, ".") {
		return true
	}
	for _, n := range nomsSynology {
		if strings.EqualFold(nom, n) {
			return true
		}
	}
	return false
}

var nomsSynology = []string{"@eaDir", "#recycle", "#snapshot"}

// ValiderChemin vérifie un chemin reçu d'un client : relatif au dossier des
// notes, séparateur « / », UTF-8 valide, sans composant vide, « . », « .. »
// ni réservé (commençant par « . », ou dossier technique Synology, voir
// NomReserve), sans « \ », caractère nul ni caractère de
// contrôle. Accents, espaces, majuscules et parenthèses sont admis tels quels.
func ValiderChemin(c string) error {
	switch {
	case c == "":
		return invalide("chemin vide")
	case len(c) > longueurMaxChemin:
		return invalide("chemin trop long")
	case !utf8.ValidString(c):
		return invalide("encodage invalide")
	case strings.HasPrefix(c, "/"):
		return invalide("chemin absolu interdit")
	case strings.ContainsRune(c, '\\'):
		return invalide("barre oblique inverse interdite")
	}
	for _, comp := range strings.Split(c, "/") {
		switch {
		case comp == "":
			return invalide("composant vide")
		case comp == "." || comp == "..":
			return invalide("« . » et « .. » interdits")
		case strings.HasPrefix(comp, "."):
			return invalide("les noms commençant par « . » sont réservés")
		case NomReserve(comp):
			return invalide("dossier technique du NAS (@eaDir, #recycle, #snapshot)")
		case len(comp) > longueurMaxNom:
			return invalide("nom trop long")
		}
		for _, r := range comp {
			if r < 0x20 || r == 0x7f {
				return invalide("caractère de contrôle interdit")
			}
		}
	}
	if !fs.ValidPath(c) { // ceinture et bretelles
		return invalide("chemin non valide")
	}
	return nil
}
