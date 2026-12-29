# Changelog

Toutes les évolutions notables de XGrowth Studio. Une version correspond à une pull request fusionnée :
V0.05 est la cinquième. Le numéro affiché dans le studio (Réglages) et par `xgrowth version` est celui de la
dernière version.

## Non publié

### Ajouts sans doublon
- **Demande renvoyée** : une nouvelle campagne, une leçon ou une cible de veille dont la réponse s'est perdue (renvoi par
  le navigateur, second clic) n'est créée qu'une fois. Si l'élément a été supprimé ou la campagne modifiée entre-temps, la
  même demande est de nouveau enregistrée. Deux créations voulues, au contenu identique, restent possibles.
- **« Ajouter un post précis »** : un post déjà dans la veille du compte n'est pas ajouté une seconde fois, et l'écran le
  dit (s'il avait été ignoré, il revient à traiter). La saisie reste quand l'écran se redessine.
- **Ajout accepté, écran impossible à recharger** : le message dit que l'élément est ajouté, au lieu d'annoncer un texte
  conservé devant un champ vide.

### Mise à jour automatique
- **Brouillon neuf retouché sans être enregistré** : « À valider » ne se vide plus à la mise à jour suivante, et la page
  s'ouvre de nouveau après un rechargement, avec le texte tapé. Avant, elle affichait « Studio injoignable ».
- **« Publier ce qui est dû »** : quand rien n'est dû, l'écran dit « Rien n'était dû » au lieu d'une erreur technique.
- **Un brouillon non enregistré ne fige plus l'écran** : les compteurs et les autres posts continuent de se mettre à
  jour, le texte saisi reste affiché et garde sa version d'origine. Rien n'est redessiné pendant la saisie ni pendant
  une action, et une réponse partie avant une action (envoi d'image compris) est ignorée. Quand la mise à jour est
  retenue, l'écran le dit.
- **Aides LinkedIn** : le résultat des Accroches, du Humanizer, de l'Audit ou du Contrôle anti-tics reste affiché. La
  mise à jour automatique attend que la proposition soit appliquée ou l'écran quitté, et l'écran le dit.
- **Serveur injoignable** : un message en français remplace celui du navigateur, aussi pour l'envoi d'une image. Quand
  une action reste sans réponse, elle a pu réussir : le message demande de vérifier le résultat avant de recommencer.
  Après deux mises à jour en échec, l'écran dit que les données datent, puis retire la mention quand le serveur répond.
  « Restaurer » ne jette plus le texte non enregistré quand la demande échoue.
- **Champs sur mobile** : sous 900 px, les champs, listes et zones de texte sont en 16 px, taille sous laquelle Safari
  sur iPhone zoome à la prise de focus. Le zoom manuel reste permis. Non essayé sur un iPhone réel. La liste « Type »
  (Accueil et Créer) n'élargit plus la page quand des types de post sont réglés.

- **Retouche d'un post déjà planifié ou publié** : la carte montre le texte du serveur, celui qui part ou qui est parti.
  La retouche non enregistrée est gardée et signalée, au lieu de prendre sa place.
  « Abandonner la retouche » l'efface, après confirmation, et le focus reste sur le post. La note dépliée le reste après
  une mise à jour.
- **Texte tapé pendant un enregistrement** : il n'est plus effacé quand l'enregistrement réussit. Il reste affiché et
  gardé dans le navigateur, et l'enregistrement suivant part de la bonne version. Un autre brouillon modifié ailleurs
  entre-temps n'est pas écrasé : l'enregistrer affiche le conflit.
- **« Choisir l'heure »** : le panneau reste ouvert, avec la date saisie, quand l'écran se met à jour.
- **Performances et Calendrier** : le focus et le défilement des tableaux et de la semaine sont gardés à la mise à jour.
  Les chiffres affichés restent en place en attendant les nouveaux, et l'écran le dit si la demande échoue.
- **Aide LinkedIn puis nouvelle retouche** : enregistrer n'affiche plus un conflit alors que personne d'autre n'a touché
  au brouillon. Un vrai changement fait ailleurs est toujours refusé.
- **Texte modifié ailleurs** : « Marquer comme traité », « Marquer publié » (Reddit) et les quatre aides LinkedIn affichent
  le même conflit que « Enregistrer », puis s'arrêtent : rien n'est demandé à l'IA et le post ne change pas d'état. Leur
  bouton est bloqué dès le clic, enregistrement compris.
- **Frappe gardée pendant une « Réécriture »** : le message dit que votre frappe reste à l'écran et que la version de l'IA
  est prête. « Voir la version de l'IA » la montre sous le champ, et votre frappe n'est remplacée que par un clic
  confirmé. Même chose quand vous appliquez une accroche ou la version de l'Humanizer après avoir retouché le texte.
- **Curseur gardé quand l'écran se redessine** : une frappe faite pendant une action continue dans le même champ, avec le
  curseur, la sélection et la hauteur de page. Une composition en cours (accent, clavier mobile) n'est pas coupée :
  l'écran attend sa fin.
- **Lien Reddit et consigne de « Réécrire »** : ils restent dans leur champ après un conflit ou une mise à jour. La
  consigne part quand la réécriture a réussi.
- **« Réécrire » après une réponse perdue** : cliquer de nouveau, même quand l'écran s'est redessiné entre-temps, rend la
  réécriture déjà faite au lieu de rappeler l'IA. Si le brouillon a été restauré ou enregistré depuis, l'IA est rappelée.
- **« Réécrit » seulement quand c'est vrai** : le message attend que le texte réécrit soit à l'écran. Si le brouillon a changé
  entre-temps (restauré ici sans que la page le sache, ou depuis un autre appareil), l'écran le dit, montre le texte actuel
  et garde la consigne : l'IA n'est rappelée que par un nouveau clic. Si l'écran n'a pas pu se mettre à jour, rien n'est
  annoncé, et cliquer de nouveau rend la réécriture déjà faite.
- **Formulaires à plusieurs champs** (Réglages, campagnes, boîte de réception) : une action faite ailleurs sur l'écran
  n'efface plus ce qui est modifié et pas encore enregistré, cases, listes, types de posts et douleurs compris. Le panneau
  concerné reste ouvert, avec le curseur. Après un enregistrement réussi, l'écran montre les valeurs du serveur. Quitter
  l'écran oublie la saisie, comme avant.
- **« Nouvelle campagne » et « Nouvelle leçon »** : pendant l'envoi, le formulaire reste à l'écran, verrouillé, même si une
  autre action redessine la page : pas de second envoi, donc pas de doublon. Si le studio refuse, tout redevient
  modifiable, saisie comprise. Une fois l'élément créé, ou si la réponse s'est perdue, la mise à jour suivante de l'écran
  ferme ou vide le formulaire.
- **Champs d'ajout de Veille, Reddit, Réponses et Créer** (cible à suivre, lien du fil, texte et lien à commenter, lien du post
  X, texte du post et son image) : un filtre, un onglet ou une autre action ne les vide plus. Pendant l'envoi, ils sont
  verrouillés et le bouton attend, même si l'écran est redessiné. Si le studio refuse, tout redevient modifiable. Une fois
  l'élément ajouté, ou si la réponse s'est perdue, ce qui a été envoyé n'est pas reposé ; ce qui est tapé ensuite reste.
- **Élément créé, mais écran impossible à recharger** : le formulaire se vide ou se ferme aussitôt, campagnes et leçons
  comprises. Cliquer de nouveau ne crée plus de doublon.
- **« Restaurer cette version »** n'efface plus ce qui est tapé après le clic : votre frappe reste à l'écran, et « Voir la
  version restaurée » montre l'autre texte.

### Règles apprises
- **Plus d'acceptation d'office** : l'interrupteur « Appliquer d'office les règles proposées » et l'option
  `settings --rules-auto-accept` sont retirés. Toute règle proposée par l'IA attend que vous l'acceptiez. Un réglage
  déjà activé est ignoré, et les règles déjà en place ne changent pas. L'ancienne option en ligne de commande est
  acceptée sans erreur et n'a plus d'effet.

### Accessibilité
- **Messages** : chaque message a un bouton Fermer, et Échap ferme le dernier (le menu mobile d'abord, s'il est ouvert).
  Les erreurs restent affichées jusqu'à leur fermeture, trois au plus, et un message identique n'est plus empilé.
- **Focus gardé pendant une action** : le bouton utilisé garde le focus et son nom pendant l'attente et après. Supprimer
  un type de post ou une douleur place le focus sur la ligne voisine.
- **Assistant** : une étape ne part qu'une fois, même avec plusieurs appuis (le compte et les cibles de veille pouvaient
  être envoyés en double), et le titre reçoit le focus à chaque changement d'étape.
