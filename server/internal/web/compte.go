package web

import (
	"context"
	"errors"
	"fmt"
	"math"
	"mime"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"notes-app/server/internal/auth"
	"notes-app/server/internal/fichiers"
)

// Compte de l'application : défini par les variables d'environnement
// (NOTES_UTILISATEUR + NOTES_MOT_DE_PASSE_EMPREINTE) ou, sinon, enregistré
// dans .notes-app/compte.json, créé depuis l'interface à la première
// installation avec un code affiché dans le journal.
//
//	POST /api/installation           {"code", "identifiant", "motDePasse"} → comme /api/connexion
//	POST /api/compte/mot-de-passe    {"ancien", "code"?, "nouveau"} → {"ok", "autresDeconnectes"} (session requise)
//
// Clés dérivées (sessions, partages, connecteurs, clés d'accès) :
//   - compte par variables : calcul inchangé (identifiant, empreinte, TOTP,
//     NOTES_CLE_SECRETE) ;
//   - compte.json : graine aléatoire du compte (+ TOTP, NOTES_CLE_SECRETE),
//     indépendante de l'identifiant et du mot de passe. Les clés sont
//     calculées dès que le compte existe (au démarrage, ou à sa création sans
//     redémarrage) ; changer le mot de passe ne casse ni partages ni clés de
//     connecteur ni clés d'accès, et ferme explicitement les autres sessions.
//     L'empreinte étant de toute façon dans le volume, la faire entrer dans
//     la dérivation n'apporterait aucune protection.

// compteActif : compte utilisable pour la connexion.
type compteActif struct {
	utilisateur string
	empreinte   *auth.Empreinte
	fichier     *auth.Compte // nil : compte par variables d'environnement
}

// compteCourant renvoie le compte (nil pendant l'installation).
func (s *Serveur) compteCourant() *compteActif {
	s.compteMu.RLock()
	defer s.compteMu.RUnlock()
	return s.compte
}

// EnInstallation : aucun compte n'existe encore (première installation).
func (s *Serveur) EnInstallation() bool { return s.enInstallation() }

// enInstallation : aucun compte n'existe encore.
func (s *Serveur) enInstallation() bool { return s.compteCourant() == nil }

// utilisateur : identifiant du compte ("" pendant l'installation).
func (s *Serveur) utilisateur() string {
	if c := s.compteCourant(); c != nil {
		return c.utilisateur
	}
	return ""
}

// cleDerivee : clé HMAC de libellé libelle pour le compte c. secrets : y
// faire entrer mot de passe et TOTP (sessions, partages, connecteurs), ou
// non (clés d'accès).
func (s *Serveur) cleDerivee(c *compteActif, libelle string, secrets bool) []byte {
	if c.fichier != nil {
		return auth.CleDeriveeCompte(libelle, c.fichier.Graine, s.cfg.SecretTOTP, s.cfg.CleSecrete, secrets)
	}
	if !secrets {
		return auth.DeriverCle(libelle, s.cfg.Utilisateur, "", "", s.cfg.CleSecrete)
	}
	return auth.DeriverCle(libelle, s.cfg.Utilisateur, s.cfg.EmpreinteMotDePasse, s.cfg.SecretTOTP, s.cfg.CleSecrete)
}

// chargerCompte détermine le compte au démarrage. Compte par variables :
// celui-ci. Sinon compte.json ; absent : mode installation (code généré et
// écrit dans le journal) ; illisible ou altéré : erreur (démarrage refusé).
func (s *Serveur) chargerCompte() error {
	if s.cfg.CompteParEnvironnement() {
		emp, err := auth.LireEmpreinte(s.cfg.EmpreinteMotDePasse)
		if err != nil {
			return err
		}
		s.activerCompte(&compteActif{utilisateur: s.cfg.Utilisateur, empreinte: emp})
		return nil
	}
	c, err := auth.LireCompte(s.notes.FichierPrive(fichiers.FichierCompte), auth.CleSceauCompte(s.cfg.CleSecrete))
	if err != nil {
		if errors.Is(err, auth.ErrCompteAltere) {
			return err
		}
		return fmt.Errorf("lecture du compte (.notes-app/compte.json) impossible : %w", err)
	}
	if c == nil {
		code, err := auth.GenererCodeInstallation()
		if err != nil {
			return err
		}
		s.compteMu.Lock()
		s.codeInstallation = code
		s.compteMu.Unlock()
		// Seul secret volontairement écrit dans le journal : il ne sert
		// qu'une fois, jusqu'à la création du compte, et change à chaque
		// démarrage.
		s.journal.Warn("Première installation : ouvrez l'application et saisissez le code " + code +
			" pour créer votre compte (nouveau code à chaque démarrage tant que le compte n'est pas créé)")
		return nil
	}
	emp, err := auth.LireEmpreinte(c.Empreinte)
	if err != nil {
		return auth.ErrCompteAltere
	}
	s.activerCompte(&compteActif{utilisateur: c.Utilisateur, empreinte: emp, fichier: c})
	return nil
}

