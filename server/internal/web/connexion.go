package web

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"math"
	"mime"
	"net/http"
	"runtime/debug"
	"strconv"
	"time"

	"notes-app/server/internal/auth"
)

// NomCookie est le nom du cookie de session.
// Le préfixe __Host- impose Secure, Path=/ et l'absence de Domain : un autre
// site du même domaine ne peut ni le poser ni l'écraser.
const NomCookie = "__Host-notes_session"

// attenteMax est le nombre maximal de vérifications de mot de passe en attente
// derrière celle en cours ; au-delà, refus immédiat plutôt qu'une longue file.
const attenteMax = 3

const tailleMaxConnexion = 4 << 10 // 4 Kio : largement assez pour identifiant + mot de passe + code

type demandeConnexion struct {
	Identifiant string `json:"identifiant"`
	MotDePasse  string `json:"motDePasse"`
	Code        string `json:"code"`
}

// utilisateurConnecte renvoie l'utilisateur de la session portée par la requête.
func (s *Serveur) utilisateurConnecte(r *http.Request) (string, bool) {
	c, err := r.Cookie(NomCookie)
	if err != nil {
		return "", false
	}
	return s.sessions.Valider(c.Value)
}

// etatSession indique à l'interface si l'utilisateur est connecté et si un code
// TOTP sera demandé.
func (s *Serveur) etatSession(w http.ResponseWriter, r *http.Request) {
	rep := map[string]any{"connecte": false, "totp": s.totp != nil,
		// Clés d'accès utilisables avec cette adresse (origine publique) :
		// l'écran de connexion propose le bouton si le navigateur les prend en
		// charge. Ne dit pas s'il existe des clés enregistrées (information
		// réservée à l'utilisateur connecté).
		"clesAcces": s.clesAcces != nil && !s.enInstallation()}
	if s.enInstallation() {
		// Première installation : l'interface affiche « Créer votre compte ».
		rep["installation"] = true
	}
	// Compte créé depuis l'interface : mot de passe modifiable (Réglages →
	// Sécurité) ; sinon il se change dans la configuration du serveur.
	rep["compteModifiable"] = !s.cfg.CompteParEnvironnement()
	if u, ok := s.utilisateurConnecte(r); ok {
		rep["connecte"] = true
		rep["utilisateur"] = u
	}
	ecrireJSON(w, http.StatusOK, rep)
}

func (s *Serveur) connexion(w http.ResponseWriter, r *http.Request) {
	ip, proxySansXFF := auth.IPReelleDetail(r, s.cfg.ProxysConfiance)
	if proxySansXFF {
		s.avertirProxy.Do(func() {
			s.journal.Warn("le reverse proxy n'envoie pas X-Forwarded-For : tous les visiteurs " +
				"partagent son adresse pour la limitation des tentatives ; vérifiez sa configuration")
		})
	}
	cle := auth.CleLimitation(ip)

	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
		erreurJSON(w, r, http.StatusUnsupportedMediaType, "Format de requête attendu : JSON.")
		return
	}
	var d demandeConnexion
	if !decoderCorps(w, r, http.MaxBytesReader(w, r.Body, tailleMaxConnexion), &d) {
		return
	}

	// La tentative est réservée AVANT la vérification : des requêtes envoyées
	// en parallèle ne peuvent pas dépasser le seuil de blocage.
	if ok, reste := s.limiteur.Reserver(cle); !ok {
		secondes := int(math.Ceil(reste.Seconds()))
		w.Header().Set("Retry-After", strconv.Itoa(secondes))
		erreurJSON(w, r, http.StatusTooManyRequests, fmt.Sprintf(
			"Trop de tentatives. Réessayez dans %s.", formaterDuree(reste)))
		return
	}

	ok, err := s.verifierIdentifiants(r.Context(), d)
	if err != nil {
		s.limiteur.Annuler(cle)
		erreurJSON(w, r, http.StatusServiceUnavailable, "Serveur occupé, réessayez dans un instant.")
		return
	}
	if !ok {
		s.limiteur.Echec(cle)
		s.connexions.Echec(auth.MasquerIP(ip))
		s.journal.Warn("échec de connexion", "ip", ip)
		erreurJSON(w, r, http.StatusUnauthorized, "Identifiant, mot de passe ou code incorrect.")
		return
	}

	s.limiteur.Succes(cle)
	methode := auth.MethodeMotDePasse
	if s.totp != nil {
		methode = auth.MethodeMotDePasseCode
	}
	s.ouvrirSession(w, r, ip, methode, nil)
}

