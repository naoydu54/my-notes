package importobsidian

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Compte : nombre de fichiers d'un genre par état final.
type Compte struct {
	Copies    int // copiés (pour un dessin : copié tel quel après échec de conversion)
	Convertis int // dessins convertis et écrits
	DejaAJour int // déjà présents et identiques
	Conflits  int // présents mais différents, non écrasés
	Erreurs   int // non copiés à cause d'une erreur
	// Détails (inclus dans les états ci-dessus).
	Remplaces         int // fichiers différents remplacés (--overwrite)
	AvecReferences    int // notes copiées dont des références ont été mises à jour
	EchecsConversion  int // dessins non convertis (copiés tels quels)
	DansLaCorbeille   int // fichiers venant de .trash/ (--include-trash)
	NomsAvertissement int // noms que l'application refuserait de créer
}

// Total : nombre de fichiers traités de ce genre.
func (c Compte) Total() int { return c.Copies + c.Convertis + c.DejaAJour + c.Conflits + c.Erreurs }

// Ignores : éléments du coffre volontairement non importés.
type Ignores struct {
	Config           int      // fichiers de .obsidian/
	Corbeille        int      // fichiers de .trash/ (sans --include-trash)
	Systeme          int      // fichiers système (.DS_Store, Thumbs.db, @eaDir/…)
	Caches           []string // autres fichiers ou dossiers cachés
	LiensSymboliques []string
	Speciaux         []string // tubes, sockets, périphériques
}

// DessinOK : dessin converti.
type DessinOK struct {
	Source, Cible  string
	Elements       int
	Images         int
	Avertissements []string
}

// Probleme : un fichier et une explication.
type Probleme struct {
	Chemin, Message string
}

// LienNonResolu : lien ou intégration qui ne désigne aucun fichier de la
// destination.
type LienNonResolu struct {
	Fichier   string
	Ligne     int
	Texte     string
	Introduit bool   // il se résolvait dans le coffre : cassé par l'import
	Raison    string // pour un lien introduit
}

// BilanLiens : liens [[…]], ![[…]] et Markdown internes des notes importées,
// résolus dans la destination.
type BilanLiens struct {
	LiensResolus, LiensNonResolus                 int
	IntegrationsResolues, IntegrationsNonResolues int
	NonResolus                                    []LienNonResolu
}

// Introduits : nombre de liens cassés par l'import (doit être 0).
func (b BilanLiens) Introduits() int {
	n := 0
	for _, l := range b.NonResolus {
		if l.Introduit {
			n++
		}
	}
	return n
}

// Rapport décrit un import (réel ou simulé).
type Rapport struct {
	Simulation  bool
	Source      string
	Destination string
	Debut       time.Time
	Duree       time.Duration
	// DossierImport : dossier du rapport et de l'archive des originaux.
	DossierImport string

	Comptes  [nbGenres]Compte
	Dossiers int // dossiers du coffre (créés ou déjà présents)
	Ignores  Ignores

	NonPrisEnCharge []string // .base, .canvas… copiés tels quels
	DessinsOK       []DessinOK
	// État des fichiers .excalidraw produits lors de CET import.
	DessinsEcrits, DessinsDejaAJour, DessinsEnConflit int
	DessinsEchecs                                     []Probleme
	NotesModifiees                                    []Probleme // notes dont des références ont été mises à jour
	NonAnalysees                                      []Probleme // notes copiées telles quelles sans analyse des liens
	Noms                                              []Probleme // noms que l'application refuserait de créer
	Conflits                                          []string
	Erreurs                                           []Probleme
	// Avertissements : faux dessins importés comme notes, canevas qui
	// référencent un dessin converti…
	Avertissements []Probleme
	// NotesNonImportees : notes atteintes par un lien symbolique (dossier ou
	// fichier) : Obsidian les montre, l'import ne les suit pas. Elles comptent
	// dans les notes du coffre et parmi les notes manquantes.
	NotesNonImportees []string
	// DossiersSymliens : dossiers en lien symbolique, non importés et non
	// parcourus (leur contenu est inconnu) : l'import est « à vérifier ».
	DossiersSymliens []string
	// NomsNonNFC : noms en Unicode décomposé (NFD, coffres venus d'un Mac),
	// copiés octet pour octet ; les liens les trouvent quand même (information).
	NomsNonNFC []string
	// Remplaces : fichiers remplacés (--overwrite) ; l'ancienne version est
	// dans <dossier de l'import>/remplaces/.
	Remplaces []string

	Liens BilanLiens

	NotesSource, NotesDestination int
	NotesManquantes               []string
}

