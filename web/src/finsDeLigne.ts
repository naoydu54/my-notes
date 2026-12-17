// Gestion des fins de ligne entre le fichier sur disque et la zone de texte.
//
// Une zone de texte HTML remplace toujours CRLF (et CR seul) par LF. Pour ne
// jamais altérer un fichier, on détecte la convention d'origine :
// - tout en LF (ou aucune fin de ligne) : rien à faire ;
// - tout en CRLF : conversion en LF à l'affichage, retour en CRLF à l'enregistrement ;
// - mélange (ou CR seul, ancienne convention Mac) : note en lecture seule.
// Le BOM UTF-8 éventuel (U+FEFF en tête) est retiré de l'affichage et remis
// à l'enregistrement, pour qu'il ne puisse pas être effacé par mégarde.

export type FinDeLigne = 'lf' | 'crlf' | 'melange'

export interface Format {
  fin: FinDeLigne
  bom: boolean
}

const BOM = '﻿'

/** Détecte la convention de fin de ligne et la présence d'un BOM. */
export function detecterFormat(contenu: string): Format {
  const bom = contenu.startsWith(BOM)
  let crlf = 0
  let lf = 0
  let crSeul = 0
  for (let i = 0; i < contenu.length; i++) {
    const c = contenu.charCodeAt(i)
    if (c === 13) {
      if (contenu.charCodeAt(i + 1) === 10) {
        crlf++
        i++
      } else {
        crSeul++
      }
    } else if (c === 10) {
      lf++
    }
  }
  let fin: FinDeLigne = 'lf'
  if (crSeul > 0 || (crlf > 0 && lf > 0)) fin = 'melange'
  else if (crlf > 0) fin = 'crlf'
  return { fin, bom }
}

/** Indique si le contenu peut être modifié dans une zone de texte sans altérer ses octets. */
export const estEditable = (f: Format) => f.fin !== 'melange'

/** Texte à afficher dans la zone de texte (LF uniquement, sans BOM). */
export function versAffichage(contenu: string, f: Format): string {
  if (f.fin === 'melange') throw new Error('Fins de ligne mélangées : affichage en lecture seule uniquement.')
  const sansBom = f.bom ? contenu.slice(BOM.length) : contenu
  return f.fin === 'crlf' ? sansBom.replaceAll('\r\n', '\n') : sansBom
}

/** Contenu à écrire sur disque à partir du texte de la zone de texte. */
export function versDisque(texte: string, f: Format): string {
  if (f.fin === 'melange') throw new Error('Fins de ligne mélangées : enregistrement interdit.')
  // La zone de texte ne produit que des LF ; on normalise par sécurité
  // (texte collé contenant des CR) avant d'appliquer la convention d'origine.
  const lf = texte.replace(/\r\n?/g, '\n')
  const corps = f.fin === 'crlf' ? lf.replaceAll('\n', '\r\n') : lf
  return f.bom ? BOM + corps : corps
}

/** Texte affichable pour une note en lecture seule (fins de ligne mélangées). */
export function versAffichageLectureSeule(contenu: string): string {
  return contenu.replace(/^﻿/, '').replace(/\r\n?/g, '\n')
}
