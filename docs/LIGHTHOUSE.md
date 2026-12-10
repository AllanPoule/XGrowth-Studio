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

Mesure du 10/12/2026 sur `main` à `4b85ace` (avant) puis sur la branche de correction (après). Lighthouse 13.7.0, mobile émulé (profil par défaut, throttling simulé), Chrome for Testing 159 headless, un seul passage par mesure (la performance varie de plusieurs points d'un passage à l'autre : elle n'est pas l'objet de cette mesure). Thème sombre obtenu avec `--force-dark-mode` ; le thème clair est le défaut de Chrome.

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

Performance des vues avec données (indicatif, non traitée ici) : 84 à 100 selon le passage.

## Limites

Sont audités : l'assistant de bienvenue et, sur données fictives, la file, le calendrier et les réglages. Les autres vues (accueil, créer, commentaires, réponses reçues, veille, performances, contrôle) ne sont pas couvertes. Lighthouse ne détecte qu'une partie des défauts d'accessibilité : un audit manuel (clavier, lecteur d'écran) reste nécessaire.
