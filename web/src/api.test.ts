import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  appeler,
  CODE_DEJA_UTILISE,
  messageErreur,
  reactiverPartage,
  cocherCase,
  creerPartage,
  listerEtiquettes,
  listerConnecteurs,
  listerPartages,
  supprimerPartagesInvalides,
  listerTaches,
  listerVersions,
  lirePublic,
  lireVersion,
  notesEtiquette,
  preferencesSures,
  restaurerVersion,
  supprimerPartage,
  urlBrutPublic,
  creerDossier,
  definirSurSessionExpiree,
  deplacer,
  ecrireFichier,
  ErreurApi,
  ErreurConflit,
  lireArbre,
  lireFichier,
  listerFichiers,
  mettreALaCorbeille,
  rechercher,
  resoudreLien,
  resoudreLiens,
  televerser,
  urlBrut,
} from './api'

const faux = (statut: number, corps: unknown, brut = false): typeof fetch =>
  (async () =>
    new Response(brut ? String(corps) : JSON.stringify(corps), { status: statut })) as typeof fetch

describe('appeler', () => {
  it('renvoie le JSON en cas de succès', async () => {
    await expect(appeler('/x', {}, faux(200, { connecte: true }))).resolves.toEqual({ connecte: true })
  })

  it('remonte le message d’erreur du serveur', async () => {
    const p = appeler('/x', {}, faux(401, { erreur: 'Identifiant, mot de passe ou code incorrect.' }))
    await expect(p).rejects.toThrow('Identifiant, mot de passe ou code incorrect.')
    await expect(p).rejects.toBeInstanceOf(ErreurApi)
  })

  it('gère une réponse non JSON (page du proxy)', async () => {
    await expect(appeler('/x', {}, faux(502, '<html>Bad gateway</html>', true))).rejects.toThrow('Erreur 502')
  })

  it('gère un serveur injoignable', async () => {
    const enPanne = (async () => {
      throw new TypeError('Failed to fetch')
    }) as typeof fetch
    await expect(appeler('/x', {}, enPanne)).rejects.toThrow('Serveur injoignable')
  })

  it('envoie le corps en JSON', async () => {
    let recu: RequestInit | undefined
    const espion = (async (_: RequestInfo | URL, init?: RequestInit) => {
      recu = init
      return new Response('{}', { status: 200 })
    }) as typeof fetch
    await appeler('/x', { methode: 'POST', corps: { a: 1 } }, espion)
    expect(recu?.method).toBe('POST')
    expect(recu?.body).toBe('{"a":1}')
    expect((recu?.headers as Record<string, string>)['Content-Type']).toBe('application/json')
  })
})

// --- Faux serveur en mémoire respectant le contrat de l'étape 2 -------------------


interface Requete {
  methode: string
  url: URL
  corps: Record<string, unknown> | null
  enTetes: Record<string, string>
}

