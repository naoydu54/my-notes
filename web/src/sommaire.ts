// Sommaire d'une note : titres Markdown hors blocs de code et hors frontmatter.

import { MARQUE_COMMENTAIRE, masquerCommentaires } from './commentaires'
import { separerFrontmatter } from './lecture/rendu'

export interface Titre {
  niveau: number
  texte: string
  /** Ligne du titre (1 = première ligne du texte). */
  ligne: number
}

/** Nettoyage simple du texte d'un titre pour l'affichage. */
const nettoyer = (t: string) =>
  t
    .split(MARQUE_COMMENTAIRE)
    .join('')
    .replace(/\[\[([^\]|]*\|)?([^\]]*)\]\]/g, '$2')
    .replace(/[*_`=]+/g, '')
    .trim()

/** Titres ATX (# …) et soulignés (=== / ---) d'un texte. */
export function extraireTitres(texte: string): Titre[] {
  // Commentaires « %% … %% » : masqués en lecture, donc absents du sommaire
  // (même repérage que la vue lecture ; les lignes sont conservées).
  const { corps, lignesRetirees } = separerFrontmatter(masquerCommentaires(texte))
  const lignes = corps.split('\n').map((l) => l.replace(/\r$/, ''))
  const res: Titre[] = []
  let cloture: string | null = null
  let precedente: string | null = null // ligne de paragraphe candidate à un titre souligné
  for (let i = 0; i < lignes.length; i++) {
    const l = lignes[i]!
    const barriere = /^ {0,3}(`{3,}|~{3,})/.exec(l)
    if (cloture !== null) {
      const fin = /^ {0,3}(`{3,}|~{3,})[ \t]*$/.exec(l)
      if (fin && fin[1]!.charAt(0) === cloture.charAt(0) && fin[1]!.length >= cloture.length) cloture = null
      precedente = null
      continue
    }
    if (barriere) {
      cloture = barriere[1]!
      precedente = null
      continue
    }
    const atx = /^ {0,3}(#{1,6})(?:[ \t]+(.*?))?(?:[ \t]+#+)?[ \t]*$/.exec(l)
    if (atx) {
      const texteTitre = nettoyer(atx[2] ?? '')
      if (texteTitre !== '') res.push({ niveau: atx[1]!.length, texte: texteTitre, ligne: lignesRetirees + i + 1 })
      precedente = null
      continue
    }
    const souligne = /^ {0,3}(=+|-+)[ \t]*$/.exec(l)
    if (souligne && precedente !== null && nettoyer(precedente) !== '') {
      res.push({ niveau: souligne[1]!.startsWith('=') ? 1 : 2, texte: nettoyer(precedente), ligne: lignesRetirees + i })
      precedente = null
      continue
    }
    // Paragraphe simple d'une ligne : candidat (pas une liste, citation, tableau, code indenté).
    const simple =
      l.trim() !== '' &&
      !/^ {4}|^\t/.test(l) &&
      !/^ {0,3}([-*+>|]|\d+[.)])(\s|$)/.test(l) &&
      (i === 0 || lignes[i - 1]!.trim() === '')
    precedente = simple ? l.trim() : null
  }
  return res
}
