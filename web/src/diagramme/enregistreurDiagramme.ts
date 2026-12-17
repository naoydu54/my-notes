// Enregistrement d'un diagramme draw.io : même logique de version et de
// conflit que les notes (classe Enregistreur). Le contenu est l'image SVG
// renvoyée par draw.io ; tant que le diagramme n'a pas changé (ou s'il est
// revenu à son état d'ouverture), le contenu reste exactement celui du disque
// et rien n'est écrit.
//
// Avant d'enregistrer (changement de note, fermeture), le dernier changement
// signalé par draw.io doit d'abord être exporté : `avantVider` s'en charge.

import { Enregistreur, type Ecrire, type InfoEtat } from '../enregistreur'
import { detecterFormat, type Format } from '../finsDeLigne'

function formatDe(contenu: string): Format {
  const f = detecterFormat(contenu)
  // Fins de ligne mélangées : réécrites en LF (seulement après une vraie modification).
  return f.fin === 'melange' ? { ...f, fin: 'lf' } : f
}

export class EnregistreurDiagramme extends Enregistreur {
  /** Export en attente côté draw.io (voir PontDrawio). */
  avantVider: (() => Promise<void>) | null = null
  enAttente: () => boolean = () => false

  constructor(
    chemin: string,
    private readonly contenuDisque: string,
    version: string,
    ecrire: Ecrire,
    surEtat?: (i: InfoEtat) => void,
    delai?: number,
    delaiNouvelEssai?: number,
    minuteur?: ConstructorParameters<typeof Enregistreur>[8],
  ) {
    super(chemin, contenuDisque, version, formatDe(contenuDisque), ecrire, surEtat, delai, delaiNouvelEssai, minuteur)
  }

  /** Contenu reçu de draw.io (ou contenu d'origine si le diagramme y est revenu). */
  contenuRecu(svg: string) {
    if (svg === this.contenuDisque) {
      // Forme « affichage » attendue par modifier() : sans BOM, fins de ligne LF.
      this.modifier(this.contenuDisque.replace(/^﻿/, '').replace(/\r\n?/g, '\n'))
    } else {
      this.modifier(svg)
    }
  }

  override get nonEnregistre(): boolean {
    return this.enAttente() || super.nonEnregistre
  }

  override async vider(): Promise<boolean> {
    if (this.avantVider) await this.avantVider()
    return super.vider()
  }
}
