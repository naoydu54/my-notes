import { describe, expect, it } from 'vitest'
import type { ResultatConnexion } from './api'
import {
  contenuBandeau,
  dateRelative,
  dureeLisible,
  libelleAppareil,
  libelleIP,
  libelleMethode,
  textesPolitique,
  texteEchecs,
} from './securite'

const maintenant = new Date('2026-12-15T12:00:00Z')
/** Espaces insécables (Intl) ramenées à des espaces ordinaires. */
const sp = (s: string | null | undefined) => (s ?? '').replace(/[\u00a0\u202f]/g, ' ')
const avant = (secondes: number) => new Date(maintenant.getTime() - secondes * 1000).toISOString()

describe('libelleAppareil', () => {
  it.each([
    ['iPhone', 'Safari', 'fr', 'iPhone · Safari'],
    ['Windows', 'Chrome', 'en', 'Windows · Chrome'],
    ['', 'curl', 'fr', 'curl'],
    ['Linux', '', 'de', 'Linux'],
    ['', '', 'fr', 'Appareil inconnu'],
    [undefined, undefined, 'en', 'Unknown device'],
    ['  ', ' ', 'es', 'Dispositivo desconocido'],
    ['', '', 'de', 'Unbekanntes Gerät'],
  ] as const)('%s · %s (%s)', (s, n, l, attendu) => {
    expect(libelleAppareil(s, n, l)).toBe(attendu)
  })

  it('adresse et méthode inconnues', () => {
    expect(libelleIP('', 'fr')).toBe('adresse inconnue')
    expect(libelleIP('203.0.113.x', 'en')).toBe('203.0.113.x')
    expect(libelleMethode('cle-acces', 'fr')).toBe("clé d'accès")
    expect(libelleMethode('mot-de-passe+code', 'en')).toBe('password + code')
    expect(libelleMethode('', 'de')).toBe('unbekannte Methode')
  })
})

describe('dateRelative', () => {
  const cas: [number, Record<'fr' | 'en' | 'es' | 'de', string>][] = [
    [10, { fr: 'maintenant', en: 'now', es: 'ahora', de: 'jetzt' }],
    [5 * 60, { fr: 'il y a 5 minutes', en: '5 minutes ago', es: 'hace 5 minutos', de: 'vor 5 Minuten' }],
    [3 * 3600, { fr: 'il y a 3 heures', en: '3 hours ago', es: 'hace 3 horas', de: 'vor 3 Stunden' }],
    [86400, { fr: 'hier', en: 'yesterday', es: 'ayer', de: 'gestern' }],
    [3 * 86400, { fr: 'il y a 3 jours', en: '3 days ago', es: 'hace 3 días', de: 'vor 3 Tagen' }],
    [14 * 86400, { fr: 'il y a 2 semaines', en: '2 weeks ago', es: 'hace 2 semanas', de: 'vor 2 Wochen' }],
  ]
  for (const [secondes, textes] of cas) {
    for (const langue of ['fr', 'en', 'es', 'de'] as const) {
      it(`${secondes} s en ${langue}`, () => {
        expect(dateRelative(avant(secondes), maintenant, langue)).toBe(textes[langue])
      })
    }
  }

  it('date absente ou invalide', () => {
    expect(dateRelative(undefined, maintenant, 'fr')).toBe('date inconnue')
    expect(dateRelative('n’importe quoi', maintenant, 'en')).toBe('unknown date')
    expect(dateRelative('0001-01-01T00:00:00Z', maintenant, 'de')).toBe('unbekanntes Datum')
  })
})

describe('politique des sessions', () => {
  it('durées lisibles', () => {
    expect(sp(dureeLisible(30 * 86400, 'fr'))).toBe('30 jours')
    expect(sp(dureeLisible(12 * 3600, 'en'))).toBe('12 hours')
    expect(sp(dureeLisible(60, 'de'))).toBe('1 Minute')
    expect(sp(dureeLisible(90 * 60, 'es'))).toBe('90 minutos')
  })

  it('inactivité désactivée ou non', () => {
    expect(textesPolitique({ dureeMaxSecondes: 30 * 86400, inactiviteSecondes: 0 }, 'fr').map(sp)).toEqual([
      'Une session dure au plus 30 jours.',
      "Pas de déconnexion automatique en cas d'inactivité.",
    ])
    expect(sp(textesPolitique({ dureeMaxSecondes: 7 * 86400, inactiviteSecondes: 12 * 3600 }, 'en')[1])).toBe(
      'Automatic sign-out after 12 hours without activity.',
    )
  })
})

describe('bandeau après connexion', () => {
  const base: ResultatConnexion = { connecte: true, totp: false }

  it('rien à montrer à la première connexion sans échec', () => {
    expect(contenuBandeau({ ...base, precedente: null, echecs: null }, maintenant, 'fr')).toBeNull()
    expect(contenuBandeau(null, maintenant, 'fr')).toBeNull()
  })

  it('dernière connexion', () => {
    const c = contenuBandeau(
      {
        ...base,
        precedente: { date: avant(2 * 86400), systeme: 'iPhone', navigateur: 'Safari', ip: '203.0.113.x', methode: 'cle-acces' },
      },
      maintenant,
      'fr',
    )
    expect(c).toEqual({ derniere: 'Dernière connexion : avant-hier, iPhone · Safari', echecs: null })
  })

  it('échecs mis en évidence, au singulier et au pluriel, dans les 4 langues', () => {
    const r: ResultatConnexion = {
      ...base,
      precedente: { date: avant(3600), systeme: '', navigateur: '', ip: '', methode: 'mot-de-passe' },
      echecs: { nombre: 3, dernier: avant(600), ip: '192.0.2.x' },
    }
    const fr = contenuBandeau(r, maintenant, 'fr')
    expect(fr?.derniere).toBe('Dernière connexion : il y a 1 heure, Appareil inconnu')
    expect(fr?.echecs).toMatch(/^3 tentatives échouées depuis votre dernière connexion \(dernière : .+\)$/)
    expect(contenuBandeau(r, maintenant, 'en')?.echecs).toMatch(/^3 failed attempts since your last sign-in \(latest: .+\)$/)
    expect(contenuBandeau(r, maintenant, 'es')?.echecs).toMatch(/^3 intentos fallidos desde tu último inicio de sesión/)
    expect(contenuBandeau(r, maintenant, 'de')?.echecs).toMatch(/^3 fehlgeschlagene Versuche seit Ihrer letzten Anmeldung/)
    expect(texteEchecs({ nombre: 1, dernier: avant(60) }, 'fr')).toMatch(/^1 tentative échouée/)
    expect(texteEchecs({ nombre: 1, dernier: avant(60) }, 'en')).toMatch(/^1 failed attempt since/)
    expect(texteEchecs({ nombre: 0 }, 'fr')).toBeNull()
  })

  it('échecs sans connexion précédente connue', () => {
    const c = contenuBandeau({ ...base, echecs: { nombre: 2, dernier: avant(60) } }, maintenant, 'fr')
    expect(c?.derniere).toBeNull()
    expect(c?.echecs).toMatch(/^2 tentatives/)
  })
})
