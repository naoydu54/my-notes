// Commande notes : serveur de notes Markdown auto-hébergé.
//
//	notes serve          démarre le serveur (configuration par variables d'environnement)
//	notes import         importe un coffre Obsidian dans le dossier des notes
//	notes hash-password  génère l'empreinte argon2id d'un mot de passe
//	notes healthcheck    vérifie que le serveur répond (utilisé par Docker)
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	_ "time/tzdata" // fuseaux horaires intégrés (l'image finale n'en contient pas)

	"golang.org/x/term"

	"notes-app/server/internal/auth"
	"notes-app/server/internal/config"
	"notes-app/server/internal/fichiers"
	"notes-app/server/internal/importobsidian"
	"notes-app/server/internal/interfaceweb"
	"notes-app/server/internal/web"
)

const aide = `Utilisation : notes <commande>

Commandes :
  serve          démarre le serveur de notes
  import         importe un coffre Obsidian (voir « notes import --help »)
  hash-password  génère l'empreinte du mot de passe (facultatif : pour NOTES_MOT_DE_PASSE_EMPREINTE)
  healthcheck    vérifie que le serveur répond (code de sortie 0 si oui)

Compte : sans NOTES_UTILISATEUR ni NOTES_MOT_DE_PASSE_EMPREINTE, le compte est créé depuis
l'interface au premier lancement (écran « Créer votre compte » : identifiant et mot de passe ;
le journal indique « Aucun compte : ouvrez l'application pour le créer ») ; il est enregistré
dans .notes-app/compte.json du dossier des notes (mot de passe modifiable dans Réglages →
Sécurité, clé de récupération et lien par e-mail en cas d'oubli). Pouvoir écrire dans le
dossier des notes équivaut à pouvoir prendre le compte ; NOTES_CLE_SECRETE durcit ce point.

Variables d'environnement de « serve » :
  NOTES_ORIGINE_PUBLIQUE        adresse publique, ex. https://notes.exemple.fr (obligatoire)
  NOTES_UTILISATEUR             facultatif, avec NOTES_MOT_DE_PASSE_EMPREINTE : identifiant de connexion
                                (définies toutes les deux, elles remplacent le compte créé dans l'interface)
  NOTES_MOT_DE_PASSE_EMPREINTE  facultatif, avec NOTES_UTILISATEUR : empreinte argon2id du mot de passe
                                (« notes hash-password »)
  NOTES_TOTP_SECRET             secret TOTP en base32 (vide = double authentification désactivée)
  NOTES_CLE_SECRETE             facultatif, 32 caractères au moins (ex. « openssl rand -base64 48 ») :
                                secret ajouté aux clés des sessions, partages, clés de connecteur
                                et clés d'accès (passkeys) ; le définir ou le changer déconnecte tout
                                et invalide partages, clés de connecteur et clés d'accès
  NOTES_PROXYS_CONFIANCE        IP ou réseaux des proxys de confiance, séparés par des virgules
                                (défaut : passerelle du conteneur ; « aucun » pour n'en avoir aucun)
  PUID, PGID                    compte des fichiers (défaut : déduit du dossier des notes)
  PGROUPES                      groupes supplémentaires du compte, GID séparés par des virgules
                                (défaut : PGID et 101, le groupe « administrators » de Synology DSM,
                                dont les ACL des dossiers partagés accordent souvent l'écriture)
  Au démarrage, le serveur vérifie qu'il peut écrire dans le dossier des notes (.notes-app) ;
  sinon il refuse de démarrer et indique le compte et les groupes utilisés.
  NOTES_DOSSIER                 dossier des notes (défaut /data/notes)
  NOTES_ADRESSE                 adresse d'écoute (défaut :8080)
  NOTES_SESSION_DUREE_MAX       durée maximale d'une session, ex. 30d, 12h, 90m (défaut 30d) ;
                                ancien nom NOTES_SESSION_MAX toujours accepté
  NOTES_SESSION_INACTIVITE      déconnexion après une période sans activité, ex. 7d, 12h, 90m
                                (défaut 7d ; 0 = désactivée ; ne peut pas dépasser la durée maximale)
  NOTES_TELEVERSEMENT_MAX_MO    taille maximale d'un fichier envoyé, en Mo (défaut 20)
  NOTES_DOSSIER_PIECES_JOINTES  dossier des images et PDF envoyés, relatif au dossier des notes
                                (défaut « Pièces jointes », créé au premier envoi)
  NOTES_SESSIONS_PERSISTANTES   1 = rester connecté après un redémarrage (sessions enregistrées,
                                empreintes seulement, dans .notes-app/sessions.json) ; 0 = non (défaut 1)
  NOTES_PARTAGE                 1 = partage de notes en lecture seule par lien secret ; 0 = désactivé (défaut 1)
  NOTES_CONNECTEUR_IA           1 = connecteur IA (serveur MCP sur /mcp, clés créées dans l'interface) ;
                                0 = désactivé (défaut 1)
  Clés d'accès (passkeys) : disponibles si NOTES_ORIGINE_PUBLIQUE est un nom de domaine (ou
  localhost), pas une adresse IP ; identifiant de partie de confiance = nom d'hôte de l'origine.
  NOTES_JOURNAL                 niveau du journal : debug, info, warn, error (défaut info)
  E-mails de récupération et d'alerte (facultatif ; sinon configurables dans Réglages → Sécurité ;
  définies, ces variables priment et l'interface les affiche en lecture seule) :
  NOTES_SMTP_SERVEUR            serveur SMTP, ex. smtp.exemple.fr
  NOTES_SMTP_PORT               port (défaut 587, ou 465 avec tls, 25 avec aucune)
  NOTES_SMTP_SECURITE           tls (TLS dès la connexion), starttls ou aucune (défaut starttls)
  NOTES_SMTP_UTILISATEUR        identifiant SMTP (vide : pas d'identification)
  NOTES_SMTP_MOT_DE_PASSE       mot de passe SMTP
  NOTES_SMTP_EXPEDITEUR         adresse de l'expéditeur (défaut : NOTES_SMTP_UTILISATEUR)
  NOTES_EMAIL_RECUPERATION      adresse qui reçoit les liens de récupération et les alertes
                                (obligatoire avec NOTES_SMTP_SERVEUR)
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, aide)
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "serve":
		err = servir()
	case "import":
		os.Exit(importer(os.Args[2:], os.Stdout, os.Stderr))
	case "hash-password":
		err = genererEmpreinte(os.Stdin, os.Stdout, os.Stderr)
	case "healthcheck":
		err = verifierSante()
	case "aide", "help", "-h", "--help":
		fmt.Print(aide)
		return
	default:
		fmt.Fprintf(os.Stderr, "Commande inconnue : %q\n\n%s", os.Args[1], aide)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "Erreur :", err)
		os.Exit(1)
	}
}

func servir() error {
	cfg, err := config.Charger(config.Getenv)
	if err != nil {
		return fmt.Errorf("configuration invalide :\n%w", err)
	}
	var niveau slog.Level
	_ = niveau.UnmarshalText([]byte(cfg.NiveauJournal))
	journal := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: niveau}))

	// Démarré en root (image par défaut) : prendre le compte à qui
	// appartiennent les notes, avant tout autre accès.
	if id, change, err := prendreIdentite(cfg.DossierNotes); err != nil {
		return err
	} else if change {
		groupes, _ := os.Getgroups()
		journal.Info("compte des notes adopté", "uid", id.uid, "gid", id.gid, "groupes", fmt.Sprint(groupes))
	}
	// Le compte doit pouvoir écrire dans le dossier des notes : le vérifier
	// tout de suite plutôt qu'à la création du compte.
	if err := verifierEcriture(cfg.DossierNotes); err != nil {
		return err
	}
	if cfg.ProxysAuto {
		// Port publié sur 127.0.0.1 : seul l'hôte (le reverse proxy du NAS)
		// arrive par la passerelle du conteneur ; lui seul peut fournir
		// X-Forwarded-For.
		if routes, err := os.ReadFile("/proc/net/route"); err == nil {
			if gw, ok := config.PasserelleParDefaut(string(routes)); ok {
				cfg.ProxysConfiance = []netip.Prefix{netip.PrefixFrom(gw, 32)}
				journal.Info("proxy de confiance : passerelle du conteneur", "adresse", gw.String())
			}
		}
	}

	// Le dossier des notes doit exister et être accessible ; il n'est utilisé
	// qu'à travers os.Root (aucun accès possible en dehors).
	racine, err := os.OpenRoot(cfg.DossierNotes)
	if err != nil {
		return fmt.Errorf("dossier des notes inaccessible (%s) : %w", cfg.DossierNotes, err)
	}
	defer racine.Close()
	notes, err := fichiers.Nouveau(racine, journal)
	if err != nil {
		return err
	}

	interf, ok := interfaceweb.Fichiers()
	if !ok {
		journal.Warn("interface non compilée : seule une page d'avertissement sera servie")
		interf = nil
	}
	srv, err := web.Nouveau(cfg, journal, interf, notes)
	if err != nil {
		return err
	}
	if fichiersDrawio, version, ok := interfaceweb.Drawio(); ok {
		srv.DefinirDrawio(fichiersDrawio, version)
		journal.Info("éditeur de diagrammes draw.io disponible", "version", version)
	} else {
		journal.Warn("draw.io non installé (make drawio) : les diagrammes ne pourront pas être modifiés")
	}

	httpSrv := &http.Server{
		Addr:              cfg.Adresse,
		Handler:           srv.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       2 * time.Minute,
		WriteTimeout:      2 * time.Minute,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
		ErrorLog:          slog.NewLogLogger(journal.Handler(), slog.LevelWarn),
	}

	ctx, arreter := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer arreter()

	// Historique des versions : quota global et nettoyage des orphelins, au
	// démarrage puis toutes les 24 h.
	notes.DemarrerEntretien(ctx)

	erreurs := make(chan error, 1)
	go func() {
		journal.Info("serveur de notes démarré",
			"adresse", cfg.Adresse, "dossier", cfg.DossierNotes, "origine", cfg.OriginePublique,
			"totp", cfg.TOTPActif(), "proxys_confiance", len(cfg.ProxysConfiance), "compte", modeCompte(cfg, srv))
		erreurs <- httpSrv.ListenAndServe()
	}()

	select {
	case err := <-erreurs:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		journal.Info("arrêt demandé, fin des requêtes en cours…")
		fin, annuler := context.WithTimeout(context.Background(), 10*time.Second)
		defer annuler()
		if err := httpSrv.Shutdown(fin); err != nil {
			return err
		}
	}
	srv.Fermer()
	journal.Info("serveur arrêté")
	return nil
}

// modeCompte : origine du compte, pour le journal de démarrage.
func modeCompte(cfg config.Config, srv *web.Serveur) string {
	switch {
	case cfg.CompteParEnvironnement():
		return "variables d'environnement"
	case srv.EnInstallation():
		return "à créer (première installation)"
	}
	return "compte.json"
}

// genererEmpreinte lit le mot de passe (sans l'afficher si on est dans un terminal)
// et écrit son empreinte argon2id sur la sortie standard.
func genererEmpreinte(entree *os.File, sortie, messages io.Writer) error {
	var mdp string
	if term.IsTerminal(int(entree.Fd())) {
		fmt.Fprint(messages, "Mot de passe : ")
		a, err := term.ReadPassword(int(entree.Fd()))
		fmt.Fprintln(messages)
		if err != nil {
			return err
		}
		fmt.Fprint(messages, "Confirmation : ")
		b, err := term.ReadPassword(int(entree.Fd()))
		fmt.Fprintln(messages)
		if err != nil {
			return err
		}
		if string(a) != string(b) {
			return errors.New("les deux saisies diffèrent")
		}
		mdp = string(a)
	} else {
		// Lecture depuis un tube (ex. scripts) : une seule ligne.
		ligne, err := bufio.NewReader(entree).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		mdp = strings.TrimRight(ligne, "\r\n")
	}
	if len([]rune(mdp)) < 12 {
		return errors.New("mot de passe trop court : 12 caractères minimum (une phrase de passe est idéale)")
	}
	h, err := auth.GenererEmpreinte(mdp)
	if err != nil {
		return err
	}
	fmt.Fprintln(sortie, h)
	fmt.Fprintln(messages, "\nCopiez cette empreinte dans NOTES_MOT_DE_PASSE_EMPREINTE.")
	fmt.Fprintln(messages, "Dans un fichier compose.yaml, doublez chaque « $ » (écrire « $$ »).")
	return nil
}

// verifierSante interroge /sante sur l'adresse d'écoute locale.
func verifierSante() error {
	if os.Geteuid() == 0 {
		// Rien à faire en root pour une simple requête HTTP.
		if err := changerCompte(identite{compteNobody, compteNobody}, []int{compteNobody}); err != nil {
			return err
		}
	}
	adresse := os.Getenv("NOTES_ADRESSE")
	if adresse == "" {
		adresse = ":8080"
	}
	hote, port, err := net.SplitHostPort(adresse)
	if err != nil {
		return fmt.Errorf("NOTES_ADRESSE invalide : %w", err)
	}
	if hote == "" || hote == "0.0.0.0" || hote == "::" {
		hote = "127.0.0.1"
	}
	client := &http.Client{Timeout: 3 * time.Second}
	rep, err := client.Get("http://" + net.JoinHostPort(hote, port) + "/sante")
	if err != nil {
		return err
	}
	defer rep.Body.Close()
	if rep.StatusCode != http.StatusOK {
		return fmt.Errorf("statut %d", rep.StatusCode)
	}
	return nil
}

const aideImport = `Utilisation : notes import --from <coffre> --to <dossier_notes> [options]

