package connecteur

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"notes-app/server/internal/fichiers"
	"notes-app/server/internal/liens"
)

// Limites des réponses des outils (l'assistant reçoit du texte : inutile de
// lui envoyer des mégaoctets).
const (
	// TailleMaxLecture : taille maximale du contenu renvoyé par read_note.
	TailleMaxLecture = 200 << 10
	maxListeNotes    = 2000
	maxEtiquettes    = 1000
	maxTachesRendues = 500
	maxNotesEtiquete = 1000
	dossierJournal   = "Journal" // comme l'interface (réglage vide)
	// dureeIndexListe : list_notes réutilise l'index s'il a été relu il y a
	// moins de ce délai (sinon relecture complète du dossier).
	dureeIndexListe = 5 * time.Second
)

// outil : un outil MCP.
type outil struct {
	nom         string
	titre       string
	description string
	schema      map[string]any
	ecriture    bool
	idempotent  bool
	executer    func(m *Serveur, ctx context.Context, acces Acces, args json.RawMessage) (string, error)
}

// erreurOutil : erreur montrée telle quelle à l'assistant (isError: true).
type erreurOutil struct{ message string }

func (e *erreurOutil) Error() string { return e.message }

func refus(format string, a ...any) error { return &erreurOutil{fmt.Sprintf(format, a...)} }

// schéma JSON d'un objet.
func objet(requis []string, props map[string]any) map[string]any {
	s := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(requis) > 0 {
		s["required"] = requis
	}
	return s
}

func chaine(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }

const descChemin = "Chemin de la note, relatif au dossier des notes, extension comprise (ex. « Projets/Idées.md »)."

