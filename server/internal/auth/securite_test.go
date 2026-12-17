package auth

import (
	"bytes"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"
)

// fichierMemoire : StockageFichier de test.
type fichierMemoire struct {
	mu        sync.Mutex
	donnees   []byte
	ecritures int
}

func (f *fichierMemoire) Lire() ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return bytes.Clone(f.donnees), nil
}

func (f *fichierMemoire) Ecrire(b []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.donnees = bytes.Clone(b)
	f.ecritures++
	return nil
}

func (f *fichierMemoire) nb() int { f.mu.Lock(); defer f.mu.Unlock(); return f.ecritures }

func TestDecrireAppareil(t *testing.T) {
	cas := []struct{ ua, systeme, navigateur string }{
		{"Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1", "iPhone", "Safari"},
		{"Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148", "iPhone", "Safari"},
		{"Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/131.0 Mobile/15E148 Safari/604.1", "iPhone", "Chrome"},
		{"Mozilla/5.0 (iPad; CPU OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) FxiOS/120.0 Mobile/15E148 Safari/605.1.15", "iPad", "Firefox"},
		{"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36", "Windows", "Chrome"},
		{"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 Edg/131.0.0.0", "Windows", "Edge"},
		{"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Safari/605.1.15", "Mac", "Safari"},
		{"Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0", "Linux", "Firefox"},
		{"Mozilla/5.0 (Linux; Android 14; SM-S918B) AppleWebKit/537.36 (KHTML, like Gecko) SamsungBrowser/25.0 Chrome/121.0.0.0 Mobile Safari/537.36", "Android", "Samsung Internet"},
		{"Mozilla/5.0 (Linux; Android 14) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36 OPR/80.0", "Android", "Opera"},
		{"Mozilla/5.0 (X11; CrOS x86_64 14541.0.0) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36", "ChromeOS", "Chrome"},
		{"curl/8.11.1", "", "curl"},
		{"", "", ""},
		{"<script>alert(1)</script>", "", ""},
		{strings.Repeat("x", 600) + "iPhone Safari/1", "", ""}, // au-delà des 512 premiers octets : ignoré
	}
	for _, c := range cas {
		s, n := DecrireAppareil(c.ua)
		if s != c.systeme || n != c.navigateur {
			t.Errorf("%.60q : %q · %q, attendu %q · %q", c.ua, s, n, c.systeme, c.navigateur)
		}
	}
}

func TestMasquerIP(t *testing.T) {
	cas := []struct{ ip, attendu string }{
		{"203.0.113.57", "203.0.113.x"},
		{"10.0.0.1", "10.0.0.x"},
		{"::ffff:192.0.2.9", "192.0.2.x"},
		{"2001:db8:1234:5678::1", "2001:db8:1234::/48"},
		{"fe80::1%eth0", "fe80::/48"},
		{"pas une ip", ""},
		{"", ""},
	}
	for _, c := range cas {
		if got := MasquerIP(c.ip); got != c.attendu {
			t.Errorf("%q : %q, attendu %q", c.ip, got, c.attendu)
		}
	}
}

