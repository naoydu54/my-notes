import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join, relative } from 'node:path'
import { defineConfig, type Plugin } from 'vite'
import react from '@vitejs/plugin-react'

// --- Polices d'Excalidraw servies localement ------------------------------------------
// Excalidraw charge ses polices de dessin à l'exécution depuis
// window.EXCALIDRAW_ASSET_PATH (sinon depuis esm.sh, sur Internet). On copie
// donc ses polices dans le build, sous un dossier portant la version (cache long
// sans risque d'ancienne police après une mise à jour).
// Exception : « Xiaolai » (13 Mo, écriture chinoise/japonaise/coréenne) n'est pas
// copiée pour ne pas alourdir l'image ; ces caractères s'afficheront avec une
// police du système.
const dossierExcalidraw = 'node_modules/@excalidraw/excalidraw'
const versionExcalidraw = (JSON.parse(readFileSync(join(dossierExcalidraw, 'package.json'), 'utf8')) as { version: string })
  .version
const POLICES_EXCLUES = new Set(['Xiaolai'])
const ressourcesProd = `/assets/excalidraw-${versionExcalidraw}/`

function fichiersDe(dossier: string): string[] {
  return readdirSync(dossier).flatMap((nom) => {
    const c = join(dossier, nom)
    return statSync(c).isDirectory() ? fichiersDe(c) : [c]
  })
}

function policesExcalidraw(): Plugin {
  return {
    name: 'polices-excalidraw',
    apply: 'build',
    generateBundle() {
      const racine = join(dossierExcalidraw, 'dist/prod')
      const polices = join(racine, 'fonts')
      for (const famille of readdirSync(polices)) {
        if (POLICES_EXCLUES.has(famille)) continue
        for (const f of fichiersDe(join(polices, famille))) {
          this.emitFile({
            type: 'asset',
            fileName: `${ressourcesProd.slice(1)}${relative(racine, f)}`,
            source: readFileSync(f),
          })
        }
      }
    },
  }
}

// --- Aucune requête vers esm.sh ---------------------------------------------------------
// Pour chaque police, Excalidraw ajoute toujours en dernier recours une adresse
// https://esm.sh/… après celle de EXCALIDRAW_ASSET_PATH. La CSP la bloquerait,
// mais le navigateur signale alors une violation pour chaque police (des
// centaines d'erreurs) et refuse parfois la police entière. On retire ce
// recours à la compilation. Si le motif n'est plus trouvé (nouvelle version
// d'Excalidraw), la compilation échoue : à revoir lors de la mise à jour.
const MOTIF_ESM = /(\w+)\.push\(new URL\((\w+),(\w+)\.ASSETS_FALLBACK_URL\)\),\1\}/
function sansRecoursEsmSh(): Plugin {
  let trouve = false
  return {
    name: 'excalidraw-sans-esm-sh',
    apply: 'build',
    enforce: 'pre',
    transform(code, id) {
      if (!id.includes('@excalidraw/excalidraw/dist/') || !code.includes('ASSETS_FALLBACK_URL')) return null
      if (!MOTIF_ESM.test(code)) return null
      trouve = true
      return { code: code.replace(MOTIF_ESM, '$1}'), map: null }
    },
    buildEnd() {
      if (this.meta.watchMode) return
      if (!trouve) this.error("Excalidraw : recours esm.sh introuvable, le correctif de vite.config.ts est à revoir.")
    },
  }
}

