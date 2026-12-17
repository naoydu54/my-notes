// Affichage d'une note rendue dans un élément, avec ses intégrations
// (images, PDF, notes intégrées, aperçus de dessins) et la coloration du code.
// Tout est construit avec l'API DOM (textContent, attributs) : aucun HTML issu
// d'une note n'est interprété.

import { urlBrut as urlBrutSession } from '../api'
import { versAncre } from '../chemins'
import { nomAffiche } from '../liens'
import { t } from '../i18n'
import { estDessinVide } from '../dessin/scene'
import { assainirHtml } from './assainir'
import { colorer } from './coloration'
import { extraireSection, rendreMarkdown, type OptionsRendu, type Resolutions } from './rendu'

/** Profondeur maximale des notes intégrées dans des notes intégrées. */
export const PROFONDEUR_MAX = 3

export interface ContexteAffichage {
  /** Note dans laquelle se trouvent les liens (pour la résolution). */
  depuis: string
  profondeur: number
  /** Notes déjà en cours d'affichage (détection des boucles). */
  ancetres: ReadonlySet<string>
  lire: (chemin: string) => Promise<string>
  resoudre: (cibles: string[], depuis: string) => Promise<Resolutions>
  /** Crée l'aperçu d'un dessin (adresse blob:). Facultatif (tests). */
  apercuDessin?: (contenu: string) => Promise<{ url: string; largeur: number }>
  /** Vrai quand l'affichage n'est plus utile (note fermée, texte changé). */
  estAnnule: () => boolean
  /** Fonctions de nettoyage (libération des adresses blob:). */
  nettoyages: (() => void)[]
  /** Options du rendu (les lignes source ne valent que pour la note elle-même, pas les notes intégrées). */
  options?: OptionsRendu
  /** Adresse des octets d'une pièce jointe (par défaut /api/brut). */
  urlBrut?: (chemin: string) => string
  /** Un clic sur un diagramme draw.io l'ouvre dans l'éditeur (défaut : oui ; non sur une page partagée). */
  diagrammesCliquables?: boolean
}

const message = (e: unknown) => (e instanceof Error ? e.message : String(e))

/** Rend `texte` dans `conteneur` puis traite les intégrations. */
export async function afficherNote(conteneur: HTMLElement, texte: string, ctx: ContexteAffichage): Promise<void> {
  const options: OptionsRendu =
    ctx.profondeur === 0 ? (ctx.options ?? {}) : { ...ctx.options, lignesSource: false }
  const premier = rendreMarkdown(texte, new Map(), options)
  let resolutions: Resolutions = new Map()
  if (premier.cibles.length > 0) {
    try {
      resolutions = await ctx.resoudre(premier.cibles, ctx.depuis)
    } catch {
      // Serveur injoignable : les liens apparaissent comme introuvables.
    }
  }
  if (ctx.estAnnule()) return
  const { html } = rendreMarkdown(texte, resolutions, options)
  conteneur.innerHTML = assainirHtml(html)
  await traiter(conteneur, ctx)
}

async function traiter(racine: HTMLElement, ctx: ContexteAffichage): Promise<void> {
  const taches: Promise<void>[] = []
  for (const code of Array.from(racine.querySelectorAll<HTMLElement>('pre > code[class*="language-"]'))) {
    taches.push(colorer(code).catch(() => {}))
  }
  for (const el of Array.from(racine.querySelectorAll<HTMLElement>('span.integration'))) {
    taches.push(integrer(el, ctx))
  }
  await Promise.all(taches)
}

function lienInterne(doc: Document, chemin: string, texte: string): HTMLAnchorElement {
  const a = doc.createElement('a')
  a.className = 'lien-interne'
  a.href = versAncre(chemin)
  a.dataset.chemin = chemin
  a.textContent = texte
  return a
}

function encadre(doc: Document, classe: string, texte: string): HTMLElement {
  const s = doc.createElement('span')
  s.className = classe
  s.textContent = texte
  return s
}

