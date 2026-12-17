// Package config lit la configuration du serveur de notes depuis les variables
// d'environnement. Toutes les valeurs par défaut sont sûres ; les valeurs
// obligatoires absentes provoquent une erreur explicite au démarrage.
package config

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"notes-app/server/internal/courriel"
	"notes-app/server/internal/fichiers"
)

// DossierPiecesJointesDefaut : valeur par défaut de NOTES_DOSSIER_PIECES_JOINTES.
const DossierPiecesJointesDefaut = "Pièces jointes"

// LongueurMinCleSecrete : longueur minimale de NOTES_CLE_SECRETE si elle est définie.
const LongueurMinCleSecrete = 32

// Config regroupe tous les réglages du serveur.
type Config struct {
	Adresse      string // NOTES_ADRESSE : adresse d'écoute HTTP (défaut ":8080")
	DossierNotes string // NOTES_DOSSIER : dossier des notes (défaut "/data/notes")
	// NOTES_UTILISATEUR et NOTES_MOT_DE_PASSE_EMPREINTE (empreinte argon2id) :
	// facultatives, mais ensemble. Absentes, le compte est créé depuis
	// l'interface à la première installation (.notes-app/compte.json).
	Utilisateur         string
	EmpreinteMotDePasse string
	SecretTOTP          string // NOTES_TOTP_SECRET : secret base32 ; vide = TOTP désactivé
	// NOTES_CLE_SECRETE (facultatif, 32 caractères au moins) : secret mêlé à
	// la dérivation des clés HMAC (sessions, partages, connecteurs). Jamais
	// journalisé. Le définir ou le changer invalide sessions, partages et clés.
	CleSecrete      string
	OriginePublique string         // NOTES_ORIGINE_PUBLIQUE : ex. https://notes.exemple.fr (obligatoire)
	ProxysConfiance []netip.Prefix // NOTES_PROXYS_CONFIANCE : adresses/réseaux des proxys de confiance
	// ProxysAuto : NOTES_PROXYS_CONFIANCE absente ; le démarrage ajoute alors
	// la passerelle du conteneur (l'hôte, donc le reverse proxy du NAS).
	// « aucun » désactive ce réglage automatique.
	ProxysAuto bool
	// NOTES_SESSION_INACTIVITE : déconnexion après cette durée sans activité
	// (défaut 7 jours ; 0 = désactivée ; ramenée à la durée maximale si elle
	// n'est pas définie et que la durée maximale est plus courte).
	SessionInactivite time.Duration
	// NOTES_SESSION_DUREE_MAX (ancien nom accepté : NOTES_SESSION_MAX) :
	// durée de vie maximale d'une session (défaut 30 jours).
	SessionMax         time.Duration
	TeleversementMaxMo int64 // NOTES_TELEVERSEMENT_MAX_MO (défaut 20)
	// NOTES_DOSSIER_PIECES_JOINTES : dossier (relatif au dossier des notes) qui
	// reçoit les fichiers envoyés sans dossier précis (défaut « Pièces jointes »).
	DossierPiecesJointes string
	NiveauJournal        string // NOTES_JOURNAL : debug | info | warn | error (défaut info)
	// NOTES_SESSIONS_PERSISTANTES (défaut 1) : sessions enregistrées dans
	// .notes-app/sessions.json (empreintes seulement) pour rester connecté
	// après un redémarrage ; 0 = en mémoire seulement.
	SessionsPersistantes bool
	// NOTES_PARTAGE (défaut 1) : partage de notes en lecture seule par lien
	// secret ; 0 = fonction absente (routes en 404).
	Partage bool
	// NOTES_CONNECTEUR_IA (défaut 1) : connecteur IA (serveur MCP sur /mcp)
	// utilisable avec une clé créée dans l'interface ; 0 = fonction absente
	// (routes en 404).
	ConnecteurIA bool
	// NOTES_SMTP_SERVEUR, NOTES_SMTP_PORT, NOTES_SMTP_SECURITE (tls |
	// starttls | aucune), NOTES_SMTP_UTILISATEUR, NOTES_SMTP_MOT_DE_PASSE,
	// NOTES_SMTP_EXPEDITEUR et NOTES_EMAIL_RECUPERATION (facultatives) :
	// e-mails de récupération et d'alerte d'un compte créé depuis
	// l'interface. Définies, elles priment sur la configuration faite dans
	// l'interface (affichée alors en lecture seule). nil : non définies.
	SMTP              *courriel.Config
	EmailRecuperation string
}

