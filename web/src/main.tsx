// Doit précéder tout chargement d'Excalidraw : polices servies localement.
import './dessin/ressources'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { App } from './App'
import { PagePublique } from './PagePublique'
import { estAdressePartage, jetonPartage } from './partagePublic'
import './style.css'
// Écoute l'invite d'installation dès le chargement (avant l'affichage du menu).
import './installation'
import { installerTheme } from './apparence'
import { installerLangue } from './i18n'

// Thème de couleur posé avant le premier affichage (évite un éclair de la mauvaise couleur).
installerTheme()
// Langue de l'interface (choix de l'appareil, sinon celle du navigateur), posée sur <html lang>.
installerLangue()

const racine = document.getElementById('racine')
if (racine) {
  // Page publique d'une note partagée : aucune session, aucune redirection vers la connexion.
  // Jeton mal formé sous /partage/ : page publique « lien invalide » (jeton vide).
  const jeton = jetonPartage(location.pathname) ?? (estAdressePartage(location.pathname) ? '' : null)
  createRoot(racine).render(<StrictMode>{jeton !== null ? <PagePublique jeton={jeton} /> : <App />}</StrictMode>)
}
