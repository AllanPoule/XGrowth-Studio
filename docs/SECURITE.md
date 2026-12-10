# Vérifications de sécurité : govulncheck et en-têtes HTTP

Mesures du 10/12/2026, plateforme linux/arm64 (en-têtes revérifiés sous Go 1.26.11).
Ce document consigne des relevés réels ; aucun code applicatif n'a été modifié.

## 1. govulncheck

Rectification (10/12/2026) : les 12 vulnérabilités de la bibliothèque standard du relevé initial concernaient la **toolchain locale** Go 1.25.14 utilisée pour l'audit, **pas la production**. Le binaire de production `/opt/xgrowth/xgrowth` est compilé avec Go 1.27.4 (infos de build embarquées : vcs.revision 5dcab6e, linux/arm64, CGO 0, trimpath). Scan de Louis du 10/12/2026 (`govulncheck -mode=binary /opt/xgrowth/xgrowth`, résultat consigné dans la PR #68) : aucune vulnérabilité de la bibliothèque standard en ligne. Seule faille réelle atteignable en production : GO-2026-6975 (otel v1.33.0, symboles atteignables `baggage.Parse` et `propagation.Baggage.Extract`), corrigée par #68 (otel v1.47.0) ; #68 (commit 6cf6a12 : otel v1.47.0, toolchain Go 1.26.11) est en production depuis le 10/12/2026 ; `govulncheck -mode=binary` sur le binaire déployé : « No vulnerabilities found » (relevé de Louis du 10/12/2026).

Relevé initial sur la toolchain locale (avant la montée de toolchain) : Go 1.25.14, govulncheck v1.10.0, base `vuln.go.dev` du 04/12/2026 21:12 UTC : 12 vulnérabilités atteignables, toutes dans la bibliothèque standard (GO-2026-6859 net/http, 6809 crypto/x509, 6617/6613/6612/6611/6610/6609/6603 net/http, 6608 net/textproto, 6607 crypto/tls, 6605 net/http/httputil), corrigées dans Go >= 1.26.11.

Relevé après montée de toolchain (10/12/2026, linux/arm64) :

- Toolchain : Go 1.26.11 (archive officielle go.dev), `go.mod` : `go 1.26.11` ; CI : `setup-go` avec `go-version-file: go.mod`, donc 1.26.11.
- Dépendances indirectes : `go.opentelemetry.io/otel`, `otel/metric`, `otel/trace` en v1.47.0 (corrige GO-2026-6975) ; `otel/log` v1.47.0 et `auto/sdk` v1.2.1 ajoutés par `go mod tidy`.
- Outil : govulncheck v1.10.0, base du 04/12/2026 21:12 UTC. Commande : `govulncheck ./...`

Résultat : **No vulnerabilities found.** (0 vulnérabilité atteignable, 0 dans les paquets importés ou modules requis.)

`go vet ./...` et `go test ./...` passent avec Go 1.26.11. Les binaires de `make release` (linux/darwin, amd64/arm64) compilent.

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
