# Audit clavier des vues de XGrowth Studio

Balayage à la touche Tab (puis Maj+Tab) des 12 vues de l'application et de l'assistant de bienvenue : ordre de tabulation, indicateur de focus, éléments inatteignables, pièges, Entrée / Espace, Échap. Ce document complète `docs/LIGHTHOUSE.md`, dont la section « Limites » rappelle que Lighthouse ne couvre pas l'audit manuel au clavier.

**Aucun code n'a été modifié** : ce document ne fait que constater et proposer. Les correctifs seront des tickets séparés, priorisés par le product owner.

- Date des mesures : 10/12/2026, sur `main` au commit `9643f23` (PR #76).
- Binaire compilé avec Go 1.26.11 (`go build -o xgrowth .`), serveur lancé en `serve --addr 127.0.0.1:<port> --no-auth --no-scheduler`, données fictives (`node scripts/csp-rejeu.js --write-fixture <dossier>`), puis arrêté. Aucun compte réel, aucun cookie.
- Navigateur : Chrome for Testing 159.0.8154.6 (headless), piloté par `puppeteer-core` installé **hors dépôt** (comme pour `scripts/csp-rejeu.js` ; ni `package.json` ni `node_modules` ajoutés). Fenêtres de 1280 × 900 (bureau) et 390 × 900 (mobile).
- Les deux thèmes (`xg.theme` = `light` / `dark`) ont été balayés pour chaque vue.
- Les scripts de mesure sont restés hors dépôt (dans `/tmp`, non versionnés) ; les étapes pour rejouer à la main figurent plus bas.

## Résultats en bref

| | |
|---|---|
| Vues balayées | 12 vues + assistant de bienvenue (8 étapes, en thème clair et en thème sombre) |
| Pièges au clavier | aucun (Tab et Maj+Tab font le tour de chaque vue puis sortent vers le navigateur) |
| Élément focalisé sans indicateur visible | aucun sur les 410 arrêts mesurés par thème (bureau) |
| Contraste de l'indicateur de focus | 5,66 : 1 minimum en clair, 10,73 : 1 en sombre (seuil 3 : 1) |
| Constats | 3 transversaux (KB-1 à KB-3, KB-1 et KB-2 corrigés le 11/12/2026, KB-3 le 24/12/2026), 8 propres à une vue, 1 hors périmètre clavier mais bloquant pour l'interface (HP-1) |
| Bloquant | 1 (Q-1 : ajout d'image impossible au clavier) — **corrigé le 10/12/2026**, voir « Q-1 corrigé » |

## Méthode

Pour chaque vue et chaque thème : chargement de `#/<vue>`, focus sur le document (aucun élément actif), puis Tab jusqu'au retour au navigateur, en relevant à chaque arrêt l'élément, sa position, le style calculé (`outline`, `box-shadow`, couleur de bordure) **pendant** le focus et **après** (à l'arrêt suivant, l'élément n'est plus focalisé : comparer les deux est la preuve qu'un indicateur existe). Puis Maj+Tab depuis le début : on doit atterrir sur le dernier élément et refaire le même nombre d'arrêts. Les éléments « cliquables sans focus » sont cherchés parmi ceux dont le curseur est `pointer` ou qui portent `data-act` / `data-go` / `draggable`, hors de tout élément focalisable. Le défilement lissé (`scroll-behavior: smooth`) a été désactivé pendant la mesure pour que les positions relevées soient stables (cela ne change pas l'ordre de tabulation).

Limites de la méthode : un seul navigateur (Chromium) ; aucun lecteur d'écran (le « nom accessible » n'a été vérifié que via l'arbre d'accessibilité de Chrome pour l'élément signalé en W-1 et par un contrôle d'étiquette pour les autres) ; jeu de données fictif et petit ; seuls les états affichés par défaut ont été balayés (les autres filtres des segments ont été activés pour tester Entrée / Espace mais pas re-balayés à la touche Tab). Safari (qui ne met pas les liens et boutons dans l'ordre de tabulation par défaut) et Firefox : **non mesuré**.

## Résultats par vue (bureau 1280 px, mobile 390 px)

« Atteints » = nombre d'arrêts Tab, qui égale le nombre d'éléments focalisables visibles dans tous les cas, sauf mention. Sur bureau, **17 arrêts précèdent le contenu** de chaque vue (sélecteur de compte, 12 liens de navigation dans le jeu fictif (Réponses LinkedIn et Reddit compris), bouton IA, thème, code source, déconnexion) ; sur mobile, 2 arrêts d'en-tête, puis le contenu, puis la barre de navigation basse. L'ordre de tabulation suit l'ordre du DOM, qui suit l'ordre visuel (voir C-1 pour la seule exception d'apparence). Aucun `tabindex` positif dans aucune vue. Maj+Tab : même nombre d'arrêts que Tab dans toutes les vues.

| Vue | Atteints bureau | Atteints mobile | Ratio focus clair | Ratio focus sombre | Cliquables inatteignables (bureau) |
|---|---|---|---|---|---|
| Accueil (`#/home`) | 27 | 23 | 5,66–5,9 | 14,6–15,31 | `div.qtile` (voir H-1) |
| À valider / file (`#/queue`) | 76 | 72 | 5,66–6,47 | 10,73–15,31 | zone d'ajout d'image (voir Q-1) |
| Créer (`#/compose`) | 29 | 25 | 5,66–6,47 | 13,64–15,31 | aucun |
| Calendrier (`#/calendar`) | 28 | 24 | 5,66–6,47 | 10,73–15,31 | aucun |
| Commentaires (`#/comments`) | 34 | 30 | 5,66–6,47 | 13,64–15,31 | zone d'ajout d'image (voir Q-1) |
| Réponses reçues (`#/inbox`) | 25 | 21 | 5,66–6,47 | 13,64–14,6 | aucun |
| Réponses LinkedIn (`#/replies`) | 40 | 36 | 5,66–6,47 | 13,64–14,6 | aucun |
| Reddit (`#/reddit`) | 24 | 20 | 5,66–6,47 | 13,64–14,6 | aucun (voir note ci-dessous) |
| Veille (`#/watch`) | 33 | 29 | 5,66–6,47 | 13,64–15,31 | aucun |
| Performances (`#/published`) | 23 | 21 (19 éléments + 2 zones défilantes) | 5,66–6,47 | 13,64–15,31 | aucun |
| Contrôle (`#/control`) | 19 | 15 | 5,66–6,47 | 13,64–14,6 | aucun |
| Réglages (`#/settings`) | 64 | 60 | 5,66–6,47 | 13,64–15,31 | aucun (voir note ci-dessous) |
| Assistant de bienvenue | 1, 10, 8, 6, 10, 8, 7, 4 (étapes 1 à 8) | non mesuré | « outline 2 px » à chaque arrêt | idem | aucun |

Note : le détecteur signale aussi des `label.toggle` / `span.sw` (Reddit, Réglages, Commentaires). Ce sont de **faux positifs** : le `<input type="checkbox">` est dans le libellé, positionné en `opacity: 0` sur l'interrupteur, donc focalisable ; il a été vérifié au clavier (T6 ci-dessous : Espace bascule « Appliquer d'office les règles proposées », interrupteur retiré depuis, l'élément garde le focus, l'anneau de focus s'affiche sur `.sw`).

Les valeurs de « ratio » sont les rapports de contraste mesurés entre la couleur calculée de l'`outline` au moment du focus et le fond réellement derrière lui (fond du parent, composé couche par couche). Voir « Contraste du focus ».

## Contraste du focus (thème clair et sombre)

Indicateur général : `:focus-visible { outline: 2px solid var(--a1); outline-offset: 3px }` (`web/brand.css:41`). Les champs (`input`, `select`, `textarea`) ajoutent en plus une bordure `--a2` et un halo `box-shadow: 0 0 0 3px var(--focus)` (`web/brand.css:163`) ; les interrupteurs affichent l'anneau sur `.sw` (`web/app.css:97`) ; `.ev` / `.qrow` avaient leur propre anneau, retiré avec leur arrêt de tabulation (voir la section du 26/12/2026, « Ordre des posts »).

Rapport de contraste WCAG 2.x : `(L1 + 0,05) / (L2 + 0,05)` avec `L = 0,2126 R + 0,7152 G + 0,0722 B` (composantes linéarisées). Critère : 3 : 1 minimum pour un composant d'interface (WCAG 1.4.11).

| Thème | Fond | `--a1` (anneau 2 px) | `--a2` (bordure des champs) | Halo `--focus` seul, composé sur le fond |
|---|---|---|---|---|
| Sombre | `--bg` #0b1015 | #c7f586 : **15,31 : 1** | #7dd8be : 11,32 : 1 | rgb(60,76,50) : 2,07 : 1 |
| Sombre | `--bg2` #0f161d | **14,60 : 1** | 10,79 : 1 | 2,10 : 1 |
| Sombre | `--panel` #151d25 | **13,64 : 1** | 10,08 : 1 | 2,11 : 1 |
| Sombre | `--panel2` #1d2832 | **12,01 : 1** | 8,87 : 1 | 2,10 : 1 |
| Sombre | `.tw-why.media-box` : `--okbg` rgba(121,219,180,.11) sur `--panel` (carte `article.tweet`), soit rgb(32,50,53) = #203235 | **10,73 : 1** | 7,93 : 1 | rgb(75,101,74) : 2,08 : 1 |
| Clair | `--bg` #f3f5f1 | #286a48 : **5,90 : 1** | #277963 : 4,78 : 1 | rgb(206,221,209) : 1,29 : 1 |
| Clair | `--bg2` #edf1eb | **5,66 : 1** | 4,59 : 1 | 1,29 : 1 |
| Clair | `--panel` #ffffff | **6,47 : 1** | 5,25 : 1 | 1,30 : 1 |
| Clair | `--panel2` #f5f8f3 | **6,04 : 1** | 4,90 : 1 | 1,29 : 1 |

Le minimum sombre (10,73 : 1) n'est pas sur un des quatre fonds nommés mais sur la surface de la ligne « `.tw-why.media-box` » : dans la File, les contrôles du bloc « Visuel » d'une carte (`input[type=file].sr-only`, sélecteur « Ligne », boutons « Accroches », « Humanizer », « Audit »…) sont dans `div.tw-why.media-box`, dont le fond `--okbg` (vert translucide à 11 %) est composé sur `--panel` (`article.tweet`), lui-même sur `--bg` (`body`) : surface plus claire que `--panel2`, d'où un rapport plus bas que les 12,01 : 1 de `--panel2`. Mesure refaite le 11/12/2026 (Go 1.26.11, Chrome for Testing 159.0.8154.6 headless, données fictives, File en thème sombre, 1280 px, 82 arrêts Tab) : `queue sombre 1280 focusables=82 stops=83` ; minimum 10,728 (arrêts 22 à 26 et suivants, fond composé rgb(32,50,53), anneau rgb(199,245,134)), maximum 15,315 ; File clair : 5,664–6,471. Une relecture indépendante lit 10,74 sur la même vue : l'écart de 0,01 vient de l'arrondi de la composition (rgb entier arrondi).

Lecture : l'anneau `outline` dépasse 3 : 1 sur les quatre fonds dans les deux thèmes ; les mesures en navigateur concordent (clair 5,66–6,47 ; sombre 10,73–15,31, sur 410 arrêts par thème). Le halo seul n'atteint pas 3 : 1, mais il n'est jamais seul : il accompagne toujours l'anneau et la bordure `--a2`. **Pas de constat** sur le contraste du focus. Les captures de contrôle (anneau non rogné par un conteneur : liens de navigation, segments, interrupteur, `.ev`, `.qrow`, `<summary>`, sélecteur de compte, bouton de thème, dans les deux thèmes) ont été rangées hors dépôt (`/tmp/xg-kbd/shots/`) ; ce sont des vérifications visuelles, non versionnées.

## Entrée, Espace, Échap

- **Boutons** : ce sont des `<button>` natifs ; Entrée et Espace les activent. Vérifié sur les segments, le bouton de thème, les boutons de l'assistant.
- **Segments `.seg`** (6 vues : Créer, Veille, Commentaires, Réponses reçues, Réponses LinkedIn, Reddit ; aucun dans File, Calendrier, Accueil, Performances, Contrôle, Réglages) : Entrée **et** Espace changent le segment actif, `aria-pressed` suit la classe `on` dans tous les cas. **Mais** le focus est perdu (retour sur `<body>`) dans Commentaires, Réponses reçues, Réponses LinkedIn et Reddit ; il est conservé dans Créer et Veille (voir KB-2).
- **`<details>` / `<summary>`** (File, Commentaires, Reddit) : Entrée ouvre, Espace referme, Échap ne fait rien (comportement natif, pas une fenêtre). Aucun `<summary>` visible dans Réglages ni Veille sur les données fictives.
- **Échap** : aucune fenêtre modale (`dialog`, `role=dialog`, `aria-modal`, `popover`) n'existe dans aucune des 12 vues (comptage = 0 partout). Échap dans un champ ne l'efface pas et ne change pas le focus. Depuis le 24/12/2026, Échap ferme le menu mobile s'il est ouvert, sinon le dernier message (avant : les toasts ne se fermaient pas, voir KB-3). **Pas de constat** sur Échap.
- **Sélecteur de compte** : les flèches changent de compte, mais le focus est perdu au re-rendu (KB-2).
- **Calendrier** (avant le 26/12/2026 ; les flèches sont remplacées par des boutons, voir plus bas) : un `.ev` focalisé répond à Flèche droite (le toast « Reprogrammé 12 déc. 2026, 09:00 » est apparu, jour de départ 2026-12-11). L'étiquette annonce « flèches gauche et droite pour changer de jour ». Le réordonnancement par Flèche bas sur `.qrow` n'a pas pu être jugé (une seule ligne dans le jeu fictif) : **non mesuré**. Le maintien du focus après l'action n'est pas concluant, car HP-1 empêche le rafraîchissement normal.

## Constats transversaux

| N° | Constat | Preuve / étapes pour reproduire | Gravité | Correctif minimal proposé |
|---|---|---|---|---|
| KB-1 | **Corrigé le 11/12/2026** (voir « KB-1 corrigé »). Pas de lien d'évitement : 17 arrêts Tab (bureau) avant le contenu de chaque vue | Charger `#/queue`, appuyer 18 fois sur Tab : le 18ᵉ arrêt est le premier élément de la vue (mesuré : « 1er arrêt dans la vue : #18 » sur les 12 vues). `document.querySelector("a[href^='#main'],.skip")` → `null`. | gênant (WCAG 2.4.1) | Ajouter en première position un lien « Aller au contenu » vers `#view` (avec `tabindex="-1"` sur la cible), visible au focus. |
| KB-2 | **Corrigé le 11/12/2026** (voir « KB-2 corrigé »). Le focus est perdu (retombe sur `<body>`) après chaque re-rendu complet : Entrée sur un lien de navigation, changement de compte, segments de Commentaires / Réponses reçues / Réponses LinkedIn / Reddit, chaque étape de l'assistant (les cinq actions de l'assistant passant par `run()` ont été corrigées dans un second temps, voir « KB-2 corrigé ») | Accueil : Tab jusqu'à « À valider », Entrée → `location.hash = "#/queue"`, `document.activeElement` = `body` (le titre d'onglet change bien en « À valider · XGrowth Studio »). Reddit : focaliser « Brouillons (1) », Entrée → l'onglet bascule, `activeElement` = `body`. Assistant : Entrée sur « Commencer » → étape 2, `activeElement` = `body` (même retour à `<body>` constaté à chaque transition suivante, jusqu'à l'étape 8). `render()` remplace tout `#root` (`web/app.js`, fonction `render`). Conservé en revanche dans Créer et Veille (segments qui ne re-rendent pas). | gênant (WCAG 2.4.3) | Après `render()`, restaurer le focus sur l'élément équivalent (même `id` / `data-act` + `data-f`), et, sur changement de route, placer le focus sur le `<h1>` (`tabindex="-1"`). |
| KB-3 | **[Corrigé le 24/12/2026, voir plus bas]** Les toasts ne sont pas atteignables au clavier : `tabIndex = -1`, donc hors de l'ordre de tabulation ; la pause du minuteur « au focus » (`web/toast.js`) ne peut jamais être déclenchée au clavier ; un message d'erreur de 12 s ne peut être ni relu ni fermé au clavier | Dans la console : `toast("Test", true)`, puis Tab depuis le début : 60 Tab sans jamais atteindre `#toasts` (« atteint par Tab = false »). | mineur (le message est annoncé par `role="alert"` / `role="status"`) | Rendre le toast focalisable (`tabindex="0"`) ou ajouter un bouton de fermeture, et fermer à Échap. À traiter après HP-1. |