// Charger lit la configuration via la fonction getenv (os.Getenv en production).
func Charger(getenv func(string) string) (Config, error) {
	c := Config{
		Adresse:             valeur(getenv, "NOTES_ADRESSE", ":8080"),
		DossierNotes:        valeur(getenv, "NOTES_DOSSIER", "/data/notes"),
		Utilisateur:         strings.TrimSpace(getenv("NOTES_UTILISATEUR")),
		EmpreinteMotDePasse: strings.TrimSpace(getenv("NOTES_MOT_DE_PASSE_EMPREINTE")),
		SecretTOTP:          strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(getenv("NOTES_TOTP_SECRET")), " ", "")),
		NiveauJournal:       valeur(getenv, "NOTES_JOURNAL", "info"),
		CleSecrete:          strings.TrimSpace(getenv("NOTES_CLE_SECRETE")),
	}
	var erreurs []error

	// La valeur n'est jamais recopiée dans le message d'erreur.
	if c.CleSecrete != "" && len(c.CleSecrete) < LongueurMinCleSecrete {
		erreurs = append(erreurs, fmt.Errorf("NOTES_CLE_SECRETE trop courte : %d caractères au moins "+
			"(générez-la avec « openssl rand -base64 48 »), ou laissez-la vide", LongueurMinCleSecrete))
	}

	if c.Utilisateur == "" && c.EmpreinteMotDePasse != "" {
		erreurs = append(erreurs, errors.New("NOTES_MOT_DE_PASSE_EMPREINTE est définie mais pas NOTES_UTILISATEUR : "+
			"définissez les deux, ou aucune des deux (le compte est alors créé depuis l'interface)"))
	}
	if c.Utilisateur != "" && c.EmpreinteMotDePasse == "" {
		erreurs = append(erreurs, errors.New("NOTES_UTILISATEUR est définie mais pas NOTES_MOT_DE_PASSE_EMPREINTE "+
			"(générez-la avec « notes hash-password ») : définissez les deux, ou aucune des deux "+
			"(le compte est alors créé depuis l'interface)"))
	}

	origine, err := normaliserOrigine(getenv("NOTES_ORIGINE_PUBLIQUE"))
	if err != nil {
		erreurs = append(erreurs, err)
	}
	c.OriginePublique = origine

	switch proxys := strings.TrimSpace(getenv("NOTES_PROXYS_CONFIANCE")); strings.ToLower(proxys) {
	case "":
		c.ProxysAuto = true
	case "aucun", "none":
	default:
		c.ProxysConfiance, err = lireProxys(proxys)
		if err != nil {
			erreurs = append(erreurs, err)
		}
	}

	c.SessionInactivite, err = lireDureeSession(getenv, "NOTES_SESSION_INACTIVITE", 7*24*time.Hour, true)
	if err != nil {
		erreurs = append(erreurs, err)
	}
	cleMax := "NOTES_SESSION_DUREE_MAX"
	if strings.TrimSpace(getenv(cleMax)) == "" && strings.TrimSpace(getenv("NOTES_SESSION_MAX")) != "" {
		cleMax = "NOTES_SESSION_MAX" // ancien nom, toujours accepté
	} else if strings.TrimSpace(getenv("NOTES_SESSION_MAX")) != "" {
		erreurs = append(erreurs, errors.New("NOTES_SESSION_MAX et NOTES_SESSION_DUREE_MAX sont toutes deux définies : "+
			"gardez seulement NOTES_SESSION_DUREE_MAX"))
	}
	c.SessionMax, err = lireDureeSession(getenv, cleMax, SessionDureeMaxDefaut, false)
	if err != nil {
		erreurs = append(erreurs, err)
	}
	inactiviteDefinie := strings.TrimSpace(getenv("NOTES_SESSION_INACTIVITE")) != ""
	if !inactiviteDefinie && c.SessionInactivite > c.SessionMax && c.SessionMax > 0 {
		c.SessionInactivite = c.SessionMax
	}
	if c.SessionInactivite > c.SessionMax && c.SessionMax > 0 {
		erreurs = append(erreurs, fmt.Errorf("NOTES_SESSION_INACTIVITE ne peut pas dépasser %s", cleMax))
	}

	c.TeleversementMaxMo = 20
	if v := strings.TrimSpace(getenv("NOTES_TELEVERSEMENT_MAX_MO")); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 1 || n > 1024 {
			erreurs = append(erreurs, fmt.Errorf("NOTES_TELEVERSEMENT_MAX_MO invalide (%q) : entier entre 1 et 1024 attendu", v))
		} else {
			c.TeleversementMaxMo = n
		}
	}

	c.DossierPiecesJointes = valeur(getenv, "NOTES_DOSSIER_PIECES_JOINTES", DossierPiecesJointesDefaut)
	if err := validerDossierRelatif(c.DossierPiecesJointes); err != nil {
		erreurs = append(erreurs, fmt.Errorf("NOTES_DOSSIER_PIECES_JOINTES invalide (%q) : %v "+
			"(chemin relatif au dossier des notes attendu, ex. « Pièces jointes » ou « Ressources/Images »)",
			c.DossierPiecesJointes, err))
	}

	c.SessionsPersistantes, err = lireBooleen(getenv, "NOTES_SESSIONS_PERSISTANTES", true)
	if err != nil {
		erreurs = append(erreurs, err)
	}
	c.Partage, err = lireBooleen(getenv, "NOTES_PARTAGE", true)
	if err != nil {
		erreurs = append(erreurs, err)
	}
	c.ConnecteurIA, err = lireBooleen(getenv, "NOTES_CONNECTEUR_IA", true)
	if err != nil {
		erreurs = append(erreurs, err)
	}

	c.SMTP, c.EmailRecuperation, err = lireSMTP(getenv)
	if err != nil {
		erreurs = append(erreurs, err)
	}

	switch c.NiveauJournal {
	case "debug", "info", "warn", "error":
	default:
		erreurs = append(erreurs, fmt.Errorf("NOTES_JOURNAL invalide (%q) : debug, info, warn ou error", c.NiveauJournal))
	}

	return c, errors.Join(erreurs...)
}

