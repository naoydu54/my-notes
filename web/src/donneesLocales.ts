// Stockage du navigateur (localStorage) : ce qui doit disparaître à la déconnexion.
//
// Clés `notes.*` qui contiennent des noms ou chemins de notes (données personnelles,
// lisibles par quiconque utilise ensuite le même navigateur) : effacées à la déconnexion.
export const CLE_RECENTS = 'notes.recents' // notes récemment ouvertes (chemins)
export const CLE_DEPLIES = 'notes.dossiersDeplies' // dossiers dépliés dans l'arborescence (chemins)
export const CLE_MODES = 'notes.modesLecture' // notes affichées en mode lecture (chemins)
export const CLE_ONGLETS = 'notes.onglets' // onglets ouverts et vue partagée (chemins)
export const CLE_SOURCE = 'notes.modesSource' // notes affichées en mode source « Markdown » (chemins)

export const CLES_PERSONNELLES: readonly string[] = [CLE_RECENTS, CLE_DEPLIES, CLE_MODES, CLE_ONGLETS, CLE_SOURCE]

// Préférences d'appareil conservées : de simples réglages d'affichage, sans aucun nom
// de note ni contenu (valeur fixe, nombre ou booléen) :
//   notes.theme                 thème de couleurs (identifiant de thème)
//   notes.langue                langue de l'interface ('fr', 'en', 'es' ou 'de' ; absente = automatique)
//   notes.largeurListe          largeur de la liste des notes (nombre de pixels)
//   notes.listeMasquee          liste des notes repliée ('0' / '1')
//   notes.liensEntrantsOuvert   panneau des liens entrants ouvert ('0' / '1')
//   notes.favorisReplies        section Favoris repliée ('0' / '1')
//   notes.recentsReplies        section Récents repliée ('0' / '1')
//   notes.tachesToutes          filtre de la vue Tâches ('0' / '1')
//   notes.reduirePhotos         réduire les images avant l'envoi ('0' / '1' ; absente = oui)
//   notes.ongletsMultiples      onglets de notes et vue partagée ('0' / '1' ; absente = oui)
// Toute nouvelle clé contenant des chemins ou du contenu doit être ajoutée à CLES_PERSONNELLES.

/** Efface du stockage du navigateur les données qui révèlent des noms de notes. */
export function effacerDonneesPersonnelles(stockage: Pick<Storage, 'removeItem'> | null = stockageLocal()) {
  if (!stockage) return
  for (const cle of CLES_PERSONNELLES) {
    try {
      stockage.removeItem(cle)
    } catch {
      // Stockage indisponible : rien à effacer.
    }
  }
}

function stockageLocal(): Storage | null {
  try {
    return typeof localStorage === 'undefined' ? null : localStorage
  } catch {
    return null
  }
}

// Session expirée : rien n'est effacé. L'espace de travail reste affiché sous la
// fenêtre de reconnexion (compte unique) et réécrirait aussitôt ces clés ; seule une
// déconnexion volontaire signale que le navigateur peut changer de main.
