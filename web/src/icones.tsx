// Icônes de l'interface : petits dessins SVG écrits à la main (trait fin et
// arrondi, grille 24 × 24, dans l'esprit de Lucide), sans aucune dépendance ni
// ressource externe. Couleur héritée du texte (currentColor), décoratives
// (aria-hidden) : le libellé accessible est porté par le bouton.

import type { ButtonHTMLAttributes, ReactNode } from 'react'

const C: Record<string, ReactNode> = {
  // --- Fichiers, dossiers ---
  'note-plus': (
    <>
      <path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z" />
      <path d="M14 3v5h5" />
      <path d="M12 11v6M9 14h6" />
    </>
  ),
  'dossier-plus': (
    <>
      <path d="M4 20h16a1 1 0 0 0 1-1V8a1 1 0 0 0-1-1h-7.5l-2-3H4a1 1 0 0 0-1 1v14a1 1 0 0 0 1 1z" />
      <path d="M12 10.5v6M9 13.5h6" />
    </>
  ),
  calendrier: (
    <>
      <rect x="3.5" y="5" width="17" height="15.5" rx="2" />
      <path d="M8 3v4M16 3v4M3.5 10h17" />
      <path d="M8 14h.01M12 14h.01M16 14h.01M8 17.5h.01M12 17.5h.01" />
    </>
  ),
  note: (
    <>
      <path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z" />
      <path d="M14 3v5h5M9 13h6M9 17h4" />
    </>
  ),
  dessin: (
    <>
      <path d="M12 20h9" />
      <path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4z" />
    </>
  ),
  diagramme: (
    <>
      <rect x="3" y="3" width="7" height="6" rx="1.5" />
      <rect x="14" y="15" width="7" height="6" rx="1.5" />
      <path d="M6.5 9v3.5a2 2 0 0 0 2 2H14" />
    </>
  ),
  fichier: (
    <>
      <path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z" />
      <path d="M14 3v5h5" />
    </>
  ),
  dossier: <path d="M4 20h16a1 1 0 0 0 1-1V8a1 1 0 0 0-1-1h-7.5l-2-3H4a1 1 0 0 0-1 1v14a1 1 0 0 0 1 1z" />,
  image: (
    <>
      <rect x="3" y="3" width="18" height="18" rx="2" />
      <circle cx="9" cy="9" r="2" />
      <path d="m21 15-3.1-3.1a2 2 0 0 0-2.8 0L6 21" />
    </>
  ),

  // --- Barre et navigation ---
  panneau: (
    <>
      <rect x="3" y="3.5" width="18" height="17" rx="2" />
      <path d="M9 3.5v17" />
    </>
  ),
  recherche: (
    <>
      <circle cx="11" cy="11" r="7" />
      <path d="m20 20-3.5-3.5" />
    </>
  ),
  filtres: (
    <>
      <path d="M4 6h9M17 6h3M4 12h3M11 12h9M4 18h11M19 18h1" />
      <circle cx="15" cy="6" r="2" />
      <circle cx="9" cy="12" r="2" />
      <circle cx="17" cy="18" r="2" />
    </>
  ),
  'chevron-bas': <path d="m6 9 6 6 6-6" />,
  'chevron-droite': <path d="m9 6 6 6-6 6" />,
  'fleche-gauche': <path d="M19 12H5M11 18l-6-6 6-6" />,
  fermer: <path d="M18 6 6 18M6 6l12 12" />,
  plus: <path d="M12 5v14M5 12h14" />,
  'plus-horizontal': (
    <>
      <circle cx="5" cy="12" r="1.2" />
      <circle cx="12" cy="12" r="1.2" />
      <circle cx="19" cy="12" r="1.2" />
    </>
  ),
  coche: <path d="M20 6 9 17l-5-5" />,

  // --- En-tête de note ---
  sommaire: (
    <>
      <path d="M9 6h11M9 12h11M9 18h11" />
      <path d="M4 6h.01M4 12h.01M4 18h.01" />
    </>
  ),
  historique: (
    <>
      <path d="M3 12a9 9 0 1 0 2.6-6.4L3 8" />
      <path d="M3 3v5h5" />
      <path d="M12 7.5V12l3 2" />
    </>
  ),
  imprimante: (
    <>
      <path d="M7 9V3h10v6" />
      <path d="M7 18H5a2 2 0 0 1-2-2v-5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2v5a2 2 0 0 1-2 2h-2" />
      <rect x="7" y="14" width="10" height="7" rx="1" />
    </>
  ),
  livre: (
    <>
      <path d="M2.5 4.5h6a3.5 3.5 0 0 1 3.5 3.5v12a2.6 2.6 0 0 0-2.6-2.6H2.5z" />
      <path d="M21.5 4.5h-6A3.5 3.5 0 0 0 12 8v12a2.6 2.6 0 0 1 2.6-2.6h6.9z" />
    </>
  ),
  crayon: (
    <>
      <path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L8 18l-4 1 1-4z" />
      <path d="m14.5 5.5 3 3" />
    </>
  ),
  telecharger: (
    <>
      <path d="M12 3v12M7 10l5 5 5-5" />
      <path d="M5 21h14" />
    </>
  ),

  // --- Pied de la liste ---
  corbeille: (
    <>
      <path d="M3 6h18M8 6V4.5A1.5 1.5 0 0 1 9.5 3h5A1.5 1.5 0 0 1 16 4.5V6" />
      <path d="M5.5 6 6.5 19.5A1.7 1.7 0 0 0 8.2 21h7.6a1.7 1.7 0 0 0 1.7-1.5L18.5 6" />
      <path d="M10 11v6M14 11v6" />
    </>
  ),
  etiquette: <path d="M4 9h16M4 15h16M10 3 8 21M16 3l-2 18" />,
  taches: (
    <>
      <rect x="3.5" y="3.5" width="17" height="17" rx="2.5" />
      <path d="m8 12 3 3 5-6" />
    </>
  ),

  // --- Menu du compte ---
  reglages: (
    <>
      <path d="M12.2 2.5h-.4a1.8 1.8 0 0 0-1.8 1.8v.2a1.8 1.8 0 0 1-.9 1.5l-.4.2a1.8 1.8 0 0 1-1.8 0l-.1-.1a1.8 1.8 0 0 0-2.5.7l-.2.4a1.8 1.8 0 0 0 .7 2.5l.1.1a1.8 1.8 0 0 1 .9 1.5v.5a1.8 1.8 0 0 1-.9 1.6l-.1.1a1.8 1.8 0 0 0-.7 2.4l.2.4a1.8 1.8 0 0 0 2.5.7l.1-.1a1.8 1.8 0 0 1 1.8 0l.4.2a1.8 1.8 0 0 1 .9 1.6v.2a1.8 1.8 0 0 0 1.8 1.8h.4a1.8 1.8 0 0 0 1.8-1.8v-.2a1.8 1.8 0 0 1 .9-1.6l.4-.2a1.8 1.8 0 0 1 1.8 0l.1.1a1.8 1.8 0 0 0 2.5-.7l.2-.4a1.8 1.8 0 0 0-.7-2.4l-.1-.1a1.8 1.8 0 0 1-.9-1.6v-.5a1.8 1.8 0 0 1 .9-1.5l.1-.1a1.8 1.8 0 0 0 .7-2.5l-.2-.4a1.8 1.8 0 0 0-2.5-.7l-.1.1a1.8 1.8 0 0 1-1.8 0l-.4-.2a1.8 1.8 0 0 1-.9-1.5v-.2a1.8 1.8 0 0 0-1.8-1.8z" />
      <circle cx="12" cy="12" r="3" />
    </>
  ),
  partage: (
    <>
      <circle cx="18" cy="5" r="2.5" />
      <circle cx="6" cy="12" r="2.5" />
      <circle cx="18" cy="19" r="2.5" />
      <path d="m8.2 13.3 7.6 4.4M15.8 6.3l-7.6 4.4" />
    </>
  ),
  cle: (
    <>
      <circle cx="7.5" cy="15.5" r="4.5" />
      <path d="m10.7 12.3 9.8-9.8M17 6l3 3M14.5 8.5l2 2" />
    </>
  ),
  installer: (
    <>
      <rect x="6" y="2.5" width="12" height="19" rx="2.5" />
      <path d="M12 7v7M9 11l3 3 3-3M10.5 18.5h3" />
    </>
  ),
  clavier: (
    <>
      <rect x="2.5" y="5.5" width="19" height="13" rx="2" />
      <path d="M6.5 9.5h.01M10 9.5h.01M14 9.5h.01M17.5 9.5h.01M6.5 13h.01M17.5 13h.01M9.5 15h5" />
    </>
  ),
  deconnexion: (
    <>
      <path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4" />
      <path d="m16 17 5-5-5-5M21 12H9" />
    </>
  ),
  etoile: <path d="m12 2.8 2.8 5.8 6.4.9-4.6 4.5 1.1 6.3L12 17.3l-5.7 3 1.1-6.3-4.6-4.5 6.4-.9z" />,
  'etoile-barree': (
    <>
      <path d="M8.4 8.4 2.8 9.5l4.6 4.5-1.1 6.3 5.7-3 5.7 3-.4-2.4M18.7 13.6l2.5-4.1-6.4-.9L12 2.8 10.4 6" />
      <path d="m3 3 18 18" />
    </>
  ),
  ordre: <path d="M3 7h12M3 12h8M3 17h5M17 4v16M14 17l3 3 3-3" />,
  renommer: (
    <>
      <path d="M4 20h4L19 9a2.1 2.1 0 0 0-3-3L5 17z" />
      <path d="M13 20h7" />
    </>
  ),
  deplacer: (
    <>
      <path d="M4 20h16a1 1 0 0 0 1-1V8a1 1 0 0 0-1-1h-7.5l-2-3H4a1 1 0 0 0-1 1v14a1 1 0 0 0 1 1z" />
      <path d="M9 13.5h6M12.5 11l2.5 2.5-2.5 2.5" />
    </>
  ),
  'nouvel-onglet': (
    <>
      <rect x="3" y="4" width="18" height="16" rx="2" />
      <path d="M3 9h18M12 12v5M9.5 14.5h5" />
    </>
  ),
  partager: (
    <>
      <path d="M10 13a5 5 0 0 0 7.5.5l3-3a5 5 0 0 0-7-7l-1.7 1.7" />
      <path d="M14 11a5 5 0 0 0-7.5-.5l-3 3a5 5 0 0 0 7 7l1.7-1.7" />
    </>
  ),

  langue: (
    <>
      <circle cx="12" cy="12" r="9" />
      <path d="M3 12h18M12 3a14 14 0 0 1 0 18M12 3a14 14 0 0 0 0 18" />
    </>
  ),
  bouclier: (
    <>
      <path d="M12 21.5s7.5-3.5 7.5-9.5V5.5L12 3 4.5 5.5V12c0 6 7.5 9.5 7.5 9.5z" />
      <path d="m9 12 2 2 4-4" />
    </>
  ),
  palette: (
    <>
      <path d="M12 3a9 9 0 0 0 0 18c1.4 0 2-1 2-2 0-.6-.3-1-.6-1.4-.3-.4-.6-.8-.6-1.4 0-1 .8-1.7 1.8-1.7H16a5 5 0 0 0 5-5C21 6.3 17 3 12 3z" />
      <circle cx="7.5" cy="11" r="1" />
      <circle cx="10" cy="7" r="1" />
      <circle cx="14.5" cy="7" r="1" />
    </>
  ),
  // Mode source (texte Markdown brut) : « M↓ » dans un cadre.
  markdown: (
    <>
      <rect x="2.5" y="5" width="19" height="14" rx="2" />
      <path d="M6 15V9l2.5 3L11 9v6" />
      <path d="M17 9v6M14.5 12.5 17 15l2.5-2.5" />
    </>
  ),
  scinder: (
    <>
      <rect x="3" y="4" width="18" height="16" rx="2" />
      <path d="M12 4v16" />
    </>
  ),

  // --- Mise en forme (éditeur de texte enrichi) ---
  gras: <path d="M7 4.5h6a3.75 3.75 0 0 1 0 7.5H7zM7 12h7a3.75 3.75 0 0 1 0 7.5H7z" />,
  italique: <path d="M19 4h-9M14 20H5M15 4 9 20" />,
  barre: (
    <>
      <path d="M16 4.5H9.5a3.5 3.5 0 0 0 0 7H14M4 12h16" />
      <path d="M14.5 12a3.5 3.5 0 0 1 0 7.5H7" />
    </>
  ),
  surligneur: (
    <>
      <path d="m9 11-6 6v3h9l3-3" />
      <path d="m22 12-4.6 4.6a2 2 0 0 1-2.8 0l-5.2-5.2a2 2 0 0 1 0-2.8L14 4" />
    </>
  ),
  code: <path d="m16 18 6-6-6-6M8 6l-6 6 6 6" />,
  titre1: (
    <>
      <path d="M4 12h8M4 18V6M12 18V6" />
      <path d="m17 12 3-2v8" />
    </>
  ),
  titre2: (
    <>
      <path d="M4 12h8M4 18V6M12 18V6" />
      <path d="M21 18h-4c0-4 4-3 4-6 0-1.5-2-2.5-4-1" />
    </>
  ),
  titre3: (
    <>
      <path d="M4 12h8M4 18V6M12 18V6" />
      <path d="M17.5 10.5c1.7-1 3.5 0 3.5 1.5a2 2 0 0 1-2 2M17 17.5c2 1 4 .3 4-1.5a2 2 0 0 0-2-2" />
    </>
  ),
  puces: <path d="M9 6h11M9 12h11M9 18h11M4 6h.01M4 12h.01M4 18h.01" />,
  numeros: (
    <>
      <path d="M10 6h11M10 12h11M10 18h11" />
      <path d="M4 6h1v4M4 10h2M6 18H4c0-1 2-2 2-3s-1-1.5-2-1" />
    </>
  ),
  cases: (
    <>
      <path d="m3 17 2 2 4-4M3 7l2 2 4-4M13 6h8M13 12h8M13 18h8" />
    </>
  ),
  citation: (
    <>
      <path d="M17 6H3M21 12H8M21 18H8M3 12v6" />
    </>
  ),
  lien: (
    <>
      <path d="M10 13a5 5 0 0 0 7.5.5l3-3a5 5 0 0 0-7-7l-1.7 1.7" />
      <path d="M14 11a5 5 0 0 0-7.5-.5l-3 3a5 5 0 0 0 7 7l1.7-1.7" />
    </>
  ),
  gomme: (
    <>
      <path d="m7 21-4.3-4.3a1 1 0 0 1 0-1.4l10-10a1 1 0 0 1 1.4 0l5.6 5.6a1 1 0 0 1 0 1.4L11 21" />
      <path d="M22 21H7M5 11l9 9" />
    </>
  ),
  'texte-riche': (
    <>
      <path d="M4 7V5h11v2M9.5 5v14M7.5 19h4" />
      <path d="M14 13h7M14 17h7M17.5 9h3.5" />
    </>
  ),
}

