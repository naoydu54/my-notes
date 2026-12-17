package web

import (
	"net/http"
	"strconv"
	"strings"

	"notes-app/server/internal/auth"
	"notes-app/server/internal/fichiers"
)

// Langues des messages d'erreur renvoyés à l'interface ({"erreur": …}).
// Le français est la langue de référence : les messages sont écrits en
// français dans le code, puis traduits juste avant l'envoi selon la langue
// de la requête. Les journaux du serveur restent en français.
const (
	langueFR = "fr"
	langueEN = "en"
	langueES = "es"
	langueDE = "de"
)

// languesConnues : langues prises en charge, dans l'ordre de référence.
var languesConnues = []string{langueFR, langueEN, langueES, langueDE}

// traduction : un message en français et ses traductions. Un message peut
// contenir une seule variable « %s » (valeur recopiée telle quelle).
type traduction struct {
	fr, en, es, de string
}

func (t traduction) dans(langue string) string {
	switch langue {
	case langueEN:
		return t.en
	case langueES:
		return t.es
	case langueDE:
		return t.de
	}
	return t.fr
}

// catalogueErreurs : messages destinés à l'utilisateur. Un message absent du
// catalogue est renvoyé en français (jamais vide, jamais d'erreur).
var catalogueErreurs = []traduction{
	// Requêtes, protections, serveur.
	{"Format de requête attendu : JSON.", "JSON request expected.", "Se esperaba una solicitud JSON.", "JSON-Anfrage erwartet."},
	{"Requête trop volumineuse.", "Request too large.", "Solicitud demasiado grande.", "Anfrage zu groß."},
	{"Requête trop volumineuse (1 Mio au plus).", "Request too large (1 MiB at most).", "Solicitud demasiado grande (1 MiB como máximo).", "Anfrage zu groß (höchstens 1 MiB)."},
	{"Requête invalide.", "Invalid request.", "Solicitud no válida.", "Ungültige Anfrage."},
	{"Requête illisible.", "Unreadable request.", "Solicitud ilegible.", "Anfrage nicht lesbar."},
	{"Ressource inconnue.", "Unknown resource.", "Recurso desconocido.", "Unbekannte Ressource."},
	{"Erreur interne.", "Internal error.", "Error interno.", "Interner Fehler."},
	{"Erreur lors de l'accès aux fichiers.", "Error while accessing files.", "Error al acceder a los archivos.", "Fehler beim Zugriff auf die Dateien."},
	{"Origine de la requête non autorisée.", "Request origin not allowed.", "Origen de la solicitud no autorizado.", "Herkunft der Anfrage nicht erlaubt."},
	{"Connexion requise.", "Sign-in required.", "Es necesario iniciar sesión.", "Anmeldung erforderlich."},
	{"Serveur occupé, réessayez dans un instant.", "Server busy, try again in a moment.", "Servidor ocupado, vuelve a intentarlo en un momento.", "Server ausgelastet, bitte versuchen Sie es gleich noch einmal."},
	{"Serveur occupé par d'autres enregistrements volumineux, réessayez dans un instant.", "Server busy with other large saves, try again in a moment.", "Servidor ocupado con otros guardados grandes, vuelve a intentarlo en un momento.", "Server mit anderen großen Speichervorgängen ausgelastet, bitte versuchen Sie es gleich noch einmal."},
	{"Serveur occupé par d'autres lectures volumineuses, réessayez dans un instant.", "Server busy with other large reads, try again in a moment.", "Servidor ocupado con otras lecturas grandes, vuelve a intentarlo en un momento.", "Server mit anderen großen Lesevorgängen ausgelastet, bitte versuchen Sie es gleich noch einmal."},
	{"Trop de tentatives. Réessayez dans %s.", "Too many attempts. Try again in %s.", "Demasiados intentos. Vuelve a intentarlo en %s.", "Zu viele Versuche. Versuchen Sie es in %s erneut."},
	{"La recherche doit contenir au moins 2 caractères.", "The search must contain at least 2 characters.", "La búsqueda debe tener al menos 2 caracteres.", "Die Suche muss mindestens 2 Zeichen enthalten."},
	{"Trop de liens à résoudre en une fois (200 au plus).", "Too many links to resolve at once (200 at most).", "Demasiados enlaces para resolver de una vez (200 como máximo).", "Zu viele Links auf einmal aufzulösen (höchstens 200)."},

	// Connexion, connecteur IA.
	{"Identifiant, mot de passe ou code incorrect.", "Incorrect username, password or code.", "Usuario, contraseña o código incorrectos.", "Benutzername, Passwort oder Code falsch."},
	{"Mot de passe ou code incorrect.", "Incorrect password or code.", "Contraseña o código incorrectos.", "Passwort oder Code falsch."},
	{messageCodeDejaUtilise, "This code has just been used: wait for the next code (30 s at most).", "Este código ya se acaba de usar: espere al código siguiente (30 s como máximo).", "Dieser Code wurde gerade schon verwendet: Warten Sie auf den nächsten Code (höchstens 30 s)."},
	{"Seule la méthode POST est acceptée.", "Only the POST method is accepted.", "Solo se acepta el método POST.", "Nur die Methode POST wird akzeptiert."},
	{"Clé de connecteur manquante (en-tête « Authorization: Bearer <clé> »).", "Missing connector key (“Authorization: Bearer <key>” header).", "Falta la clave del conector (cabecera «Authorization: Bearer <clave>»).", "Connector-Schlüssel fehlt (Header „Authorization: Bearer <Schlüssel>“)."},
	{"Clé de connecteur inconnue ou révoquée.", "Unknown or revoked connector key.", "Clave de conector desconocida o revocada.", "Unbekannter oder widerrufener Connector-Schlüssel."},
	{"Version du protocole MCP non prise en charge.", "Unsupported MCP protocol version.", "Versión del protocolo MCP no compatible.", "Nicht unterstützte Version des MCP-Protokolls."},

	// Appareils connectés, clés d'accès.
	{"Session introuvable (déjà fermée ?).", "Session not found (already closed?).", "Sesión no encontrada (¿ya cerrada?).", "Sitzung nicht gefunden (bereits beendet?)."},
	{"Clés d'accès indisponibles sur ce serveur.", "Passkeys are not available on this server.", "Las llaves de acceso no están disponibles en este servidor.", "Passkeys sind auf diesem Server nicht verfügbar."},
	{auth.ErrDefiInconnu.Error(), "Request expired or already used: start again.", "Solicitud caducada o ya utilizada: vuelve a empezar.", "Anfrage abgelaufen oder bereits verwendet: Bitte erneut beginnen."},
	{auth.ErrCleAccesRefusee.Error(), "Passkey refused.", "Llave de acceso rechazada.", "Passkey abgelehnt."},
	{auth.ErrCleAccesIntrouvable.Error(), "Passkey not found.", "Llave de acceso no encontrada.", "Passkey nicht gefunden."},
	{auth.ErrTropDeClesAcces.Error(), "Too many passkeys: 20 at most; delete some first.", "Demasiadas llaves de acceso: 20 como máximo; elimina alguna primero.", "Zu viele Passkeys: höchstens 20; löschen Sie zuerst einige."},
	{auth.ErrNomCleAccesInvalide.Error(), "Invalid name: 60 characters at most, no invisible characters.", "Nombre no válido: 60 caracteres como máximo, sin caracteres invisibles.", "Ungültiger Name: höchstens 60 Zeichen, keine unsichtbaren Zeichen."},

	// Partage.
	{"Durée invalide : choisissez « 1j » (1 jour), « 7j » (7 jours), « 30j » (30 jours) ou « illimite » (sans limite).", "Invalid duration: choose “1j” (1 day), “7j” (7 days), “30j” (30 days) or “illimite” (no limit).", "Duración no válida: elija «1j» (1 día), «7j» (7 días), «30j» (30 días) o «illimite» (sin límite).", "Ungültige Dauer: wählen Sie „1j“ (1 Tag), „7j“ (7 Tage), „30j“ (30 Tage) oder „illimite“ (unbegrenzt)."},
	{messagePartageInconnu, "This share link does not exist or has expired.", "Este enlace para compartir no existe o ha caducado.", "Dieser Freigabelink existiert nicht oder ist abgelaufen."},
	{"Fichier introuvable.", "File not found.", "Archivo no encontrado.", "Datei nicht gefunden."},

	// Téléversement.
	{"Nom de fichier manquant ou mal encodé (en-tête X-Nom-Fichier).", "Missing or badly encoded file name (X-Nom-Fichier header).", "Nombre de archivo ausente o mal codificado (cabecera X-Nom-Fichier).", "Dateiname fehlt oder ist falsch kodiert (Header X-Nom-Fichier)."},
	{"Dossier mal encodé (en-tête X-Dossier).", "Badly encoded folder (X-Dossier header).", "Carpeta mal codificada (cabecera X-Dossier).", "Ordner falsch kodiert (Header X-Dossier)."},
	{"Type de fichier non accepté : png, jpg, jpeg, gif, webp, svg ou pdf uniquement.", "File type not accepted: png, jpg, jpeg, gif, webp, svg or pdf only.", "Tipo de archivo no aceptado: solo png, jpg, jpeg, gif, webp, svg o pdf.", "Dateityp nicht akzeptiert: nur png, jpg, jpeg, gif, webp, svg oder pdf."},
	{"Lecture du fichier envoyé impossible.", "Could not read the uploaded file.", "No se pudo leer el archivo enviado.", "Die hochgeladene Datei konnte nicht gelesen werden."},
	{"Le fichier envoyé est vide.", "The uploaded file is empty.", "El archivo enviado está vacío.", "Die hochgeladene Datei ist leer."},
	{"Le contenu du fichier ne correspond pas à son extension (%s).", "The file content does not match its extension (%s).", "El contenido del archivo no coincide con su extensión (%s).", "Der Dateiinhalt passt nicht zu seiner Endung (%s)."},
	{"Fichier trop volumineux (%s Mo au plus).", "File too large (%s MB at most).", "Archivo demasiado grande (%s MB como máximo).", "Datei zu groß (höchstens %s MB)."},

	// Cases à cocher, préférences.
	{"Requête invalide : « ligne », « attendu » et « cochee » sont obligatoires.", "Invalid request: “ligne”, “attendu” and “cochee” are required.", "Solicitud no válida: «ligne», «attendu» y «cochee» son obligatorios.", "Ungültige Anfrage: „ligne“, „attendu“ und „cochee“ sind Pflichtfelder."},
	{"Requête invalide : « preferences » et « version » sont obligatoires.", "Invalid request: “preferences” and “version” are required.", "Solicitud no válida: «preferences» y «version» son obligatorios.", "Ungültige Anfrage: „preferences“ und „version“ sind Pflichtfelder."},

	// draw.io (texte brut).
	{"L'éditeur de diagrammes draw.io n'est pas installé sur ce serveur.", "The draw.io diagram editor is not installed on this server.", "El editor de diagramas draw.io no está instalado en este servidor.", "Der Diagrammeditor draw.io ist auf diesem Server nicht installiert."},
	{"Version de draw.io inconnue : rechargez la page.", "Unknown draw.io version: reload the page.", "Versión de draw.io desconocida: recarga la página.", "Unbekannte draw.io-Version: Laden Sie die Seite neu."},
	{"Fichier de draw.io illisible.", "Unreadable draw.io file.", "Archivo de draw.io ilegible.", "draw.io-Datei nicht lesbar."},

	// Service de fichiers : erreurs de référence.
	{fichiers.ErrCheminInvalide.Error(), "Invalid path.", "Ruta no válida.", "Ungültiger Pfad."},
	{fichiers.ErrIntrouvable.Error(), "File or folder not found.", "Archivo o carpeta no encontrados.", "Datei oder Ordner nicht gefunden."},
	{fichiers.ErrExisteDeja.Error(), "A file or folder already exists at this location.", "Ya existe un archivo o una carpeta en esta ubicación.", "An diesem Ort gibt es bereits eine Datei oder einen Ordner."},
	{fichiers.ErrTropGros.Error(), "File too large (10 MiB at most).", "Archivo demasiado grande (10 MiB como máximo).", "Datei zu groß (höchstens 10 MiB)."},
	{fichiers.ErrEstUnDossier.Error(), "This path is a folder, not a file.", "Esta ruta es una carpeta, no un archivo.", "Dieser Pfad ist ein Ordner, keine Datei."},
	{fichiers.ErrNonPrisEnCharge.Error(), "Symbolic links and special files are not supported.", "Los enlaces simbólicos y los archivos especiales no son compatibles.", "Symbolische Links und Spezialdateien werden nicht unterstützt."},
	{fichiers.ErrNomInterdit.Error(),
		"Name refused: the characters " + fichiers.CaracteresInterdits + " and invisible characters are not allowed in a name (they would break links between notes).",
		"Nombre rechazado: los caracteres " + fichiers.CaracteresInterdits + " y los caracteres invisibles no se permiten en un nombre (romperían los enlaces entre notas).",
		"Name abgelehnt: Die Zeichen " + fichiers.CaracteresInterdits + " und unsichtbare Zeichen sind in einem Namen nicht erlaubt (sie würden Links zwischen Notizen zerstören)."},
	{fichiers.ErrOccupe.Error(), "A search is already running, try again in a moment.", "Ya hay una búsqueda en curso, vuelve a intentarlo en un momento.", "Es läuft bereits eine Suche, bitte versuchen Sie es gleich noch einmal."},
	{fichiers.ErrDemandeInvalide.Error(), "Invalid request.", "Solicitud no válida.", "Ungültige Anfrage."},
	{fichiers.ErrPreferencesInvalides.Error(), "Invalid preferences.", "Preferencias no válidas.", "Ungültige Einstellungen."},
	{fichiers.MessageNoteChangee, "The note has changed: reload it.", "La nota ha cambiado: recárgala.", "Die Notiz wurde geändert: Laden Sie sie neu."},
	{(&fichiers.ErreurConflit{}).Error(), "The note was changed elsewhere since it was opened.", "La nota se modificó en otro lugar desde que se abrió.", "Die Notiz wurde seit dem Öffnen anderswo geändert."},
	{(&fichiers.ErreurConflitPreferences{}).Error(), "Preferences were changed from another device.", "Las preferencias se modificaron desde otro dispositivo.", "Die Einstellungen wurden auf einem anderen Gerät geändert."},

	// Précisions entre parenthèses (« Demande invalide. (précision) »).
	{"chemin vide", "empty path", "ruta vacía", "leerer Pfad"},
	{"chemin trop long", "path too long", "ruta demasiado larga", "Pfad zu lang"},
	{"encodage invalide", "invalid encoding", "codificación no válida", "ungültige Kodierung"},
	{"chemin absolu interdit", "absolute path not allowed", "ruta absoluta no permitida", "absoluter Pfad nicht erlaubt"},
	{"barre oblique inverse interdite", "backslash not allowed", "barra invertida no permitida", "Backslash nicht erlaubt"},
	{"composant vide", "empty path component", "componente vacío", "leerer Pfadbestandteil"},
	{"« . » et « .. » interdits", "“.” and “..” not allowed", "«.» y «..» no permitidos", "„.“ und „..“ nicht erlaubt"},
	{"les noms commençant par « . » sont réservés", "names starting with “.” are reserved", "los nombres que empiezan por «.» están reservados", "mit „.“ beginnende Namen sind reserviert"},
	{"dossier technique du NAS (@eaDir, #recycle, #snapshot)", "NAS system folder (@eaDir, #recycle, #snapshot)", "carpeta técnica del NAS (@eaDir, #recycle, #snapshot)", "Systemordner des NAS (@eaDir, #recycle, #snapshot)"},
	{"nom trop long", "name too long", "nombre demasiado largo", "Name zu lang"},
	{"caractère de contrôle interdit", "control character not allowed", "carácter de control no permitido", "Steuerzeichen nicht erlaubt"},
	{"chemin non valide", "invalid path", "ruta no válida", "ungültiger Pfad"},
	{"un élément du chemin n'est pas un dossier", "part of the path is not a folder", "un elemento de la ruta no es una carpeta", "ein Teil des Pfads ist kein Ordner"},
	{"recherche trop courte", "search too short", "búsqueda demasiado corta", "Suche zu kurz"},
	{"un dossier ne peut pas être déplacé dans lui-même", "a folder cannot be moved into itself", "una carpeta no se puede mover dentro de sí misma", "ein Ordner kann nicht in sich selbst verschoben werden"},
	{"le nom ne doit pas contenir « / »", "the name must not contain “/”", "el nombre no debe contener «/»", "der Name darf kein „/“ enthalten"},
	{"la destination n'est pas un dossier", "the destination is not a folder", "el destino no es una carpeta", "das Ziel ist kein Ordner"},
	{fichiers.PrecisionEspaces, "a name cannot start or end with a space", "un nombre no puede empezar ni terminar con un espacio", "ein Name darf nicht mit einem Leerzeichen beginnen oder enden"},
	{fichiers.PrecisionFormeUnicode, "an item with the same name already exists, with accents encoded differently", "ya existe un elemento con el mismo nombre, con los acentos codificados de otra forma", "ein Element mit demselben Namen existiert bereits, mit anders kodierten Akzenten"},
	{"l'élément doit être dans la corbeille", "the item must be in the trash", "el elemento debe estar en la papelera", "das Element muss im Papierkorb liegen"},
	{"JSON mal formé ou clé inconnue", "malformed JSON or unknown key", "JSON mal formado o clave desconocida", "fehlerhaftes JSON oder unbekannter Schlüssel"},
	{"données après le JSON", "data after the JSON", "datos después del JSON", "Daten nach dem JSON"},
	{"objet attendu", "object expected", "se esperaba un objeto", "Objekt erwartet"},
	{"dossier d'ordre invalide", "invalid order folder", "carpeta de orden no válida", "ungültiger Ordner in der Reihenfolge"},
	{"nom invalide dans l'ordre", "invalid name in the order", "nombre no válido en el orden", "ungültiger Name in der Reihenfolge"},
	{"favori invalide", "invalid favorite", "favorito no válido", "ungültiger Favorit"},
	{"réglage du journal invalide", "invalid daily note setting", "ajuste de la nota diaria no válido", "ungültige Einstellung der Tagesnotiz"},
	{"dossier des modèles invalide", "invalid templates folder", "carpeta de plantillas no válida", "ungültiger Vorlagenordner"},
	{"plus de 5000 entrées", "more than 5000 entries", "más de 5000 entradas", "mehr als 5000 Einträge"},
	{"256 Kio au plus", "256 KiB at most", "256 KiB como máximo", "höchstens 256 KiB"},
	{"tri inconnu : pertinence, date ou nom", "unknown sort: pertinence, date or nom", "orden desconocido: pertinence, date o nom", "unbekannte Sortierung: pertinence, date oder nom"},
	{"nom de la clé manquant", "key name missing", "falta el nombre de la clave", "Name des Schlüssels fehlt"},
	{"nom de la clé trop long : %s caractères au plus", "key name too long: %s characters at most", "nombre de la clave demasiado largo: %s caracteres como máximo", "Name des Schlüssels zu lang: höchstens %s Zeichen"},
	{"caractère invisible ou de contrôle dans le nom", "invisible or control character in the name", "carácter invisible o de control en el nombre", "unsichtbares oder Steuerzeichen im Namen"},
	{"trop de clés de connecteur : %s au plus ; révoquez-en d'abord", "too many connector keys: %s at most; revoke some first", "demasiadas claves de conector: %s como máximo; revoca alguna primero", "zu viele Connector-Schlüssel: höchstens %s; widerrufen Sie zuerst einige"},
	{"droits : lecture ou ecriture", "access: lecture or ecriture", "permisos: lecture o ecriture", "Rechte: lecture oder ecriture"},
	{"le dossier ne concerne que les clés en écriture", "the folder only applies to write keys", "la carpeta solo se aplica a las claves de escritura", "der Ordner gilt nur für Schlüssel mit Schreibrecht"},
	{"« %s » n'est pas un dossier", "“%s” is not a folder", "«%s» no es una carpeta", "„%s“ ist kein Ordner"},
	{"Le dossier « %s » n'existe pas : créez-le d'abord.", "The folder “%s” does not exist: create it first.", "La carpeta «%s» no existe: créala primero.", "Der Ordner „%s“ existiert nicht: Legen Sie ihn zuerst an."},
	{"« %s » n'est pas un dossier.", "“%s” is not a folder.", "«%s» no es una carpeta.", "„%s“ ist kein Ordner."},
	{"seules les notes .md peuvent être complétées", "only .md notes can be appended to", "solo se puede añadir texto a notas .md", "nur an .md-Notizen kann Text angefügt werden"},
	{"texte non UTF-8", "text is not UTF-8", "texto no UTF-8", "Text nicht UTF-8"},
	{"texte à ajouter vide", "text to append is empty", "el texto que añadir está vacío", "anzufügender Text ist leer"},
	{"identifiant de version invalide", "invalid version identifier", "identificador de versión no válido", "ungültige Versionskennung"},
	{"seules les notes .md ont des cases à cocher", "only .md notes have checkboxes", "solo las notas .md tienen casillas", "nur .md-Notizen haben Kontrollkästchen"},
	{"cette ligne n'est pas une case à cocher, ou elle est dans un bloc de code", "this line is not a checkbox, or it is inside a code block", "esta línea no es una casilla o está dentro de un bloque de código", "diese Zeile ist kein Kontrollkästchen oder steht in einem Codeblock"},
	{"étiquette manquante", "tag missing", "falta la etiqueta", "Tag fehlt"},
	{"trop de partages actifs : %s au plus ; arrêtez-en d'abord", "too many active shares: %s at most; stop some first", "demasiados enlaces activos: %s como máximo; detén alguno primero", "zu viele aktive Freigaben: höchstens %s; beenden Sie zuerst einige"},
	{"seules les notes .md peuvent être partagées", "only .md notes can be shared", "solo se pueden compartir notas .md", "nur .md-Notizen können freigegeben werden"},
	{"ce partage n'est pas à confirmer", "this share does not need confirming", "este enlace no está pendiente de confirmación", "diese Freigabe muss nicht bestätigt werden"},
}

