# Vérifications de sécurité : govulncheck et en-têtes HTTP

Mesures du 10/12/2026, sur `main` (5dcab6e, #63 à #66 en ligne), plateforme linux/arm64.
Ce document consigne des relevés réels ; aucun code applicatif n'a été modifié.

## 1. govulncheck

- Toolchain : Go 1.25.14 (archive officielle go.dev, somme SHA-256 vérifiée), `go.mod` : `go 1.25.0`.
- Outil : govulncheck v1.10.0, base de vulnérabilités `vuln.go.dev` mise à jour le 04/12/2026 21:12 UTC.
- Commande : `govulncheck ./...`

Résultat : **12 vulnérabilités atteignables, toutes dans la bibliothèque standard de Go**, aucune dans une dépendance du dépôt.

| Identifiant | Paquet (Go 1.25.14) | Corrigé dans |
|---|---|---|
| GO-2026-6859 | net/http | go1.26.11 |
| GO-2026-6809 | crypto/x509 | go1.26.10 |
| GO-2026-6617, 6613, 6612, 6611, 6610, 6609, 6603 | net/http | go1.26.9 |
| GO-2026-6608 | net/textproto | go1.26.9 |
| GO-2026-6607 | crypto/tls | go1.26.9 |
| GO-2026-6605 | net/http/httputil | go1.26.9 |

Détail de chaque entrée : `https://pkg.go.dev/vuln/<identifiant>`.

Présentes mais non appelées par le code (informatif) :

- Paquets importés : GO-2026-6604 (os, corrigé dans go1.26.9) et un second signalement de la bibliothèque standard.
- Modules requis : GO-2026-6975, `go.opentelemetry.io/otel` v1.33.0 (indirect, tiré par le SDK Anthropic), corrigé dans v1.47.0 ; GO-2026-6600 et GO-2026-6599 (bibliothèque standard, go1.26.9).

Lecture : le correctif passe par la toolchain (Go ≥ 1.26.11), pas par `go.mod`/`go.sum` : aucune version de la branche 1.25 ne les corrige à la date de la mesure (1.25.14 est la dernière publiée). Passer la directive `go` à 1.26 dépasse le périmètre de cette vérification : ticket à ouvrir (« monter la toolchain à Go 1.26.11 ou plus, mettre à jour la CI, relancer govulncheck »). Les binaires publiés doivent être compilés avec une toolchain corrigée.

`go vet ./...` et `go test ./...` passent avec Go 1.25.14.

## 2. En-têtes de sécurité sur un serveur lancé

Serveur : `xgrowth serve --addr 127.0.0.1:18787 --no-auth --no-scheduler`, `XGROWTH_HOME` temporaire. Relevé : `curl -sI http://127.0.0.1:18787/`.

| En-tête | Valeur relevée (http) | Attendu |
|---|---|---|
| Content-Security-Policy | `default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'; object-src 'none'` | OK : pas d'unavatar.io, `base-uri 'none'`, `form-action 'self'`, `object-src 'none'` |
| Permissions-Policy | `camera=(), microphone=(), geolocation=()` | OK |
| X-Content-Type-Options | `nosniff` | OK |
| Referrer-Policy | `same-origin` | OK |
| Strict-Transport-Security | absent en http | OK |
| Strict-Transport-Security | `max-age=31536000` avec `X-Forwarded-Proto: https` depuis la boucle locale | OK (`isHTTPS()` n'accepte l'en-tête que depuis une adresse de bouclage) |

## 3. Test en navigateur réel

Navigateur intégré (Chrome), serveur ci-dessus, données vides, onboarding marqué terminé.

- Les 12 vues (Accueil, À valider, Créer, Calendrier, Veille, Performances, Réglages, Commentaires, Réponses reçues, Réponses, Reddit, Contrôle) se rendent ; aucun évènement `securitypolicyviolation` et aucun message dans la console.
- Bouton « Réessayer » (#65) : un relais local renvoie 503 sur `/api/*`, l'écran « Studio injoignable » s'affiche ; l'API rétablie, le clic recharge la page (l'état JavaScript est réinitialisé) et l'accueil s'affiche, sans violation CSP. Résultat : **OK, aucun défaut**.

Limites : une seule session, données vides ; Puppeteer n'est pas installé sur cet hôte, d'où l'usage du navigateur intégré ; les vues avec données (files, brouillons) n'ont pas été rejouées.