// ouvrirSession termine une connexion réussie : nouvelle session (l'éventuelle
// ancienne session du navigateur est fermée), cookie, historique des
// connexions. La réponse indique la connexion précédente et les tentatives
// échouées depuis (bandeau affiché par l'interface).
// extra : champs ajoutés à la réponse (ex. nouvelle clé de récupération).
func (s *Serveur) ouvrirSession(w http.ResponseWriter, r *http.Request, ip, methode string, extra map[string]any) {
	if ancien, err := r.Cookie(NomCookie); err == nil {
		s.sessions.Supprimer(ancien.Value)
	}
	systeme, navigateur := auth.DecrireAppareil(r.UserAgent())
	ipMasquee := auth.MasquerIP(ip)
	id, err := s.sessions.CreerAvec(s.utilisateur(), auth.Client{Systeme: systeme, Navigateur: navigateur, IP: ipMasquee})
	if err != nil {
		s.journal.Error("création de session impossible", "erreur", err)
		erreurJSON(w, r, http.StatusInternalServerError, "Erreur interne.")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     NomCookie,
		Value:    id,
		Path:     "/",
		MaxAge:   int(s.sessions.DureeMax().Seconds()),
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteStrictMode,
	})
	prec := s.connexions.Succes(auth.Connexion{
		Date: s.maintenant().UTC(), Systeme: systeme, Navigateur: navigateur, IP: ipMasquee, Methode: methode,
	})
	s.journal.Info("connexion réussie", "ip", ip, "methode", methode)
	rep := map[string]any{
		"connecte": true, "utilisateur": s.utilisateur(),
		"precedente": prec.Connexion, "echecs": prec.Echecs,
	}
	for k, v := range extra {
		rep[k] = v
	}
	ecrireJSON(w, http.StatusOK, rep)
}

// verifierIdentifiants vérifie identifiant, mot de passe et code TOTP.
// Le calcul argon2id est toujours effectué (même si l'identifiant est faux),
// pour ne pas révéler par le temps de réponse lequel des deux est erroné.
func (s *Serveur) verifierIdentifiants(ctx context.Context, d demandeConnexion) (bool, error) {
	ok, _, err := s.verifierIdentifiantsDetail(ctx, d)
	return ok, err
}

// verifierIdentifiantsDetail est verifierIdentifiants ; codeDejaUtilise
// indique en plus que l'identifiant et le mot de passe sont exacts mais que
// le code TOTP, exact, a déjà servi (il faut attendre le suivant). Réservé
// aux vérifications faites avec une session (mot de passe redemandé) : la
// connexion elle-même garde un message unique.
func (s *Serveur) verifierIdentifiantsDetail(ctx context.Context, d demandeConnexion) (ok, codeDejaUtilise bool, err error) {
	if s.enAttente.Add(1) > attenteMax+1 {
		s.enAttente.Add(-1)
		return false, false, errors.New("trop de vérifications en attente")
	}
	defer s.enAttente.Add(-1)
	ctx, annuler := context.WithTimeout(ctx, 15*time.Second)
	defer annuler()
	select {
	case s.verification <- struct{}{}:
	case <-ctx.Done():
		return false, false, ctx.Err()
	}
	c := s.compteCourant()
	if c == nil {
		<-s.verification
		return false, false, nil
	}
	mdpOK := c.empreinte.Verifier(d.MotDePasse)
	// Rend immédiatement au système les 64 Mo utilisés par argon2id :
	// la connexion est rare et la mémoire du NAS est partagée.
	debug.FreeOSMemory()
	<-s.verification

	// Comparaison des empreintes : même longueur, donc temps constant.
	a, b := sha256.Sum256([]byte(d.Identifiant)), sha256.Sum256([]byte(c.utilisateur))
	idOK := subtle.ConstantTimeCompare(a[:], b[:]) == 1
	if !idOK || !mdpOK {
		return false, false, nil
	}
	if s.totp != nil {
		if ok, deja := s.totp.VerifierDetail(d.Code, s.maintenant()); !ok {
			return false, deja, nil
		}
	}
	return true, false, nil
}

func (s *Serveur) deconnexion(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(NomCookie); err == nil {
		s.sessions.Supprimer(c.Value)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     NomCookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteStrictMode,
	})
	ecrireJSON(w, http.StatusOK, map[string]any{"connecte": false})
}

func formaterDuree(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%d s", int(math.Ceil(d.Seconds())))
	}
	return fmt.Sprintf("%d min", int(math.Ceil(d.Minutes())))
}