// Index du catalogue : messages exacts et modèles à une variable « %s ».
var (
	messagesExacts = map[string]traduction{}
	modeles        []traduction
)

func init() {
	for _, t := range catalogueErreurs {
		if strings.Contains(t.fr, "%s") {
			modeles = append(modeles, t)
		} else {
			messagesExacts[t.fr] = t
		}
	}
}

// traduireMessage traduit un message d'erreur rédigé en français. Formes
// reconnues : message exact, modèle à une variable, et « Message. (précision) »
// (forme produite par fmt.Errorf("%w (…)") dans le service de fichiers), dont
// les deux parties sont traduites séparément. Inconnu : renvoyé tel quel.
func traduireMessage(langue, message string) string {
	if langue == langueFR {
		return message
	}
	if t, ok := traduireSimple(langue, message); ok {
		return t
	}
	if i := strings.Index(message, " ("); i > 0 && strings.HasSuffix(message, ")") {
		base, precision := message[:i], message[i+2:len(message)-1]
		tb, okb := traduireSimple(langue, base)
		tp, okp := traduireSimple(langue, precision)
		if okb && okp {
			return tb + " (" + tp + ")"
		}
	}
	return message
}

func traduireSimple(langue, message string) (string, bool) {
	if t, ok := messagesExacts[message]; ok {
		return t.dans(langue), true
	}
	for _, t := range modeles {
		avant, apres, _ := strings.Cut(t.fr, "%s")
		if len(message) > len(avant)+len(apres) && strings.HasPrefix(message, avant) && strings.HasSuffix(message, apres) {
			valeur := message[len(avant) : len(message)-len(apres)]
			return strings.Replace(t.dans(langue), "%s", valeur, 1), true
		}
	}
	return "", false
}