function fauxServeur(fichiers: Record<string, string>) {
  const requetes: Requete[] = []
  const versions = new Map<string, number>()
  const version = (c: string) => `v${versions.get(c) ?? 0}`
  const json = (statut: number, corps: unknown) => new Response(JSON.stringify(corps), { status: statut })
  const f = (async (entree: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(String(entree), 'http://localhost')
    const methode = init?.method ?? 'GET'
    const corps = typeof init?.body === 'string' ? (JSON.parse(init.body) as Record<string, unknown>) : null
    requetes.push({ methode, url, corps, enTetes: (init?.headers ?? {}) as Record<string, string> })
    const route = `${methode} ${url.pathname}`
    switch (route) {
      case 'GET /api/arbre':
        return json(200, {
          racine: {
            nom: '',
            chemin: '',
            type: 'dossier',
            enfants: Object.keys(fichiers).map((c) => ({ nom: c, chemin: c, type: 'fichier' })),
          },
        })
      case 'GET /api/fichier': {
        const c = url.searchParams.get('chemin') ?? ''
        if (!(c in fichiers)) return json(404, { erreur: 'Fichier introuvable.' })
        return json(200, { chemin: c, contenu: fichiers[c], version: version(c), modifiable: true })
      }
      case 'PUT /api/fichier': {
        const c = String(corps?.chemin)
        const attendue = String(corps?.versionAttendue)
        if (attendue === '') {
          if (c in fichiers) return json(409, { erreur: 'Le fichier existe déjà.' })
        } else if (!(c in fichiers)) {
          return json(404, { erreur: 'Fichier introuvable.' })
        } else if (attendue !== version(c)) {
          return json(409, { erreur: 'La note a été modifiée ailleurs.', conflit: true, versionActuelle: version(c) })
        }
        fichiers[c] = String(corps?.contenu)
        versions.set(c, (versions.get(c) ?? 0) + 1)
        return json(200, { version: version(c) })
      }
      case 'POST /api/dossier':
        return json(201, { chemin: corps?.chemin })
      case 'POST /api/deplacer':
        return corps?.simulation
          ? json(200, { fichiersModifies: [{ chemin: 'b.md', liens: 2 }], echecs: ['c.md'], nonAnalysees: ['d.md'] })
          : json(200, { fichiersModifies: null })
      case 'POST /api/corbeille':
        return json(200, { chemin: `.trash/${String(corps?.chemin)}` })
      case 'GET /api/recherche':
        return json(200, {
          resultats: [{ chemin: 'a.md', nom: 'a.md', extraits: null }],
        })
      case 'GET /api/liens/resoudre':
        return json(200, { chemin: null })
      case 'GET /api/expire':
        return json(401, { erreur: 'Session expirée.' })
    }
    return json(404, { erreur: 'Route inconnue.' })
  }) as typeof fetch
  /** Simule une modification faite ailleurs (autre appareil, Obsidian…). */
  const modifierAilleurs = (c: string, contenu: string) => {
    fichiers[c] = contenu
    versions.set(c, (versions.get(c) ?? 0) + 1)
  }
  return { f, requetes, fichiers, modifierAilleurs }
}

