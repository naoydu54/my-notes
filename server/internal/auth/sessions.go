package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// Sessions conserve les sessions ouvertes en mémoire et, si la persistance
// est activée (Persister), dans un stockage externe pour survivre à un
// redémarrage (mise à jour du conteneur).
//
// Seule l'empreinte HMAC-SHA256 de l'identifiant est gardée, en mémoire comme
// dans le stockage : une lecture accidentelle de la mémoire, du fichier ou des
// journaux ne permet pas de se faire passer pour l'utilisateur, et, la clé
// n'étant pas dans le volume des notes, quelqu'un qui peut écrire dans ce
// volume ne peut pas fabriquer une session valide.
type Sessions struct {
	mu          sync.Mutex
	parCle      map[[32]byte]*session
	inactivite  time.Duration
	dureeMax    time.Duration
	maintenant  func() time.Time
	maxSessions int
	cle         []byte // clé HMAC des identifiants

	// Persistance (nil : sessions en mémoire seulement).
	stockage           Stockage
	compte             string
	utilisateur        string
	surErreur          func(error)
	sequence           uint64    // numéro du dernier instantané (sous mu)
	derniereSauvegarde time.Time // sous mu
	ecriture           sync.Mutex
	sequenceEcrite     uint64 // sous ecriture
	enCours            sync.WaitGroup
}

// Stockage conserve l'état des sessions (le paquet auth ne touche pas au
// disque lui-même). LireSessions renvoie nil s'il n'y a encore rien.
type Stockage interface {
	LireSessions() ([]byte, error)
	EcrireSessions([]byte) error
}

// delaiSauvegardeActivite : la dernière activité est enregistrée au plus une
// fois par intervalle (création et suppression le sont immédiatement).
const delaiSauvegardeActivite = 5 * time.Minute

// toleranceHorloge : dates enregistrées acceptées dans le futur (horloges).
const toleranceHorloge = 5 * time.Minute

// DeriverCle dérive une clé HMAC de 32 octets des secrets du compte, qui ne
// sont pas dans le volume des notes (variables d'environnement) : utilisateur,
// empreinte du mot de passe, secret TOTP et clé secrète facultative
// (NOTES_CLE_SECRETE). libelle sépare les usages (sessions, partages…).
// Changer l'un des secrets change toutes les clés.
//
// Sans clé secrète, le calcul est exactement celui des versions précédentes
// (sessions, partages et clés de connecteur existants restent valides). Avec
// elle, connaître la configuration (compose.yaml) et pouvoir écrire dans le
// volume ne suffit plus à fabriquer une session.
func DeriverCle(libelle, utilisateur, empreinteMotDePasse, secretTOTP, cleSecrete string) []byte {
	h := sha256.New()
	elements := []string{utilisateur, empreinteMotDePasse, secretTOTP}
	if cleSecrete != "" {
		elements = append(elements, cleSecrete)
	}
	for _, v := range elements {
		var n [8]byte
		for i := range 8 {
			n[i] = byte(len(v) >> (8 * i))
		}
		h.Write(n[:])
		h.Write([]byte(v))
	}
	m := hmac.New(sha256.New, h.Sum(nil))
	m.Write([]byte("notes-app/" + libelle))
	return m.Sum(nil)
}

// empreinteID : HMAC-SHA256 de l'identifiant avec la clé des sessions.
func (s *Sessions) empreinteID(id string) [32]byte {
	m := hmac.New(sha256.New, s.cle)
	m.Write([]byte(id))
	return [32]byte(m.Sum(nil))
}

// etatStocke : format du stockage. Aucun identifiant en clair.
type etatStocke struct {
	Compte   string           `json:"compte"`
	Sessions []sessionStockee `json:"sessions"`
}

type sessionStockee struct {
	Empreinte   string    `json:"empreinte"` // HMAC-SHA256 de l'identifiant, en hexadécimal
	Utilisateur string    `json:"utilisateur"`
	Creee       time.Time `json:"creee"`
	Vue         time.Time `json:"vue"`
	// Champs ajoutés pour la liste des appareils connectés (absents des
	// fichiers plus anciens : les sessions restent valides, affichées
	// « inconnu »). ID : identifiant public aléatoire, sans lien avec
	// l'identifiant secret de la session.
	ID         string `json:"id,omitempty"`
	Systeme    string `json:"systeme,omitempty"`
	Navigateur string `json:"navigateur,omitempty"`
	IP         string `json:"ip,omitempty"` // adresse masquée (voir MasquerIP)
}