// langueRequete : langue des messages renvoyés. L'en-tête X-Langue (envoyé
// par l'interface, selon le choix fait dans les réglages) prime ; sinon
// Accept-Language ; sinon (ou langue non prise en charge) le français.
func langueRequete(r *http.Request) string {
	if r == nil {
		return langueFR
	}
	if l := languePrincipale(r.Header.Get("X-Langue")); l != "" {
		return l
	}
	return langueAcceptee(r.Header.Get("Accept-Language"))
}

// languePrincipale ramène « en-US » à « en » si la langue est prise en charge.
func languePrincipale(etiquette string) string {
	etiquette = strings.ToLower(strings.TrimSpace(etiquette))
	principale, _, _ := strings.Cut(etiquette, "-")
	for _, l := range languesConnues {
		if principale == l {
			return l
		}
	}
	return ""
}

// langueAcceptee choisit, dans Accept-Language, la langue prise en charge de
// plus forte préférence (q) ; à préférence égale, la première citée.
func langueAcceptee(entete string) string {
	meilleure, meilleurQ := langueFR, 0.0
	for _, element := range strings.Split(entete, ",") {
		etiquette, parametres, _ := strings.Cut(element, ";")
		l := languePrincipale(etiquette)
		if l == "" {
			continue
		}
		q := 1.0
		if p, ok := strings.CutPrefix(strings.TrimSpace(parametres), "q="); ok {
			v, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
			if err != nil || v < 0 || v > 1 {
				continue
			}
			q = v
		}
		if q > meilleurQ {
			meilleure, meilleurQ = l, q
		}
	}
	return meilleure
}

// messagePour : message d'erreur dans la langue de la requête.
func messagePour(r *http.Request, message string) string {
	return traduireMessage(langueRequete(r), message)
}
