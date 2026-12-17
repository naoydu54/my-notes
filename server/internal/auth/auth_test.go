package auth

import (
	"fmt"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
)

func TestEmpreinteAllerRetour(t *testing.T) {
	h, err := GenererEmpreinte("Mot de passe é€ 🔑")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=65536,t=2,p=1$") {
		t.Fatalf("format inattendu : %s", h)
	}
	e, err := LireEmpreinte(h)
	if err != nil {
		t.Fatal(err)
	}
	if !e.Verifier("Mot de passe é€ 🔑") {
		t.Error("le bon mot de passe doit être accepté")
	}
	for _, faux := range []string{"", "mot de passe é€ 🔑", "Mot de passe é€ 🔑 ", "Mot de passe"} {
		if e.Verifier(faux) {
			t.Errorf("mot de passe %q accepté à tort", faux)
		}
	}
	h2, _ := GenererEmpreinte("Mot de passe é€ 🔑")
	if h == h2 {
		t.Error("deux empreintes du même mot de passe doivent différer (sel aléatoire)")
	}
}

func TestEmpreintesInvalides(t *testing.T) {
	for _, h := range []string{
		"",
		"motdepasse",
		"$argon2i$v=19$m=65536,t=2,p=1$c2Vsc2Vsc2Vs$Y2xlY2xlY2xlY2xlY2xlY2xl",
		"$argon2id$v=16$m=65536,t=2,p=1$c2Vsc2Vsc2Vs$Y2xlY2xlY2xlY2xlY2xlY2xl",
		"$argon2id$v=19$m=999999999,t=2,p=1$c2Vsc2Vsc2Vs$Y2xlY2xlY2xlY2xlY2xlY2xl", // mémoire excessive
		"$argon2id$v=19$m=65536,t=0,p=1$c2Vsc2Vsc2Vs$Y2xlY2xlY2xlY2xlY2xlY2xl",
		"$argon2id$v=19$m=65536,t=2,p=1$!!!$Y2xlY2xlY2xlY2xlY2xlY2xl",
		"$argon2id$v=19$m=65536,t=2,p=1$c2Vsc2Vsc2Vs$Y2xl", // clé trop courte
	} {
		if _, err := LireEmpreinte(h); err == nil {
			t.Errorf("empreinte %q acceptée à tort", h)
		}
	}
}

func TestTOTP(t *testing.T) {
	const secret = "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"
	v, err := NouveauTOTP(secret)
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Unix(1_800_000_000, 0)
	code, _ := totp.GenerateCode(secret, t0)

	if v.Verifier("000000x", t0) || v.Verifier("", t0) {
		t.Error("code mal formé accepté")
	}
	if !v.Verifier(code, t0) {
		t.Fatal("code valide refusé")
	}
	if v.Verifier(code, t0) {
		t.Error("rejeu du même code accepté")
	}
	if ok, deja := v.VerifierDetail(code, t0.Add(10*time.Second)); ok || !deja {
		t.Errorf("rejeu : ok=%v déjà utilisé=%v", ok, deja)
	}
	if ok, deja := v.VerifierDetail("000000", t0); ok || deja {
		t.Errorf("code faux signalé comme déjà utilisé : ok=%v déjà=%v", ok, deja)
	}
	// Code du pas suivant, présenté 30 s plus tard : accepté.
	suivant, _ := totp.GenerateCode(secret, t0.Add(30*time.Second))
	if !v.Verifier(suivant, t0.Add(30*time.Second)) {
		t.Error("code du pas suivant refusé")
	}
	// Code trop ancien (2 minutes).
	ancien, _ := totp.GenerateCode(secret, t0.Add(-2*time.Minute))
	if v.Verifier(ancien, t0.Add(30*time.Second)) {
		t.Error("code périmé accepté")
	}

	if _, err := NouveauTOTP("COURT"); err == nil {
		t.Error("secret trop court accepté")
	}
	if _, err := NouveauTOTP("PAS-DU-BASE32!!!!!!!"); err == nil {
		t.Error("secret non base32 accepté")
	}
}