var outils = []*outil{
	{
		nom:   "search_notes",
		titre: "Chercher dans les notes",
		description: "Cherche un texte (sans tenir compte des majuscules ni des accents) dans les noms des fichiers puis dans le " +
			"contenu des notes. Renvoie au plus 50 notes, avec le chemin, la date de modification et jusqu'à 3 extraits " +
			"(numéro de ligne et texte). « query » peut être vide si « tag » est donné : renvoie alors les notes de l'étiquette.",
		schema: objet(nil, map[string]any{
			"query":  chaine("Texte cherché (2 caractères au moins)."),
			"folder": chaine("Facultatif : ne chercher que dans ce dossier (et ses sous-dossiers), ex. « Projets »."),
			"tag":    chaine("Facultatif : seulement les notes portant cette étiquette (sans « # » ; sous-étiquettes comprises)."),
			"sort": map[string]any{"type": "string", "enum": []string{"relevance", "date", "name"},
				"description": "Ordre : relevance (noms puis contenu, par défaut), date (plus récentes d'abord) ou name."},
		}),
		executer: (*Serveur).chercher,
	},
	{
		nom:   "read_note",
		titre: "Lire une note",
		description: "Renvoie le contenu exact d'une note (Markdown) ou d'un autre fichier texte. Au-delà de 200 Kio, le " +
			"contenu est tronqué et la troncature est signalée à la fin.",
		schema:   objet([]string{"path"}, map[string]any{"path": chaine(descChemin)}),
		executer: (*Serveur).lire,
	},
	{
		nom:   "list_notes",
		titre: "Lister les notes",
		description: "Liste les fichiers et dossiers (les dossiers se terminent par « / »), un chemin par ligne, dans l'ordre " +
			"de l'arborescence. Sans « folder » : tout le dossier des notes. Au plus 2000 entrées (signalé si la liste est coupée).",
		schema: objet(nil, map[string]any{
			"folder": chaine("Facultatif : dossier à lister (ex. « Projets/2026 »)."),
		}),
		executer: (*Serveur).lister,
	},
	{
		nom:         "list_tags",
		titre:       "Lister les étiquettes",
		description: "Liste les étiquettes (#étiquette) utilisées dans les notes, avec le nombre de notes qui portent chacune.",
		schema:      objet(nil, map[string]any{}),
		executer:    (*Serveur).etiquettes,
	},
	{
		nom:         "notes_with_tag",
		titre:       "Notes d'une étiquette",
		description: "Liste les notes qui portent une étiquette (sous-étiquettes comprises : « projet » inclut « projet/x »).",
		schema:      objet([]string{"tag"}, map[string]any{"tag": chaine("Étiquette, avec ou sans « # ».")}),
		executer:    (*Serveur).notesEtiquette,
	},
	{
		nom:   "list_tasks",
		titre: "Lister les tâches",
		description: "Liste les cases à cocher (« - [ ] … ») de toutes les notes : chemin, numéro de ligne, texte exact de la " +
			"ligne et état. Par défaut seulement les tâches non faites. Au plus 500 tâches.",
		schema: objet(nil, map[string]any{
			"include_done": map[string]any{"type": "boolean", "description": "Inclure aussi les tâches cochées (faites). Défaut : false."},
		}),
		executer: (*Serveur).taches,
	},
	{
		nom:   "backlinks",
		titre: "Liens entrants",
		description: "Liste les notes qui contiennent un lien ([[…]], ![[…]] ou [texte](chemin)) vers cette note ou ce dossier, " +
			"avec le nombre de liens.",
		schema:   objet([]string{"path"}, map[string]any{"path": chaine("Chemin de la note ou du dossier visé.")}),
		executer: (*Serveur).liensEntrants,
	},
	{
		nom:   "get_daily_note",
		titre: "Note du jour",
		description: "Renvoie la note du jour (journal) d'une date, rangée dans le dossier du journal réglé par l'utilisateur " +
			"(« Journal » par défaut) sous le nom AAAA-MM-JJ.md. Ne la crée pas si elle n'existe pas.",
		schema: objet(nil, map[string]any{
			"date": chaine("Facultatif : date au format AAAA-MM-JJ. Défaut : aujourd'hui (heure du serveur)."),
		}),
		executer: (*Serveur).noteDuJour,
	},
	{
		nom:   "create_note",
		titre: "Créer une note",
		description: "Crée une nouvelle note .md avec le contenu donné (les dossiers manquants sont créés). Refuse d'écraser " +
			"une note existante : pour compléter une note, utilisez append_to_note. À n'utiliser qu'à la demande de l'utilisateur.",
		schema: objet([]string{"path", "content"}, map[string]any{
			"path":    chaine("Chemin de la nouvelle note, se terminant par « .md » (ex. « Inbox/Idée.md »)."),
			"content": chaine("Contenu Markdown de la note."),
		}),
		ecriture: true,
		executer: (*Serveur).creer,
	},
	{
		nom:   "append_to_note",
		titre: "Ajouter à la fin d'une note",
		description: "Ajoute du texte à la fin d'une note existante, sur une nouvelle ligne, sans modifier le reste. La " +
			"version précédente reste dans l'historique de la note. À n'utiliser qu'à la demande de l'utilisateur.",
		schema: objet([]string{"path", "text"}, map[string]any{
			"path": chaine(descChemin),
			"text": chaine("Texte Markdown à ajouter."),
		}),
		ecriture: true,
		executer: (*Serveur).ajouter,
	},
	{
		nom:   "set_task",
		titre: "Cocher ou décocher une tâche",
		description: "Coche (done = true) ou décoche une case à cocher. « line » et « expected_text » viennent de list_tasks " +
			"(ou de read_note : ligne complète, sans fin de ligne) ; si la ligne a changé entre-temps, rien n'est modifié.",
		schema: objet([]string{"path", "line", "expected_text", "done"}, map[string]any{
			"path":          chaine(descChemin),
			"line":          map[string]any{"type": "integer", "minimum": 1, "description": "Numéro de la ligne (1 = première)."},
			"expected_text": chaine("Texte exact actuel de la ligne (ex. « - [ ] Appeler Marie »)."),
			"done":          map[string]any{"type": "boolean", "description": "true = cocher, false = décocher."},
		}),
		ecriture:   true,
		idempotent: true,
		executer:   (*Serveur).cocher,
	},
}

func trouverOutil(nom string) *outil {
	for _, o := range outils {
		if o.nom == nom {
			return o
		}
	}
	return nil
}