Importe un coffre Obsidian dans le dossier des notes. Le coffre n'est jamais
modifié (lecture seule). Toute l'arborescence est copiée avec les mêmes noms et
chemins ; .obsidian/, .trash/ et les fichiers système sont ignorés. Les dessins
Excalidraw d'Obsidian (*.excalidraw.md) sont convertis en .excalidraw et toutes
les références vers eux sont mises à jour ; les originaux sont archivés hors des
notes. Relancer l'import ne crée pas de doublon : un fichier déjà présent et
identique est laissé tel quel, un fichier différent n'est jamais écrasé (sauf
--overwrite).

Options :
  --from <dossier>     coffre Obsidian à importer (obligatoire)
  --to <dossier>       dossier des notes (obligatoire ; créé s'il n'existe pas)
  --dry-run            simulation : affiche le rapport sans rien écrire
  --overwrite          remplace les fichiers déjà présents mais différents
  --include-trash      copie aussi la corbeille d'Obsidian (.trash/), telle quelle
  --archive <dossier>  dossier de l'archive et du rapport
                       (défaut : <dossier_notes>/.import-obsidian/<date>/)
  --rapport <fichier>  écrit aussi le rapport complet dans ce fichier
                       (même avec --dry-run ; hors du coffre et, en simulation,
                       hors de la destination)

