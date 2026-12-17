import { afterEach, describe, expect, it, vi } from 'vitest'
import { fixerLangueCourante, LANGUES } from '../i18n'
import {
  aDeLaTransparence,
  appareilTactile,
  aReduire,
  choisirReduction,
  contientPositionGps,
  CLE_REDUIRE_PHOTOS,
  COTE_MAX,
  dimensionsCibles,
  estRetouchable,
  formatSortie,
  garderResultat,
  lireEnteteJpeg,
  matriceOrientation,
  nomApresReduction,
  nomPhoto,
  preparerEnvoi,
  reductionActivee,
  reduireImage,
  rotationIgnoree,
  SEUIL_OCTETS,
  type OutilsImage,
} from './photos'

const Mo = 1024 * 1024

describe('dimensionsCibles', () => {
  it.each([
    [{ largeur: 4032, hauteur: 3024 }, { largeur: 2560, hauteur: 1920 }], // iPhone paysage
    [{ largeur: 3024, hauteur: 4032 }, { largeur: 1920, hauteur: 2560 }], // iPhone portrait
    [{ largeur: 8064, hauteur: 6048 }, { largeur: 2560, hauteur: 1920 }], // 48 Mpx
    [{ largeur: 2560, hauteur: 1000 }, { largeur: 2560, hauteur: 1000 }], // déjà à la limite
    [{ largeur: 800, hauteur: 600 }, { largeur: 800, hauteur: 600 }],
    [{ largeur: 10000, hauteur: 1 }, { largeur: 2560, hauteur: 1 }], // jamais 0 pixel
    [{ largeur: 3000, hauteur: 3000 }, { largeur: 2560, hauteur: 2560 }],
  ])('%o → %o', (d, attendu) => {
    expect(dimensionsCibles(d)).toEqual(attendu)
  })
})

describe('aReduire', () => {
  const petit = { largeur: 1200, hauteur: 900 }
  const grand = { largeur: 4032, hauteur: 3024 }
  it.each([
    ['photo d’iPhone', { type: 'image/jpeg', size: 3 * Mo }, grand, true],
    ['grande en pixels mais légère', { type: 'image/png', size: 400_000 }, grand, true],
    ['petite en pixels mais lourde', { type: 'image/jpeg', size: 2 * Mo }, petit, true],
    ['petite et légère', { type: 'image/jpeg', size: 300_000 }, petit, false],
    ['juste au seuil de poids', { type: 'image/jpeg', size: SEUIL_OCTETS }, petit, false],
    ['juste au-dessus du seuil', { type: 'image/jpeg', size: SEUIL_OCTETS + 1 }, petit, true],
    ['juste à la limite de côté', { type: 'image/webp', size: 100 }, { largeur: COTE_MAX, hauteur: 10 }, false],
    ['un pixel de trop', { type: 'image/webp', size: 100 }, { largeur: COTE_MAX + 1, hauteur: 10 }, true],
    ['GIF jamais retouché', { type: 'image/gif', size: 8 * Mo }, grand, false],
    ['SVG jamais retouché', { type: 'image/svg+xml', size: 8 * Mo }, grand, false],
    ['PDF jamais retouché', { type: 'application/pdf', size: 8 * Mo }, grand, false],
  ] as const)('%s', (_n, f, d, attendu) => {
    expect(aReduire(f, d)).toBe(attendu)
  })
  it('types retouchables', () => {
    for (const t of ['image/jpeg', 'image/JPEG', 'image/png', 'image/webp', 'image/heic']) expect(estRetouchable(t)).toBe(true)
    for (const t of ['image/gif', 'image/svg+xml', 'application/pdf', '', 'text/plain']) expect(estRetouchable(t)).toBe(false)
  })
})