// descriptionsOutils : réponse de tools/list (outils d'écriture seulement
// si la clé le permet).
func (m *Serveur) descriptionsOutils(ecriture bool) []map[string]any {
	out := make([]map[string]any, 0, len(outils))
	for _, o := range outils {
		if o.ecriture && !ecriture {
			continue
		}
		out = append(out, map[string]any{
			"name":        o.nom,
			"title":       o.titre,
			"description": o.description,
			"inputSchema": o.schema,
			"annotations": map[string]any{
				"title":           o.titre,
				"readOnlyHint":    !o.ecriture,
				"destructiveHint": false,
				"idempotentHint":  !o.ecriture || o.idempotent,
				"openWorldHint":   false,
			},
		})
	}
	return out
}

// resultat : résultat d'un appel d'outil.
func resultat(texte string, erreur bool) map[string]any {
	return map[string]any{
		"content": []map[string]any{{"type": "text", "text": texte}},
		"isError": erreur,
	}
}

// erreurParametres : arguments d'outil mal formés (champ inconnu, type
// incorrect) : erreur JSON-RPC -32602.
type erreurParametres struct{ message string }

func (e *erreurParametres) Error() string { return e.message }

func (m *Serveur) appeler(ctx context.Context, o *outil, args json.RawMessage, acces Acces) (map[string]any, *erreurParametres) {
	if o.ecriture && !acces.Ecriture {
		return resultat("Refusé : cette clé de connecteur est en lecture seule. L'utilisateur peut créer une clé avec "+
			"le droit d'écriture dans l'application de notes (menu du compte, « Connecteur IA »).", true), nil
	}
	if o.ecriture && !m.prendreQuota(acces.ID) {
		return resultat(fmt.Sprintf("Refusé : trop de modifications (%d par minute au plus pour une clé). "+
			"Attendez une minute avant de réessayer.", MaxEcrituresParMinute), true), nil
	}
	texte, err := o.executer(m, ctx, acces, args)
	var rd *refusDossier
	if o.ecriture && errors.As(err, &rd) {
		// Refus hors du dossier autorisé : rien n'a été lu ni écrit, la
		// modification n'est pas décomptée (voir rendreQuota).
		m.rendreQuota(acces.ID)
	}
	var ep *erreurParametres
	if errors.As(err, &ep) {
		return nil, ep
	}
	if err != nil {
		return resultat(m.messageErreur(o.nom, err), true), nil
	}
	return resultat(texte, false), nil
}

// refusDossier : modification refusée car hors du dossier de la clé.
type refusDossier struct{ erreurOutil }

func (e *refusDossier) Unwrap() error { return &e.erreurOutil }

// verifierDossier refuse une modification hors du dossier de la clé.
func verifierDossier(acces Acces, chemin string) error {
	if acces.Dossier == "" || strings.HasPrefix(chemin, acces.Dossier+"/") {
		return nil
	}
	return &refusDossier{erreurOutil{fmt.Sprintf("Refusé : cette clé ne peut modifier que le dossier « %s » (et ses sous-dossiers). "+
		"Choisissez un chemin qui commence par « %s/ ».", acces.Dossier, acces.Dossier)}}
}

// auditer note chaque modification faite par l'assistant (identifiant de la
// clé, jamais la clé elle-même).
func (m *Serveur) auditer(acces Acces, outil, chemin string) {
	m.journal.Info("connecteur IA : modification", "cle", acces.ID, "outil", outil, "chemin", chemin)
}

