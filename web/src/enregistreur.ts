// Enregistrement automatique d'une note ouverte.
//
// Règles :
// - rien n'est envoyé tant que le contenu à écrire est identique à celui du disque ;
// - écriture 1 s après la dernière frappe, une seule requête à la fois ;
// - en cas de conflit (fichier modifié ailleurs ou disparu), plus aucune écriture :
//   l'utilisateur choisit quoi faire ;
// - en cas d'erreur (réseau, session expirée…), nouvel essai automatique.
// Ce module ne dépend pas du navigateur : il est testé avec de faux minuteurs.

import { ErreurApi, ErreurConflit } from './api'
import { versDisque, type Format } from './finsDeLigne'
import { t } from './i18n'

export type EtatEnregistrement = 'enregistre' | 'modifie' | 'enregistrement' | 'erreur' | 'conflit'

export interface InfoEtat {
  etat: EtatEnregistrement
  /** Message d'erreur lisible (états « erreur » et « conflit »). */
  message?: string
  /** Conflit dû à la disparition du fichier (404) plutôt qu'à une modification. */
  disparu?: boolean
  /** Erreur sans nouvel essai automatique (ex. fichier trop volumineux) : il faut une nouvelle modification. */
  definitif?: boolean
}

export type Ecrire = (chemin: string, contenu: string, versionAttendue: string) => Promise<string>

export interface Minuteur {
  lancer: (f: () => void, ms: number) => unknown
  annuler: (id: unknown) => void
}

const minuteurNavigateur: Minuteur = {
  lancer: (f, ms) => setTimeout(f, ms),
  annuler: (id) => clearTimeout(id as ReturnType<typeof setTimeout>),
}

export class Enregistreur {
  private texte: string | null = null
  private surDisque: string
  private version: string
  private minuteur: unknown = null
  private enCours: Promise<void> | null = null
  private info: InfoEtat = { etat: 'enregistre' }
  private arrete = false

  constructor(
    readonly chemin: string,
    contenuDisque: string,
    version: string,
    private readonly format: Format,
    private readonly ecrire: Ecrire,
    private readonly surEtat: (i: InfoEtat) => void = () => {},
    private readonly delai = 1000,
    private readonly delaiNouvelEssai = 5000,
    private readonly temps: Minuteur = minuteurNavigateur,
  ) {
    this.surDisque = contenuDisque
    this.version = version
  }

  get etat(): InfoEtat {
    return this.info
  }

  /** Version connue du fichier sur disque. */
  get versionActuelle(): string {
    return this.version
  }

  /** Dernier contenu connu du fichier sur disque (lu ou écrit). */
  protected get contenuSurDisque(): string {
    return this.surDisque
  }

  /** Contenu (format disque) correspondant au texte affiché. */
  contenuActuel(): string {
    return this.texte === null ? this.surDisque : versDisque(this.texte, this.format)
  }

  /** Vrai s'il reste des modifications non écrites sur le disque. */
  get nonEnregistre(): boolean {
    return this.contenuActuel() !== this.surDisque
  }

  /** Vrai si une écriture est en cours ou programmée. */
  get occupe(): boolean {
    return this.enCours !== null || this.minuteur !== null
  }

  /**
   * Le fichier a changé sur le disque (constaté par une vérification) alors que
   * des modifications locales ne sont pas enregistrées : passe en conflit tout
   * de suite (plus aucune écriture), sans attendre la prochaine écriture.
   */
  signalerConflit() {
    if (this.arrete || this.info.etat === 'conflit') return
    this.annulerMinuteur()
    this.changerEtat({ etat: 'conflit', message: t('enregistrement.noteModifieeAilleurs') })
  }

  /** À appeler à chaque modification du texte par l'utilisateur. */
  modifier(texte: string) {
    if (this.arrete) return
    this.texte = texte
    if (this.info.etat === 'conflit') return
    this.annulerMinuteur()
    if (!this.nonEnregistre) {
      if (!this.enCours) this.changerEtat({ etat: 'enregistre' })
      return
    }
    if (!this.enCours) this.changerEtat({ etat: 'modifie' })
    this.minuteur = this.temps.lancer(() => {
      this.minuteur = null
      void this.lancerEcriture()
    }, this.delai)
  }