// activerCompte rend le compte utilisable et (re)calcule tout ce qui en
// dérive : clés des partages et des connecteurs, clés d'accès, sessions
// enregistrées. Appelée au démarrage ou à la création du compte.
func (s *Serveur) activerCompte(c *compteActif) {
	s.notes.DefinirClePartages(s.cleDerivee(c, "partages", true))
	s.notes.DefinirCleConnecteurs(s.cleDerivee(c, "connecteurs", true))
	if s.clesAcces != nil {
		// Clé du fichier des clés d'accès : sans mot de passe ni TOTP (les
		// changer ne retire pas les clés d'accès).
		if err := s.clesAcces.Reinitialiser(c.utilisateur, s.cleDerivee(c, "cles-acces", false)); err != nil {
			s.journal.Warn("clés d'accès non chargées", "erreur", err)
		} else if n := s.clesAcces.Nombre(); n > 0 {
			s.journal.Info("clés d'accès chargées", "nombre", n)
		}
	}
	if s.cfg.SessionsPersistantes {
		n, err := s.sessions.Persister(s.notes, c.utilisateur, s.cleDerivee(c, "sessions", true), func(err error) {
			s.journal.Warn("sessions non enregistrées sur disque", "erreur", err)
		})
		if err != nil {
			s.journal.Warn("sessions enregistrées illisibles : ignorées", "erreur", err)
		} else if n > 0 {
			s.journal.Info("sessions rechargées", "nombre", n)
		}
	}
	s.compteMu.Lock()
	s.compte = c
	s.codeInstallation = ""
	s.compteMu.Unlock()
}

// bloquerPendantInstallation : tant que le compte n'existe pas, la connexion
// (mot de passe ou clé d'accès), le connecteur IA et les partages sont
// inactifs. Les autres routes d'API exigent déjà une session (401).
func (s *Serveur) bloquerPendantInstallation(suivant http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.enInstallation() {
			p := r.URL.Path
			switch {
			case p == "/api/connexion" || strings.HasPrefix(p, "/api/connexion/"):
				erreurJSON(w, r, http.StatusUnauthorized, "Connexion requise.")
				return
			case p == "/mcp" || strings.HasPrefix(p, "/mcp/"):
				erreurJSON(w, r, http.StatusUnauthorized, "Clé de connecteur inconnue ou révoquée.")
				return
			case strings.HasPrefix(p, "/partage/") || strings.HasPrefix(p, "/api/public/"):
				http.NotFound(w, r)
				return
			}
		}
		suivant.ServeHTTP(w, r)
	})
}