// --- Polices intégrées aux exports SVG des dessins ----------------------------------------
// Excalidraw intègre ses polices dans un SVG en les « allégeant » avec un module
// qui exige 'unsafe-eval' (refusé par la CSP). L'export SVG de l'application
// intègre donc lui-même les fichiers de police complets (quelques dizaines de
// Ko). Il lui faut, pour chaque famille, les fichiers et leurs plages de
// caractères (unicode-range), lues ici dans le code d'Excalidraw. Si le format
// change (nouvelle version), la compilation et les tests échouent : à revoir.
export interface PoliceExcalidraw {
  famille: string
  fichier: string
  plage?: string
  graisse?: string
}
export function lirePolicesExcalidraw(): PoliceExcalidraw[] {
  const dossierDev = join(dossierExcalidraw, 'dist/dev')
  const source = readdirSync(dossierDev)
    .filter((f) => f.endsWith('.js'))
    .map((f) => readFileSync(join(dossierDev, f), 'utf8'))
    .find((c) => c.includes('var ExcalifontFontFaces = ['))
  if (!source) throw new Error('Excalidraw : définition des polices introuvable (vite.config.ts à revoir).')
  const chemins = new Map<string, string>()
  for (const m of source.matchAll(/var (\w+) = "\.\/(fonts\/[^"]+\.woff2)";/g)) chemins.set(m[1]!, m[2]!)
  const plagesGoogle = new Map<string, string>()
  const blocGoogle = /var GOOGLE_FONTS_RANGES = \{([\s\S]*?)\};/.exec(source)?.[1] ?? ''
  for (const m of blocGoogle.matchAll(/(\w+): "([^"]+)"/g)) plagesGoogle.set(m[1]!, m[2]!)
  const tableaux = new Map<string, string>()
  for (const m of source.matchAll(/var (\w+FontFaces) = \[([\s\S]*?)\n\];/g)) tableaux.set(m[1]!, m[2]!)
  const res: PoliceExcalidraw[] = []
  for (const m of source.matchAll(/init\("([^"]+)", \.\.\.(\w+FontFaces)\)/g)) {
    const famille = m[1]!
    if (POLICES_EXCLUES.has(famille)) continue
    for (const e of (tableaux.get(m[2]!) ?? '').matchAll(/\{\s*uri: (\w+)\s*(?:,\s*descriptors: \{([^}]*)\})?\s*\}/g)) {
      const fichier = chemins.get(e[1]!)
      if (!fichier) continue // police locale (Helvetica) : rien à intégrer
      const d = e[2] ?? ''
      const plage = /unicodeRange: "([^"]+)"/.exec(d)?.[1] ?? plagesGoogle.get(/unicodeRange: GOOGLE_FONTS_RANGES\.(\w+)/.exec(d)?.[1] ?? '')
      if (/unicodeRange/.test(d) && !plage) throw new Error(`Excalidraw : plage de caractères illisible pour ${famille}.`)
      const graisse = /weight: "(\d+)"/.exec(d)?.[1]
      res.push({ famille, fichier, ...(plage ? { plage } : {}), ...(graisse ? { graisse } : {}) })
    }
  }
  if (!res.some((p) => p.famille === 'Excalifont') || !res.some((p) => p.famille === 'Virgil')) {
    throw new Error('Excalidraw : polices Excalifont/Virgil introuvables (vite.config.ts à revoir).')
  }
  return res
}

// L'interface compilée est écrite directement dans le paquet Go qui l'intègre
// au binaire (go:embed n'accepte pas les chemins remontant avec « .. »).
export default defineConfig(({ command }) => ({
  plugins: [react(), policesExcalidraw(), sansRecoursEsmSh()],
  define: {
    // En développement, Vite sert directement les fichiers du paquet.
    __POLICES_EXCALIDRAW__: JSON.stringify(lirePolicesExcalidraw()),
    __EXCALIDRAW_RESSOURCES__: JSON.stringify(
      command === 'build' ? ressourcesProd : `/${dossierExcalidraw}/dist/prod/`,
    ),
  },
  build: {
    outDir: '../server/internal/interfaceweb/dist/app',
    emptyOutDir: true,
    sourcemap: false,
    // Aucun script ou style en ligne : compatible avec la CSP stricte du serveur.
    assetsInlineLimit: 0,
    // Excalidraw est volumineux mais chargé à la demande : seuil d'alerte relevé.
    chunkSizeWarningLimit: 3000,
  },
  test: {
    // Les tests existants comparent des textes français : langue fixée au départ.
    setupFiles: ['./src/i18n/preparationTests.ts'],
  },
  server: {
    // En développement : le serveur de notes tourne sur :8080.
    // Lancer le serveur avec NOTES_ORIGINE_PUBLIQUE=http://localhost:5173
    proxy: {
      '/api': 'http://localhost:8080',
      '/sante': 'http://localhost:8080',
    },
  },
}))