// NbErreurs : erreurs de fichiers + dessins en échec.
func (r *Rapport) NbErreurs() int { return len(r.Erreurs) + len(r.DessinsEchecs) }

// Reussi : aucune erreur, aucun lien cassé introduit, aucune note manquante.
func (r *Rapport) Reussi() bool {
	return r.NbErreurs() == 0 && r.Liens.Introduits() == 0 && len(r.NotesManquantes) == 0 && len(r.DossiersSymliens) == 0
}

func (r *Rapport) total() Compte {
	var t Compte
	for _, c := range r.Comptes {
		t.Copies += c.Copies
		t.Convertis += c.Convertis
		t.DejaAJour += c.DejaAJour
		t.Conflits += c.Conflits
		t.Erreurs += c.Erreurs
		t.Remplaces += c.Remplaces
	}
	return t
}

// lisible : texte affichable ; un nom non UTF-8 est montré entre guillemets
// avec ses octets échappés (« "Caf\xe9.md" »).
func lisible(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	return strconv.Quote(s)
}

// code met un chemin en forme de code Markdown.
func code(s string) string {
	s = lisible(s)
	if strings.Contains(s, "`") {
		return "`` " + s + " ``"
	}
	return "`" + s + "`"
}

// Markdown écrit le rapport complet (fichier rapport.md).
func (r *Rapport) Markdown(w io.Writer) {
	p := func(format string, a ...any) { fmt.Fprintf(w, format, a...) }
	titre := "Rapport d'import Obsidian"
	if r.Simulation {
		titre += " (simulation : rien n'a été écrit)"
	}
	p("# %s\n\n", titre)
	p("- Date : %s\n- Durée : %s\n- Coffre (source, lecture seule) : %s\n- Destination : %s\n",
		r.Debut.Format("2006-01-02 15:04:05"), r.Duree.Round(time.Millisecond), code(r.Source), code(r.Destination))
	if r.DossierImport != "" {
		p("- Archive des originaux et rapport : %s\n", code(r.DossierImport))
	}
	p("\n## Bilan\n\n")
	r.bilan(w, "- ")

	p("\n## Fichiers par type\n\n")
	p("| Type | Copiés | Convertis | Déjà à jour | Conflits (non écrasés) | Erreurs | Total |\n|---|---:|---:|---:|---:|---:|---:|\n")
	for g := range nbGenres {
		c := r.Comptes[g]
		p("| %s | %d | %d | %d | %d | %d | %d |\n", Genre(g).Nom(), c.Copies, c.Convertis, c.DejaAJour, c.Conflits, c.Erreurs, c.Total())
	}
	t := r.total()
	p("| **Total** | %d | %d | %d | %d | %d | %d |\n\n", t.Copies, t.Convertis, t.DejaAJour, t.Conflits, t.Erreurs, t.Total())
	p("Dossiers : %d.\n", r.Dossiers)
	if n := r.Comptes[Note].AvecReferences; n > 0 {
		p("Notes copiées avec références mises à jour : %d.\n", n)
	}
	if t.Remplaces > 0 {
		p("Fichiers différents remplacés (--overwrite) : %d (anciennes versions sauvegardées dans « remplaces/ » du dossier de l'import).\n", t.Remplaces)
	}
	if n := r.corbeille(); n > 0 {
		p("Dont fichiers de la corbeille d'Obsidian (.trash/, --include-trash) : %d.\n", n)
	}

	p("\n## Ignorés\n\n")
	p("- Configuration d'Obsidian (.obsidian/) : %d fichier(s)\n", r.Ignores.Config)
	p("- Corbeille d'Obsidian (.trash/) : %d fichier(s)\n", r.Ignores.Corbeille)
	p("- Fichiers système (.DS_Store, Thumbs.db, @eaDir…) : %d\n", r.Ignores.Systeme)
	liste := func(titre string, l []string) {
		if len(l) == 0 {
			return
		}
		p("\n### %s (%d)\n\n", titre, len(l))
		for _, x := range l {
			p("- %s\n", code(x))
		}
	}
	liste("Fichiers et dossiers cachés (invisibles dans l'application)", r.Ignores.Caches)
	liste("Liens symboliques (non suivis)", r.Ignores.LiensSymboliques)
	liste("Fichiers spéciaux", r.Ignores.Speciaux)

	p("\n## Dessins Excalidraw\n\n- Convertis lors de cet import : %d\n- Déjà convertis et à jour : %d\n- Conflits (non écrasés) : %d\n- En échec (copiés tels quels, références inchangées) : %d\n",
		r.DessinsEcrits, r.DessinsDejaAJour, r.DessinsEnConflit, len(r.DessinsEchecs))
	if len(r.DessinsOK) > 0 {
		p("\n### Dessins convertibles et leur fichier .excalidraw\n\n")
		for _, d := range r.DessinsOK {
			p("- %s → %s (%d éléments, %d image(s))\n", code(d.Source), code(d.Cible), d.Elements, d.Images)
			for _, a := range d.Avertissements {
				p("  - ⚠ %s\n", a)
			}
		}
	}
	problemes := func(titre string, l []Probleme) {
		if len(l) == 0 {
			return
		}
		p("\n### %s (%d)\n\n", titre, len(l))
		for _, x := range l {
			p("- %s : %s\n", code(x.Chemin), x.Message)
		}
	}
	problemes("En échec", r.DessinsEchecs)

	p("\n## Liens et intégrations (dans la destination)\n\n")
	b := r.Liens
	p("- Liens : %d résolus, %d non résolus\n- Intégrations : %d résolues, %d non résolues\n",
		b.LiensResolus, b.LiensNonResolus, b.IntegrationsResolues, b.IntegrationsNonResolues)
	p("- Non résolus déjà dans Obsidian (préexistants) : %d\n- **Cassés par l'import : %d**\n", len(b.NonResolus)-b.Introduits(), b.Introduits())
	if len(b.NonResolus) > 0 {
		p("\n| Fichier | Ligne | Lien | Origine |\n|---|---:|---|---|\n")
		for _, l := range b.NonResolus {
			origine := "préexistant"
			if l.Introduit {
				origine = "**introduit par l'import** : " + l.Raison
			}
			p("| %s | %d | %s | %s |\n", code(l.Fichier), l.Ligne, code(l.Texte), origine)
		}
	}
	problemes("Notes dont des références sont mises à jour (contenu différent du coffre)", r.NotesModifiees)
	problemes("Notes copiées sans analyse des liens", r.NonAnalysees)

	p("\n## Notes : source et destination\n\n- Notes dans le coffre : %d\n- Notes dans la destination après import : %d\n- Notes manquantes : %d\n",
		r.NotesSource, r.NotesDestination, len(r.NotesManquantes))
	liste("Notes manquantes", r.NotesManquantes)
	liste("Notes non importées car atteintes par un lien symbolique (non suivi)", r.NotesNonImportees)
	liste("Dossiers en lien symbolique non importés (contenu non parcouru)", r.DossiersSymliens)
	problemes("Avertissements", r.Avertissements)
	liste("Fichiers remplacés (--overwrite), ancienne version dans « remplaces/ »", r.Remplaces)
	liste("Information : noms en Unicode décomposé (NFD), copiés à l'identique, liens résolus quand même", r.NomsNonNFC)

	liste("Formats non pris en charge, copiés tels quels", r.NonPrisEnCharge)
	problemes("Noms que l'application refuserait de créer (copiés quand même)", r.Noms)
	liste("Conflits : fichier déjà présent et différent, non écrasé (relancer avec --overwrite pour remplacer)", r.Conflits)
	problemes("Erreurs", r.Erreurs)
}