// calculerEmpreinte calcule l'empreinte argon2id d'un nouveau mot de passe,
// en partageant la file des vérifications (64 Mo par calcul).
func (s *Serveur) calculerEmpreinte(ctx context.Context, motDePasse string) (string, error) {
	ctx, annuler := context.WithTimeout(ctx, 15*time.Second)
	defer annuler()
	select {
	case s.verification <- struct{}{}:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	defer func() {
		debug.FreeOSMemory()
		<-s.verification
	}()
	return s.hacher(motDePasse)
}

type demandeInstallation struct {
	Code        string `json:"code"`
	Identifiant string `json:"identifiant"`
	MotDePasse  string `json:"motDePasse"`
}

// installer : POST /api/installation. Crée le compte avec le code
// d'installation, puis ouvre une session (comme une connexion).
func (s *Serveur) installer(w http.ResponseWriter, r *http.Request) {
	if s.cfg.CompteParEnvironnement() {
		erreurJSON(w, r, http.StatusConflict, "Le compte est défini par la configuration du serveur.")
		return
	}
	if !s.enInstallation() {
		erreurJSON(w, r, http.StatusConflict, "Le compte existe déjà.")
		return
	}
	ip := auth.IPReelle(r, s.cfg.ProxysConfiance)
	cle := auth.CleLimitation(ip)
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
		erreurJSON(w, r, http.StatusUnsupportedMediaType, "Format de requête attendu : JSON.")
		return
	}
	var d demandeInstallation
	if !decoderCorps(w, r, http.MaxBytesReader(w, r.Body, tailleMaxConnexion), &d) {
		return
	}
	identifiant, err := auth.ValiderIdentifiant(d.Identifiant)
	if err != nil {
		erreurJSON(w, r, http.StatusBadRequest, err.Error())
		return
	}
	if err := auth.ValiderNouveauMotDePasse(d.MotDePasse); err != nil {
		erreurJSON(w, r, http.StatusBadRequest, err.Error())
		return
	}
	if ok, reste := s.limiteur.Reserver(cle); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(max(1, int(math.Ceil(reste.Seconds())))))
		erreurJSON(w, r, http.StatusTooManyRequests, fmt.Sprintf("Trop de tentatives. Réessayez dans %s.", formaterDuree(reste)))
		return
	}

	// Une seule installation à la fois : la seconde trouve le compte créé.
	s.installation.Lock()
	defer s.installation.Unlock()
	s.compteMu.RLock()
	existe, attendu := s.compte != nil, s.codeInstallation
	s.compteMu.RUnlock()
	if existe {
		s.limiteur.Annuler(cle)
		erreurJSON(w, r, http.StatusConflict, "Le compte existe déjà.")
		return
	}
	if !auth.CodeInstallationCorrect(d.Code, attendu) {
		s.limiteur.Echec(cle)
		s.connexions.Echec(auth.MasquerIP(ip))
		s.journal.Warn("code d'installation incorrect", "ip", ip)
		erreurJSON(w, r, http.StatusForbidden, "Code d'installation incorrect.")
		return
	}
	empreinte, err := s.calculerEmpreinte(r.Context(), d.MotDePasse)
	if err != nil {
		s.limiteur.Annuler(cle)
		erreurJSON(w, r, http.StatusServiceUnavailable, "Serveur occupé, réessayez dans un instant.")
		return
	}
	emp, err := auth.LireEmpreinte(empreinte)
	if err != nil {
		s.limiteur.Annuler(cle)
		s.journal.Error("empreinte du nouveau compte invalide", "erreur", err)
		erreurJSON(w, r, http.StatusInternalServerError, "Erreur interne.")
		return
	}
	graine, err := auth.NouvelleGraine()
	if err != nil {
		s.limiteur.Annuler(cle)
		erreurJSON(w, r, http.StatusInternalServerError, "Erreur interne.")
		return
	}
	st := s.notes.FichierPrive(fichiers.FichierCompte)
	// Ne jamais écraser un compte.json apparu entre-temps (copié à la main).
	if brut, err := st.Lire(); err != nil || brut != nil {
		s.limiteur.Annuler(cle)
		if err == nil {
			s.journal.Error("compte.json apparu pendant l'installation : non écrasé ; redémarrez le serveur")
			erreurJSON(w, r, http.StatusConflict, "Le compte existe déjà.")
		} else {
			s.journal.Error("lecture du compte impossible", "erreur", err)
			erreurJSON(w, r, http.StatusInternalServerError, "Erreur lors de l'accès aux fichiers.")
		}
		return
	}
	cleRecup, empreinteRecup, err := auth.GenererCleRecuperation()
	if err != nil {
		s.limiteur.Annuler(cle)
		erreurJSON(w, r, http.StatusInternalServerError, "Erreur interne.")
		return
	}
	now := s.maintenant().UTC()
	c := auth.Compte{Utilisateur: identifiant, Empreinte: empreinte, Graine: graine, Cree: now, Modifie: now,
		Recuperation: &auth.Recuperation{Empreinte: empreinteRecup, Creee: now}}
	if err := auth.EcrireCompte(st, auth.CleSceauCompte(s.cfg.CleSecrete), c); err != nil {
		s.limiteur.Annuler(cle)
		s.journal.Error("enregistrement du compte impossible", "erreur", err)
		erreurJSON(w, r, http.StatusInternalServerError, "Erreur lors de l'accès aux fichiers.")
		return
	}
	s.activerCompte(&compteActif{utilisateur: identifiant, empreinte: emp, fichier: &c})
	s.limiteur.Succes(cle)
	s.journal.Info("compte créé depuis l'interface (.notes-app/compte.json) : installation terminée", "ip", ip)
	// La clé de récupération n'est montrée qu'ici, une seule fois.
	s.ouvrirSession(w, r, ip, auth.MethodeMotDePasse, map[string]any{"cleRecuperation": cleRecup})
}