func TestSessions(t *testing.T) {
	s := NouvellesSessions(time.Hour, 24*time.Hour)
	now := time.Unix(1_800_000_000, 0)
	s.maintenant = func() time.Time { return now }

	id, err := s.Creer("moi")
	if err != nil {
		t.Fatal(err)
	}
	if len(id) < 43 {
		t.Errorf("identifiant trop court : %d caractères", len(id))
	}
	id2, _ := s.Creer("moi")
	if id == id2 {
		t.Error("deux sessions ont le même identifiant")
	}
	if u, ok := s.Valider(id); !ok || u != "moi" {
		t.Fatal("session valide refusée")
	}
	if _, ok := s.Valider("inconnu"); ok {
		t.Error("session inconnue acceptée")
	}

	// Activité régulière : prolongée…
	for i := 0; i < 20; i++ {
		now = now.Add(50 * time.Minute)
		if _, ok := s.Valider(id); !ok {
			t.Fatalf("session expirée trop tôt (itération %d)", i)
		}
	}
	// … mais jamais au-delà de la durée maximale (24 h).
	now = now.Add(7 * time.Hour)
	if _, ok := s.Valider(id); ok {
		t.Error("session acceptée au-delà de la durée maximale")
	}

	// Inactivité.
	id3, _ := s.Creer("moi")
	now = now.Add(61 * time.Minute)
	if _, ok := s.Valider(id3); ok {
		t.Error("session acceptée après inactivité")
	}

	// Déconnexion.
	id4, _ := s.Creer("moi")
	s.Supprimer(id4)
	if _, ok := s.Valider(id4); ok {
		t.Error("session acceptée après déconnexion")
	}
}

func TestSessionsNombreBorne(t *testing.T) {
	s := NouvellesSessions(time.Hour, 24*time.Hour)
	premier, _ := s.Creer("moi")
	for i := 0; i < 60; i++ {
		if _, err := s.Creer("moi"); err != nil {
			t.Fatal(err)
		}
	}
	if len(s.parCle) > s.maxSessions {
		t.Errorf("%d sessions, maximum %d", len(s.parCle), s.maxSessions)
	}
	if _, ok := s.Valider(premier); ok {
		t.Error("la plus ancienne session aurait dû être retirée")
	}
}

func TestLimiteurProgressif(t *testing.T) {
	l := NouveauLimiteur()
	now := time.Unix(1_800_000_000, 0)
	l.maintenant = func() time.Time { return now }
	const ip = "203.0.113.7"

	for i := 0; i < 4; i++ {
		l.Echec(ip)
		if b, _ := l.Bloque(ip); b {
			t.Fatalf("bloqué trop tôt après %d échecs", i+1)
		}
	}
	attendus := []time.Duration{time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute}
	for _, d := range attendus {
		l.Echec(ip)
		b, reste := l.Bloque(ip)
		if !b || reste != d {
			t.Fatalf("blocage attendu %v, obtenu %v (%v)", d, reste, b)
		}
		now = now.Add(d) // fin du blocage
		if b, _ := l.Bloque(ip); b {
			t.Fatalf("toujours bloqué après %v", d)
		}
	}
	for i := 0; i < 20; i++ {
		l.Echec(ip)
	}
	if _, reste := l.Bloque(ip); reste != time.Hour {
		t.Errorf("plafond attendu 1h, obtenu %v", reste)
	}
	// Une autre IP n'est pas affectée.
	if b, _ := l.Bloque("198.51.100.1"); b {
		t.Error("une autre IP est bloquée")
	}
	// Une réussite efface l'historique.
	now = now.Add(time.Hour)
	l.Succes(ip)
	l.Echec(ip)
	if b, _ := l.Bloque(ip); b {
		t.Error("historique non effacé après succès")
	}
	// Oubli après 24 h sans échec.
	for i := 0; i < 4; i++ {
		l.Echec(ip)
	}
	now = now.Add(25 * time.Hour)
	l.Echec(ip)
	if b, _ := l.Bloque(ip); b {
		t.Error("les échecs anciens auraient dû être oubliés")
	}
}