  /**
   * Écrit immédiatement ce qui est en attente et attend la fin.
   * Renvoie vrai si tout est enregistré.
   */
  async vider(): Promise<boolean> {
    this.annulerMinuteur()
    if (this.enCours) await this.enCours
    if (this.info.etat === 'conflit') return !this.nonEnregistre
    if (this.nonEnregistre) await this.lancerEcriture()
    // Une frappe a pu arriver pendant l'écriture : on refait un tour si besoin.
    if (this.enCours) await this.enCours
    return !this.nonEnregistre
  }

  /**
   * Note fermée (changement d'onglet, panneau fermé) : écrit d'abord les frappes
   * arrivées depuis le dernier enregistrement (entre la fin de `vider()` et la
   * disparition de l'éditeur), puis s'arrête. Rien n'est écrit en conflit ou en
   * erreur (l'utilisateur a choisi de quitter sans enregistrer).
   */
  fermer(): Promise<void> {
    if (this.arrete) return Promise.resolve()
    const etat = this.info.etat
    if (!this.nonEnregistre || etat === 'conflit' || etat === 'erreur') {
      this.arreter()
      return Promise.resolve()
    }
    return this.vider().then(
      () => this.arreter(),
      () => this.arreter(),
    )
  }

  /** Arrête tout (note fermée). Aucune écriture ne sera plus lancée. */
  arreter() {
    this.arrete = true
    this.annulerMinuteur()
  }

  /** Repousse l'écriture programmée (un contenu plus récent va arriver par modifier()). */
  protected repousserEcriture() {
    this.annulerMinuteur()
  }

  private annulerMinuteur() {
    if (this.minuteur !== null) {
      this.temps.annuler(this.minuteur)
      this.minuteur = null
    }
  }

  /**
   * Vérification avant écriture : renvoie un message (et rien n'est envoyé)
   * si le contenu ne peut pas être écrit. Aucune par défaut.
   */
  protected refusEcriture(_contenu: string): string | null {
    return null
  }

  private changerEtat(i: InfoEtat) {
    this.info = i
    this.surEtat(i)
  }

  private lancerEcriture(): Promise<void> {
    if (this.enCours) return this.enCours
    if (this.arrete || this.info.etat === 'conflit') return Promise.resolve()
    const contenu = this.contenuActuel()
    if (contenu === this.surDisque) {
      this.changerEtat({ etat: 'enregistre' })
      return Promise.resolve()
    }
    const refus = this.refusEcriture(contenu)
    if (refus !== null) {
      this.changerEtat({ etat: 'erreur', message: refus, definitif: true })
      return Promise.resolve()
    }
    this.changerEtat({ etat: 'enregistrement' })
    this.enCours = this.ecrire(this.chemin, contenu, this.version)
      .then(
        (version) => {
          this.version = version
          this.surDisque = contenu
          this.enCours = null
          if (this.nonEnregistre) {
            // Frappes pendant l'écriture : on enchaîne après le délai habituel.
            this.changerEtat({ etat: 'modifie' })
            if (!this.arrete) {
              this.annulerMinuteur()
              this.minuteur = this.temps.lancer(() => {
                this.minuteur = null
                void this.lancerEcriture()
              }, this.delai)
            }
          } else {
            this.changerEtat({ etat: 'enregistre' })
          }
        },
        (e: unknown) => {
          this.enCours = null
          if (e instanceof ErreurConflit) {
            this.changerEtat({ etat: 'conflit', message: t('enregistrement.noteModifieeAilleurs') })
            return
          }
          if (e instanceof ErreurApi && e.statut === 404) {
            this.changerEtat({ etat: 'conflit', disparu: true, message: t('enregistrement.noteExistePlus') })
            return
          }
          const message = e instanceof Error ? e.message : String(e)
          if (e instanceof ErreurApi && e.statut === 413) {
            // Trop volumineux : renvoyer le même contenu échouerait encore.
            this.changerEtat({ etat: 'erreur', message, definitif: true })
            return
          }
          this.changerEtat({ etat: 'erreur', message })
          if (!this.arrete) {
            this.annulerMinuteur()
            this.minuteur = this.temps.lancer(() => {
              this.minuteur = null
              void this.lancerEcriture()
            }, this.delaiNouvelEssai)
          }
        },
      )
    return this.enCours
  }
}
