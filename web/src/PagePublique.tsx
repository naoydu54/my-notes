import { useEffect, useRef, useState } from 'react'
import { ErreurApi, lirePublic, urlBrutPublic } from './api'
import { genreIntegration } from './liens'
import { afficherNote } from './lecture/integrations'
import { useT } from './i18n'

/** Pièces jointes qu'une page publique peut afficher (le serveur refait ce contrôle). */
const PUBLIABLE = new Set(['image', 'drawio', 'pdf'])

/** Résolution des cibles pour la page publique : seules les images et PDF sont disponibles. */
export function resolutionsPubliques(cibles: string[]): Map<string, string | null> {
  return new Map(cibles.map((c) => [c, PUBLIABLE.has(genreIntegration(c)) ? c : null]))
}

/**
 * Page publique d'une note partagée (/partage/<jeton>) : lecture seule, sans
 * connexion. Rendu assaini ; les liens vers d'autres notes sont du simple texte.
 */
export function PagePublique({ jeton }: { jeton: string }) {
  const [etat, setEtat] = useState<{ nom: string; contenu: string } | { erreur: string } | null>(null)
  const conteneur = useRef<HTMLDivElement>(null)
  const t = useT()

  useEffect(() => {
    if (jeton === '') {
      setEtat({ erreur: t('partage.lienInvalide') })
      return
    }
    lirePublic(jeton)
      .then((r) => {
        setEtat(r)
        if (r.nom) document.title = r.nom
      })
      .catch((e: unknown) =>
        setEtat({
          erreur:
            e instanceof ErreurApi && e.statut === 404
              ? t('partage.lienInvalide')
              : e instanceof Error
                ? e.message
                : String(e),
        }),
      )
  }, [jeton])

  const contenu = etat && 'contenu' in etat ? etat.contenu : null
  useEffect(() => {
    const el = conteneur.current
    if (!el || contenu === null) return
    let annule = false
    void afficherNote(el, contenu.replace(/\r\n?/g, '\n'), {
      depuis: '',
      profondeur: 0,
      ancetres: new Set(),
      lire: () => Promise.reject(new Error('indisponible')),
      resoudre: async (cibles) => resolutionsPubliques(cibles),
      estAnnule: () => annule,
      nettoyages: [],
      options: { public: true },
      urlBrut: (c) => urlBrutPublic(jeton, c),
      diagrammesCliquables: false,
    })
    return () => {
      annule = true
    }
  }, [contenu, jeton])

  if (etat === null) {
    return (
      <main className="centre">
        <p>{t('commun.chargement')}</p>
      </main>
    )
  }
  if ('erreur' in etat) {
    return (
      <main className="centre">
        <p className="erreur" role="alert">
          {etat.erreur}
        </p>
      </main>
    )
  }
  return (
    <div className="page-publique">
      <header className="entete-note">
        <h1>{etat.nom.replace(/\.md$/i, '')}</h1>
        <span className="indicateur">{t('fichier.lectureSeule')}</span>
      </header>
      <div
        className="lecture"
        onClick={(e) => {
          // Liens internes vers un titre de la note : défilement.
          const a = e.target instanceof Element ? e.target.closest<HTMLElement>('a[data-titre]') : null
          if (!a) return
          e.preventDefault()
          const voulu = (a.dataset.titre ?? '').trim().toLowerCase()
          const titre = Array.from(conteneur.current?.querySelectorAll<HTMLElement>('h1, h2, h3, h4, h5, h6') ?? []).find(
            (h) => (h.textContent ?? '').trim().toLowerCase() === voulu,
          )
          titre?.scrollIntoView({ block: 'start' })
        }}
      >
        <div className="contenu-lecture" ref={conteneur} />
      </div>
    </div>
  )
}