- **Graphiques et icônes** : les graphiques ont une description, les icônes décoratives sont ignorées par les lecteurs
  d'écran, et les symboles ♥, ↻ et 👁 ont un nom.
- **Vues inconnues** : un post sans mesure de vues n'entre plus dans la courbe de l'accueil, et sa carte affiche
  « indisponible » au lieu de 0. La courbe compare le dernier post au précédent, sans annoncer de tendance.
- **Contrastes** : bords des champs et des boutons, interrupteurs, courbes et zone de dépôt d'image à 3:1 au moins, en
  clair et en sombre (`node scripts/contrast.js`).
- **Erreurs de saisie** : une saisie manquante s'écrit sous le champ, relié à son message, au lieu d'un message volant.
  Elle part à la frappe et survit à la mise à jour automatique. Un repère « À COMPLÉTER » remplacé n'est plus signalé.
- **Libellés visibles** : les champs qui n'avaient qu'un texte d'exemple ou un nom invisible ont un libellé au-dessus.
  Sur téléphone, un champ passe à la ligne plutôt que d'être écrasé.
- **Compteur de caractères** : « limite dépassée (+N) » en toutes lettres, relié au champ et annoncé au passage de la
  limite, sur tous les écrans qui montrent un brouillon avec compteur.
- **Annonces** : les erreurs interrompent le lecteur d'écran, les autres messages attendent. Le résultat d'une aide
  LinkedIn ou d'un test de l'IA est annoncé. Une mise à jour automatique n'annonce ni statistiques ni sources.
- **Zones qui défilent** : la semaine du Calendrier, les tableaux de Performances, les règles apprises et le journal ont
  un nom, et le clavier ne s'y arrête que s'ils débordent. Dans Réglages, le tableau des règles défile dans son cadre.
- **« Indisponible »** tient entier dans les cartes de Performances, et remplace 0 dans la Veille quand les vues d'un post
  sont inconnues.
- **Changer l'ordre des posts** : les mêmes boutons Monter et Descendre sur l'accueil et dans le Calendrier. Un post change
  de place avec son voisin du même compte, le nom du bouton dit lequel, le focus le suit, même vers une
  autre semaine, et un second clic trop rapproché est ignoré. Plus de message de réussite quand rien n'a changé,
  glisser-déposer compris. Ces boutons remplacent les flèches du clavier du Calendrier.
- **Choix annoncés** : les cartes (IA, connexion à X, rythme) et les barres de filtres disent leur nom et le choix en
  cours, et les boutons qui ouvrent un panneau disent s'il est ouvert. Des liens sans adresse deviennent des boutons.
- **État de l'IA** écrit en toutes lettres : « Installé », « Configuré », « État inconnu »… et plus « Disponible »,
  qui promettait une réponse que rien ne vérifie.
- **Installation, connexion et assistant** : un titre de page, un titre principal et une zone principale. L'assistant écrit
  sa progression (« Étape 2 sur 7 : IA ») au lieu de la montrer seulement en couleur.
- **« Actualiser l'écran »** : un bouton en haut du menu (et dans le menu « Plus » du téléphone) relit les données tout de
  suite et dit « Écran à jour » quand c'est fait. Le résultat d'une aide LinkedIn et un texte non enregistré restent.
- **Calendrier** : « Lire la suite » ouvre un post trop long pour sa carte. Le bouton n'existe que si le texte est coupé,
  et une carte ouverte le reste après une mise à jour. Le jour même et les posts publiés sont écrits en toutes lettres,
  et le nom d'un post publié donne sa date de publication.
- **Accueil** : dans « Derniers brouillons », seul le lien « Ouvrir dans la file » mène à la file, plus la carte entière.
- **Liens et retouches** : un lien au milieu d'un texte est souligné. Dans l'Historique de Performances, il ne l'est
  qu'au survol et au focus. Les mots ajoutés et retirés d'une retouche se distinguent sans la couleur.
- **Écrans étroits** : les barres de filtres passent à la ligne au lieu de déborder à 320 px. Sur téléphone, l'onglet en
  cours se voit aussi sans la couleur.
- **Noms et repères** : le nom d'un bouton ou d'un champ reprend le texte affiché, les libellés des types de posts sont
  visibles, et chaque zone de menu a un nom à elle. « Votre nom » peut être rempli par le navigateur.
- **Refus dans la Veille et à la connexion** : un compte, un lien ou un mot de passe refusé est signalé une seule fois, sous
  son champ. Le curseur ne quitte pas le champ où vous tapez, et une panne ne marque plus rien comme faux.

### Fiabilité
- **Écrans plus rapides avec beaucoup de posts** : les formats de date et de nombre sont réutilisés, sans changer un seul
  texte affiché.
- **« Rafraîchir » les mesures** dit aussi combien de posts sont introuvables sur X.
- **« Actualiser » les réponses reçues** : si la boîte a été désactivée depuis un autre appareil, l'écran dit « Rien à
  relever » au lieu d'une erreur technique.
- **Post supprimé sur X** : il garde sa dernière mesure et sa date, au lieu de passer à 0 avec l'API officielle. S'il n'a
  jamais été mesuré, il reste « pas encore relevé ». « Rafraîchir » ne se met plus en échec pour lui, aussi avec AgentX :
  `POST /api/metrics` et `xgrowth metrics` le comptent dans `notFound`, et une vraie panne reste une erreur. Le relevé
  automatique ne le redemande que toutes les 6 h. L'ajouter à la main par son lien donne un message clair, sans créer de
  contenu vide. Seule une réponse où X dit le post introuvable ou non autorisé compte : une réponse vide, ou une limite
  d'usage, est une erreur.
- **Mesures d'un autre post** : si X ou AgentX répond avec un autre post que celui demandé, rien n'est enregistré et une
  erreur le dit.
