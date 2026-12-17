// Dialogue avec l'éditeur draw.io ouvert dans un cadre (iframe) isolé, selon son protocole « embed=1&proto=json » (messages JSON échangés
// par postMessage). Ce module ne dépend ni de React ni du DOM : il est testé
// avec de faux cadres et de faux minuteurs.
//
// Déroulé :
//   draw.io → « init »      : on envoie le contenu du fichier (action « load ») ;
//   draw.io → « load »      : on demande le XML de référence (export « xml »),
//                             tel que draw.io le produira tant que rien ne change ;
//   draw.io → « autosave »  : le diagramme a changé. S'il est revenu à la
//                             référence, on reprend le contenu du disque (rien
//                             n'est écrit) ; sinon, après un court délai, on
//                             demande l'image SVG avec le diagramme intégré
//                             (export « xmlsvg ») ;
//   draw.io → « export »    : SVG reçu, transmis à l'enregistrement ;
//   draw.io → « save »      : Ctrl+S : même chose, sans attendre ;
//   draw.io → « exit »      : fermeture demandée.
//
// Sécurité : draw.io tourne dans un cadre isolé (attribut sandbox sans
// allow-same-origin, et directive sandbox de sa CSP) : son origine est
// « opaque » (event.origin vaut « null »), il n'a accès ni au cookie de
// session, ni à l'API, ni à la page de l'application. Seuls les messages
// venant de la fenêtre de ce cadre (event.source, invérifiable par un tiers)
// ET d'origine opaque sont pris en compte. Les messages lui sont envoyés avec
// la cible « * » (une origine opaque ne peut pas être nommée), mais toujours à
// la fenêtre de ce cadre : ils ne contiennent que le diagramme, qu'elle affiche.

import type { Minuteur } from '../enregistreur'
import { langueCourante, t, type Langue } from '../i18n'

const echapperXml = (s: string) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')

export interface MessageRecu {
  origin: string
  source: unknown
  data: unknown
}

export interface FenetreCadre {
  postMessage: (message: string, origineCible: string) => void
}

/** Origine des messages du cadre isolé de draw.io (origine opaque). */
export const ORIGINE_CADRE = 'null'

/** Droits du cadre de draw.io (attribut sandbox, sans allow-same-origin). */
export const BAC_A_SABLE = 'allow-scripts allow-popups allow-modals allow-downloads'

export interface OptionsPont {
  /** Fenêtre du cadre de draw.io (iframe.contentWindow), null s'il n'est pas prêt. */
  cadre: () => FenetreCadre | null
  /** Contenu du fichier sur disque (SVG avec le diagramme intégré). */
  contenu: string
  /** Nouveau contenu à enregistrer (ou contenu d'origine si le diagramme y est revenu). */
  surContenu: (svg: string) => void
  /** draw.io est prêt (diagramme chargé). */
  surPret?: () => void
  /** Fermeture demandée depuis draw.io. */
  surQuitter?: () => void
  /** Problème à signaler (export illisible…). */
  surErreur?: (message: string) => void
  /** Délai entre le dernier changement et l'export SVG (ms). */
  delai?: number
  /** Délai maximal d'attente d'un export lors d'un enregistrement forcé (ms). */
  delaiMaxExport?: number
  minuteur?: Minuteur
}

const minuteurNavigateur: Minuteur = {
  lancer: (f, ms) => setTimeout(f, ms),
  annuler: (id) => clearTimeout(id as ReturnType<typeof setTimeout>),
}

const REFERENCE = 'notes-reference'
const PREFIXE_SVG = 'notes-svg-'

/** Décode l'image renvoyée par draw.io (adresse data: en base64 ou texte, ou SVG brut). */
export function decoderSvg(data: unknown): string | null {
  if (typeof data !== 'string') return null
  let svg: string
  const b64 = 'data:image/svg+xml;base64,'
  const texte = 'data:image/svg+xml;utf8,'
  try {
    if (data.startsWith(b64)) {
      const binaire = atob(data.slice(b64.length))
      const octets = new Uint8Array(binaire.length)
      for (let i = 0; i < binaire.length; i++) octets[i] = binaire.charCodeAt(i)
      svg = new TextDecoder('utf-8', { fatal: true }).decode(octets)
    } else if (data.startsWith(texte)) {
      svg = decodeURIComponent(data.slice(texte.length))
    } else {
      svg = data
    }
  } catch {
    return null
  }
  // Une image SVG contenant le diagramme (attribut « content »), rien d'autre.
  if (!/^\s*(<\?xml[^>]*>\s*)?(<!DOCTYPE[^>]*>\s*)?<svg[\s>]/.test(svg) || !/\scontent="/.test(svg.slice(0, 200_000))) {
    return null
  }
  return svg
}