// variablesSMTP : variables de l'envoi d'e-mails (hors serveur).
var variablesSMTP = []string{"NOTES_SMTP_PORT", "NOTES_SMTP_SECURITE", "NOTES_SMTP_UTILISATEUR",
	"NOTES_SMTP_MOT_DE_PASSE", "NOTES_SMTP_EXPEDITEUR", "NOTES_EMAIL_RECUPERATION"}

// lireSMTP lit NOTES_SMTP_* et NOTES_EMAIL_RECUPERATION. Le mot de passe
// n'est jamais recopié dans un message d'erreur.
func lireSMTP(getenv func(string) string) (*courriel.Config, string, error) {
	serveur := strings.TrimSpace(getenv("NOTES_SMTP_SERVEUR"))
	if serveur == "" {
		for _, v := range variablesSMTP {
			if strings.TrimSpace(getenv(v)) != "" {
				return nil, "", fmt.Errorf("%s est définie mais pas NOTES_SMTP_SERVEUR", v)
			}
		}
		return nil, "", nil
	}
	c := courriel.Config{
		Serveur:     serveur,
		Securite:    valeur(getenv, "NOTES_SMTP_SECURITE", courriel.SecuriteStartTLS),
		Utilisateur: strings.TrimSpace(getenv("NOTES_SMTP_UTILISATEUR")),
		MotDePasse:  getenv("NOTES_SMTP_MOT_DE_PASSE"),
		Expediteur:  strings.TrimSpace(getenv("NOTES_SMTP_EXPEDITEUR")),
	}
	if c.Expediteur == "" {
		c.Expediteur = c.Utilisateur
	}
	switch strings.ToLower(c.Securite) {
	case courriel.SecuriteTLS:
		c.Port = 465
	case courriel.SecuriteAucune:
		c.Port = 25
	default:
		c.Port = 587
	}
	if v := strings.TrimSpace(getenv("NOTES_SMTP_PORT")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return nil, "", fmt.Errorf("NOTES_SMTP_PORT invalide (%q) : nombre attendu (465 ou 587 en général)", v)
		}
		c.Port = n
	}
	c, err := c.Valider()
	if err != nil {
		return nil, "", fmt.Errorf("configuration NOTES_SMTP_* invalide : %v", err)
	}
	adresse, err := courriel.ValiderAdresse(getenv("NOTES_EMAIL_RECUPERATION"))
	if err != nil {
		return nil, "", errors.New("NOTES_EMAIL_RECUPERATION absente ou invalide (adresse qui recevra les liens de récupération et les alertes)")
	}
	return &c, adresse, nil
}