// Persister active l'enregistrement des sessions dans st et charge celles
// qui y sont. À appeler au démarrage, avant toute création de session.
// cle (voir DeriverCle) remplace la clé HMAC des identifiants ; si elle ne
// correspond plus à celle du fichier (mot de passe ou TOTP changé), toutes
// les sessions sont abandonnées : déconnexion partout. Sont aussi écartées
// les sessions expirées, celles d'un autre utilisateur que utilisateur et
// celles datées dans le futur (au-delà de 5 min). surErreur reçoit les erreurs des
// enregistrements faits en arrière-plan (jamais de secret dedans). Renvoie
// le nombre de sessions rechargées ; en cas d'erreur de lecture, la
// persistance est tout de même activée (le prochain enregistrement remplace
// le contenu illisible).
func (s *Sessions) Persister(st Stockage, utilisateur string, cle []byte, surErreur func(error)) (int, error) {
	if surErreur == nil {
		surErreur = func(error) {}
	}
	m := hmac.New(sha256.New, cle)
	m.Write([]byte("compte"))
	compte := hex.EncodeToString(m.Sum(nil))
	s.mu.Lock()
	s.stockage, s.compte, s.surErreur, s.utilisateur = st, compte, surErreur, utilisateur
	s.cle = cle
	clear(s.parCle) // empreintes calculées avec l'ancienne clé
	s.mu.Unlock()

	brut, err := st.LireSessions()
	if err != nil || brut == nil {
		return 0, err
	}
	var etat etatStocke
	if err := json.Unmarshal(brut, &etat); err != nil {
		return 0, errors.New("fichier des sessions invalide, ignoré")
	}
	if !hmac.Equal([]byte(etat.Compte), []byte(compte)) {
		// Compte modifié : on abandonne tout, et on l'écrit tout de suite.
		s.sauverMaintenant()
		return 0, nil
	}
	s.mu.Lock()
	now := s.maintenant()
	migrees := false
	for _, ss := range etat.Sessions {
		b, err := hex.DecodeString(ss.Empreinte)
		if err != nil || len(b) != 32 || ss.Utilisateur != utilisateur ||
			ss.Creee.After(now.Add(toleranceHorloge)) || ss.Vue.After(now.Add(toleranceHorloge)) {
			continue
		}
		se := &session{utilisateur: ss.Utilisateur, creee: ss.Creee, vue: ss.Vue, id: ss.ID,
			client: Client{Systeme: nettoyerLibelle(ss.Systeme), Navigateur: nettoyerLibelle(ss.Navigateur), IP: nettoyerLibelle(ss.IP)}}
		if s.expiree(se, now) {
			continue
		}
		if !idPublicValide(se.id) {
			// Ancien format : un identifiant public est attribué.
			se.id = nouvelIDPublic()
			migrees = true
		}
		s.parCle[[32]byte(b)] = se
	}
	for len(s.parCle) > s.maxSessions {
		s.retirerPlusAncienne()
	}
	n := len(s.parCle)
	s.derniereSauvegarde = now
	s.mu.Unlock()
	if migrees {
		// Identifiants publics attribués : enregistrés tout de suite pour
		// rester stables après un nouveau redémarrage.
		s.sauverMaintenant()
	}
	return n, nil
}

// instantaneVerrouille prépare l'état à enregistrer (s.mu verrouillé).
func (s *Sessions) instantaneVerrouille() ([]byte, uint64) {
	etat := etatStocke{Compte: s.compte, Sessions: make([]sessionStockee, 0, len(s.parCle))}
	for k, v := range s.parCle {
		etat.Sessions = append(etat.Sessions, sessionStockee{
			Empreinte: hex.EncodeToString(k[:]), Utilisateur: v.utilisateur, Creee: v.creee, Vue: v.vue,
			ID: v.id, Systeme: v.client.Systeme, Navigateur: v.client.Navigateur, IP: v.client.IP,
		})
	}
	slices.SortFunc(etat.Sessions, func(a, b sessionStockee) int { return a.Creee.Compare(b.Creee) })
	b, _ := json.Marshal(etat)
	s.sequence++
	s.derniereSauvegarde = s.maintenant()
	return append(b, '\n'), s.sequence
}

// ecrire enregistre un instantané, sauf si un plus récent l'a déjà été.
func (s *Sessions) ecrire(donnees []byte, seq uint64) {
	s.ecriture.Lock()
	defer s.ecriture.Unlock()
	if seq <= s.sequenceEcrite {
		return
	}
	if err := s.stockage.EcrireSessions(donnees); err != nil {
		s.surErreur(err)
		return
	}
	s.sequenceEcrite = seq
}

// sauverMaintenant enregistre l'état actuel (si la persistance est active).
func (s *Sessions) sauverMaintenant() {
	s.mu.Lock()
	if s.stockage == nil {
		s.mu.Unlock()
		return
	}
	donnees, seq := s.instantaneVerrouille()
	s.mu.Unlock()
	s.ecrire(donnees, seq)
}

// Fermer attend les enregistrements en cours puis enregistre l'état final
// (dernière activité comprise). À appeler à l'arrêt du serveur.
func (s *Sessions) Fermer() {
	s.enCours.Wait()
	s.sauverMaintenant()
}

