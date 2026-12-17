// Enregistrement automatique d'un dessin : même logique de version et de
// conflit que les notes (classe Enregistreur), avec deux précautions :
//
// 1. Excalidraw signale des « changements » dès le montage (normalisation des
//    éléments, chargement des polices, défilement…). Tant que l'utilisateur
//    n'a pas interagi avec le dessin (clic, touche, collage, dépôt), ces
//    changements sont ignorés : ouvrir puis fermer un dessin n'écrit jamais rien.
// 2. Sérialiser une grosse scène (images intégrées) à chaque mouvement serait
//    coûteux : on compare d'abord une signature légère (versions des éléments),
//    puis on ne sérialise qu'après un temps de calme. Si le JSON obtenu est
//    identique à celui du dessin au moment de la première interaction (aux
//    compteurs de version près : une modification annulée par Ctrl+Z les
//    incrémente sans rien changer de visible), rien n'est écrit.
// 3. Un dessin plus gros que la limite du serveur (images intégrées) n'est
//    pas envoyé : message clair, pas de nouvel essai en boucle.

import { Enregistreur, type Ecrire, type InfoEtat, type Minuteur } from '../enregistreur'
import type { Format } from '../finsDeLigne'
import { formeComparable, messageTropGros, TAILLE_MAX_DESSIN, tailleOctets } from './scene'

/** Contenu disque sous la forme « affichage » attendue par modifier() (sans BOM, fins de ligne LF). */
const enAffichage = (contenu: string) => contenu.replace(/^\uFEFF/, '').replace(/\r\n?/g, '\n')

const minuteurNavigateur: Minuteur = {
  lancer: (f, ms) => setTimeout(f, ms),
  annuler: (id) => clearTimeout(id as ReturnType<typeof setTimeout>),
}

export class EnregistreurDessin extends Enregistreur {
  private signature: string | null = null
  private interagi = false
  /** Forme comparable de la scène au moment de la première interaction de l'utilisateur. */
  private reference: string | null = null
  private enAttente: (() => string) | null = null
  private minuteurSerialisation: unknown = null

  constructor(
    chemin: string,
    /** Contenu du fichier sur disque, tel que lu. */
    private readonly contenuDisque: string,
    version: string,
    format: Format,
    ecrire: Ecrire,
    surEtat: (i: InfoEtat) => void = () => {},
    private readonly delaiSerialisation = 1000,
    delaiEcriture = 1000,
    delaiNouvelEssai = 5000,
    private readonly minuteurs: Minuteur = minuteurNavigateur,
    private readonly tailleMax = TAILLE_MAX_DESSIN,
  ) {
    super(chemin, contenuDisque, version, format, ecrire, surEtat, delaiEcriture, delaiNouvelEssai, minuteurs)
  }

  /** L'utilisateur agit sur le dessin (clic, toucher, clavier, collage, dépôt). */
  interaction(serialiser: () => string) {
    if (this.interagi) return
    this.interagi = true
    this.reference = formeComparable(serialiser())
  }

  /**
   * La scène a (peut-être) changé. `signature` est une empreinte légère
   * (versions des éléments, fond, nombre de fichiers) ; `serialiser` produit
   * le JSON complet à écrire.
   */
  changement(signature: string, serialiser: () => string) {
    if (signature === this.signature) return
    this.signature = signature
    if (!this.interagi) return
    this.enAttente = serialiser
    // Une écriture programmée porterait un état déjà dépassé (ex. annulé depuis).
    this.repousserEcriture()
    if (this.minuteurSerialisation !== null) this.minuteurs.annuler(this.minuteurSerialisation)
    this.minuteurSerialisation = this.minuteurs.lancer(() => {
      this.minuteurSerialisation = null
      this.serialiserMaintenant()
    }, this.delaiSerialisation)
  }

  private serialiserMaintenant() {
    if (this.minuteurSerialisation !== null) {
      this.minuteurs.annuler(this.minuteurSerialisation)
      this.minuteurSerialisation = null
    }
    const f = this.enAttente
    if (!f) return
    this.enAttente = null
    const json = f()
    const forme = formeComparable(json)
    if (forme === this.reference) {
      // Retour à l'état d'avant toute modification : c'est le contenu d'origine qui vaut.
      this.modifier(enAffichage(this.contenuDisque))
      return
    }
    const ecrit = enAffichage(this.contenuSurDisque)
    // Retour à l'état déjà enregistré (ex. déplacement puis Ctrl+Z) : rien de nouveau à écrire.
    this.modifier(forme === formeComparable(ecrit) ? ecrit : json)
  }

  protected override refusEcriture(contenu: string): string | null {
    // Comparaison rapide sur la longueur (1 caractère = 1 à 3 octets en UTF-8 ici).
    if (contenu.length * 3 <= this.tailleMax) return null
    const octets = tailleOctets(contenu)
    return octets > this.tailleMax ? messageTropGros(octets) : null
  }

  override get nonEnregistre(): boolean {
    return this.enAttente !== null || super.nonEnregistre
  }

  override async vider(): Promise<boolean> {
    this.serialiserMaintenant()
    return super.vider()
  }

  override arreter() {
    if (this.minuteurSerialisation !== null) this.minuteurs.annuler(this.minuteurSerialisation)
    this.minuteurSerialisation = null
    this.enAttente = null
    super.arreter()
  }
}
