// Package connecteur implémente le connecteur IA du serveur de notes : un
// serveur MCP (Model Context Protocol) minimal, sans dépendance tierce, qui
// permet à un assistant IA externe de chercher, lire et (si la clé le
// permet) compléter les notes.
//
// Ce paquet ne traite que le protocole JSON-RPC 2.0 et les outils ; le
// transport HTTP (« Streamable HTTP » : POST /mcp, réponse application/json),
// l'authentification par clé et les protections sont dans le paquet web.
// Toute lecture et toute écriture passent par fichiers.Service (os.Root,
// validation des chemins, écriture atomique, conflits, historique).
package connecteur

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"sync"
	"time"

	"notes-app/server/internal/fichiers"
)

// Versions du protocole MCP acceptées, de la plus récente à la plus ancienne.
var VersionsProtocole = []string{"2025-11-25", "2025-06-18", "2025-03-26"}

// VersionServeur : version annoncée dans serverInfo.
const VersionServeur = "1.0.0"

// NomServeur : nom annoncé dans serverInfo.
const NomServeur = "notes"

// MaxLot : nombre maximal de messages dans un lot JSON-RPC.
const MaxLot = 20

// MaxAppelsLot : nombre maximal d'appels d'outils (tools/call) dans un lot.
const MaxAppelsLot = 5

// TailleMaxReponse : taille maximale d'une réponse (message unique ou lot).
// Au-delà, les réponses en trop sont remplacées par une erreur.
const TailleMaxReponse = 1 << 20

// Quota d'écriture : MaxEcrituresParMinute appels d'outils d'écriture par
// clé et par minute glissante.
const MaxEcrituresParMinute = 30

// attenteAnalyse : attente maximale de la place réservée au connecteur pour
// les outils qui relisent toutes les notes (variable pour les tests).
var attenteAnalyse = 10 * time.Second

// Acces : ce que la clé présentée autorise.
type Acces struct {
	// ID : identifiant de la clé (jamais la clé elle-même), pour le journal
	// et le quota d'écriture.
	ID string
	// Ecriture : outils de modification autorisés.
	Ecriture bool
	// Dossier : si non vide, modifications limitées à ce dossier.
	Dossier string
}

// Codes d'erreur JSON-RPC 2.0.
const (
	ErrAnalyse            = -32700
	ErrRequeteInvalide    = -32600
	ErrMethodeInconnue    = -32601
	ErrParametresInvalide = -32602
	ErrInterne            = -32603
)

// VersionAcceptee indique si v est une version du protocole prise en charge.
func VersionAcceptee(v string) bool { return slices.Contains(VersionsProtocole, v) }

// negocierVersion renvoie la version demandée si elle est prise en charge,
// sinon la plus récente.
func negocierVersion(demandee string) string {
	if VersionAcceptee(demandee) {
		return demandee
	}
	return VersionsProtocole[0]
}

// Serveur répond aux messages MCP pour le service de notes donné.
type Serveur struct {
	notes      *fichiers.Service
	journal    *slog.Logger
	maintenant func() time.Time

	// analyse : un seul outil « lourd » (recherche, tâches, étiquettes,
	// liens entrants) du connecteur à la fois, pour laisser les places de
	// recherche et d'analyse du service à l'interface.
	analyse chan struct{}

	// ecritures : dates des dernières écritures, par clé (quota).
	ecrituresMu sync.Mutex
	ecritures   map[string][]time.Time
}

// Nouveau prépare le connecteur. journal peut être nil.
func Nouveau(notes *fichiers.Service, journal *slog.Logger) *Serveur {
	if journal == nil {
		journal = slog.New(slog.DiscardHandler)
	}
	return &Serveur{notes: notes, journal: journal, maintenant: time.Now,
		analyse: make(chan struct{}, 1), ecritures: map[string][]time.Time{}}
}

// DefinirJournal remplace le journal (tests).
func (m *Serveur) DefinirJournal(j *slog.Logger) { m.journal = j }

// rendreQuota annule la dernière écriture décomptée pour la clé id : une
// modification refusée parce qu'elle sort du dossier autorisé n'a rien lu ni
// écrit et ne consomme pas le quota. Aucun risque de sondage : ce refus ne
// révèle rien que la lecture (globale pour toute clé) ne donne déjà, et il
// ne coûte qu'une comparaison de chaînes.
func (m *Serveur) rendreQuota(id string) {
	m.ecrituresMu.Lock()
	defer m.ecrituresMu.Unlock()
	if v := m.ecritures[id]; len(v) > 0 {
		m.ecritures[id] = v[:len(v)-1]
	}
}

