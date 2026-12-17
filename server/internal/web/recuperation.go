package web

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"notes-app/server/internal/auth"
	"notes-app/server/internal/courriel"
)

// Récupération du mot de passe (compte créé depuis l'interface seulement) :
//
//   - clé de récupération : donnée à la création du compte (et régénérable
//     dans Réglages → Sécurité) ; seule son empreinte est enregistrée. Elle
//     sert une fois : une nouvelle est donnée aussitôt.
//   - lien par e-mail (si l'envoi est configuré) : jeton aléatoire à usage
//     unique, valable DureeLienRecuperation, gardé en mémoire (empreinte
//     seulement). Le lien est construit avec NOTES_ORIGINE_PUBLIQUE, jamais
//     avec l'en-tête Host, et porte le jeton dans le fragment (#), qui n'est
//     envoyé à aucun serveur ni journal de proxy.
//
// Sans session :
//
//	POST /api/recuperation/cle    {"cle", "nouveau"}    → comme /api/connexion, + "cleRecuperation"
//	POST /api/recuperation/email  {}                    → {"ok": true} (toujours la même réponse)
//	POST /api/recuperation/lien   {"jeton", "nouveau"}  → comme /api/connexion
//
// Session requise (mot de passe, et code TOTP s'il est actif, redemandés) :
//
//	GET  /api/compte                     → état du compte, de la clé et de l'e-mail
//	POST /api/compte/cle-recuperation    {"motDePasse", "code"?} → {"cle"}
//	POST /api/compte/email               {"motDePasse", "code"?, "desactiver"?, "serveur", "port", "securite",
//	                                      "utilisateur", "motDePasseSmtp", "motDePasseSmtpInchange", "expediteur", "adresse"}
//	POST /api/compte/email/test          → {"ok": true, "adresse"} ou erreur lisible

// DureeLienRecuperation : validité d'un lien de récupération envoyé par e-mail.
const DureeLienRecuperation = 15 * time.Minute

// maxEnvoisRecuperation : liens envoyés au plus par heure (tous visiteurs
// confondus : la boîte du propriétaire ne doit pas être inondée).
const maxEnvoisRecuperation = 3

// maxJetonsRecuperation : liens valables en même temps, au plus.
const maxJetonsRecuperation = 8

func (s *Serveur) routesRecuperation(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/recuperation/cle", s.recupererParCle)
	mux.HandleFunc("POST /api/recuperation/email", s.demanderLienRecuperation)
	mux.HandleFunc("POST /api/recuperation/lien", s.recupererParLien)
	route := func(motif string, h http.HandlerFunc) {
		mux.Handle(motif, s.exigerSession(h))
	}
	route("GET /api/compte", s.etatCompte)
	route("POST /api/compte/mot-de-passe", s.changerMotDePasse)
	route("POST /api/compte/cle-recuperation", s.regenererCleRecuperation)
	route("POST /api/compte/email", s.configurerEmail)
	route("POST /api/compte/email/test", s.testerEmail)
}

// recuperationPossible : compte enregistré dans compte.json.
func (s *Serveur) recuperationPossible() bool {
	c := s.compteCourant()
	return c != nil && c.fichier != nil
}

// --- Configuration de l'envoi -------------------------------------------------------------

// emailEffectif : configuration d'envoi utilisable (variables d'abord, puis
// compte.json). ok = false : aucun envoi configuré.
type emailEffectif struct {
	conf    courriel.Config
	adresse string
	langue  string // "" : langue de la requête
	source  string // "variables" ou "interface"
}

func (s *Serveur) cleSMTP(c *compteActif) []byte {
	return auth.CleDeriveeCompte("smtp", c.fichier.Graine, "", s.cfg.CleSecrete, false)
}

