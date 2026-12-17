package web

import (
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strconv"

	"notes-app/server/internal/auth"
)

// Clés d'accès (passkeys, WebAuthn) : voir auth/clesacces.go.
//
// Gestion (session requise) :
//
//	GET  /api/cles-acces                        → {"disponible", "cles": [...]}
//	POST /api/cles-acces/enregistrement/debut   {"motDePasse", "code"?} → {"ceremonie", "options"}
//	POST /api/cles-acces/enregistrement/fin     {"ceremonie", "nom", "reponse"} → {"cle"}
//	POST /api/cles-acces/renommer               {"id", "nom"} → {"ok"}
//	POST /api/cles-acces/supprimer              {"id"} → {"ok"}
//
// Connexion (sans session) :
//
//	POST /api/connexion/cle-acces/debut  → {"ceremonie", "options"}
//	POST /api/connexion/cle-acces/fin    {"ceremonie", "reponse"} → comme /api/connexion

// tailleMaxReponseWebAuthn : taille maximale de la réponse d'un authentificateur.
const tailleMaxReponseWebAuthn = 64 << 10

func (s *Serveur) routesClesAcces(mux *http.ServeMux) {
	route := func(motif string, h http.HandlerFunc) {
		mux.Handle(motif, s.exigerSession(h))
	}
	route("GET /api/cles-acces", s.listerClesAcces)
	route("POST /api/cles-acces/enregistrement/debut", s.debutEnregistrementCle)
	route("POST /api/cles-acces/enregistrement/fin", s.finEnregistrementCle)
	route("POST /api/cles-acces/renommer", s.renommerCleAcces)
	route("POST /api/cles-acces/supprimer", s.supprimerCleAcces)
	mux.HandleFunc("POST /api/connexion/cle-acces/debut", s.debutConnexionCle)
	mux.HandleFunc("POST /api/connexion/cle-acces/fin", s.finConnexionCle)
}

// clesAccesDisponibles répond 404 si les clés d'accès ne sont pas utilisables
// sur ce serveur (origine publique en adresse IP).
func (s *Serveur) clesAccesDisponibles(w http.ResponseWriter, r *http.Request) bool {
	if s.clesAcces == nil {
		erreurJSON(w, r, http.StatusNotFound, "Clés d'accès indisponibles sur ce serveur.")
		return false
	}
	return true
}

// erreurCleAcces traduit une erreur du magasin de clés en réponse HTTP. Le
// détail technique (bibliothèque WebAuthn) va au journal, jamais à l'interface.
func (s *Serveur) erreurCleAcces(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, auth.ErrDefiInconnu):
		erreurJSON(w, r, http.StatusBadRequest, auth.ErrDefiInconnu.Error())
	case errors.Is(err, auth.ErrCleAccesIntrouvable):
		erreurJSON(w, r, http.StatusNotFound, auth.ErrCleAccesIntrouvable.Error())
	case errors.Is(err, auth.ErrTropDeClesAcces):
		erreurJSON(w, r, http.StatusConflict, auth.ErrTropDeClesAcces.Error())
	case errors.Is(err, auth.ErrNomCleAccesInvalide):
		erreurJSON(w, r, http.StatusBadRequest, auth.ErrNomCleAccesInvalide.Error())
	case errors.Is(err, auth.ErrCleAccesRefusee):
		s.journal.Warn("clé d'accès refusée", "detail", err.Error(), "ip", auth.IPReelle(r, s.cfg.ProxysConfiance))
		erreurJSON(w, r, http.StatusBadRequest, auth.ErrCleAccesRefusee.Error())
	default:
		s.journal.Error("clés d'accès : erreur interne", "erreur", err)
		erreurJSON(w, r, http.StatusInternalServerError, "Erreur interne.")
	}
}

func (s *Serveur) listerClesAcces(w http.ResponseWriter, r *http.Request) {
	if s.clesAcces == nil {
		ecrireJSON(w, http.StatusOK, map[string]any{"disponible": false, "cles": []auth.InfoCleAcces{}})
		return
	}
	ecrireJSON(w, http.StatusOK, map[string]any{"disponible": true, "cles": s.clesAcces.Lister()})
}

type demandeDebutEnregistrement struct {
	MotDePasse string `json:"motDePasse"`
	Code       string `json:"code"`
}

// debutEnregistrementCle exige, en plus de la session, le mot de passe (et
// le code TOTP s'il est actif). Le défi est lié à la session.
func (s *Serveur) debutEnregistrementCle(w http.ResponseWriter, r *http.Request) {
	if !s.clesAccesDisponibles(w, r) {
		return
	}
	var d demandeDebutEnregistrement
	if !lireJSON(w, r, &d) {
		return
	}
	idSession, ok := s.sessions.IDPublic(jetonCourant(r))
	if !ok {
		erreurJSON(w, r, http.StatusUnauthorized, "Connexion requise.")
		return
	}
	if !s.verifierMotDePasseRedemande(w, r, d.MotDePasse, d.Code, "enregistrement de clé d'accès") {
		return
	}
	options, ceremonie, err := s.clesAcces.DebutEnregistrement(idSession)
	if err != nil {
		s.erreurCleAcces(w, r, err)
		return
	}
	ecrireJSON(w, http.StatusOK, map[string]any{"ceremonie": ceremonie, "options": options})
}

