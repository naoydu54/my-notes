// Modèles de notes et note du jour (logique pure, testée).
// Toutes les dates sont en heure locale de l'appareil.

import { joindre } from './chemins'
import { formaterDate as formaterDateLocale, t as tr } from './i18n'

const deux = (n: number) => String(n).padStart(2, '0')

/** Dossier du journal par défaut. */
export const DOSSIER_JOURNAL_DEFAUT = 'Journal'
/** Dossier des modèles par défaut. */
export const DOSSIER_MODELES_DEFAUT = 'Modèles'

/** Formate `d` selon un motif contenant les jetons YYYY, MM, DD, HH, mm (le reste est copié tel quel). */
export function formaterDate(d: Date, motif: string): string {
  return motif.replace(/YYYY|MM|DD|HH|mm/g, (j) => {
    switch (j) {
      case 'YYYY':
        return String(d.getFullYear()).padStart(4, '0')
      case 'MM':
        return deux(d.getMonth() + 1)
      case 'DD':
        return deux(d.getDate())
      case 'HH':
        return deux(d.getHours())
      default:
        return deux(d.getMinutes())
    }
  })
}

/** « AAAA-MM-JJ » en heure locale. */
export const dateIso = (d: Date) => formaterDate(d, 'YYYY-MM-DD')

/**
 * Remplace les variables d'un modèle : {{title}} / {{titre}}, {{date}} (AAAA-MM-JJ),
 * {{time}} / {{heure}} (HH:mm), {{date:FORMAT}} et {{time:FORMAT}}.
 * Tout le reste (variables inconnues comprises) est copié tel quel.
 */
export function appliquerModele(modele: string, v: { titre: string; date: Date }): string {
  return modele.replace(/\{\{\s*([A-Za-zé]+)(?::([^}\n]*))?\s*\}\}/g, (tout, nom: string, motif: string | undefined) => {
    const n = nom.toLowerCase()
    if (motif !== undefined) {
      return n === 'date' || n === 'time' || n === 'heure' ? formaterDate(v.date, motif.trim()) : tout
    }
    switch (n) {
      case 'title':
      case 'titre':
        return v.titre
      case 'date':
        return dateIso(v.date)
      case 'time':
      case 'heure':
        return formaterDate(v.date, 'HH:mm')
      default:
        return tout
    }
  })
}

/** Dossier du journal effectif (réglage vide = « Journal »). */
export const dossierJournal = (reglage: string | undefined) => {
  const d = (reglage ?? '').trim().replace(/^\/+|\/+$/g, '')
  return d === '' ? DOSSIER_JOURNAL_DEFAUT : d
}

/** Dossier des modèles effectif (réglage vide = « Modèles »). */
export const dossierModeles = (reglage: string | undefined) => {
  const d = (reglage ?? '').trim().replace(/^\/+|\/+$/g, '')
  return d === '' ? DOSSIER_MODELES_DEFAUT : d
}

/** Chemin de la note du jour : « <dossier>/AAAA-MM-JJ.md ». */
export const cheminNoteDuJour = (dossier: string, d: Date) => joindre(dossier, `${dateIso(d)}.md`)

/** Contenu par défaut d'une note du jour : « # Mardi 15 décembre 2026 » (dans la langue de l'interface). */
export function contenuJourParDefaut(d: Date): string {
  const t = formaterDateLocale(d, { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' })
  return `# ${t.charAt(0).toUpperCase()}${t.slice(1)}\n\n`
}

/** Vérifie un chemin saisi dans les réglages ; renvoie un message d'erreur ou "". */
export function verifierCheminReglage(c: string, note: boolean): string {
  const t = c.trim()
  if (t === '') return ''
  if (t.startsWith('/') || t.includes('\\')) return tr('reglages.cheminRelatif')
  const parties = t.split('/')
  if (parties.some((p) => p === '' || p === '.' || p === '..')) return tr('reglages.cheminInvalide')
  if (parties.some((p) => p.startsWith('.'))) return tr('reglages.dossiersCaches')
  if (note && !t.toLowerCase().endsWith('.md')) return tr('reglages.modeleNote')
  return ''
}
