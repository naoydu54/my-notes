// Point d'entrée unique vers Excalidraw. Toujours importé dynamiquement
// (`import('./moduleExcalidraw')`) : la bibliothèque (plusieurs Mo) n'est
// chargée qu'à l'ouverture d'un dessin ou de son aperçu.
import '@excalidraw/excalidraw/index.css'

export {
  Excalidraw,
  MainMenu,
  exportToBlob,
  exportToSvg,
  getSceneVersion,
  restore,
  serializeAsJSON,
} from '@excalidraw/excalidraw'