export class PontDrawio {
  private reference: string | null = null
  /** XML du dernier changement pas encore exporté en SVG. */
  private aExporter: string | null = null
  private minuteur: unknown = null
  /** Numéro du dernier export SVG demandé (les réponses plus anciennes sont ignorées). */
  private numero = 0
  private exportEnCours: number | null = null
  private attentes: (() => void)[] = []
  private pret = false
  private arrete = false
  private readonly temps: Minuteur

  constructor(private readonly o: OptionsPont) {
    this.temps = o.minuteur ?? minuteurNavigateur
  }

  /** Vrai si un changement du diagramme n'a pas encore été transmis à l'enregistrement. */
  get enAttente(): boolean {
    return this.aExporter !== null || this.exportEnCours !== null
  }

  get estPret(): boolean {
    return this.pret
  }

  /** À brancher sur l'événement « message » de la fenêtre. */
  recevoir(ev: MessageRecu): void {
    if (this.arrete) return
    const cadre = this.o.cadre()
    if (cadre === null || ev.source !== cadre || ev.origin !== ORIGINE_CADRE) return
    if (typeof ev.data !== 'string') return
    let m: unknown
    try {
      m = JSON.parse(ev.data)
    } catch {
      return
    }
    if (!m || typeof m !== 'object') return
    const msg = m as Record<string, unknown>
    switch (msg.event) {
      case 'init':
        this.envoyer({
          action: 'load',
          xml: this.o.contenu,
          autosave: 1,
          // Enregistrement automatique : pas de bouton « Enregistrer » ni « Quitter »
          // dans draw.io (l'application a son propre bouton « Fermer »).
          saveAndExit: '0',
          noSaveBtn: '1',
          noExitBtn: '1',
        })
        break
      case 'load':
        this.envoyer({ action: 'export', format: 'xml', notes: REFERENCE })
        break
      case 'autosave':
        if (typeof msg.xml === 'string') this.changement(msg.xml, false)
        break
      case 'save':
        if (typeof msg.xml === 'string') this.changement(msg.xml, true)
        if (msg.exit === true) void this.vider().then(() => this.o.surQuitter?.())
        break
      case 'exit':
        void this.vider().then(() => this.o.surQuitter?.())
        break
      case 'export':
        this.exportRecu(msg)
        break
    }
  }

  /**
   * Demande tout de suite l'image du dernier changement et attend qu'elle
   * soit transmise (au plus delaiMaxExport ms).
   */
  vider(): Promise<void> {
    if (this.aExporter !== null) this.demanderExport()
    if (this.exportEnCours === null) return Promise.resolve()
    return new Promise<void>((resoudre) => {
      let fini = false
      const fin = () => {
        if (fini) return
        fini = true
        resoudre()
      }
      this.attentes.push(fin)
      this.temps.lancer(fin, this.o.delaiMaxExport ?? 10_000)
    })
  }

  /** Cadre fermé : plus rien n'est envoyé ni pris en compte. */
  arreter(): void {
    this.arrete = true
    this.annulerMinuteur()
    this.aExporter = null
    this.exportEnCours = null
    this.liberer()
  }

  private envoyer(message: Record<string, unknown>) {
    const cadre = this.o.cadre()
    if (cadre) cadre.postMessage(JSON.stringify(message), '*')
  }

  private changement(xml: string, immediat: boolean) {
    if (this.reference !== null && xml === this.reference) {
      // Retour à l'état d'ouverture : c'est le fichier d'origine qui vaut.
      this.annulerMinuteur()
      this.aExporter = null
      this.exportEnCours = null
      this.numero++
      this.o.surContenu(this.o.contenu)
      this.marquerEnregistre()
      this.liberer()
      return
    }
    this.aExporter = xml
    this.annulerMinuteur()
    if (immediat) {
      this.demanderExport()
      return
    }
    this.minuteur = this.temps.lancer(() => {
      this.minuteur = null
      this.demanderExport()
    }, this.o.delai ?? 800)
  }

