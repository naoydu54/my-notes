// Package web contient le serveur HTTP du serveur de notes : routes de l'API,
// connexion, service de l'interface et protections communes (en-têtes,
// vérification de l'origine, limites de taille).
package web

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"notes-app/server/internal/auth"
	"notes-app/server/internal/config"
	"notes-app/server/internal/connecteur"
	"notes-app/server/internal/courriel"
	"notes-app/server/internal/fichiers"
)

// Serveur regroupe les dépendances des gestionnaires HTTP.
type Serveur struct {
	cfg     config.Config
	journal *slog.Logger
	totp    *auth.TOTP // nil si désactivé
	// compte : compte actif (nil pendant l'installation) ; codeInstallation :
	// code attendu tant que le compte n'existe pas. Sous compteMu.
	compteMu         sync.RWMutex
	compte           *compteActif
	codeInstallation string
	// installation sérialise la création du compte et les changements de
	// mot de passe.
	installation sync.Mutex
	// Récupération du mot de passe (voir recuperation.go) : empreintes des
	// jetons des liens envoyés (avec leur échéance) et dates des derniers
	// envois, sous recupMu ; envoi : envoi d'un e-mail (remplaçable par les
	// tests) ; envoisEnCours : envois en arrière-plan.
	recupMu       sync.Mutex
	jetonsRecup   map[[32]byte]time.Time
	envoisRecup   []time.Time
	envoi         func(context.Context, courriel.Config, courriel.Message) error
	envoisEnCours sync.WaitGroup
	// hacher : empreinte argon2id d'un nouveau mot de passe (mêmes
	// paramètres que « notes hash-password » ; remplaçable par les tests).
	hacher   func(string) (string, error)
	sessions *auth.Sessions
	limiteur *auth.Limiteur
	// connexions : historique des connexions, réussies récentes et échecs depuis la dernière.
	connexions *auth.Historique
	// clesAcces : clés d'accès (WebAuthn) ; nil si l'origine publique ne le
	// permet pas (adresse IP).
	clesAcces *auth.ClesAcces
	// limiteurPartage compte à part les jetons de partage inconnus : un
	// balayage de liens ne doit pas bloquer la connexion du propriétaire.
	limiteurPartage *auth.Limiteur
	// limiteurConnecteur compte à part les clés de connecteur IA inconnues
	// (distinct de la connexion et du partage).
	limiteurConnecteur *auth.Limiteur
	// connecteur : serveur MCP du connecteur IA ; placesConnecteur borne les
	// requêtes MCP traitées simultanément.
	connecteur       *connecteur.Serveur
	placesConnecteur chan struct{}
	// publiques : requêtes publiques de partage traitées simultanément (chaque
	// requête relit et analyse la note partagée).
	publiques chan struct{}
	// placesEcriture : écritures volumineuses (PUT /api/fichier) traitées
	// simultanément ; attenteEcriture : attente maximale d'une place
	// (0 = attenteEcritureVolumineuse). Voir notes.go.
	placesEcriture  chan struct{}
	attenteEcriture time.Duration
	// placesLecture : lectures volumineuses (GET /api/fichier, note
	// partagée) traitées simultanément. Voir notes.go.
	placesLecture chan struct{}
	interf        fs.FS // nil si l'interface n'a pas été compilée
	// drawio : fichiers de l'éditeur de diagrammes (nil s'ils n'ont pas été
	// préparés) ; versionDrawio en fait partie de l'adresse (voir drawio.go).
	drawio        fs.FS
	versionDrawio string
	notes         *fichiers.Service

	// verification sérialise les calculs argon2id (64 Mo chacun) pour ne pas
	// saturer la mémoire du NAS en cas de rafale de tentatives.
	verification chan struct{}
	enAttente    atomic.Int32
	maintenant   func() time.Time

	// delaiTeleversement : délais de lecture et d'écriture de POST
	// /api/televerser (0 = delaiTeleversementDefaut). Réglable par les tests.
	delaiTeleversement time.Duration

	avertirProxy    sync.Once
	dernierAvertOri atomic.Int64 // horodatage (Unix) du dernier avertissement « mauvaise origine »
}

