package auth

import (
	"net/netip"
	"strings"
)

// Description de l'appareil d'une session ou d'une connexion, pour les
// listes « appareils connectés » et « historique des connexions ».
//
// L'analyse du User-Agent est volontairement simple : elle ne renvoie que des
// libellés tirés d'une liste fixe (jamais un extrait du User-Agent, qui est
// fourni par le client), et rien n'est enregistré du User-Agent lui-même.

// longueurMaxUA : seul le début du User-Agent est examiné.
const longueurMaxUA = 512

// DecrireAppareil renvoie le système et le navigateur reconnus dans le
// User-Agent ("" quand ils ne sont pas reconnus).
func DecrireAppareil(ua string) (systeme, navigateur string) {
	if len(ua) > longueurMaxUA {
		ua = ua[:longueurMaxUA]
	}
	contient := func(m string) bool { return strings.Contains(ua, m) }

	switch {
	case contient("iPhone"):
		systeme = "iPhone"
	case contient("iPad"):
		systeme = "iPad"
	case contient("Android"):
		systeme = "Android"
	case contient("Windows"):
		systeme = "Windows"
	case contient("CrOS"):
		systeme = "ChromeOS"
	case contient("Macintosh"), contient("Mac OS X"):
		// iPadOS se présente aussi comme un Mac : impossible à distinguer ici.
		systeme = "Mac"
	case contient("Linux"), contient("X11"):
		systeme = "Linux"
	}

	switch {
	case strings.HasPrefix(ua, "curl/"):
		navigateur = "curl"
	case contient("Edg/"), contient("EdgA/"), contient("EdgiOS/"):
		navigateur = "Edge"
	case contient("OPR/"), contient("OPiOS/"):
		navigateur = "Opera"
	case contient("SamsungBrowser/"):
		navigateur = "Samsung Internet"
	case contient("Firefox/"), contient("FxiOS/"):
		navigateur = "Firefox"
	case contient("CriOS/"), contient("Chrome/"), contient("Chromium/"):
		navigateur = "Chrome"
	case contient("Safari/"), systeme == "iPhone" || systeme == "iPad":
		// Sur iPhone et iPad, l'application installée (PWA) n'annonce pas
		// toujours « Safari/ » : c'est tout de même WebKit/Safari.
		if contient("AppleWebKit/") || contient("Safari/") {
			navigateur = "Safari"
		}
	}
	return systeme, navigateur
}

// MasquerIP renvoie une forme approximative de l'adresse : en IPv4, le
// dernier octet est masqué (« 203.0.113.x ») ; en IPv6, seul le préfixe /48
// est gardé (« 2001:db8:1234::/48 »). Seule cette forme est enregistrée.
// Adresse illisible : "".
func MasquerIP(ip string) string {
	a, err := netip.ParseAddr(strings.TrimSpace(ip))
	if err != nil {
		return ""
	}
	a = a.Unmap().WithZone("")
	if a.Is4() {
		o := a.As4()
		p := netip.AddrFrom4([4]byte{o[0], o[1], o[2], 0}).String()
		return strings.TrimSuffix(p, ".0") + ".x"
	}
	p, err := a.Prefix(48)
	if err != nil {
		return ""
	}
	return p.String()
}
