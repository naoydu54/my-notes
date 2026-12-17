package auth

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"notes-app/server/internal/auth/webauthntest"
)

const origineTest = "https://notes.exemple.fr"

func nouvellesClesTest(t *testing.T, st StockageFichier, cleSecrete string) *ClesAcces {
	t.Helper()
	c, err := NouvellesClesAcces(origineTest, "moi", DeriverCle("cles-acces", "moi", "", "", cleSecrete), st)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Charger(); err != nil {
		t.Fatal(err)
	}
	return c
}

func optionsJSON(t *testing.T, v any) webauthntest.Options {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	o, err := webauthntest.LireOptions(b)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

// enregistrer fait un enregistrement complet et renvoie l'authentificateur.
func enregistrer(t *testing.T, c *ClesAcces, a *webauthntest.Authentificateur, session, nom string) InfoCleAcces {
	t.Helper()
	opts, cer, err := c.DebutEnregistrement(session)
	if err != nil {
		t.Fatal(err)
	}
	o := optionsJSON(t, opts)
	if o.PublicKey.RP.ID != "notes.exemple.fr" {
		t.Fatalf("rp.id = %q", o.PublicKey.RP.ID)
	}
	rep, err := a.Creer(o, "notes.exemple.fr", origineTest)
	if err != nil {
		t.Fatal(err)
	}
	info, err := c.FinEnregistrement(session, cer, nom, rep)
	if err != nil {
		t.Fatalf("fin d'enregistrement : %v", err)
	}
	return info
}

func connecterCle(c *ClesAcces, a *webauthntest.Authentificateur, increment uint32) (ResultatConnexionCle, error) {
	opts, cer, err := c.DebutConnexion()
	if err != nil {
		return ResultatConnexionCle{}, err
	}
	b, _ := json.Marshal(opts)
	o, err := webauthntest.LireOptions(b)
	if err != nil {
		return ResultatConnexionCle{}, err
	}
	rep, err := a.Signer(o, "notes.exemple.fr", origineTest, increment)
	if err != nil {
		return ResultatConnexionCle{}, err
	}
	return c.FinConnexion(cer, rep)
}

func TestRPID(t *testing.T) {
	cas := []struct{ origine, rpid string }{
		{"https://notes.exemple.fr", "notes.exemple.fr"},
		{"https://Notes.Exemple.fr:8443", "notes.exemple.fr"},
		{"http://localhost:8094", "localhost"},
		{"http://127.0.0.1:8080", ""},
		{"https://[::1]:8443", ""},
		{"pas une origine", ""},
	}
	for _, c := range cas {
		got, err := RPID(c.origine)
		if got != c.rpid || (err == nil) != (c.rpid != "") {
			t.Errorf("%q : %q, %v", c.origine, got, err)
		}
	}
}

// Aller-retour complet : enregistrement (attestation « none », P-256) puis
// connexion ; le fichier est rechargé avec le même sceau.
func TestClesAccesAllerRetour(t *testing.T) {
	st := &fichierMemoire{}
	c := nouvellesClesTest(t, st, "une clé secrète de test, assez longue")
	a, _ := webauthntest.Nouveau()
	a.Compteur = 1
	info := enregistrer(t, c, a, "session-1", "  iPhone de test ")
	if info.Nom != "iPhone de test" || info.Synchronisee || c.Nombre() != 1 {
		t.Fatalf("clé : %+v", info)
	}
	if st.nb() != 1 || !bytes.Contains(st.donnees, []byte(`"sceau"`)) {
		t.Fatalf("fichier : %s", st.donnees)
	}

	res, err := connecterCle(c, a, 1)
	if err != nil {
		t.Fatalf("connexion : %v", err)
	}
	if res.Alerte || res.Cle.Utilisee.IsZero() {
		t.Errorf("résultat : %+v", res)
	}

	// Rechargé par un nouveau magasin : la clé est toujours là.
	c2 := nouvellesClesTest(t, st, "une clé secrète de test, assez longue")
	if c2.Nombre() != 1 {
		t.Fatal("clé perdue au rechargement")
	}
	if _, err := connecterCle(c2, a, 1); err != nil {
		t.Fatalf("connexion après rechargement : %v", err)
	}

	// Renommer, supprimer.
	if err := c2.Renommer(info.ID, "Téléphone"); err != nil || c2.Lister()[0].Nom != "Téléphone" {
		t.Errorf("renommer : %v %+v", err, c2.Lister())
	}
	for _, nom := range []string{"", "   ", strings.Repeat("é", 61), "a​b", "a\nb"} {
		if err := c2.Renommer(info.ID, nom); !errors.Is(err, ErrNomCleAccesInvalide) {
			t.Errorf("nom %q accepté : %v", nom, err)
		}
	}
	if err := c2.Renommer("inconnue", "x"); !errors.Is(err, ErrCleAccesIntrouvable) {
		t.Errorf("clé inconnue : %v", err)
	}
	if err := c2.Supprimer(info.ID); err != nil || c2.Nombre() != 0 {
		t.Fatalf("supprimer : %v", err)
	}
	if _, err := connecterCle(c2, a, 1); !errors.Is(err, ErrCleAccesRefusee) {
		t.Errorf("clé supprimée acceptée : %v", err)
	}
}

func TestClesAccesDefis(t *testing.T) {
	c := nouvellesClesTest(t, &fichierMemoire{}, "")
	t0 := time.Now()
	c.maintenant = func() time.Time { return t0 }
	a, _ := webauthntest.Nouveau()
	enregistrer(t, c, a, "s1", "clé")

	// Défi de connexion à usage unique.
	opts, cer, _ := c.DebutConnexion()
	b, _ := json.Marshal(opts)
	o, _ := webauthntest.LireOptions(b)
	rep, _ := a.Signer(o, "notes.exemple.fr", origineTest, 0)
	if _, err := c.FinConnexion(cer, rep); err != nil {
		t.Fatalf("première utilisation : %v", err)
	}
	if _, err := c.FinConnexion(cer, rep); !errors.Is(err, ErrDefiInconnu) {
		t.Errorf("rejeu accepté : %v", err)
	}
	// Défi expiré.
	opts, cer, _ = c.DebutConnexion()
	b, _ = json.Marshal(opts)
	o, _ = webauthntest.LireOptions(b)
	rep, _ = a.Signer(o, "notes.exemple.fr", origineTest, 0)
	t0 = t0.Add(DureeDefi + time.Second)
	if _, err := c.FinConnexion(cer, rep); !errors.Is(err, ErrDefiInconnu) {
		t.Errorf("défi expiré accepté : %v", err)
	}
	// Cérémonie inconnue.
	if _, err := c.FinConnexion("inconnue", rep); !errors.Is(err, ErrDefiInconnu) {
		t.Errorf("cérémonie inconnue : %v", err)
	}
	// Défi d'enregistrement lié à la session, non utilisable pour se connecter.
	opts2, cer2, _ := c.DebutEnregistrement("s1")
	rep2, _ := a.Creer(optionsJSON(t, opts2), "notes.exemple.fr", origineTest)
	if _, err := c.FinEnregistrement("s2", cer2, "x", rep2); !errors.Is(err, ErrDefiInconnu) {
		t.Errorf("autre session acceptée : %v", err)
	}
	_, cer3, _ := c.DebutEnregistrement("s1")
	if _, err := c.FinConnexion(cer3, rep); !errors.Is(err, ErrDefiInconnu) {
		t.Errorf("défi d'enregistrement utilisé pour la connexion : %v", err)
	}
	// Mémoire bornée.
	for range 500 {
		_, _, _ = c.DebutConnexion()
		_, _, _ = c.DebutEnregistrement("s1")
	}
	if n := len(c.defis); n > maxDefisConnexion+maxDefisEnregistrement {
		t.Errorf("%d défis en mémoire", n)
	}
}

func TestClesAccesOrigineEtRPIDFaux(t *testing.T) {
	c := nouvellesClesTest(t, &fichierMemoire{}, "")
	a, _ := webauthntest.Nouveau()
	cas := []struct{ rpid, origine string }{
		{"attaquant.exemple", origineTest},
		{"notes.exemple.fr", "https://attaquant.exemple"},
		{"notes.exemple.fr", "http://notes.exemple.fr"},
		{"exemple.fr", "https://exemple.fr"},
	}
	for _, cs := range cas {
		opts, cer, _ := c.DebutEnregistrement("s")
		rep, _ := a.Creer(optionsJSON(t, opts), cs.rpid, cs.origine)
		if _, err := c.FinEnregistrement("s", cer, "x", rep); !errors.Is(err, ErrCleAccesRefusee) {
			t.Errorf("enregistrement %v accepté : %v", cs, err)
		}
	}
	enregistrer(t, c, a, "s", "bonne")
	for _, cs := range cas {
		opts, cer, _ := c.DebutConnexion()
		b, _ := json.Marshal(opts)
		o, _ := webauthntest.LireOptions(b)
		rep, _ := a.Signer(o, cs.rpid, cs.origine, 1)
		if _, err := c.FinConnexion(cer, rep); !errors.Is(err, ErrCleAccesRefusee) {
			t.Errorf("connexion %v acceptée : %v", cs, err)
		}
	}
	// Sans vérification de l'utilisateur (UV) : refusée.
	a.SansUV = true
	if _, err := connecterCle(c, a, 1); !errors.Is(err, ErrCleAccesRefusee) {
		t.Errorf("sans UV acceptée : %v", err)
	}
	a.SansUV = false
	// Autre clé (non enregistrée) : refusée.
	b, _ := webauthntest.Nouveau()
	b.UserHandle = a.UserHandle
	if _, err := connecterCle(c, b, 1); !errors.Is(err, ErrCleAccesRefusee) {
		t.Errorf("clé inconnue acceptée : %v", err)
	}
	// Signature d'une autre clé avec l'identifiant de la bonne : refusée.
	b.IDCle = a.IDCle
	if _, err := connecterCle(c, b, 1); !errors.Is(err, ErrCleAccesRefusee) {
		t.Errorf("mauvaise signature acceptée : %v", err)
	}
}

func TestClesAccesCompteur(t *testing.T) {
	st := &fichierMemoire{}
	c := nouvellesClesTest(t, st, "")
	a, _ := webauthntest.Nouveau()
	a.Compteur = 5
	enregistrer(t, c, a, "s", "matérielle")
	if res, err := connecterCle(c, a, 1); err != nil || res.Alerte {
		t.Fatalf("compteur 6 : %v %+v", err, res)
	}
	// Régression (clé copiée ?) : connexion acceptée mais alerte.
	a.Compteur = 3
	res, err := connecterCle(c, a, 0)
	if err != nil || !res.Alerte || !c.Lister()[0].Alerte {
		t.Fatalf("régression : %v %+v", err, res)
	}

	// Clé synchronisée : compteur toujours à 0, jamais d'alerte.
	s, _ := webauthntest.Nouveau()
	s.Synchro = true
	info := enregistrer(t, c, s, "s", "trousseau")
	if !info.Synchronisee {
		t.Error("clé synchronisée non reconnue")
	}
	for range 3 {
		if res, err := connecterCle(c, s, 0); err != nil || res.Alerte {
			t.Fatalf("clé synchronisée : %v %+v", err, res)
		}
	}
}

// Fichier altéré (ou NOTES_CLE_SECRETE changée) : aucune clé chargée.
func TestClesAccesFichierAltere(t *testing.T) {
	st := &fichierMemoire{}
	c := nouvellesClesTest(t, st, "secret numéro un, suffisamment long")
	a, _ := webauthntest.Nouveau()
	enregistrer(t, c, a, "s", "clé")
	original := bytes.Clone(st.donnees)

	// Une clé publique ajoutée à la main : sceau incorrect.
	var f map[string]any
	_ = json.Unmarshal(original, &f)
	cles := f["cles"].([]any)
	copie := map[string]any{}
	for k, v := range cles[0].(map[string]any) {
		copie[k] = v
	}
	copie["id"] = "AAAAAAAAAAAAAAAAAAAAAA"
	f["cles"] = append(cles, copie)
	st.donnees, _ = json.Marshal(f)
	c2, _ := NouvellesClesAcces(origineTest, "moi", DeriverCle("cles-acces", "moi", "", "", "secret numéro un, suffisamment long"), st)
	if err := c2.Charger(); err == nil || c2.Nombre() != 0 {
		t.Errorf("fichier altéré accepté : %v, %d clés", err, c2.Nombre())
	}

	// Autre clé secrète : refusé aussi.
	st.donnees = original
	c3, _ := NouvellesClesAcces(origineTest, "moi", DeriverCle("cles-acces", "moi", "", "", "secret numéro deux, suffisamment long"), st)
	if err := c3.Charger(); err == nil || c3.Nombre() != 0 {
		t.Error("autre NOTES_CLE_SECRETE acceptée")
	}
	// Mot de passe ou TOTP changés : sans effet (clé dérivée sans eux).
	c4 := nouvellesClesTest(t, st, "secret numéro un, suffisamment long")
	if c4.Nombre() != 1 {
		t.Error("clé perdue")
	}
	// Fichier illisible.
	st.donnees = []byte("{pas du json")
	c5, _ := NouvellesClesAcces(origineTest, "moi", DeriverCle("cles-acces", "moi", "", "", ""), st)
	if err := c5.Charger(); err == nil || c5.Nombre() != 0 {
		t.Error("fichier illisible accepté")
	}
}

func TestClesAccesLimite(t *testing.T) {
	c := nouvellesClesTest(t, nil, "")
	for i := range MaxClesAcces {
		a, _ := webauthntest.Nouveau()
		enregistrer(t, c, a, "s", "clé "+string(rune('A'+i)))
	}
	if _, _, err := c.DebutEnregistrement("s"); !errors.Is(err, ErrTropDeClesAcces) {
		t.Errorf("limite : %v", err)
	}
	// La même clé ne peut pas être enregistrée deux fois.
	c2 := nouvellesClesTest(t, nil, "")
	a, _ := webauthntest.Nouveau()
	enregistrer(t, c2, a, "s", "une")
	opts, cer, _ := c2.DebutEnregistrement("s")
	rep, _ := a.Creer(optionsJSON(t, opts), "notes.exemple.fr", origineTest)
	if _, err := c2.FinEnregistrement("s", cer, "deux", rep); !errors.Is(err, ErrCleAccesRefusee) {
		t.Errorf("doublon accepté : %v", err)
	}
}
