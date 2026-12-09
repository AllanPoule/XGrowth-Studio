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

## Audits en échec avant correction

- `heading-order` (accessibilité, les deux thèmes) : l'écran d'accueil de l'assistant passait de `h1` à `h3` (cartes « Écrit comme vous », « Veille et tri », « Vous validez »). Corrigé : ces titres sont des `h2`, avec le même rendu (`.feat h2` dans `app.css` et `brand.css`).

Aucun audit d'accessibilité ni de bonnes pratiques n'échoue après correction.

## Performance : points restants (listés, non traités)

- FCP / LCP ≈ 2,3 s en mobile émulé (rendu côté client : tout le HTML est construit par `app.js`).
- Minifier le JavaScript : économie estimée 21 KiB.
- Réduire le CSS inutilisé : 30 KiB.
- Réduire le JavaScript inutilisé : 165 KiB (`app.js` monolithique ; découpage par vue possible).

## Limites

Seul l'écran affiché sans compte configuré (assistant de bienvenue) est audité. Les autres vues (file, calendrier, réglages…) demandent des données et ne sont pas couvertes.
