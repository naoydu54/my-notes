import { t } from '../i18n'

// Photos prises avec le téléphone et images ajoutées à une note : réduction
// avant l'envoi (taille d'affichage raisonnable, envoi plus rapide en 4G),
// réglage propre à l'appareil et nom des photos prises avec l'appareil photo.
//
// Réduire une image la redessine dans un canevas puis la réencode : le
// fichier envoyé ne contient plus aucune métadonnée EXIF, en particulier plus
// la position GPS du lieu de prise de vue. C'est voulu : une note peut être
// partagée par un lien public, avec ses images. Pour la même raison, une
// image trop petite pour être réduite mais qui contient une position GPS
// (ou dont l'en-tête est illisible) est réencodée sans redimensionnement.
//
// La logique (dimensions, format, décision, orientation) est faite de
// fonctions pures, testées sans navigateur ; seul `reduireImage` utilise le
// canevas, avec des dépendances remplaçables pour les tests.

/** Côté le plus long d'une image réduite, en pixels. */
export const COTE_MAX = 2560
/** Au-delà de ce poids, une image est réduite même si elle est petite en pixels. */
export const SEUIL_OCTETS = 1.5 * 1024 * 1024
/** Qualité JPEG du réencodage (0 à 1). */
export const QUALITE_JPEG = 0.85

// --- Réglage (propre à l'appareil) --------------------------------------------------

/** Clé du stockage local : '0' = envoyer les originaux ; absente ou '1' = réduire. */
export const CLE_REDUIRE_PHOTOS = 'notes.reduirePhotos'

type Lecteur = Pick<Storage, 'getItem'>
type Ecrivain = Pick<Storage, 'setItem'>

function stockage(): Storage | null {
  try {
    return typeof localStorage === 'undefined' ? null : localStorage
  } catch {
    return null
  }
}

/** Réduction des photos activée sur cet appareil (oui par défaut). */
export function reductionActivee(s: Lecteur | null = stockage()): boolean {
  try {
    return s?.getItem(CLE_REDUIRE_PHOTOS) !== '0'
  } catch {
    return true
  }
}

export function choisirReduction(actif: boolean, s: Ecrivain | null = stockage()) {
  try {
    s?.setItem(CLE_REDUIRE_PHOTOS, actif ? '1' : '0')
  } catch {
    // Stockage indisponible : le réglage par défaut (réduire) s'applique.
  }
}

// --- Appareil photo -----------------------------------------------------------------

/**
 * Appareil tactile, donc probablement muni d'un appareil photo (téléphone,
 * tablette) : l'entrée « Prendre une photo » n'est proposée que là.
 */
export function appareilTactile(m: ((requete: string) => { matches: boolean }) | undefined = mediaRequete()): boolean {
  try {
    return m?.('(pointer: coarse)').matches ?? false
  } catch {
    return false
  }
}

function mediaRequete() {
  return typeof window !== 'undefined' && typeof window.matchMedia === 'function'
    ? (q: string) => window.matchMedia(q)
    : undefined
}

const deux = (n: number) => String(n).padStart(2, '0')

/** « Photo AAAA-MM-JJ à HHhMM.jpg » (heure locale, traduit), avec l'extension du type. */
export function nomPhoto(d: Date, type = 'image/jpeg'): string {
  const base = t('nom.photo', {
    date: `${d.getFullYear()}-${deux(d.getMonth() + 1)}-${deux(d.getDate())}`,
    h: deux(d.getHours()),
    min: deux(d.getMinutes()),
  })
  return `${base}.${extensionPour(type)}`
}

// --- Décision et format ---------------------------------------------------------------

/**
 * Types d'images que l'on sait réduire. Jamais GIF (animations) ni SVG
 * (dessin vectoriel : le redessiner le dégraderait).
 */
const RETOUCHABLES = new Set(['image/jpeg', 'image/jpg', 'image/pjpeg', 'image/png', 'image/webp', 'image/heic', 'image/heif'])

/** Le type MIME désigne-t-il une image que l'on sait réduire ? */
export function estRetouchable(type: string): boolean {
  return RETOUCHABLES.has(type.toLowerCase())
}

export interface Dimensions {
  largeur: number
  hauteur: number
}

/**
 * Dimensions après réduction : le plus long côté ramené à `coteMax`, les
 * proportions conservées. Inchangées si l'image est déjà assez petite.
 */
