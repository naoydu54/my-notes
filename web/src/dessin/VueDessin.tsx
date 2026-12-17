// Éditeur de dessin Excalidraw (chargé à la demande : ce module importe la bibliothèque).

import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { ecrireFichier, ErreurApi, lireFichier, surReconnexion } from '../api'
import { BandeauxEnregistrement, Indicateur } from '../Enregistrement'
import type { InfoEtat } from '../enregistreur'
import type { PropsVueFichier } from '../VueFichier'
import { EnregistreurDessin } from './enregistreurDessin'
import { Excalidraw, exportToBlob, exportToSvg, getSceneVersion, MainMenu, serializeAsJSON } from './moduleExcalidraw'
import { integrerPolices, nomExport, telecharger } from './export'
import { Dialogue } from '../Dialogue'
import { avecSource, classerLienElement, dessinNonVide, LARGEUR_TELEPHONE, lireDessin, type DonneesDessin } from './scene'
import { useThemeAffiche } from '../apparence'
import { depuisAncre } from '../chemins'
import { t as tCourant, useLangue, useT, type Langue } from '../i18n'

/** Code de langue d'Excalidraw (traductions intégrées au build, chargées à la demande). */
const LANGUES_EXCALIDRAW: Record<Langue, string> = { fr: 'fr-FR', en: 'en', es: 'es-ES', de: 'de-DE' }

type ApiExcalidraw = Parameters<NonNullable<Parameters<typeof Excalidraw>[0]['excalidrawAPI']>>[0]

/** Taille maximale (pixels) du côté le plus long d'un export PNG. */
const COTE_MAX_PNG = 8000

/** Exporte la scène affichée en image (fond clair, comme à l'écran en thème clair). */
async function exporterImage(a: ApiExcalidraw, format: 'png' | 'svg'): Promise<Blob> {
  const elements = a.getSceneElements()
  if (elements.length === 0) throw new Error(tCourant('dessin.vide'))
  const appState = { ...a.getAppState(), exportBackground: true, exportWithDarkMode: false, exportEmbedScene: false }
  const files = a.getFiles()
  if (format === 'png') {
    return exportToBlob({
      elements,
      appState,
      files,
      exportPadding: 16,
      mimeType: 'image/png',
      // Double résolution (écrans haute densité), bornée.
      getDimensions: (l: number, h: number) => {
        const echelle = Math.min(2, COTE_MAX_PNG / Math.max(l, h, 1))
        return { width: Math.round(l * echelle), height: Math.round(h * echelle), scale: echelle }
      },
    } as Parameters<typeof exportToBlob>[0])
  }
  // Polices intégrées par nous (voir export.ts) : skipInliningFonts évite le module qui exige 'unsafe-eval'.
  const svg = await exportToSvg({ elements, appState, files, exportPadding: 16, skipInliningFonts: true } as Parameters<
    typeof exportToSvg
  >[0])
  const base = Array.isArray(window.EXCALIDRAW_ASSET_PATH) ? (window.EXCALIDRAW_ASSET_PATH[0] ?? '') : (window.EXCALIDRAW_ASSET_PATH ?? '')
  await integrerPolices(svg, __POLICES_EXCALIDRAW__, base)
  const texte = new XMLSerializer().serializeToString(svg)
  return new Blob(['<?xml version="1.0" encoding="UTF-8"?>\n', texte], { type: 'image/svg+xml' })
}

type Etat =
  | { type: 'chargement' }
  | { type: 'erreur'; message: string }
  | { type: 'pret'; enr: EnregistreurDessin; donnees: DonneesDessin }


