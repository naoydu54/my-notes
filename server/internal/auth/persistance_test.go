package auth

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// stockageMemoire : stockage de test.
type stockageMemoire struct {
	mu        sync.Mutex
	donnees   []byte
	ecritures int
	echec     error
}

func (m *stockageMemoire) LireSessions() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return bytes.Clone(m.donnees), nil
}

func (m *stockageMemoire) EcrireSessions(b []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.echec != nil {
		return m.echec
	}
	m.donnees = bytes.Clone(b)
	m.ecritures++
	return nil
}

func (m *stockageMemoire) nb() int { m.mu.Lock(); defer m.mu.Unlock(); return m.ecritures }

func sessionsAvecHorloge(t0 *time.Time, mu *sync.Mutex) *Sessions {
	s := NouvellesSessions(time.Hour, 24*time.Hour)
	s.maintenant = func() time.Time { mu.Lock(); defer mu.Unlock(); return *t0 }
	return s
}

func TestSessionsPersistantes(t *testing.T) {
	var mu sync.Mutex
	t0 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	avancer := func(d time.Duration) { mu.Lock(); t0 = t0.Add(d); mu.Unlock() }
	cle := DeriverCle("sessions", "moi", "$argon2id$…", "", "")
	st := &stockageMemoire{}

	s := sessionsAvecHorloge(&t0, &mu)
	if n, err := s.Persister(st, "moi", cle, nil); n != 0 || err != nil {
		t.Fatalf("premier chargement : %d %v", n, err)
	}
	id, err := s.Creer("moi")
	if err != nil {
		t.Fatal(err)
	}
	id2, _ := s.Creer("moi")
	if st.nb() != 2 {
		t.Errorf("écritures à la création : %d", st.nb())
	}
	// Le fichier ne contient aucun identifiant en clair.
	if bytes.Contains(st.donnees, []byte(id)) || bytes.Contains(st.donnees, []byte(id2)) {
		t.Fatal("identifiant de session en clair dans le stockage")
	}
	if !bytes.Contains(st.donnees, []byte(`"compte":"`)) {
		t.Error("empreinte du compte absente")
	}

	// Activité : au plus une écriture toutes les 5 minutes, en arrière-plan.
	avancer(time.Minute)
	s.Valider(id)
	s.enCours.Wait()
	if st.nb() != 2 {
		t.Errorf("écriture d'activité trop tôt : %d", st.nb())
	}
	avancer(5 * time.Minute)
	s.Valider(id)
	s.enCours.Wait()
	if st.nb() != 3 {
		t.Errorf("écriture d'activité attendue : %d", st.nb())
	}

	// Déconnexion : écrite immédiatement.
	s.Supprimer(id2)
	if st.nb() != 4 {
		t.Errorf("écriture à la suppression : %d", st.nb())
	}
	s.Supprimer("inconnue")
	if st.nb() != 4 {
		t.Error("écriture inutile")
	}

	// Redémarrage : la session est rechargée, la supprimée non.
	s2 := sessionsAvecHorloge(&t0, &mu)
	if n, err := s2.Persister(st, "moi", cle, nil); n != 1 || err != nil {
		t.Fatalf("rechargement : %d %v", n, err)
	}
	if u, ok := s2.Valider(id); !ok || u != "moi" {
		t.Error("session non rechargée")
	}
	if _, ok := s2.Valider(id2); ok {
		t.Error("session supprimée rechargée")
	}

	// Sessions expirées écartées au chargement.
	avancer(2 * time.Hour)
	s3 := sessionsAvecHorloge(&t0, &mu)
	if n, _ := s3.Persister(st, "moi", cle, nil); n != 0 {
		t.Errorf("session expirée rechargée (%d)", n)
	}
}