// messageErreur traduit une erreur en message pour l'assistant. Les erreurs
// du service de fichiers sont déjà en français et sans chemin du serveur ;
// les autres sont journalisées et remplacées par un message générique.
func (m *Serveur) messageErreur(nom string, err error) string {
	var eo *erreurOutil
	var conflit *fichiers.ErreurConflit
	switch {
	case errors.As(err, &eo):
		return eo.message
	case errors.As(err, &conflit):
		return conflit.Error() + " Relisez la note avant de réessayer."
	case errors.Is(err, fichiers.ErrExisteDeja):
		return "Une note ou un dossier existe déjà à ce chemin : rien n'a été écrasé. Pour compléter une note existante, utilisez append_to_note."
	case errors.Is(err, fichiers.ErrIntrouvable):
		return "Note ou dossier introuvable. Vérifiez le chemin avec search_notes ou list_notes."
	case errors.Is(err, fichiers.ErrCheminInvalide), errors.Is(err, fichiers.ErrNomInterdit),
		errors.Is(err, fichiers.ErrDemandeInvalide), errors.Is(err, fichiers.ErrEstUnDossier),
		errors.Is(err, fichiers.ErrTropGros), errors.Is(err, fichiers.ErrNonPrisEnCharge), errors.Is(err, fichiers.ErrOccupe):
		return err.Error()
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "Opération interrompue."
	default:
		m.journal.Error("connecteur IA : accès aux fichiers impossible", "outil", nom, "erreur", err)
		return "Erreur lors de l'accès aux fichiers."
	}
}