func TestIPReelle(t *testing.T) {
	proxys := []netip.Prefix{netip.MustParsePrefix("172.17.0.1/32"), netip.MustParsePrefix("10.0.0.0/8")}
	cas := []struct {
		nom, remote string
		xff         []string
		confiance   []netip.Prefix
		attendu     string
	}{
		{"direct sans proxy", "203.0.113.5:4000", nil, proxys, "203.0.113.5"},
		{"XFF ignoré si la source n'est pas de confiance", "203.0.113.5:4000", []string{"1.2.3.4"}, proxys, "203.0.113.5"},
		{"XFF ignoré sans proxy configuré", "172.17.0.1:4000", []string{"1.2.3.4"}, nil, "172.17.0.1"},
		{"XFF lu depuis le proxy", "172.17.0.1:4000", []string{"198.51.100.9"}, proxys, "198.51.100.9"},
		{"entrée forgée à gauche ignorée", "172.17.0.1:4000", []string{"6.6.6.6, 198.51.100.9"}, proxys, "198.51.100.9"},
		{"plusieurs proxys de confiance", "172.17.0.1:4000", []string{"198.51.100.9, 10.1.2.3"}, proxys, "198.51.100.9"},
		{"plusieurs en-têtes", "172.17.0.1:4000", []string{"6.6.6.6", "198.51.100.9"}, proxys, "198.51.100.9"},
		{"XFF illisible", "172.17.0.1:4000", []string{"n'importe quoi"}, proxys, "172.17.0.1"},
		{"XFF absent", "172.17.0.1:4000", nil, proxys, "172.17.0.1"},
		{"IPv6", "[2001:db8::1]:4000", nil, proxys, "2001:db8::1"},
		{"IPv4 dans IPv6", "[::ffff:172.17.0.1]:4000", []string{"198.51.100.9"}, proxys, "198.51.100.9"},
	}
	for _, tc := range cas {
		t.Run(tc.nom, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/", nil)
			r.RemoteAddr = tc.remote
			for _, v := range tc.xff {
				r.Header.Add("X-Forwarded-For", v)
			}
			if got := IPReelle(r, tc.confiance); got != tc.attendu {
				t.Errorf("obtenu %q, attendu %q", got, tc.attendu)
			}
		})
	}
}

func TestLimiteurPlafondGlobal(t *testing.T) {
	l := NouveauLimiteur()
	for i := 0; i < 30; i++ {
		ip := fmt.Sprintf("198.51.100.%d", i)
		if ok, _ := l.Reserver(ip); !ok {
			t.Fatalf("réservation %d refusée", i)
		}
		l.Echec(ip)
	}
	if ok, _ := l.Reserver("192.0.2.200"); ok {
		t.Fatal("plafond global de 30 échecs/min non appliqué")
	}
}

func TestCleLimitation(t *testing.T) {
	cas := map[string]string{
		"203.0.113.7":          "203.0.113.7",
		"::ffff:203.0.113.7":   "203.0.113.7",
		"2001:db8:1:2:3:4:5:6": "2001:db8:1:2::/64",
		"2001:db8:1:2:ffff::1": "2001:db8:1:2::/64",
		"pas-une-ip":           "pas-une-ip",
	}
	for e, attendu := range cas {
		if g := CleLimitation(e); g != attendu {
			t.Errorf("CleLimitation(%q) = %q, attendu %q", e, g, attendu)
		}
	}
}