describe('choix du format', () => {
  it('JPEG sans transparence, PNG avec', () => {
    expect(formatSortie(false)).toBe('image/jpeg')
    expect(formatSortie(true)).toBe('image/png')
  })
  it('détecte un pixel non opaque', () => {
    expect(aDeLaTransparence([1, 2, 3, 255, 4, 5, 6, 255])).toBe(false)
    expect(aDeLaTransparence([1, 2, 3, 255, 4, 5, 6, 254])).toBe(true)
    expect(aDeLaTransparence([])).toBe(false)
  })
  it('garde le résultat seulement s’il apporte quelque chose', () => {
    expect(garderResultat({ size: 100 }, { size: 200 }, true)).toBe(true)
    expect(garderResultat({ size: 100 }, { size: 50 }, false)).toBe(true)
    expect(garderResultat({ size: 100 }, { size: 150 }, false)).toBe(false)
  })
  it.each([
    ['IMG_1234.jpeg', 'image/jpeg', 'IMG_1234.jpeg'],
    ['IMG_1234.JPG', 'image/jpeg', 'IMG_1234.JPG'],
    ['IMG_1234.HEIC', 'image/jpeg', 'IMG_1234.jpg'],
    ['Plan du jardin.png', 'image/jpeg', 'Plan du jardin.jpg'],
    ['logo.webp', 'image/png', 'logo.png'],
    ['logo.png', 'image/png', 'logo.png'],
    ['sans extension', 'image/jpeg', 'sans extension.jpg'],
  ])('nom après réduction : %s (%s) → %s', (nom, type, attendu) => {
    expect(nomApresReduction(nom, type)).toBe(attendu)
  })
})