type session struct {
	utilisateur string
	creee       time.Time
	vue         time.Time
	id          string // identifiant public (liste des appareils)
	client      Client
}

// Client décrit l'appareil d'une session, pour la liste des appareils
// connectés : système et navigateur reconnus (voir DecrireAppareil) et
// adresse IP masquée (voir MasquerIP). Champs vides : inconnu.
type Client struct {
	Systeme    string
	Navigateur string
	IP         string
}

// InfoSession : description publique d'une session (jamais l'identifiant
// secret ni son empreinte).
type InfoSession struct {
	ID         string    `json:"id"`
	Systeme    string    `json:"systeme"`
	Navigateur string    `json:"navigateur"`
	IP         string    `json:"ip"`
	Creee      time.Time `json:"creee"`
	Activite   time.Time `json:"derniereActivite"`
	Courante   bool      `json:"courante"`
}

// nouvelIDPublic : 128 bits aléatoires en base64url (22 caractères), tirés
// indépendamment de l'identifiant secret : on ne peut pas remonter de l'un à
// l'autre.
func nouvelIDPublic() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func idPublicValide(id string) bool {
	if len(id) != 22 {
		return false
	}
	_, err := base64.RawURLEncoding.DecodeString(id)
	return err == nil
}

// nettoyerLibelle borne un libellé relu du fichier (modifié à la main).
func nettoyerLibelle(v string) string {
	if len(v) > 64 || !utf8.ValidString(v) {
		return ""
	}
	for _, r := range v {
		if unicode.IsControl(r) {
			return ""
		}
	}
	return v
}

// NouvellesSessions crée le magasin de sessions.
func NouvellesSessions(inactivite, dureeMax time.Duration) *Sessions {
	cle := make([]byte, 32)
	_, _ = rand.Read(cle) // clé propre au processus tant que Persister n'est pas appelé
	return &Sessions{
		cle:         cle,
		parCle:      make(map[[32]byte]*session),
		inactivite:  inactivite,
		dureeMax:    dureeMax,
		maintenant:  time.Now,
		maxSessions: 50,
	}
}

// Creer ouvre une session et renvoie son identifiant secret (256 bits aléatoires).
func (s *Sessions) Creer(utilisateur string) (string, error) {
	return s.CreerAvec(utilisateur, Client{})
}

// CreerAvec : comme Creer, en mémorisant la description de l'appareil.
func (s *Sessions) CreerAvec(utilisateur string, client Client) (string, error) {
	brut := make([]byte, 32)
	if _, err := rand.Read(brut); err != nil {
		return "", err
	}
	id := base64.RawURLEncoding.EncodeToString(brut)
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.maintenant()
	s.purgerVerrouille(now)
	// Borne le nombre de sessions simultanées : on retire la plus ancienne.
	if len(s.parCle) >= s.maxSessions {
		s.retirerPlusAncienne()
	}
	s.parCle[s.empreinteID(id)] = &session{utilisateur: utilisateur, creee: now, vue: now, id: nouvelIDPublic(),
		client: Client{Systeme: nettoyerLibelle(client.Systeme), Navigateur: nettoyerLibelle(client.Navigateur), IP: nettoyerLibelle(client.IP)}}
	if s.stockage != nil {
		donnees, seq := s.instantaneVerrouille()
		s.mu.Unlock()
		s.ecrire(donnees, seq)
		s.mu.Lock() // rendu au defer
	}
	return id, nil
}

// retirerPlusAncienne retire la session la moins récemment utilisée (s.mu
// verrouillé).
func (s *Sessions) retirerPlusAncienne() {
	var plusAncienne [32]byte
	var t time.Time
	for k, v := range s.parCle {
		if t.IsZero() || v.vue.Before(t) {
			plusAncienne, t = k, v.vue
		}
	}
	delete(s.parCle, plusAncienne)
}

// Valider renvoie l'utilisateur associé à la session et prolonge son inactivité.
func (s *Sessions) Valider(id string) (string, bool) {
	if id == "" || len(id) > 100 {
		return "", false
	}
	cle := s.empreinteID(id)
	s.mu.Lock()
	defer s.mu.Unlock()
	se, ok := s.parCle[cle]
	if !ok {
		return "", false
	}
	now := s.maintenant()
	if s.expiree(se, now) {
		delete(s.parCle, cle)
		return "", false
	}
	se.vue = now
	if s.stockage != nil && now.Sub(s.derniereSauvegarde) >= delaiSauvegardeActivite {
		// Enregistrement en arrière-plan : la requête n'attend pas le disque.
		donnees, seq := s.instantaneVerrouille()
		s.enCours.Add(1)
		go func() {
			defer s.enCours.Done()
			s.ecrire(donnees, seq)
		}()
	}
	return se.utilisateur, true
}