export function dimensionsCibles(d: Dimensions, coteMax = COTE_MAX): Dimensions {
  const plusLong = Math.max(d.largeur, d.hauteur)
  if (plusLong <= coteMax) return { largeur: d.largeur, hauteur: d.hauteur }
  const echelle = coteMax / plusLong
  return {
    largeur: Math.max(1, Math.round(d.largeur * echelle)),
    hauteur: Math.max(1, Math.round(d.hauteur * echelle)),
  }
}

/**
 * Faut-il réduire cette image ? Oui si c'est une image retouchable qui dépasse
 * `COTE_MAX` pixels de côté ou `SEUIL_OCTETS` octets.
 */
export function aReduire(f: { type: string; size: number }, d: Dimensions): boolean {
  if (!estRetouchable(f.type)) return false
  return Math.max(d.largeur, d.hauteur) > COTE_MAX || f.size > SEUIL_OCTETS
}

/**
 * Format du réencodage : JPEG (le plus compact pour une photo), sauf image
 * avec transparence, gardée en PNG (le JPEG remplacerait le transparent par
 * du noir). Le WebP n'est pas produit : Safari ne sait pas l'encoder.
 */
export function formatSortie(transparence: boolean): 'image/jpeg' | 'image/png' {
  return transparence ? 'image/png' : 'image/jpeg'
}

/** Au moins un pixel non opaque (données RGBA d'un canevas) ? */
export function aDeLaTransparence(rgba: ArrayLike<number>): boolean {
  for (let i = 3; i < rgba.length; i += 4) if ((rgba[i] ?? 255) < 255) return true
  return false
}

/**
 * Garder le résultat réencodé ? Oui s'il a été redimensionné ou s'il est plus
 * léger ; sinon l'original (réencoder sans rien gagner n'a pas d'intérêt).
 */
export function garderResultat(original: { size: number }, resultat: { size: number }, redimensionne: boolean): boolean {
  return redimensionne || resultat.size < original.size
}

const EXTENSIONS: Record<string, string> = {
  'image/jpeg': 'jpg',
  'image/png': 'png',
  'image/webp': 'webp',
  'image/gif': 'gif',
}

function extensionPour(type: string): string {
  return EXTENSIONS[type.toLowerCase()] ?? 'jpg'
}

/**
 * Nom du fichier après réencodage : même nom, extension adaptée au nouveau
 * format (« IMG_1234.HEIC » → « IMG_1234.jpg », « plan.png » en JPEG →
 * « plan.jpg »). Nom inchangé si l'extension convient déjà.
 */
export function nomApresReduction(nom: string, type: string): string {
  const ext = extensionPour(type)
  const m = /^(.*)\.([a-z0-9]+)$/i.exec(nom)
  const actuelle = m?.[2]?.toLowerCase()
  if (actuelle === ext || (ext === 'jpg' && actuelle === 'jpeg')) return nom
  return `${m?.[1] || nom}.${ext}`
}

// --- Orientation (contrôle de sécurité) -----------------------------------------------------

/**
 * En-tête d'un JPEG, lu dans ses octets : orientation EXIF (1 à 8),
 * dimensions brutes (segment SOF) et présence d'une position GPS (pointeur
 * GPS 0x8825 dans les métadonnées EXIF) : true, false, ou null si les octets
 * sont illisibles ou tronqués avant le début des données d'image.
 * null si ce n'est pas un JPEG.
 */
export function lireEnteteJpeg(o: Uint8Array): { orientation: number; brut: Dimensions | null; gps: boolean | null } | null {
  if (o.length < 4 || o[0] !== 0xff || o[1] !== 0xd8) return null
  const vue = new DataView(o.buffer, o.byteOffset, o.byteLength)
  let orientation = 1
  let brut: Dimensions | null = null
  let gps: boolean | null = false
  let i = 2
  for (;;) {
    if (i + 4 > o.length || o[i] !== 0xff) return { orientation, brut, gps: null } // tronqué ou mal formé
    const marqueur = o[i + 1] ?? 0
    if (marqueur === 0xff) {
      i++ // remplissage
      continue
    }
    if (marqueur === 0xd9 || marqueur === 0xda) break // fin d'image ou début des données
    const longueur = vue.getUint16(i + 2)
    const debut = i + 4
    const fin = Math.min(o.length, i + 2 + longueur)
    if (marqueur === 0xe1 && debut + 6 <= fin && String.fromCharCode(...o.subarray(debut, debut + 4)) === 'Exif') {
      const tiff = lireTiff(vue, debut + 6, fin)
      if (!tiff) gps = null
      else {
        if (tiff.orientation) orientation = tiff.orientation
        if (tiff.gps) gps = true
        else if (gps !== true && i + 2 + longueur > o.length) gps = null
      }
    } else if (marqueur >= 0xc0 && marqueur <= 0xcf && marqueur !== 0xc4 && marqueur !== 0xc8 && marqueur !== 0xcc) {
      if (debut + 5 <= o.length) brut = { hauteur: vue.getUint16(debut + 1), largeur: vue.getUint16(debut + 3) }
    }
    i += 2 + longueur
  }
  return { orientation, brut, gps }
}

