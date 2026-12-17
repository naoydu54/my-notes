package web

import (
	"strings"

	"notes-app/server/internal/courriel"
)

// Textes des e-mails envoyés au propriétaire, dans les 4 langues. Aucun
// secret n'y figure, sauf le lien de récupération lui-même (usage unique,
// 15 minutes).

func selonLangue(langue string, t traduction) string { return t.dans(langue) }

func remplacer(s string, paires ...string) string { return strings.NewReplacer(paires...).Replace(s) }

// messageLien : lien de récupération du mot de passe.
func messageLien(langue, lien, ip string) courriel.Message {
	sujet := selonLangue(langue, traduction{
		"Notes : réinitialiser votre mot de passe",
		"Notes: reset your password",
		"Notes: restablecer su contraseña",
		"Notes: Passwort zurücksetzen",
	})
	texte := selonLangue(langue, traduction{
		"Bonjour,\n\nUne réinitialisation du mot de passe de votre application Notes a été demandée (adresse {ip}).\n\nPour choisir un nouveau mot de passe, ouvrez ce lien dans les 15 minutes (il ne sert qu'une fois) :\n\n{lien}\n\nSi vous n'êtes pas à l'origine de cette demande, ignorez cet e-mail : votre mot de passe reste inchangé.\n",
		"Hello,\n\nA password reset was requested for your Notes app (address {ip}).\n\nTo choose a new password, open this link within 15 minutes (it can be used only once):\n\n{lien}\n\nIf you did not request this, ignore this email: your password stays unchanged.\n",
		"Hola:\n\nSe ha solicitado restablecer la contraseña de su aplicación Notes (dirección {ip}).\n\nPara elegir una nueva contraseña, abra este enlace en los próximos 15 minutos (solo sirve una vez):\n\n{lien}\n\nSi no ha hecho esta solicitud, ignore este correo: su contraseña no cambia.\n",
		"Hallo,\n\nFür Ihre Notes-App wurde das Zurücksetzen des Passworts angefordert (Adresse {ip}).\n\nUm ein neues Passwort zu wählen, öffnen Sie diesen Link innerhalb von 15 Minuten (er ist nur einmal gültig):\n\n{lien}\n\nWenn Sie das nicht angefordert haben, ignorieren Sie diese E-Mail: Ihr Passwort bleibt unverändert.\n",
	})
	return courriel.Message{Sujet: sujet, Texte: remplacer(texte, "{lien}", lien, "{ip}", ip)}
}

// messageTest : e-mail de test (bouton des réglages).
func messageTest(langue string) courriel.Message {
	return courriel.Message{
		Sujet: selonLangue(langue, traduction{"Notes : e-mail de test", "Notes: test email", "Notes: correo de prueba", "Notes: Test-E-Mail"}),
		Texte: selonLangue(langue, traduction{
			"Bonjour,\n\nCet e-mail confirme que votre application Notes peut vous écrire : les liens de récupération du mot de passe et les alertes arriveront à cette adresse.\n",
			"Hello,\n\nThis email confirms that your Notes app can write to you: password recovery links and alerts will arrive at this address.\n",
			"Hola:\n\nEste correo confirma que su aplicación Notes puede escribirle: los enlaces de recuperación de la contraseña y las alertas llegarán a esta dirección.\n",
			"Hallo,\n\nDiese E-Mail bestätigt, dass Ihre Notes-App Ihnen schreiben kann: Links zur Passwortwiederherstellung und Warnungen kommen an diese Adresse.\n",
		}),
	}
}

// messageAlerteMotDePasse : le mot de passe a changé.
func messageAlerteMotDePasse(langue, date, ip string) courriel.Message {
	texte := selonLangue(langue, traduction{
		"Bonjour,\n\nLe mot de passe de votre application Notes a été changé le {date} (adresse {ip}).\n\nSi ce n'est pas vous, utilisez votre clé de récupération au plus vite (écran de connexion → « Mot de passe oublié ? »), puis vérifiez les appareils connectés dans Réglages → Sécurité.\n",
		"Hello,\n\nThe password of your Notes app was changed on {date} (address {ip}).\n\nIf this was not you, use your recovery key as soon as possible (sign-in screen → “Forgot your password?”), then check the connected devices in Settings → Security.\n",
		"Hola:\n\nLa contraseña de su aplicación Notes se cambió el {date} (dirección {ip}).\n\nSi no ha sido usted, utilice su clave de recuperación lo antes posible (pantalla de inicio de sesión → «¿Ha olvidado la contraseña?») y revise los dispositivos conectados en Ajustes → Seguridad.\n",
		"Hallo,\n\nDas Passwort Ihrer Notes-App wurde am {date} geändert (Adresse {ip}).\n\nWenn Sie das nicht waren, verwenden Sie so schnell wie möglich Ihren Wiederherstellungsschlüssel (Anmeldebildschirm → „Passwort vergessen?“) und prüfen Sie die verbundenen Geräte unter Einstellungen → Sicherheit.\n",
	})
	return courriel.Message{
		Sujet: selonLangue(langue, traduction{"Notes : mot de passe changé", "Notes: password changed", "Notes: contraseña cambiada", "Notes: Passwort geändert"}),
		Texte: remplacer(texte, "{date}", date, "{ip}", ip),
	}
}

// messageAlerteCle : une nouvelle clé de récupération a été créée.
func messageAlerteCle(langue, date, ip string) courriel.Message {
	texte := selonLangue(langue, traduction{
		"Bonjour,\n\nUne nouvelle clé de récupération a été créée pour votre application Notes le {date} (adresse {ip}) ; l'ancienne ne fonctionne plus.\n\nSi ce n'est pas vous, changez votre mot de passe et vérifiez les appareils connectés dans Réglages → Sécurité.\n",
		"Hello,\n\nA new recovery key was created for your Notes app on {date} (address {ip}); the previous one no longer works.\n\nIf this was not you, change your password and check the connected devices in Settings → Security.\n",
		"Hola:\n\nSe ha creado una nueva clave de recuperación para su aplicación Notes el {date} (dirección {ip}); la anterior ya no funciona.\n\nSi no ha sido usted, cambie su contraseña y revise los dispositivos conectados en Ajustes → Seguridad.\n",
		"Hallo,\n\nFür Ihre Notes-App wurde am {date} ein neuer Wiederherstellungsschlüssel erstellt (Adresse {ip}); der alte funktioniert nicht mehr.\n\nWenn Sie das nicht waren, ändern Sie Ihr Passwort und prüfen Sie die verbundenen Geräte unter Einstellungen → Sicherheit.\n",
	})
	return courriel.Message{
		Sujet: selonLangue(langue, traduction{"Notes : nouvelle clé de récupération", "Notes: new recovery key", "Notes: nueva clave de recuperación", "Notes: neuer Wiederherstellungsschlüssel"}),
		Texte: remplacer(texte, "{date}", date, "{ip}", ip),
	}
}