// Après la fin d'un blocage, Reserver accorde un nouvel essai (un échec
// rebloque, deux fois plus longtemps) : l'adresse n'est pas refusée jusqu'à
// l'oubli de 24 h.
func TestReserverApresBlocage(t *testing.T) {
	l := NouveauLimiteur()
	now := time.Unix(1_800_000_000, 0)
	l.maintenant = func() time.Time { return now }
	const ip = "203.0.113.8"
	for range 5 {
		if ok, _ := l.Reserver(ip); !ok {
			t.Fatal("réservation refusée trop tôt")
		}
		l.Echec(ip)
	}
	if ok, _ := l.Reserver(ip); ok {
		t.Fatal("réservation accordée pendant le blocage")
	}
	now = now.Add(time.Minute)
	ok, _ := l.Reserver(ip)
	if !ok {
		t.Fatal("aucun essai accordé après la fin du blocage")
	}
	// Une seconde tentative simultanée attend le résultat de la première.
	if ok2, _ := l.Reserver(ip); ok2 {
		t.Error("tentative parallèle accordée au-delà du seuil")
	}
	l.Echec(ip)
	if b, reste := l.Bloque(ip); !b || reste != 2*time.Minute {
		t.Errorf("blocage suivant : %v %v", b, reste)
	}
}

// Plafond global atteint depuis 30 préfixes IPv6 différents : une adresse
// connue (connectée avec succès auparavant) peut encore se connecter, une
// adresse inconnue est retenue.
func TestLimiteurPlafondGlobalAdresseConnue(t *testing.T) {
	l := NouveauLimiteur()
	now := time.Unix(1_800_000_000, 0)
	l.maintenant = func() time.Time { return now }

	connue := CleLimitation("2001:db8:aaaa:1::10")
	if ok, _ := l.Reserver(connue); !ok {
		t.Fatal("première réservation refusée")
	}
	l.Succes(connue)
	now = now.Add(10 * 24 * time.Hour)

	for i := range 30 {
		cle := CleLimitation(fmt.Sprintf("2001:db8:%x::1", i+1))
		if ok, _ := l.Reserver(cle); !ok {
			t.Fatalf("réservation %d refusée", i)
		}
		l.Echec(cle)
	}
	if ok, _ := l.Reserver(CleLimitation("2001:db8:bbbb::1")); ok {
		t.Error("adresse inconnue acceptée malgré le plafond global")
	}
	// Une autre adresse du même /64 que l'adresse connue est connue aussi.
	if ok, _ := l.Reserver(CleLimitation("2001:db8:aaaa:1::99")); !ok {
		t.Fatal("adresse connue refusée par le plafond global")
	}
	l.Succes(connue)

	// L'adresse connue garde sa propre limitation : 5 échecs → bloquée.
	for range 5 {
		if ok, _ := l.Reserver(connue); !ok {
			t.Fatal("réservation de l'adresse connue refusée trop tôt")
		}
		l.Echec(connue)
	}
	if ok, reste := l.Reserver(connue); ok || reste != time.Minute {
		t.Errorf("adresse connue non bloquée après 5 échecs : %v %v", ok, reste)
	}

	// Après 30 jours sans connexion, l'adresse n'est plus connue.
	now = now.Add(31 * 24 * time.Hour)
	for i := range 30 {
		cle := CleLimitation(fmt.Sprintf("2001:db8:%x::2", i+100))
		l.Reserver(cle)
		l.Echec(cle)
	}
	if ok, _ := l.Reserver(connue); ok {
		t.Error("adresse oubliée après 30 jours encore acceptée sous plafond")
	}
}

// La table des adresses connues reste bornée ; les plus récentes sont gardées.
func TestLimiteurAdressesConnuesBornees(t *testing.T) {
	l := NouveauLimiteur()
	now := time.Unix(1_800_000_000, 0)
	l.maintenant = func() time.Time { return now }
	for i := range 1000 {
		now = now.Add(time.Second)
		l.Succes(fmt.Sprintf("198.51.%d.%d", i/256, i%256))
	}
	l.mu.Lock()
	n := len(l.connues)
	_, recente := l.connues[fmt.Sprintf("198.51.%d.%d", 999/256, 999%256)]
	_, ancienne := l.connues["198.51.0.0"]
	l.mu.Unlock()
	if n > l.maxConnues {
		t.Errorf("table des adresses connues non bornée : %d (max %d)", n, l.maxConnues)
	}
	if !recente || ancienne {
		t.Errorf("éviction incorrecte : récente=%v ancienne=%v", recente, ancienne)
	}
}