/**
 * Lit le premier répertoire (IFD0) d'un bloc TIFF/EXIF commençant en `tiff` :
 * orientation (0x0112) et pointeur vers les données GPS (0x8825). null si
 * illisible.
 */
function lireTiff(v: DataView, tiff: number, fin: number): { orientation: number | null; gps: boolean } | null {
  if (tiff + 8 > fin) return null
  const ordre = v.getUint16(tiff)
  const le = ordre === 0x4949 // « II » : petit-boutiste
  if (!le && ordre !== 0x4d4d) return null
  const ifd = tiff + v.getUint32(tiff + 4, le)
  if (ifd + 2 > fin) return null
  const n = v.getUint16(ifd, le)
  let orientation: number | null = null
  let gps = false
  for (let k = 0; k < n; k++) {
    const e = ifd + 2 + k * 12
    if (e + 12 > fin) return null
    const etiquette = v.getUint16(e, le)
    if (etiquette === 0x0112) {
      const val = v.getUint16(e + 8, le)
      if (val >= 1 && val <= 8) orientation = val
    } else if (etiquette === 0x8825) gps = true
  }
  return { orientation, gps }
}

/** Bloc TIFF d'un bloc EXIF PNG/WebP (certains logiciels le préfixent de « Exif\0\0 »). */
function gpsDansBlocExif(v: DataView, o: Uint8Array, debut: number, fin: number): boolean | null {
  const decalage = fin - debut >= 6 && String.fromCharCode(...o.subarray(debut, debut + 4)) === 'Exif' ? 6 : 0
  return lireTiff(v, debut + decalage, fin)?.gps ?? null
}

/**
 * L'image contient-elle une position GPS dans ses métadonnées ? Lecture
 * légère des octets du fichier entier : JPEG (segment APP1 « Exif »), PNG
 * (bloc eXIf), WebP (bloc EXIF). true / false, ou null si l'on ne peut pas
 * l'affirmer (fichier illisible, tronqué, format inconnu) : dans le doute,
 * l'image est réencodée.
 */
export function contientPositionGps(o: Uint8Array): boolean | null {
  const v = new DataView(o.buffer, o.byteOffset, o.byteLength)
  const texte = (d: number, n: number) => (d + n <= o.length ? String.fromCharCode(...o.subarray(d, d + n)) : '')
  if (o[0] === 0xff && o[1] === 0xd8) return lireEnteteJpeg(o)?.gps ?? null
  if (texte(0, 8) === '\x89PNG\r\n\x1a\n') {
    let gps: boolean | null = false
    for (let i = 8; ; ) {
      if (i + 8 > o.length) return null // tronqué avant IEND
      const longueur = v.getUint32(i)
      const type = texte(i + 4, 4)
      const fin = i + 8 + longueur
      if (fin > o.length) return null
      if (type === 'eXIf') {
        const r = gpsDansBlocExif(v, o, i + 8, fin)
        if (r === null) gps = null
        else if (r) return true
      }
      if (type === 'IEND') return gps
      i = fin + 4 // + CRC
    }
  }
  if (texte(0, 4) === 'RIFF' && texte(8, 4) === 'WEBP') {
    let gps: boolean | null = false
    const finRiff = Math.min(o.length, 8 + v.getUint32(4, true))
    for (let i = 12; i + 8 <= finRiff; ) {
      const longueur = v.getUint32(i + 4, true)
      const fin = i + 8 + longueur
      if (fin > o.length) return null
      if (texte(i, 4) === 'EXIF') {
        const r = gpsDansBlocExif(v, o, i + 8, fin)
        if (r === null) gps = null
        else if (r) return true
      }
      i = fin + (longueur % 2) // blocs alignés sur 2 octets
    }
    return finRiff < 8 + v.getUint32(4, true) ? null : gps
  }
  return null
}