async function integrer(el: HTMLElement, ctx: ContexteAffichage): Promise<void> {
  const doc = el.ownerDocument
  const chemin = el.dataset.chemin ?? ''
  const genre = el.dataset.genre ?? 'autre'
  const nom = nomAffiche(chemin)
  const largeur = Number(el.dataset.largeur) || 0
  const urlBrut = ctx.urlBrut ?? urlBrutSession

  if (genre === 'image' || genre === 'drawio') {
    // SVG (diagrammes compris) affichés par <img> : aucun script n'y est exécuté.
    const img = doc.createElement('img')
    img.className = 'image-integree'
    img.src = urlBrut(chemin)
    img.alt = el.dataset.legende ?? nom
    img.loading = 'lazy'
    img.decoding = 'async'
    if (largeur) img.width = largeur
    if (genre === 'drawio') img.classList.add('image-diagramme')
    if (genre === 'drawio' && ctx.diagrammesCliquables !== false) {
      // Clic = ouvrir l'éditeur de diagrammes (lien interne, géré par la vue lecture).
      const a = lienInterne(doc, chemin, '')
      a.classList.add('integration-diagramme')
      a.title = t('lecture.modifierDiagramme', { nom })
      a.append(img)
      el.replaceWith(a)
      return
    }
    el.replaceWith(img)
    return
  }
  if (genre === 'pdf' || genre === 'autre') {
    const a = doc.createElement('a')
    a.className = 'bouton-lien integration-fichier'
    a.href = urlBrut(chemin)
    a.target = '_blank'
    a.rel = 'noopener noreferrer'
    a.textContent = genre === 'pdf' ? t('lecture.ouvrirPdf', { nom }) : t('lecture.ouvrirFichier', { nom })
    el.replaceWith(a)
    return
  }
  if (genre === 'dessin') {
    const bloc = doc.createElement('span')
    bloc.className = 'integration-dessin'
    const a = lienInterne(doc, chemin, '')
    a.title = t('lecture.ouvrirDessin', { nom })
    a.append(encadre(doc, 'discret', t('lecture.chargementDessin', { nom })))
    bloc.append(a)
    el.replaceWith(bloc)
    if (!ctx.apercuDessin) return
    try {
      const contenu = await ctx.lire(chemin)
      if (ctx.estAnnule()) return
      const { url, largeur: l } = await ctx.apercuDessin(contenu)
      ctx.nettoyages.push(() => URL.revokeObjectURL(url))
      if (ctx.estAnnule()) return
      const img = doc.createElement('img')
      img.className = 'apercu-dessin'
      img.src = url
      img.alt = t('lecture.dessinAlt', { nom })
      const voulue = largeur || l
      if (voulue) img.width = Math.round(voulue)
      a.replaceChildren(img)
    } catch (e) {
      // Dessin vide : encadré neutre (comme dans l'éditeur), pas une erreur.
      a.replaceChildren(
        estDessinVide(e)
          ? encadre(doc, 'integration-dessin-vide', t('lecture.dessinVideOuvrir', { nom }))
          : encadre(doc, 'integration-absente', t('lecture.apercuImpossible', { nom, message: message(e) })),
      )
    }
    return
  }
  // Note intégrée.
  if (ctx.ancetres.has(chemin) || ctx.profondeur >= PROFONDEUR_MAX) {
    el.replaceWith(
      encadre(
        doc,
        'integration-absente',
        ctx.ancetres.has(chemin)
          ? t('lecture.integrationBoucle', { nom })
          : t('lecture.integrationProfondeur', { nom }),
      ),
    )
    return
  }
  const bloc = doc.createElement('div')
  bloc.className = 'integration-note'
  const entete = doc.createElement('div')
  entete.className = 'entete-integration'
  const sous = el.dataset.sous ?? ''
  entete.append(lienInterne(doc, chemin, sous ? `${nom} › ${sous}` : nom))
  const corps = doc.createElement('div')
  corps.className = 'corps-integration'
  bloc.append(entete, corps)
  el.replaceWith(bloc)
  try {
    const texte = await ctx.lire(chemin)
    if (ctx.estAnnule()) return
    const extrait = sous ? extraireSection(texte, sous) : texte
    if (extrait === null) {
      corps.append(encadre(doc, 'integration-absente', t('commun.introuvable', { cible: `${nom}#${sous}` })))
      return
    }
    await afficherNote(corps, extrait, {
      ...ctx,
      depuis: chemin,
      profondeur: ctx.profondeur + 1,
      ancetres: new Set([...ctx.ancetres, chemin]),
    })
  } catch (e) {
    corps.append(encadre(doc, 'integration-absente', t('lecture.lectureImpossible', { nom, message: message(e) })))
  }
}