describe('nomPhoto', () => {
  afterEach(() => fixerLangueCourante('fr'))
  const date = new Date(2026, 11, 16, 9, 5, 42)
  const attendus = {
    fr: 'Photo 2026-12-16 à 09h05.jpg',
    en: 'Photo 2026-12-16 at 09.05.jpg',
    es: 'Foto 2026-12-16 a las 09.05.jpg',
    de: 'Foto 2026-12-16 um 09.05.jpg',
  }
  it.each(LANGUES)('%s', (langue) => {
    fixerLangueCourante(langue)
    expect(nomPhoto(date)).toBe(attendus[langue])
  })
  it('extension selon le type, aucun caractère refusé par le serveur', () => {
    expect(nomPhoto(date, 'image/png')).toBe('Photo 2026-12-16 à 09h05.png')
    for (const langue of LANGUES) {
      fixerLangueCourante(langue)
      expect(nomPhoto(date)).not.toMatch(/[#|[\]^`<>/\\:]/)
    }
  })
})

describe('réglage propre à l’appareil', () => {
  const memoire = () => {
    const m = new Map<string, string>()
    return { getItem: (c: string) => m.get(c) ?? null, setItem: (c: string, v: string) => void m.set(c, v), m }
  }
  it('activé par défaut, désactivable, mémorisé sous notes.reduirePhotos', () => {
    const s = memoire()
    expect(reductionActivee(s)).toBe(true)
    choisirReduction(false, s)
    expect(s.m.get(CLE_REDUIRE_PHOTOS)).toBe('0')
    expect(reductionActivee(s)).toBe(false)
    choisirReduction(true, s)
    expect(reductionActivee(s)).toBe(true)
  })
  it('stockage indisponible : réduction active, aucune erreur', () => {
    const casse = {
      getItem: () => {
        throw new Error('x')
      },
      setItem: () => {
        throw new Error('x')
      },
    }
    expect(reductionActivee(casse)).toBe(true)
    expect(reductionActivee(null)).toBe(true)
    expect(() => choisirReduction(false, casse)).not.toThrow()
  })
  it('appareil tactile selon (pointer: coarse)', () => {
    expect(appareilTactile((q) => ({ matches: q === '(pointer: coarse)' }))).toBe(true)
    expect(appareilTactile(() => ({ matches: false }))).toBe(false)
    expect(appareilTactile(undefined)).toBe(false)
  })
})

// --- Orientation ------------------------------------------------------------------

/** Bloc TIFF/EXIF minimal : IFD0 avec orientation et/ou pointeur GPS. */
function tiff(o: { orientation?: number; gps?: boolean }, petitBoutiste = true): number[] {
  const u16 = (n: number) => (petitBoutiste ? [n & 0xff, n >> 8] : [n >> 8, n & 0xff])
  const u32 = (n: number) =>
    petitBoutiste ? [n & 0xff, (n >> 8) & 0xff, (n >> 16) & 0xff, n >>> 24] : [n >>> 24, (n >> 16) & 0xff, (n >> 8) & 0xff, n & 0xff]
  const entrees: number[][] = []
  if (o.orientation !== undefined) entrees.push([...u16(0x0112), ...u16(3), ...u32(1), ...u16(o.orientation), 0, 0])
  if (o.gps) entrees.push([...u16(0x8825), ...u16(4), ...u32(1), ...u32(0)])
  return [...(petitBoutiste ? [0x49, 0x49] : [0x4d, 0x4d]), ...u16(42), ...u32(8), ...u16(entrees.length), ...entrees.flat(), ...u32(0)]
}

/** JPEG minimal : SOI, APP1 Exif (si orientation ou GPS), SOF0 (dimensions brutes), SOS. */
function enteteJpeg(orientation: number | null, largeur: number, hauteur: number, petitBoutiste = true, gps = false): Uint8Array {
  const o: number[] = [0xff, 0xd8]
  if (orientation !== null || gps) {
    const app1 = [0x45, 0x78, 0x69, 0x66, 0, 0, ...tiff({ orientation: orientation ?? undefined, gps }, petitBoutiste)]
    const l = app1.length + 2
    o.push(0xff, 0xe1, l >> 8, l & 0xff, ...app1)
  }
  o.push(0xff, 0xc0, 0, 11, 8, hauteur >> 8, hauteur & 0xff, largeur >> 8, largeur & 0xff, 1, 1, 0x11, 0)
  o.push(0xff, 0xda, 0, 8, 1, 1, 0, 0, 0x3f, 0, 0x12, 0x34, 0xff, 0xd9)
  return new Uint8Array(o)
}

const be32 = (n: number) => [n >>> 24, (n >> 16) & 0xff, (n >> 8) & 0xff, n & 0xff]
const le32 = (n: number) => [n & 0xff, (n >> 8) & 0xff, (n >> 16) & 0xff, n >>> 24]
const ascii = (t: string) => [...t].map((c) => c.charCodeAt(0))

/** PNG minimal : IHDR, eXIf facultatif (avant ou après IDAT), IDAT, IEND (CRC non vérifiés). */
function png(exif: number[] | null, apresIdat = false): Uint8Array<ArrayBuffer> {
  const bloc = (type: string, d: number[]) => [...be32(d.length), ...ascii(type), ...d, 0, 0, 0, 0]
  const x = exif ? bloc('eXIf', exif) : []
  return new Uint8Array([
    0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
    ...bloc('IHDR', [...be32(100), ...be32(80), 8, 6, 0, 0, 0]),
    ...(apresIdat ? [] : x),
    ...bloc('IDAT', [1, 2, 3]),
    ...(apresIdat ? x : []),
    ...bloc('IEND', []),
  ])
}

/** WebP minimal : VP8X, EXIF facultatif, VP8. */
function webp(exif: number[] | null): Uint8Array<ArrayBuffer> {
  const bloc = (type: string, d: number[]) => [...ascii(type), ...le32(d.length), ...d, ...(d.length % 2 ? [0] : [])]
  const corps = [
    ...ascii('WEBP'),
    ...bloc('VP8X', [exif ? 0x08 : 0, 0, 0, 0, 99, 0, 0, 79, 0, 0]),
    ...(exif ? bloc('EXIF', exif) : []),
    ...bloc('VP8 ', [1, 2, 3]),
  ]
  return new Uint8Array([...ascii('RIFF'), ...le32(corps.length), ...corps])
}

describe('détection d’une position GPS', () => {
  it.each([
    ['JPEG avec GPS', enteteJpeg(1, 800, 600, true, true), true],
    ['JPEG avec GPS (grand-boutiste)', enteteJpeg(6, 800, 600, false, true), true],
    ['JPEG avec EXIF sans GPS', enteteJpeg(6, 800, 600), false],
    ['JPEG sans EXIF', enteteJpeg(null, 800, 600), false],
    ['JPEG tronqué', enteteJpeg(null, 800, 600).subarray(0, 10), null],
    ['PNG avec eXIf GPS', png(tiff({ gps: true })), true],
    ['PNG avec eXIf GPS après IDAT', png(tiff({ gps: true }), true), true],
    ['PNG avec eXIf préfixé « Exif »', png([...ascii('Exif'), 0, 0, ...tiff({ gps: true })]), true],
    ['PNG avec eXIf sans GPS', png(tiff({ orientation: 1 })), false],
    ['PNG sans eXIf', png(null), false],
    ['PNG tronqué', png(null).subarray(0, 30), null],
    ['PNG avec eXIf illisible', png([1, 2, 3]), null],
    ['WebP avec EXIF GPS', webp(tiff({ gps: true })), true],
    ['WebP avec EXIF sans GPS', webp(tiff({ orientation: 1 })), false],
    ['WebP sans EXIF', webp(null), false],
    ['WebP tronqué', webp(tiff({ gps: true })).subarray(0, 30), null],
    ['octets inconnus', new Uint8Array(100), null],
    ['vide', new Uint8Array(0), null],
  ] as const)('%s → %s', (_n, octets, attendu) => {
    expect(contientPositionGps(octets)).toBe(attendu)
  })
})

describe('lecture de l’en-tête JPEG', () => {
  it.each([true, false])('orientation et dimensions brutes (petit-boutiste : %s)', (le) => {
    expect(lireEnteteJpeg(enteteJpeg(6, 4032, 3024, le))).toEqual({
      orientation: 6,
      brut: { largeur: 4032, hauteur: 3024 },
      gps: false,
    })
  })
  it('sans EXIF : orientation 1', () => {
    expect(lireEnteteJpeg(enteteJpeg(null, 640, 480))).toEqual({ orientation: 1, brut: { largeur: 640, hauteur: 480 }, gps: false })
  })
  it('pas un JPEG, ou tronqué : sans erreur', () => {
    expect(lireEnteteJpeg(new Uint8Array([0x89, 0x50, 0x4e, 0x47]))).toBeNull()
    expect(() => lireEnteteJpeg(enteteJpeg(6, 4032, 3024).subarray(0, 20))).not.toThrow()
  })
})

describe('photo couchée (décodeur qui ignore l’orientation)', () => {
  const brut = { largeur: 4032, hauteur: 3024 }
  it('orientation appliquée par le navigateur : rien à corriger', () => {
    expect(rotationIgnoree(6, brut, { largeur: 3024, hauteur: 4032 })).toBe(false)
  })
  it('orientation ignorée : à corriger', () => {
    expect(rotationIgnoree(6, brut, { largeur: 4032, hauteur: 3024 })).toBe(true)
    expect(rotationIgnoree(8, brut, { largeur: 4032, hauteur: 3024 })).toBe(true)
  })
  it('sans quart de tour ou image carrée : rien à vérifier', () => {
    expect(rotationIgnoree(1, brut, brut)).toBe(false)
    expect(rotationIgnoree(3, brut, brut)).toBe(false)
    expect(rotationIgnoree(6, { largeur: 100, hauteur: 100 }, { largeur: 100, hauteur: 100 })).toBe(false)
  })
  /** Applique la matrice à un point. */
  const appliquer = ([a, b, c, d, e, f]: number[], x: number, y: number) => [a! * x + c! * y + e!, b! * x + d! * y + f!]
  it('orientation 6 (téléphone tenu droit) : quart de tour horaire, image dans la toile', () => {
    const l = 400
    const h = 300
    const m = matriceOrientation(6, l, h)
    // Toile h × l : le coin haut-gauche de l'image va en haut à droite.
    expect(appliquer(m, 0, 0)).toEqual([h, 0])
    expect(appliquer(m, l, h)).toEqual([0, l])
  })
  it.each([1, 2, 3, 4, 5, 6, 7, 8])('orientation %i : les quatre coins restent dans la toile', (o) => {
    const l = 400
    const h = 300
    const toile = o >= 5 ? [h, l] : [l, h]
    const m = matriceOrientation(o, l, h)
    for (const [x, y] of [[0, 0], [l, 0], [0, h], [l, h]] as const) {
      const [px, py] = appliquer(m, x, y)
      expect(px).toBeGreaterThanOrEqual(0)
      expect(py).toBeGreaterThanOrEqual(0)
      expect(px).toBeLessThanOrEqual(toile[0]!)
      expect(py).toBeLessThanOrEqual(toile[1]!)
    }
  })
})

// --- Réduction avec un canevas simulé ---------------------------------------------------

function outilsSimules(o: {
  largeur: number
  hauteur: number
  taille?: number
  alpha?: boolean
  typeEncode?: string
  echecDecodage?: boolean
}) {
  const dessins: { toile: { largeur: number; hauteur: number }; l: number; h: number; matrice: number[] }[] = []
  const encodages: { type: string; qualite: number }[] = []
  const liberes = { image: 0, toile: 0 }
  const outils: OutilsImage = {
    decoder: async () => {
      if (o.echecDecodage) throw new Error('mémoire insuffisante')
      return { source: {} as CanvasImageSource, largeur: o.largeur, hauteur: o.hauteur, liberer: () => void liberes.image++ }
    },
    dessiner: (_s, toile, l, h, matrice) => {
      dessins.push({ toile, l, h, matrice })
      return {
        pixels: () => (o.alpha ? [0, 0, 0, 0] : [0, 0, 0, 255]),
        encoder: async (type, qualite) => {
          encodages.push({ type, qualite })
          return new Blob([new Uint8Array(o.taille ?? 500_000)], { type: o.typeEncode ?? type })
        },
        liberer: () => void liberes.toile++,
      }
    },
  }
  return { outils, dessins, encodages, liberes }
}

const fichier = (taille: number, type: string, debut?: Uint8Array) => {
  const octets = new Uint8Array(taille)
  if (debut) octets.set(debut)
  return new Blob([octets], { type })
}

describe('reduireImage', () => {
  it('photo d’iPhone : réduite en JPEG 0,85, 2560 px de côté', async () => {
    const s = outilsSimules({ largeur: 3024, hauteur: 4032 })
    const r = await reduireImage(fichier(4 * Mo, 'image/jpeg'), 'Photo 2026-12-16 à 09h05.jpg', s.outils)
    expect(r.reduite).toBe(true)
    expect(r.fichier.type).toBe('image/jpeg')
    expect(r.nom).toBe('Photo 2026-12-16 à 09h05.jpg')
    expect(s.dessins[0]?.toile).toEqual({ largeur: 1920, hauteur: 2560 })
    expect(s.encodages).toEqual([{ type: 'image/jpeg', qualite: 0.85 }])
    expect(s.liberes).toEqual({ image: 1, toile: 1 })
  })
  it('décodeur qui ignore l’orientation : la photo est redressée', async () => {
    const s = outilsSimules({ largeur: 4032, hauteur: 3024 })
    const f = fichier(4 * Mo, 'image/jpeg', enteteJpeg(6, 4032, 3024))
    const r = await reduireImage(f, 'IMG.jpg', s.outils)
    expect(r.reduite).toBe(true)
    expect(s.dessins[0]?.toile).toEqual({ largeur: 1920, hauteur: 2560 })
    expect(s.dessins[0]?.matrice).toEqual(matriceOrientation(6, 2560, 1920))
  })
  it('orientation déjà appliquée par le navigateur : pas de seconde rotation', async () => {
    const s = outilsSimules({ largeur: 3024, hauteur: 4032 })
    const f = fichier(4 * Mo, 'image/jpeg', enteteJpeg(6, 4032, 3024))
    await reduireImage(f, 'IMG.jpg', s.outils)
    expect(s.dessins[0]?.matrice).toEqual([1, 0, 0, 1, 0, 0])
  })
  it('PNG transparent : reste en PNG', async () => {
    const s = outilsSimules({ largeur: 3000, hauteur: 2000, alpha: true })
    const r = await reduireImage(fichier(3 * Mo, 'image/png'), 'logo.png', s.outils)
    expect(r.fichier.type).toBe('image/png')
    expect(r.nom).toBe('logo.png')
  })
  it('capture PNG opaque et lourde : devient un JPEG', async () => {
    const s = outilsSimules({ largeur: 2400, hauteur: 1600 })
    const r = await reduireImage(fichier(3 * Mo, 'image/png'), 'Capture.png', s.outils)
    expect(r.fichier.type).toBe('image/jpeg')
    expect(r.nom).toBe('Capture.jpg')
  })
  it('petite image légère sans EXIF : envoyée telle quelle, sans encodage', async () => {
    const s = outilsSimules({ largeur: 800, hauteur: 600 })
    const f = fichier(200_000, 'image/jpeg', enteteJpeg(null, 800, 600))
    const r = await reduireImage(f, 'a.jpg', s.outils)
    expect(r).toEqual({ fichier: f, nom: 'a.jpg', reduite: false })
    expect(s.encodages).toHaveLength(0)
  })
  it('petite image avec EXIF sans GPS : intacte', async () => {
    const s = outilsSimules({ largeur: 800, hauteur: 600 })
    const f = fichier(200_000, 'image/jpeg', enteteJpeg(1, 800, 600))
    expect((await reduireImage(f, 'a.jpg', s.outils)).fichier).toBe(f)
    expect(s.encodages).toHaveLength(0)
  })
  it('petite photo avec position GPS : réencodée sans redimensionnement, même plus lourde', async () => {
    const s = outilsSimules({ largeur: 800, hauteur: 600, taille: 300_000 })
    const f = fichier(200_000, 'image/jpeg', enteteJpeg(1, 800, 600, true, true))
    const r = await reduireImage(f, 'IMG_0001.jpg', s.outils)
    expect(r.reduite).toBe(true)
    expect(r.fichier).not.toBe(f)
    expect(r.nom).toBe('IMG_0001.jpg')
    expect(s.dessins[0]?.toile).toEqual({ largeur: 800, hauteur: 600 })
    expect(s.dessins[0]?.matrice).toEqual([1, 0, 0, 1, 0, 0])
    expect(s.encodages).toEqual([{ type: 'image/jpeg', qualite: 0.85 }])
  })
  it('petite photo avec GPS dont l’orientation est ignorée : redressée', async () => {
    const s = outilsSimules({ largeur: 800, hauteur: 600 })
    const f = fichier(200_000, 'image/jpeg', enteteJpeg(6, 800, 600, true, true))
    await reduireImage(f, 'IMG.jpg', s.outils)
    expect(s.dessins[0]?.toile).toEqual({ largeur: 600, hauteur: 800 })
    expect(s.dessins[0]?.matrice).toEqual(matriceOrientation(6, 800, 600))
  })
  it('en-tête illisible : réencodée par prudence', async () => {
    const s = outilsSimules({ largeur: 800, hauteur: 600 })
    const f = fichier(200_000, 'image/jpeg')
    expect((await reduireImage(f, 'a.jpg', s.outils)).reduite).toBe(true)
  })
  it('petits PNG et WebP : réencodés seulement avec une position GPS', async () => {
    const avec = outilsSimules({ largeur: 100, hauteur: 80, alpha: true })
    const r = await reduireImage(new Blob([png(tiff({ gps: true }))], { type: 'image/png' }), 'plan.png', avec.outils)
    expect(r.reduite).toBe(true)
    expect(r.fichier.type).toBe('image/png')
    const w = outilsSimules({ largeur: 100, hauteur: 80 })
    expect((await reduireImage(new Blob([webp(tiff({ gps: true }))], { type: 'image/webp' }), 'a.webp', w.outils)).nom).toBe('a.jpg')
    const sans = outilsSimules({ largeur: 100, hauteur: 80 })
    const p = new Blob([png(null)], { type: 'image/png' })
    expect((await reduireImage(p, 'plan.png', sans.outils)).fichier).toBe(p)
    const q = new Blob([webp(tiff({ orientation: 1 }))], { type: 'image/webp' })
    expect((await reduireImage(q, 'a.webp', sans.outils)).fichier).toBe(q)
    expect(sans.encodages).toHaveLength(0)
  })
  it('réglage désactivé : petite photo avec GPS envoyée telle quelle', async () => {
    const s = outilsSimules({ largeur: 800, hauteur: 600 })
    const f = fichier(200_000, 'image/jpeg', enteteJpeg(1, 800, 600, true, true))
    expect((await preparerEnvoi(f, 'a.jpg', false, s.outils)).fichier).toBe(f)
  })
  it('résultat plus lourd sans redimensionnement : original gardé', async () => {
    const s = outilsSimules({ largeur: 2000, hauteur: 1500, taille: 3 * Mo })
    const f = fichier(2 * Mo, 'image/jpeg')
    expect((await reduireImage(f, 'a.jpg', s.outils)).fichier).toBe(f)
  })
  it('échec (mémoire, navigateur ancien) : original envoyé, sans erreur', async () => {
    const f = fichier(4 * Mo, 'image/jpeg')
    const s = outilsSimules({ largeur: 4032, hauteur: 3024, echecDecodage: true })
    expect((await reduireImage(f, 'a.jpg', s.outils)).fichier).toBe(f)
    expect((await reduireImage(f, 'a.jpg', null)).fichier).toBe(f)
    const webp = outilsSimules({ largeur: 4032, hauteur: 3024, typeEncode: 'image/bmp' })
    expect((await reduireImage(f, 'a.jpg', webp.outils)).fichier).toBe(f)
  })
  it('GIF, SVG et PDF jamais décodés', async () => {
    const s = outilsSimules({ largeur: 5000, hauteur: 5000 })
    const decoder = vi.spyOn(s.outils, 'decoder')
    for (const type of ['image/gif', 'image/svg+xml', 'application/pdf']) {
      const f = fichier(5 * Mo, type)
      expect((await reduireImage(f, 'x', s.outils)).fichier).toBe(f)
    }
    expect(decoder).not.toHaveBeenCalled()
  })
})

describe('preparerEnvoi', () => {
  it('réglage désactivé : original envoyé tel quel, rien n’est décodé', async () => {
    const s = outilsSimules({ largeur: 4032, hauteur: 3024 })
    const decoder = vi.spyOn(s.outils, 'decoder')
    const f = fichier(4 * Mo, 'image/jpeg')
    expect(await preparerEnvoi(f, 'IMG.jpg', false, s.outils)).toEqual({ fichier: f, nom: 'IMG.jpg', reduite: false })
    expect(decoder).not.toHaveBeenCalled()
  })
  it('réglage activé : photo réduite', async () => {
    const s = outilsSimules({ largeur: 4032, hauteur: 3024 })
    const r = await preparerEnvoi(fichier(4 * Mo, 'image/jpeg'), 'IMG.jpg', true, s.outils)
    expect(r.reduite).toBe(true)
  })
  it('fichier non image : jamais retouché', async () => {
    const s = outilsSimules({ largeur: 4032, hauteur: 3024 })
    const f = fichier(4 * Mo, 'application/pdf')
    expect((await preparerEnvoi(f, 'Facture.pdf', true, s.outils)).fichier).toBe(f)
  })
})