func (s *Serveur) emailConfigure() (emailEffectif, bool, error) {
	if s.cfg.SMTP != nil {
		return emailEffectif{conf: *s.cfg.SMTP, adresse: s.cfg.EmailRecuperation, source: "variables"}, true, nil
	}
	c := s.compteCourant()
	if c == nil || c.fichier == nil || c.fichier.Email == nil {
		return emailEffectif{}, false, nil
	}
	e := c.fichier.Email
	conf := e.Config
	mdp, err := courriel.Dechiffrer(s.cleSMTP(c), e.MotDePasseChiffre)
	if err != nil {
		return emailEffectif{}, false, err
	}
	conf.MotDePasse = mdp
	return emailEffectif{conf: conf, adresse: e.Adresse, langue: e.Langue, source: "interface"}, true, nil
}

// envoyerAuProprietaire envoie un e-mail (texte selon la langue) à
// l'adresse de récupération. Erreurs : celles de courriel.Envoyer.
func (s *Serveur) envoyerAuProprietaire(ctx context.Context, e emailEffectif, langue string, contenu func(langue string) courriel.Message) error {
	if e.langue != "" {
		langue = e.langue
	}
	m := contenu(langue)
	m.A = e.adresse
	return s.envoi(ctx, e.conf, m)
}

// enArrierePlan envoie sans faire attendre la requête (délai propre à
// l'envoi) ; l'échec est journalisé sans détail secret.
func (s *Serveur) enArrierePlan(quoi string, f func(ctx context.Context) error) {
	s.envoisEnCours.Add(1)
	go func() {
		defer s.envoisEnCours.Done()
		ctx, annuler := context.WithTimeout(context.Background(), courriel.DelaiEnvoi)
		defer annuler()
		if err := f(ctx); err != nil {
			s.journal.Warn("e-mail non envoyé", "objet", quoi, "erreur", err.Error())
		} else {
			s.journal.Info("e-mail envoyé", "objet", quoi)
		}
	}()
}

// Alertes envoyées au propriétaire (si l'envoi est configuré).
const (
	alerteMotDePasse = iota
	alerteCleRecuperation
)

func (s *Serveur) alerter(r *http.Request, quoi int) {
	e, ok, err := s.emailConfigure()
	if err != nil || !ok {
		return
	}
	ip := auth.MasquerIP(auth.IPReelle(r, s.cfg.ProxysConfiance))
	date := s.maintenant().UTC().Format("2006-01-02 15:04 UTC")
	langue := langueRequete(r)
	objet := "alerte : mot de passe changé"
	if quoi == alerteCleRecuperation {
		objet = "alerte : clé de récupération changée"
	}
	s.enArrierePlan(objet, func(ctx context.Context) error {
		return s.envoyerAuProprietaire(ctx, e, langue, func(l string) courriel.Message {
			if quoi == alerteCleRecuperation {
				return messageAlerteCle(l, date, ip)
			}
			return messageAlerteMotDePasse(l, date, ip)
		})
	})
}

// messageErreurEnvoi : message lisible (traduit) d'un échec d'envoi.
func messageErreurEnvoi(err error) string {
	var e *courriel.Erreur
	if !errors.As(err, &e) {
		return err.Error() // erreur de configuration (catalogue)
	}
	detail := strings.TrimSpace(strings.ReplaceAll(e.Err.Error(), "\n", " "))
	if len(detail) > 300 {
		detail = detail[:300] + "…"
	}
	switch e.Etape {
	case courriel.EtapeCertificat:
		return "Certificat du serveur d'e-mail refusé : " + detail
	case courriel.EtapeIdentification:
		return "Identification refusée par le serveur d'e-mail : " + detail
	case courriel.EtapeEnvoi:
		return "Envoi refusé par le serveur d'e-mail : " + detail
	}
	return "Serveur d'e-mail injoignable : " + detail
}

// --- État du compte ------------------------------------------------------------------------

