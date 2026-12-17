package auth

import (
	"sort"
	"sync"
	"time"
)

// Limiteur bloque temporairement une adresse IP après plusieurs échecs de
// connexion, avec une durée de blocage qui double à chaque nouvel échec.
//
//	5 échecs → 1 min, 6 → 2 min, 7 → 4 min … plafonné à 1 h.
//
// Le compteur d'une IP est oublié après 24 h sans échec, ou dès une connexion réussie.
//
// Les clés passées aux méthodes sont celles de CleLimitation : l'adresse en
// IPv4, le préfixe /64 en IPv6 (échecs et adresses connues comptés par /64).
//
// Plafond global : au-delà de plafondGlobal échecs par minute, toutes adresses
// confondues, les adresses inconnues sont refusées temporairement. Les
// adresses « connues » (qui se sont déjà connectées avec succès récemment)
// restent autorisées, avec leur propre limitation : un attaquant disposant de
// nombreuses adresses ne peut pas empêcher le propriétaire de se connecter
// depuis ses appareils habituels.
type Limiteur struct {
	mu         sync.Mutex
	parIP      map[string]*etatIP
	maintenant func() time.Time

	// Plafond global d'échecs, toutes IP confondues, sur une fenêtre glissante
	// d'une minute : protège contre un attaquant disposant de nombreuses adresses.
	echecsRecents []time.Time
	plafondGlobal int

	// Adresses connues : clé → date de la dernière connexion réussie.
	// Mémoire bornée (maxConnues entrées), oubli après dureeConnue.
	connues     map[string]time.Time
	maxConnues  int
	dureeConnue time.Duration

	seuil       int
	blocageBase time.Duration
	blocageMax  time.Duration
	oubli       time.Duration
	maxIP       int
}

type etatIP struct {
	echecs     int
	enCours    int // tentatives réservées dont le résultat n'est pas encore connu
	dernier    time.Time
	bloqueJusq time.Time
}

// NouveauLimiteur crée un limiteur avec les réglages par défaut.
func NouveauLimiteur() *Limiteur {
	return &Limiteur{
		parIP:       make(map[string]*etatIP),
		maintenant:  time.Now,
		seuil:       5,
		blocageBase: time.Minute,
		blocageMax:  time.Hour,
		oubli:       24 * time.Hour,
		maxIP:       10000,

		plafondGlobal: 30,

		connues:     make(map[string]time.Time),
		maxConnues:  64,
		dureeConnue: 30 * 24 * time.Hour,
	}
}

// Reserver doit être appelé AVANT de vérifier un mot de passe. Il refuse la
// tentative si l'IP est bloquée, si ses tentatives en cours atteindraient le
// seuil (requêtes envoyées en parallèle), ou si le plafond global d'échecs est
// atteint et que l'adresse n'est pas connue. Si la tentative est acceptée, l'appelant doit ensuite appeler
// exactement une fois Echec, Succes ou Annuler.
func (l *Limiteur) Reserver(ip string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.maintenant()

	// Plafond global : seules les adresses inconnues sont retenues.
	l.elaguerEchecsRecents(now)
	if len(l.echecsRecents) >= l.plafondGlobal && !l.estConnueVerrouille(ip, now) {
		return false, l.echecsRecents[0].Add(time.Minute).Sub(now)
	}

	e, ok := l.parIP[ip]
	if ok && e.enCours == 0 && now.Sub(e.dernier) > l.oubli && !now.Before(e.bloqueJusq) {
		delete(l.parIP, ip)
		ok = false
	}
	if !ok {
		if len(l.parIP) >= l.maxIP {
			l.purgerVerrouille(now)
		}
		e = &etatIP{dernier: now}
		l.parIP[ip] = e
	}
	if now.Before(e.bloqueJusq) {
		return false, e.bloqueJusq.Sub(now)
	}
	if e.enCours > 0 && e.echecs+e.enCours >= l.seuil {
		// Des tentatives sont déjà en cours de vérification : on attend leur
		// résultat. (Sans tentative en cours, une IP dont le blocage a expiré
		// a droit à un nouvel essai, comme annoncé : 5 échecs → 1 min, 6 → 2 min…)
		return false, 5 * time.Second
	}
	e.enCours++
	return true, 0
}

// Annuler libère une réservation sans compter d'échec (ex. requête invalide).
func (l *Limiteur) Annuler(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if e, ok := l.parIP[ip]; ok && e.enCours > 0 {
		e.enCours--
	}
}

// Bloque indique si l'IP est bloquée, et pour combien de temps encore.
func (l *Limiteur) Bloque(ip string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.parIP[ip]
	if !ok {
		return false, 0
	}
	now := l.maintenant()
	if now.Before(e.bloqueJusq) {
		return true, e.bloqueJusq.Sub(now)
	}
	return false, 0
}