describe('client API (faux serveur)', () => {
  afterEach(() => definirSurSessionExpiree(null))

  it('lit l’arbre et un fichier, chemins accentués encodés dans l’URL', async () => {
    const s = fauxServeur({ 'Été/Réunion & co (1).md': '# x\r\n' })
    const racine = await lireArbre(s.f)
    expect(racine.enfants?.[0]?.chemin).toBe('Été/Réunion & co (1).md')
    const fic = await lireFichier('Été/Réunion & co (1).md', s.f)
    expect(fic.contenu).toBe('# x\r\n')
    expect(s.requetes[1]?.url.searchParams.get('chemin')).toBe('Été/Réunion & co (1).md')
  })

  it('écrit avec la version attendue et renvoie la nouvelle version', async () => {
    const s = fauxServeur({ 'a.md': 'a' })
    const v = await ecrireFichier('a.md', 'ab', 'v0', s.f)
    expect(v).toBe('v1')
    const r = s.requetes[0]
    expect(r?.methode).toBe('PUT')
    expect(r?.corps).toEqual({ chemin: 'a.md', contenu: 'ab', versionAttendue: 'v0' })
    expect(r?.enTetes['Content-Type']).toBe('application/json')
    expect(s.fichiers['a.md']).toBe('ab')
  })

  it('transmet le contenu à l’octet près (CRLF, BOM, emoji)', async () => {
    const s = fauxServeur({})
    const contenu = '﻿# Titre\r\n😀 é\r\n'
    await ecrireFichier('n.md', contenu, '', s.f)
    expect(s.fichiers['n.md']).toBe(contenu)
  })

  it('lève ErreurConflit (409) si la note a été modifiée ailleurs', async () => {
    const s = fauxServeur({ 'a.md': 'a' })
    s.modifierAilleurs('a.md', 'autre')
    const p = ecrireFichier('a.md', 'ab', 'v0', s.f)
    await expect(p).rejects.toBeInstanceOf(ErreurConflit)
    await expect(p).rejects.toMatchObject({ statut: 409, versionActuelle: 'v1', message: 'La note a été modifiée ailleurs.' })
    expect(s.fichiers['a.md']).toBe('autre')
  })

  it('création d’un fichier existant : 409 sans être un conflit de version', async () => {
    const s = fauxServeur({ 'a.md': 'a' })
    const p = ecrireFichier('a.md', '', '', s.f)
    await expect(p).rejects.toMatchObject({ statut: 409 })
    await expect(p).rejects.not.toBeInstanceOf(ErreurConflit)
  })

  it('autres routes : dossier, déplacement, corbeille, recherche, liens', async () => {
    const s = fauxServeur({ 'a.md': 'a' })
    expect(await creerDossier('Nouveau dossier', s.f)).toBe('Nouveau dossier')
    expect(await deplacer({ de: 'a.md', vers: 'z.md', majLiens: true, simulation: true }, s.f)).toEqual({
      fichiersModifies: [{ chemin: 'b.md', liens: 2 }],
      echecs: ['c.md'],
      nonAnalysees: ['d.md'],
    })
    expect(await deplacer({ de: 'a.md', vers: 'z.md', majLiens: true, simulation: false }, s.f)).toEqual({
      fichiersModifies: [],
      echecs: [],
      nonAnalysees: [],
    })
    expect(s.requetes[2]?.corps).toEqual({ de: 'a.md', vers: 'z.md', majLiens: true, simulation: false })
    expect(await mettreALaCorbeille('a.md', s.f)).toBe('.trash/a.md')
    expect(await rechercher('été', s.f)).toEqual([{ chemin: 'a.md', nom: 'a.md', extraits: [], modifie: '' }])
    expect(s.requetes[4]?.url.searchParams.get('q')).toBe('été')
    await rechercher('', s.f, undefined, { q: '', etiquette: 'projet/x', dossier: 'Été', tri: 'date' })
    const u = s.requetes[5]?.url.searchParams
    expect([u?.get('q'), u?.get('etiquette'), u?.get('dossier'), u?.get('tri')]).toEqual(['', 'projet/x', 'Été', 'date'])
    expect(await resoudreLien('x', 'a.md', s.f)).toBeNull()
  })

  it('transmet l’annulation d’une requête sans la présenter comme une panne', async () => {
    const annulation = new AbortController()
    const f = ((_u: RequestInfo | URL, init?: RequestInit) =>
      new Promise((_r, rejeter) => {
        init?.signal?.addEventListener('abort', () => rejeter(new DOMException('annulé', 'AbortError')))
      })) as typeof fetch
    const p = rechercher('abc', f, annulation.signal)
    annulation.abort()
    await expect(p).rejects.toMatchObject({ name: 'AbortError' })
  })

  it('adresse brute encodée', () => {
    expect(urlBrut('Images/Photo été+1.png')).toBe('/api/brut?chemin=Images%2FPhoto+%C3%A9t%C3%A9%2B1.png')
  })

  it('adresse brute versionnée après un enregistrement (pas d’ancienne image en cache)', async () => {
    const avant = urlBrut('D/schéma.drawio.svg')
    expect(avant).not.toContain('&v=')
    await ecrireFichier('D/schéma.drawio.svg', '<svg/>', 'v0', faux(200, { version: 'abc123' }))
    expect(urlBrut('D/schéma.drawio.svg')).toBe(`${avant}&v=abc123`)
    await ecrireFichier('D/schéma.drawio.svg', '<svg></svg>', 'abc123', faux(200, { version: 'def456' }))
    expect(urlBrut('D/schéma.drawio.svg')).toBe(`${avant}&v=def456`)
    // Image envoyée (remplacée) : nouvelle adresse aussi.
    await televerser(new Blob(['x'], { type: 'image/png' }), 'p.png', undefined, faux(200, { chemin: 'Images/p.png' }))
    expect(urlBrut('Images/p.png')).toMatch(/&v=\w+$/)
  })

  it('signale une session expirée (401) sauf sur la connexion', async () => {
    const s = fauxServeur({})
    const espion = vi.fn()
    definirSurSessionExpiree(espion)
    await expect(appeler('/api/expire', {}, s.f)).rejects.toMatchObject({ statut: 401 })
    expect(espion).toHaveBeenCalledTimes(1)
    await expect(appeler('/api/connexion', { methode: 'POST', corps: {} }, faux(401, { erreur: 'non' }))).rejects.toThrow('non')
    expect(espion).toHaveBeenCalledTimes(1)
  })
})

