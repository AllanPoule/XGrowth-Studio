# Audit Lighthouse mobile du studio web

Mesure du 09/12/2026, sur `main` (94ac9c8, après #45), puis après correction.
Outil : Lighthouse 13.7.0, émulation mobile (profil par défaut : Moto G Power, throttling 4G lent), Chrome for Testing 159 headless. Page : `/` (studio local, données vides, `XGROWTH_HOME` temporaire, `--no-auth --no-scheduler`). Thème forcé par `prefers-color-scheme`. Un seul passage par mesure : la performance varie de quelques points d'un passage à l'autre.

| Thème | Catégorie | Avant | Après |
|---|---|---|---|
| Clair | Performance | 96 | 95 |
| Clair | Accessibilité | 96 | 100 |
| Clair | Bonnes pratiques | 100 | 100 |
| Sombre | Performance | 94 | 96 |
| Sombre | Accessibilité | 96 | 100 |
| Sombre | Bonnes pratiques | 100 | 100 |

## Après compression gzip

Mesure du 09/12/2026 sur `main` à `2bef26131b21efcf8ec32476b2e8c087ac081151` (après #55, gzip des fichiers statiques quand le client l'accepte). Même méthode : Lighthouse 13.7.0, mobile émulé (throttling simulé), Chrome for Testing 159 headless, `XGROWTH_HOME` temporaire, `--no-auth --no-scheduler`, thème forcé par `prefers-color-scheme`, un seul passage.

| Thème | Performance | Accessibilité | Bonnes pratiques | FCP | LCP |
|---|---|---|---|---|---|
| Clair | 100 (95 avant gzip) | 100 | 100 | 1,5 s | 1,5 s |
| Sombre | 100 (96 avant gzip) | 100 | 100 | 1,5 s | 1,5 s |

Poids total transféré : 76 KiB. Aucune baisse de Performance, l'Accessibilité reste à 100. Les valeurs « avant gzip » sont celles du tableau ci-dessus ; FCP/LCP avant gzip ≈ 2,3 s.

## Audits en échec avant correction

- `heading-order` (accessibilité, les deux thèmes) : l'écran d'accueil de l'assistant passait de `h1` à `h3` (cartes « Écrit comme vous », « Veille et tri », « Vous validez »). Corrigé : ces titres sont des `h2`, avec le même rendu (`.feat h2` dans `app.css` et `brand.css`).

Aucun audit d'accessibilité ni de bonnes pratiques n'échoue après correction.

## Performance : points restants (listés, non traités)

- FCP / LCP ≈ 1,5 s après gzip (≈ 2,3 s avant) en mobile émulé (rendu côté client : tout le HTML est construit par `app.js`).
- Minifier le JavaScript : économie estimée 6 KiB après gzip (21 KiB avant). Gain marginal, non prioritaire.
- Réduire le CSS inutilisé : plus signalé après gzip (30 KiB avant).
- Réduire le JavaScript inutilisé : 48 KiB après gzip (165 KiB avant ; `app.js` monolithique, découpage par vue possible).

## Vues avec données : file, calendrier, réglages

Mesure du 10/12/2026 sur `main` à `4b85ace` (avant) puis sur la branche de correction (après). Lighthouse 13.7.0, mobile émulé (profil par défaut, throttling simulé), Chrome for Testing 159 headless, un seul passage par mesure (la performance varie de plusieurs points d'un passage à l'autre : elle n'est pas l'objet de cette mesure). Thème sombre : la première mesure utilisait `--force-dark-mode`, qui ne bascule pas le thème du studio (voir « Vues Réponses (LinkedIn) et Reddit ») ; elle a été refaite avec `xg.theme` = `dark` (file 100, calendrier 100, réglages 96, valeurs ci-dessous inchangées) ; le thème clair est le défaut de Chrome.

Données : un `data.json` fictif et local (2 comptes en backend `dryrun`, 7 brouillons dont 1 en échec, 5 posts programmés, 1 publié, 3 contenus de veille), `XGROWTH_HOME` temporaire, `--no-auth --no-scheduler`, aucun appel réseau externe, aucun secret. Pages : `/#/queue` (À valider), `/#/calendar`, `/#/settings`.

| Vue | Thème | Accessibilité avant | Accessibilité après | Bonnes pratiques | Défauts relevés |
|---|---|---|---|---|---|
| File (À valider) | Clair / sombre | 100 / 100 | 100 / 100 | 100 / 100 | Aucun |
| Calendrier | Clair / sombre | 100 / 100 | 100 / 100 | 100 / 100 | Aucun |
| Réglages | Clair / sombre | 91 / 91 | 100 / 100 | 100 / 100 | `select-name` : le sélecteur de compte des retours (`#la`) n'avait pas de nom accessible (corrigé). `color-contrast` : 6 éléments en texte secondaire (`.small.muted`, `.pill`), contraste 2,66 à 2,79 en clair et 3,45 à 3,73 en sombre (corrigé, voir ci-dessous). |

### Contraste de `--muted` et `--bad` (Réglages)

Mesure du 10/12/2026 sur `main` à `ee384be` (avant) puis sur la branche de correction (après), même méthode que ci-dessus, `/#/settings`, thème sombre obtenu avec `--force-dark-mode --blink-settings=preferredColorScheme=2`. Accessibilité : 96 / 96 avant, 100 / 100 après (clair / sombre).

Cause : ce n'étaient pas les jetons. `--muted` et `--bad` passent tous deux 4,5:1 sur leurs fonds réels (voir ci-dessous). Les 6 éléments étaient dans les cartes de fournisseur IA indisponibles (`.pcard.na`, « Non installé », « Clé absente »), grisées par `opacity:.6` (`app.css`) puis `.65` (`brand.css`) sur toute la carte, ce qui ramenait `--muted` à #8f9e98 (clair) et #6b787d (sombre). Correction : plus d'`opacity` ; l'état indisponible se lit par une bordure en tirets (et un fond `--panel2` dans `brand.css`). Aucune valeur de palette modifiée.

| Thème | Élément | Fond | Avant | Après |
|---|---|---|---|---|
| Clair | `.small.muted` | #ffffff | 2,79:1 | 5,90:1 (`--muted` sur `--panel`) |
| Clair | `.pill` | #f9faf7 | 2,66:1 | 5,51:1 (`--muted` sur `--panel2`) |
| Sombre | `.small.muted` | #151d25 | 3,73:1 | 7,00:1 |
| Sombre | `.pill` | #1a242d | 3,45:1 | 6,17:1 |

`scripts/contrast.js` couvre désormais `--muted` et `--bad` (texte sur `--bg`, `--bg2`, `--panel`, `--panel2`, et `--bad` sur `--badbg` superposé à chacun) dans les deux thèmes : pire ratio 4,93:1 (`--bad` sur `--badbg`/`--bg`, clair), code de sortie 0. Le script mesure les jetons, pas l'opacité d'un conteneur : un audit Lighthouse reste nécessaire pour la détecter.

Correction : `aria-label="Compte concerné par la leçon"` sur `#la` (`web/app.js`). Un balayage du DOM des trois vues (champs, listes déroulantes, zones de texte, boutons et liens sans nom accessible) ne relève plus rien après correction. Ordre des titres : `heading-order` passe sur les trois vues.

Performance des vues avec données : voir « Performance des vues avec données : trois passages par vue » ci-dessous.

## Vues avec données : accueil, créer, commentaires, réponses reçues, veille, performances, contrôle

Mesure du 10/12/2026 sur `main` à `ee384be` (avant) puis sur la branche de correction (après). Même méthode que la section précédente : Lighthouse 13.7.0, mobile émulé (profil par défaut), Chrome headless shell 1255 (Chromium), `XGROWTH_HOME` temporaire, `--no-auth --no-scheduler`, un seul passage par mesure. Thème sombre : voir « Re-mesure du thème sombre » ci-dessous (la première mesure, faite avec `--force-dark-mode`, n'avait pas basculé le thème ; le balayage DOM ci-dessous, lui, émule `prefers-color-scheme` clair et sombre).

Données : un `data.json` fictif et local (2 comptes en backend `dryrun` dont 1 en pause, 12 posts dont brouillons, programmés, publiés avec métriques, 1 échec et 1 envoi incertain, 4 contenus de veille, 1 campagne avec 1 candidat, 3 réponses reçues), aucun appel réseau externe, aucun secret, aucune donnée réelle. Pages : `/#/home`, `/#/compose`, `/#/comments`, `/#/inbox`, `/#/watch`, `/#/published`, `/#/control`.

| Vue | Accessibilité avant (clair / sombre) | Après (clair / sombre) | Bonnes pratiques | Défauts relevés avant correction |
|---|---|---|---|---|
| Accueil | 100 / 100 | 100 / 100 | 100 / 100 | Aucun |
| Créer | 100 / 100 | 100 / 100 | 100 / 100 | Aucun |
| Commentaires | 98 / 98 | 100 / 100 | 100 / 100 | `heading-order` : l'état vide (« Aucun candidat… ») passait de `h1` à `h3` (corrigé) |
| Réponses reçues | 100 / 100 | 100 / 100 | 100 / 100 | Aucun |
| Veille | 94 / 94 | 100 / 100 | 100 / 100 | `heading-order` : même état vide en `h3` (corrigé). `link-in-text-block` : le lien « ✕ » de retrait d'une cible ne se distinguait du texte que par la couleur (corrigé : souligné) |
| Performances | 100 / 100 | 100 / 100 | 100 / 100 | Aucun |
| Contrôle | 100 / 100 | 100 / 100 | 100 / 100 | Aucun |

Corrections (`web/app.js`, `web/app.css`, `web/brand.css`), chacune liée à un audit Lighthouse :

- `heading-order` : le titre des états vides (`empty()`) est un `h2` au lieu d'un `h3`, avec le même rendu (`.empty h2` dans les deux feuilles de style).
- `link-in-text-block` : le lien de retrait d'une cible de veille est souligné. Il reçoit aussi un nom accessible explicite (`aria-label="Retirer <cible>"`) au lieu du seul « ✕ ».

Contraste : Lighthouse ne remonte aucun `color-contrast` sur ces 7 vues avec ces données (audit réussi, 0 élément). Les défauts de contraste de `--muted` et `--bad` déjà connus (réglages, KIN-603) ne sont pas corrigés ici ; d'autres textes secondaires que les données fictives n'affichent pas peuvent en relever.

Balayage du DOM (Chrome headless, `prefers-color-scheme` clair et sombre, 412 px) sur les 7 vues, après correction : champs, listes déroulantes, zones de texte, boutons, liens et rôles interactifs sans nom accessible (étiquette, `aria-label`, `aria-labelledby`, texte ou `title`) : 0 sur 7 vues × 2 thèmes (30 à 56 contrôles par vue). Ordre des titres sans saut et un seul `h1` par vue.

## Re-mesure du thème sombre des sept vues

Mesure du 10/12/2026, même jeu fictif et même méthode que la section « accueil, créer… » (Lighthouse 13.7.0, mobile émulé, Chrome headless shell 1255, `XGROWTH_HOME` temporaire, `--no-auth --no-scheduler`, aucun appel réseau externe, un seul passage par mesure), sur deux binaires : `ee384be` (avant correction) et la tête de cette branche (après, qui contient #62).

Méthode : `--force-dark-mode` ne change pas `prefers-color-scheme` dans ce Chrome headless (voir plus bas), donc les colonnes « sombre » de la section précédente avaient en réalité été mesurées en thème clair. Ici, le thème est fixé par le réglage du studio : `localStorage` `xg.theme` = `dark` semé dans un profil Chrome dédié, passé à Lighthouse avec `--disable-storage-reset`. Avant chaque mesure, `data-theme="dark"` et un fond `rgb(11, 16, 21)` sont vérifiés (le clair : `data-theme="light"`, `rgb(243, 245, 241)`), vue par vue.

| Vue | Accessibilité sombre avant → après | Bonnes pratiques sombre | `color-contrast` sombre (après) | Défauts sombres avant correction |
|---|---|---|---|---|
| Accueil | 100 → 100 | 100 | réussi | Aucun |
| Créer | 100 → 100 | 100 | réussi | Aucun |
| Commentaires | 98 → 100 | 100 | réussi | `heading-order` |
| Réponses reçues | 100 → 100 | 100 | réussi | Aucun |
| Veille | 94 → 100 | 100 | réussi | `heading-order`, `link-in-text-block` |
| Performances | 100 → 100 | 100 | réussi | Aucun |
| Contrôle | 100 → 100 | 100 | réussi | Aucun |

Résultat : les scores sombres réellement mesurés sont identiques à ceux annoncés pour #62 (et aux scores clairs, mesurés de la même façon), et les défauts sont les mêmes qu'en clair, tous corrigés. Aucun défaut propre au thème sombre n'apparaît sur ces sept vues avec ces données : aucune correction supplémentaire. Les défauts de contraste connus (`--muted` et `--bad` dans les réglages, KIN-603) ne figurent pas dans ces sept vues.

## Vues Réponses (LinkedIn) et Reddit

Mesure du 10/12/2026 sur `main` à `ee384be` (#61), sans aucune modification du code : aucun défaut à corriger, donc « avant » et « après » sont identiques. Lighthouse 13.7.0, mobile émulé (profil par défaut, throttling simulé), Chrome headless shell 1255, un seul passage par mesure.

Données : le jeu fictif des mesures précédentes (compte `dryrun`, brouillons, veille), auquel on ajoute un compte LinkedIn `dryrun` (4 brouillons de commentaire ou de réponse : à traiter, traités, rejetés) et deux subs Reddit réglés sur le compte X fictif (3 fils de veille, 3 brouillons dont 1 r/daddit, 1 réponse publiée). `XGROWTH_HOME` temporaire, `--no-auth --no-scheduler`, aucun appel réseau externe, aucun secret, aucune donnée réelle. Pages : `/#/replies` et `/#/reddit`.

Thème : `--force-dark-mode` ne change pas `prefers-color-scheme` dans ce Chrome headless (vérifié : `matchMedia('(prefers-color-scheme: dark)')` reste faux, y compris avec `--blink-settings=preferredColorScheme=1`). Le thème sombre est donc obtenu par le réglage du studio (`localStorage` `xg.theme`, semé dans un profil Chrome passé à Lighthouse avec `--disable-storage-reset`) ; `data-theme="dark"` et un fond `rgb(11, 16, 21)` vérifiés séparément avant la mesure.

| Vue | Thème | Accessibilité avant | Accessibilité après | Bonnes pratiques | Défauts relevés |
|---|---|---|---|---|---|
| Réponses (LinkedIn) | Clair / sombre | 100 / 100 | 100 / 100 | 100 / 100 | Aucun |
| Reddit | Clair / sombre | 100 / 100 | 100 / 100 | 100 / 100 | Aucun |

Lighthouse n'audite que l'onglet affiché par défaut. Un balayage du DOM (Puppeteer, 412 px, clair et sombre, `prefers-color-scheme` émulé) a couvert les 3 onglets de chaque vue (Réponses : À traiter, Traités, Rejetés ; Reddit : Fils à traiter, Brouillons, Publiées) : 39 à 63 contrôles par état, aucun champ, liste déroulante, zone de texte, bouton ni lien sans nom accessible, ordre des titres correct, un seul `h1`. Un calcul de contraste sur ces états ne relève aucun texte secondaire (`.muted`, `.pill`) sous le seuil (les textes posés sur un dégradé, boutons principaux, ne sont mesurés que par Lighthouse). Aucun défaut de contraste de `--muted` ou `--bad` sur ces deux vues : ceux listés plus haut concernent les cartes de fournisseur des réglages. Aucune correction n'est donc apportée par cette mesure.

Re-mesure du thème sombre des trois vues précédentes avec la même méthode : file 100, calendrier 100, réglages 96 (`color-contrast`, 3,73 sur `.small.muted` et 3,45 sur `.pill`, identique à la mesure précédente ; toujours non corrigé).

## Performance des vues avec données : trois passages par vue

Mesure du 10/12/2026 sur `main` à `15a5f2d`, aucune modification du code (« avant » et « après » sont donc identiques : la cause n'est pas corrigeable, voir plus bas). Lighthouse 13.7.0, mobile émulé (profil par défaut, throttling simulé), Chrome headless shell 1255, `XGROWTH_HOME` temporaire, `--no-auth --no-scheduler`, aucun appel réseau externe, aucun secret. Jeu fictif de la section « accueil, créer… » (2 comptes `dryrun`, 12 posts, 4 contenus de veille, 1 campagne avec 1 candidat, 3 réponses reçues), thème clair, un seul serveur pour les 30 passages (10 vues × 3, dans l'ordre : passage 1 de toutes les vues, puis passage 2, puis 3).

| Vue | Performance, passages 1 / 2 / 3 (valeurs brutes) | Médiane avant | Médiane après | TBT (ms) 1 / 2 / 3 | LCP (ms) 1 / 2 / 3 |
|---|---|---|---|---|---|
| `/#/queue` | 99 / 99 / 99 | 99 | 99 (inchangé) | 36 / 0 / 0 | 1613 / 1641 / 1626 |
| `/#/calendar` | 99 / 97 / 98 | 98 | 98 (inchangé) | 12 / 129 / 123 | 1580 / 1793 / 1640 |
| `/#/settings` | 100 / 100 / 99 | 100 | 100 (inchangé) | 7 / 0 / 107 | 1505 / 1499 / 1550 |
| `/#/home` | 100 / 99 / 99 | 99 | 99 (inchangé) | 0 / 0 / 0 | 1516 / 1602 / 1621 |
| `/#/compose` | 99 / 100 / 100 | 100 | 100 (inchangé) | 0 / 0 / 0 | 1621 / 1478 / 1496 |
| `/#/comments` | 99 / 100 / 99 | 99 | 99 (inchangé) | 0 / 0 / 0 | 1561 / 1544 / 1552 |
| `/#/inbox` | 99 / 96 / 98 | 98 | 98 (inchangé) | 9 / 126 / 8 | 1577 / 2070 / 1911 |
| `/#/watch` | 100 / 100 / 100 | 100 | 100 (inchangé) | 2 / 0 / 17 | 1483 / 1501 / 1543 |
| `/#/published` | 100 / 99 / 99 | 99 | 99 (inchangé) | 0 / 4 / 0 | 1534 / 1582 / 1554 |
| `/#/control` | 99 / 100 / 99 | 99 | 99 (inchangé) | 0 / 0 / 0 | 1647 / 1545 / 1555 |

CLS : 0 sur les 30 passages. Accessibilité : 100 sur les 30 passages. Bonnes pratiques : 100 sur les 30 passages (aucune régression, puisque rien n'a changé).

Résultat :

- Le passage à 84 relevé plus haut **n'est pas reproduit** : le plus bas des 30 passages est 96 (réponses reçues, passage 2), la médiane la plus basse est 98 (calendrier et réponses reçues, à égalité).
- Cause de la perte (4 passages sous 99 : calendrier 97 et 98, boîte de réception 96 et 98 ; pour 3 d'entre eux le TBT va de 123 à 129 ms, calendrier passages 2 et 3 et boîte de réception passage 2 ; le 4e, boîte de réception passage 3 (98), a un TBT de 8 ms, sa perte de points n'est pas expliquée par le tableau : « indisponible ») : le `Total Blocking Time`, métrique qui coûte des points sur ces 3 passages (FCP = LCP = 1,5 à 2,1 s, CLS 0 partout). Il vient de tâches longues dont la durée varie d'un passage à l'autre sur la **même** page : sur le calendrier, `app.js` pèse 133 à 141 ms (passage 2) puis 134 à 201 ms (passage 3), mais le temps « autre » du thread principal va de 617 ms à 1367 ms entre ces deux passages, hors de `app.js` (« Unattributable »). Sur la file, la même page donne un TBT de 36, 0 puis 0 ms. C'est du bruit de mesure du processus Chrome, pas un défaut d'une vue : aucune vue n'est durablement plus basse que les autres (écart de médiane : 2 points, de 98 à 100).
- Gain possible sur la vue la plus basse : au plus 2 points (98 vers 100). L'objectif de 5 points de médiane est donc **inatteignable** (la médiane est déjà à 98), et la tâche `app.js` restante (≈130 à 200 ms de rendu initial, HTML construit côté client) ne se réduit que par un découpage ou une refonte du rendu, hors périmètre ici. Aucune modification n'est faite ; aucun gain n'est annoncé.
- Limite : un seul serveur et une seule session Chrome pour les 30 passages, et un autre Lighthouse a brièvement tourné en parallèle pendant le premier passage de la file (99, TBT 36 ms). L'écart de 84 à 100 de la mesure précédente venait probablement de ce même bruit (machine partagée), que cette mesure ne peut pas prouver : « indisponible ».

## Contraste de la tuile figée de l'Accueil (thème clair)

Mesure du 10/12/2026, Lighthouse 13.7.0 mobile, Chrome headless shell 1255, jeu fictif de la section « accueil, créer… » plus un post validé (envoi dans la minute, donc tuile `.qtile.fixed`), `xg.theme` posé par profil. Cause : `.qtile.fixed{opacity:.85}` fondait `--muted` (#5d6878, 5,65:1 sur blanc) à 4,07 à 4,14:1. Correction : `opacity:.92` pour cette seule tuile en thème clair (4,94:1 mesuré ; le thème sombre et les autres usages de `.small`/`.muted` ne changent pas, `.qtile` n'existe que sur l'Accueil).

| Vue | Clair avant | Clair après | Sombre avant | Sombre après |
|---|---|---|---|---|
| `/#/home` | 96 (`span.small.muted`, 4,14:1) | 100 | 100 | 100 |
| `/#/queue`, `/#/comments`, `/#/replies`, `/#/control` | 100 | 100 | 100 | 100 |

## Lien dans un texte, ordre des titres de l'assistant, bouton de déconnexion

Mesure du 11/12/2026 sur `main` à `40c9d3d` (avant) puis sur la branche de correction (après). Lighthouse 12.8.2 en mode instantané (`snapshot`) sur la page déjà dans l'état voulu, accessibilité seule, viewport 412 px, Chrome for Testing 1255 headless, jeu fictif de `scripts/csp-rejeu.js --write-fixture`, `--no-auth --no-scheduler`, thème fixé par `xg.theme`, un seul passage. Le mode instantané est nécessaire : l'étape 2 de l'assistant n'existe qu'après un clic. Réglages : fiche du compte ouverte (« Modifier ») et « Sources de ce compte » dépliée.

| Vue | Thème | Accessibilité avant → après | Audit en échec avant |
|---|---|---|---|
| Réglages (sources du compte ouvertes) | Clair / sombre | 96 → 100 / 96 → 100 | `link-in-text-block` : `<a data-act="reddit-prefill">` (« Proposer les subs conseillés », dans un `.hint`) |
| Assistant, étape 2 (« Connectez votre compte X », AgentX) | Clair / sombre | 95 → 100 / 95 → 100 | `heading-order` : les `h3` des cartes de méthode et « Récupérer vos cookies X » après un `h1` ; `link-in-text-block` : le lien `x.com` de la procédure |

L'étape 2 est mesurée à 95 et non 98 : l'état par défaut (méthode AgentX, sans profil) affiche aussi la procédure des cookies, dont le lien `x.com` échoue `link-in-text-block`.

Corrections (`web/app.css`, `web/app.js`) : `.hint a, .how a` sont soulignés (distinction autre que la couleur) ; les titres de l'étape 2 sont des `h2` de classe `.h-sub`, qui reprend le rendu d'un `h3` (15 px, marge `0 0 4px`, graisse 740) ; le bouton de déconnexion de la barre latérale, nommé par `title` seul, reçoit un `aria-label` identique (« Se déconnecter »). Aucun style en ligne, CSP inchangée. Seul changement visuel : le soulignement des liens concernés.

## Limites

Sont audités avec Lighthouse, sur données fictives, en thème clair et en thème sombre réel (`xg.theme`) : l'assistant de bienvenue, la file, le calendrier, les réglages, l'accueil, créer, commentaires, réponses reçues, veille, performances, contrôle, et les vues Réponses (LinkedIn) et Reddit (qui n'apparaissent qu'avec un compte LinkedIn ou un sub réglé, d'où le jeu de données dédié). Ne sont pas couverts :

- l'audit manuel (clavier, lecteur d'écran) : Lighthouse ne détecte qu'une partie des défauts d'accessibilité. Le balayage clavier (Tab, focus, Échap) est consigné dans [ACCESSIBILITE-CLAVIER.md](ACCESSIBILITE-CLAVIER.md) ; le lecteur d'écran n'est toujours pas couvert ;
- les données réelles : le jeu fictif est petit, une liste longue ou un texte réel très long n'ont pas été éprouvés ;
- les états que Lighthouse n'atteint pas seul (onglets secondaires, fenêtres, états d'erreur) : seuls les onglets de Réponses et Reddit ont été balayés dans le DOM ;
- la performance : trois passages par vue sur les vues avec données (voir ci-dessus), un seul passage ailleurs ; la variance d'un passage à l'autre reste de quelques points.
