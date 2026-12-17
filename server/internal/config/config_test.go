package config

import (
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func base() map[string]string {
	return map[string]string{
		"NOTES_UTILISATEUR":            "moi",
		"NOTES_MOT_DE_PASSE_EMPREINTE": "$argon2id$v=19$m=65536,t=2,p=1$c2Vs$ZW1wcmVpbnRl",
		"NOTES_ORIGINE_PUBLIQUE":       "https://Notes.Exemple.fr/",
	}
}

func TestValeursParDefaut(t *testing.T) {
	c, err := Charger(env(base()))
	if err != nil {
		t.Fatal(err)
	}
	if c.Adresse != ":8080" || c.DossierNotes != "/data/notes" {
		t.Errorf("défauts inattendus : %+v", c)
	}
	if c.OriginePublique != "https://notes.exemple.fr" {
		t.Errorf("origine = %q", c.OriginePublique)
	}
	if c.SessionInactivite != 7*24*time.Hour || c.SessionMax != 720*time.Hour {
		t.Errorf("durées = %v / %v", c.SessionInactivite, c.SessionMax)
	}
	if c.TOTPActif() {
		t.Error("le TOTP doit être désactivé par défaut")
	}
	if len(c.ProxysConfiance) != 0 {
		t.Error("aucun proxy de confiance par défaut")
	}
	if !c.SessionsPersistantes || !c.Partage || !c.ConnecteurIA {
		t.Error("sessions persistantes et partage activés par défaut")
	}
}

func TestDesactivations(t *testing.T) {
	m := base()
	m["NOTES_SESSIONS_PERSISTANTES"] = "0"
	m["NOTES_PARTAGE"] = " 0 "
	m["NOTES_CONNECTEUR_IA"] = "0"
	c, err := Charger(env(m))
	if err != nil {
		t.Fatal(err)
	}
	if c.SessionsPersistantes || c.Partage || c.ConnecteurIA {
		t.Errorf("désactivation ignorée : %+v", c)
	}
}

func TestErreurs(t *testing.T) {
	cas := []struct {
		nom, cle, val, attendu string
	}{
		{"utilisateur manquant", "NOTES_UTILISATEUR", "", "NOTES_UTILISATEUR"},
		{"empreinte manquante", "NOTES_MOT_DE_PASSE_EMPREINTE", "", "NOTES_MOT_DE_PASSE_EMPREINTE"},
		{"origine manquante", "NOTES_ORIGINE_PUBLIQUE", "", "NOTES_ORIGINE_PUBLIQUE"},
		{"origine avec chemin", "NOTES_ORIGINE_PUBLIQUE", "https://a.fr/notes", "sans chemin"},
		{"origine http distante", "NOTES_ORIGINE_PUBLIQUE", "http://a.fr", "https"},
		{"proxy invalide", "NOTES_PROXYS_CONFIANCE", "pas-une-ip", "NOTES_PROXYS_CONFIANCE"},
		{"durée invalide", "NOTES_SESSION_INACTIVITE", "7j", "NOTES_SESSION_INACTIVITE"},
		{"inactivité > max", "NOTES_SESSION_INACTIVITE", "1000h", "dépasser"},
		{"inactivité trop courte", "NOTES_SESSION_INACTIVITE", "30s", "NOTES_SESSION_INACTIVITE"},
		{"durée max nulle", "NOTES_SESSION_DUREE_MAX", "0", "NOTES_SESSION_DUREE_MAX"},
		{"durée max négative", "NOTES_SESSION_DUREE_MAX", "-5d", "NOTES_SESSION_DUREE_MAX"},
		{"durée max sans unité", "NOTES_SESSION_DUREE_MAX", "30", "NOTES_SESSION_DUREE_MAX"},
		{"durée max trop longue", "NOTES_SESSION_DUREE_MAX", "401d", "400 jours"},
		{"ancien nom invalide", "NOTES_SESSION_MAX", "beaucoup", "NOTES_SESSION_MAX"},
		{"taille invalide", "NOTES_TELEVERSEMENT_MAX_MO", "0", "NOTES_TELEVERSEMENT_MAX_MO"},
		{"journal invalide", "NOTES_JOURNAL", "bavard", "NOTES_JOURNAL"},
		{"sessions persistantes invalide", "NOTES_SESSIONS_PERSISTANTES", "oui", "NOTES_SESSIONS_PERSISTANTES"},
		{"partage invalide", "NOTES_PARTAGE", "true", "NOTES_PARTAGE"},
		{"connecteur IA invalide", "NOTES_CONNECTEUR_IA", "oui", "NOTES_CONNECTEUR_IA"},
	}
	for _, tc := range cas {
		t.Run(tc.nom, func(t *testing.T) {
			m := base()
			m[tc.cle] = tc.val
			_, err := Charger(env(m))
			if err == nil || !strings.Contains(err.Error(), tc.attendu) {
				t.Fatalf("erreur attendue contenant %q, obtenu %v", tc.attendu, err)
			}
		})
	}
}

func TestProxysEtLocalhost(t *testing.T) {
	m := base()
	m["NOTES_PROXYS_CONFIANCE"] = "172.17.0.1, 10.0.0.0/8 ,::1"
	m["NOTES_ORIGINE_PUBLIQUE"] = "http://localhost:8080"
	m["NOTES_TOTP_SECRET"] = "jbsw y3dp"
	c, err := Charger(env(m))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.ProxysConfiance) != 3 || c.ProxysConfiance[0].String() != "172.17.0.1/32" {
		t.Errorf("proxys = %v", c.ProxysConfiance)
	}
	if c.SecretTOTP != "JBSWY3DP" || !c.TOTPActif() {
		t.Errorf("secret TOTP = %q", c.SecretTOTP)
	}
}