func (s *Serveur) etatCompte(w http.ResponseWriter, r *http.Request) {
	c := s.compteCourant()
	rep := map[string]any{"modifiable": c != nil && c.fichier != nil, "totp": s.totp != nil}
	if c == nil || c.fichier == nil {
		ecrireJSON(w, http.StatusOK, rep)
		return
	}
	if c.fichier.Recuperation != nil {
		rep["recuperation"] = map[string]any{"creee": c.fichier.Recuperation.Creee}
	} else {
		rep["recuperation"] = nil
	}
	email := map[string]any{"source": ""}
	switch {
	case s.cfg.SMTP != nil:
		email = descriptionEmail("variables", *s.cfg.SMTP, s.cfg.EmailRecuperation, s.cfg.SMTP.MotDePasse != "")
	case c.fichier.Email != nil:
		e := c.fichier.Email
		email = descriptionEmail("interface", e.Config, e.Adresse, e.MotDePasseChiffre != "")
	}
	rep["email"] = email
	ecrireJSON(w, http.StatusOK, rep)
}

// descriptionEmail : configuration affichée (jamais le mot de passe).
func descriptionEmail(source string, c courriel.Config, adresse string, mdpDefini bool) map[string]any {
	return map[string]any{"source": source, "serveur": c.Serveur, "port": c.Port, "securite": c.Securite,
		"utilisateur": c.Utilisateur, "motDePasseDefini": mdpDefini, "expediteur": c.Expediteur, "adresse": adresse}
}

// --- Clé de récupération (session) ---------------------------------------------------------

type demandeMotDePasse struct {
	MotDePasse string `json:"motDePasse"`
	Code       string `json:"code"`
}

func (s *Serveur) regenererCleRecuperation(w http.ResponseWriter, r *http.Request) {
	if !s.recuperationPossible() {
		erreurJSON(w, r, http.StatusConflict, "Le mot de passe se change dans la configuration du serveur (NOTES_MOT_DE_PASSE_EMPREINTE).")
		return
	}
	var d demandeMotDePasse
	if !lireJSON(w, r, &d) {
		return
	}
	if !s.verifierMotDePasseRedemande(w, r, d.MotDePasse, d.Code, "nouvelle clé de récupération") {
		return
	}
	s.installation.Lock()
	defer s.installation.Unlock()
	cle, empreinte, err := auth.GenererCleRecuperation()
	if err == nil {
		_, err = s.modifierCompte(func(c *auth.Compte) error {
			c.Recuperation = &auth.Recuperation{Empreinte: empreinte, Creee: s.maintenant().UTC()}
			return nil
		})
	}
	if err != nil {
		s.journal.Error("nouvelle clé de récupération non enregistrée", "erreur", err)
		erreurJSON(w, r, http.StatusInternalServerError, "Erreur lors de l'accès aux fichiers.")
		return
	}
	s.journal.Info("nouvelle clé de récupération créée", "ip", auth.IPReelle(r, s.cfg.ProxysConfiance))
	s.alerter(r, alerteCleRecuperation)
	ecrireJSON(w, http.StatusOK, map[string]string{"cle": cle})
}

// --- Configuration e-mail (session) --------------------------------------------------------

type demandeEmail struct {
	MotDePasse             string `json:"motDePasse"`
	Code                   string `json:"code"`
	Desactiver             bool   `json:"desactiver"`
	Serveur                string `json:"serveur"`
	Port                   int    `json:"port"`
	Securite               string `json:"securite"`
	Utilisateur            string `json:"utilisateur"`
	MotDePasseSmtp         string `json:"motDePasseSmtp"`
	MotDePasseSmtpInchange bool   `json:"motDePasseSmtpInchange"`
	Expediteur             string `json:"expediteur"`
	Adresse                string `json:"adresse"`
}