- **Relevé des mesures après un échec** : le relevé automatique attend 1 h avant de redemander un post après une panne,
  une limite ou une réponse vide, et 6 h si X ou AgentX répond avec un autre post. Pendant une panne, il le redemandait
  chaque minute. « Rafraîchir » redemande toujours tout de suite.
- **Compte en simulation** : les mesures de ses vrais posts déjà publiés et leurs dates ne bougent plus. Elles passaient
  à 0.
- **Campagnes, changement d'heure** : la fenêtre des réponses suit l'heure affichée. Ce jour-là, une fenêtre 09-18
  s'ouvrait à 08:00 (heure d'hiver) ou à 10:00 (heure d'été, et encore le lendemain).
- **Actualiser sans compte suivi** : l'écran affiche « Aucune cible suivie » au lieu d'une erreur technique, et
  `xgrowth fetch` rend une liste vide au lieu de `null`.
- **Détection des IA** : une CLI dont un sous-processus garde la sortie ouverte ne retient plus la détection, ni l'écran
  principal, au-delà du délai prévu (10 s, plus 2 s pour fermer la sortie). Au délai, et à l'arrêt du studio, la CLI
  et les processus de son groupe sont arrêtés.
- **CLI d'IA arrêtée avec ses sous-processus** : délai dépassé, demande annulée ou studio arrêté, la CLI et les processus
  de son groupe s'arrêtent ensemble. Un sous-processus qui garde la sortie ouverte ne bloque plus la demande, qui rend la
  main 2 s au plus après le délai. L'arrêt du studio attend la fin des demandes qui ont lancé une CLI (5 s au plus), et
  fermer le terminal l'arrête proprement, sauf sous `nohup`. Une réponse complète déjà écrite par la CLI est gardée,
  même si la CLI doit être arrêtée ensuite. Un sous-processus qui se détache exprès (`setsid`) ou qui change seulement
  de groupe (`setpgid`) n'est pas arrêté. Une CLI Claude Code arrêtée après une sortie sans réponse dit le délai ou
  l'interruption, et non un problème de connexion.
- **Échecs de l'IA à l'écran** : un tri, une actualité, une analyse, une campagne ou une idée qui échoue s'affiche en
  erreur, sans coche verte, et un résultat partiel dit ce qui a réussi et ce qui a échoué. Le texte du fournisseur
  d'IA est remplacé partout (écran, API, CLI, journal) par une phrase fixe, qui dit la cause quand elle est reconnue
  (connexion, droits, quota ou dépense, trop de demandes, service indisponible, modèle introuvable, commande non
  installée, délai dépassé). La veille X, la recherche des campagnes, « Répondre », « Citer » et le relevé des sources
  signalent aussi leurs échecs avec un code et sans le message brut ; les anciennes lignes du journal ne sont pas
  réécrites.
- **Synthétiser maintenant** : une synthèse sans nouvelle règle affiche son bilan au lieu d'une erreur.
- **Essais automatiques arrêtés** : un contenu, une actualité ou un retour que l'automatisme n'essaie plus le dit à
  l'écran, avec la façon de le reprendre à la main, et le journal écrit une seule ligne à l'arrêt.
- **Un post fautif ne bloque plus sa source** : après deux réponses inutilisables ou six essais sans réponse (environ
  une demi-heure de panne) sur le fil entier, les actualités d'une source sont essayées par morceaux, puis post par
  post. Un fil ainsi découpé peut donner plusieurs brouillons, dans la limite du
  jour. Après un tri, la rédaction automatique s'arrête au bout de deux échecs d'affilée, au lieu d'un appel par
  contenu gardé.
- **Moins d'écritures sur le disque** : `data.json` n'est réécrit que si son contenu change ou si une écriture ratée est
  à refaire. Au repos, le planificateur le réécrivait en entier trois fois par minute ; il écrit maintenant un petit
  fichier d'essai, aussitôt retiré. La sauvegarde du jour est toujours faite, même sans changement.
- **Veille enregistrée en une fois** : un relevé écrit `data.json` une seule fois, à la fin, au lieu d'une ou deux fois par
  source. Ce que vous changez pendant le relevé est gardé, et une source retirée entre-temps n'ajoute plus de contenu. Un
  arrêt normal pendant un passage automatique ou `xgrowth fetch` enregistre ce qui a été lu. Pendant un relevé demandé par
  le bouton, ou si le studio s'arrête brutalement, ce qui a été lu est perdu : ses sources sont relues après le
  redémarrage, sans doublon.
- **Demande répétée** : quand la réponse se perd (connexion coupée, erreur d'un relais) et que la même demande revient,
  renvoyée par le navigateur ou par un second clic, le studio rend le premier résultat, sans second appel à l'IA ni
  brouillon en double. Formulaire modifié ou réponse reçue : le clic suivant est une nouvelle demande. Pour « Publier
  maintenant » et « Valider et planifier », l'écran dit où en est le post (publié, à publier à la main, envoi non
  confirmé, échec) au lieu d'une fausse erreur. Fermer l'onglet n'arrête plus une génération lancée, mais arrêter le
  studio l'arrête. Un résultat est gardé 10 minutes, en mémoire. L'interface envoie un identifiant (en-tête
  `X-XGrowth-Request`) ; un client de l'API qui ne l'envoie pas garde le comportement d'avant.
- **Relevé de veille interrompu** : les sources qui n'ont pas été lues restent à relever au passage suivant, au lieu
  d'attendre tout leur intervalle, et le journal n'annonce plus d'erreur de X pour elles. Une vraie erreur de X, délai
  dépassé compris, est toujours notée.
- **`xgrowth <commande> --help` et `-h`** affichent l'aide, sans rien lancer ni écrire. `serve --help` démarrait un vrai
  serveur avec son planificateur, et `run --help` le planificateur. Après `--`, `--help` reste du texte. Une option
  inconnue, ou qui attend un nombre, une adresse, un hôte ou le dossier des changelogs, ne prend plus `--help` ni `-h`
  pour valeur : `serve --every --help` affiche l'aide.
- **Tri par l'IA** : quand le nombre de vues d'un contenu est inconnu, il n'est plus envoyé à l'IA, qui lisait 0. Un vrai
  0 est toujours envoyé. De même, les likes ne sont envoyés que pour un post X : un fil Reddit ou un changelog n'en a pas.
  Les étoiles d'un dépôt GitHub sont envoyées sous leur nom, plus comme des likes.
- **Un seul relevé de veille à la fois** : un passage automatique saute la veille si un relevé est déjà en cours, au lieu
  de relire les mêmes sources sur X. Un relevé demandé par le bouton attend la fin de celui en cours.
- **Vues d'un contenu de veille** : le studio retient si X a donné un nombre de vues (`viewsKnown`). Sans lui, 0 veut dire
  « inconnu ». L'écran ne change pas encore. Les contenus déjà enregistrés se lisent comme avant.
- **Copie des données plus rapide** : chaque lecture et chaque changement copie les données en mémoire champ par champ,
  au lieu de les écrire en JSON puis de les relire. Avec beaucoup de contenus, un passage du planificateur et
  l'affichage de l'écran demandent moins de calcul.
- **Réponses de l'API compressées** : les réponses JSON partent en gzip quand le navigateur l'accepte, comme déjà les
  fichiers du studio. Elles restent en `no-store` : rien n'est gardé dans le navigateur.
- **Images non renvoyées** : une image déjà affichée est revérifiée auprès du studio, qui répond « inchangée » sans la
  renvoyer. L'accès est contrôlé à chaque fois : après la déconnexion, la demande est refusée.
- **Panne d'écriture** : chaque passage du planificateur commence par un essai d'écriture ; tant qu'il échoue, ni
  publication ni appel IA, et un post programmé reste programmé puis part une seule fois au retour du disque. La
  réservation d'un envoi n'est gardée que si elle est écrite, ce qui n'a pas pu être enregistré est réécrit sans
  rejouer l'opération, et la panne n'est signalée qu'à son début et à sa fin.
- **Actualités et panne d'écriture** : si l'enregistrement des brouillons échoue, l'IA n'est plus rappelée pour les autres
  posts du même fil. Les brouillons sont gardés et écrits au retour du disque, puis tous les posts du fil sont notés comme
  traités et l'actualité compte dans la limite du jour. Tant que `sources.json` refuse l'écriture, aucune actualité n'est
  rédigée, et le journal ne le dit qu'au début et à la fin. Si une commande `xgrowth` écrit `data.json` avant que les
  brouillons gardés en mémoire soient enregistrés, ils sont perdus : le journal le dit, l'actualité n'est pas notée comme
  rédigée et elle est essayée de nouveau après l'attente habituelle. Un brouillon supprimé après son enregistrement ne
  fait pas rappeler l'IA. Pendant l'attente qui suit un essai sans résultat, `sources.json` n'est plus réécrit.
- **Analyse automatique des performances** : l'essai est écrit avant l'appel à l'IA, comme pour le tri, les actualités et
  la synthèse. Sur un disque presque plein, un redémarrage ne rappelle plus l'IA : aucun appel tant que l'essai ne
  s'écrit pas. L'attente après une erreur de l'IA et l'analyse lancée à la main ne changent pas.
- **Sauvegarde du jour en échec** : une ligne au journal du processus au début de la panne et une à son retour, au lieu de
  plusieurs par passage. La sauvegarde est toujours réessayée à chaque passage.
- **Passage arrêté par une panne d'écriture** : il n'est plus noté comme un passage normal. Si la panne dure, le centre de
  contrôle signale les boucles comme trop anciennes, et `GET /api/state` donne l'heure de l'arrêt (`stoppedAt`).
- **Essais de l'IA** : après un échec ou une réponse incomplète, le tri, les actualités et la synthèse attendent
  1, 2, 4, 8, 16 puis 32 min (60 au plus), par file et par compte. Un contenu n'est essayé que 5 fois quand l'IA répond
  sans résultat utilisable ; une panne (réseau, délai, clé, quota, plafond de dépense, erreur serveur) ne compte pas
  dans ces 5 essais, et le contenu reste essayé jusqu'à 24 fois sans réponse. Une demande refusée en HTTP 400 par
  l'API Claude, ou un échec de la CLI Claude Code, compte comme sans réponse. Un plafond qui dure arrête encore un
  contenu après ces 24 essais (environ 18 h pour un contenu seul) : il se reprend à la main. Après un appel sans
  résultat, les contenus les moins récemment essayés passent d'abord, en lots plus petits. L'essai est écrit avant l'appel : un redémarrage ne remet rien à zéro.
  Une ligne de journal par essai. Les contenus restent visibles et les demandes faites à la main ne sont pas limitées.
  Une réponse sans aucun brouillon est désormais une erreur, et une synthèse ne se déclenche plus sur des retours
  « Ne pas apprendre ».

### Sécurité
- **Images et déconnexion** : se déconnecter demande au navigateur d'effacer son cache pour ce site (en-tête
  `Clear-Site-Data`), dont les images déjà vues. Le thème et les préférences restent. Le navigateur doit connaître cet
  en-tête et le studio être ouvert en HTTPS ou sur `localhost` ; sinon rien ne change.