func TestOriginePortParDefautRetire(t *testing.T) {
	cas := map[string]string{
		"https://Notes.Exemple.fr:443/": "https://notes.exemple.fr",
		"https://notes.exemple.fr:8443": "https://notes.exemple.fr:8443",
		"http://localhost:80":           "http://localhost",
	}
	for e, attendu := range cas {
		g, err := normaliserOrigine(e)
		if err != nil || g != attendu {
			t.Errorf("normaliserOrigine(%q) = %q, %v ; attendu %q", e, g, err, attendu)
		}
	}
}

func TestDossierPiecesJointes(t *testing.T) {
	c, err := Charger(env(base()))
	if err != nil || c.DossierPiecesJointes != "Pièces jointes" {
		t.Fatalf("défaut : %q %v", c.DossierPiecesJointes, err)
	}
	for _, v := range []string{"Ressources/Images", "Médias (2026)", " Pièces jointes "} {
		m := base()
		m["NOTES_DOSSIER_PIECES_JOINTES"] = v
		c, err := Charger(env(m))
		if err != nil || c.DossierPiecesJointes != strings.TrimSpace(v) {
			t.Errorf("%q : %q %v", v, c.DossierPiecesJointes, err)
		}
	}
	for _, v := range []string{"../dehors", "/data/notes/pj", ".trash", "a/../b", "a//b", "pj/", `a\b`, "Images#1", "[pj]", "a/.cache"} {
		m := base()
		m["NOTES_DOSSIER_PIECES_JOINTES"] = v
		if _, err := Charger(env(m)); err == nil || !strings.Contains(err.Error(), "NOTES_DOSSIER_PIECES_JOINTES") {
			t.Errorf("%q accepté : %v", v, err)
		}
	}
}

func TestCleSecrete(t *testing.T) {
	c, err := Charger(env(base()))
	if err != nil || c.CleSecrete != "" {
		t.Fatalf("sans NOTES_CLE_SECRETE : %q %v", c.CleSecrete, err)
	}
	m := base()
	courte := "trop-courte-" + strings.Repeat("x", 19) // 31 caractères
	m["NOTES_CLE_SECRETE"] = courte
	_, err = Charger(env(m))
	if err == nil || !strings.Contains(err.Error(), "NOTES_CLE_SECRETE") {
		t.Fatalf("clé de 31 caractères acceptée : %v", err)
	}
	if strings.Contains(err.Error(), courte) {
		t.Error("la valeur de la clé secrète figure dans le message d'erreur")
	}
	m["NOTES_CLE_SECRETE"] = "  " + strings.Repeat("k", 32) + " "
	c, err = Charger(env(m))
	if err != nil || c.CleSecrete != strings.Repeat("k", 32) {
		t.Fatalf("clé de 32 caractères : %q %v", c.CleSecrete, err)
	}
}