  private demanderExport() {
    this.annulerMinuteur()
    if (this.aExporter === null) return
    this.aExporter = null
    this.numero++
    this.exportEnCours = this.numero
    // Thème clair imposé : le fichier ne dépend pas du thème de l'appareil
    // qui l'a modifié.
    this.envoyer({ action: 'export', format: 'xmlsvg', theme: 'light', notes: PREFIXE_SVG + this.numero })
  }

  private exportRecu(msg: Record<string, unknown>) {
    const demande = msg.message && typeof msg.message === 'object' ? (msg.message as Record<string, unknown>) : null
    const notes = typeof demande?.notes === 'string' ? demande.notes : ''
    if (notes === REFERENCE) {
      if (typeof msg.xml === 'string' && this.reference === null) this.reference = msg.xml
      if (!this.pret) {
        this.pret = true
        this.o.surPret?.()
      }
      return
    }
    if (!notes.startsWith(PREFIXE_SVG)) return
    const n = Number(notes.slice(PREFIXE_SVG.length))
    if (n !== this.exportEnCours) return // réponse périmée
    this.exportEnCours = null
    const svg = decoderSvg(msg.data)
    if (svg === null) {
      this.o.surErreur?.(t('diagramme.imageIllisible'))
    } else {
      this.o.surContenu(svg)
      if (!this.enAttente) this.marquerEnregistre()
    }
    if (!this.enAttente) this.liberer()
  }

  /**
   * Le contenu est transmis à l'enregistrement de l'application : draw.io ne
   * doit plus avertir de « modifications perdues » en quittant la page (l'
   * application s'en charge elle-même tant que l'écriture n'est pas faite).
   */
  private marquerEnregistre() {
    this.envoyer({ action: 'status', modified: false })
  }

  private annulerMinuteur() {
    if (this.minuteur !== null) {
      this.temps.annuler(this.minuteur)
      this.minuteur = null
    }
  }

  private liberer() {
    const a = this.attentes
    this.attentes = []
    a.forEach((f) => f())
  }
}

/** Contenu d'un nouveau diagramme vide : image SVG valide contenant un diagramme draw.io vide. */
export function diagrammeVide(id: string): string {
  const sur = id.replace(/[^A-Za-z0-9_-]/g, '')
  const xml =
    `<mxfile><diagram id="${sur}" name="Page 1"><mxGraphModel><root>` +
    `<mxCell id="0"/><mxCell id="1" parent="0"/></root></mxGraphModel></diagram></mxfile>`
  const attribut = xml.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;')
  return (
    `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" version="1.1" ` +
    `width="200px" height="80px" viewBox="0 0 200 80" content="${attribut}">` +
    `<rect x="1" y="1" width="198" height="78" rx="6" fill="none" stroke="#999999" stroke-dasharray="6 4"/>` +
    `<text x="100" y="45" text-anchor="middle" font-family="sans-serif" font-size="14" fill="#777777">` +
    `${echapperXml(t('diagramme.vide'))}</text></svg>\n`
  )
}

/** Identifiant aléatoire de page pour un nouveau diagramme. */
export function idAleatoire(): string {
  const octets = new Uint8Array(15)
  crypto.getRandomValues(octets)
  return btoa(String.fromCharCode(...octets)).replace(/\+/g, '-').replace(/\//g, '_')
}

/** Nom d'un nouveau diagramme : « Diagramme AAAA-MM-JJ HHhMM.drawio.svg » (rang ≥ 2 : « (2) »…). */
export function nomNouveauDiagramme(horodatage: string, rang = 1): string {
  return `${t('nom.nouveauDiagramme', { date: horodatage })}${rang > 1 ? ` (${rang})` : ''}.drawio.svg`
}

export const estDiagramme = (chemin: string) => chemin.toLowerCase().endsWith('.drawio.svg')

/** Adresse du cadre de draw.io (dans la langue de l'interface : fr, en, es ou de). */
export function adresseDrawio(version: string, sombre: boolean, langue: Langue = langueCourante()): string {
  const p = new URLSearchParams({
    embed: '1',
    proto: 'json',
    ui: 'simple',
    dark: sombre ? '1' : '0',
    lang: langue,
    spin: '1',
    noSaveBtn: '1',
    noExitBtn: '1',
    saveAndExit: '0',
  })
  return `/drawio/${encodeURIComponent(version)}/index.html?${p.toString()}`
}