- **Source « Changelog du produit »** : une URL doit mener à une adresse publique, redirections comprises, et un fichier
  local n'est lu que dans le dossier donné par `--changelog-dir` ou `XGROWTH_CHANGELOG_DIR` (aucun par défaut). La source
  est contrôlée quand elle change et à chaque relevé ; une ancienne source refusée n'empêche pas d'enregistrer les autres
  réglages du compte. Un dossier absent ou refusé donne un avertissement au démarrage, sans arrêter le studio. Les
  messages d'erreur ne montrent ni chemin, ni adresse, ni paramètres d'URL, et une panne qui dure n'écrit qu'une ligne de
  journal. **À vérifier avant mise à jour** : le champ « Changelog du produit » de chaque compte. Un chemin local demande
  désormais ce dossier (dans le service et dans le terminal de la CLI) ; une adresse locale ou privée (dont NetBird et
  Tailscale, `100.64.0.0/10`) et une URL avec identifiants sont refusées ; `HTTP_PROXY` et `HTTPS_PROXY` ne servent plus
  à ce relevé. Voir le README, section « Sources ».
- **Limite d'essais de connexion** : chaque essai (connexion et installation) est compté avant la vérification du
  mot de passe ou du code, donc des essais simultanés ne dépassent plus 8 en 15 minutes. La limite est désormais
  par adresse : un tiers ne bloque plus le propriétaire depuis une autre adresse. `X-Forwarded-For` n'est lu que
  depuis la boucle locale : derrière un proxy, celui-ci doit poser cet en-tête (voir `deploy/nginx-private.conf`).
  Une connexion réussie, ou le bon code d'installation, efface le compteur.
- **AgentX** : le sous-programme ne reçoit plus qu'une liste blanche de variables d'environnement (système, proxys,
  certificats, `XDG_*`, `LC_*`, `AGENTX_HOME`, `AGENTX_ACCOUNT`, `AGENTX_PROXY`, `AGENTX_UTLS`, `AGENTX_QID_*`). Un
  texte de post ou une recherche exactement égal à l'une de ses options (`--thread`, `--media`, etc.) est refusé.
  Identifiants de post, pseudos surveillés et noms de session sont contrôlés. **À vérifier avant mise à jour** : un nom
  de session contenant une espace ou un point, ou commençant par `-` ou `_`, est désormais refusé.
- **Noms de modèles IA** : le nom est contrôlé quand il change et avant chaque appel IA. Il commence par une lettre
  sans accent ou un chiffre, puis accepte lettres, chiffres et `.` `_` `:` `/` `@` `-` (128 caractères au plus), avec le
  suffixe `[1m]` de Claude Code (`opus[1m]`). Un ancien nom refusé n'empêche pas de changer les autres réglages.
  `ai-test --model` sans `--provider`, et le même essai par l'API, testent désormais le modèle donné au lieu de
  l'ignorer. **À vérifier avant mise à jour** : le modèle des réglages et celui de chaque compte. Un nom qui commence par
  un tiret, ou qui contient une espace, un accent ou un autre caractère, arrête les appels IA concernés avec un message
  clair pour une action faite à la main ; pour les tâches automatiques, le journal indique seulement un échec de l'appel
  IA. Pour reprendre le modèle par défaut, vider le champ Modèle, ou lancer `xgrowth settings --model=` (réglages
  communs) ou `xgrowth account set <nom> --ai-model=` (compte).
