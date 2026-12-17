/*
 * Réglages appliqués après le chargement de draw.io (remplace js/PostConfig.js
 * de draw.io ; exécuté avant le démarrage de l'éditeur).
 */
(function()
{
	window.ICONSEARCH_PATH = null;
	window.ICON_SERVICE_PATH = null;

	if (typeof Editor !== 'undefined')
	{
		// Polices Google (fonts.googleapis.com) : non proposées.
		Editor.enableWebFonts = false;
		Editor.enableRealtime = false;
		Editor.enableRealtimeCache = false;
		Editor.enableExportUrl = false;
		Editor.enableAi = false;
		Editor.enableServiceWorker = false;
		Editor.iconfinderCacheUrl = null;
		Editor.aristaCacheUrl = null;
	}

	if (typeof EditorUi !== 'undefined')
	{
		EditorUi.enableLogging = false;
		EditorUi.enableDrafts = false;
	}

	if (typeof App !== 'undefined')
	{
		App.pluginsLoaded = App.pluginsLoaded || {};
	}
})();