## Constats par vue

### Accueil

| N° | Constat | Preuve / étapes | Gravité | Correctif minimal |
|---|---|---|---|---|
| H-1 (corrigé le 26/12/2026) | Les tuiles « Prochains posts » ne se réordonnent qu'à la souris (glisser-déposer, `div.qtile[draggable]`, curseur `grab`, sans `tabindex`) ; l'aide affichée dit seulement « Glissez une tuile pour changer l'ordre ». L'équivalent au clavier existe dans le Calendrier (`.qrow`, flèches haut / bas) | Accueil : Tab sur toute la vue (27 arrêts) : aucune tuile n'est atteinte ; détecteur : `div.qtile « 11 déc. 2026, 01:00 … » cursor=grab`. | mineur (une alternative clavier existe ailleurs) | Ajouter à l'aide « Au clavier : Calendrier, flèches haut et bas sur la ligne », ou donner aux tuiles `tabindex="0"` et le même gestionnaire de flèches que `.qrow`. |

Autre : dans « Derniers brouillons », chaque carte (`div.draft-drag[draggable]`) a un seul arrêt propre, le lien « Ouvrir dans la file » (vers `#/queue`), atteint et activable normalement. Depuis le 29/12/2026, la carte entière n'est plus un lien (avant : `a.a-block[draggable]`, qui pouvait contenir un autre lien).