func TestSessionsChangementDeMotDePasse(t *testing.T) {
	st := &stockageMemoire{}
	s := NouvellesSessions(time.Hour, 24*time.Hour)
	if _, err := s.Persister(st, "moi", DeriverCle("sessions", "moi", "ancienne", "", ""), nil); err != nil {
		t.Fatal(err)
	}
	id, _ := s.Creer("moi")

	for _, c := range []struct{ nom, u, mdp, totp string }{
		{"mot de passe", "moi", "nouvelle", ""},
		{"utilisateur", "lui", "ancienne", ""},
		{"TOTP", "moi", "ancienne", "SECRET"},
	} {
		st2 := &stockageMemoire{donnees: bytes.Clone(st.donnees)}
		s2 := NouvellesSessions(time.Hour, 24*time.Hour)
		if n, err := s2.Persister(st2, c.u, DeriverCle("sessions", c.u, c.mdp, c.totp, ""), nil); n != 0 || err != nil {
			t.Errorf("%s : %d %v", c.nom, n, err)
		}
		if _, ok := s2.Valider(id); ok {
			t.Errorf("%s : session conservée", c.nom)
		}
		if bytes.Contains(st2.donnees, []byte(`"empreinte"`)) {
			t.Errorf("%s : anciennes sessions encore dans le fichier", c.nom)
		}
	}
}

func TestSessionsStockageInvalideOuEnEchec(t *testing.T) {
	st := &stockageMemoire{donnees: []byte("pas du JSON")}
	s := NouvellesSessions(time.Hour, 24*time.Hour)
	var erreurs []error
	var mu sync.Mutex
	if _, err := s.Persister(st, "moi", []byte("c"), func(e error) { mu.Lock(); erreurs = append(erreurs, e); mu.Unlock() }); err == nil {
		t.Error("fichier invalide non signalé")
	}
	// La persistance reste active : la création remplace le contenu.
	if _, err := s.Creer("moi"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(st.donnees), `{"compte":"`) || !strings.Contains(string(st.donnees), `"utilisateur":"moi"`) {
		t.Errorf("contenu : %s", st.donnees)
	}
	// Échec d'écriture : la connexion fonctionne quand même, l'erreur est signalée.
	st.echec = errors.New("disque plein")
	id, err := s.Creer("moi")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Valider(id); !ok {
		t.Error("session refusée après un échec d'écriture")
	}
	if len(erreurs) != 1 {
		t.Errorf("erreurs signalées : %v", erreurs)
	}
}

func TestSessionsSansPersistance(t *testing.T) {
	s := NouvellesSessions(time.Hour, 24*time.Hour)
	id, _ := s.Creer("moi")
	s.Supprimer(id)
	s.Fermer() // sans stockage : rien
}

func TestLimiteurMemoireBorneeSousBalayage(t *testing.T) {
	l := NouveauLimiteur()
	debut := time.Now()
	for i := range 50000 {
		cle := CleLimitation(fmt.Sprintf("2001:db8:%x:%x::1", i>>16, i&0xffff))
		for range 5 {
			if bloque, _ := l.Bloque(cle); !bloque {
				l.Echec(cle)
			}
		}
	}
	duree := time.Since(debut)
	l.mu.Lock()
	n, m := len(l.parIP), cap(l.echecsRecents)
	l.mu.Unlock()
	if n > l.maxIP {
		t.Errorf("table des IP non bornée : %d entrées (max %d)", n, l.maxIP)
	}
	if m > 2*l.plafondGlobal {
		t.Errorf("échecs récents non bornés : capacité %d", m)
	}
	if duree > 5*time.Second {
		t.Errorf("balayage trop coûteux : %v", duree)
	}
	// La dernière IP reste bloquée ; le plafond global bloque la connexion.
	if ok, _ := l.Reserver("autre"); ok {
		t.Error("le plafond global devrait refuser pendant le balayage")
	}
}

