package main

import (
	"strings"
	"testing"
	"time"

	"notes-app/server/internal/config"
)

// Recette 5 : l'aide du binaire annonçait « défaut 0 = désactivée » pour
// NOTES_SESSION_INACTIVITE alors que la valeur par défaut est 7 jours.
// Les valeurs par défaut annoncées doivent être celles de config.Charger.
func TestAideValeursParDefaut(t *testing.T) {
	env := map[string]string{
		"NOTES_UTILISATEUR":            "u",
		"NOTES_MOT_DE_PASSE_EMPREINTE": "x",
		"NOTES_ORIGINE_PUBLIQUE":       "https://notes.exemple.fr",
	}
	c, err := config.Charger(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	if c.SessionInactivite != 7*24*time.Hour || c.SessionMax != 30*24*time.Hour {
		t.Fatalf("valeurs par défaut inattendues : %v %v", c.SessionInactivite, c.SessionMax)
	}
	bloc := func(nom string) string {
		i := strings.Index(aide, "  "+nom+" ")
		if i < 0 {
			t.Fatalf("%s absent de l'aide", nom)
		}
		reste := aide[i+len(nom)+3:]
		if j := strings.Index(reste, "\n  NOTES_"); j >= 0 {
			reste = reste[:j]
		}
		return reste
	}
	if b := bloc("NOTES_SESSION_INACTIVITE"); !strings.Contains(b, "défaut 7d") || strings.Contains(b, "défaut 0") {
		t.Errorf("aide de NOTES_SESSION_INACTIVITE incohérente : %q", b)
	}
	if b := bloc("NOTES_SESSION_DUREE_MAX"); !strings.Contains(b, "défaut 30d") {
		t.Errorf("aide de NOTES_SESSION_DUREE_MAX incohérente : %q", b)
	}
	for _, v := range []string{"NOTES_ADRESSE", "NOTES_DOSSIER", "NOTES_JOURNAL", "NOTES_PARTAGE",
		"NOTES_CONNECTEUR_IA", "NOTES_SESSIONS_PERSISTANTES", "NOTES_TELEVERSEMENT_MAX_MO",
		"NOTES_DOSSIER_PIECES_JOINTES", "NOTES_CLE_SECRETE", "NOTES_PROXYS_CONFIANCE", "NOTES_TOTP_SECRET",
		"NOTES_SMTP_SERVEUR", "NOTES_SMTP_PORT", "NOTES_SMTP_SECURITE", "NOTES_SMTP_UTILISATEUR",
		"NOTES_SMTP_MOT_DE_PASSE", "NOTES_SMTP_EXPEDITEUR", "NOTES_EMAIL_RECUPERATION"} {
		bloc(v)
	}
	// Compte : les deux variables sont facultatives (créé depuis l'interface sinon).
	for _, v := range []string{"NOTES_UTILISATEUR", "NOTES_MOT_DE_PASSE_EMPREINTE"} {
		if b := bloc(v); strings.Contains(b, "obligatoire") || !strings.Contains(b, "facultatif") {
			t.Errorf("aide de %s : facultative attendue : %q", v, b)
		}
	}
	if b := bloc("NOTES_ORIGINE_PUBLIQUE"); !strings.Contains(b, "obligatoire") {
		t.Errorf("NOTES_ORIGINE_PUBLIQUE reste obligatoire : %q", b)
	}
	// Plus de code d'installation : compte créé directement dans l'interface.
	if strings.Contains(aide, "code d'installation") || !strings.Contains(aide, "Aucun compte : ouvrez l'application pour le créer") {
		t.Error("l'aide doit expliquer la création du compte sans code d'installation")
	}
	for _, v := range []string{"PUID", "PGID", "PGROUPES"} {
		if !strings.Contains(aide, v) {
			t.Errorf("%s absent de l'aide", v)
		}
	}
	delete(env, "NOTES_UTILISATEUR")
	delete(env, "NOTES_MOT_DE_PASSE_EMPREINTE")
	if _, err := config.Charger(func(k string) string { return env[k] }); err != nil {
		t.Errorf("sans compte par variables : %v", err)
	}
	// Valeurs par défaut annoncées pour le port SMTP.
	env["NOTES_SMTP_SERVEUR"] = "smtp.exemple.fr"
	env["NOTES_EMAIL_RECUPERATION"] = "moi@exemple.fr"
	env["NOTES_SMTP_EXPEDITEUR"] = "notes@exemple.fr"
	c, err = config.Charger(func(k string) string { return env[k] })
	if err != nil || c.SMTP.Port != 587 || c.SMTP.Securite != "starttls" {
		t.Errorf("défauts SMTP : %+v %v", c.SMTP, err)
	}
	if b := bloc("NOTES_SMTP_PORT"); !strings.Contains(b, "défaut 587") {
		t.Errorf("aide de NOTES_SMTP_PORT : %q", b)
	}
}