// Echec enregistre un échec de connexion pour l'IP.
func (l *Limiteur) Echec(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.maintenant()
	e, ok := l.parIP[ip]
	if ok && now.Sub(e.dernier) > l.oubli {
		ok = false
	}
	if !ok {
		if len(l.parIP) >= l.maxIP {
			l.purgerVerrouille(now)
		}
		e = &etatIP{}
		l.parIP[ip] = e
	}
	if e.enCours > 0 {
		e.enCours--
	}
	e.echecs++
	e.dernier = now
	l.echecsRecents = append(l.echecsRecents, now)
	l.elaguerEchecsRecents(now)
	if e.echecs >= l.seuil {
		d := l.blocageBase
		for i := l.seuil; i < e.echecs && d < l.blocageMax; i++ {
			d *= 2
		}
		if d > l.blocageMax {
			d = l.blocageMax
		}
		e.bloqueJusq = now.Add(d)
	}
}

// Succes efface l'historique de l'IP après une connexion réussie et la
// mémorise comme adresse connue.
func (l *Limiteur) Succes(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.memoriserConnueVerrouille(ip, l.maintenant())
	if e, ok := l.parIP[ip]; ok && e.enCours > 1 {
		// D'autres tentatives sont encore en cours pour cette IP : on garde leur réservation.
		e.enCours--
		e.echecs = 0
		e.bloqueJusq = time.Time{}
		return
	}
	delete(l.parIP, ip)
}

// estConnueVerrouille indique si l'adresse s'est connectée avec succès
// depuis moins de dureeConnue.
func (l *Limiteur) estConnueVerrouille(ip string, now time.Time) bool {
	t, ok := l.connues[ip]
	if !ok {
		return false
	}
	if now.Sub(t) > l.dureeConnue {
		delete(l.connues, ip)
		return false
	}
	return true
}

// memoriserConnueVerrouille ajoute (ou rafraîchit) une adresse connue. Table
// pleine : les entrées expirées sont oubliées, puis la plus ancienne.
func (l *Limiteur) memoriserConnueVerrouille(ip string, now time.Time) {
	if _, ok := l.connues[ip]; !ok && len(l.connues) >= l.maxConnues {
		for k, t := range l.connues {
			if now.Sub(t) > l.dureeConnue {
				delete(l.connues, k)
			}
		}
		for len(l.connues) >= l.maxConnues {
			var plusAncienne string
			var tmin time.Time
			trouvee := false
			for k, t := range l.connues {
				if !trouvee || t.Before(tmin) {
					plusAncienne, tmin, trouvee = k, t, true
				}
			}
			delete(l.connues, plusAncienne)
		}
	}
	l.connues[ip] = now
}

// elaguerEchecsRecents oublie les échecs de plus d'une minute et ne garde
// que les plafondGlobal plus récents (seuls utiles pour décider d'un refus et
// de sa durée) : la liste reste bornée même sous un balayage massif.
func (l *Limiteur) elaguerEchecsRecents(now time.Time) {
	limite := now.Add(-time.Minute)
	i := 0
	for i < len(l.echecsRecents) && !l.echecsRecents[i].After(limite) {
		i++
	}
	if surplus := len(l.echecsRecents) - i - l.plafondGlobal; surplus > 0 {
		i += surplus
	}
	if i > 0 {
		// Copie dans une nouvelle tranche : l'ancien tableau est libéré.
		l.echecsRecents = append(make([]time.Time, 0, l.plafondGlobal), l.echecsRecents[i:]...)
	}
}

// purgerVerrouille libère de la place dans parIP (appelée quand la table est
// pleine). Coût amorti : quand elle trie, elle retire un dixième de la table.
func (l *Limiteur) purgerVerrouille(now time.Time) {
	for k, e := range l.parIP {
		if e.enCours == 0 && now.Sub(e.dernier) > l.oubli && !now.Before(e.bloqueJusq) {
			delete(l.parIP, k)
		}
	}
	// Si la table reste pleine (attaque massive), on retire les entrées non
	// bloquées les plus anciennes (un dixième de la table), jamais les autres.
	if len(l.parIP) < l.maxIP {
		return
	}
	type cand struct {
		cle     string
		dernier time.Time
	}
	var cands []cand
	for k, e := range l.parIP {
		if e.enCours == 0 && !now.Before(e.bloqueJusq) {
			cands = append(cands, cand{k, e.dernier})
		}
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].dernier.Before(cands[j].dernier) })
	n := l.maxIP / 10
	if n < 1 {
		n = 1
	}
	if len(cands) < n {
		// Presque toutes les entrées sont bloquées (balayage depuis de
		// nombreuses adresses) : on retire aussi les plus anciennes entrées
		// bloquées, pour que la mémoire reste bornée. Le plafond global
		// d'échecs continue de freiner l'attaquant.
		cands = cands[:0]
		for k, e := range l.parIP {
			if e.enCours == 0 {
				cands = append(cands, cand{k, e.dernier})
			}
		}
		sort.Slice(cands, func(i, j int) bool { return cands[i].dernier.Before(cands[j].dernier) })
	}
	for i := 0; i < len(cands) && i < n; i++ {
		delete(l.parIP, cands[i].cle)
	}
}