export type NomIcone = keyof typeof C

interface Props {
  nom: NomIcone
  /** Côté en pixels (18 par défaut). */
  taille?: number
  className?: string
}

/** Icône décorative (le libellé accessible est sur le bouton qui la contient). */
export function Icone({ nom, taille = 18, className }: Props) {
  return (
    <svg
      className={className ? `icone-svg ${className}` : 'icone-svg'}
      width={taille}
      height={taille}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.75}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      focusable="false"
    >
      {C[nom]}
    </svg>
  )
}

/** Noms de toutes les icônes (tests). */
export const NOMS_ICONES = Object.keys(C) as NomIcone[]

type PropsBouton = ButtonHTMLAttributes<HTMLButtonElement> & {
  icone: NomIcone
  /** Libellé accessible (aria-label) et texte de l'infobulle. */
  libelle: string
  /** Taille de l'icône (18 par défaut). */
  taille?: number
  /** Texte visible à côté de l'icône (facultatif). */
  texte?: ReactNode
}

/**
 * Bouton-icône : libellé accessible + infobulle stylée au survol ou au focus
 * clavier (voir Infobulles.tsx). Cible tactile d'au moins 40 px (style.css).
 */
export function BoutonIcone({ icone, libelle, taille, texte, className, type, ...reste }: PropsBouton) {
  return (
    <button
      type={type ?? 'button'}
      className={className ? `bouton-icone ${className}` : 'bouton-icone'}
      aria-label={libelle}
      data-infobulle={libelle}
      {...reste}
    >
      <Icone nom={icone} taille={taille} />
      {texte}
    </button>
  )
}