- **Isolation des CLI d'IA (Codex, Gemini, Claude Code)** : Codex reçoit un `CODEX_HOME` temporaire avec un
  `config.toml` sans shell, sans MCP (et les mêmes réglages en `-c`), `web_search` désactivé, sandbox lecture seule,
  règles utilisateur ignorées (Codex 0.171.0 garde cependant des outils internes sans effet réel : `exec` isolé,
  `request_user_input`, `sleep`, collaboration ; voir le README) ; Gemini reçoit un `GEMINI_CLI_HOME` temporaire avec une politique qui refuse tous les
  outils (aussi via `--admin-policy`) et aucun MCP. Les trois CLI tournent avec un environnement en liste blanche
  (plus aucune clé ni jeton hors connexion propre à la CLI) dans un répertoire de travail vide. Tests sur les
  arguments, l'environnement et la configuration, dont un contenu de veille malveillant. README aligné sur la
  protection réelle et ses limites (Gemini non exécuté pour valider la politique). Les identifiants copiés ne sont
  recopiés que si la source n'a pas changé pendant l'appel ; les variables Vertex AI de Gemini (hors chemin de clés) sont transmises.
- **Go 1.26.12** : `go.mod` passe de 1.26.11 à 1.26.12, qui corrige trois alertes de la bibliothèque standard atteintes par le téléchargement des sources de veille (`net/http`) : GO-2026-7049, GO-2026-7051 et GO-2026-7052.
- **Go 1.27.5** (KIN-842) : `go.mod` passe de 1.26.12 à 1.27.5 ; corrige GO-2026-7037, GO-2026-7038, GO-2026-7039, GO-2026-7049, GO-2026-7051 et GO-2026-7052 de la bibliothèque standard, présents dans le binaire en service en Go 1.27.4. Documentation (README, `docs/SECURITE.md`) alignée (KIN-843).

### Corrigé
- **Reddit (lot 2), relecture** : (1) le ratio 1 mention / 9 réponses n'est plus contournable : la mention n'est permise que
  si 9 réponses sans mention ont été publiées depuis la dernière ET si aucun autre brouillon ouvert n'en porte déjà une
  (réservation), recalculée sur l'état courant, sous le verrou du store, à la création, à la retouche, à la réécriture
  IA, à l'affichage des avertissements, au changement des réglages (réchauffement), à la publication et au rejet d'un
  autre brouillon ; « Marquer publié » ne refuse jamais. (2) Écran Reddit : un seul compte source (le sélecteur) pour les
  listes, les réglages, le bouton Enregistrer, le compteur et l'ajout par lien ; le changement re-rend l'écran. (3) Un lien
  Markdown vers le domaine réglé est accepté (hors réchauffement) ; l'hôte inconnu « ? » seulement s'il est indéterminable.
  (4) Les prénoms d'enfants ne sont plus copiés dans le brouillon : lus dans les réglages au contrôle ; l'ancien champ est
  ignoré à la lecture et purgé à l'écriture. (5) `POST /api/posts/{id}/handled` et `handled <id>` refusent une réponse Reddit
  (message vers « Marquer publié »).

### Ajouté
- **Reddit (lot 2) : brouillons de réponse, à publier à la main** : « Rédiger une réponse » sur un fil `reddit:<sub>` crée un
  brouillon `reddit_reply` (la réponse d'abord, du concret, voix du compte, français pour un sub francophone, sinon la
  langue du fil). Aucune validation ni publication : on copie, on publie soi-même, puis « Marquer publié »
  (`POST /api/posts/{id}/reddit-published`). Garde-fous contrôlés par le code, avec une seule régénération puis refus
  (jamais de texte violant enregistré) : réchauffement actif = aucune mention de KinFlux ni lien ; hors réchauffement =
  ligne « Je suis le fondateur de KinFlux » / « I'm the founder of KinFlux », au plus une mention pour 9 réponses publiées
  (compteur recalculé sur les réponses publiées, donc persistant), lien seulement vers le domaine configuré ; r/daddit =
  aucun prénom d'enfant (ceux du fil et ceux des réglages) ni détail identifiant, avec la mention « relecture protection
  des mineurs ». Ajout manuel d'un fil par son lien (`POST /api/reddit/add-url`, `reddit-add`) : lu dans Arctic Shift
  par son identifiant (`GET /api/posts/ids` d'Arctic Shift, pas une route du studio), jamais sur Reddit. Onglet « Reddit » dans le studio ; commandes `reddit-draft`,
  `reddit-add`, `reddit-published`, `reddit-stats`. Aucune route ni bouton pour publier, voter, suivre ou écrire sur Reddit.
- **Source Reddit (lot 1)** : réglages par compte (subs, mots-clés, réchauffement), relevé en lecture seule de l'archive
  Arctic Shift (un relevé / 2 h, une requête / 2 s), contenus `reddit:<sub>` dédoublonnés par URL, texte traité comme
  donnée non fiable, statut et dernière erreur dans les sources. Aucun appel vers Reddit, aucune clé.
- **Révision des règles apprises** : chaque règle en place a une échéance de réexamen (90 jours par défaut, réglable
  par règle et, pour toutes, par le champ « Réexamen des règles (jours) » des réglages, `ruleReviewDays`). Une règle échue est signalée « À réexaminer » mais reste en
  place : rien n'est désactivé automatiquement. Les exemples qui justifient une règle (retours, posts) sont copiés
  à la proposition et affichés. Les doublons probables (fusion proposée) et les contradictions possibles sont
  signalés ; la fusion (`POST /api/rules/merge`) n'a lieu qu'au clic et retire la règle absorbée, les
  contradictions ne sont jamais tranchées pour vous (détection par mots, donc approximative). Une comparaison
  des posts des 30 jours avant l'acceptation et des jours réellement écoulés depuis (au plus 30, affichés « Après (N jours) ») est affichée comme
  descriptive, sans prétendre prouver un effet ; « indisponible » n'est pas un zéro. Les règles existantes migrent
  sans perte (données en version 3) : échéance calculée depuis leur date d'acceptation, exemples reconstitués
  depuis leurs retours encore présents. Nouvelles routes : `POST /api/rules/{id}/review`, `POST /api/rules/merge` ;
  `xgrowth rules review`.
- **Boîte de réception communautaire X** (onglet « Réponses reçues », pastille du nombre de réponses à traiter) :
  suivre les personnes qui réagissent déjà aux posts publiés du compte.
  - **Récupération plafonnée** : désactivée par défaut, activée par compte. Fréquence réglable (15 minutes au moins,
    60 par défaut), plafond de lectures par jour (10 à 1 000, 100 par défaut ; un appel vide ou en échec compte une
    lecture) et fenêtre de suivi (posts publiés depuis 7 jours par défaut). Elle tourne dans la boucle IA du
    planificateur, jamais dans celle de la publication. AgentX lit `agentx thread` ; l'API officielle lit
    `GET /2/tweets/search/recent?query=conversation_id:<post>` (facturée par post lu sur l'offre à l'usage).
  - **Sans doublon** : une réponse déjà connue (même ignorée ou traitée) n'est jamais réenregistrée ; vos propres
    réponses sont écartées. Le texte du post d'origine est conservé et affiché avec chaque réponse.
  - **Statuts** « À traiter », « Répondu » (aussi posé quand le brouillon lié est publié) et « Ignoré ».
  - **Brouillon sur demande seulement** (« Suggérer une réponse ») : un brouillon ordinaire, à valider comme les
    autres. Aucun envoi automatique. Routes : `POST /api/inbox/sync`, `/api/inbox/{id}/status`,
    `/api/inbox/{id}/draft`, `/api/accounts/{name}/inbox`.
- **Centre de contrôle des publications** (onglet « Contrôle », pastille du nombre de points à traiter) : une page
  qui répond à « est-ce que tout tourne, et qu'est-ce qui demande mon intervention ? ».
  - **Pause par compte** : le planificateur ne publie rien pour un compte en pause (les posts restent en file, la
    publication reprend à la reprise). L'état est dans `data.json` : il survit au redémarrage, et enregistrer le
    formulaire du compte ne lève pas la pause. Routes : `POST /api/accounts/{name}/pause`.
  - **Dernier passage de chaque boucle** (publication, puis veille/tri/statistiques), noté dans `scheduler.json`
    (dossier de données) avec l'intervalle du planificateur ; alerte si un passage a plus de 3 intervalles
    (5 minutes au moins) ou n'a jamais eu lieu.
  - **Publications en retard** : posts planifiés ou validés dont l'heure est passée de plus de 5 minutes, et posts
    LinkedIn « à publier à la main » jamais marqués publiés. Un retard dû à une pause voulue est listé sans alerte.
  - **Connexions à renouveler**, selon ce que chaque backend expose : LinkedIn (jeton expiré, bientôt expiré ou
    absent), xapi (variable du jeton vide). agentx n'expose aucune date d'expiration : le compte est signalé comme
    non suivi.
  - **Envois au résultat incertain** : un envoi parti dont la réponse n'est pas arrivée (coupure réseau, délai
    dépassé après l'envoi, réponse illisible, processus arrêté pendant l'envoi) passe en statut `uncertain` au lieu
    d'échouer ou de rester « en cours ». Il n'est jamais relancé automatiquement et compte dans les plafonds. Pour
    le relancer, il faut d'abord vérifier sur le compte : renseigner le lien du post s'il est en ligne (il devient
    publié), ou confirmer qu'il n'est pas parti (il repart à la prochaine passe). Route :
    `POST /api/posts/{id}/uncertain` (`url` ou `notSent`). Un refus net (HTTP 4xx/5xx, connexion impossible) reste
    un échec.
  - Aucune notification externe (e-mail, push) : la page est le tableau de bord. `GET /api/control` donne le même
    rapport ; `/api/state` l'inclut (`control`).
  - Tests Go : compte en pause non publié (et pause conservée après redémarrage), envoi incertain jamais relancé,
    résolution obligatoire par vérification, détection des retards, des passages anciens et des connexions.
