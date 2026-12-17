package web

import (
	"math"
	"net/http"
	"strconv"

	"notes-app/server/internal/auth"
)

// Sécurité du compte : appareils connectés (sessions actives), historique
// des connexions, politique de durée des sessions. Toutes ces routes exigent
// une session ; les requêtes modifiantes passent par la vérification de
// l'origine commune (protection CSRF).

func (s *Serveur) routesSecurite(mux *http.ServeMux) {
	route := func(motif string, h http.HandlerFunc) {
		mux.Handle(motif, s.exigerSession(h))
	}
	route("GET /api/sessions", s.listerSessions)
	route("POST /api/sessions/supprimer", s.supprimerSession)
	route("POST /api/sessions/supprimer-autres", s.supprimerAutresSessions)
	route("GET /api/connexions", s.listerConnexions)
}

// jetonCourant : identifiant secret de la session portée par la requête.
func jetonCourant(r *http.Request) string {
	if c, err := r.Cookie(NomCookie); err == nil {
		return c.Value
	}
	return ""
}

// listerSessions : GET /api/sessions → {"sessions": [{"id", "systeme",
// "navigateur", "ip", "creee", "derniereActivite", "courante"}],
// "politique": {"dureeMaxSecondes", "inactiviteSecondes"}}. Jamais
// l'identifiant secret d'une session ni son empreinte.
func (s *Serveur) listerSessions(w http.ResponseWriter, r *http.Request) {
	ecrireJSON(w, http.StatusOK, map[string]any{
		"sessions": s.sessions.Lister(jetonCourant(r)),
		"politique": map[string]int64{
			"dureeMaxSecondes":   int64(s.sessions.DureeMax().Seconds()),
			"inactiviteSecondes": int64(s.sessions.Inactivite().Seconds()),
		},
	})
}

// supprimerSession : POST /api/sessions/supprimer {"id"} → {"ok": true,
// "courante": bool} ; 404 si la session n'existe pas (ou plus). Fermer la
// session courante efface aussi le cookie.
func (s *Serveur) supprimerSession(w http.ResponseWriter, r *http.Request) {
	var d demandeID
	if !lireJSON(w, r, &d) {
		return
	}
	trouvee, courante := s.sessions.SupprimerParID(d.ID, jetonCourant(r))
	if !trouvee {
		erreurJSON(w, r, http.StatusNotFound, "Session introuvable (déjà fermée ?).")
		return
	}
	if courante {
		effacerCookie(w)
	}
	s.journal.Info("session fermée depuis la liste des appareils", "courante", courante,
		"ip", auth.IPReelle(r, s.cfg.ProxysConfiance))
	ecrireJSON(w, http.StatusOK, map[string]bool{"ok": true, "courante": courante})
}

// supprimerAutresSessions : POST /api/sessions/supprimer-autres →
// {"supprimees": n}. La session courante reste ouverte.
func (s *Serveur) supprimerAutresSessions(w http.ResponseWriter, r *http.Request) {
	n := s.sessions.SupprimerAutres(jetonCourant(r))
	s.journal.Info("autres sessions fermées", "nombre", n, "ip", auth.IPReelle(r, s.cfg.ProxysConfiance))
	ecrireJSON(w, http.StatusOK, map[string]int{"supprimees": n})
}

// listerConnexions : GET /api/connexions → {"connexions": [{"date",
// "systeme", "navigateur", "ip", "methode"}] (la plus récente d'abord),
// "echecs": {"nombre", "dernier", "ip"}}.
func (s *Serveur) listerConnexions(w http.ResponseWriter, r *http.Request) {
	liste, echecs := s.connexions.Lister()
	ecrireJSON(w, http.StatusOK, map[string]any{"connexions": liste, "echecs": echecs})
}

// effacerCookie demande au navigateur d'oublier le cookie de session.
func effacerCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     NomCookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteStrictMode,
	})
}

// Code TOTP exact mais déjà utilisé, lors d'un mot de passe redemandé.
const (
	messageCodeDejaUtilise    = "Ce code vient déjà d'être utilisé : attendez le code suivant (30 s au plus)."
	codeErreurCodeDejaUtilise = "code-deja-utilise"
)

// verifierMotDePasseRedemande vérifie le mot de passe (et le code TOTP s'il
// est actif) redemandé avant une action sensible faite avec une session
// (création d'une clé de connecteur, enregistrement d'une clé d'accès) :
// une session volée ou un poste resté ouvert ne suffit pas. Les échecs sont
// comptés par le limiteur de la connexion ; mot de passe ou code faux : 403
// (pas 401, qui signifierait « session expirée » pour l'interface). Renvoie
// false si la réponse d'erreur a déjà été envoyée.
func (s *Serveur) verifierMotDePasseRedemande(w http.ResponseWriter, r *http.Request, motDePasse, code, action string) bool {
	ip := auth.IPReelle(r, s.cfg.ProxysConfiance)
	cleIP := auth.CleLimitation(ip)
	if ok, reste := s.limiteur.Reserver(cleIP); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(max(1, int(math.Ceil(reste.Seconds())))))
		erreurJSON(w, r, http.StatusTooManyRequests, "Trop de tentatives. Réessayez dans "+formaterDuree(reste)+".")
		return false
	}
	ok, codeDejaUtilise, err := s.verifierIdentifiantsDetail(r.Context(), demandeConnexion{Identifiant: s.cfg.Utilisateur, MotDePasse: motDePasse, Code: code})
	if err != nil {
		s.limiteur.Annuler(cleIP)
		erreurJSON(w, r, http.StatusServiceUnavailable, "Serveur occupé, réessayez dans un instant.")
		return false
	}
	if !ok && codeDejaUtilise {
		// Mot de passe exact, code exact mais déjà utilisé (par exemple pour
		// la connexion qui vient d'avoir lieu) : message distinct, avec un
		// code d'erreur que l'interface reconnaît. Compté comme un échec.
		s.limiteur.Echec(cleIP)
		s.journal.Warn("code TOTP redemandé déjà utilisé : action refusée", "action", action, "ip", ip)
		ecrireJSON(w, http.StatusForbidden, map[string]string{
			"erreur": messagePour(r, messageCodeDejaUtilise), "code": codeErreurCodeDejaUtilise,
		})
		return false
	}
	if !ok {
		s.limiteur.Echec(cleIP)
		s.journal.Warn("mot de passe ou code redemandé incorrect : action refusée", "action", action, "ip", ip)
		erreurJSON(w, r, http.StatusForbidden, "Mot de passe ou code incorrect.")
		return false
	}
	s.limiteur.Succes(cleIP)
	return true
}