func (s *Serveur) configurerEmail(w http.ResponseWriter, r *http.Request) {
	if !s.recuperationPossible() {
		erreurJSON(w, r, http.StatusConflict, "Le mot de passe se change dans la configuration du serveur (NOTES_MOT_DE_PASSE_EMPREINTE).")
		return
	}
	if s.cfg.SMTP != nil {
		erreurJSON(w, r, http.StatusConflict, "L'envoi d'e-mails est configuré par les variables d'environnement (NOTES_SMTP_*).")
		return
	}
	var d demandeEmail
	if !lireJSON(w, r, &d) {
		return
	}
	var nouvelle *auth.EmailCompte
	if !d.Desactiver {
		conf, err := courriel.Config{Serveur: d.Serveur, Port: d.Port, Securite: d.Securite, Utilisateur: d.Utilisateur,
			MotDePasse: d.MotDePasseSmtp, Expediteur: d.Expediteur}.Valider()
		if err != nil {
			erreurJSON(w, r, http.StatusBadRequest, err.Error())
			return
		}
		adresse, err := courriel.ValiderAdresse(d.Adresse)
		if err != nil {
			erreurJSON(w, r, http.StatusBadRequest, err.Error())
			return
		}
		nouvelle = &auth.EmailCompte{Config: conf, Adresse: adresse, Langue: langueRequete(r)}
	}
	if !s.verifierMotDePasseRedemande(w, r, d.MotDePasse, d.Code, "configuration de l'e-mail") {
		return
	}
	s.installation.Lock()
	defer s.installation.Unlock()
	c := s.compteCourant()
	if nouvelle != nil {
		mdp := nouvelle.MotDePasse
		if d.MotDePasseSmtpInchange && c.fichier.Email != nil {
			nouvelle.MotDePasseChiffre = c.fichier.Email.MotDePasseChiffre
		} else {
			chiffre, err := courriel.Chiffrer(s.cleSMTP(c), mdp)
			if err != nil {
				erreurJSON(w, r, http.StatusInternalServerError, "Erreur interne.")
				return
			}
			nouvelle.MotDePasseChiffre = chiffre
		}
		nouvelle.MotDePasse = ""
	}
	if _, err := s.modifierCompte(func(c *auth.Compte) error {
		c.Email = nouvelle
		return nil
	}); err != nil {
		s.journal.Error("configuration e-mail non enregistrée", "erreur", err)
		erreurJSON(w, r, http.StatusInternalServerError, "Erreur lors de l'accès aux fichiers.")
		return
	}
	s.journal.Info("configuration de l'e-mail modifiée", "active", nouvelle != nil, "ip", auth.IPReelle(r, s.cfg.ProxysConfiance))
	ecrireJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Serveur) testerEmail(w http.ResponseWriter, r *http.Request) {
	e, ok, err := s.emailConfigure()
	if err != nil {
		erreurJSON(w, r, http.StatusConflict, "Mot de passe SMTP enregistré illisible : saisissez-le de nouveau.")
		return
	}
	if !ok || !s.recuperationPossible() {
		erreurJSON(w, r, http.StatusConflict, "Aucun envoi d'e-mail configuré.")
		return
	}
	if err := s.envoyerAuProprietaire(r.Context(), e, langueRequete(r), messageTest); err != nil {
		s.journal.Warn("e-mail de test non envoyé", "erreur", err.Error())
		erreurJSON(w, r, http.StatusBadGateway, messageErreurEnvoi(err))
		return
	}
	s.journal.Info("e-mail de test envoyé")
	ecrireJSON(w, http.StatusOK, map[string]any{"ok": true, "adresse": e.adresse})
}

// --- Mot de passe oublié (sans session) ----------------------------------------------------

// reserverTentative : limiteur de la connexion, par IP. false : réponse 429 envoyée.
func (s *Serveur) reserverTentative(w http.ResponseWriter, r *http.Request) (ip, cle string, ok bool) {
	ip = auth.IPReelle(r, s.cfg.ProxysConfiance)
	cle = auth.CleLimitation(ip)
	if ok, reste := s.limiteur.Reserver(cle); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(max(1, int(math.Ceil(reste.Seconds())))))
		erreurJSON(w, r, http.StatusTooManyRequests, fmt.Sprintf("Trop de tentatives. Réessayez dans %s.", formaterDuree(reste)))
		return ip, cle, false
	}
	return ip, cle, true
}

