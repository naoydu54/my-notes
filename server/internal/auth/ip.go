package auth

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// IPReelle détermine l'adresse du client.
//
// X-Forwarded-For n'est lu QUE si la connexion vient d'un proxy de confiance.
// On parcourt alors la liste de droite à gauche en sautant les proxys de
// confiance : la première adresse restante est celle du client (les entrées
// plus à gauche peuvent avoir été forgées par le client lui-même).
func IPReelle(r *http.Request, confiance []netip.Prefix) string {
	ip, _ := IPReelleDetail(r, confiance)
	return ip
}

// IPReelleDetail fait comme IPReelle et indique en plus si la requête venait
// d'un proxy de confiance sans X-Forwarded-For exploitable (proxy mal réglé :
// tous les clients partageraient alors l'adresse du proxy).
func IPReelleDetail(r *http.Request, confiance []netip.Prefix) (string, bool) {
	distante := adresseDistante(r.RemoteAddr)
	if !distante.IsValid() {
		return r.RemoteAddr, false
	}
	if !dansListe(distante, confiance) {
		return distante.String(), false
	}
	valeurs := r.Header.Values("X-Forwarded-For")
	var adresses []string
	for _, v := range valeurs {
		for _, a := range strings.Split(v, ",") {
			adresses = append(adresses, strings.TrimSpace(a))
		}
	}
	for i := len(adresses) - 1; i >= 0; i-- {
		a, err := netip.ParseAddr(adresses[i])
		if err != nil {
			// Entrée illisible : on ne peut pas remonter plus loin de façon fiable.
			break
		}
		a = a.Unmap()
		if !dansListe(a, confiance) {
			return a.String(), false
		}
	}
	return distante.String(), true
}

func adresseDistante(remote string) netip.Addr {
	hote, _, err := net.SplitHostPort(remote)
	if err != nil {
		hote = remote
	}
	a, err := netip.ParseAddr(hote)
	if err != nil {
		return netip.Addr{}
	}
	return a.Unmap()
}

func dansListe(a netip.Addr, liste []netip.Prefix) bool {
	for _, p := range liste {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// CleLimitation renvoie la clé utilisée pour limiter les tentatives : l'adresse
// elle-même en IPv4, le préfixe /64 en IPv6 (un abonné dispose en général d'un
// /64 entier, il pourrait sinon changer d'adresse à chaque essai).
func CleLimitation(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	a = a.Unmap()
	if a.Is4() {
		return a.String()
	}
	p, err := a.Prefix(64)
	if err != nil {
		return a.String()
	}
	return p.String()
}
