import { StateEffect, StateField, type EditorState } from '@codemirror/state'
import type { EditorView } from '@codemirror/view'
import { t } from '../i18n'

// Images (et PDF) collées ou déposées dans l'éditeur : choix des fichiers
// acceptés, nom donné aux captures, et suivi de la position d'insertion
// pendant l'envoi (l'utilisateur peut continuer à écrire).

/** Fichier collé ou déposé (sous-ensemble de File, pour les tests). */
export interface FichierColle {
  name: string
  type: string
}

/** Extensions acceptées par le serveur (POST /api/televerser). */
const EXTENSIONS: Record<string, 'image' | 'pdf'> = {
  png: 'image',
  jpg: 'image',
  jpeg: 'image',
  gif: 'image',
  webp: 'image',
  svg: 'image',
  pdf: 'pdf',
}

/** Type MIME → extension (fichiers sans nom ou sans extension). */
const EXTENSION_DU_TYPE: Record<string, string> = {
  'image/png': 'png',
  'image/jpeg': 'jpg',
  'image/gif': 'gif',
  'image/webp': 'webp',
  'image/svg+xml': 'svg',
  'application/pdf': 'pdf',
}

const extensionDe = (nom: string) => /\.([a-z0-9]+)$/i.exec(nom)?.[1]?.toLowerCase() ?? ''

/**
 * Genre d'un fichier collé ou déposé : « image » ou « pdf » s'il peut être
 * envoyé au serveur, sinon null (le fichier est alors ignoré).
 */
export function genreFichierColle(f: FichierColle): 'image' | 'pdf' | null {
  const parExtension = EXTENSIONS[extensionDe(f.name.trim())]
  if (parExtension) return parExtension
  const ext = EXTENSION_DU_TYPE[f.type.toLowerCase()]
  return ext ? (EXTENSIONS[ext] ?? null) : null
}

/** Sépare les fichiers envoyables des autres (ignorés). */
export function trierFichiersColles<T extends FichierColle>(fichiers: readonly T[]): { acceptes: T[]; ignores: T[] } {
  const acceptes: T[] = []
  const ignores: T[] = []
  for (const f of fichiers) (genreFichierColle(f) ? acceptes : ignores).push(f)
  return { acceptes, ignores }
}

const deux = (n: number) => String(n).padStart(2, '0')

/** « Capture AAAA-MM-JJ à HH.MM.SS » (heure locale). */
export function nomCapture(d: Date): string {
  return t('nom.capture', {
    date: `${d.getFullYear()}-${deux(d.getMonth() + 1)}-${deux(d.getDate())}`,
    heure: `${deux(d.getHours())}.${deux(d.getMinutes())}.${deux(d.getSeconds())}`,
  })
}

/**
 * Nom sous lequel envoyer un fichier collé ou déposé. Les images du
 * presse-papier arrivent sans nom ou nommées « image.png » : elles deviennent
 * « Capture AAAA-MM-JJ à HH.MM.SS.png » (extension selon le type MIME). Un vrai
 * nom est gardé, mais les caractères refusés par le serveur dans un nom
 * (# | [ ] ^ ` < > / \ et caractères invisibles) sont remplacés par « - », et
 * l'extension est ajoutée si elle manque.
 */
export function nomFichierColle(f: FichierColle, date: Date): string {
  let nom = f.name.trim()
  const extType = EXTENSION_DU_TYPE[f.type.toLowerCase()]
  if (nom === '' || /^image\.\w+$/i.test(nom)) {
    return `${nomCapture(date)}.${extType ?? (extensionDe(nom) || 'png')}`
  }
  // eslint-disable-next-line no-control-regex
  nom = nom.replace(/[#|[\]^`<>/\\\u0000-\u001f\u007f-\u009f\p{Cf}]/gu, '-')
  if (nom.startsWith('.')) nom = `-${nom.slice(1)}`
  if (!EXTENSIONS[extensionDe(nom)] && extType) nom = `${nom}.${extType}`
  return nom
}

/**
 * Le presse-papier doit-il être traité comme des fichiers à envoyer ? Non s'il
 * contient du texte : un copier depuis un traitement de texte ou un tableur
 * fournit souvent, en plus du texte, une image du passage copié ; le collage
 * de texte garde alors son comportement habituel.
 */
export function collerCommeFichiers(texte: string, fichiers: readonly FichierColle[]): boolean {
  return texte.trim() === '' && fichiers.length > 0
}

// --- Suivi des positions d'insertion pendant l'envoi -------------------------------

const ajouterMarque = StateEffect.define<{ id: number; pos: number }>()
const retirerMarque = StateEffect.define<number>()

/** Positions réservées (id → position), déplacées avec les modifications du texte. */
export const marquesEnvoi = StateField.define<ReadonlyMap<number, number>>({
  create: () => new Map(),
  update(valeur, tr) {
    let v = valeur
    if (tr.docChanged && v.size > 0) {
      const m = new Map<number, number>()
      for (const [id, pos] of v) m.set(id, tr.changes.mapPos(pos, 1))
      v = m
    }
    for (const e of tr.effects) {
      if (e.is(ajouterMarque)) v = new Map(v).set(e.value.id, e.value.pos)
      else if (e.is(retirerMarque) && v.has(e.value)) {
        const m = new Map(v)
        m.delete(e.value)
        v = m
      }
    }
    return v
  },
})

let prochainId = 1

/**
 * Réserve la position pos : elle suivra les modifications faites pendant
 * l'envoi. `position()` la donne à jour (bornée au document), `liberer()`
 * l'oublie. Ne modifie pas le texte.
 */
export function reserverPosition(view: EditorView, pos: number): { position: () => number; liberer: () => void } {
  const id = prochainId++
  const borne = (s: EditorState, p: number) => Math.max(0, Math.min(p, s.doc.length))
  view.dispatch({ effects: ajouterMarque.of({ id, pos: borne(view.state, pos) }) })
  return {
    position: () => borne(view.state, view.state.field(marquesEnvoi, false)?.get(id) ?? pos),
    liberer: () => {
      if (view.state.field(marquesEnvoi, false)?.has(id)) view.dispatch({ effects: retirerMarque.of(id) })
    },
  }
}