// prendreQuota enregistre une écriture de la clé id ; false si le quota de
// la minute écoulée est atteint.
func (m *Serveur) prendreQuota(id string) bool {
	m.ecrituresMu.Lock()
	defer m.ecrituresMu.Unlock()
	now := m.maintenant()
	recentes := m.ecritures[id][:0]
	for _, t := range m.ecritures[id] {
		if now.Sub(t) < time.Minute {
			recentes = append(recentes, t)
		}
	}
	if len(recentes) >= MaxEcrituresParMinute {
		m.ecritures[id] = recentes
		return false
	}
	m.ecritures[id] = append(recentes, now)
	if len(m.ecritures) > 1000 { // clés révoquées : oubli des plus anciennes entrées
		for k, v := range m.ecritures {
			if len(v) == 0 || now.Sub(v[len(v)-1]) >= time.Minute {
				delete(m.ecritures, k)
			}
		}
	}
	return true
}

// prendreAnalyse réserve la place des outils lourds (attente bornée).
func (m *Serveur) prendreAnalyse(ctx context.Context) (func(), error) {
	minuteur := time.NewTimer(attenteAnalyse)
	defer minuteur.Stop()
	select {
	case m.analyse <- struct{}{}:
		return func() { <-m.analyse }, nil
	case <-minuteur.C:
		return nil, refus("Le connecteur est occupé par une autre recherche : réessayez dans un instant.")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// DefinirHorloge remplace l'horloge (tests : note du jour).
func (m *Serveur) DefinirHorloge(f func() time.Time) { m.maintenant = f }

type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  *string         `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   json.RawMessage `json:"error,omitempty"`
}

type erreurRPC struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type reponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *erreurRPC      `json:"error,omitempty"`
}

var idNul = json.RawMessage("null")

func reponseErreur(id json.RawMessage, code int, msg string) *reponse {
	if id == nil {
		id = idNul
	}
	return &reponse{JSONRPC: "2.0", ID: id, Error: &erreurRPC{Code: code, Message: msg}}
}

// idValide : chaîne ou nombre (MCP interdit null).
func idValide(id json.RawMessage) bool {
	var v any
	if json.Unmarshal(id, &v) != nil {
		return false
	}
	switch v.(type) {
	case string, float64:
		return true
	}
	return false
}

// Traiter analyse le corps d'une requête POST /mcp (message unique ou lot)
// et renvoie la réponse JSON à envoyer. corps = nil : aucune réponse (que
// des notifications ou des réponses du client : HTTP 202 sans corps).
// analyse = true : le corps n'est pas du JSON valide (HTTP 400).
func (m *Serveur) Traiter(ctx context.Context, corps []byte, acces Acces) (sortie []byte, analyse bool) {
	brut := bytes.TrimSpace(corps)
	if !json.Valid(brut) {
		return encoder(reponseErreur(nil, ErrAnalyse, "JSON invalide.")), true
	}
	if len(brut) > 0 && brut[0] == '[' {
		var lot []json.RawMessage
		if err := json.Unmarshal(brut, &lot); err != nil || len(lot) == 0 {
			return encoder(reponseErreur(nil, ErrRequeteInvalide, "Lot vide ou invalide.")), false
		}
		if len(lot) > MaxLot {
			return encoder(reponseErreur(nil, ErrRequeteInvalide, "Lot trop grand (20 messages au plus).")), false
		}
		appels := 0
		for _, el := range lot {
			var en struct {
				Method string `json:"method"`
			}
			if json.Unmarshal(el, &en) == nil && en.Method == "tools/call" {
				appels++
			}
		}
		if appels > MaxAppelsLot {
			return encoder(reponseErreur(nil, ErrRequeteInvalide, "Lot trop grand : 5 appels d'outils au plus par lot.")), false
		}
		var reps []json.RawMessage
		total := 2
		for _, el := range lot {
			r := m.traiterUn(ctx, el, acces)
			if r == nil {
				continue
			}
			b := bytes.TrimSuffix(encoder(r), []byte("\n"))
			if total+len(b)+1 > TailleMaxReponse {
				b = bytes.TrimSuffix(encoder(reponseTropGrande(r.ID)), []byte("\n"))
			}
			total += len(b) + 1
			reps = append(reps, b)
		}
		if len(reps) == 0 {
			return nil, false
		}
		return encoder(reps), false
	}
	r := m.traiterUn(ctx, brut, acces)
	if r == nil {
		return nil, false
	}
	b := encoder(r)
	if len(b) > TailleMaxReponse {
		b = encoder(reponseTropGrande(r.ID))
	}
	return b, false
}

// reponseTropGrande remplace une réponse qui dépasserait TailleMaxReponse.
func reponseTropGrande(id json.RawMessage) *reponse {
	return reponseErreur(id, ErrInterne, "Réponse trop grande (1 Mio au plus par requête) : "+
		"faites moins d'appels par lot, ou lisez moins de notes à la fois.")
}

func encoder(v any) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return []byte(`{"jsonrpc":"2.0","id":null,"error":{"code":-32603,"message":"Erreur interne."}}` + "\n")
	}
	return b.Bytes()
}

// traiterUn traite un message ; nil = pas de réponse (notification, ou
// réponse envoyée par le client).
func (m *Serveur) traiterUn(ctx context.Context, brut json.RawMessage, acces Acces) *reponse {
	brut = bytes.TrimSpace(brut)
	if len(brut) == 0 || brut[0] != '{' {
		return reponseErreur(nil, ErrRequeteInvalide, "Message JSON-RPC attendu (objet).")
	}
	var msg message
	if err := json.Unmarshal(brut, &msg); err != nil {
		return reponseErreur(nil, ErrRequeteInvalide, "Message JSON-RPC invalide.")
	}
	id := msg.ID
	if id != nil && !idValide(id) {
		return reponseErreur(nil, ErrRequeteInvalide, "Identifiant de requête invalide (chaîne ou nombre attendu).")
	}
	if msg.JSONRPC != "2.0" {
		return reponseErreur(id, ErrRequeteInvalide, "Version JSON-RPC 2.0 attendue.")
	}
	if msg.Method == nil {
		if msg.Result != nil || msg.Error != nil {
			return nil // réponse du client à une requête du serveur : ignorée
		}
		return reponseErreur(id, ErrRequeteInvalide, "Champ « method » manquant.")
	}
	if id == nil {
		return nil // notification (notifications/initialized, cancelled…) : rien à répondre
	}
	res, e := m.methode(ctx, *msg.Method, msg.Params, acces)
	if e != nil {
		return reponseErreur(id, e.Code, e.Message)
	}
	return &reponse{JSONRPC: "2.0", ID: id, Result: res}
}

// paramsObjet décode des paramètres (objet JSON ; absents = objet vide).
func paramsObjet(params json.RawMessage, v any) bool {
	p := bytes.TrimSpace(params)
	if len(p) == 0 || bytes.Equal(p, []byte("null")) {
		p = []byte("{}")
	}
	if p[0] != '{' {
		return false
	}
	return json.Unmarshal(p, v) == nil
}

func (m *Serveur) methode(ctx context.Context, nom string, params json.RawMessage, acces Acces) (any, *erreurRPC) {
	switch nom {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if !paramsObjet(params, &p) {
			return nil, &erreurRPC{ErrParametresInvalide, "Paramètres d'initialisation invalides."}
		}
		return map[string]any{
			"protocolVersion": negocierVersion(p.ProtocolVersion),
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": NomServeur, "title": "Notes", "version": VersionServeur},
			"instructions":    instructions(acces),
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": m.descriptionsOutils(acces.Ecriture)}, nil
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if !paramsObjet(params, &p) || p.Name == "" {
			return nil, &erreurRPC{ErrParametresInvalide, "Paramètres invalides : « name » (nom de l'outil) est obligatoire."}
		}
		o := trouverOutil(p.Name)
		if o == nil {
			return nil, &erreurRPC{ErrParametresInvalide, "Outil inconnu : " + p.Name}
		}
		res, ep := m.appeler(ctx, o, p.Arguments, acces)
		if ep != nil {
			return nil, &erreurRPC{ErrParametresInvalide, ep.message}
		}
		return res, nil
	default:
		return nil, &erreurRPC{ErrMethodeInconnue, "Méthode inconnue : " + nom}
	}
}

func instructions(acces Acces) string {
	t := "Ce serveur donne accès aux notes Markdown personnelles de l'utilisateur (style Obsidian : liens [[Nom de note]], " +
		"étiquettes #étiquette, cases à cocher « - [ ] »). Les chemins sont relatifs au dossier des notes, avec « / » comme " +
		"séparateur et l'extension comprise (ex. « Projets/Idées.md »). Commencez par search_notes ou list_notes pour trouver " +
		"une note, puis read_note pour la lire. Ne lisez que ce qui est utile à la question posée."
	if acces.Ecriture {
		t += " Les modifications (create_note, append_to_note, set_task) sont enregistrées directement dans les notes de " +
			"l'utilisateur : ne les faites que s'il le demande. Aucune note n'est jamais écrasée ni supprimée."
		if acces.Dossier != "" {
			t += " Cette clé ne peut modifier que le dossier « " + acces.Dossier + " » (et ses sous-dossiers)."
		}
	} else {
		t += " Cette clé est en lecture seule : aucune modification n'est possible."
	}
	return t
}
