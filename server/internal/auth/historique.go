package auth

import (
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"
)

// Historique des connexions : les dernières connexions réussies (bornées à
// MaxConnexionsHistorique) et un compteur des échecs depuis la dernière
// connexion réussie, enregistrés dans un petit fichier (.notes-app/
// connexions.json). Rien de secret : date, appareil reconnu, adresse IP
// masquée, méthode.
//
// Écritures : immédiate à chaque connexion réussie ; les échecs sont comptés
// en mémoire et enregistrés au plus une fois par delaiEcritureEchecs (une
// rafale de tentatives ne réécrit pas le fichier en boucle), à la connexion
// suivante, ou à l'arrêt (Fermer).

// MaxConnexionsHistorique : nombre de connexions réussies conservées.
const MaxConnexionsHistorique = 50

// delaiEcritureEchecs : intervalle minimal entre deux enregistrements dus aux échecs.
const delaiEcritureEchecs = 30 * time.Second

// Méthodes de connexion enregistrées.
const (
	MethodeMotDePasse     = "mot-de-passe"
	MethodeMotDePasseCode = "mot-de-passe+code"
	MethodeCleAcces       = "cle-acces"
	// MethodeRecuperation : mot de passe oublié (clé de récupération ou
	// lien reçu par e-mail).
	MethodeRecuperation = "recuperation"
)

// StockageFichier : un fichier interne de l'application (lecture : nil s'il
// n'existe pas encore ; écriture atomique).
type StockageFichier interface {
	Lire() ([]byte, error)
	Ecrire([]byte) error
}

// Connexion : une connexion réussie.
type Connexion struct {
	Date       time.Time `json:"date"`
	Systeme    string    `json:"systeme"`
	Navigateur string    `json:"navigateur"`
	IP         string    `json:"ip"` // masquée
	Methode    string    `json:"methode"`
}

// Echecs : tentatives échouées depuis la dernière connexion réussie.
type Echecs struct {
	Nombre  int       `json:"nombre"`
	Dernier time.Time `json:"dernier,omitzero"`
	IP      string    `json:"ip,omitempty"` // masquée, celle du dernier échec
}

type etatHistorique struct {
	Connexions []Connexion `json:"connexions"`
	Echecs     Echecs      `json:"echecs"`
}

// Historique : voir plus haut. Sûr pour un usage concurrent.
type Historique struct {
	mu         sync.Mutex
	etat       etatHistorique
	stockage   StockageFichier // nil : en mémoire seulement
	surErreur  func(error)
	maintenant func() time.Time

	derniereEcriture time.Time   // sous mu
	enAttente        bool        // échecs non encore enregistrés (sous mu)
	minuteur         *time.Timer // enregistrement différé programmé (sous mu)
	ferme            bool        // sous mu

	ecriture sync.Mutex // sérialise les écritures
	sequence uint64     // sous mu
	ecrite   uint64     // sous ecriture
}

// NouvelHistorique charge l'historique depuis st (nil : en mémoire). Un
// fichier illisible est ignoré (remplacé au prochain enregistrement) et
// signalé par l'erreur renvoyée, l'historique restant utilisable.
func NouvelHistorique(st StockageFichier, surErreur func(error)) (*Historique, error) {
	if surErreur == nil {
		surErreur = func(error) {}
	}
	h := &Historique{stockage: st, surErreur: surErreur, maintenant: time.Now}
	if st == nil {
		return h, nil
	}
	brut, err := st.Lire()
	if err != nil || brut == nil {
		return h, err
	}
	var e etatHistorique
	if err := json.Unmarshal(brut, &e); err != nil {
		return h, errors.New("historique des connexions illisible, ignoré")
	}
	for _, c := range e.Connexions {
		if c.Date.IsZero() {
			continue
		}
		c.Systeme, c.Navigateur, c.IP = nettoyerLibelle(c.Systeme), nettoyerLibelle(c.Navigateur), nettoyerLibelle(c.IP)
		switch c.Methode {
		case MethodeMotDePasse, MethodeMotDePasseCode, MethodeCleAcces, MethodeRecuperation:
		default:
			c.Methode = ""
		}
		h.etat.Connexions = append(h.etat.Connexions, c)
	}
	if n := len(h.etat.Connexions); n > MaxConnexionsHistorique {
		h.etat.Connexions = h.etat.Connexions[n-MaxConnexionsHistorique:]
	}
	if e.Echecs.Nombre > 0 {
		h.etat.Echecs = Echecs{Nombre: e.Echecs.Nombre, Dernier: e.Echecs.Dernier, IP: nettoyerLibelle(e.Echecs.IP)}
	}
	return h, nil
}