type demandeChangementMotDePasse struct {
	Ancien  string `json:"ancien"`
	Code    string `json:"code"`
	Nouveau string `json:"nouveau"`
}

// changerMotDePasse : POST /api/compte/mot-de-passe (session requise).
// Compte.json seulement : ancien mot de passe (et code TOTP s'il est actif)
// redemandé, nouveau mot de passe enregistré, autres sessions fermées.
func (s *Serveur) changerMotDePasse(w http.ResponseWriter, r *http.Request) {
	c := s.compteCourant()
	if c == nil || c.fichier == nil {
		erreurJSON(w, r, http.StatusConflict, "Le mot de passe se change dans la configuration du serveur (NOTES_MOT_DE_PASSE_EMPREINTE).")
		return
	}
	var d demandeChangementMotDePasse
	if !lireJSON(w, r, &d) {
		return
	}
	if err := auth.ValiderNouveauMotDePasse(d.Nouveau); err != nil {
		erreurJSON(w, r, http.StatusBadRequest, err.Error())
		return
	}
	if !s.verifierMotDePasseRedemande(w, r, d.Ancien, d.Code, "changement de mot de passe") {
		return
	}
	s.installation.Lock()
	defer s.installation.Unlock()
	if !s.remplacerMotDePasse(w, r, d.Nouveau, nil) {
		return
	}
	n := s.sessions.SupprimerAutres(jetonCourant(r))
	s.journal.Info("mot de passe changé ; autres sessions fermées", "nombre", n,
		"ip", auth.IPReelle(r, s.cfg.ProxysConfiance))
	s.alerter(r, alerteMotDePasse)
	ecrireJSON(w, http.StatusOK, map[string]any{"ok": true, "autresDeconnectes": n})
}

// modifierCompte applique f à une copie du compte.json actuel, l'enregistre
// puis le rend actif (empreinte relue). À appeler sous s.installation.
func (s *Serveur) modifierCompte(f func(c *auth.Compte) error) (*auth.Compte, error) {
	actuel := s.compteCourant()
	if actuel == nil || actuel.fichier == nil {
		return nil, errors.New("aucun compte enregistré")
	}
	nouveau := *actuel.fichier
	if err := f(&nouveau); err != nil {
		return nil, err
	}
	emp, err := auth.LireEmpreinte(nouveau.Empreinte)
	if err != nil {
		return nil, err
	}
	nouveau.Modifie = s.maintenant().UTC()
	if err := auth.EcrireCompte(s.notes.FichierPrive(fichiers.FichierCompte), auth.CleSceauCompte(s.cfg.CleSecrete), nouveau); err != nil {
		return nil, err
	}
	s.compteMu.Lock()
	s.compte = &compteActif{utilisateur: actuel.utilisateur, empreinte: emp, fichier: &nouveau}
	s.compteMu.Unlock()
	return &nouveau, nil
}

// remplacerMotDePasse calcule l'empreinte du nouveau mot de passe et
// l'enregistre (avec, si autre n'est pas nil, d'autres changements du
// compte) ; les liens de récupération en cours sont annulés. Sous
// s.installation. Renvoie false si la réponse d'erreur est envoyée.
func (s *Serveur) remplacerMotDePasse(w http.ResponseWriter, r *http.Request, motDePasse string, autre func(c *auth.Compte)) bool {
	empreinte, err := s.calculerEmpreinte(r.Context(), motDePasse)
	if err != nil {
		erreurJSON(w, r, http.StatusServiceUnavailable, "Serveur occupé, réessayez dans un instant.")
		return false
	}
	if _, err := s.modifierCompte(func(c *auth.Compte) error {
		c.Empreinte = empreinte
		if autre != nil {
			autre(c)
		}
		return nil
	}); err != nil {
		s.journal.Error("enregistrement du nouveau mot de passe impossible", "erreur", err)
		erreurJSON(w, r, http.StatusInternalServerError, "Erreur lors de l'accès aux fichiers.")
		return false
	}
	s.oublierJetonsRecuperation()
	return true
}