type demandeFinCle struct {
	Ceremonie string          `json:"ceremonie"`
	Nom       string          `json:"nom"`
	Reponse   json.RawMessage `json:"reponse"`
}

func (s *Serveur) finEnregistrementCle(w http.ResponseWriter, r *http.Request) {
	if !s.clesAccesDisponibles(w, r) {
		return
	}
	var d demandeFinCle
	if !lireJSON(w, r, &d) {
		return
	}
	if len(d.Reponse) == 0 || len(d.Reponse) > tailleMaxReponseWebAuthn {
		erreurJSON(w, r, http.StatusBadRequest, "Requête invalide.")
		return
	}
	idSession, _ := s.sessions.IDPublic(jetonCourant(r))
	info, err := s.clesAcces.FinEnregistrement(idSession, d.Ceremonie, d.Nom, d.Reponse)
	if err != nil {
		s.erreurCleAcces(w, r, err)
		return
	}
	s.journal.Info("clé d'accès enregistrée", "nom", info.Nom, "synchronisee", info.Synchronisee,
		"ip", auth.IPReelle(r, s.cfg.ProxysConfiance))
	ecrireJSON(w, http.StatusOK, map[string]any{"cle": info})
}

type demandeRenommerCle struct {
	ID  string `json:"id"`
	Nom string `json:"nom"`
}

func (s *Serveur) renommerCleAcces(w http.ResponseWriter, r *http.Request) {
	if !s.clesAccesDisponibles(w, r) {
		return
	}
	var d demandeRenommerCle
	if !lireJSON(w, r, &d) {
		return
	}
	if err := s.clesAcces.Renommer(d.ID, d.Nom); err != nil {
		s.erreurCleAcces(w, r, err)
		return
	}
	ecrireJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Serveur) supprimerCleAcces(w http.ResponseWriter, r *http.Request) {
	if !s.clesAccesDisponibles(w, r) {
		return
	}
	var d demandeID
	if !lireJSON(w, r, &d) {
		return
	}
	if err := s.clesAcces.Supprimer(d.ID); err != nil {
		s.erreurCleAcces(w, r, err)
		return
	}
	s.journal.Info("clé d'accès supprimée", "ip", auth.IPReelle(r, s.cfg.ProxysConfiance))
	ecrireJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// debutConnexionCle : options de connexion (sans liste de clés : clés
// découvrables). Le défi est renvoyé même si aucune clé n'est enregistrée :
// la réponse ne révèle pas à un anonyme s'il en existe (la cérémonie échoue
// ensuite avec le message générique).
func (s *Serveur) debutConnexionCle(w http.ResponseWriter, r *http.Request) {
	if !s.clesAccesDisponibles(w, r) {
		return
	}
	options, ceremonie, err := s.clesAcces.DebutConnexion()
	if err != nil {
		s.erreurCleAcces(w, r, err)
		return
	}
	ecrireJSON(w, http.StatusOK, map[string]any{"ceremonie": ceremonie, "options": options})
}

// finConnexionCle vérifie la réponse de l'authentificateur. Les échecs sont
// comptés par le limiteur de la connexion (comme un mauvais mot de passe) et
// dans l'historique des connexions.
func (s *Serveur) finConnexionCle(w http.ResponseWriter, r *http.Request) {
	if !s.clesAccesDisponibles(w, r) {
		return
	}
	ip := auth.IPReelle(r, s.cfg.ProxysConfiance)
	cle := auth.CleLimitation(ip)
	var d demandeFinCle
	if !lireJSON(w, r, &d) {
		return
	}
	if len(d.Reponse) == 0 || len(d.Reponse) > tailleMaxReponseWebAuthn || d.Nom != "" {
		erreurJSON(w, r, http.StatusBadRequest, "Requête invalide.")
		return
	}
	if ok, reste := s.limiteur.Reserver(cle); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(max(1, int(math.Ceil(reste.Seconds())))))
		erreurJSON(w, r, http.StatusTooManyRequests, "Trop de tentatives. Réessayez dans "+formaterDuree(reste)+".")
		return
	}
	res, err := s.clesAcces.FinConnexion(d.Ceremonie, d.Reponse)
	if errors.Is(err, auth.ErrDefiInconnu) {
		// Défi expiré ou déjà utilisé : aucune signature n'a été vérifiée.
		s.limiteur.Annuler(cle)
		erreurJSON(w, r, http.StatusBadRequest, auth.ErrDefiInconnu.Error())
		return
	}
	if err != nil {
		s.limiteur.Echec(cle)
		s.connexions.Echec(auth.MasquerIP(ip))
		s.journal.Warn("échec de connexion par clé d'accès", "ip", ip, "detail", err.Error())
		erreurJSON(w, r, http.StatusUnauthorized, auth.ErrCleAccesRefusee.Error())
		return
	}
	s.limiteur.Succes(cle)
	if res.Alerte {
		s.journal.Warn("clé d'accès : compteur de signatures en régression (copie possible de la clé)", "nom", res.Cle.Nom, "ip", ip)
	}
	s.ouvrirSession(w, r, ip, auth.MethodeCleAcces, nil)
}