func TestSessionsListeEtSuppression(t *testing.T) {
	var mu sync.Mutex
	t0 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	s := sessionsAvecHorloge(&t0, &mu)
	st := &stockageMemoire{}
	if _, err := s.Persister(st, "moi", DeriverCle("sessions", "moi", "e", "", ""), nil); err != nil {
		t.Fatal(err)
	}
	a, _ := s.CreerAvec("moi", Client{Systeme: "iPhone", Navigateur: "Safari", IP: "203.0.113.x"})
	mu.Lock()
	t0 = t0.Add(time.Minute)
	mu.Unlock()
	b, _ := s.CreerAvec("moi", Client{Systeme: "Windows", Navigateur: "Chrome\x00", IP: "198.51.100.x"})
	c, _ := s.Creer("moi")

	liste := s.Lister(a)
	if len(liste) != 3 {
		t.Fatalf("liste : %+v", liste)
	}
	courantes, ids := 0, map[string]bool{}
	for _, se := range liste {
		ids[se.ID] = true
		if se.Courante {
			courantes++
			if se.Systeme != "iPhone" || se.Navigateur != "Safari" || se.IP != "203.0.113.x" {
				t.Errorf("session courante : %+v", se)
			}
		}
		if se.Navigateur == "Chrome\x00" {
			t.Error("caractère de contrôle conservé")
		}
		// L'identifiant public ne révèle ni le jeton ni son empreinte.
		for _, jeton := range []string{a, b, c} {
			emp := s.empreinteID(jeton)
			if strings.Contains(jeton, se.ID) || strings.Contains(hexa(emp[:]), strings.ToLower(se.ID)) {
				t.Errorf("identifiant public lié au jeton : %q", se.ID)
			}
		}
		if !idPublicValide(se.ID) {
			t.Errorf("identifiant public invalide : %q", se.ID)
		}
	}
	if courantes != 1 || len(ids) != 3 {
		t.Fatalf("courantes = %d, ids = %v", courantes, ids)
	}
	// La réponse JSON ne contient aucun jeton ni empreinte.
	brut, _ := json.Marshal(liste)
	for _, jeton := range []string{a, b, c} {
		emp := s.empreinteID(jeton)
		if bytes.Contains(brut, []byte(jeton)) || bytes.Contains(brut, []byte(hexa(emp[:]))) {
			t.Error("jeton ou empreinte dans la liste")
		}
	}

	// Suppression d'une autre session par son identifiant public.
	idB := ""
	for _, se := range s.Lister(b) {
		if se.Courante {
			idB = se.ID
		}
	}
	avant := st.nb()
	if trouvee, courante := s.SupprimerParID(idB, a); !trouvee || courante {
		t.Fatalf("suppression : %v %v", trouvee, courante)
	}
	if st.nb() != avant+1 {
		t.Error("suppression non enregistrée tout de suite")
	}
	if _, ok := s.Valider(b); ok {
		t.Error("session supprimée encore valide")
	}
	if trouvee, _ := s.SupprimerParID(idB, a); trouvee {
		t.Error("deuxième suppression : trouvée")
	}
	for _, mauvais := range []string{"", "x", a, strings.Repeat("A", 22)} {
		if trouvee, _ := s.SupprimerParID(mauvais, a); trouvee {
			t.Errorf("identifiant %q accepté", mauvais)
		}
	}

	// Toutes les autres.
	if n := s.SupprimerAutres(a); n != 1 {
		t.Errorf("autres supprimées : %d", n)
	}
	if _, ok := s.Valider(a); !ok {
		t.Error("la session courante doit rester")
	}
	if _, ok := s.Valider(c); ok {
		t.Error("autre session encore valide")
	}
	if n := s.SupprimerAutres(""); n != 0 {
		t.Error("sans session courante : rien ne doit être supprimé")
	}
	// Supprimer la session courante par son identifiant.
	idA, _ := s.IDPublic(a)
	if trouvee, courante := s.SupprimerParID(idA, a); !trouvee || !courante {
		t.Errorf("suppression de la courante : %v %v", trouvee, courante)
	}
}

func hexa(b []byte) string {
	const h = "0123456789abcdef"
	out := make([]byte, 0, 2*len(b))
	for _, x := range b {
		out = append(out, h[x>>4], h[x&15])
	}
	return string(out)
}

// Migration : un fichier de sessions sans les nouveaux champs reste valide ;
// chaque session reçoit un identifiant public stable (enregistré aussitôt).
func TestSessionsMigrationAncienFormat(t *testing.T) {
	var mu sync.Mutex
	t0 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	cle := DeriverCle("sessions", "moi", "e", "", "")
	st := &stockageMemoire{}
	s := sessionsAvecHorloge(&t0, &mu)
	if _, err := s.Persister(st, "moi", cle, nil); err != nil {
		t.Fatal(err)
	}
	id, _ := s.Creer("moi")
	// Ancien format : on retire les nouveaux champs du fichier.
	var etat map[string]any
	_ = json.Unmarshal(st.donnees, &etat)
	for _, se := range etat["sessions"].([]any) {
		m := se.(map[string]any)
		for _, k := range []string{"id", "systeme", "navigateur", "ip"} {
			delete(m, k)
		}
	}
	st.donnees, _ = json.Marshal(etat)
	if bytes.Contains(st.donnees, []byte(`"id"`)) {
		t.Fatal("préparation du test")
	}

	s2 := sessionsAvecHorloge(&t0, &mu)
	n, err := s2.Persister(st, "moi", cle, nil)
	if err != nil || n != 1 {
		t.Fatalf("rechargement : %d %v", n, err)
	}
	if _, ok := s2.Valider(id); !ok {
		t.Fatal("ancienne session refusée")
	}
	l := s2.Lister(id)
	if len(l) != 1 || !idPublicValide(l[0].ID) || l[0].Systeme != "" || l[0].IP != "" || !l[0].Courante {
		t.Fatalf("liste : %+v", l)
	}
	// Identifiant enregistré : le même après un nouveau redémarrage.
	s3 := sessionsAvecHorloge(&t0, &mu)
	if _, err := s3.Persister(st, "moi", cle, nil); err != nil {
		t.Fatal(err)
	}
	if l3 := s3.Lister(id); len(l3) != 1 || l3[0].ID != l[0].ID {
		t.Errorf("identifiant public non stable : %+v / %+v", l3, l)
	}
}