func TestSessionsFichierForge(t *testing.T) {
	cle := DeriverCle("sessions", "moi", "empreinte", "", "")
	st := &stockageMemoire{}
	s := NouvellesSessions(time.Hour, 24*time.Hour)
	if _, err := s.Persister(st, "moi", cle, nil); err != nil {
		t.Fatal(err)
	}
	id, _ := s.Creer("moi")
	valide := string(st.donnees)

	// Quelqu'un qui écrit dans le volume ne connaît pas la clé : une empreinte
	// SHA-256 d'un identifiant de son choix ne donne pas de session.
	choisi := "identifiant-choisi-par-l-attaquant"
	h := sha256.Sum256([]byte(choisi))
	forge := strings.Replace(valide, `"sessions":[`, `"sessions":[{"empreinte":"`+hex.EncodeToString(h[:])+
		`","utilisateur":"moi","creee":"2026-12-15T10:00:00Z","vue":"2026-12-15T10:00:00Z"},`, 1)
	s2 := NouvellesSessions(time.Hour, 24*time.Hour)
	maintenant := time.Now()
	s2.maintenant = func() time.Time { return maintenant }
	if _, err := s2.Persister(&stockageMemoire{donnees: []byte(forge)}, "moi", cle, nil); err != nil {
		t.Fatal(err)
	}
	if _, ok := s2.Valider(choisi); ok {
		t.Error("session forgée acceptée")
	}
	if _, ok := s2.Valider(id); !ok {
		t.Error("session légitime perdue")
	}

	// Autre utilisateur, dates dans le futur : écartés.
	for nom, remplacer := range map[string][2]string{
		"utilisateur": {`"utilisateur":"moi"`, `"utilisateur":"lui"`},
		"futur":       {`"vue":"`, `"vue":"2999-01-01T00:00:00Z","x":"`},
	} {
		donnees := strings.Replace(valide, remplacer[0], remplacer[1], 1)
		s3 := NouvellesSessions(time.Hour, 24*time.Hour)
		if n, _ := s3.Persister(&stockageMemoire{donnees: []byte(donnees)}, "moi", cle, nil); n != 0 {
			t.Errorf("%s : session acceptée", nom)
		}
	}
}

func TestDeriverCle(t *testing.T) {
	a := DeriverCle("sessions", "moi", "h", "", "")
	if bytes.Equal(a, DeriverCle("partages", "moi", "h", "", "")) {
		t.Error("même clé pour deux usages")
	}
	if bytes.Equal(a, DeriverCle("sessions", "moi", "h2", "", "")) || bytes.Equal(a, DeriverCle("sessions", "moi", "h", "T", "")) ||
		bytes.Equal(DeriverCle("sessions", "ab", "c", "", ""), DeriverCle("sessions", "a", "bc", "", "")) {
		t.Error("clé indépendante d'un secret")
	}
	if !bytes.Equal(a, DeriverCle("sessions", "moi", "h", "", "")) || len(a) != 32 {
		t.Error("dérivation non déterministe")
	}
}

// NOTES_CLE_SECRETE : absente, la clé est celle des versions précédentes
// (vecteur figé) ; présente, elle change toutes les clés.
func TestDeriverCleAvecCleSecrete(t *testing.T) {
	const emp = "$argon2id$v=19$m=65536,t=3,p=4$c2Vs$aGFzaA"
	sans := DeriverCle("sessions", "moi", emp, "JBSWY3DPEHPK3PXP", "")
	if hex.EncodeToString(sans) != "e0691eb19fecff2a407447dd67b436e75d3b78b7108524e3ee26ea04595bd4b1" {
		t.Error("sans clé secrète, la dérivation a changé : sessions, partages et clés existants seraient invalidés")
	}
	secret := strings.Repeat("s", 48)
	avec := DeriverCle("sessions", "moi", emp, "JBSWY3DPEHPK3PXP", secret)
	if bytes.Equal(sans, avec) || len(avec) != 32 {
		t.Error("la clé secrète ne change pas la clé dérivée")
	}
	if bytes.Equal(avec, DeriverCle("sessions", "moi", emp, "JBSWY3DPEHPK3PXP", secret+"x")) {
		t.Error("changer la clé secrète ne change pas la clé dérivée")
	}
	if bytes.Equal(avec, DeriverCle("partages", "moi", emp, "JBSWY3DPEHPK3PXP", secret)) {
		t.Error("même clé pour deux usages")
	}
	// Pas d'ambiguïté entre le secret TOTP et la clé secrète.
	if bytes.Equal(DeriverCle("sessions", "moi", emp, "AB", ""), DeriverCle("sessions", "moi", emp, "A", "B")) {
		t.Error("dérivation ambiguë")
	}
}
