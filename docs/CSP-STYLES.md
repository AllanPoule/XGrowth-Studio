# Retirer `'unsafe-inline'` de `style-src` : inventaire des styles en ligne

Inventaire du 10/12/2026, sur `main` à `6bf2ade`. Document d'inventaire seul : aucun changement de `web/app.js`, `web/app.css` ni `server.go`, la CSP reste inchangée.

Contexte : `server.go` pose `style-src 'self' 'unsafe-inline'`. C'est le dernier écart CSP relevé par l'audit. Tant que des attributs `style="…"` existent dans le HTML produit par `web/app.js`, on ne peut pas retirer `'unsafe-inline'`.

## 1. Total relevé

| Commande | Résultat |
|---|---|
| `grep -c 'style="' web/app.js` | **162** (lignes contenant au moins un `style="`) |
| `grep -o 'style="' web/app.js \| wc -l` | 186 (occurrences : 24 lignes en portent plusieurs) |

Le chiffre de référence est 162 lignes (la commande `grep -c` compte des lignes) ; 186 est le nombre réel d'attributs à migrer. Autres sources : `web/index.html` 0 attribut et 0 balise `<style>` ; `web/toast.js` et `web/tz.js` 0 ; aucun `style='…'` ni `style=` sans guillemets dans `app.js`.

## 2. Statiques et dynamiques

| Type | Occurrences | Remarque |
|---|---|---|
| Statique (valeur littérale) | 185 | 65 valeurs distinctes après normalisation des espaces |
| Dynamique (`${…}` dans la valeur) | **1** | `app.js:914`, `style="background:${st.bg}"` (logo d'un fournisseur d'IA dans `providerCards`) |

Le seul style dynamique n'est pas vraiment calculé : `st.bg` vient de la table constante `PROVIDER_STYLE` (`app.js:107-111`, un dégradé par fournisseur, 4 entrées). Il passe donc en classes : `.logo.p-claude-code`, `.logo.p-codex`, etc. (le dégradé va dans `app.css`). Il n'y a ni largeur de barre ni couleur calculée par état en attribut : ces rendus passent déjà par des classes (`pill ok`, `pill warn`, etc.) ou par du SVG.

## 3. Motifs statiques (par valeur, regroupés par famille)

Familles (occurrences, valeurs distinctes) :

| Famille | Occ. | Valeurs et occurrences |
|---|---|---|
| Marge haute seule (`margin-top:N`) | 85 | 8px ×16, 12px ×11, 0 ×9, 14px ×9, 18px ×8, 10px ×8, 6px ×6, 20px ×6, 16px ×5, 4px ×3, 22px ×3, -6px ×1 |
| Largeur auto / flex dans un champ | 31 | `width:auto` ×11, `flex:1;width:auto` ×6, `flex:1` ×3, `flex:1;min-width:0` ×1, variantes `flex:1;width:auto;min-width:160/180/200px` ×3, `min-width:0` ×1, `width:100%` ×2, `width:1%;white-space:nowrap` ×1 |
| Marges composées (`margin:…`) | 26 | `margin:0` ×5, `margin:18px 0 12px` ×4, `margin:6px 0 0 18px` ×3, `margin:8px 0` ×3, `margin:6px 0 0` ×2, `margin:8px 0 0` ×1, `margin:10px 0 0` ×1, `margin:-4px 0 12px` ×1, `margin:0 0 12px` ×1, `margin-top:0`/`margin-bottom` ×4 (`12px`, `6px`, `0`), `margin-top:6px;white-space:pre-wrap` ×1, `margin-top:14px;gap:18px` ×1, `margin-top:8px;flex-wrap:wrap` ×1 |
| Taille d'icône / vignette | 16 | `width:14px;height:14px;vertical-align:-2px` ×3, `width:12px;height:12px` ×3, `width:13px;height:13px;vertical-align:-2px` ×1, `width:12px;height:12px;vertical-align:-1px` ×1, `width:14px;height:14px;color:var(--ok)` ×1, `width:100%;height:140px` ×1, `max-width:160px;max-height:160px;border-radius:8px;object-fit:cover` ×1, largeurs fixes 150px ×2, 70px ×3, 90px ×1, 80px ×1, 60px ×1 |
| Texte / mise en forme | 11 | `white-space:pre-wrap` ×3, `white-space:nowrap` ×3, `color:var(--bad)` ×3, `color:var(--muted);margin-left:4px` ×1 (+ variante soulignée ×1) |
| Affichage | 6 | `display:block` ×3, `display:none` ×1 (équivalent de la classe `.hidden` existante, `app.css:21`), `display:flex;align-items:center;gap:6px` ×1, `align-items:flex-start;gap:12px` ×1 |
| Cartes de dépôt / défilement | 6 | `padding:6px 8px;overflow-x:auto` ×2, `padding:6px 8px;max-height:320px;overflow:auto` ×1, `justify-content:center;padding-bottom:22px` ×1, `text-align:center;margin-top:16px` ×1, `text-decoration:none;color:inherit;display:block` ×1 |
| Bordures d'état | 2 | `border-color:var(--warn)` ×1, `border-color:var(--bad)` ×1 (classes `.card.warn`/`.card.bad`) |
| Zone de dépôt de fichier | 1 | `display:block;margin-top:8px;padding:12px;border:2px dashed var(--line,#888);border-radius:8px;text-align:center;cursor:pointer` |
| Dynamique | 1 | voir §2 |

Total : 185 statiques + 1 dynamique = 186 occurrences. Les effectifs des familles sont comptés à la main et peuvent différer de 1 ou 2 du total ; le total de référence est celui du §1.

Conséquence : environ 10 classes utilitaires (`.mt-4/6/8/10/12/14/16/18/20/22`, `.mt-0`, `.w-auto`, `.grow`, `.ico-12/14`, `.nowrap`, `.prewrap`, `.bad`) remplacent à elles seules environ 70 % des occurrences. Le reste est de l'ordre de 25 classes à nom sémantique, spécifiques à un écran. Les classes utilitaires s'ajoutent à `app.css` par un bloc séparé et préfixé, sans toucher aux règles existantes.

## 4. Ce qui ne peut pas passer en classe sans traitement