### À valider (file)

| N° | Constat | Preuve / étapes | Gravité | Correctif minimal |
|---|---|---|---|---|
| Q-1 | **[Corrigé le 10/12/2026, voir plus bas]** **Ajouter ou remplacer l'image d'un brouillon est impossible au clavier** : `<input type="file" class="hidden">` (`web/app.js`, `tweetCard`) porte `display: none` (`.hidden{display:none!important}`, `web/app.css:21`), donc n'est pas focalisable, et le `<label class="media-drop">` n'a ni `tabindex` ni rôle | File : `document.querySelector("input[type=file]")` → `display=none`, `focus()` sans effet (`activeElement` ≠ l'input) ; 100 Tab depuis le début de page n'atteignent jamais `[data-media-drop]` ; aucun autre bouton « image » que « Retirer l'image » (5 inputs cachés sur la vue fictive : `document.querySelectorAll("input[type=file]").length` = 5, tous `display: none` ; mesure refaite le 11/12/2026 sur le dernier commit avant le correctif #81 (`8b0a620`), mêmes données fictives que l'audit ; le « 3 » de la première version était inexact). Même constat dans Commentaires (même `tweetCard`). | **bloquant** pour cette fonction (WCAG 2.1.1) | Remplacer `class="hidden"` par une classe « visuellement masquée » (`position:absolute; opacity:0; width:1px; height:1px`) pour garder l'input focalisable, et styler `.media-drop:focus-within` avec l'anneau habituel ; ou donner un `<button>` « Choisir une image » qui appelle `input.click()`. |

Sinon : 76 arrêts, aucun piège, ordre cohérent, indicateur présent partout.

### Créer