describe('étape 4 : téléversement, résolution par lot, liste plate', () => {
  it('téléverse les octets bruts avec le nom encodé', async () => {
    let requete: { url: string; init: RequestInit } | null = null
    const f = (async (url: string, init: RequestInit) => {
      requete = { url, init }
      return new Response(JSON.stringify({ chemin: 'Pièces jointes/Été (2).png' }), { status: 201 })
    }) as unknown as typeof fetch
    const blob = new Blob(['x'], { type: 'image/png' })
    await expect(televerser(blob, 'Été.png', undefined, f)).resolves.toBe('Pièces jointes/Été (2).png')
    const r = requete as unknown as { url: string; init: RequestInit }
    expect(r.url).toBe('/api/televerser')
    expect(r.init.method).toBe('POST')
    expect(r.init.body).toBe(blob)
    const h = r.init.headers as Record<string, string>
    expect(h['X-Nom-Fichier']).toBe(encodeURIComponent('Été.png'))
    expect(h['Content-Type']).toBe('image/png')
    expect('X-Dossier' in h).toBe(false)
    await televerser(blob, 'a.png', 'Mon dossier', f)
    expect(((requete as unknown as { init: RequestInit }).init.headers as Record<string, string>)['X-Dossier']).toBe(
      'Mon%20dossier',
    )
  })

  it('erreurs de téléversement lisibles', async () => {
    await expect(televerser(new Blob(['x']), 'a.exe', undefined, faux(415, { erreur: 'Type refusé.' }))).rejects.toThrow(
      'Type refusé.',
    )
    await expect(televerser(new Blob(['x']), 'a.png', undefined, faux(413, 'trop', true))).rejects.toThrow(
      'Fichier trop volumineux.',
    )
  })

  it('résout plusieurs cibles en une requête', async () => {
    let url = ''
    const f = (async (u: string) => {
      url = u
      return new Response(JSON.stringify({ resultats: { A: 'A.md', 'B c': null } }), { status: 200 })
    }) as unknown as typeof fetch
    const r = await resoudreLiens(['A', 'B c', 'A'], 'D/N.md', f)
    expect([...r.entries()]).toEqual([
      ['A', 'A.md'],
      ['B c', null],
    ])
    expect(url).toBe('/api/liens/resoudre?depuis=D%2FN.md&cible=A&cible=B+c')
  })

  it('une seule cible : ancienne forme de réponse', async () => {
    const r = await resoudreLiens(['A'], 'N.md', faux(200, { chemin: 'X/A.md' }))
    expect(r.get('A')).toBe('X/A.md')
    expect((await resoudreLiens([], 'N.md', faux(500, {}))).size).toBe(0)
  })

  it('liste plate des fichiers, triée pour l’affichage', async () => {
    await expect(listerFichiers(faux(200, { fichiers: ['b.md', 'A.md', 'é.md'] }))).resolves.toEqual(['A.md', 'b.md', 'é.md'])
    await expect(listerFichiers(faux(200, { fichiers: null }))).resolves.toEqual([])
  })
})

// --- Deuxième série : historique, cases, étiquettes, tâches, partage ----------------------

function espion(statut: number, reponse: unknown) {
  const appels: { url: string; methode: string; corps: unknown }[] = []
  const f = (async (entree: RequestInfo | URL, init?: RequestInit) => {
    appels.push({
      url: String(entree),
      methode: init?.method ?? 'GET',
      corps: typeof init?.body === 'string' ? JSON.parse(init.body) : null,
    })
    return new Response(JSON.stringify(reponse), { status: statut })
  }) as typeof fetch
  return { f, appels }
}

