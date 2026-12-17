package web

import (
	"errors"
	"io"
	"math"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"notes-app/server/internal/auth"
	"notes-app/server/internal/connecteur"
)

// Connecteur IA : serveur MCP (transport « Streamable HTTP » minimal, sans
// SSE) sur POST /mcp, pour un assistant IA externe muni d'une clé créée dans
// l'interface. Désactivable par NOTES_CONNECTEUR_IA=0 (routes en 404).
//
// Sécurité :
//   - ni cookie ni session : seule la clé (en-tête « Authorization: Bearer »
//     ou chemin /mcp/<clé>) donne accès ; elle n'est jamais journalisée ;
//   - les clés inconnues sont comptées par un limiteur dédié, par IP réelle ;
//   - exemptée de la vérification d'origine du reste de l'API (les clients
//     MCP n'envoient souvent pas Origin), mais un Origin présent et différent
//     de l'origine publique est refusé (protection contre le DNS rebinding) ;
//   - corps limité à 1 Mio, requêtes simultanées limitées.

// maxRequetesConnecteur : requêtes MCP traitées en même temps ; au-delà,
// attente bornée par attenteConnecteur, puis 503.
const maxRequetesConnecteur = 4

// attenteConnecteur : attente maximale d'une place (variable pour les tests).
var attenteConnecteur = 5 * time.Second

// estCheminMCP : /mcp ou /mcp/<clé> (caractères base64url seulement).
func estCheminMCP(p string) bool {
	if p == "/mcp" {
		return true
	}
	cle, ok := strings.CutPrefix(p, "/mcp/")
	return ok && cle != "" && len(cle) <= 100 && strings.Trim(cle, base64url) == ""
}

const base64url = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"

// routesConnecteur enregistre les routes du connecteur IA (si activé).
func (s *Serveur) routesConnecteur(mux *http.ServeMux) {
	if !s.cfg.ConnecteurIA {
		// Sans cela, /mcp serait servi par l'interface.
		mux.HandleFunc("/mcp", http.NotFound)
		mux.HandleFunc("/mcp/", http.NotFound)
		return
	}
	route := func(motif string, h http.HandlerFunc) {
		mux.Handle(motif, s.exigerSession(h))
	}
	route("GET /api/connecteurs", s.listerConnecteurs)
	route("POST /api/connecteurs", s.creerConnecteur)
	route("POST /api/connecteurs/supprimer", s.supprimerConnecteur)

	mux.HandleFunc("/mcp", s.mcp)
	mux.HandleFunc("/mcp/{cle}", s.mcp)
	mux.HandleFunc("/mcp/", http.NotFound)
}

// --- Gestion des clés (session requise) ----------------------------------------------

// listerConnecteurs : GET /api/connecteurs → {"connecteurs": [{"id", "nom",
// "droits", "cree", "derniereUtilisation"}]}.
func (s *Serveur) listerConnecteurs(w http.ResponseWriter, r *http.Request) {
	liste, err := s.notes.ListerConnecteurs()
	if err != nil {
		s.erreurFichiers(w, r, err)
		return
	}
	ecrireJSON(w, http.StatusOK, map[string]any{"connecteurs": liste})
}

type demandeConnecteur struct {
	Nom     string `json:"nom"`
	Droits  string `json:"droits"`
	Dossier string `json:"dossier"`
	// Le mot de passe (et le code TOTP s'il est activé) est redemandé :
	// une session volée ou un poste resté ouvert ne suffit pas pour créer
	// un accès durable aux notes.
	MotDePasse string `json:"motDePasse"`
	Code       string `json:"code"`
}

// creerConnecteur : POST /api/connecteurs {"nom", "droits": "lecture"|
// "ecriture", "dossier"?, "motDePasse", "code"?} → {"id", "cle", "url"}.
// La clé n'est renvoyée qu'ici, une seule fois. Mot de passe ou code faux :
// 403 (pas 401, qui signifierait « session expirée » pour l'interface),
// compté par le limiteur de la connexion.
func (s *Serveur) creerConnecteur(w http.ResponseWriter, r *http.Request) {
	var d demandeConnecteur
	if !lireJSON(w, r, &d) {
		return
	}
	if !s.verifierMotDePasseRedemande(w, r, d.MotDePasse, d.Code, "création de clé de connecteur IA") {
		return
	}
	ip := auth.IPReelle(r, s.cfg.ProxysConfiance)
	c, cle, err := s.notes.CreerConnecteur(d.Nom, d.Droits, d.Dossier)
	if err != nil {
		s.erreurFichiers(w, r, err)
		return
	}
	s.journal.Info("clé de connecteur IA créée", "id", c.ID, "droits", c.Droits, "dossier", c.Dossier, "ip", ip)
	ecrireJSON(w, http.StatusOK, map[string]any{"id": c.ID, "cle": cle, "url": s.cfg.OriginePublique + "/mcp", "connecteur": c})
}