func TestLireDureeSession(t *testing.T) {
	cas := []struct {
		v      string
		zero   bool
		duree  time.Duration
		valide bool
	}{
		{"30d", false, 30 * 24 * time.Hour, true},
		{"12h", false, 12 * time.Hour, true},
		{"90m", false, 90 * time.Minute, true},
		{"1d12h", false, 36 * time.Hour, true},
		{"1d2h3m", false, 26*time.Hour + 3*time.Minute, true},
		{"720h", false, 720 * time.Hour, true},
		{" 7D ", false, 7 * 24 * time.Hour, true},
		{"1m", true, time.Minute, true},
		{"0", true, 0, true},
		{"0", false, 0, false},
		{"0m", true, 0, false},
		{"", true, 0, false},
		{"7j", false, 0, false},
		{"12", false, 0, false},
		{"h", false, 0, false},
		{"12h1d", false, 0, false}, // ordre d, h, m
		{"1h1h", false, 0, false},
		{"1.5h", false, 0, false},
		{"-1h", false, 0, false},
		{"30s", false, 0, false},
		{"401d", false, 0, false},
		{"9999999d", false, 0, false},
	}
	for _, c := range cas {
		d, err := LireDureeSession(c.v, c.zero)
		if (err == nil) != c.valide || (c.valide && d != c.duree) {
			t.Errorf("%q (zéro permis %v) : %v, %v ; attendu %v, valide %v", c.v, c.zero, d, err, c.duree, c.valide)
		}
	}
}