describe('client API : deuxième série', () => {
  afterEach(() => definirSurSessionExpiree(null))

  it('historique : liste, version, restauration', async () => {
    let s = espion(200, { versions: [{ id: '20261215-101500-000', date: '2026-12-15T10:15:00Z', taille: 12 }] })
    await expect(listerVersions('Dossier/é t.md', s.f)).resolves.toHaveLength(1)
    expect(s.appels[0]?.url).toBe('/api/historique?chemin=Dossier%2F%C3%A9+t.md')
    s = espion(200, { versions: null })
    await expect(listerVersions('a.md', s.f)).resolves.toEqual([])
    s = espion(200, { contenu: 'ancien' })
    await expect(lireVersion('a.md', '20261215-101500-000', s.f)).resolves.toBe('ancien')
    expect(s.appels[0]?.url).toBe('/api/historique/version?chemin=a.md&id=20261215-101500-000')
    s = espion(200, { version: 'v9' })
    await expect(restaurerVersion('a.md', 'id1', 'v8', s.f)).resolves.toBe('v9')
    expect(s.appels[0]).toEqual({
      url: '/api/historique/restaurer',
      methode: 'POST',
      corps: { chemin: 'a.md', id: 'id1', versionAttendue: 'v8' },
    })
  })

  it('restauration en conflit : ErreurConflit', async () => {
    const s = espion(409, { erreur: 'La note a été modifiée ailleurs.', conflit: true, versionActuelle: 'v10' })
    const p = restaurerVersion('a.md', 'id1', 'v8', s.f)
    await expect(p).rejects.toBeInstanceOf(ErreurConflit)
    await expect(p).rejects.toMatchObject({ versionActuelle: 'v10' })
  })

  it('case à cocher : corps exact, 409 sans « conflit » devient ErreurConflit', async () => {
    let s = espion(200, { version: 'v2' })
    await expect(cocherCase('a.md', 3, '- [ ] pain', true, s.f)).resolves.toBe('v2')
    expect(s.appels[0]).toEqual({
      url: '/api/fichier/case',
      methode: 'POST',
      corps: { chemin: 'a.md', ligne: 3, attendu: '- [ ] pain', cochee: true },
    })
    s = espion(409, { erreur: 'La note a changé : rechargez-la.' })
    const p = cocherCase('a.md', 3, '- [ ] pain', true, s.f)
    await expect(p).rejects.toBeInstanceOf(ErreurConflit)
    await expect(p).rejects.toThrow('La note a changé : rechargez-la.')
    s = espion(400, { erreur: 'Ligne invalide.' })
    const q = cocherCase('a.md', 3, 'x', true, s.f)
    await expect(q).rejects.not.toBeInstanceOf(ErreurConflit)
  })

  it('étiquettes et tâches', async () => {
    let s = espion(200, { etiquettes: [{ nom: 'projet/x', nombre: 3 }] })
    await expect(listerEtiquettes(s.f)).resolves.toEqual([{ nom: 'projet/x', nombre: 3 }])
    s = espion(200, { notes: null })
    await expect(notesEtiquette('projet/x', s.f)).resolves.toEqual([])
    expect(s.appels[0]?.url).toBe('/api/etiquettes/notes?nom=projet%2Fx')
    s = espion(200, { taches: [{ chemin: 'a.md', ligne: 1, texte: '- [ ] a', cochee: false }], tronque: true })
    await expect(listerTaches(s.f)).resolves.toEqual({
      taches: [{ chemin: 'a.md', ligne: 1, texte: '- [ ] a', cochee: false }],
      tronque: true,
    })
  })

  it('partages', async () => {
    let s = espion(200, { partages: null })
    await expect(listerPartages(s.f)).resolves.toEqual([])
    s = espion(200, { id: 'abcd', url: 'https://notes.exemple.fr/partage/XYZ' })
    await expect(creerPartage('a.md', '7j', s.f)).resolves.toEqual({ id: 'abcd', url: 'https://notes.exemple.fr/partage/XYZ' })
    expect(s.appels[0]).toEqual({ url: '/api/partages', methode: 'POST', corps: { chemin: 'a.md', duree: '7j' } })
    s = espion(200, {})
    await supprimerPartage('abcd', s.f)
    expect(s.appels[0]).toEqual({ url: '/api/partages/supprimer', methode: 'POST', corps: { id: 'abcd' } })
    // Statut : invalide (autre clé de signature) et inconnu (ancienne version) conservés ; sinon actif.
    s = espion(200, {
      partages: [
        { id: '1', chemin: 'a.md', cree: 'x', expire: null, statut: 'invalide' },
        { id: '2', chemin: 'a.md', cree: 'x', expire: null, statut: 'inconnu' },
        { id: '3', chemin: 'a.md', cree: 'x', expire: null },
      ],
    })
    expect((await listerPartages(s.f)).map((p) => p.statut)).toEqual(['invalide', 'inconnu', 'actif'])
    s = espion(200, { partages: [{ id: '4', chemin: '.trash/a.md', cree: 'x', expire: null, statut: 'suspendu' }] })
    expect((await listerPartages(s.f)).map((p) => p.statut)).toEqual(['suspendu'])
    s = espion(200, { partages: [{ id: '5', chemin: 'a.md', cree: 'x', expire: null, statut: 'a-confirmer' }, { id: '6', chemin: 'a.md', cree: 'x', expire: null, statut: 'bizarre' }] })
    expect((await listerPartages(s.f)).map((p) => p.statut)).toEqual(['a-confirmer', 'actif'])
    // Clés du connecteur IA : invalides après changement de la clé secrète du serveur.
    s = espion(200, {
      connecteurs: [
        { id: '1', nom: 'a', droits: 'lecture', cree: 'x', derniereUtilisation: null, statut: 'invalide' },
        { id: '2', nom: 'b', droits: 'lecture', cree: 'x', derniereUtilisation: null },
      ],
    })
    expect((await listerConnecteurs(s.f)).map((c) => c.statut)).toEqual(['invalide', 'actif'])
    s = espion(200, { supprimes: 2 })
    await expect(supprimerPartagesInvalides(s.f)).resolves.toBe(2)
    expect(s.appels[0]?.url).toBe('/api/partages/supprimer-invalides')
  })

  it('page publique : lecture sans session, 401/404 sans expiration de session', async () => {
    let expiree = 0
    definirSurSessionExpiree(() => expiree++)
    let s = espion(200, { nom: 'Note.md', contenu: '# x' })
    await expect(lirePublic('jeton_-1', s.f)).resolves.toEqual({ nom: 'Note.md', contenu: '# x' })
    expect(s.appels[0]?.url).toBe('/api/public/jeton_-1')
    s = espion(404, { erreur: 'Introuvable.' })
    await expect(lirePublic('x', s.f)).rejects.toMatchObject({ statut: 404 })
    s = espion(401, { erreur: 'Non.' })
    await expect(lirePublic('x', s.f)).rejects.toMatchObject({ statut: 401 })
    expect(expiree).toBe(0)
    expect(urlBrutPublic('j', 'Pièces/a b.png')).toBe('/api/public/j/brut?chemin=Pi%C3%A8ces%2Fa+b.png')
  })

  it('préférences : journal et modèles conservés, champs absents laissés absents', () => {
    expect(preferencesSures({ ordre: {}, favoris: [] })).toEqual({ ordre: {}, favoris: [] })
    expect(
      preferencesSures({
        ordre: {},
        favoris: [],
        journal: { dossier: 'J', modele: 'M/j.md' },
        modeles: { dossier: '' },
      }),
    ).toEqual({ ordre: {}, favoris: [], journal: { dossier: 'J', modele: 'M/j.md' }, modeles: { dossier: '' } })
  })
})