| N° | Constat | Preuve / étapes | Gravité | Correctif minimal |
|---|---|---|---|---|
| C-1 | **Corrigé le 11/12/2026** (#84 : `.row > label.fx-1 > svg{width:16px;height:16px}`, `web/app.css`). L'icône SVG du libellé « Visuel (facultatif) » n'est pas dimensionnée et s'affiche en géant (la ligne fait ~724 px de haut). Conséquence pour le clavier : le bouton « Ajouter aux brouillons », centré verticalement dans cette ligne, apparaît environ 335 px **au-dessus** du champ fichier alors qu'il le suit dans l'ordre Tab (champ fichier arrêt 28, bouton arrêt 29) : l'ordre de tabulation paraît « remonter ». L'ordre du DOM, lui, est correct | Créer, bureau : `#media` en haut de page = 1555, `[data-act=manual]` = 1220, même `.row` (`display:flex; align-items:center; flex-wrap:wrap`, hauteur 723,9 px). Capture hors dépôt `/tmp/xg-kbd/shots/compose-bottom.png`. À vérifier sur un autre navigateur : **non mesuré**. | gênant (défaut visuel hors clavier, qui brouille aussi la lecture de l'ordre de focus) | Dimensionner l'icône dans ce libellé (par exemple `width:16px; height:16px`, comme pour les autres icônes en ligne). |

Sinon : 29 arrêts, segment « 1 / 3 / 5 » : Entrée et Espace changent la valeur, le focus reste sur le bouton.

### Calendrier

| N° | Constat | Preuve / étapes | Gravité | Correctif minimal |
|---|---|---|---|---|
| K-1 (corrigé le 26/12/2026) | `.ev` est un `<div tabindex="0">` sans rôle : seul son `aria-label` explique l'usage, et le code ne gère que les flèches (`keydown`, `web/app.js`) : Entrée / Espace n'ont pas été testés sur cet élément | Calendrier : focaliser `.ev` (un seul dans le jeu fictif). Étiquette lue : « Post de 01:00 : flèches gauche et droite pour changer de jour ». | mineur | Ajouter `role="group"` (ou `button`) et décrire l'usage via `aria-describedby`. |

Sinon : 28 arrêts, aucun piège ; le défaut Lighthouse (98) suivi par un autre ticket n'est pas un défaut clavier et n'a pas été retraité ici.

### Commentaires

| N° | Constat | Preuve / étapes | Gravité | Correctif minimal |
|---|---|---|---|---|
| (Q-1) | **Corrigé le 10/12/2026.** Même défaut que la File : zone d'ajout d'image inatteignable | Détecteur : `label.media-drop.small « Ajouter une image … » cursor=pointer`. | bloquant | Voir Q-1. |

Sinon : 34 arrêts ; segments « À valider / Envoyés / Écartés » : Entrée et Espace fonctionnent, mais le focus est perdu (KB-2). `<summary>` de campagne : Entrée ouvre, Espace referme.

### Réponses reçues

Aucun constat propre à la vue : 25 arrêts, ordre cohérent, aucun piège, segments fonctionnels (focus perdu après activation, KB-2).

### Réponses LinkedIn

Aucun constat propre à la vue : 40 arrêts, ordre cohérent, aucun piège, segments « Répondre / Commenter » et « À traiter / Traités / Rejetés » fonctionnels (focus perdu après activation, KB-2).

### Reddit

Aucun constat propre à la vue : 24 arrêts ; `<summary>` « Sources de ce compte » : Entrée ouvre, Espace referme ; segments « Fils à traiter / Brouillons / Publiées » fonctionnels (focus perdu après activation, KB-2).

### Veille

Aucun constat propre à la vue : 33 arrêts, ordre cohérent, aucun piège. Segments (« Compte / Recherche », « À trier / Gardés / … ») : Entrée et Espace fonctionnent, le focus est conservé.

### Performances

| N° | Constat | Preuve / étapes | Gravité | Correctif minimal |
|---|---|---|---|---|
| P-1 | **[Corrigé le 26/12/2026, voir plus bas]** Sur mobile (390 px), deux conteneurs de tableaux (`div.card`) deviennent défilants et Chrome les met dans l'ordre de tabulation (2 arrêts de plus que les éléments interactifs : 21 atteints pour 19 focalisables) ; ils n'ont ni rôle ni nom | `#/published` à 390 px : arrêts 7 et 8 = `div.card « Type de post … »` et `div.card « Origine … »`. L'indicateur de focus est présent. À 1280 px : pas de tel arrêt. | mineur | Donner à ces conteneurs `role="region"` et un `aria-label` (« Performances par type de post », etc.). |

### Contrôle

Aucun constat : 19 arrêts, ordre cohérent, aucun piège. Le titre `<h1>` est dynamique (« 2 points demandent votre attention »).

### Réglages

| N° | Constat | Preuve / étapes | Gravité | Correctif minimal |
|---|---|---|---|---|
| S-1 | **[Corrigé le 26/12/2026, voir plus bas]** Le champ `#lt` (règle de voix « Ex. : jamais de question rhétorique en accroche ») n'a pour nom accessible que son `placeholder` (aucun `aria-label` ni `<label>`) | Réglages : contrôle des noms sur les 64 éléments : un seul sans nom hors `placeholder`, `<input id="lt" placeholder="Ex. : jamais de question rhétorique en accroche">`. | mineur | Ajouter `aria-label="Nouvelle règle de voix"`. |

Sinon : 64 arrêts, aucun piège ; les interrupteurs répondent à Espace (vérifié sur « Appliquer d'office les règles proposées », retiré depuis : coché → décoché, focus conservé).

### Assistant de bienvenue

Parcouru au clavier jusqu'à « Ouvrir mon studio », avec le mode Simulation et des valeurs fictives (aucun cookie ni jeton saisi). Éléments focalisables par étape : 1 (Commencer) ; 10 (choix de l'IA) ; 8 (compte X : 3 méthodes, lien x.com, 2 champs, Connecter, Retour) ; 6 (Simulation : handle) ; 10 (voix) ; 8 (rythme) ; 7 (veille) ; 4 (premier post). Chaque arrêt a un anneau de 2 px. Ordre cohérent, aucun piège.

| N° | Constat | Preuve / étapes | Gravité | Correctif minimal |
|---|---|---|---|---|
| W-1 | Le bouton de relance de la détection de l'IA (étape 2, `data-act="ob-redetect"`) est une icône sans nom accessible | Étape 2 : `<button class="btn ghost sm" data-act="ob-redetect"><svg …></svg></button>` ; arbre d'accessibilité de Chrome : `{ role: "button", name: "" }`. Lighthouse ne l'a pas signalé (la section « Limites » indique que les états secondaires ne sont pas couverts). | gênant (WCAG 4.1.2, 2.4.6) | Corrigé (11/12/2026) : `aria-label="Relancer la détection de l'IA"` et `title` identique, icône en `aria-hidden="true"` (`web/app.js:1667`). Arbre d'accessibilité mesuré sur `main` puis sur la branche : `name: ""` → `name: "Relancer la détection de l'IA"`. |

Et KB-2 : le focus retombait sur `<body>` à chaque changement d'étape (corrigé le 11/12/2026, voir « KB-2 corrigé »).

## Q-1 corrigé (10/12/2026)

Correctif (suit la première proposition de Q-1) : dans `tweetCard` (`web/app.js`), l'`<input type="file">` passe de `class="hidden"` à `class="sr-only"` ; `web/app.css` ajoute `.sr-only` (masquage visuel accessible : `position:absolute; 1 px; clip; opacity:0`, l'input reste focalisable), `position:relative` sur `.media-drop` (l'input masqué reste dans la zone) et `.media-drop:focus-within{outline:2px solid var(--a1);outline-offset:2px}`. Aucun style en ligne ajouté (`style="` : 99 lignes / 119 attributs dans `web/app.js`, avant comme après). `--a1` est défini dans `brand.css` (sombre `#c7f586`, clair `#286a48`), comme l'indicateur `:focus-visible` global.

Preuve, parcours Tab dans Chrome headless (script indépendant hors dépôt, données fictives, aucun fichier envoyé), binaire `main` (avant) contre binaire de la branche (après) :

| Vue / thème | Avant : arrêts, input fichier atteint | Après : arrêts, input fichier atteint | Après : outline, contraste | Espace / Entrée |
|---|---|---|---|---|
| File, sombre | 78, 0 | 83, 5 (1er au Tab n° 21) | 2 px `#c7f586`, 10,73 : 1 | clic natif déclenché / déclenché |
| File, clair | 78, 0 | 83, 5 (1er au Tab n° 21) | 2 px `#286a48`, 5,72 : 1 | idem |
| Commentaires, sombre | 36, 0 | 37, 1 (Tab n° 24) | 2 px `#c7f586`, 10,73 : 1 | idem |
| Commentaires, clair | 36, 0 | 37, 1 (Tab n° 24) | 2 px `#286a48`, 5,72 : 1 | idem |

- Contraste : couleur de l'outline contre le fond réel du parent, composité (seuil 3 : 1).
- Ordre de tabulation : la liste des arrêts après correction, une fois retirés les arrêts de l'input fichier, est identique à la liste avant (4 couples vue / thème).
- Le sélecteur de fichier lui-même ne s'ouvre pas en mode headless ; la preuve est l'événement `click` natif (`isTrusted`) reçu par l'input sur Espace et sur Entrée, ce que Chrome relie à l'ouverture du sélecteur dans un navigateur normal.
- Rejeu `scripts/csp-rejeu.js` main contre branche : captures pleine page identiques (34 paires, 0 différente, consoles vides) ; `style=""` du DOM et violations de la CSP stricte inchangées (le compteur fluctue de ±1 d'un rejeu à l'autre sur les deux binaires, y compris `main` ; 3 rejeux de `queue` : 1 → 1) ; console 0 / 0.
- Lighthouse accessibilité : 100 sur `#/queue` et `#/comments`, comme avant.

## Constat hors périmètre clavier

| N° | Constat | Preuve / étapes | Gravité | Correctif minimal |
|---|---|---|---|---|
| HP-1 | **`toast()` lève `TypeError: Illegal invocation`** : `holdTimer` (`web/toast.js`) appelle `timers.set(...)` avec `this` = l'objet `timers`, ce qui est interdit pour `setTimeout`. Effets observés : un second toast rouge « Illegal invocation » apparaît après chaque action réussie ; les toasts ne disparaissent jamais (1 toast encore présent 7 s après un toast de 6 s) ; dans `run()` (`web/app.js`), `toast()` lève avant `refresh()`, donc l'état et l'écran ne sont pas rafraîchis après une action réussie. Les tests unitaires de `toast.js` passent parce qu'ils injectent de faux minuteurs. Introduit avec #58 | Ouvrir l'application, console : `toast("t")` → exception « Illegal invocation », 1 toast reste après 7 s. Ou Calendrier : focus sur un post planifié, Flèche droite → toasts « Reprogrammé… » et « Illegal invocation ». Chrome for Testing 159. | **bloquant pour l'interface** (hors accessibilité) ; transmis au product owner à part | Passer des fonctions fléchées à `holdTimer` : `{ set: (f, ms) => setTimeout(f, ms), clear: t => clearTimeout(t) }`, et ajouter un test avec les minuteurs réels. |

## Rejouer un parcours

1. `go build -o /tmp/xg ./` (Go 1.26.11) ; `node scripts/csp-rejeu.js --write-fixture /tmp/xg-home` ; `XGROWTH_HOME=/tmp/xg-home /tmp/xg serve --addr 127.0.0.1:18777 --no-auth --no-scheduler` ; ouvrir `http://127.0.0.1:18777/#/<vue>` dans Chrome ; arrêter le serveur ensuite. (Mobile : fenêtre de 390 px de large.)
2. Cliquer dans la page hors d'un contrôle (ou recharger), puis appuyer sur Tab et noter chaque arrêt ; compter les arrêts jusqu'à la sortie de la page ; refaire avec Maj+Tab.
3. Pour un arrêt donné, vérifier l'indicateur depuis la console : `getComputedStyle(document.activeElement)` → `outlineStyle`, `outlineWidth`, `outlineColor` (à comparer avec le même élément une fois le focus passé au suivant).
4. Q-1 : File → `document.querySelector("input[type=file]")` : `getComputedStyle(...).display` = `none` ; Tab jusqu'à la fin de la première carte : la zone « Ajouter une image » n'est jamais atteinte.
5. KB-2 (avant correctif) : Accueil → Tab jusqu’au lien « À valider », Entrée : `document.activeElement` = `<body>` ; après correctif : le `<h1>` « À valider ».
6. W-1 : réglage `onboarded: false` dans les données fictives (`data.json`), recharger, Entrée sur « Commencer », inspecter le bouton d'icône de l'étape 2 (volet Accessibilité de DevTools : nom vide).

## Ce qui n'a pas été mesuré

Lecteur d'écran (annonces, ordre de lecture, noms des liens de navigation) ; Firefox et Safari ; zoom 200 % et texte agrandi ; mode contraste forcé ; clavier virtuel mobile ; états d'erreur et listes longues ; les autres filtres des segments (Envoyés, Écartés, Traités, Rejetés, etc.) à la touche Tab ; nom des deux `<nav>` (aucun `aria-label` ; une seule est affichée à la fois sur bureau, le comportement à 900 px et en dessous n'a pas été examiné) .

## KB-1 corrigé (11/12/2026)

Correctif : `web/app.js` (`render()`) ajoute au tout début de la page le lien `<a class="skip" href="#/<vue courante>" data-skip>Aller au contenu</a>` (depuis le 29/12/2026 dans son propre repère `<nav aria-label="Accès rapide">`, juste avant `.app` ; avant, en première position de `.app`) et pose `tabindex="-1"` sur `#view`. Un `href="#view"` changerait `location.hash` et le routeur (qui lit le hash) afficherait la vue « view », donc inexistante (Accueil par défaut) : le gestionnaire de clic existant intercepte `[data-skip]`, fait `preventDefault()` puis `#view.focus()`. Le `href` (la route courante) n'est qu'un repli inoffensif. `web/app.css` : `.skip` (fixe en haut à gauche, fond `--panel`, texte `--ink`), masqué hors focus par un découpage (`clip`/`clip-path`, 1 px) et non par un décalage hors écran (une capture pleine page le montrait), visible à `:focus` ; `#view:focus{outline:none}` (conteneur non interactif, focalisé par programme). L'indicateur du lien est le `:focus-visible` global (`outline:2px solid var(--a1)`, `brand.css:41`). Règle `brand.css` par élément : `a{color}` et `a:hover{color:var(--ink)}` (`brand.css:39-40`) : `.skip` pose sa propre couleur (0,1,0) et reste lisible au survol ; aucune règle `brand.css` sur `.app > a`, `#view` ni `.skip`. Aucun `style="` ajouté (`web/app.js` : 88 lignes / 104 attributs, avant comme après).

Preuve (Chrome headless, vraies touches, script hors dépôt, données fictives, bureau 1280 px, avant = `main`, après = branche) :

| Vue / thème | 1er Tab avant | 1er Tab après | Indicateur / page | Texte / fond du lien | Entrée | Tab suivant | Reste de l'ordre |
|---|---|---|---|---|---|---|---|
| Accueil, clair | sélecteur de compte | « Aller au contenu », visible | 5,90 : 1 | 15,91 : 1 | `activeElement` = `#view`, hash `#/home` inchangé | « Créer avec l'IA » (1er élément de la vue) | identique (27 → 28 arrêts) |
| Accueil, sombre | idem | idem | 15,31 : 1 | 15,88 : 1 | idem | idem | identique |
| File, clair / sombre | idem | idem | 5,90 / 15,31 : 1 | 15,91 / 15,88 : 1 | `#view`, hash `#/queue` inchangé | sélecteur « Toutes les lignes » | identique (81 → 82) |
| Réponses LinkedIn, clair / sombre | idem | idem | 5,90 / 15,31 : 1 | 15,91 / 15,88 : 1 | `#view`, hash `#/replies` inchangé | sélecteur de compte de la vue | identique (40 → 41) |

Seuil 3 : 1 respecté. `document.querySelector(".skip")` n'est plus `null`. `scripts/csp-rejeu.js` (`main` contre branche) : 36 paires, 0 différente, console 0/0. Lighthouse accessibilité (mobile) : File 100, Accueil 100, Commentaires 100. `go vet` et `go test ./...` OK. KB-2 (perte du focus au re-rendu) n'était pas traité à ce stade : après Entrée, un re-rendu ramenait encore le focus sur `<body>` (corrigé ensuite, voir « KB-2 corrigé »).

## KB-2 corrigé (11/12/2026)

Correctif : `web/app.js` — `render()` et `wizard.render()` (qui remplacent tout `#root`) prennent avant le rendu une empreinte de l'élément focalisé (`focusSnap` : `id`, sinon balise + attributs `data-act` / `data-f` / `data-id` / `href`… et rang parmi les éléments équivalents), puis la restaurent après (`focusRestore`, `focus({preventScroll:true})`). Sur changement de route, le focus va au `<h1>` de la vue (`tabindex="-1"`). Jamais de restauration sur `textarea` ni `input` de saisie (curseur et sélection intacts) ; si l'élément a disparu, le focus va sur `#view` (ou le `<h1>` de l'assistant). `web/app.css` : une règle, `h1:focus{outline:none}` (le `<h1>` n'est pas un contrôle ; `brand.css` pose `:focus-visible{outline}` en (0,1,0), `h1:focus` en (0,1,1) l'emporte).

Assistant, complément (même jour) : le premier correctif ne couvrait pas cinq actions. Elles passent par `run(btn, …)`, qui désactive le bouton : le focus retombe sur `<body>` avant `wizard.render()` (ou `render()`), donc `focusSnap()` renvoie `null` et rien n'était restauré. Les cinq (rejouées sur `main` `59cdf23`, Chrome headless, vraies touches, 127.0.0.1, données fictives, mode Simulation ; l'état « avant » est celui du code : `run()` désactive le bouton focalisé, voir `web/app.js`, `run`, `wizard.next`, `wizard.actions["ob-redetect"]`) : étape 1 → 2 (`wizard.next`, `run` à l'étape 1), étape 5 → 6 (`run` à l'étape 5, « Continuer » / « Passer »), sortie vers l'application (`wizard.finish`), sortie de l'ajout de compte depuis Réglages (étape 5 avec `addOnly`, puis `render()` de Réglages), et le bouton-icône de relance de la détection de l'IA (`ob-redetect`, bouton-icône sans texte, nom accessible « Relancer la détection de l'IA » depuis le 11/12/2026 : `web/app.js:1667` ; il re-rend l'étape 1 sur place, `web/app.js:1780`). Le libellé « Détecter à nouveau » n'est pas le sien : c'est celui de `ai-refresh` dans Réglages (`web/app.js:1099`, handler `web/app.js:1413`). Trois autres actions partagent la même forme (`ob-test`, `ob-connect`, `ob-gen` : `run()` puis `wizard.render()`), donc le correctif ne s'applique que si l'appel réussit : dans `run()`, si l'appel échoue, l'erreur est relancée par le `catch` (`throw e`, `web/app.js:161`) avant que `wizard.render()` ne s'exécute (`web/app.js:1781-1786`, `1788-1795`, `1804-1809`) ; le focus reste alors sur `<body>`. Le succès de ces trois actions n'a pas pu être observé (aucune IA configurée ni cookie dans les données fictives) : **non mesuré**. Correctif (6 lignes, `web/app.js`) : `wizard.render()` place le focus sur le `<h1>` de l'étape quand l'assistant était déjà affiché, que l'empreinte est nulle et que le focus est sur `<body>` (jamais si le focus est dans un champ de saisie) ; `render()` traite l'assistant affiché comme un changement de vue (`lastRoute` est encore indéfini à la sortie), donc le focus va au `<h1>` de la vue d'arrivée.

Parcours complet rejoué (Chrome headless, vraies touches : focus puis Entrée ; données vierges, `onboarded=false`, « Continuer » activable ; clair et sombre ; variantes « Continuer » et « Passer » / « Continuer sans tester »). `document.activeElement` après chaque transition, avant (tête précédente) → après :

| Transition | Avant | Après |
|---|---|---|
| 0 → 1 « Commencer » | `button` Continuer | `button` Continuer |
| 1 → 2 « Continuer » / « Continuer sans tester » | **`body`** | `h1` « Connectez votre compte X » |
| 2, choix « Simulation » | `button` du choix | `button` du choix |
| 2 → 3 « Continuer » | `button` Continuer | `button` Continuer |
| 3 → 2 « Retour » | `button` Retour | `button` Retour |
| 3 → 4, 4 → 5 « Continuer » | `button` Continuer | `button` Continuer |
| 5 → 6 « Continuer » / « Passer » | **`body`** | `h1` « Votre premier post en direct » |
| 5 → Réglages « Créer le compte » (ajout de compte, `addOnly`) | **`body`** | `h1` « Réglages » (mesuré sur `main`) |
| 1, bouton-icône de relance de la détection (`ob-redetect`, sans texte, `web/app.js:1667`) | **`body`** | `h1` « Quelle IA écrit pour vous ? » (mesuré sur `main`) |
| 6 → application « Ouvrir mon studio » (`#/home`) | **`body`** | `h1` de l'accueil |
| Annulation (ajout de compte depuis Réglages, étape 2) | `div#view` | `h1` « Réglages » |

Après : 0 occurrence de `body` sur les 4 parcours (clair / sombre × deux variantes). Avant : `body` sur les 3 premières transitions en gras, dans les 4 parcours ; les deux dernières (ajout de compte, bouton-icône de relance `ob-redetect`) n'ont été rejouées qu'une fois, thème par défaut, sur `main` seulement. Console 0 erreur / 0 avertissement. Sondage > 30 s (focus sur un lien de navigation : conservé ; sans focus : `body` non volé) et Entrée sur un lien de navigation (`h1` « À valider ») inchangés. Limite notée alors, levée le 24/12/2026 (voir plus bas) : toute autre action qui passait par `run()` sur le bouton focalisé perdait le focus.

**Restait ouvert le 11/12/2026, corrigé le 24/12/2026 (voir plus bas).** Les boutons qui passent par `run(btn, …)` hors assistant renvoient encore le focus sur `<body>`. Mesuré sur `main` `59cdf23` : Réglages, focus puis Entrée sur « Détecter à nouveau » (`data-act="ai-refresh"`, `web/app.js`) → `document.activeElement` = `body`. À traiter dans une PR à part (restaurer l'empreinte de `focusSnap()` prise avant `run()`). Autre cas ouvert : l'échec d'un appel `run()` de l'assistant (`ob-test`, `ob-connect`, `ob-gen`, `ob-redetect`) laisse le focus sur `<body>` : le bouton, désactivé pendant l'appel, perd le focus (qui retombe sur `<body>`) ; l'erreur est relancée (`web/app.js:161`), puis le `finally` de `run()` réactive le bouton sans le refocaliser (`web/app.js:162`, le focus reste sur `<body>`) et `wizard.render()` n'est jamais atteint ; mesuré par Xena le 11/12/2026 sur `main` `366dfdc` (échec simulé : réponse 500) : `ob-redetect` et `ob-test` → `document.activeElement` = `body` ; en cas de succès : `h1` « Quelle IA écrit pour vous ? ». `ob-connect` et `ob-gen` restent **non mesurés**.

Sondage d'arrière-plan (`setInterval`, ~25 s) : même défaut de fond, corrigé par le même mécanisme et non en sautant le rendu. Choix : on garde le re-rendu (l'état serveur change : compteurs, statuts) et on restaure l'élément équivalent, sans déplacer le focus vers le `<h1>` (réservé au changement de route) et sans le prendre si le focus n'était pas dans l'application (`activeElement` = `body` reste `body`). Ne pas re-rendre « quand rien n'a changé » demanderait de comparer l'état ; plus de code et plus risqué.

Preuve (Chrome headless, vraies touches, données fictives, avant = `main`, après = branche ; clair et sombre identiques) :

| Parcours | Avant | Après |
|---|---|---|
| Accueil → Tab jusqu'à « À valider », Entrée | `body` | `h1` « À valider » |
| Commentaires, segment « Envoyés », Entrée | `body` | `button` « Envoyés (1) » |
| Réponses reçues, segment « Répondu », Espace | `body` | `button` « Répondu (0) » |
| Réponses LinkedIn, segment « Traités », Entrée | `body` | `button` « Traités (1) » |
| Reddit, segment « Brouillons », Espace | `body` | `button` « Brouillons (1) » |
| Sélecteur de compte, flèche bas | `body` | `select#ctx-acc` |
| Assistant : ouverture / choix de méthode (Entrée) | `body` | `h1` de l'étape / `button` du choix |
| Sondage > 30 s, focus sur un lien de navigation | `body` | même lien |
| Sondage > 30 s, focus sur un bouton de la vue | `body` | même bouton |
| Sondage > 30 s, focus sur `#view` | `body` | `#view` |
| Sondage > 30 s, aucun focus dans l'application | `body` | `body` (non volé) |

Chaque cas du sondage a été observé avec un re-rendu réel de `#root` (compteur de mutations ≥ 1). `scripts/csp-rejeu.js` (`main` contre branche) : 36 paires, 0 différente, console 0/0. Lighthouse accessibilité : Accueil, File, Commentaires 100. `go vet` et `go test ./...` OK.

## Focus pendant une action, assistant et messages (24/12/2026)

- **Focus gardé pendant une action.** `run()` ne désactive plus le bouton : il pose `aria-disabled="true"` et `aria-busy="true"`, garde son nom et refuse un second appui. Le bouton garde donc le focus pendant l'attente, après un échec, et après le re-rendu (empreinte prise avant l'appel, transmise à `render()`). Si l'utilisateur est parti ailleurs entre-temps, son focus n'est pas déplacé. Le bouton en attente est atténué, mais son anneau de focus reste à 3:1 au moins (`scripts/contrast.js`).
- **Assistant.** Le `<h1>` reçoit le focus à **chaque** changement d'étape, à l'aller comme au retour : dans le tableau de KB-2, les lignes 0 → 1, 2 → 3, 3 → 2, 3 → 4 et 4 → 5 donnent désormais `h1` au lieu du bouton. Un choix fait dans une étape garde le focus sur ce choix. Une étape ne part qu'une fois : tant qu'elle n'est pas finie, « Continuer », « Passer », « Retour » et la liste des cibles sont sans effet.
- **Suppression d'une ligne** (type de post, douleur) : le focus va à la ligne suivante, sinon à la précédente, sinon au bouton d'ajout.
- **KB-3 corrigé.** Chaque message a un bouton « Fermer la notification », atteint par Tab. Échap ferme le dernier message ; si le menu mobile est ouvert, il se ferme d'abord et le message à l'appui suivant. Les erreurs restent jusqu'à leur fermeture, trois au plus (la plus ancienne laisse sa place), et un message identique remplace le précédent au lieu de s'empiler. Après fermeture, le focus va au message voisin, sinon à l'élément de départ, sinon à la vue.

Tests : `web/focus.test.js` exécute ces parcours dans un petit DOM (`scripts/minidom.js`), sans navigateur ni lecteur d'écran.

## Champs, annonces et zones qui défilent (26/12/2026)

Mesuré dans un navigateur à 375 et 1366 px, sur les données fictives de `scripts/csp-rejeu.js`, avec en plus des règles, un journal et des mesures absentes injectés dans la page. Aucun lecteur d'écran réel n'a été utilisé.

- **P-1 corrigé.** Chaque zone qui défile porte `role="region"` et un nom : « Calendrier de la semaine », « Comparaison : … », « Historique des publications », « Règles apprises », « Règles refusées ou retirées », « Journal ». Elle a `tabindex="0"` seulement si elle déborde, mesuré après l'affichage, au changement de taille de la fenêtre et à l'ouverture d'une section repliée. Une zone qui a le focus le garde, même si elle cesse de déborder.

  | Zone | Arrêt à 375 px | Arrêt à 1366 px |
  |---|---|---|
  | Calendrier de la semaine | oui | non |
  | Comparaison : Type de post, Origine | oui | non |
  | Comparaison : Longueur, Visuel | non | non |
  | Historique des publications | oui | non |
  | Règles apprises | oui | oui (déborde de 5 px avec ces règles) |
  | Journal (30 lignes) | oui | oui |

- **S-1 corrigé.** `#lt` a un libellé visible, « Nouvelle leçon ». Les listes et champs nommés par un seul `aria-label` dans Créer, À valider, Veille, Reddit et Réponses LinkedIn ont aussi un libellé visible. Les filtres (compte affiché, période, ligne éditoriale) gardent leur `aria-label`.
- **Erreurs de saisie.** Le message s'écrit sous le champ (`role="alert"`, `aria-describedby`, `aria-invalid`), qui prend le focus. Il part à la frappe. Après une mise à jour automatique, il est reposé sans être annoncé et sans prendre le focus.
- **Messages.** Deux zones présentes dès le chargement : `#toasts-polite` et `#toasts-assertive`. Les doublons, le plafond de trois erreurs et le focus portent sur les deux ensemble ; Échap ferme toujours le message le plus récent.
- **Annonces sans message affiché** (`#sr-status`) : résultat d'une aide LinkedIn, réussite d'un test de l'IA, passage de la limite de caractères. Toujours après un geste, jamais à l'affichage d'un écran ni pendant une mise à jour automatique.

Tests : `web/fields.test.js`, `web/screens.test.js` et `web/focus.test.js`, tous lancés par `make test`.

## Ordre des posts, choix annoncés et écrans d'entrée (26/12/2026)

Mesuré dans un navigateur à 375 et 1366 px, en clair et en sombre, sur des données fictives (deux comptes X dont les posts alternent), avec de vraies touches pour Monter, le changement de jour, Échap et la note dépliée. Aucun lecteur d'écran réel n'a été utilisé.

- **H-1 et K-1 corrigés.** L'accueil et la file du Calendrier ont les mêmes boutons « Monter » et « Descendre ». Le post change de place avec son voisin du même compte parmi les posts affichés : les heures se redistribuent compte par compte, et l'échange avec un post d'un autre compte ne changeait rien. Les boutons s'éteignent au bout de la file de chaque compte. Leur nom dit quel post ils déplacent. `.ev` et `.qrow` ne sont plus des arrêts de tabulation, et les flèches du clavier n'y agissent plus : les boutons font la même chose.
- **Focus.** Après un déplacement, le focus reste sur le même bouton du même post. Si ce bouton vient de s'éteindre (première ou dernière place), il va à l'autre bouton de la ligne. Si le changement de jour fait sortir le post de la semaine affichée, il va à la ligne du post dans la file, juste dessous. Après « Abandonner la retouche », il va à la carte du post. Un focus parti ailleurs pendant la requête n'est pas repris. Un second clic pendant la requête, ou moins d'une demi-seconde après, est ignoré.
- **Message.** Une réussite ne s'affiche que si une heure a changé, au bouton comme au glisser-déposer. Sinon « Rien n'a changé » est annoncé dans la zone polie, sans message à l'écran.
- **Choix et panneaux.** Les cartes à choisir et les barres de filtres sont des groupes nommés, dont les boutons portent `aria-pressed`. « Choisir l'heure », « Modifier » et « Créer une campagne » portent `aria-expanded` et `aria-controls`. L'état est écrit au rendu : l'observateur posé sur toute la page est retiré.
- **Écrans d'entrée.** Installation, connexion et « Studio injoignable » ont un titre de page, un `<h1>` et un `<main>`. L'assistant aussi, avec « Étape X sur N : nom » écrit au-dessus du titre et relié à lui par `aria-describedby` ; les barres de couleur sont ignorées par les lecteurs d'écran. Aucun niveau de titre n'est sauté.
- **Mise à jour automatique.** Performances garde ses derniers chiffres pendant la demande suivante : un lien de l'Historique garde le focus, et les tableaux comme la semaine du Calendrier gardent leur défilement. Une note « Retouche non enregistrée » dépliée le reste, et son `<summary>` reste dans la tabulation.
- **Version de l'IA et frappe gardée.** Quand une frappe est gardée pendant une « Réécriture », le message est annoncé (zone polie) et la carte porte un bouton « Voir la version de l'IA » (`aria-expanded`, `aria-controls`), juste après le champ dans la tabulation. « Remplacer ma frappe » demande une confirmation, puis le focus va à la carte du post.

Tests : `web/states.test.js`, `web/moves.test.js`, `web/entry.test.js`, `web/scroll.test.js` et `web/kept.test.js`.

## Actualiser, cartes du Calendrier et refus sous le champ (29/12/2026)

- **« Actualiser l'écran »** (`manual-refresh`). Un bouton dans l'en-tête du menu du bureau, donc un arrêt de tabulation de plus avant le contenu, et un autre dans le menu « Plus » du téléphone. Le focus reste sur le bouton, et « Écran à jour » est annoncé dans la zone polie, seulement après une réussite. Le résultat d'une aide LinkedIn reste sous son post.
- **« Lire la suite »** (`ev-toggle`). Le bouton porte `aria-expanded` et `aria-controls`, et son nom dit de quel post il s'agit. Il est `hidden`, donc hors tabulation, quand le texte tient dans la carte ; la mesure est refaite au redimensionnement. Une carte ouverte le reste après une mise à jour, et le focus reste sur son bouton.
- **Refus du serveur.** Dans la Veille et à la connexion, un refus qui porte sur la valeur envoyée s'écrit sous son champ, sans message volant en plus. Le champ prend le focus seulement si celui-ci est encore sur le bouton, sur ce champ ou nulle part. Tout autre échec (réponse perdue, rechargement, essais épuisés) reste un message, et le champ n'est pas marqué.
- **Noms.** Un champ qui a un libellé visible n'a plus d'`aria-label` : le libellé est son nom.

Tests : `web/a11y.test.js`, `web/refresh.test.js`, `web/moves.test.js`, `web/adds.test.js` et `web/forms.test.js`.