// validerDossierRelatif applique au dossier des pièces jointes les règles
// d'un chemin créé par l'application (pas de « .. », de chemin absolu, de nom
// caché ni de caractère interdit dans les liens).
func validerDossierRelatif(d string) error {
	if err := fichiers.ValiderChemin(d); err != nil {
		return err
	}
	for _, comp := range strings.Split(d, "/") {
		if err := fichiers.ValiderNouveauNom(comp); err != nil {
			return err
		}
	}
	return nil
}

// CompteParEnvironnement : le compte est défini par NOTES_UTILISATEUR et
// NOTES_MOT_DE_PASSE_EMPREINTE (sinon : compte.json, créé depuis l'interface).
func (c Config) CompteParEnvironnement() bool {
	return c.Utilisateur != "" && c.EmpreinteMotDePasse != ""
}

// TOTPActif indique si la double authentification est activée.
func (c Config) TOTPActif() bool { return c.SecretTOTP != "" }

func valeur(getenv func(string) string, cle, defaut string) string {
	if v := strings.TrimSpace(getenv(cle)); v != "" {
		return v
	}
	return defaut
}

// SessionDureeMaxDefaut : valeur par défaut de NOTES_SESSION_DUREE_MAX.
const SessionDureeMaxDefaut = 30 * 24 * time.Hour

// sessionDureeLimite : durée maximale acceptée pour les réglages de session.
const sessionDureeLimite = 400 * 24 * time.Hour

// LireDureeSession lit une durée de session : un ou plusieurs nombres
// entiers suivis d'une unité, d (jours), h (heures) ou m (minutes), dans cet
// ordre (ex. « 30d », « 12h », « 1d12h », « 90m », « 720h »). Au moins 1
// minute, au plus 400 jours ; « 0 » n'est permis que si zeroPermis
// (désactivé).
func LireDureeSession(v string, zeroPermis bool) (time.Duration, error) {
	v = strings.ToLower(strings.TrimSpace(v))
	if v == "0" {
		if zeroPermis {
			return 0, nil
		}
		return 0, errors.New("0 n'est pas permis ici")
	}
	if v == "" {
		return 0, errors.New("valeur vide")
	}
	var total time.Duration
	unites := []struct {
		lettre byte
		valeur time.Duration
	}{{'d', 24 * time.Hour}, {'h', time.Hour}, {'m', time.Minute}}
	reste, prochaine := v, 0
	for reste != "" {
		i := 0
		for i < len(reste) && reste[i] >= '0' && reste[i] <= '9' {
			i++
		}
		if i == 0 || i > 6 || i == len(reste) {
			return 0, errors.New("nombre suivi de d, h ou m attendu")
		}
		n, _ := strconv.Atoi(reste[:i])
		j := prochaine
		for j < len(unites) && unites[j].lettre != reste[i] {
			j++
		}
		if j == len(unites) {
			return 0, errors.New("unités d, h puis m, chacune une fois au plus")
		}
		total += time.Duration(n) * unites[j].valeur
		if total > sessionDureeLimite {
			return 0, errors.New("400 jours au plus")
		}
		prochaine = j + 1
		reste = reste[i+1:]
	}
	if total < time.Minute {
		return 0, errors.New("au moins 1 minute")
	}
	return total, nil
}