func TestDureesSession(t *testing.T) {
	cas := []struct {
		nom             string
		env             map[string]string
		inactivite, max time.Duration
		erreur          string
	}{
		{"jours", map[string]string{"NOTES_SESSION_DUREE_MAX": "7d", "NOTES_SESSION_INACTIVITE": "12h"}, 12 * time.Hour, 7 * 24 * time.Hour, ""},
		{"inactivité désactivée", map[string]string{"NOTES_SESSION_INACTIVITE": "0"}, 0, 720 * time.Hour, ""},
		{"ancien nom", map[string]string{"NOTES_SESSION_MAX": "48h"}, 48 * time.Hour, 48 * time.Hour, ""},
		{"défaut 7 jours", map[string]string{}, 7 * 24 * time.Hour, 720 * time.Hour, ""},
		{"deux noms", map[string]string{"NOTES_SESSION_MAX": "48h", "NOTES_SESSION_DUREE_MAX": "2d"}, 0, 0, "toutes deux"},
		{"inactivité égale au max", map[string]string{"NOTES_SESSION_DUREE_MAX": "1d", "NOTES_SESSION_INACTIVITE": "24h"}, 24 * time.Hour, 24 * time.Hour, ""},
		{"inactivité > max (ancien nom)", map[string]string{"NOTES_SESSION_MAX": "1d", "NOTES_SESSION_INACTIVITE": "2d"}, 0, 0, "NOTES_SESSION_MAX"},
	}
	for _, tc := range cas {
		t.Run(tc.nom, func(t *testing.T) {
			m := base()
			for k, v := range tc.env {
				m[k] = v
			}
			c, err := Charger(env(m))
			if tc.erreur != "" {
				if err == nil || !strings.Contains(err.Error(), tc.erreur) {
					t.Fatalf("erreur attendue contenant %q, obtenu %v", tc.erreur, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if c.SessionInactivite != tc.inactivite || c.SessionMax != tc.max {
				t.Errorf("durées = %v / %v", c.SessionInactivite, c.SessionMax)
			}
		})
	}
}

func TestPasserelleParDefaut(t *testing.T) {
	routes := "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\n" +
		"eth0\t00000000\t0100A8C0\t0003\t0\t0\t0\t00000000\n" +
		"eth0\t0000A8C0\t00000000\t0001\t0\t0\t0\t00FFFFFF\n"
	gw, ok := PasserelleParDefaut(routes)
	if !ok || gw.String() != "192.168.0.1" {
		t.Fatalf("obtenu %v %v", gw, ok)
	}
	if _, ok := PasserelleParDefaut("Iface\tDestination\tGateway\n"); ok {
		t.Fatal("aucune route par défaut attendue")
	}
}

func TestProxysAuto(t *testing.T) {
	for v, auto := range map[string]bool{"": true, "aucun": false, "10.0.0.1": false} {
		m := base()
		m["NOTES_PROXYS_CONFIANCE"] = v
		c, err := Charger(env(m))
		if err != nil {
			t.Fatalf("%q : %v", v, err)
		}
		if c.ProxysAuto != auto {
			t.Errorf("%q : ProxysAuto = %v", v, c.ProxysAuto)
		}
	}
}

func TestCompteSansVariables(t *testing.T) {
	m := base()
	if c, err := Charger(env(m)); err != nil || !c.CompteParEnvironnement() {
		t.Fatalf("compte par variables attendu : %v", err)
	}
	delete(m, "NOTES_UTILISATEUR")
	delete(m, "NOTES_MOT_DE_PASSE_EMPREINTE")
	c, err := Charger(env(m))
	if err != nil {
		t.Fatalf("les deux absentes doivent être acceptées : %v", err)
	}
	if c.CompteParEnvironnement() {
		t.Error("compte.json attendu")
	}
	// L'origine publique reste obligatoire.
	delete(m, "NOTES_ORIGINE_PUBLIQUE")
	if _, err := Charger(env(m)); err == nil || !strings.Contains(err.Error(), "NOTES_ORIGINE_PUBLIQUE") {
		t.Fatalf("origine obligatoire : %v", err)
	}
	// Une seule des deux : erreur claire.
	for _, cle := range []string{"NOTES_UTILISATEUR", "NOTES_MOT_DE_PASSE_EMPREINTE"} {
		m := base()
		m[cle] = ""
		if _, err := Charger(env(m)); err == nil || !strings.Contains(err.Error(), "aucune des deux") {
			t.Errorf("%s seule absente : erreur claire attendue, obtenu %v", cle, err)
		}
	}
}

func TestSMTP(t *testing.T) {
	m := base()
	c, err := Charger(env(m))
	if err != nil || c.SMTP != nil {
		t.Fatalf("SMTP non défini par défaut : %v", err)
	}
	m["NOTES_SMTP_SERVEUR"] = "smtp.exemple.fr"
	m["NOTES_SMTP_UTILISATEUR"] = "moi@exemple.fr"
	m["NOTES_SMTP_MOT_DE_PASSE"] = "secret-tres-secret"
	m["NOTES_EMAIL_RECUPERATION"] = "moi@exemple.fr"
	c, err = Charger(env(m))
	if err != nil || c.SMTP == nil || c.SMTP.Port != 587 || c.SMTP.Securite != "starttls" || c.SMTP.Expediteur != "moi@exemple.fr" {
		t.Fatalf("%+v %v", c.SMTP, err)
	}
	m["NOTES_SMTP_SECURITE"] = "tls"
	if c, _ = Charger(env(m)); c.SMTP.Port != 465 {
		t.Errorf("port TLS par défaut : %d", c.SMTP.Port)
	}
	for cle, val := range map[string]string{"NOTES_SMTP_SECURITE": "ssl", "NOTES_SMTP_PORT": "abc", "NOTES_EMAIL_RECUPERATION": ""} {
		m2 := maps(m)
		m2[cle] = val
		_, err := Charger(env(m2))
		if err == nil || strings.Contains(err.Error(), "secret-tres-secret") {
			t.Errorf("%s=%q : %v", cle, val, err)
		}
	}
	m3 := base()
	m3["NOTES_SMTP_PORT"] = "587"
	if _, err := Charger(env(m3)); err == nil || !strings.Contains(err.Error(), "NOTES_SMTP_SERVEUR") {
		t.Errorf("serveur manquant : %v", err)
	}
}

func maps(m map[string]string) map[string]string {
	r := map[string]string{}
	for k, v := range m {
		r[k] = v
	}
	return r
}
