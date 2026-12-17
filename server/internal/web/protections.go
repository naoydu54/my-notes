package web

import (
	"log/slog"
	"net/http"
	"strings"
	"time"

	"notes-app/server/internal/auth"
)

// PolitiqueContenu est la Content-Security-Policy de l'application.
// Stricte : aucun script ni style en ligne, aucune ressource externe.
// (Elle sera ajustée, avec accord, aux étapes Excalidraw et draw.io.)
const PolitiqueContenu = "default-src 'self'; script-src 'self'; style-src 'self'; " +
	"img-src 'self' data: blob:; font-src 'self'; connect-src 'self'; manifest-src 'self'; " +
	"worker-src 'self'; frame-src 'self'; frame-ancestors 'self'; object-src 'none'; " +
	"base-uri 'none'; form-action 'self'"

// enTetesSecurite ajoute les en-têtes de sécurité à toutes les réponses.
func (s *Serveur) enTetesSecurite(suivant http.Handler) http.Handler {
	hsts := strings.HasPrefix(s.cfg.OriginePublique, "https://")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		if hsts {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		h.Set("Content-Security-Policy", PolitiqueContenu)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=(), "+
			// Clés d'accès (WebAuthn) : permises pour l'application elle-même seulement.
			"publickey-credentials-get=(self), publickey-credentials-create=(self)")
		suivant.ServeHTTP(w, r)
	})
}

// methodeSure indique si la méthode ne modifie rien.
func methodeSure(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}

// verifierOrigine refuse toute requête modifiante dont l'en-tête Origin n'est
// pas exactement l'origine publique configurée (protection CSRF, en plus du
// cookie SameSite=Strict). Une requête modifiante sans Origin est refusée.
func (s *Serveur) verifierOrigine(suivant http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Le connecteur IA (/mcp) n'a ni cookie ni session : ses clients
		// n'envoient souvent pas Origin. Il vérifie lui-même qu'un Origin
		// présent est le bon (voir mcp).
		if !methodeSure(r.Method) && r.Header.Get("Origin") != s.cfg.OriginePublique && !estCheminMCP(r.URL.Path) {
			// Au plus un avertissement par minute, pour ne pas laisser gonfler le journal.
			now := time.Now().Unix()
			if prec := s.dernierAvertOri.Load(); now-prec >= 60 && s.dernierAvertOri.CompareAndSwap(prec, now) {
				s.journal.Warn("requête refusée : origine non autorisée (avertissement limité à 1/min)",
					"methode", r.Method, "chemin", cheminJournal(r.URL.Path), "origine", r.Header.Get("Origin"),
					"ip", auth.IPReelle(r, s.cfg.ProxysConfiance))
			}
			erreurJSON(w, r, http.StatusForbidden, "Origine de la requête non autorisée.")
			return
		}
		suivant.ServeHTTP(w, r)
	})
}

// exigerSession n'autorise que les requêtes portant une session valide.
func (s *Serveur) exigerSession(suivant http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.utilisateurConnecte(r); !ok {
			erreurJSON(w, r, http.StatusUnauthorized, "Connexion requise.")
			return
		}
		suivant.ServeHTTP(w, r)
	})
}

// enregistreur capture le code de statut pour le journal.
type enregistreur struct {
	http.ResponseWriter
	statut int
}

func (e *enregistreur) WriteHeader(c int) {
	e.statut = c
	e.ResponseWriter.WriteHeader(c)
}

// Unwrap donne accès à l'écrivain d'origine pour http.ResponseController
// (délais propres au téléversement, Flush…).
func (e *enregistreur) Unwrap() http.ResponseWriter { return e.ResponseWriter }

// journaliser trace chaque requête au niveau debug (jamais les en-têtes ni le corps,
// qui peuvent contenir cookie ou mot de passe).
func (s *Serveur) journaliser(suivant http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		debut := time.Now()
		e := &enregistreur{ResponseWriter: w, statut: http.StatusOK}
		suivant.ServeHTTP(e, r)
		if s.journal.Enabled(r.Context(), slog.LevelDebug) {
			s.journal.Debug("requête", "methode", r.Method, "chemin", cheminJournal(r.URL.Path), "statut", e.statut,
				"duree", time.Since(debut).Round(time.Millisecond),
				"ip", auth.IPReelle(r, s.cfg.ProxysConfiance), "source", r.RemoteAddr)
		}
	})
}

// segmentsSecrets : un segment de chemin qui suit l'un de ceux-ci (sans
// tenir compte de la casse, où qu'il soit) peut être un secret : jeton de
// partage (/partage/…, /api/public/…) ou clé de connecteur (/mcp/…).
var segmentsSecrets = map[string]bool{"mcp": true, "partage": true, "public": true}

// longueurMinSecret : un segment base64url au moins aussi long est masqué
// quel que soit l'endroit où il apparaît (jetons et clés : 43 caractères).
const longueurMinSecret = 20

// cheminJournal masque les jetons de partage et les clés de connecteur
// (secrets) d'un chemin avant de l'écrire dans le journal, y compris dans
// les variantes non canoniques (« //mcp/… », « /x/../MCP/… »).
func cheminJournal(p string) string {
	segs := strings.Split(p, "/")
	apresSecret := false
	for i, seg := range segs {
		if seg == "" {
			continue
		}
		switch {
		case apresSecret, len(seg) >= longueurMinSecret && strings.Trim(seg, base64url) == "":
			segs[i] = "…"
			apresSecret = false
		default:
			apresSecret = segmentsSecrets[strings.ToLower(seg)]
		}
	}
	return strings.Join(segs, "/")
}