func (r *Rapport) corbeille() int {
	n := 0
	for _, c := range r.Comptes {
		n += c.DansLaCorbeille
	}
	return n
}

// bilan : les quelques lignes essentielles.
func (r *Rapport) bilan(w io.Writer, puce string) {
	p := func(format string, a ...any) { fmt.Fprintf(w, puce+format+"\n", a...) }
	t := r.total()
	verbe := "copiés ou convertis"
	if r.Simulation {
		verbe = "à copier ou convertir"
	}
	p("Fichiers %s : %d ; déjà à jour : %d ; conflits non écrasés : %d ; erreurs : %d", verbe, t.Copies+t.Convertis, t.DejaAJour, t.Conflits, t.Erreurs)
	p("Dessins Excalidraw : %d convertis, %d déjà à jour, %d en conflit, %d en échec", r.DessinsEcrits, r.DessinsDejaAJour, r.DessinsEnConflit, len(r.DessinsEchecs))
	p("Notes : %d dans le coffre, %d dans la destination après import, %d manquante(s)", r.NotesSource, r.NotesDestination, len(r.NotesManquantes))
	p("Liens non résolus : %d préexistant(s) dans le coffre, %d introduit(s) par l'import", len(r.Liens.NonResolus)-r.Liens.Introduits(), r.Liens.Introduits())
	if r.Reussi() {
		p("Résultat : OK")
	} else {
		p("Résultat : À VÉRIFIER (voir les erreurs ci-dessous)")
	}
}

