// Emplacement LOCAL des polices d'Excalidraw (copiées dans le build par vite.config.ts).
// Doit être défini avant le chargement d'Excalidraw : sinon la bibliothèque
// irait les chercher sur esm.sh. Importé en premier par main.tsx.

declare global {
  interface Window {
    EXCALIDRAW_ASSET_PATH?: string | string[]
    EXCALIDRAW_EXPORT_SOURCE?: string
  }
}

window.EXCALIDRAW_ASSET_PATH = __EXCALIDRAW_RESSOURCES__
// Source écrite par Excalidraw dans les exports : pas l'adresse du serveur.
window.EXCALIDRAW_EXPORT_SOURCE = 'notes-app'

export {}