export default function VueDessin(p: PropsVueFichier & { titre: string }) {
  const { chemin, generation, enregistreurRef, onArbreModifie, onAvis, titre } = p
  const [dialogue, setDialogue] = useState<ReactNode>(null)
  const rappels = useRef(p)
  rappels.current = p
  const [etat, setEtat] = useState<Etat>({ type: 'chargement' })
  const themeSombre = useThemeAffiche().sombre
  const [info, setInfo] = useState<InfoEtat>({ etat: 'enregistre' })
  const [rechargement, setRechargement] = useState(0)
  // Sur téléphone, ouverture en mode lecture (déplacement et zoom seulement).
  const [lecture, setLecture] = useState(() => window.innerWidth < LARGEUR_TELEPHONE)
  const api = useRef<ApiExcalidraw | null>(null)
  const t = useT()
  const langue = useLangue()

  useEffect(() => {
    let annule = false
    let enr: EnregistreurDessin | null = null
    setEtat({ type: 'chargement' })
    setInfo({ etat: 'enregistre' })
    lireFichier(chemin)
      .then((f) => {
        if (annule) return
        if (!f.modifiable) throw new Error(tCourant('dessin.nonUtf8'))
        const { donnees, format } = lireDessin(f.contenu)
        enr = new EnregistreurDessin(chemin, f.contenu, f.version, format, ecrireFichier, (i) => {
          if (!annule) setInfo(i)
        })
        enregistreurRef.current = enr
        // Dessin vide (« ouvrir pour dessiner ») : directement en mode dessin, même sur téléphone.
        if (!dessinNonVide(donnees.elements)) setLecture(false)
        setEtat({ type: 'pret', enr, donnees })
      })
      .catch((e: unknown) => {
        if (annule) return
        const message =
          e instanceof ErreurApi && e.statut === 404
            ? tCourant('dessin.introuvable')
            : e instanceof Error
              ? e.message
              : String(e)
        setEtat({ type: 'erreur', message })
      })
    return () => {
      annule = true
      if (enr) {
        enr.arreter()
        if (enregistreurRef.current === enr) enregistreurRef.current = null
      }
    }
  }, [chemin, generation, rechargement, enregistreurRef])

  const recharger = () => setRechargement((r) => r + 1)
  // Reconnexion après une expiration de session : une vue restée en erreur réessaie toute seule.
  const enErreur = useRef(false)
  enErreur.current = etat.type === 'erreur'
  useEffect(
    () =>
      surReconnexion(() => {
        if (enErreur.current) setRechargement((r) => r + 1)
      }),
    [],
  )

  /** Retour à la note précédente (l'espace enregistre le dessin avant de le quitter). */
  const fermer = () => {
    const f = rappels.current.onFermer
    if (f) f()
    else history.back()
  }

  const exporter = (format: 'png' | 'svg') => {
    const a = api.current
    if (!a) return
    setDialogue(null)
    onAvis(t('dessin.exportEnCours', { format: format.toUpperCase() }))
    exporterImage(a, format)
      .then((blob) => {
        telecharger(blob, nomExport(titre, format))
        onAvis(t('dessin.imageTelechargee', { nom: nomExport(titre, format) }))
      })
      .catch((e: unknown) => onAvis(t('dessin.exportImpossible', { message: e instanceof Error ? e.message : String(e) })))
  }

  const choisirExport = () =>
    setDialogue(
      <Dialogue
        titre={t('dessin.exporterTitre')}
        onFermer={() => setDialogue(null)}
        actions={
          <button type="button" className="secondaire" onClick={() => setDialogue(null)}>
            {t('commun.annuler')}
          </button>
        }
      >
        <p>{t('dessin.exporterTexte')}</p>
        <div className="menu-actions">
          <button type="button" className="principal" onClick={() => exporter('png')}>
            {t('dessin.png')}
          </button>
          <button type="button" className="secondaire" onClick={() => exporter('svg')}>
            {t('dessin.svg')}
          </button>
        </div>
      </Dialogue>,
    )

  const boutonFermer = (
    <button type="button" className="principal bouton-entete bouton-fermer" onClick={fermer} title={t('dessin.fermer')}>
      {t('commun.fermer')}
    </button>
  )

  // Données du fichier transmises telles quelles : Excalidraw les complète (restore).
  const donneesInitiales = useMemo(() => {
    if (etat.type !== 'pret') return null
    const d = etat.donnees
    // L'outil actif enregistré (crayon…) n'est pas repris : ouverture avec l'outil de sélection.
    const { activeTool: _outil, ...appState } = d.appState ?? {}
    return { elements: d.elements ?? [], appState, files: d.files ?? {}, scrollToContent: true }
  }, [etat])

  if (etat.type === 'chargement') {
    return (
      <article className="vue vue-dessin">
        <header className="entete-note">
          <h1>{titre}</h1>
          {boutonFermer}
        </header>
        <p className="discret marge">{t('dessin.chargement')}</p>
      </article>
    )
  }
  if (etat.type === 'erreur') {
    return (
      <article className="vue vue-dessin">
        <header className="entete-note">
          <h1>{titre}</h1>
          {boutonFermer}
        </header>
        <div className="marge">
          <p className="erreur" role="alert">
            {etat.message}
          </p>
          <button type="button" className="secondaire" onClick={recharger}>
            {t('commun.reessayer')}
          </button>
        </div>
      </article>
    )
  }

  const { enr, donnees } = etat
  const serialiser = () => {
    const a = api.current
    if (!a) throw new Error(tCourant('dessin.indisponible'))
    const json = serializeAsJSON(a.getSceneElementsIncludingDeleted(), a.getAppState(), a.getFiles(), 'local')
    return avecSource(json, donnees.source)
  }
  const interaction = () => {
    if (api.current && !lecture) enr.interaction(serialiser)
  }

  return (
    <article className="vue vue-dessin">
      <header className="entete-note">
        <h1>{titre}</h1>
        <Indicateur info={info} />
        <button
          type="button"
          className="secondaire bouton-entete"
          onClick={choisirExport}
          title={t('dessin.exporterImage')}
          aria-label={t('dessin.exporterImage')}
        >
          <span aria-hidden="true">⤓</span>
          <span className="libelle-entete"> {t('dessin.exporter')}</span>
        </button>
        <button
          type="button"
          className="secondaire bascule-mode"
          aria-pressed={lecture}
          onClick={() => setLecture((l) => !l)}
          title={lecture ? t('dessin.modifier') : t('dessin.passerLecture')}
        >
          {lecture ? t('fichier.modifier') : t('fichier.lecture')}
        </button>
        {boutonFermer}
      </header>
      <BandeauxEnregistrement
        info={info}
        enr={enr}
        chemin={chemin}
        quoi="dessin"
        recharger={recharger}
        onArbreModifie={onArbreModifie}
        onAvis={onAvis}
      />
      <div
        className="zone-dessin"
        onPointerDownCapture={interaction}
        onKeyDownCapture={interaction}
        onPasteCapture={interaction}
        onDropCapture={interaction}
      >
        <Excalidraw
          key={`${generation}-${rechargement}`}
          initialData={donneesInitiales as never}
          excalidrawAPI={(a) => {
            const premiere = api.current === null
            api.current = a
            // Tout le dessin visible à l'ouverture (utile sur téléphone).
            if (premiere) {
              setTimeout(() => {
                const els = a.getSceneElements()
                if (els.length > 0) a.scrollToContent(els, { fitToViewport: true, viewportZoomFactor: 0.9, animate: false })
              }, 50)
            }
          }}
          onChange={(elements, appState, files) => {
            if (lecture) return
            const signature = `${getSceneVersion(elements)}|${appState.viewBackgroundColor}|${String(appState.gridSize)}|${Object.keys(files).length}`
            enr.changement(signature, serialiser)
          }}
          onLinkOpen={(element, event) => {
            // Jamais d'ouverture par Excalidraw lui-même (voir classerLienElement).
            event.preventDefault()
            const l = classerLienElement(element.link ?? '', location.origin, depuisAncre)
            if (l?.genre === 'note') p.onOuvrir(l.chemin)
            else if (l?.genre === 'externe') window.open(l.url, '_blank', 'noopener,noreferrer')
          }}
          libraryReturnUrl="about:blank"
          viewModeEnabled={lecture}
          langCode={LANGUES_EXCALIDRAW[langue]}
          theme={themeSombre ? 'dark' : 'light'}
          name={titre}
          // Aucune fonction reliée à un service en ligne.
          aiEnabled={false}
          isCollaborating={false}
          validateEmbeddable={() => false}
          UIOptions={{
            canvasActions: {
              loadScene: false,
              saveToActiveFile: false,
              export: false,
              // Remplacé par « Exporter » (l'export SVG d'Excalidraw exigerait 'unsafe-eval').
              saveAsImage: false,
              clearCanvas: true,
              changeViewBackgroundColor: true,
              toggleTheme: null,
            },
            tools: { image: true },
          }}
        >
          <MainMenu>
            <MainMenu.Item onSelect={() => exporter('png')}>{t('dessin.exporterPng')}</MainMenu.Item>
            <MainMenu.Item onSelect={() => exporter('svg')}>{t('dessin.exporterSvg')}</MainMenu.Item>
            <MainMenu.DefaultItems.ClearCanvas />
            <MainMenu.DefaultItems.ChangeCanvasBackground />
            <MainMenu.DefaultItems.Help />
          </MainMenu>
        </Excalidraw>
      </div>
      {dialogue}
    </article>
  )
}