/**
 * Le décodeur a-t-il ignoré une rotation d'un quart de tour (orientations 5
 * à 8, photo prise téléphone à la verticale) ? Il l'a ignorée si l'image
 * décodée a les dimensions brutes au lieu des dimensions permutées : la photo
 * serait alors « couchée ». Les orientations 2 à 4 (miroir, demi-tour) ne
 * changent pas les dimensions et ne peuvent pas être vérifiées ainsi.
 */
export function rotationIgnoree(orientation: number, brut: Dimensions | null, decode: Dimensions): boolean {
  if (orientation < 5 || orientation > 8 || !brut || brut.largeur === brut.hauteur) return false
  return decode.largeur === brut.largeur && decode.hauteur === brut.hauteur
}

/**
 * Transformation du canevas (a, b, c, d, e, f de setTransform) qui applique
 * l'orientation EXIF à une image dessinée en (0, 0, l, h), l et h étant ses
 * dimensions (réduites) avant rotation.
 */
export function matriceOrientation(orientation: number, l: number, h: number): [number, number, number, number, number, number] {
  switch (orientation) {
    case 2: return [-1, 0, 0, 1, l, 0]
    case 3: return [-1, 0, 0, -1, l, h]
    case 4: return [1, 0, 0, -1, 0, h]
    case 5: return [0, 1, 1, 0, 0, 0]
    case 6: return [0, 1, -1, 0, h, 0]
    case 7: return [0, -1, -1, 0, h, l]
    case 8: return [0, -1, 1, 0, 0, l]
    default: return [1, 0, 0, 1, 0, 0]
  }
}

// --- Réduction (navigateur) ---------------------------------------------------------------

/** Image décodée, prête à dessiner (ImageBitmap ou élément <img>). */
export interface ImageDecodee {
  source: CanvasImageSource
  largeur: number
  hauteur: number
  liberer: () => void
}

/** Ce dont la réduction a besoin du navigateur (remplacé dans les tests). */
export interface OutilsImage {
  decoder: (f: Blob) => Promise<ImageDecodee>
  /**
   * Dessine `source` en (0, 0, l, h) après `matrice`, sur un canevas
   * largeur × hauteur ; renvoie de quoi lire les pixels et encoder.
   */
  dessiner: (
    source: CanvasImageSource,
    toile: Dimensions,
    l: number,
    h: number,
    matrice: [number, number, number, number, number, number],
  ) => {
    pixels: () => ArrayLike<number>
    encoder: (type: string, qualite: number) => Promise<Blob | null>
    liberer: () => void
  }
}

/** Résultat : le fichier à envoyer (réduit, ou l'original) et son nom. */
export interface ImagePreparee {
  fichier: Blob
  nom: string
  reduite: boolean
}

/**
 * Réduit l'image si elle le mérite (voir `aReduire`). Ne lève jamais
 * d'erreur : en cas d'échec (navigateur ancien, mémoire insuffisante, format
 * non décodable), l'original est renvoyé tel quel.
 */