// Nouveau prépare le serveur. interf peut être nil ; notes est obligatoire.
func Nouveau(cfg config.Config, journal *slog.Logger, interf fs.FS, notes *fichiers.Service) (*Serveur, error) {
	if notes == nil {
		return nil, errors.New("service de fichiers manquant")
	}
	s := &Serveur{
		cfg:                cfg,
		journal:            journal,
		sessions:           auth.NouvellesSessions(cfg.SessionInactivite, cfg.SessionMax),
		limiteur:           auth.NouveauLimiteur(),
		limiteurPartage:    auth.NouveauLimiteur(),
		limiteurConnecteur: auth.NouveauLimiteur(),
		connecteur:         connecteur.Nouveau(notes, journal),
		placesConnecteur:   make(chan struct{}, maxRequetesConnecteur),
		publiques:          make(chan struct{}, maxRequetesPubliques),
		placesEcriture:     make(chan struct{}, placesEcrituresVolumineuses),
		placesLecture:      make(chan struct{}, placesLecturesVolumineuses),
		interf:             interf,
		notes:              notes,
		verification:       make(chan struct{}, 1),
		maintenant:         time.Now,
		jetonsRecup:        make(map[[32]byte]time.Time),
		envoi:              courriel.Envoyer,
		hacher:             auth.GenererEmpreinte,
	}
	var err error
	if cfg.TOTPActif() {
		if s.totp, err = auth.NouveauTOTP(cfg.SecretTOTP); err != nil {
			return nil, err
		}
	}
	s.connexions, err = auth.NouvelHistorique(notes.FichierPrive(fichiers.FichierConnexions), func(err error) {
		journal.Warn("historique des connexions non enregistré", "erreur", err)
	})
	if err != nil {
		journal.Warn("historique des connexions illisible : recommencé", "erreur", err)
	}
	// Clés d'accès : la clé du fichier est fixée par activerCompte (une clé
	// provisoire aléatoire d'ici là : rien n'est lu ni écrit avant).
	provisoire := make([]byte, 32)
	if _, err := rand.Read(provisoire); err != nil {
		return nil, err
	}
	if ca, err := auth.NouvellesClesAcces(cfg.OriginePublique, "", provisoire, notes.FichierPrive(fichiers.FichierClesAcces)); err != nil {
		journal.Warn("clés d'accès indisponibles", "raison", err)
	} else {
		s.clesAcces = ca
	}
	// Compte (variables d'environnement ou compte.json) et clés dérivées ;
	// sans compte : mode installation.
	if err := s.chargerCompte(); err != nil {
		return nil, err
	}
	return s, nil
}

// Fermer termine proprement : enregistre l'état final des sessions (si elles
// sont persistantes). À appeler après l'arrêt du serveur HTTP.
func (s *Serveur) Fermer() {
	s.envoisEnCours.Wait()
	s.sessions.Fermer()
	s.connexions.Fermer()
}

// Routes renvoie le gestionnaire HTTP complet, protections comprises.
func (s *Serveur) Routes() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /sante", s.sante)

	mux.HandleFunc("GET /api/session", s.etatSession)
	mux.HandleFunc("POST /api/connexion", s.connexion)
	mux.HandleFunc("POST /api/deconnexion", s.deconnexion)
	mux.HandleFunc("POST /api/installation", s.installer)
	s.routesRecuperation(mux)
	mux.Handle("GET /api/infos", s.exigerSession(http.HandlerFunc(s.infos)))
	// Sans session : fichiers publics de draw.io (aucune donnée de l'utilisateur),
	// chargés par un cadre isolé d'origine opaque qui n'envoie pas le cookie.
	mux.HandleFunc("GET "+prefixeDrawio, s.servirDrawio)
	s.routesNotes(mux)
	s.routesPartage(mux)
	s.routesConnecteur(mux)
	s.routesSecurite(mux)
	s.routesClesAcces(mux)

	// Toute autre route d'API : 404 en JSON (jamais l'interface).
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		erreurJSON(w, r, http.StatusNotFound, "Ressource inconnue.")
	})

	mux.HandleFunc("/", s.statique)

	return s.journaliser(s.enTetesSecurite(s.verifierOrigine(limiterCorps(s.limitesCorps(), s.bloquerPendantInstallation(mux)))))
}