describe('partage à confirmer et code TOTP déjà utilisé', () => {
  it('réactivation : POST /api/partages/reactiver {id}', async () => {
    let requete: [string, RequestInit | undefined] | null = null
    const f = (async (url: string, init?: RequestInit) => {
      requete = [url, init]
      return new Response('{"ok":true}', { status: 200 })
    }) as unknown as typeof fetch
    await reactiverPartage('abc', f)
    expect(requete![0]).toBe('/api/partages/reactiver')
    expect(requete![1]?.method).toBe('POST')
    expect(JSON.parse(String(requete![1]?.body))).toEqual({ id: 'abc' })
  })

  it('code déjà utilisé : message de l’interface, reconnu par le code d’erreur', async () => {
    const f = faux(403, { erreur: 'message du serveur', code: CODE_DEJA_UTILISE })
    const e = await appeler('/api/connecteurs', { methode: 'POST', corps: {} }, f).catch((x: unknown) => x)
    expect(messageErreur(e)).toBe("Ce code vient déjà d'être utilisé : attendez le code suivant (30 s au plus).")
    const autre = await appeler('/api/connecteurs', { methode: 'POST', corps: {} }, faux(403, { erreur: 'Mot de passe ou code incorrect.' })).catch((x: unknown) => x)
    expect(messageErreur(autre)).toBe('Mot de passe ou code incorrect.')
    expect(messageErreur(new Error('x'))).toBe('x')
  })
})