export async function reduireImage(
  f: Blob,
  nom: string,
  outils: OutilsImage | null = outilsNavigateur(),
): Promise<ImagePreparee> {
  const original: ImagePreparee = { fichier: f, nom, reduite: false }
  if (!outils || !estRetouchable(f.type)) return original
  let image: ImageDecodee | null = null
  let toile: ReturnType<OutilsImage['dessiner']> | null = null
  try {
    image = await outils.decoder(f)
    const decode = { largeur: image.largeur, hauteur: image.hauteur }
    const grande = aReduire(f, decode)
    // Petite image : lue en entier (1,5 Mo au plus) pour y chercher une position GPS.
    const octets = new Uint8Array(await (grande ? f.slice(0, 256 * 1024) : f).arrayBuffer())
    // Position GPS (ou doute) : réencodée même petite, pour la retirer.
    const nettoyer = !grande && contientPositionGps(octets) !== false
    if (!grande && !nettoyer) return original
    // Photo couchée ? (décodeur qui ignore l'orientation EXIF)
    let orientation = 1
    const entete = lireEnteteJpeg(octets)
    if (entete && rotationIgnoree(entete.orientation, entete.brut, decode)) orientation = entete.orientation
    const cible = dimensionsCibles(decode) // dimensions avant rotation
    const quart = orientation >= 5
    const dims = quart ? { largeur: cible.hauteur, hauteur: cible.largeur } : cible
    toile = outils.dessiner(image.source, dims, cible.largeur, cible.hauteur, matriceOrientation(orientation, cible.largeur, cible.hauteur))
    image.liberer()
    image = null
    // Transparence possible seulement pour PNG et WebP.
    const transparence = /png|webp/i.test(f.type) && aDeLaTransparence(toile.pixels())
    const type = formatSortie(transparence)
    const blob = await toile.encoder(type, QUALITE_JPEG)
    if (!blob || blob.size === 0) return original
    // Le navigateur peut produire un autre format que celui demandé (PNG).
    const typeObtenu = blob.type || type
    if (!/^image\/(jpeg|png)$/.test(typeObtenu)) return original
    const redimensionne = cible.largeur !== decode.largeur || cible.hauteur !== decode.hauteur || quart
    // Image réencodée pour retirer la position GPS : gardée même si plus lourde.
    if (!nettoyer && !garderResultat(f, blob, redimensionne)) return original
    return { fichier: blob, nom: nomApresReduction(nom, typeObtenu), reduite: true }
  } catch {
    return original
  } finally {
    image?.liberer()
    toile?.liberer()
  }
}

/**
 * Fichier à envoyer selon le réglage : l'original tel quel si la réduction
 * est désactivée (ou si ce n'est pas une image retouchable : PDF, GIF, SVG…),
 * sinon le résultat de `reduireImage`.
 */
export function preparerEnvoi(
  f: Blob,
  nom: string,
  reduire: boolean = reductionActivee(),
  outils: OutilsImage | null = outilsNavigateur(),
): Promise<ImagePreparee> {
  if (!reduire || !estRetouchable(f.type)) return Promise.resolve({ fichier: f, nom, reduite: false })
  return reduireImage(f, nom, outils)
}

/** Outils réels du navigateur ; null si le canevas n'est pas disponible. */
export function outilsNavigateur(): OutilsImage | null {
  if (typeof document === 'undefined' || typeof HTMLCanvasElement === 'undefined') return null
  return {
    decoder: decoderNavigateur,
    dessiner: (source, toile, l, h, matrice) => {
      let canevas: HTMLCanvasElement | null = document.createElement('canvas')
      canevas.width = toile.largeur
      canevas.height = toile.hauteur
      const ctx = canevas.getContext('2d')
      if (!ctx) throw new Error('canvas 2d')
      ctx.imageSmoothingEnabled = true
      ctx.imageSmoothingQuality = 'high'
      ctx.setTransform(...matrice)
      ctx.drawImage(source, 0, 0, l, h)
      ctx.setTransform(1, 0, 0, 1, 0, 0)
      return {
        pixels: () => ctx.getImageData(0, 0, toile.largeur, toile.hauteur).data,
        encoder: (type, qualite) =>
          new Promise<Blob | null>((resoudre) => {
            if (!canevas) return resoudre(null)
            canevas.toBlob(resoudre, type, qualite)
          }),
        liberer: () => {
          // Rend la mémoire du canevas tout de suite (Safari la garde sinon longtemps).
          if (canevas) {
            canevas.width = 0
            canevas.height = 0
            canevas = null
          }
        },
      }
    },
  }
}

/**
 * Décode l'image en appliquant l'orientation EXIF : createImageBitmap avec
 * imageOrientation « from-image », sinon un élément <img> (les navigateurs
 * actuels appliquent l'orientation EXIF aux images et à leur dessin dans un
 * canevas). Adresse blob: : permise par la CSP (img-src blob:).
 */
async function decoderNavigateur(f: Blob): Promise<ImageDecodee> {
  if (typeof createImageBitmap === 'function') {
    try {
      const b = await createImageBitmap(f, { imageOrientation: 'from-image' })
      return { source: b, largeur: b.width, hauteur: b.height, liberer: () => b.close() }
    } catch {
      // Option ou format non pris en charge : essai avec <img>.
    }
  }
  const url = URL.createObjectURL(f)
  try {
    const img = new Image()
    img.src = url
    await img.decode()
    return { source: img, largeur: img.naturalWidth, hauteur: img.naturalHeight, liberer: () => URL.revokeObjectURL(url) }
  } catch (e) {
    URL.revokeObjectURL(url)
    throw e
  }
}