func (s *Serveur) sante(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte("ok\n"))
}

func (s *Serveur) infos(w http.ResponseWriter, r *http.Request) {
	ecrireJSON(w, http.StatusOK, map[string]any{
		"televersementMaxMo":   s.cfg.TeleversementMaxMo,
		"dossierPiecesJointes": s.dossierPiecesJointes(),
		"partage":              s.cfg.Partage,
		"connecteurIA":         s.cfg.ConnecteurIA,
		// Version de draw.io (dans l'adresse de ses fichiers) ; "" s'il n'est pas installé.
		"drawio": s.versionDrawio,
	})
}

// dossierPiecesJointes : dossier par défaut des fichiers téléversés.
func (s *Serveur) dossierPiecesJointes() string {
	if s.cfg.DossierPiecesJointes == "" {
		return config.DossierPiecesJointesDefaut
	}
	return s.cfg.DossierPiecesJointes
}

// ecrireJSON envoie une réponse JSON non mise en cache.
func ecrireJSON(w http.ResponseWriter, statut int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(statut)
	_ = json.NewEncoder(w).Encode(v)
}

func erreurJSON(w http.ResponseWriter, r *http.Request, statut int, message string) {
	ecrireJSON(w, statut, map[string]string{"erreur": messagePour(r, message)})
}

// tailleMaxCorpsDefaut limite le corps de toute requête ; les routes de
// téléversement relèvent explicitement cette limite (voir limitesCorps).
const tailleMaxCorpsDefaut = 1 << 20 // 1 Mio

// limitesCorps : routes (méthode + chemin exact) dont le corps peut dépasser
// la limite par défaut. Le chemin exact suffit : le routeur ne sert ces
// gestionnaires que pour ce chemin (un chemin non canonique est redirigé).
func (s *Serveur) limitesCorps() map[string]int64 {
	return map[string]int64{
		http.MethodPut + " /api/fichier":     tailleMaxCorpsNote,
		http.MethodPost + " /api/televerser": s.limiteTeleversement(),
	}
}

// refuserCorpsTropGros répond 413 à une requête dont le corps dépasse la
// limite, avant toute lecture ; la connexion est fermée ensuite (le corps
// non lu n'est pas consommé).
func refuserCorpsTropGros(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Connection", "close")
	message := "Requête trop volumineuse."
	if estCheminMCP(r.URL.Path) {
		message = "Requête trop volumineuse (1 Mio au plus)."
	}
	erreurJSON(w, r, http.StatusRequestEntityTooLarge, message)
}

// limiteTeleversement : taille maximale d'un fichier téléversé, en octets.
func (s *Serveur) limiteTeleversement() int64 {
	return s.cfg.TeleversementMaxMo << 20
}

// limiterCorps applique une limite de taille au corps des requêtes : celle de
// limites pour la route, sinon tailleMaxCorpsDefaut.
func limiterCorps(limites map[string]int64, suivant http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil && r.Body != http.NoBody {
			limite, ok := limites[r.Method+" "+r.URL.Path]
			if !ok {
				limite = tailleMaxCorpsDefaut
				// Taille annoncée déjà trop grande : refus immédiat, sans lire
				// (ni garder en mémoire) le début du corps. Les routes à limite
				// propre le font elles-mêmes, avec un message précis.
				if r.ContentLength > limite {
					refuserCorpsTropGros(w, r)
					return
				}
			}
			r.Body = http.MaxBytesReader(w, r.Body, limite)
		}
		suivant.ServeHTTP(w, r)
	})
}