// supprimerConnecteur : POST /api/connecteurs/supprimer {"id"} → {"ok": true} ;
// 404 si la clé n'existe pas.
func (s *Serveur) supprimerConnecteur(w http.ResponseWriter, r *http.Request) {
	var d demandeID
	if !lireJSON(w, r, &d) {
		return
	}
	if err := s.notes.SupprimerConnecteur(d.ID); err != nil {
		s.erreurFichiers(w, r, err)
		return
	}
	s.journal.Info("clé de connecteur IA révoquée", "id", d.ID)
	ecrireJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- Point d'accès MCP ------------------------------------------------------------------

// cleBearer extrait la clé de l'en-tête « Authorization: Bearer <clé> ».
func cleBearer(r *http.Request) string {
	v := strings.TrimSpace(r.Header.Get("Authorization"))
	schema, cle, ok := strings.Cut(v, " ")
	if !ok || !strings.EqualFold(schema, "Bearer") {
		return ""
	}
	return strings.TrimSpace(cle)
}

// mcp : POST /mcp ou /mcp/{cle} (JSON-RPC 2.0, message unique ou lot) →
// réponse application/json, ou 202 sans corps pour des notifications.
// GET et DELETE : 405 (pas de flux SSE, pas de session côté serveur).
func (s *Serveur) mcp(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	if o := r.Header.Get("Origin"); o != "" && o != s.cfg.OriginePublique {
		erreurJSON(w, r, http.StatusForbidden, "Origine de la requête non autorisée.")
		return
	}
	if r.Method != http.MethodPost {
		h.Set("Allow", http.MethodPost)
		erreurJSON(w, r, http.StatusMethodNotAllowed, "Seule la méthode POST est acceptée.")
		return
	}

	cle := r.PathValue("cle")
	if cle == "" {
		cle = cleBearer(r)
	}
	if cle == "" {
		h.Set("WWW-Authenticate", `Bearer realm="notes"`)
		erreurJSON(w, r, http.StatusUnauthorized, "Clé de connecteur manquante (en-tête « Authorization: Bearer <clé> »).")
		return
	}
	// La clé est vérifiée d'abord (en mémoire, sans calcul coûteux) : une clé
	// valide passe toujours, même depuis une adresse bloquée (adresses de
	// fournisseur partagées, proxy mal réglé). Seuls les échecs sont limités.
	// Les clés font 256 bits : le blocage limite le bruit et la charge, pas
	// une devinette qui serait de toute façon impossible.
	c, ok := s.notes.VerifierConnecteur(cle)
	if !ok {
		ip := auth.CleLimitation(auth.IPReelle(r, s.cfg.ProxysConfiance))
		// Reserver compte aussi les tentatives simultanées et applique le
		// plafond global d'échecs (rafales parallèles, nombreuses adresses).
		if libre, reste := s.limiteurConnecteur.Reserver(ip); !libre {
			h.Set("Retry-After", strconv.Itoa(max(1, int(math.Ceil(reste.Seconds())))))
			erreurJSON(w, r, http.StatusTooManyRequests, "Trop de tentatives. Réessayez dans "+formaterDuree(reste)+".")
			return
		}
		s.limiteurConnecteur.Echec(ip)
		h.Set("WWW-Authenticate", `Bearer realm="notes", error="invalid_token"`)
		erreurJSON(w, r, http.StatusUnauthorized, "Clé de connecteur inconnue ou révoquée.")
		return
	}

	if v := r.Header.Get("Mcp-Protocol-Version"); v != "" && !connecteur.VersionAcceptee(v) {
		erreurJSON(w, r, http.StatusBadRequest, "Version du protocole MCP non prise en charge.")
		return
	}
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
		erreurJSON(w, r, http.StatusUnsupportedMediaType, "Format de requête attendu : JSON.")
		return
	}

	minuteur := time.NewTimer(attenteConnecteur)
	select {
	case s.placesConnecteur <- struct{}{}:
		minuteur.Stop()
		defer func() { <-s.placesConnecteur }()
	case <-minuteur.C:
		h.Set("Retry-After", "2")
		erreurJSON(w, r, http.StatusServiceUnavailable, "Serveur occupé, réessayez dans un instant.")
		return
	case <-r.Context().Done():
		minuteur.Stop()
		return
	}

	corps, err := io.ReadAll(r.Body)
	if err != nil {
		var trop *http.MaxBytesError
		if errors.As(err, &trop) {
			erreurJSON(w, r, http.StatusRequestEntityTooLarge, "Requête trop volumineuse (1 Mio au plus).")
			return
		}
		erreurJSON(w, r, http.StatusBadRequest, "Requête illisible.")
		return
	}
	sortie, analyse := s.connecteur.Traiter(r.Context(), corps, connecteur.Acces{ID: c.ID, Ecriture: c.Ecriture(), Dossier: c.Dossier})
	if sortie == nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	h.Set("Content-Type", "application/json; charset=utf-8")
	if analyse {
		w.WriteHeader(http.StatusBadRequest)
	} else {
		w.WriteHeader(http.StatusOK)
	}
	_, _ = w.Write(sortie)
}