- **Statistiques utiles pour décider** : la page Performances a un filtre par compte et par période (7, 30, 90 jours
  ou tout), des comparaisons par type de post, longueur, visuel et origine (veille, idée, campagne, à la main), et
  la date du dernier relevé de chaque mesure. Une donnée absente s'affiche « indisponible », jamais 0 (vues non
  renvoyées par le backend, post jamais relevé, LinkedIn) ; un vrai zéro mesuré reste 0. Les comparaisons sont
  descriptives et ne disent rien des causes. Le relevé rattrape les posts de plus de 14 jours qui n'ont aucune
  mesure tardive (au moins 48 h après la publication) : au plus 2 tentatives par post, comptées même en cas d'échec et espacées d'au moins 6 h.
  Suivi quotidien des abonnés (un relevé par jour et par compte) pour les backends agentx et xapi ; « indisponible »
  pour les autres et tant que le backend ne renvoie pas le nombre (au plus une tentative par heure et par compte, même en cas d'échec). Nouvelle route : `GET /api/stats?account=&days=`.
- **Visuels déposés depuis le navigateur** : on glisse ou on choisit une image (le sélecteur marche sur mobile), avec
  aperçu, texte alternatif (LinkedIn), remplacement et retrait, au lieu de saisir un chemin de fichier du serveur.
  Le serveur contrôle le contenu réel (en-tête de l'image et type MIME détecté, pas l'extension), la taille et les
  formats (JPG, PNG, GIF ; 5 Mo sur X, 10 Mo sur LinkedIn ; une image par post), n'accepte aucun chemin ni nom de
  fichier du client, et garde une copie stable dans `<données>/media` sous un nom aléatoire (permissions 0600) : la
  publication programmée l'utilise. Les copies qu'aucun post ne référence plus sont supprimées (au remplacement, au
  retrait, puis par le nettoyage horaire des fichiers vieux de plus d'une heure). L'interface affiche ce que permet
  le backend du compte (`mediaLimits` dans `/api/state`) ; le backend xapi n'envoie pas de visuel et le dit.
  Nouvelle route : `POST/GET /api/posts/{id}/media-file`. Les posts qui portent un ancien chemin serveur continuent
  de fonctionner (`/api/posts/{id}/media` avec `path` reste disponible).

### Ajouté
- **Compte actif, partout** : un sélecteur de compte (barre latérale, en-tête sur mobile) mémorisé dans le navigateur.
  Accueil, À valider, Veille, Performances, Commentaires et Réponses ne montrent que le compte choisi, ou
  « Tous les comptes ». Créer et Calendrier travaillent toujours sur un seul compte.
- **Déplacer sans souris** : sur le calendrier, boutons ‹ › (et flèches gauche/droite sur un post sélectionné)
  pour changer de jour, boutons ↑ ↓ (et flèches haut/bas) pour changer l'ordre dans la file. Le glisser-déposer reste.
- Tests : `web/tz.test.js` (lancé par `make test` si Node est présent) et tests Go sur les changements d'heure.

### Corrigé
- **Calendrier dans le fuseau du compte** : les jours et les heures étaient calculés avec le fuseau du navigateur
  alors que le serveur programme dans celui du compte. Le fuseau du compte (et celui du navigateur s'il diffère)
  est affiché au-dessus de la semaine.
- **Semaine du lundi au dimanche** : elle commençait au jour courant.

### Corrigé
- **Brouillons, enregistrement sûr** : « Enregistrer » sans modification n'envoie plus rien (il envoyait une chaîne
  vide qui effaçait le texte). Le serveur refuse un texte vide sur un brouillon non vide, sauf effacement explicite
  (`clear`). Les modifications non enregistrées survivent à un rechargement (navigateur, par brouillon, effacées à
  l'enregistrement). Chaque post porte un numéro de version : une réécriture IA tardive, ou un enregistrement
  fondé sur une version périmée, est refusé au lieu d'écraser une correction plus récente.

### Ajouté
- **Brouillons, historique** : comparaison mot à mot de chaque version avec le texte courant et bouton
  « Restaurer cette version » (`/api/posts/{id}/restore`), qui crée une nouvelle version sans réécrire l'historique.

### Ajouté
- **Écritures durables et sauvegardes** : `fsync` du fichier temporaire puis du dossier (0600), une sauvegarde par jour
  dans `backups/` (`XGROWTH_BACKUP_KEEP`, 7 par défaut), `xgrowth restore <fichier>` avec validation du contenu et copie
  de l'état courant avant remplacement. `data.json` garde son nom et son emplacement. Voir le README (secrets inclus).
- **LinkedIn, lot 2** : connexion OAuth (`/api/linkedin/connect`, `/auth/linkedin/callback`), publication par
  l'API officielle (texte et image) à l'heure programmée après validation, état de connexion du jeton, alertes
  d'expiration (J-14, J-7, J-3, J-1, expiration) dans le journal, `xgrowth linkedin status` et `to-manual <id>`.
  Variables d'environnement : `LINKEDIN_CLIENT_ID`, `LINKEDIN_CLIENT_SECRET`, `LINKEDIN_REDIRECT_URI`,
  `LINKEDIN_API_VERSION` (facultative). Le jeton est stocké dans `linkedin.json` (0600).

- **LinkedIn, lot 3** : méthode d'écriture adaptée de linkedin-skills (MIT, voir `THIRD_PARTY_NOTICES.md`), toujours
  pliée à la voix du compte et lancée sur demande : accroches, humanizer (appliqué seulement sur clic), audit,
  plan 7 jours (des idées, jamais des posts). Contrôle anti-tics d'IA déterministe, obligatoire avant la validation
  d'un post LinkedIn (`tics <id>`, `validate --ack-tics`). Étiquette de ligne modifiable (`line <id> <ligne>`) et
  filtre par ligne. Plafond de posts par semaine réglé par Allan (`--weekly-cap`, 0 = aucun, lundi à dimanche dans le
  fuseau du compte). Visuel vérifié à l'enregistrement (JPG, PNG, GIF, 10 Mo, 36 152 320 pixels) avec texte
  alternatif, publié avec le post ; avertissement si une idée de visuel n'a pas d'image.

### Modifié
- **Publication séparée des traitements IA** ([#27](https://github.com/AllanPoule/XGrowth-Studio/issues/27), C16) :
  le planificateur lance deux boucles indépendantes, l'une pour la publication (et les alertes d'expiration
  LinkedIn), l'autre pour les traitements IA (veille, tri, actualités, campagnes, synthèse, analyse). Un
  fournisseur IA lent ou bloqué ne retarde plus un post programmé. Chaque appel IA du planificateur a un délai
  maximal de 3 minutes, au plus 2 appels IA simultanés, et un passage n'en chevauche jamais un autre de la même
  boucle. Arrêt propre des deux boucles à la fermeture (`run` comme `serve`, qui attend la fin du planificateur, 30 s au plus). `GET /api/scheduler` donne l'heure du dernier passage de
  chaque boucle. Les demandes manuelles ne sont pas coupées par ce délai.

## V0.10 — 19 novembre 2026

[PR n°16](https://github.com/AllanPoule/XGrowth-Studio/pull/16) · Mémoire persistante et auto-amélioration : lot 1

### Ajouté
- **Analyse des performances** : le studio calcule lui-même, sans IA, le taux d'engagement médian du compte et
  celui des groupes de posts (type de post ; post, réponse ou citation ; longueur ; tiré de la veille ou non). Seuls
  comptent les posts réellement publiés (hors simulation), mesurés au moins 48 h après leur publication et vus au moins 50 fois. Il faut 8 de ces posts pour
  lancer une analyse ; un groupe est retenu s'il compte au moins 3 posts et si sa médiane vaut au moins 1,5 fois
  celle du compte, ou au plus deux tiers.
- L'IA propose au plus 3 règles d'écriture par compte et par analyse, chacune appuyée sur un de ces groupes. Le
  studio écrit lui-même la base chiffrée de la règle, affichée sous son texte avec l'étiquette « performances ».
  Une règle déjà proposée, en place, refusée ou retirée pour ce compte (ou pour tous) n'est pas reproposée. Sans
  assez de posts mesurés, sans groupe qui se détache ou au plafond de règles, aucun appel IA.
- **Réglages › Règles apprises** : bouton « Analyser les performances » et case « Analyse hebdomadaire des
  performances ».
- **Analyse hebdomadaire**, facultative et désactivée par défaut : le planificateur la lance quand la précédente
  date d'au moins 7 jours et qu'au moins 5 nouveaux posts ont été publiés depuis.
- CLI : `rules analyze [--account c]` et `settings --auto-perf-analysis[=false]`. API : `POST /api/rules/analyze`.

### Modifié
- Les règles de performance restent toujours « proposées » : elles ne sont jamais acceptées d'office, même avec
  « Appliquer d'office les règles proposées ». Une fois acceptées, elles guident chaque demande comme les autres
  règles apprises.
- **Plafond de 20 règles de performance en place par compte** : au-delà, accepter ou remettre une règle de
  performance est refusé tant qu'on n'en a pas retiré une. Les règles tirées des retours ne sont pas concernées.

## V0.09 — 18 novembre 2026

[PR n°9](https://github.com/AllanPoule/XGrowth-Studio/pull/9) · Glisser-déposer la file de publication

### Ajouté
- **Prochains posts** sur l'accueil : les tuiles se réordonnent par glisser-déposer, et un brouillon déposé dans la
  liste est validé (signé) puis inséré à cet endroit.
- **Calendrier** : une tuile déposée sur un autre jour est calée au premier créneau libre de ce jour ; la file de
  publication se réordonne aussi.
- CLI : `reorder <id> <id>…` et `move <id> <AAAA-MM-JJ>`.

### Modifié
- Les heures suivent toujours la programmation du compte : réordonner redistribue les heures déjà calculées, sans
  en inventer.
- Les réponses de campagne suivent le rythme de leur campagne : elles ne se glissent ni ne se mélangent aux posts.

## V0.08 — 18 novembre 2026

[PR n°8](https://github.com/AllanPoule/XGrowth-Studio/pull/8) · Sources

### Ajouté
- **Changelog du produit** (URL ou chemin absolu) : ses nouvelles lignes arrivent dans la veille.
- **Dépôts GitHub étoilés** : chaque nouveau dépôt étoilé devient un contenu de veille.
- **Actualités des sources primaires** : un nouveau post d'un compte suivi marqué comme source primaire est rédigé
  en brouillon d'actualité une fois son fil calmé (4 min), s'il a moins de 12 h, dans la limite de 8 par jour.
- Consigne des brouillons de news (commune et par compte) et méthode de récupération, transmise au tri.
- Réglages › Sources et actualités, et le volet « Sources de ce compte » dans chaque fiche.
- CLI : `sources`, `sources news`, `sources status`, `watch primary`, options `--changelog --github-user --news`.

## V0.07 — 18 novembre 2026

[PR n°7](https://github.com/AllanPoule/XGrowth-Studio/pull/7) · Campagnes de réponses (prospection)

### Ajouté
- **Onglet Commentaires** : réponses À valider, Envoyées et Écartées, avec « N / 10 envoyée(s) aujourd'hui » par
  campagne. Rien ne part sans validation.
- **Campagnes** par compte : réponses par jour, minutes entre deux réponses, jours avant de répondre de nouveau au
  même auteur, budget de recherches X par jour, fenêtre horaire, plafond d'abonnés de l'auteur, notes.
- **Douleurs** : les mots du lecteur, les recherches X, des exemples qui correspondent ou non, la solution et où
  elle a été vérifiée (obligatoires pour une douleur active), une preuve facultative.
- **Consigne des commentaires**, commune, avec une valeur par défaut prudente (aider d'abord, transparence, ni URL
  ni concurrent).
- Le planificateur fait tourner les campagnes actives au plus une fois par heure ; l'IA qualifie les posts trouvés
  et rédige les réponses.
- CLI : `campaign list|save|run|remove|candidates`, `comments`, `settings --comments-prompt`.

### Modifié
- Les réponses de campagne ont leur propre rythme d'envoi et n'occupent ni les créneaux ni la limite quotidienne
  des posts du compte. Elles ne comptent plus dans « À valider ».

## V0.06 — 18 novembre 2026

[PR n°6](https://github.com/AllanPoule/XGrowth-Studio/pull/6) · Écriture, sur le modèle de Timon Growth Studio

### Ajouté
- **Vos derniers retours** : chaque correction faite à la main sur un texte de l'IA devient un retour « Correction »
  (texte de l'IA, puis le vôtre), à côté des réécritures, rejets et leçons. Chaque retour a une catégorie (fond, ton,
  longueur, erreur factuelle, timing, visuel, autre) et une case « Ne pas apprendre ». L'IA les relit avant
  d'écrire, et la synthèse des retours s'en nourrit.
- **Repères à compléter** : l'IA n'invente plus de vécu ni de chiffre et écrit « [À COMPLÉTER : …] » à la place.
  Un brouillon qui en contient encore ne peut pas être validé, et sa carte le signale.
- **Profil du compte** : rôle (personnel, marque, automatisé), compte ouvertement automatisé, nom affiché, une
  langue par compte. Le rôle change la façon d'écrire (« je », « nous » ou un style neutre).
- **IA par compte** : fournisseur et modèle propres à un compte, sinon ceux des réglages.
- **Banque d'idées** (dans « Créer ») : l'IA propose des idées (titre, angle, pourquoi), vous les retenez ou les
  écartez, puis elle rédige le post d'une idée retenue. Réglages : activation, sujets, idées par demande, rédaction
  directe, consignes de suggestion et de rédaction.
- **Programmation sur plage horaire**, en option des créneaux fixes : début et fin (08:00–22:00), écart tiré au
  hasard entre deux posts (30 à 60 min), aléa du premier post du jour (± 15 min), maximum par jour.
- **Modèle de voix structuré** à insérer (qui parle, ton, phrases types, ce qu'on ne dit jamais, exemples).
- Options CLI : `account set --role --ai-provider --ideas-enabled --schedule window …`, `ideas`, `learnings set`.

### Modifié
- Rejets et réécritures gardent leur origine et le post concerné.

## V0.05 — 18 novembre 2026

[PR n°5](https://github.com/AllanPoule/XGrowth-Studio/pull/5)

### Ajouté
- **Veille en cartes** : 3 par ligne sur ordinateur, 2 en tablette, 1 sur téléphone, avec les actions alignées en
  bas de chaque carte.
- **Badge « New »** sur les contenus récupérés depuis la dernière visite de la veille, et leur nombre à côté du
  titre. La date de visite est enregistrée sur le serveur : elle reste juste d'un navigateur à l'autre.
- **Thème automatique**, activé par défaut, qui suit le réglage clair ou sombre du système, même pendant que la page
  est ouverte. Le bouton passe de Automatique à Clair puis à Sombre.
- « Remettre à trier » sur les contenus ignorés.
- Ce changelog, et le numéro de version dans Réglages, qui renvoie ici.

### Modifié
- **Le tri par l'IA ne fait plus que suggérer.** Un contenu jugé peu pertinent reste « À trier » avec son score,
  la raison et l'angle proposé : seul un clic de l'utilisateur change son statut (ou un brouillon automatique, si
  le compte l'a activé). « À trier » affiche d'abord les suggestions de l'IA, puis les contenus pas encore notés,
  puis ceux jugés peu pertinents.
- Un contenu déjà noté n'est plus renoté à chaque passage du planificateur.
- Numérotation des versions : le studio passe de « 1.0.0 » à « 0.05 ».

### Corrigé
- Les contenus de veille partaient seuls dans « Ignorés » dès qu'on ouvrait le studio. Au premier démarrage, la
  migration des données (version 2) remet dans « À trier » ceux que l'IA y avait placés.
- Un binaire macOS de 20 Mo (`XGrowth-Studio`), commité par erreur en V0.04, est retiré du dépôt et ignoré.
- Un studio configuré mais sans aucun post plantait à l'affichage : l'état renvoie désormais des listes vides au
  lieu de `null`.
- Répondre et Citer n'apparaissent dans la veille que pour un vrai post X (pas pour un changelog, un dépôt GitHub
  ou une news).

## V0.04 — 18 novembre 2026

[PR n°4](https://github.com/AllanPoule/XGrowth-Studio/pull/4) · Affiner l'IA, sur le modèle de Timon Growth Studio

### Ajouté
- **Réglages › Affiner l'IA** : règles d'écriture communes et consignes par type de demande (idées originales,
  posts tirés de la veille, réponses, citations, réécritures, idée de visuel), communes ou propres à un compte.
- **Par compte** : objectifs, longueur visée (court, moyen, long), posts de référence dont l'IA reprend le ton sans
  les recopier.
- **Types de posts** avec part visée : l'IA privilégie le type le plus en retard sur 30 jours, et le compositeur
  permet d'en imposer un.
- **Règles apprises** : l'IA relit les rejets, réécritures et leçons, puis propose des règles que l'on accepte,
  modifie, refuse ou retire. Synthèse hebdomadaire facultative.
- Idée de visuel proposée avec chaque brouillon quand un guide est renseigné.
- Options CLI correspondantes (`account set`, `settings`, `draft --type`, `rules`).

## V0.03 — 18 novembre 2026

[PR n°3](https://github.com/AllanPoule/XGrowth-Studio/pull/3) · Identité visuelle « Editorial Intelligence »

### Ajouté
- Nouvelle identité : palette graphite, lime et menthe, thèmes sombre et clair, monogramme, logos et visuel de
  partage. Signature « Your voice. Amplified. ».
- Charte graphique dans [`docs/BRAND.md`](docs/BRAND.md).

## V0.02 — 18 novembre 2026

[PR n°2](https://github.com/AllanPoule/XGrowth-Studio/pull/2) · Première version du studio

### Ajouté
- Studio web : tableau de bord, file « À valider » façon X, création par l'IA, calendrier, veille, performances,
  réglages, version mobile.
- Onboarding en sept étapes : IA, connexion à X, voix, rythme et garde-fous, veille, premier post.
- IA au choix, détectée sur la machine et testable en direct : Claude Code, Codex (ChatGPT), Gemini CLI, API Claude.
  Les CLI tournent sans aucun outil, avec une sortie contrainte par JSON Schema.
- Connexion à X par AgentX (session navigateur), API X officielle ou simulation ; identité du compte vérifiée avant
  chaque envoi.
- Garde-fous : validation signée obligatoire, concurrents et expressions interdites, longueur, doublons, limite
  quotidienne, écart minimal entre deux posts.
- Sécurité : code d'installation à usage unique, mot de passe, sessions révocables, noms d'hôte autorisés.
- CLI à enveloppe JSON pour les agents (`SKILL.md`), CI GitHub, modèles de déploiement privé.

## V0.01 — 18 novembre 2026

[PR n°1](https://github.com/AllanPoule/XGrowth-Studio/pull/1) · Cadre du projet

### Ajouté
- Licence AGPL-3.0, mentions des licences MIT de Growth Studio et d'AgentX, accord de contribution (CLA) et guide
  de contribution.