// Precedente : ce qui est montré juste après une connexion réussie.
type Precedente struct {
	Connexion *Connexion `json:"precedente"` // nil : première connexion enregistrée
	Echecs    *Echecs    `json:"echecs"`     // nil : aucun échec
}

// Succes enregistre une connexion réussie (écriture immédiate) et renvoie la
// connexion précédente et les échecs survenus depuis.
func (h *Historique) Succes(c Connexion) Precedente {
	h.mu.Lock()
	if c.Date.IsZero() {
		c.Date = h.maintenant()
	}
	var p Precedente
	if n := len(h.etat.Connexions); n > 0 {
		prec := h.etat.Connexions[n-1]
		p.Connexion = &prec
	}
	if h.etat.Echecs.Nombre > 0 {
		e := h.etat.Echecs
		p.Echecs = &e
	}
	h.etat.Echecs = Echecs{}
	h.etat.Connexions = append(h.etat.Connexions, c)
	if n := len(h.etat.Connexions); n > MaxConnexionsHistorique {
		h.etat.Connexions = slices.Clone(h.etat.Connexions[n-MaxConnexionsHistorique:])
	}
	h.enAttente = false
	donnees, seq := h.instantaneVerrouille()
	h.mu.Unlock()
	h.ecrire(donnees, seq)
	return p
}

// Echec compte une tentative échouée (ipMasquee : voir MasquerIP).
// L'enregistrement est différé (voir delaiEcritureEchecs).
func (h *Historique) Echec(ipMasquee string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.etat.Echecs.Nombre++
	h.etat.Echecs.Dernier = h.maintenant()
	h.etat.Echecs.IP = ipMasquee
	if h.stockage == nil || h.ferme {
		return
	}
	h.enAttente = true
	if h.minuteur != nil {
		return // un enregistrement est déjà programmé
	}
	attente := max(0, delaiEcritureEchecs-h.maintenant().Sub(h.derniereEcriture))
	h.minuteur = time.AfterFunc(attente, h.ecrireEnAttente)
}

// ecrireEnAttente enregistre les échecs en attente (minuteur).
func (h *Historique) ecrireEnAttente() {
	h.mu.Lock()
	h.minuteur = nil
	if !h.enAttente {
		h.mu.Unlock()
		return
	}
	h.enAttente = false
	donnees, seq := h.instantaneVerrouille()
	h.mu.Unlock()
	h.ecrire(donnees, seq)
}

// Lister renvoie les connexions (la plus récente d'abord) et les échecs
// depuis la dernière connexion réussie.
func (h *Historique) Lister() ([]Connexion, Echecs) {
	h.mu.Lock()
	defer h.mu.Unlock()
	liste := slices.Clone(h.etat.Connexions)
	slices.Reverse(liste)
	if liste == nil {
		liste = []Connexion{}
	}
	return liste, h.etat.Echecs
}

// Fermer enregistre les échecs en attente et arrête le minuteur (arrêt du serveur).
func (h *Historique) Fermer() {
	h.mu.Lock()
	h.ferme = true
	if h.minuteur != nil {
		h.minuteur.Stop()
		h.minuteur = nil
	}
	if !h.enAttente || h.stockage == nil {
		h.mu.Unlock()
		return
	}
	h.enAttente = false
	donnees, seq := h.instantaneVerrouille()
	h.mu.Unlock()
	h.ecrire(donnees, seq)
}

func (h *Historique) instantaneVerrouille() ([]byte, uint64) {
	if h.stockage == nil {
		return nil, 0
	}
	b, _ := json.Marshal(h.etat)
	h.sequence++
	h.derniereEcriture = h.maintenant()
	return append(b, '\n'), h.sequence
}

func (h *Historique) ecrire(donnees []byte, seq uint64) {
	if h.stockage == nil || donnees == nil {
		return
	}
	h.ecriture.Lock()
	defer h.ecriture.Unlock()
	if seq <= h.ecrite {
		return
	}
	if err := h.stockage.Ecrire(donnees); err != nil {
		h.surErreur(err)
		return
	}
	h.ecrite = seq
}