func TestSessionsInactiviteEtDureeMax(t *testing.T) {
	cas := []struct {
		nom             string
		inactivite, max time.Duration
		pas             []time.Duration // avancées successives, avec validation entre chaque
		valideALaFin    bool
	}{
		{"inactivité désactivée", 0, 30 * 24 * time.Hour, []time.Duration{10 * 24 * time.Hour}, true},
		{"inactivité désactivée, durée max dépassée", 0, 30 * 24 * time.Hour, []time.Duration{29 * 24 * time.Hour, 2 * 24 * time.Hour}, false},
		{"inactivité dépassée", time.Hour, 24 * time.Hour, []time.Duration{61 * time.Minute}, false},
		{"activité régulière", time.Hour, 24 * time.Hour, []time.Duration{50 * time.Minute, 50 * time.Minute, 50 * time.Minute}, true},
		{"activité régulière mais durée max", time.Hour, 2 * time.Hour, []time.Duration{50 * time.Minute, 50 * time.Minute, 50 * time.Minute}, false},
		{"une minute", time.Minute, time.Hour, []time.Duration{61 * time.Second}, false},
	}
	for _, c := range cas {
		t.Run(c.nom, func(t *testing.T) {
			t0 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
			s := NouvellesSessions(c.inactivite, c.max)
			s.maintenant = func() time.Time { return t0 }
			id, _ := s.Creer("moi")
			ok := true
			for _, p := range c.pas {
				t0 = t0.Add(p)
				_, ok = s.Valider(id)
			}
			if ok != c.valideALaFin {
				t.Errorf("valide = %v, attendu %v", ok, c.valideALaFin)
			}
			if !ok && len(s.Lister("")) != 0 {
				t.Error("session expirée encore listée")
			}
		})
	}
}

func TestHistoriqueConnexions(t *testing.T) {
	st := &fichierMemoire{}
	h, err := NouvelHistorique(st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	h.maintenant = func() time.Time { return t0 }

	p := h.Succes(Connexion{Date: t0, Systeme: "Mac", Navigateur: "Safari", IP: "203.0.113.x", Methode: MethodeMotDePasse})
	if p.Connexion != nil || p.Echecs != nil {
		t.Fatalf("première connexion : %+v", p)
	}
	if st.nb() != 1 {
		t.Fatal("connexion réussie non enregistrée tout de suite")
	}
	// Échecs : comptés en mémoire, enregistrement différé.
	h.Echec("198.51.100.x")
	t0 = t0.Add(time.Second)
	h.Echec("192.0.2.x")
	if st.nb() != 1 {
		t.Error("échecs enregistrés tout de suite (attendu : différé)")
	}
	_, e := h.Lister()
	if e.Nombre != 2 || e.IP != "192.0.2.x" || !e.Dernier.Equal(t0) {
		t.Errorf("échecs : %+v", e)
	}
	t0 = t0.Add(time.Minute)
	p = h.Succes(Connexion{Date: t0, Systeme: "iPhone", Navigateur: "Safari", IP: "203.0.113.x", Methode: MethodeCleAcces})
	if p.Connexion == nil || p.Connexion.Systeme != "Mac" || p.Echecs == nil || p.Echecs.Nombre != 2 || p.Echecs.IP != "192.0.2.x" {
		t.Fatalf("précédente : %+v / %+v", p.Connexion, p.Echecs)
	}
	if _, e := h.Lister(); e.Nombre != 0 {
		t.Error("compteur d'échecs non remis à zéro")
	}

	// Borné aux MaxConnexionsHistorique dernières, la plus récente d'abord.
	for i := range MaxConnexionsHistorique + 20 {
		h.Succes(Connexion{Date: t0.Add(time.Duration(i) * time.Minute), Methode: MethodeMotDePasseCode})
	}
	liste, _ := h.Lister()
	if len(liste) != MaxConnexionsHistorique || !liste[0].Date.After(liste[1].Date) {
		t.Fatalf("liste : %d entrées", len(liste))
	}
	if len(st.donnees) > 16<<10 {
		t.Errorf("fichier trop gros : %d octets", len(st.donnees))
	}

	// Rechargement, échecs compris ; méthode inconnue écartée.
	h.Echec("192.0.2.x")
	h.Fermer() // enregistre les échecs en attente
	h2, err := NouvelHistorique(st, nil)
	if err != nil {
		t.Fatal(err)
	}
	l2, e2 := h2.Lister()
	if len(l2) != MaxConnexionsHistorique || e2.Nombre != 1 {
		t.Errorf("rechargé : %d connexions, %d échecs", len(l2), e2.Nombre)
	}
	if _, err := NouvelHistorique(&fichierMemoire{donnees: []byte("{")}, nil); err == nil {
		t.Error("fichier illisible non signalé")
	}
}

// Les échecs en rafale ne provoquent qu'un enregistrement différé.
func TestHistoriqueEchecsDifferes(t *testing.T) {
	st := &fichierMemoire{}
	h, _ := NouvelHistorique(st, nil)
	h.mu.Lock()
	h.derniereEcriture = time.Now().Add(-delaiEcritureEchecs) // délai écoulé : écriture immédiate (minuteur 0)
	h.mu.Unlock()
	for range 100 {
		h.Echec("203.0.113.x")
	}
	deadline := time.Now().Add(2 * time.Second)
	for st.nb() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if n := st.nb(); n != 1 {
		t.Fatalf("écritures : %d, attendu 1", n)
	}
	var e etatHistorique
	_ = json.Unmarshal(st.donnees, &e)
	if e.Echecs.Nombre == 0 {
		t.Error("échecs non enregistrés")
	}
	h.Fermer()
}