// decoder lit les arguments d'un outil (absents = objet vide). Un champ
// inconnu ou d'un mauvais type donne une erreur -32602.
func decoder(args json.RawMessage, v any) error {
	p := bytes.TrimSpace(args)
	if len(p) == 0 || bytes.Equal(p, []byte("null")) {
		p = []byte("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(p))
	dec.DisallowUnknownFields()
	if p[0] != '{' || dec.Decode(v) != nil {
		return &erreurParametres{"Paramètres invalides : vérifiez leurs noms et leurs types (voir le schéma de l'outil ; " +
			"aucun paramètre supplémentaire n'est accepté)."}
	}
	return nil
}

// chemin vérifie un chemin reçu de l'assistant (mêmes règles que pour
// l'interface : relatif, ni « .. », ni fichier caché, ni .trash, ni .notes-app).
func verifierChemin(c string) (string, error) {
	c = strings.TrimSpace(c)
	if c == "" {
		return "", refus("Paramètre « path » obligatoire.")
	}
	if err := fichiers.ValiderChemin(c); err != nil {
		return "", err
	}
	return c, nil
}

func enJSON(v any) (string, error) {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// --- Outils de lecture ----------------------------------------------------------------

var tris = map[string]string{"": "", "relevance": fichiers.TriPertinence, "date": fichiers.TriDate, "name": fichiers.TriNom}

func (m *Serveur) chercher(ctx context.Context, acces Acces, args json.RawMessage) (string, error) {
	var a struct {
		Query  string `json:"query"`
		Folder string `json:"folder"`
		Tag    string `json:"tag"`
		Sort   string `json:"sort"`
	}
	if err := decoder(args, &a); err != nil {
		return "", err
	}
	tri, ok := tris[a.Sort]
	if !ok {
		return "", refus("Paramètre « sort » invalide : relevance, date ou name.")
	}
	q := strings.TrimSpace(a.Query)
	if (q != "" || strings.TrimSpace(a.Tag) == "") && utf8.RuneCountInString(fichiers.Normaliser(q)) < fichiers.RechercheMinCaracteres {
		return "", refus("La recherche doit contenir au moins 2 caractères (ou donnez une étiquette avec « tag »).")
	}
	dossier := strings.TrimSuffix(strings.TrimSpace(a.Folder), "/")
	if dossier != "" {
		if err := fichiers.ValiderChemin(dossier); err != nil {
			return "", err
		}
	}
	liberer, err := m.prendreAnalyse(ctx)
	if err != nil {
		return "", err
	}
	defer liberer()
	res, err := m.notes.RechercherAvec(ctx, q, fichiers.FiltresRecherche{Dossier: dossier, Etiquette: a.Tag, Tri: tri})
	if err != nil {
		return "", err
	}
	if len(res) == 0 {
		return "Aucun résultat.", nil
	}
	return enJSON(map[string]any{"resultats": res, "nombre": len(res)})
}

func (m *Serveur) lire(ctx context.Context, acces Acces, args json.RawMessage) (string, error) {
	var a struct {
		Path string `json:"path"`
	}
	if err := decoder(args, &a); err != nil {
		return "", err
	}
	c, err := verifierChemin(a.Path)
	if err != nil {
		return "", err
	}
	contenu, _, err := m.notes.Lire(c)
	if err != nil {
		return "", err
	}
	return texteLimite(contenu)
}

// texteLimite renvoie le contenu (texte UTF-8) tronqué à TailleMaxLecture,
// sur une limite de caractère, avec un avertissement en cas de troncature.
func texteLimite(contenu []byte) (string, error) {
	if !utf8.Valid(contenu) {
		return "", refus("Ce fichier n'est pas du texte (image, PDF…) : il ne peut pas être lu par ce connecteur.")
	}
	if len(contenu) <= TailleMaxLecture {
		return string(contenu), nil
	}
	n := TailleMaxLecture
	for n > 0 && !utf8.RuneStart(contenu[n]) {
		n--
	}
	return string(contenu[:n]) + fmt.Sprintf("\n\n[Contenu tronqué : %d Kio affichés sur %d Kio.]", n>>10, len(contenu)>>10), nil
}

func (m *Serveur) lister(ctx context.Context, acces Acces, args json.RawMessage) (string, error) {
	var a struct {
		Folder string `json:"folder"`
	}
	if err := decoder(args, &a); err != nil {
		return "", err
	}
	dossier := strings.TrimSuffix(strings.TrimSpace(a.Folder), "/")
	if dossier != "" {
		if err := fichiers.ValiderChemin(dossier); err != nil {
			return "", err
		}
	}
	racine, err := m.notes.ArbreRecent(dureeIndexListe)
	if err != nil {
		return "", err
	}
	depart := racine
	if dossier != "" {
		depart = trouverNoeud(racine, dossier)
		if depart == nil || depart.Type != "dossier" {
			return "", refus("Dossier introuvable : %s", dossier)
		}
	}
	var b strings.Builder
	n, coupe := 0, false
	var parcourir func(*fichiers.Noeud)
	parcourir = func(d *fichiers.Noeud) {
		for _, e := range d.Enfants {
			if n >= maxListeNotes {
				coupe = true
				return
			}
			n++
			b.WriteString(e.Chemin)
			if e.Type == "dossier" {
				b.WriteString("/\n")
				parcourir(e)
			} else {
				b.WriteByte('\n')
			}
		}
	}
	parcourir(depart)
	if n == 0 {
		return "Dossier vide.", nil
	}
	if coupe {
		fmt.Fprintf(&b, "\n[Liste coupée à %d entrées : précisez « folder » pour voir la suite.]\n", maxListeNotes)
	}
	return b.String(), nil
}

func trouverNoeud(n *fichiers.Noeud, chemin string) *fichiers.Noeud {
	for _, e := range n.Enfants {
		if e.Chemin == chemin {
			return e
		}
		if e.Type == "dossier" && strings.HasPrefix(chemin, e.Chemin+"/") {
			return trouverNoeud(e, chemin)
		}
	}
	return nil
}

func (m *Serveur) etiquettes(ctx context.Context, acces Acces, args json.RawMessage) (string, error) {
	var a struct{}
	if err := decoder(args, &a); err != nil {
		return "", err
	}
	liberer, err := m.prendreAnalyse(ctx)
	if err != nil {
		return "", err
	}
	defer liberer()
	et, err := m.notes.Etiquettes(ctx)
	if err != nil {
		return "", err
	}
	if len(et) == 0 {
		return "Aucune étiquette.", nil
	}
	sortie := map[string]any{"etiquettes": et}
	if len(et) > maxEtiquettes {
		sortie = map[string]any{"etiquettes": et[:maxEtiquettes], "tronque": true}
	}
	return enJSON(sortie)
}

func (m *Serveur) notesEtiquette(ctx context.Context, acces Acces, args json.RawMessage) (string, error) {
	var a struct {
		Tag string `json:"tag"`
	}
	if err := decoder(args, &a); err != nil {
		return "", err
	}
	if strings.TrimSpace(a.Tag) == "" {
		return "", refus("Paramètre « tag » obligatoire.")
	}
	liberer, err := m.prendreAnalyse(ctx)
	if err != nil {
		return "", err
	}
	defer liberer()
	notes, err := m.notes.NotesEtiquetees(ctx, a.Tag)
	if err != nil {
		return "", err
	}
	if len(notes) == 0 {
		return "Aucune note ne porte cette étiquette.", nil
	}
	var b strings.Builder
	for i, n := range notes {
		if i >= maxNotesEtiquete {
			fmt.Fprintf(&b, "[Liste coupée à %d notes.]\n", maxNotesEtiquete)
			break
		}
		b.WriteString(n.Chemin)
		b.WriteByte('\n')
	}
	return b.String(), nil
}

func (m *Serveur) taches(ctx context.Context, acces Acces, args json.RawMessage) (string, error) {
	var a struct {
		IncludeDone bool `json:"include_done"`
	}
	if err := decoder(args, &a); err != nil {
		return "", err
	}
	liberer, err := m.prendreAnalyse(ctx)
	if err != nil {
		return "", err
	}
	defer liberer()
	toutes, tronque, err := m.notes.Taches(ctx)
	if err != nil {
		return "", err
	}
	garder := make([]fichiers.Tache, 0)
	for _, t := range toutes {
		if t.Cochee && !a.IncludeDone {
			continue
		}
		if len(garder) >= maxTachesRendues {
			tronque = true
			break
		}
		garder = append(garder, t)
	}
	if len(garder) == 0 && !tronque {
		return "Aucune tâche.", nil
	}
	return enJSON(map[string]any{"taches": garder, "tronque": tronque})
}

func (m *Serveur) liensEntrants(ctx context.Context, acces Acces, args json.RawMessage) (string, error) {
	var a struct {
		Path string `json:"path"`
	}
	if err := decoder(args, &a); err != nil {
		return "", err
	}
	c, err := verifierChemin(a.Path)
	if err != nil {
		return "", err
	}
	liberer, err := m.prendreAnalyse(ctx)
	if err != nil {
		return "", err
	}
	defer liberer()
	res, err := m.notes.LiensEntrants(ctx, c)
	if err != nil {
		return "", err
	}
	if len(res) == 0 {
		return "Aucune note ne pointe vers ce chemin.", nil
	}
	return enJSON(map[string]any{"notes": res})
}

func (m *Serveur) noteDuJour(ctx context.Context, acces Acces, args json.RawMessage) (string, error) {
	var a struct {
		Date string `json:"date"`
	}
	if err := decoder(args, &a); err != nil {
		return "", err
	}
	date := strings.TrimSpace(a.Date)
	if date == "" {
		date = m.maintenant().Format(time.DateOnly)
	} else if _, err := time.Parse(time.DateOnly, date); err != nil {
		return "", refus("Paramètre « date » invalide : format AAAA-MM-JJ attendu (ex. 2026-12-15).")
	}
	prefs, _, err := m.notes.LirePreferences()
	if err != nil {
		return "", err
	}
	dossier := dossierJournal
	if prefs.Journal != nil {
		if d := strings.Trim(strings.TrimSpace(prefs.Journal.Dossier), "/"); d != "" {
			dossier = d
		}
	}
	chemin := path.Join(dossier, date+".md")
	contenu, _, err := m.notes.Lire(chemin)
	if errors.Is(err, fichiers.ErrIntrouvable) {
		return fmt.Sprintf("Aucune note du jour pour le %s (chemin attendu : %s).", date, chemin), nil
	}
	if err != nil {
		return "", err
	}
	texte, err := texteLimite(contenu)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Note du jour du %s (%s) :\n\n%s", date, chemin, texte), nil
}

// --- Outils d'écriture ------------------------------------------------------------------

// verifierNote : chemin valide d'une note .md.
func verifierNote(p string) (string, error) {
	c, err := verifierChemin(p)
	if err != nil {
		return "", err
	}
	if !strings.HasSuffix(strings.ToLower(c), ".md") {
		return "", refus("Seules les notes Markdown (chemin se terminant par « .md ») sont acceptées.")
	}
	return c, nil
}

func (m *Serveur) creer(ctx context.Context, acces Acces, args json.RawMessage) (string, error) {
	var a struct {
		Path    string  `json:"path"`
		Content *string `json:"content"`
	}
	if err := decoder(args, &a); err != nil {
		return "", err
	}
	c, err := verifierNote(a.Path)
	if err != nil {
		return "", err
	}
	if a.Content == nil {
		return "", refus("Paramètre « content » obligatoire.")
	}
	if !utf8.ValidString(*a.Content) {
		return "", refus("Contenu non UTF-8.")
	}
	if err := verifierDossier(acces, c); err != nil {
		return "", err
	}
	if e, ok := m.notes.FormeExistante(c); ok {
		return "", refus("Refusé : « %s » existe déjà sous une forme qui ne diffère que par le codage des accents. "+
			"Utilisez exactement ce nom.", e)
	}
	if _, err := m.notes.Ecrire(c, []byte(*a.Content), ""); err != nil {
		return "", err
	}
	m.auditer(acces, "create_note", c)
	return "Note créée : " + c, nil
}

func (m *Serveur) ajouter(ctx context.Context, acces Acces, args json.RawMessage) (string, error) {
	var a struct {
		Path string `json:"path"`
		Text string `json:"text"`
	}
	if err := decoder(args, &a); err != nil {
		return "", err
	}
	c, err := verifierNote(a.Path)
	if err != nil {
		return "", err
	}
	if a.Text == "" {
		return "", refus("Paramètre « text » obligatoire.")
	}
	if err := verifierDossier(acces, c); err != nil {
		return "", err
	}
	if _, err := m.notes.AjouterALaFin(c, a.Text); err != nil {
		return "", err
	}
	m.auditer(acces, "append_to_note", c)
	return "Texte ajouté à la fin de " + c + ".", nil
}

func (m *Serveur) cocher(ctx context.Context, acces Acces, args json.RawMessage) (string, error) {
	var a struct {
		Path         string  `json:"path"`
		Line         int     `json:"line"`
		ExpectedText *string `json:"expected_text"`
		Done         *bool   `json:"done"`
	}
	if err := decoder(args, &a); err != nil {
		return "", err
	}
	c, err := verifierNote(a.Path)
	if err != nil {
		return "", err
	}
	if a.Line < 1 || a.ExpectedText == nil || a.Done == nil {
		return "", refus("Paramètres « line » (≥ 1), « expected_text » et « done » obligatoires.")
	}
	if err := verifierDossier(acces, c); err != nil {
		return "", err
	}
	if _, err := m.notes.BasculerCase(c, a.Line, *a.ExpectedText, *a.Done); err != nil {
		var conflit *fichiers.ErreurConflit
		if errors.As(err, &conflit) && !m.tacheALigne(c, a.Line) {
			return "", refus("Tâche introuvable à la ligne %d de « %s » : cette ligne n'existe pas ou n'est pas une case à cocher. "+
				"Utilisez list_tasks ou read_note pour obtenir le bon numéro de ligne et son texte exact.", a.Line, c)
		}
		return "", err
	}
	m.auditer(acces, "set_task", c)
	if *a.Done {
		return fmt.Sprintf("Tâche cochée (%s, ligne %d).", c, a.Line), nil
	}
	return fmt.Sprintf("Tâche décochée (%s, ligne %d).", c, a.Line), nil
}

// tacheALigne indique si la ligne n (à partir de 1) de la note existe et est
// une case à cocher hors code. Erreur de lecture : vrai (le message
// d'origine est alors conservé).
func (m *Serveur) tacheALigne(chemin string, n int) bool {
	contenu, _, err := m.notes.Lire(chemin)
	if err != nil {
		return true
	}
	lignes := bytes.Split(bytes.TrimPrefix(contenu, []byte("\xef\xbb\xbf")), []byte("\n"))
	if n < 1 || n > len(lignes) {
		return false
	}
	_, _, ok := liens.PositionCase(string(bytes.TrimSuffix(lignes[n-1], []byte("\r"))))
	return ok && !liens.LigneDansCode(contenu, n)
}
