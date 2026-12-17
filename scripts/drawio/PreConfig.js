/*
 * Configuration de draw.io pour le serveur de notes (remplace js/PreConfig.js
 * de draw.io ; chargé après js/bootstrap.js et avant js/app.min.js).
 *
 * But : éditeur embarqué (embed=1, protocole JSON) sans AUCUN appel à un
 * service en ligne. La politique de sécurité du contenu (CSP) du serveur
 * bloque de toute façon toute ressource externe ; ces réglages évitent que
 * draw.io les tente et propose des fonctions qui ne peuvent pas marcher.
 */
(function()
{
	var p = window.urlParams;

	// Paramètres imposés, quelle que soit l'adresse du cadre (urlParams est
	// lu par le code de draw.io après ce fichier).
	p['embed'] = '1';
	p['proto'] = 'json';
	// lockdown + stealth : aucune requête vers les serveurs de draw.io,
	// désactive Google Drive, OneDrive, GitHub, GitLab, Trello, Microsoft 365.
	p['lockdown'] = '1';
	p['stealth'] = '1';
	p['gapi'] = '0';
	p['picker'] = '0';
	p['od'] = '0';
	p['gh'] = '0';
	p['gl'] = '0';
	p['tr'] = '0';
	p['ms365'] = '0';
	// Pas de service worker (application en ligne uniquement), pas d'extensions.
	p['pwa'] = '0';
	p['plugins'] = '0';
	// Formules (MathJax) non incluses dans les fichiers servis.
	p['math'] = '0';
	// Langues servies : anglais (textes de base), français, espagnol, allemand.
	// Toute autre valeur revient à l'anglais.
	var langues = { 'en': 1, 'fr': 1, 'es': 1, 'de': 1 };
	p['lang'] = langues[p['lang']] === 1 ? p['lang'] : 'en';
	document.documentElement.lang = p['lang'];
	// Pas d'écran d'accueil ni de choix de stockage.
	p['splash'] = '0';
	delete p['p'];
	delete p['configure'];
	delete p['dev'];
	delete p['offline'];
	delete p['enableSW'];
	delete p['fast-sync'];
	delete p['rt'];
	delete p['client'];
	delete p['gitlab'];
	delete p['gitlab-id'];
	delete p['gapi-stealth'];

	var base = window.location.origin + window.location.pathname.substring(0,
		window.location.pathname.lastIndexOf('/') + 1);

	window.DRAWIO_PUBLIC_BUILD = true;
	// Pas de service d'export en ligne : l'export PDF passe par l'impression.
	window.EXPORT_URL = null;
	// Adresses de draw.io remplacées par celle de ce serveur.
	window.DRAWIO_BASE_URL = base.replace(/\/$/, '');
	window.DRAWIO_SERVER_URL = base;
	window.DRAWIO_LIGHTBOX_URL = base.replace(/\/$/, '');
	window.DRAWIO_VIEWER_URL = null;
	window.DRAWIO_LOG_URL = '';
	window.NOTIFICATIONS_URL = null;
	window.GENERATE_URL = base + 'indisponible';
	window.RT_WEBSOCKET_URL = 'wss://invalid.invalid/';
	window.DRAW_MATH_URL = 'math4/es5';
	window.ALLOW_CUSTOM_PLUGINS = false;
	window.PLUGINS_BASE_PATH = '';

	window.DRAWIO_CONFIG = {
		// Pas de nom de serveur ni de navigateur écrit dans les fichiers.
		compact: true,
		// Aucune fonction d'IA (services externes de génération de diagrammes).
		enableAi: false,
		enableChatGpt: false,
		enableAiClipboard: false,
		// Pas de lien d'export vers diagrams.net.
		enableExportUrl: false,
		// Pas de police téléchargée depuis Google.
		enableLocalFonts: false,
		// Pas de bibliothèques ouvertes depuis une adresse.
		enableCustomLibraries: false
	};

	// Pas de synchronisation en temps réel (fichier unique, enregistré par l'application).
	p['sync'] = 'manual';
})();
