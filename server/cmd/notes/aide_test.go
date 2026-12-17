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
		"NOTES_DOSSIER_PIECES_JOINTES", "NOTES_CLE_SECRETE", "NOTES_PROXYS_CONFIANCE", "NOTES_TOTP_SECRET"} {
		bloc(v)
	}
}
