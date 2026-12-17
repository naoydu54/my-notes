// Fonctions pures sur les chemins relatifs au dossier des notes (séparateur « / »).

import { t } from './i18n'

/** Dernier composant du chemin. */
export function nomDe(chemin: string): string {
  const i = chemin.lastIndexOf('/')
  return i < 0 ? chemin : chemin.slice(i + 1)
}

/** Dossier parent ("" pour la racine). */
export function parentDe(chemin: string): string {
  const i = chemin.lastIndexOf('/')
  return i < 0 ? '' : chemin.slice(0, i)
}

export function joindre(dossier: string, nom: string): string {
  return dossier === '' ? nom : `${dossier}/${nom}`
}

/** Extension en minuscules, sans le point ("" s'il n'y en a pas). */
export function extensionDe(chemin: string): string {
  const nom = nomDe(chemin)
  const i = nom.lastIndexOf('.')
  return i <= 0 ? '' : nom.slice(i + 1).toLowerCase()
}

export const estMarkdown = (chemin: string) => extensionDe(chemin) === 'md'

const IMAGES = new Set(['png', 'jpg', 'jpeg', 'gif', 'webp', 'svg'])
export const estImage = (chemin: string) => IMAGES.has(extensionDe(chemin))

/** Nom sans l'extension « .md » (pour l'affichage et le renommage des notes). */
export function sansExtensionMd(nom: string): string {
  return nom.toLowerCase().endsWith('.md') ? nom.slice(0, -3) : nom
}

/** `chemin` est `ancetre` lui-même ou se trouve dedans. */
export function estDans(chemin: string, ancetre: string): boolean {
  return ancetre === '' || chemin === ancetre || chemin.startsWith(ancetre + '/')
}

/** Remplace le préfixe `de` par `vers` si `chemin` est dans `de`, sinon renvoie null. */
export function remplacerPrefixe(chemin: string, de: string, vers: string): string | null {
  if (chemin === de) return vers
  if (chemin.startsWith(de + '/')) return vers + chemin.slice(de.length)
  return null
}

/** Dossiers ancêtres d'un chemin, du plus haut au plus proche (racine exclue). */
export function ancetres(chemin: string): string[] {
  const parties = chemin.split('/')
  const res: string[] = []
  for (let i = 1; i < parties.length; i++) res.push(parties.slice(0, i).join('/'))
  return res
}

/**
 * Vérifie un nom saisi par l'utilisateur (un seul composant de chemin).
 * Renvoie un message d'erreur (langue de l'interface), ou "" si le nom est valable.
 * Le serveur refait ces contrôles ; ceci sert à prévenir tôt et clairement.
 */
export function verifierNom(nom: string): string {
  if (nom.trim() === '') return t('nom.vide')
  if (nom.includes('/') || nom.includes('\\')) return t('nom.barres')
  if (nom.startsWith('.')) return t('nom.point')
  // eslint-disable-next-line no-control-regex
  if (/[\u0000-\u001f]/.test(nom)) return t('nom.caractereInvalide')
  if (nom !== nom.trim()) return t('nom.espaces')
  // Même règle que le serveur : ces caractères casseraient les liens entre notes.
  if (/[#|[\]^`<>]/.test(nom)) return t('nom.caracteresLiens')
  // Caractères invisibles (contrôles C1, mise en forme : direction, largeur nulle…).
  // eslint-disable-next-line no-control-regex
  if (/[\u0080-\u009f\p{Cf}]/u.test(nom)) return t('nom.invisible')
  return ''
}

/**
 * Un élément existant porte déjà ce chemin sous une autre forme Unicode (accent
 * composé « é » ou décomposé « e + ◌́ ») : le serveur le refuserait, on prévient tôt.
 */
export function existeSousAutreForme(chemin: string, existants: Iterable<string>): boolean {
  const cle = chemin.normalize('NFC')
  for (const e of existants) if (e !== chemin && e.normalize('NFC') === cle) return true
  return false
}

/**
 * Message à afficher pour un refus « existe déjà » (409) : celui du serveur s'il
 * porte une précision entre parenthèses (ex. accents codés autrement), sinon `defaut`.
 */
export function messageDejaExistant(messageServeur: string, defaut: string): string {
  return /\(.+\)\s*$/.test(messageServeur) ? messageServeur : defaut
}

const deuxChiffres = (n: number) => String(n).padStart(2, '0')

/**
 * Chemin de la copie créée en cas de conflit, à côté de l'original, dans la
 * langue choisie : `<nom> (conflit AAAA-MM-JJ HHhMM).md` en français,
 * `<nom> (conflict AAAA-MM-JJ HH.MM).md` en anglais…
 * `rang` ≥ 2 ajoute « (2) », « (3) »… si ce nom est déjà pris.
 */
export function cheminCopieConflit(chemin: string, date: Date, rang = 1): string {
  const nom = nomDe(chemin)
  const i = nom.lastIndexOf('.')
  const base = i > 0 ? nom.slice(0, i) : nom
  const ext = i > 0 ? nom.slice(i) : ''
  const copie = t('nom.copieConflit', {
    nom: base,
    date: `${date.getFullYear()}-${deuxChiffres(date.getMonth() + 1)}-${deuxChiffres(date.getDate())}`,
    h: deuxChiffres(date.getHours()),
    min: deuxChiffres(date.getMinutes()),
  })
  const suffixe = rang > 1 ? ` (${rang})` : ''
  return joindre(parentDe(chemin), `${copie}${suffixe}${ext}`)
}

/** Chemin → fragment d'URL `#/dossier/note.md` (chaque composant encodé). */
export function versAncre(chemin: string): string {
  return '#/' + chemin.split('/').map(encodeURIComponent).join('/')
}

/** Fragment d'URL → chemin, ou null s'il n'en désigne pas. */
export function depuisAncre(ancre: string): string | null {
  if (!ancre.startsWith('#/') || ancre.length <= 2) return null
  try {
    const chemin = ancre.slice(2).split('/').map(decodeURIComponent).join('/')
    return chemin.split('/').some((p) => p === '' || p === '.' || p === '..') ? null : chemin
  } catch {
    return null
  }
}

/**
 * Chemin de la note à créer pour un lien `[[cible]]` introuvable depuis la note
 * `depuis` : à côté d'elle si la cible est un simple nom, depuis la racine si
 * elle contient un dossier. « .md » est ajouté. Renvoie null si la cible ne
 * peut pas désigner une note (remontée « .. », fichier non Markdown…).
 */
export function cheminNouvelleNote(cible: string, depuis: string): string | null {
  let c = cible.trim()
  let base: string
  if (c.startsWith('./')) {
    c = c.slice(2)
    base = joindre(parentDe(depuis), c)
  } else if (c.startsWith('/') || c.includes('/')) {
    base = c.replace(/^\/+/, '')
  } else {
    base = joindre(parentDe(depuis), c)
  }
  if (base.split('/').some((p) => p === '' || p === '.' || p === '..' || verifierNom(p) !== '')) return null
  if (estMarkdown(base)) return base
  // Une autre extension connue (image, PDF, dessin…) ne peut pas devenir une note.
  if (/\.(png|jpe?g|gif|webp|svg|pdf|excalidraw|canvas|base|zip|mp[34]|mov|docx?|xlsx?)$/i.test(base)) return null
  return base + '.md'
}