Code de sortie : 0 si tout est correct ; 1 en cas d'erreur sur un fichier, de
dessin non converti, de lien cassé par l'import ou de note manquante ; 2 si
les options sont incorrectes.

Exemple dans le conteneur (coffre monté en lecture seule sur /data/import) :
  docker exec notes /app/notes import --from /data/import --to /data/notes --dry-run
`

// importer exécute la sous-commande « import » et renvoie le code de sortie.
func importer(args []string, sortie, messages io.Writer) int {
	fl := flag.NewFlagSet("import", flag.ContinueOnError)
	fl.SetOutput(messages)
	fl.Usage = func() { fmt.Fprint(messages, aideImport) }
	var o importobsidian.Options
	fl.StringVar(&o.Source, "from", "", "")
	fl.StringVar(&o.Destination, "to", "", "")
	fl.BoolVar(&o.Simulation, "dry-run", false, "")
	fl.BoolVar(&o.Ecraser, "overwrite", false, "")
	fl.BoolVar(&o.InclureCorbeille, "include-trash", false, "")
	fl.StringVar(&o.DossierArchive, "archive", "", "")
	fl.StringVar(&o.FichierRapport, "rapport", "", "")
	if err := fl.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fl.NArg() > 0 || o.Source == "" || o.Destination == "" {
		fmt.Fprint(messages, "--from et --to sont obligatoires.\n\n"+aideImport)
		return 2
	}
	o.Progression = messages
	r, err := importobsidian.Importer(o)
	if r != nil {
		r.Resume(sortie)
		if o.FichierRapport != "" {
			fmt.Fprintf(sortie, "Rapport complet écrit dans : %s\n", o.FichierRapport)
		}
	}
	if err != nil {
		fmt.Fprintln(messages, "Erreur :", err)
		return 1
	}
	if !r.Reussi() {
		return 1
	}
	return 0
}