func lireDureeSession(getenv func(string) string, cle string, defaut time.Duration, zeroPermis bool) (time.Duration, error) {
	v := strings.TrimSpace(getenv(cle))
	if v == "" {
		return defaut, nil
	}
	d, err := LireDureeSession(v, zeroPermis)
	if err != nil {
		aide := "ex. 30d, 12h, 90m"
		if zeroPermis {
			aide += " ; 0 = désactivé"
		}
		return 0, fmt.Errorf("%s invalide (%q) : %v (%s)", cle, v, err, aide)
	}
	return d, nil
}

// lireBooleen lit « 1 » ou « 0 » (vide : défaut).
func lireBooleen(getenv func(string) string, cle string, defaut bool) (bool, error) {
	switch v := strings.TrimSpace(getenv(cle)); v {
	case "":
		return defaut, nil
	case "1":
		return true, nil
	case "0":
		return false, nil
	default:
		return false, fmt.Errorf("%s invalide (%q) : 1 (activé) ou 0 (désactivé) attendu", cle, v)
	}
}

// normaliserOrigine valide une origine « schéma://hôte[:port] » sans chemin.
func normaliserOrigine(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", errors.New("NOTES_ORIGINE_PUBLIQUE est obligatoire (ex. https://notes.exemple.fr)")
	}
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return "", fmt.Errorf("NOTES_ORIGINE_PUBLIQUE invalide (%q) : attendu https://hôte[:port], sans chemin", v)
	}
	if u.Scheme == "http" && u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1" {
		return "", fmt.Errorf("NOTES_ORIGINE_PUBLIQUE (%q) doit être en https (http n'est accepté que pour localhost)", v)
	}
	hote := u.Host
	// Le navigateur n'envoie jamais le port par défaut dans l'en-tête Origin.
	if (u.Scheme == "https" && u.Port() == "443") || (u.Scheme == "http" && u.Port() == "80") {
		hote = u.Hostname()
		if strings.Contains(hote, ":") {
			hote = "[" + hote + "]"
		}
	}
	return strings.ToLower(u.Scheme + "://" + hote), nil
}

// lireProxys lit une liste d'adresses IP ou de réseaux CIDR séparés par des virgules.
func lireProxys(v string) ([]netip.Prefix, error) {
	var res []netip.Prefix
	for _, morceau := range strings.Split(v, ",") {
		morceau = strings.TrimSpace(morceau)
		if morceau == "" {
			continue
		}
		if strings.Contains(morceau, "/") {
			p, err := netip.ParsePrefix(morceau)
			if err != nil {
				return nil, fmt.Errorf("NOTES_PROXYS_CONFIANCE : réseau invalide %q", morceau)
			}
			res = append(res, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(morceau)
		if err != nil {
			return nil, fmt.Errorf("NOTES_PROXYS_CONFIANCE : adresse invalide %q", morceau)
		}
		a = a.Unmap()
		res = append(res, netip.PrefixFrom(a, a.BitLen()))
	}
	return res, nil
}

// PasserelleParDefaut extrait la passerelle de la route IPv4 par défaut d'un
// contenu au format /proc/net/route (adresses en hexadécimal petit-boutiste).
func PasserelleParDefaut(routes string) (netip.Addr, bool) {
	for _, ligne := range strings.Split(routes, "\n") {
		champs := strings.Fields(ligne)
		if len(champs) < 3 || champs[1] != "00000000" {
			continue
		}
		v, err := strconv.ParseUint(champs[2], 16, 32)
		if err != nil || v == 0 {
			continue
		}
		return netip.AddrFrom4([4]byte{byte(v), byte(v >> 8), byte(v >> 16), byte(v >> 24)}), true
	}
	return netip.Addr{}, false
}

// Getenv est un raccourci vers os.Getenv, pour l'appel en production.
var Getenv = os.Getenv