// echecRecuperation : tentative comptée comme un échec de connexion.
func (s *Serveur) echecRecuperation(w http.ResponseWriter, r *http.Request, ip, cle, message string) {
	s.limiteur.Echec(cle)
	s.connexions.Echec(auth.MasquerIP(ip))
	s.journal.Warn("récupération du mot de passe refusée", "ip", ip)
	erreurJSON(w, r, http.StatusForbidden, message)
}

type demandeRecuperationCle struct {
	Cle     string `json:"cle"`
	Nouveau string `json:"nouveau"`
}

func (s *Serveur) recupererParCle(w http.ResponseWriter, r *http.Request) {
	var d demandeRecuperationCle
	if !lireJSON(w, r, &d) {
		return
	}
	if err := auth.ValiderNouveauMotDePasse(d.Nouveau); err != nil {
		erreurJSON(w, r, http.StatusBadRequest, err.Error())
		return
	}
	ip, cle, ok := s.reserverTentative(w, r)
	if !ok {
		return
	}
	s.installation.Lock()
	defer s.installation.Unlock()
	c := s.compteCourant()
	if c == nil || c.fichier == nil || c.fichier.Recuperation == nil ||
		!auth.CleRecuperationCorrecte(d.Cle, c.fichier.Recuperation.Empreinte) {
		s.echecRecuperation(w, r, ip, cle, "Clé de récupération incorrecte.")
		return
	}
	nouvelleCle, empreinte, err := auth.GenererCleRecuperation()
	if err != nil {
		s.limiteur.Annuler(cle)
		erreurJSON(w, r, http.StatusInternalServerError, "Erreur interne.")
		return
	}
	// La clé utilisée est remplacée dans le même enregistrement.
	if !s.remplacerMotDePasse(w, r, d.Nouveau, func(c *auth.Compte) {
		c.Recuperation = &auth.Recuperation{Empreinte: empreinte, Creee: s.maintenant().UTC()}
	}) {
		s.limiteur.Annuler(cle)
		return
	}
	s.terminerRecuperation(w, r, ip, cle, "clé de récupération", map[string]any{"cleRecuperation": nouvelleCle})
}

// terminerRecuperation : toutes les sessions sont fermées, puis une
// nouvelle est ouverte pour ce navigateur.
func (s *Serveur) terminerRecuperation(w http.ResponseWriter, r *http.Request, ip, cle, moyen string, extra map[string]any) {
	s.limiteur.Succes(cle)
	n := s.sessions.SupprimerToutes()
	s.journal.Info("mot de passe réinitialisé ; toutes les sessions fermées", "moyen", moyen, "sessions", n, "ip", ip)
	s.alerter(r, alerteMotDePasse)
	s.ouvrirSession(w, r, ip, auth.MethodeRecuperation, extra)
}

// demanderLienRecuperation : même réponse que l'envoi soit configuré ou non
// (rien n'est révélé) ; l'envoi se fait en arrière-plan.
func (s *Serveur) demanderLienRecuperation(w http.ResponseWriter, r *http.Request) {
	var d struct{}
	if !lireJSON(w, r, &d) {
		return
	}
	defer ecrireJSON(w, http.StatusOK, map[string]bool{"ok": true})
	ip := auth.IPReelle(r, s.cfg.ProxysConfiance)
	if !s.recuperationPossible() {
		return
	}
	e, ok, err := s.emailConfigure()
	if err != nil || !ok {
		s.journal.Info("lien de récupération demandé, mais aucun envoi d'e-mail n'est configuré", "ip", ip)
		return
	}
	jeton, ok := s.nouveauJetonRecuperation()
	if !ok {
		s.journal.Warn("lien de récupération demandé : limite d'envois atteinte (3 par heure)", "ip", ip)
		return
	}
	lien := s.cfg.OriginePublique + "/#recuperation=" + jeton
	langue := langueRequete(r)
	s.journal.Info("lien de récupération demandé", "ip", ip)
	s.enArrierePlan("lien de récupération", func(ctx context.Context) error {
		return s.envoyerAuProprietaire(ctx, e, langue, func(l string) courriel.Message {
			return messageLien(l, lien, auth.MasquerIP(ip))
		})
	})
}