| Cas | Traitement |
|---|---|
| `el.style.x = …` posé par JavaScript | **Autorisé** par la CSP (CSSOM), contrairement à l'attribut. Seul usage actuel : `autosize(ta)` (`app.js:1523`, hauteur du champ d'édition, valeur calculée à l'exécution). Il n'y a rien à migrer. |
| Valeur calculée à l'exécution | Une seule (§2) et elle se ramène à une table finie : classes par fournisseur. Si un futur besoin est vraiment continu (largeur de barre en %), poser `el.style.width` en JS après insertion, ou une variable CSS posée en JS (`el.style.setProperty("--w", …)`) lue par une classe. |
| `setAttribute("style", …)` ou `style=` dans un `innerHTML` | **Bloqué** une fois `'unsafe-inline'` retiré (c'est la cible). Aucun `setAttribute("style"` aujourd'hui. |
| Styles dans le SVG des icônes (`I.*`) | Aucun attribut `style` ; l'apparence passe par les attributs de présentation SVG (`stroke`, `fill`), qui ne sont pas concernés par `style-src`. |
| Test à ajouter à la fin | `security_headers_test.go` ne contient aucune assertion sur `style-src` aujourd'hui : l'étape finale en ajoute une (absence de `'unsafe-inline'`). |

Risque de régression non visible par les tests : un attribut oublié ne casse rien en test (Go) ; en navigateur, le style disparaît silencieusement et la console signale un refus CSP. Chaque lot se vérifie donc dans un navigateur réel (console sans erreur CSP, comparaison visuelle clair et sombre) et pas seulement par `go test`.

## 5. Découpage proposé en lots

Une vue par lot, chacune dans une PR légère (relecture + tests, Lighthouse accessibilité inchangé à 100). Les lignes sont celles de `app.js` ; les estimations « touchées » sont les lignes de `app.js` modifiées, plus environ 10 à 30 lignes de CSS ajoutées à `app.css`. Le rattachement à une vue se fait par plage de lignes ; les plages sont approximatives (le script de comptage rattache par fonction, et `dropMedia`/`wizard` s'y chevauchent).

| Lot | Contenu | Lignes touchées (occ.) | CSS ajouté |
|---|---|---|---|
| 0 (inclus dans le lot 1) — **bloc créé** (fin de `app.css`, 7 règles utiles à `vInbox` ; le reste vient avec chaque lot) | Création du bloc de classes utilitaires et de `.p-<fournisseur>` | 0 dans `app.js` | ~40 lignes |
| 1 | `vInbox` (`app.js:1908-1934`) — **fait** (10/12/2026) | 9 (9) | utilitaires du lot 0 (7 règles) |
| 2 | `vComments` + `vReplies` (`1886-1972`, hors `vInbox`) — **fait** (10/12/2026) | 13 (13) | 9 classes (`.mt-0/10/12/18`, `.m-0`, `.my-seg`, `.w-auto`, `.w-150`, `.txt-bad`) |
| 3 | Cartes partagées : `tweetCard`, `historyHTML`, `mediaBox`, `liTools` (`374-506`) — **fait** (10/12/2026) | 25 (27) | 13 règles (`svg.ico-*`, `.media-*`, `.fx-1*`, `.tw-why.blk`…) |
| 4 | `vControl` + `vHome` (`519-578`) — **fait** (10/12/2026) | 8 (9) | 5 règles (`.my-8`, `.mt-4`, `.mt-8-b0`, `.card.bd-bad`, `a.a-block`, cette dernière retirée le 29/12/2026) |
| 5 | `vQueue`, `vCompose`, `ideaBank` (`715-764`) — **fait** (10/12/2026) | 8 (9) | 0 (classes des lots 2 et 3 réutilisées) |
| 6 | `vWatch` + `vPublished` (`796-908`) — **fait** (10/12/2026) | 11 (15) | 7 règles (`.minw-180`, `a.rm-x`, `.m-hint`, `.card.tbl-wrap`, `.chart-bars`, `.nowrap`) |
| 7 | `vSettings` + `providerCards` + `rulesBlock`, `feedbackList` (`932-942`, `1016-1081`, `1091-1135` après recompte) — **fait** (11/12/2026) ; inclut le seul style dynamique (logo fournisseur, 4 classes `.p-*`) | 29 (36) | 12 règles (4 `.p-*`, `.m-10-b0`, `.m-6-b0`, `.mt-14`, `.mt-22`, `.w-90`, `.w-1pc`, `.lbl-flex`, `.card.log-box`) |
| 8 | `accountForm`, `linkedinAccountForm`, `readAccountForm`, `sourcesBox`, `sourcesCommon` (`1140-1510`) — **fait** (11/12/2026) | 20 (23) | 4 règles (`.mt-16`, `.mt-20`, `label.l.l-m0`, `.row.g-18`) |
| 9 | Assistant (`wizard`, `1625-1790`) et restitution du test d'IA (`aiTestResult`) — **fait** (11/12/2026) | 12 (15) | 4 règles (`.mb-6`, `svg.ico-14-ok`, `a.x-muted`) |
| 10 | Reddit : `redditItemCard`, `redditDraftCard`, `vReddit` (`1824-1912`) — **fait** (11/12/2026) | 9 (9) | 3 règles (`.mb-0`, `.minw-160`, `.minw-200`) |
| 11 | Entrée et coque : `liBanner`, `authShell`, `renderSetup`, `renderLogin`, `accountSelect`, sélecteurs de type et de ligne, indice de la file, `typesEditor`, gabarits `li-hooks` / `li-humanize` / `li-audit`, `campaignForm` — **fait** (11/12/2026) | 18 (21) | 5 règles (`.authbox .brand.brand-auth`, `.card.bd-warn`, `.ta-c`, `.w-100`, `.mt-n6`) |
| 12 (final) — **fait** (11/12/2026) | Retirer `'unsafe-inline'` de `server.go`, test d'en-tête | 1 + test | 0 |

Les plages des lots 1 à 11 couvrent l'essentiel des 162 lignes (la somme des estimations ci-dessus en donne ~156, l'écart venant de lignes isolées hors plage, à rattacher au lot voisin au moment du lot) ; vérification de chaque lot : `grep -c 'style="'` sur la plage descend à 0, et le total de `app.js` décroît d'autant.

Chaque lot est LÉGER au sens où il touche une vue et reste sous environ 40 lignes d'`app.js` (le lot 7, le plus gros, en compte 30). Les lots 3 et 7 sont les plus larges : si la relecture les juge trop gros, les scinder en deux.

## 6. Taille du chantier

**M** : 12 PR de 1 à 2 h chacune, environ 162 lignes de `app.js` modifiées au total et 150 à 200 lignes de CSS ajoutées. Pas L : aucune logique n'est modifiée, aucun style n'est vraiment dynamique, et le risque tient à l'oubli d'un attribut, que la vérification en navigateur couvre. Le lot 12 ne doit être fait qu'une fois `grep -c 'style="' web/app.js` à 0 **et** un contrôle en navigateur de chaque vue.

## 7. Décision attendue

Décision attendue de Louis sur le lot 1 :

- **A (recommandé)** : lot 1 = `vInbox` avec création du bloc utilitaire (lot 0). Une vue, 9 lignes touchées, et les classes servent ensuite à tous les autres lots.
- **B** : lot 1 = une vue sans classes partagées (`vCalendar`, 1 ligne), pour valider d'abord le principe ; les utilitaires viennent au lot 2.

Décision de Louis : **A**, le 10/12/2026 (lot 1 = `vInbox`, avec création du bloc utilitaire).

## 8. Avancement

| Lot | État | `grep -c 'style="' web/app.js` | Reste |
|---|---|---|---|
| 1 `vInbox` | fait (10/12/2026) | 162 → 153 (0 sur la plage de `vInbox`) | 153 lignes, lots 2 à 12 |
| 2 `vComments` + `vReplies` | fait (10/12/2026) | 153 → 140 (0 sur les lignes 1886-1972) | 140 lignes, lots 3 à 12 |
| 3 cartes partagées | fait (10/12/2026) | 140 → 115 (0 sur les lignes 374-510 ; 27 attributs retirés) | 115 lignes, lots 4 à 12 |
| 4 `vControl` + `vHome` | fait (10/12/2026) | 115 → 107 lignes, 137 → 128 attributs (0 sur les lignes 519-582 ; 8 lignes, 9 attributs retirés) | 107 lignes (128 attributs), lots 5 à 12 |
| 5 `vQueue` + `vCompose` + `ideaBank` | fait (10/12/2026) | 107 → 99 lignes, 128 → 119 attributs (0 sur les lignes 715-764 ; 8 lignes, 9 attributs retirés) | 99 lignes (119 attributs), lots 6 à 12 |
| 6 `vWatch` + `vPublished` | fait (10/12/2026) | 99 → 88 lignes, 119 → 104 attributs (0 sur les lignes 796-908 ; 11 lignes, 15 attributs retirés) | 88 lignes (104 attributs), lots 7 à 12 |
| 7 `vSettings` + `providerCards` + `rulesBlock` + `feedbackList` | fait (11/12/2026) | 88 → 59 lignes, 104 → 68 attributs (0 sur les 4 fonctions ; 29 lignes, 36 attributs retirés) | 59 lignes (68 attributs), lots 8 à 12 |
| 8 formulaires de comptes (`accountForm`, `linkedinAccountForm`, `sourcesBox`, `sourcesCommon`) | fait (11/12/2026) | 59 → 39 lignes, 68 → 45 attributs (0 dans le périmètre ; 20 lignes, 23 attributs retirés) | 39 lignes (45 attributs), lots 9 à 12 |
| 9 assistant (`wizard`) + `aiTestResult` | fait (11/12/2026) | 39 → 27 lignes, 45 → 30 attributs (0 dans le périmètre ; 12 lignes, 15 attributs retirés) | 27 lignes (30 attributs), lots 10 à 12 |
| 10 Reddit (`redditItemCard`, `redditDraftCard`, `vReddit`) | fait (11/12/2026) | 27 → 18 lignes, 30 → 21 attributs (0 dans les 3 fonctions ; 9 lignes, 9 attributs retirés) | 18 lignes (21 attributs), lots 11 et 12 |
| 11 entrée, coque, sélecteurs, gabarits `li-*`, campagne | fait (11/12/2026) | 18 → 0 lignes, 21 → 0 attributs (18 lignes, 21 attributs retirés) | 0 ligne, 0 attribut ; reste le lot 12 |
| 12 `server.go` + test d'en-tête | fait (11/12/2026) | 0 → 0 | **plan 12/12 terminé** : `style-src 'self'` sans `'unsafe-inline'` |

Deux décomptes, à ne pas confondre (valeurs sur `main` après le lot 7 ; après le lot 8 : 39 et 45 ; après le lot 9 : 27 et 30 ; après le lot 10 : 18 et 21 ; après le lot 11 : 0 et 0) :

| Commande | Ce qu'elle compte | Valeur |
|---|---|---|
| `grep -c 'style="' web/app.js` | lignes contenant au moins un `style="` | 59 (39 après le lot 8, 27 après le lot 9, 18 après le lot 10, 0 après le lot 11) |
| `grep -o 'style="' web/app.js \| wc -l` | attributs `style="` | 68 (45 après le lot 8, 30 après le lot 9, 21 après le lot 10, 0 après le lot 11) |

Les colonnes « lignes (attributs) » du §5 suivent cette règle ; le total de départ était 162 lignes (186 attributs).

Décision de Louis (10/12/2026) : lots un par un, chacun en PR légère ; le lot 4 est `vControl` + `vHome`, sans modifier `scripts/csp-rejeu.js`.

Remarques du lot 1 :

- `brand.css` est chargé après `app.css` : à égalité de spécificité, il l'emporte. `brand.css` pose `.tw-text{margin-top:10px}`, donc l'utilitaire du texte de la réponse est écrit `.tw-text.my-8` (deux classes) ; sinon la carte gagnait 2 px par réponse. À vérifier aux lots suivants pour toute classe utilitaire posée sur un élément qui a déjà une règle dans `brand.css`.
- `flex-wrap:wrap` en ligne sur la ligne des réglages est supprimé sans classe : `.row` le fournit déjà (`app.css:55`).
- La CSP de `server.go` est inchangée dans ce lot.

Remarques du lot 2 :

- Règle de contrôle : pour chaque élément touché, `grep` de `web/brand.css` (chargé après `app.css`) sur l'élément et sa classe avant de choisir la spécificité. Résultat : `brand.css` ne pose aucune marge ni largeur sur `select`, `textarea`, `input`, `h3`, `.row`, `.seg`, `.small`, `.muted` (il ne redéfinit que `padding`, `min-height`, `font-size`, `border` des champs, `padding`/`background` de `.seg`). `app.css` pose `input,textarea,select{width:100%}` (élément, spécificité 0,0,1) et `h3{margin:0 0 4px}` : une classe seule (0,1,0) l'emporte, comme le style en ligne. Aucune classe de ce lot n'a donc besoin de la double classe du lot 1.
- `.my-seg` (`margin:18px 0 12px`) se pose sur `.seg` : `.seg` n'a aucune marge dans `app.css` ni `brand.css`.
- `.txt-bad` plutôt que `.bad` : `.bad` existe déjà en composé (`.pill.bad`, `.card.bad`) et une classe nue risquerait de colorer d'autres éléments.
- Les 3 lignes restantes à `style="` autour de `app.js:1996-1998` (formulaire de campagne) ne font pas partie de ces deux vues : elles relèvent du lot 11.

Remarques du lot 3 :

- Règle `brand.css` vérifiée par `grep` pour chaque élément touché : `.tw-why` y pose `background`, `border-radius`, `padding` et `.tw-why svg{color}` seulement (jamais `display`, `width` ni `height`) ; aucune règle sur `ul`, `details`, `summary`, `.row` (hors `.head:not(.home-head) .row` en mobile, étranger aux cartes), `.mt-*`, `.w-auto`, `.hidden`. `img` : seule `.mark img`, étrangère. `white-space:pre-wrap` n'apparaît que sur `.ic-text`, hors périmètre.
- Spécificité : `.tw-why svg{width:15px;height:15px}` (0,1,1, `app.css`) l'emportait sur une classe seule : les icônes passent en `svg.ico-12`, `svg.ico-12-va1`, `svg.ico-13-va2`, `svg.ico-14-va2` (0,1,1, placées après) ; `.tw-why{display:flex}` est battu par `.tw-why.blk` (0,2,0) ; `.row.media-row` (0,2,0) pour l'alignement du bloc visuel. `.fx-1` plutôt que `.grow` : `.side .grow` existe déjà dans les deux feuilles.
- `style="display:none"` du champ fichier devient la classe existante `.hidden` (`display:none!important`), même effet. `var(--line,#888)` de la zone de dépôt est repris à l'identique (aucune couleur en dur nouvelle).
- Rejeu versionné : `scripts/csp-rejeu.js` (usage en tête du fichier) remplace le script provisoire des lots 1 et 2. Données fictives intégrées, 14 états en clair et sombre (accueil, À valider avec historiques et visuels ouverts, calendrier, performances, Commentaires, Réponses LinkedIn), CSP stricte `style-src 'self'` forcée par interception sans toucher `server.go`.

Remarques du lot 4 :

- Décompte : 9 attributs `style="` sur 8 lignes de `app.js:519-582` (530, 531, 534, 536 ×2, 537, 542, 569, 573). Total `app.js` 115 → 107 lignes, 137 → 128 attributs, 0 sur la plage. Tous les `esc()` des deux vues sont conservés (seuls des attributs `style` et des `class` changent).
- Règle `brand.css`, par élément : `div.card` (`border-color`) : `brand.css:128` pose `border-color:var(--line)` sur `.card,.tweet,.kpi…` (0,1,0, chargé après) donc `.card.bd-bad{border-color:var(--bad)}` (0,2,0). `p` (marges `.my-8`, `.mt-4`, `.mt-8-b0`, `.mt-8` existant) : aucune règle `p` ni `.small`/`.muted` de marge dans `brand.css` (seul `.composer .bar > .small` en mobile, étranger) ; `app.css` ne pose que `.head p` (étranger). `.grid2` (`.mt-4`) : `brand.css` ne pose que `gap` et, en mobile, `grid-template-columns` : aucune marge. `a[data-drag]` (`a.a-block`) : `a{color}` (`brand.css:39`, 0,0,1), `a:hover{color}` (`brand.css:40`, 0,1,1) et `a:hover{text-decoration:underline}` (`app.css:18`, 0,1,1) battraient une classe seule : la règle est écrite `a.a-block,a.a-block:hover` (0,2,0 / 0,2,1) pour garder `color:inherit` et l'absence de soulignement au survol, comme le style en ligne. Règle retirée le 29/12/2026 avec le lien : la carte est un `div.draft-drag`, et `.draft-drag+.draft-drag` espace les cartes.
- `.mt-8-b0` (`margin:8px 0 0`) : un `margin-top` seul laisserait la marge basse par défaut du `<p>` ; le style d'origine la mettait à 0.
- Rejeu : `scripts/csp-rejeu.js` couvre déjà l'accueil mais pas le Contrôle (ni de données de contrôle dans ses données fictives) ; le script n'est pas modifié dans ce lot, le Contrôle est rejoué avec une copie hors dépôt (publications incertaines et en retard, compte en pause, LinkedIn non connecté). Ajout de ces états au script : à décider avec Hugo, hors périmètre du lot.

Remarques du lot 5 :

- Décompte : 9 attributs `style="` sur 8 lignes de `app.js:715-764` (719, 740, 744 ×2, 751, 755, 757, 759, 762). Total `app.js` 107 → 99 lignes, 128 → 119 attributs, 0 sur la plage. Tous les `esc()` sont conservés.
- Aucune règle CSS ajoutée : `.w-150`, `.fx-1`, `.w-auto`, `.mt-8`, `.mt-10`, `.mt-12` et `.m-0` existent déjà (lots 2 et 3).
- Règle `brand.css`, par élément : `input`/`select` (`.w-150`, `.w-auto`, `.fx-1 w-auto`) : `brand.css:159` ne redéfinit que `background`, `border-color`, `border-radius`, `padding`, `font-size`, `min-height`, jamais `width` ni `flex` ; `app.css:75` pose `input,textarea,select{width:100%}` (0,0,1), battu par une classe (0,1,0). `label.small.muted` (`.fx-1`) et `b` (`.fx-1`) : aucune règle dans `brand.css`. `.row` (`.mt-8`, `.mt-10`) : seule `.head:not(.home-head) .row` en mobile, étrangère. `p.small.muted` (`.m-0`) : aucune marge dans `brand.css`. `details.tune` (`.mt-12`) : `app.css:255` ne pose ni marge haute ni largeur ; `.idea .small{margin-top:4px}` (0,2,0) vise d'autres éléments.
- `scripts/csp-rejeu.js` : ce que le script versionné couvre et ne couvre pas. Sa fixture fictive rend l'accueil avec des tuiles figées (`.qtile.fixed` : post validé, réponse de campagne planifiée, post LinkedIn à publier à la main), la file, le calendrier, les performances, les commentaires et les réponses, la banque d'idées peuplée sur Créer (idées proposées, retenue, rédigée ; l'idée écartée est masquée par l'interface) et le Contrôle avec données (envoi incertain, publication en retard, retard à publier à la main, compte en pause, boucles « jamais passé »). Restent non rendus : les connexions à renouveler (état d'expiration des identifiants, dépendant du backend), les boucles du planificateur en alerte (`stale`), un compte dont le backend n'expose pas d'expiration, et tout état qui exige une saisie ou un survol. Une branche hors de cette liste doit être rejouée par le relecteur avec sa propre fixture.

Remarques du lot 7 :

- Plage recomptée sur `main` (fd2993f) : la plage « 909-1114 » du plan était périmée. Les 4 fonctions sont `providerCards` (932-942), `feedbackList` (1016-1031), `rulesBlock` (1033-1081) et `vSettings` (1091-1135) : 29 lignes, 36 attributs `style="`, tous retirés. Total `app.js` 88 → 59 lignes, 104 → 68 attributs. Tous les `esc()` sont conservés (4 + 28 + 9 = 41 avant et après ; recompté le 11/12 : `awk 'NR>=a&&NR<=b' app.js | grep -o 'esc(' | wc -l` sur chacune des 4 plages, à la tête du lot 7 et à son parent ; 42 aujourd'hui sur `main`, car le lot 8 a ajouté `esc()` sur `data-p` de `providerCards`, 4 → 5). Hors lot : la ligne 1001 (`typesEditor`, un `style="margin-top:8px"`) ne fait partie d'aucune de ces 4 fonctions, elle reste pour un lot suivant.
- Style dynamique : `PROVIDER_STYLE` porte désormais une classe (`c: "p-claude-code"` etc., table FERMÉE) au lieu de `bg`, et le logo s'écrit `<div class="logo ${st.c || ""}">`. Aucune donnée n'entre dans un nom de classe ; un fournisseur hors table n'a pas de classe (même rendu qu'avant : `background:undefined` était invalide, donc aucun fond). Les 4 dégradés sont repris à l'identique dans `.p-claude-code`, `.p-codex`, `.p-gemini`, `.p-anthropic` (`app.css`).
- Classes réutilisées : `.mt-0`, `.mt-8`, `.mt-10`, `.mt-12`, `.mt-18`, `.m-0`, `.my-8`, `.w-auto`, `.w-70`, `.fx-1`, `.nowrap`. Nouvelles (bloc « lot 7 » en fin d'`app.css`) : `.p-*` ×4, `.m-10-b0`, `.m-6-b0`, `.mt-14`, `.mt-22`, `.w-90`, `.w-1pc`, `.lbl-flex`, `.card.log-box`.
- Règle `brand.css`, par élément : `.pcard .logo` (`brand.css:219`) ne pose que `border-radius`, jamais de fond : `.p-*` (0,1,0) n'a pas de concurrent. `.card` (`my-8`, `log-box`) : `brand.css:131` pose `padding:22px` (0,1,0), battu par `.card.log-box` (0,2,0) ; aucune marge sur `.card` (la règle `.card+.card` ne concerne pas ces cartes, précédées d'un `p`/`h3`). `h3` (`.mt-22`, `.mt-18`) : `brand.css:102` ne règle ni marge ni largeur ; `app.css:49` `h3{margin:0 0 4px}` (0,0,1) garde la marge basse. `table`, `td` (`.w-90`, `.w-1pc`, `.nowrap`, `.mt-12`) : `brand.css:211/213` ne touchent ni `width` ni `white-space` ni marge. `input`/`select` (`.w-70`, `.w-auto`, `.fx-1`) : `brand.css:159` ne redéfinit pas `width`/`flex` ; `app.css:75` `width:100%` (0,0,1) est battu. `label` (`.lbl-flex`) : seule `label.l` existe dans `brand.css:166`, étrangère (le label n'a pas la classe `l`). `.row`, `.grid`, `details.tune`, `p.small.muted` : aucune marge dans `brand.css` (`.grid,.grid2…{gap}` seulement).
- `scripts/csp-rejeu.js` : seul `STATES` change, ajout de l'état `settings` (Réglages). Limite : les données fictives n'ont ni retour, ni règle, ni entrée de journal : seules les branches VIDES de la liste des retours, des règles apprises (« Aucune règle apprise pour l'instant. ») et du journal sont rendues par le script versionné ; les fournisseurs sont ceux détectés sur la machine. Les branches peuplées sont rejouées avec une copie hors dépôt du script (fixture enrichie), et le repli « fournisseur hors table » n'est pas rendu (le serveur ne renvoie que les 4 fournisseurs de la table).

Remarques du lot 8 :

- Décompte : 23 attributs `style="` sur 20 lignes retirés (`accountForm`, `linkedinAccountForm`, `sourcesBox`, `sourcesCommon`, plus les deux `<span style="color:var(--bad)">` de `loadSources`, devenus `.txt-bad`). Total `app.js` 59 → 39 lignes, 68 → 45 attributs, 0 dans le périmètre. `readAccountForm` n'émet pas de HTML (vérifié). Les gabarits LinkedIn des actions `li-humanize` / `li-audit` (`app.js:~1315-1328`) sont des cartes de post, pas le formulaire de compte : hors lot, ils restent à rattacher à un lot voisin. `esc(` : 302 → 305 (+1 sur `data-p` de `providerCards`, +1 sur `<option value>` des fournisseurs de `accountForm`, +1 sur `data-primary`).
- Classes réutilisées : `.mt-0`, `.mt-12`, `.mt-14`, `.mt-18`, `.txt-bad`. Nouvelles (bloc « lot 8 » en fin d'`app.css`) : `.mt-16`, `.mt-20`, `label.l.l-m0`, `.row.g-18`.
- Règle `brand.css`, par élément : `brand.css` pose `label.l{margin-top:17px}` (0,1,1) : le `margin:0` du libellé « Voix » devient `label.l.l-m0` (0,2,1). `.row{gap}` (0,1,0) est battu par `.row.g-18` (0,2,0). `h3`, `label.toggle`, `details.tune`, `p.small.muted` : marges seules, aucune règle concurrente plus spécifique. Contrôlé par comparaison de `getComputedStyle` et de rectangles, pas seulement par lecture.
- Échappement : `<option value="${p.id}">` (fournisseur d'IA du compte) et `data-primary="${w.id}"` étaient bruts ; un id de fournisseur simulé `x" data-evil="1" class="pwn" onmouseover=…` produisait 2 attributs injectés avant correction, 0 après. `esc()` appliqué aussi à `data-p` de `providerCards`.
- `scripts/csp-rejeu.js` : la fixture du compte `demo` est enrichie (sources, veille, objectifs, exemples) et l'état `compte` ajouté (clic sur « Modifier » de chaque carte de compte, puis ouverture des blocs repliables) : 2 paires (clair, sombre) comparent des formulaires de compte X et LinkedIn ouverts.

Remarques du lot 6 :

- Décompte : 15 attributs `style="` sur 11 lignes de `app.js:796-908` (811, 813 ×2, 814, 815, 816, 835, 869, 885, 898, 903, 904 ×2). Total `app.js` 99 → 88 lignes, 119 → 104 attributs, 0 sur la plage. Tous les `esc()` sont conservés (seuls les attributs `style` changent).
- Classes réutilisées : `.fx-1`, `.w-auto`, `.mt-12`, `.my-seg`, `.mb-12`, `svg.ico-12`. Nouvelles (bloc « lot 6 » en fin d'`app.css`) : `.minw-180`, `a.rm-x`, `.m-hint`, `.card.tbl-wrap`, `.chart-bars`, `.nowrap`.
- Règle `brand.css`, par élément : `input`/`select` : `brand.css:159` ne redéfinit ni `width`, ni `flex`, ni `min-width` ; `.w-auto` (0,1,0) bat `input,select{width:100%}` (0,0,1). `a.rm-x` : `brand.css:40` pose `a:hover{color:var(--ink)}` (0,1,1) et `app.css:18` `a{text-decoration:none}` : `a.rm-x,a.rm-x:hover` (0,2,1 au survol) garde la couleur atténuée et le soulignement de l'attribut d'origine. `.card.tbl-wrap` : `brand.css:131` `.card{padding:22px}` et `brand.css:308` (mobile) `.card{padding:17px}` sont à (0,1,0) : (0,2,0) l'emporte, y compris sous `@media`. `td` : `brand.css:213` ne touche pas `white-space`. `.chart-bars` : aucune règle `svg` générique dans `.card`. `.m-hint` : le `<p>` n'est pas dans `.head`, donc `.head p` (`brand.css:100`) ne s'applique pas. `.row`, `.chips`, `.seg` : aucune règle de marge dans `brand.css`.
- `scripts/csp-rejeu.js` : seul le tableau `STATES` change, ajout de l'état `watch` (Veille). `published` y était déjà. Limite : les données fictives n'ont ni cible de veille ni élément (`items: []`, `watch: []`) : seule la branche VIDE de la Veille est rendue (pas de puces ✕, pas de cartes d'éléments, pas de suggestion IA) ; la table Historique de Performances est rendue (une publication), pas le graphique « Vues des derniers posts » (il faut au moins 2 publications) ni les autres périodes. Ces branches sont rejouées par le relecteur avec un script indépendant.

Remarques du lot 9 :

- Décompte : 15 attributs `style="` sur 12 lignes retirés (10 lignes, 12 attributs dans `wizard` : champ Modèle, cartes de méthode, `#obx`, notice et bouton des cookies, icône du profil, rythmes, champ « Handle ou requête », puces de veille et leur ✕, `#obd` ; 2 lignes, 3 attributs dans `aiTestResult`). Total `app.js` 39 → 27 lignes, 45 → 30 attributs. `grep -c 'esc(' web/app.js` : 217 avant et après (aucune valeur nouvelle à échapper ; modèle, nom et handle du profil X, cible suivie, handle étaient déjà sous `esc()`).
- `aiTestResult` (restitution du test d'IA) est émis dans l'assistant (étape 1, `#obt`) ET dans Réglages (`app.js:1416`, `#ai-out`) : le gabarit est converti une fois pour les deux appelants.
- Classes réutilisées : `.mt-10`, `.mt-12`, `.mt-14`, `.mt-16`, `.mt-18`, `.fx-1`, `.w-auto`, `.m-6-b0`, `svg.ico-12`. Nouvelles (bloc « lot 9 » en fin d'`app.css`) : `.mb-6`, `svg.ico-14-ok`, `a.x-muted` (+ `:hover`). `a.rm-x` n'est pas réutilisée : elle impose un soulignement permanent (variante du lot 6), alors que le ✕ de l'assistant n'est souligné qu'au survol.
- Règle `brand.css`, par élément : `.notice`, `.chips`, `.row`, `.profile`, `.sample`, `.tw-err`, `.pcard p` : aucune marge, largeur ni `flex` dans `brand.css` ; les classes de marge (0,1,0, après `.tw-err` dans `app.css`) suffisent. `input` : `brand.css:159` ne pose ni `width` ni `flex` (`.fx-1.w-auto` bat `input{width:100%}`). `a:hover{color:var(--ink)}` (`brand.css:40`, 0,1,1) : `a.x-muted:hover` (0,2,1) garde la couleur atténuée comme l'attribut d'origine.
- `scripts/csp-rejeu.js` : `STATES` reçoit un 5e champ (scripts évalués dans la page) et 11 états « assistant » (étape 1 sans test, test réussi, test en erreur ; étape 2 en session X sans profil, avec profil, API officielle, simulation ; étapes 3, 4, 5 avec deux cibles, 6 avec un brouillon) : 22 paires (clair, sombre), 2 par état. Contrôle ajouté : modèle, profil, handle et cible suivie piégés (guillemets, chevrons, `onerror`, `onfocus`) sur les étapes 1, 2, 5 et 6 : 0 élément et 0 attribut injectés. Limites : les états sont posés par `wizard.start()` puis des valeurs fictives dans `wizard.w` (pas de clics sur les boutons : « Connecter », « Tester cette IA » appellent des API réelles) ; le test d'IA est donc simulé.

Remarques du lot 10 :

- Décompte : 9 attributs `style="` sur 9 lignes retirés (`redditItemCard` : corps du fil ; `redditDraftCard` : icône d'avertissement, texte publié, ligne des liens, champ du lien de réponse ; `vReddit` : sélecteur Compte, champ du fil, `.hint`, `#rdf`). Total `app.js` 27 → 18 lignes, 30 → 21 attributs, 0 dans les 3 fonctions. Les 18 lignes restantes relèvent du lot 11 (`accountSelect`, `typesEditor`, `liBanner`/`authShell`/`renderSetup`, `campaignForm`) et des gabarits `li-humanize`/`li-audit`.
- Classes réutilisées : `.mt-6`, `.pre-wrap`, `svg.ico-14-va2`, `.fx-1`, `.w-auto`, `.my-seg`. Nouvelles (bloc « lot 10 » en fin d'`app.css`) : `.mb-0`, `.minw-160`, `.minw-200`. Aucun nom de classe n'est construit à partir d'une donnée.
- Règle `brand.css`, par élément : `input`/`select` (`brand.css:159`) ne pose ni `width`, ni `flex`, ni `min-width` : `.w-auto` (0,1,0) bat `input,select{width:100%}` (0,0,1). `.hint` n'a aucune règle dans `brand.css` ; `.mb-0` suit `.hint{margin-top:5px}` et ne touche que la marge basse. `.seg` (`brand.css:167`) ne règle que padding, rayon et fond : `.my-seg` ne concurrence rien. `.tw-text` : `brand.css:195` pose `margin-top:10px`, sans `white-space` (`.pre-wrap` redondant avec `app.css:124`, gardé par fidélité à l'attribut d'origine). `svg.ico-14-va2` (0,1,1) vient après `.tw-why svg` (0,1,1) dans `app.css`.
- Échappement : `data-id`, `data-edit` et `data-rurl` portaient l'identifiant du serveur sans `esc()` (3 + 5 occurrences dans les 3 fonctions). `esc()` appliqué partout : `grep -c 'esc(' web/app.js` 217 → 224. Aucune valeur nouvelle n'est interpolée brute. Test d'adresse piégée (identifiant, texte, sub, auteur, lien du fil et de la réponse, avertissement, motif avec guillemets, chevrons, `onerror`, `onfocus`) : sur `main`, 2 (fils), 7 (brouillons) et 1 (publiées) éléments ou attributs injectés ; sur la tête, 0, 0, 0.
- `scripts/csp-rejeu.js` : la fixture reçoit 5 éléments Reddit (dont un fil sans corps ni auteur, un gardé, un ignoré et un déjà rédigé, non listés) et 2 brouillons de plus (r/daddit sans réchauffement ; publié avec lien du fil et lien de la réponse). `STATES` reçoit 3 états : `reddit-fils`, `reddit-brouillons`, `reddit-publiees` (2 paires chacun, clair et sombre : 6 paires en tout). Rejeu complet (lancé en deux moitiés) : 68 paires, 0 différente. Limite : les 2 attributs `style` restants de l'état `reddit-brouillons` sont la hauteur posée en JS sur les zones de texte (identique sur `main`).
- Console : `assistant-2-agentx` affiche 2 messages sur `main` comme sur la tête (appel réseau de l'assistant, hors lot) ; tous les états Reddit sont à 0/0.

Remarques du lot 11 (dernier lot de conversion) :

- Décompte : 21 attributs `style="` sur 18 lignes retirés ; `grep -c 'style="' web/app.js` = 0 et `grep -o 'style="' web/app.js | wc -l` = 0. Avant → après, ligne de `main` (69676f3) : 212 `liBanner` (`border-color:var(--warn)` → `.card.bd-warn`) ; 281 `authShell` (marque centrée, `padding-bottom:22px` → `.brand.brand-auth`) ; 283 (pied centré, marge 16 → `.ta-c .mt-16`) ; 291 et 303 `renderSetup` / `renderLogin` (marge 18 → `.mt-18`, bouton pleine largeur → `.w-100`, 2 attributs par ligne) ; 536 `accountSelect` (`.w-auto`) ; 703 sélecteur de type (`.w-auto`, la classe `hidden` reste un littéral de deux valeurs fermées) ; 735 filtre de ligne (`.w-auto`) ; 808 indice de la file (`margin-top:-6px` → `.mt-n6`) ; 1001 `typesEditor` (`.mt-8`) ; 1307 `li-hooks` (`.mt-4` et `.fx-1`, 2 attributs) ; 1314, 1315, 1316 `li-humanize` (`.pre-wrap`, `.tics` déjà existante, `.mt-6`) ; 1328 `li-audit` (`.tics`) ; 2023, 2024, 2025 `campaignForm` (`.mt-18`, `.mt-10`, `.mt-16`). `grep -n 'style=' web/app.css` : 1 occurrence, le commentaire d'en-tête du bloc d'utilitaires (« remplacent les attributs style="…" en ligne »), pas une déclaration.
- Classes réutilisées : `.mt-4`, `.mt-6`, `.mt-8`, `.mt-10`, `.mt-16`, `.mt-18`, `.w-auto`, `.fx-1`, `.pre-wrap`, `.tics`. Nouvelles (bloc « lot 11 » en fin d'`app.css`) : `.authbox .brand.brand-auth`, `.card.bd-warn`, `.ta-c`, `.w-100`, `.mt-n6`. Aucune valeur n'entre dans un nom de classe.
- Règle `brand.css`, par élément : `brand.css:228` pose `.authbox .brand{padding-bottom:27px}` (0,2,0), l'attribut d'origine imposait 22px : `.authbox .brand.brand-auth` (0,3,0). `brand.css:128` pose `border-color:var(--line)` sur `.card` (0,1,0) : `.card.bd-warn` (0,2,0). `.hint` n'a pas de règle dans `brand.css` ; `.mt-n6` (0,1,0) suit `.hint{margin-top:5px}` d'`app.css`. `input`/`select` : `brand.css:159` ne pose pas `width`, `.w-auto` bat `input,select{width:100%}`. Boutons, `p`, `h3`, `ul.small`, `.sample`, `.row` : aucune marge ni largeur concurrente. Contrôlé par comparaison de `getComputedStyle` et de rectangles de tous les éléments, pas seulement par lecture.
- Échappement : `grep -c 'esc(' web/app.js` 224 → 226. `esc()` ajouté sur `data-id` de `li-hook-apply` et `li-humanize-apply`, et sur `data-camp`, `camp-del`, `camp-save` de `campaignForm` (identifiants jusque-là bruts). Contrôle d'adresse piégée ajouté au script (campagne, douleurs, types, bannière LinkedIn, accroches, version, suggestions) : sur `main` 3 éléments ou attributs injectés, sur la tête 0. Le paramètre `empty` de `typesEditor` reste du HTML de gabarit fourni par l'appelant (textes fixes ou un nombre), jamais une donnée.
- `scripts/csp-rejeu.js` : 19 états ajoutés, 2 paires chacun (clair, sombre), soit 38 paires. Écran d'entrée (`entree-connexion`, `entree-creation`) : le serveur de rejeu tourne en `--no-auth`, les écrans sont rendus par appel direct de `renderLogin()` / `renderSetup()`, pas par un vrai 401. `li-bandeau-deconnecte`, `-expire`, `-expire-bientot` (3 paires de la bannière, état posé dans `S.linkedin`). `campagne-ouverte` (formulaire avec une douleur) et `campagne-nouvelle` (formulaire vide). `types-reglages`, `types-compte`, `types-reglages-remplis` (types communs peuplés), `compose-types-remplis` et `compose-types-vides` (sélecteur de type visible / `hidden`). `queue-filtre-ligne` et `calendar-filtre-ligne` (filtre de ligne ; l'indice de la file est rendu par `queue` et `calendar` existants, la file ayant des posts planifiés). `li-accroches`, `li-humanizer`, `li-audit`, `li-humanizer-sans-changement`, `li-audit-sans-suggestion` : `api()` simulée dans la page puis clic réel sur le bouton. Les fixtures n'ont aucun type de post : le rendu « liste vide » est celui des états par défaut.
- Limites : les écrans d'entrée sont rendus mais pas atteints par la vraie authentification ; la console y affiche 1 message identique sur `main` et la tête (avertissement « Chrome verbose » sur un formulaire de mot de passe sans champ identifiant), seul état à console non nulle. Les 2 attributs `style` du DOM restants sur les états à zones de texte ouvertes sont la hauteur posée en JS (identique sur `main`).

## 9. Lot 12 (fait, NON LÉGER)

Fait : `'unsafe-inline'` est retiré de `style-src` dans `server.go` (ligne du gestionnaire `GET /`, une ligne modifiée ; ni nonce, ni `style-src-attr`, ni `style-src-elem`, autres directives et ordre identiques). Le test d'en-tête (`security_headers_test.go`) lit `Content-Security-Policy` sur `/`, `/app.js`, `/app.css` et `/brand.css`, exige `style-src 'self';` et refuse `unsafe-inline` ; un second test vérifie que la CSP des médias (`default-src 'none'; sandbox`, `server.go`, gestionnaire `GET /api/posts/{id}/media-file`) reste inchangée.

Retour arrière : remettre `'unsafe-inline'` dans `style-src` (`server.go`, une ligne : `style-src 'self' 'unsafe-inline'`), adapter le test d'en-tête, puis `xgrowth-deploy`.

Portée de la CSP : elle n'est posée que par le gestionnaire statique (`GET /` : pages, scripts, feuilles, SVG, URL inconnue sans point qui renvoie `index.html`, fichier inconnu avec point qui renvoie le 404 du serveur de fichiers) et, avec sa propre valeur, par la réponse de l'aperçu de média. Les réponses des routes d'API (JSON, 401 sans session) ne portent pas de CSP : elles n'affichent rien.

Contrôles à faire pour le lot 12 :

- En-têtes : `curl -sI` sur `/`, `/app.js`, `/app.css`, `/brand.css` et une route d'API : `Content-Security-Policy` sans `'unsafe-inline'` dans `style-src`, valeur identique sur toutes les réponses du gestionnaire statique ; les routes d'API ne portent pas de CSP et l'aperçu de média garde `default-src 'none'; sandbox`.
- `go vet ./...` et `go test ./...`, dont le nouveau test d'en-tête.
- Console sans erreur ni violation CSP (`Refused to apply inline style`) sur TOUTES les vues, clair et sombre : Accueil, File, Calendrier, Publiées, Veille, Commentaires, Réponses, Créer, Contrôle, Réglages (comptes ouverts, types), assistant (6 étapes), Reddit (3 onglets), écran d'entrée (connexion et création du mot de passe, avec une vraie authentification), bannière LinkedIn, gabarits `li-*` déclenchés.
- `node scripts/csp-rejeu.js` : toutes les paires identiques, colonne « violations CSP stricte » à 0 → 0 (la CSP stricte y est déjà forcée par interception).
- Lighthouse accessibilité de chaque vue inchangé par rapport à `main`.
- Les `style` posés en JS (hauteur des zones de texte, `element.style.*`) ne sont pas bloqués par `style-src` (CSSOM) ; à vérifier qu'aucun code n'utilise `setAttribute("style", …)` ni `cssText`.

## 10. Défense en profondeur : `esc()` sur les `data-*` d'identifiants (fait, LÉGER)

- Constat : 59 attributs `data-*="${x.id}"` sur 44 lignes de `web/app.js` (`data-id`, `data-cnt`, `data-edit`, `data-media-drop`, `data-media-file`, `data-alt`, `data-line`, `data-li-out`, `data-fb`, `data-fb-cat`, `data-at`) interpolaient l'identifiant brut. Origine : `newID` du studio (`store.go`, préfixe + 5 octets hex) pour les posts, idées, retours, brouillons ; identifiants venus de X ou de Reddit (éléments de veille, réponses reçues) non maîtrisés. Aucune faille démontrée.
- Correctif : `esc()` sur ces 59 occurrences, sans double échappement ; les identifiants hex ne changent pas, donc `dataset.id` et les sélecteurs restent valides.
- Restent bruts, volontairement : clés fixes du code (`data-act`, `data-f`, `data-m`, `data-cf`, `data-pf`, `data-src`, `data-srcg`, `data-prompt`, `data-ctx`, `data-dropday`), index numériques (`data-i`, `data-n`, `data-idx`, `data-d`) et les sélecteurs `$(`[data-…="${id}"]`)` (ce sont des requêtes, pas du HTML).
- Décompte : `grep -c 'esc(' web/app.js` 226 → 264 lignes ; `grep -o 'esc(' web/app.js | wc -l` 320 → 379 occurrences.
- Test : `scripts/csp-rejeu.js` rend les vues File (`tweetCard` ×4 modes, `queueTile`), Idées, Retours, Réponses, Reddit et Veille avec des identifiants `"><img id=x src=x onerror=…>` et `" style="x`. Sur le binaire `main` : ÉCHEC (File, Retours, Veille : 1 à 15 éléments ou attributs injectés par rendu) ; sur la tête : 0.