// Resume écrit le résumé pour la console.
func (r *Rapport) Resume(w io.Writer) {
	p := func(format string, a ...any) { fmt.Fprintf(w, format, a...) }
	if r.Simulation {
		p("Import Obsidian — SIMULATION (--dry-run) : rien n'a été écrit.\n")
	} else {
		p("Import Obsidian terminé en %s.\n", r.Duree.Round(time.Millisecond))
	}
	p("Coffre : %s\nDestination : %s\n\n", r.Source, r.Destination)
	p("%-55s %7s %9s %8s %8s %7s\n", "Type", "Copiés", "Convertis", "À jour", "Conflits", "Erreurs")
	for g := range nbGenres {
		c := r.Comptes[g]
		p("%-55s %7d %9d %8d %8d %7d\n", Genre(g).Nom(), c.Copies, c.Convertis, c.DejaAJour, c.Conflits, c.Erreurs)
	}
	p("Ignorés : .obsidian %d, .trash %d, système %d, cachés %d, liens symboliques %d\n",
		r.Ignores.Config, r.Ignores.Corbeille, r.Ignores.Systeme, len(r.Ignores.Caches), len(r.Ignores.LiensSymboliques))
	if n := r.Comptes[Note].AvecReferences; n > 0 {
		p("Notes avec références mises à jour : %d\n", n)
	}
	b := r.Liens
	p("Liens : %d résolus, %d non résolus ; intégrations : %d résolues, %d non résolues\n\n",
		b.LiensResolus, b.LiensNonResolus, b.IntegrationsResolues, b.IntegrationsNonResolues)
	r.bilan(w, "  ")

	const max = 15
	section := func(titre string, l []string) {
		if len(l) == 0 {
			return
		}
		p("\n%s (%d) :\n", titre, len(l))
		for i, x := range l {
			if i == max {
				p("  … (%d de plus, voir le rapport complet)\n", len(l)-max)
				break
			}
			p("  - %s\n", lisible(x))
		}
	}
	var ls []string
	for _, d := range r.DessinsEchecs {
		ls = append(ls, d.Chemin+" : "+d.Message)
	}
	section("Dessins en échec (copiés tels quels)", ls)
	ls = nil
	for _, d := range r.DessinsOK {
		for _, a := range d.Avertissements {
			ls = append(ls, d.Source+" : "+a)
		}
	}
	section("Avertissements sur les dessins", ls)
	ls = nil
	for _, l := range b.NonResolus {
		s := fmt.Sprintf("%s:%d %s", l.Fichier, l.Ligne, l.Texte)
		if l.Introduit {
			s = "[INTRODUIT] " + s + " — " + l.Raison
		} else {
			s = "[préexistant] " + s
		}
		ls = append(ls, s)
	}
	section("Liens non résolus", ls)
	section("Notes manquantes", r.NotesManquantes)
	section("Notes non importées car atteintes par un lien symbolique (non suivi)", r.NotesNonImportees)
	section("Dossiers en lien symbolique non importés (contenu non parcouru)", r.DossiersSymliens)
	ls = nil
	for _, a := range r.Avertissements {
		ls = append(ls, a.Chemin+" : "+a.Message)
	}
	section("Avertissements", ls)
	section("Fichiers remplacés (--overwrite ; ancienne version dans « remplaces/ »)", r.Remplaces)
	section("Information : noms en Unicode décomposé (NFD), copiés à l'identique", r.NomsNonNFC)
	ls = nil
	for _, n := range r.NonAnalysees {
		ls = append(ls, n.Chemin+" : "+n.Message)
	}
	section("Notes copiées sans analyse des liens", ls)
	ls = nil
	for _, n := range r.Noms {
		ls = append(ls, n.Chemin+" : "+n.Message)
	}
	section("Noms que l'application refuserait de créer (copiés quand même)", ls)
	section("Formats non pris en charge (copiés tels quels)", r.NonPrisEnCharge)
	section("Conflits non écrasés (--overwrite pour remplacer)", r.Conflits)
	ls = nil
	for _, e := range r.Erreurs {
		ls = append(ls, e.Chemin+" : "+e.Message)
	}
	section("Erreurs", ls)
	if r.DossierImport != "" {
		if r.Simulation {
			p("\nRapport complet : %s\n", r.DossierImport)
		} else {
			p("\nRapport complet et originaux des dessins : %s\n", r.DossierImport)
		}
	}
}