func empreinteJeton(jeton string) [32]byte {
	return sha256.Sum256([]byte("notes-app/lien-recuperation\n" + jeton))
}

// nouveauJetonRecuperation crée un jeton (seule son empreinte est gardée),
// sauf si la limite d'envois de l'heure est atteinte.
func (s *Serveur) nouveauJetonRecuperation() (string, bool) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", false
	}
	jeton := base64.RawURLEncoding.EncodeToString(b)
	now := s.maintenant()
	s.recupMu.Lock()
	defer s.recupMu.Unlock()
	recents := s.envoisRecup[:0]
	for _, t := range s.envoisRecup {
		if now.Sub(t) < time.Hour {
			recents = append(recents, t)
		}
	}
	s.envoisRecup = recents
	if len(recents) >= maxEnvoisRecuperation {
		return "", false
	}
	s.envoisRecup = append(s.envoisRecup, now)
	for k, exp := range s.jetonsRecup {
		if !now.Before(exp) {
			delete(s.jetonsRecup, k)
		}
	}
	if len(s.jetonsRecup) >= maxJetonsRecuperation {
		clear(s.jetonsRecup)
	}
	s.jetonsRecup[empreinteJeton(jeton)] = now.Add(DureeLienRecuperation)
	return jeton, true
}

// prendreJetonRecuperation consomme le jeton (usage unique) s'il est valable.
func (s *Serveur) prendreJetonRecuperation(jeton string) bool {
	if jeton == "" || len(jeton) > 100 {
		return false
	}
	k := empreinteJeton(jeton)
	s.recupMu.Lock()
	defer s.recupMu.Unlock()
	exp, ok := s.jetonsRecup[k]
	delete(s.jetonsRecup, k)
	return ok && s.maintenant().Before(exp)
}

// oublierJetonsRecuperation : le mot de passe a changé, les liens en cours
// ne servent plus.
func (s *Serveur) oublierJetonsRecuperation() {
	s.recupMu.Lock()
	clear(s.jetonsRecup)
	s.recupMu.Unlock()
}

type demandeRecuperationLien struct {
	Jeton   string `json:"jeton"`
	Nouveau string `json:"nouveau"`
}

func (s *Serveur) recupererParLien(w http.ResponseWriter, r *http.Request) {
	var d demandeRecuperationLien
	if !lireJSON(w, r, &d) {
		return
	}
	if err := auth.ValiderNouveauMotDePasse(d.Nouveau); err != nil {
		erreurJSON(w, r, http.StatusBadRequest, err.Error())
		return
	}
	ip, cle, ok := s.reserverTentative(w, r)
	if !ok {
		return
	}
	s.installation.Lock()
	defer s.installation.Unlock()
	if !s.recuperationPossible() || !s.prendreJetonRecuperation(d.Jeton) {
		s.echecRecuperation(w, r, ip, cle, "Lien de récupération invalide, expiré ou déjà utilisé : demandez-en un nouveau.")
		return
	}
	if !s.remplacerMotDePasse(w, r, d.Nouveau, nil) {
		s.limiteur.Annuler(cle)
		return
	}
	s.terminerRecuperation(w, r, ip, cle, "lien reçu par e-mail", nil)
}