// Supprimer invalide une session (déconnexion).
func (s *Sessions) Supprimer(id string) {
	cle := s.empreinteID(id)
	s.mu.Lock()
	_, existait := s.parCle[cle]
	delete(s.parCle, cle)
	if !existait || s.stockage == nil {
		s.mu.Unlock()
		return
	}
	donnees, seq := s.instantaneVerrouille()
	s.mu.Unlock()
	s.ecrire(donnees, seq)
}

// DureeMax est la durée de vie maximale d'une session (pour le cookie).
func (s *Sessions) DureeMax() time.Duration { return s.dureeMax }

// Inactivite : déconnexion après cette durée sans activité (0 = désactivée).
func (s *Sessions) Inactivite() time.Duration { return s.inactivite }

// expiree : durée maximale dépassée, ou inactivité trop longue (si activée).
func (s *Sessions) expiree(se *session, now time.Time) bool {
	return (s.inactivite > 0 && now.Sub(se.vue) > s.inactivite) || now.Sub(se.creee) > s.dureeMax
}

// Lister renvoie les sessions actives, de la plus récemment active à la
// moins récente ; celle dont l'identifiant secret est courant est marquée.
func (s *Sessions) Lister(courant string) []InfoSession {
	var cleCourante [32]byte
	aCourant := courant != "" && len(courant) <= 100
	if aCourant {
		cleCourante = s.empreinteID(courant)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.maintenant()
	s.purgerVerrouille(now)
	liste := make([]InfoSession, 0, len(s.parCle))
	for k, v := range s.parCle {
		liste = append(liste, InfoSession{
			ID: v.id, Systeme: v.client.Systeme, Navigateur: v.client.Navigateur, IP: v.client.IP,
			Creee: v.creee, Activite: v.vue, Courante: aCourant && k == cleCourante,
		})
	}
	slices.SortFunc(liste, func(a, b InfoSession) int {
		if c := b.Activite.Compare(a.Activite); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return liste
}

// SupprimerParID ferme la session d'identifiant public id. Renvoie
// (trouvée, était la session courante).
func (s *Sessions) SupprimerParID(id, courant string) (bool, bool) {
	if !idPublicValide(id) {
		return false, false
	}
	var cleCourante [32]byte
	if courant != "" && len(courant) <= 100 {
		cleCourante = s.empreinteID(courant)
	}
	s.mu.Lock()
	for k, v := range s.parCle {
		if v.id != id {
			continue
		}
		delete(s.parCle, k)
		s.enregistrerVerrouilleEtDeverrouiller()
		return true, k == cleCourante
	}
	s.mu.Unlock()
	return false, false
}

// SupprimerAutres ferme toutes les sessions sauf la courante ; renvoie le
// nombre de sessions fermées.
func (s *Sessions) SupprimerAutres(courant string) int {
	if courant == "" || len(courant) > 100 {
		return 0
	}
	cleCourante := s.empreinteID(courant)
	s.mu.Lock()
	n := 0
	for k := range s.parCle {
		if k != cleCourante {
			delete(s.parCle, k)
			n++
		}
	}
	if n == 0 {
		s.mu.Unlock()
		return 0
	}
	s.enregistrerVerrouilleEtDeverrouiller()
	return n
}

// SupprimerToutes ferme toutes les sessions (mot de passe réinitialisé) ;
// renvoie le nombre de sessions fermées.
func (s *Sessions) SupprimerToutes() int {
	s.mu.Lock()
	n := len(s.parCle)
	clear(s.parCle)
	s.enregistrerVerrouilleEtDeverrouiller()
	return n
}

// enregistrerVerrouilleEtDeverrouiller enregistre l'état (si la persistance
// est active) ; appelée avec s.mu verrouillé, qu'elle libère.
func (s *Sessions) enregistrerVerrouilleEtDeverrouiller() {
	if s.stockage == nil {
		s.mu.Unlock()
		return
	}
	donnees, seq := s.instantaneVerrouille()
	s.mu.Unlock()
	s.ecrire(donnees, seq)
}

func (s *Sessions) purgerVerrouille(now time.Time) {
	for k, v := range s.parCle {
		if s.expiree(v, now) {
			delete(s.parCle, k)
		}
	}
}

// IDPublic renvoie l'identifiant public de la session d'identifiant secret
// jeton (sans la prolonger), si elle est active.
func (s *Sessions) IDPublic(jeton string) (string, bool) {
	if jeton == "" || len(jeton) > 100 {
		return "", false
	}
	cle := s.empreinteID(jeton)
	s.mu.Lock()
	defer s.mu.Unlock()
	se, ok := s.parCle[cle]
	if !ok || s.expiree(se, s.maintenant()) {
		return "", false
	}
	return se.id, true
}
