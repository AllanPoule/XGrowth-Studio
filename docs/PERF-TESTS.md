# Tests les plus lents de `go test ./...` (après #88 et #91)

Mesure seule, aucun code touché. Départ : `bd9f29d` (descendant de `bf3c54c` ; aucun `.go` modifié entre les deux). arm64, 4 cœurs, Go 1.26.11, tmpdirs, données fictives.

    GOTOOLCHAIN=local go test ./... -json -count=1 > /tmp/perf-tests/pass-N.json   # N = 1, 2, 3, séquentiels
    python3 -I /tmp/perf-tests/analyse.py   # médiane, min-max par test (Elapsed du JSON)

Sorties conservées : `/tmp/perf-tests/pass-{1,2,3}.json`, `load-{1,2,3}.txt` (uptime), `run.sh`, `analyse.py`. Un seul paquet contient des tests (racine).

## Charge machine (uptime avant chaque passage, 4 cœurs) : élevée
| Passage | load 1/5/15 min | Mur (compilation incluse) | Durée du paquet |
|---|---|---|---|
| 1 | 11,10 / 7,85 / 5,90 | 128 s | 110,8 s |
| 2 | 15,46 / 10,25 / 7,01 | 114 s | 109,4 s |
| 3 | 13,76 / 11,18 / 7,73 | 104 s | 99,5 s |

Total (paquet) : médiane 109,4 s, min-max 99,5-110,8 s. Charge très supérieure au nombre de cœurs : valeurs pessimistes, non comparables aux ≈ 89 s de Xander. 493 tests et sous-tests, 415 de premier niveau ; 9 seulement dépassent 0,5 s.

## Top 10 (médiane des 3 passages, min-max)
| # | Test | Médiane | Min-max |
|---|---|---|---|
| 1 | `TestPerfPermanentFailureBackoffOver24h` | 70,07 s | 62,93-73,41 s |
| 2 | `TestPerfDiskFailureDoesNotRecallAIEveryHour/IA_disponible` | 66,91 s | 58,62-70,19 s |
| 3 | `TestPerfDiskFailureDoesNotRecallAIEveryHour/IA_en_panne_(429)` | 63,40 s | 56,37-65,37 s |
| 4 | `TestPerfTransientAIFailureRetriedWithinHours` | 61,40 s | 55,84-63,44 s |
| 5 | `TestTickDiskFailureMakesNoExtraCalls` | 4,48 s | 3,98-6,40 s |
| 6 | `TestPerfAnalysesBetweenProcessesMakeOneAICall` (2 sous-tests) | 4,14 s | 4,13-4,16 s |
| 7 | `…/deux_planificateurs` | 2,08 s | 2,08-2,10 s |
| 8 | `TestPerfConcurrentAnalysesMakeOneAICall` | 2,06 s | 2,05-2,06 s |
| 9 | `…/CLI_pendant_serve` | 2,05 s | 2,05-2,06 s |
| 10 | `TestAuthFlow` | 1,86 s | 1,83-1,87 s |

(6 contient 7 et 9 : à ne pas additionner.)

## Part des 3 tests 24 h (4 feuilles, en parallèle depuis #88)
- Somme des 4 médianes : 261,8 s de travail ; en parallèle, leur durée réelle ≈ la plus longue : 70,07 s, soit **64 %** de la médiane du paquet (109,4 s).
- Reste hors tests 24 h : 36,4-39,1 s (somme des tests de premier niveau, 3 passages). Les 9 tests ≥ 0,5 s en expliquent environ 17 s ; le reste est diffus sur ~400 tests : répartition « non mesuré ».
- Les 4 tests 24 h tournent en même temps que le reste de la suite : leur durée inclut la contention CPU (non isolée).

## Attentes réelles dans les tests (`time.Sleep`, délais)
- `time.Sleep` : `loops_test.go:101` (10 ms, boucle d'attente), `:166` (150 ms), `:219` (30 ms) ; `studio_test.go:528` (10 ms) ; `inbox_test.go:293` (50 ms). Total ≤ 250 ms par passage : négligeable.
- `time.AfterFunc(200 ms)` : `loops_test.go:147`.
- `time.After(2 s)` : `performance_test.go:2206` (`perfBlockingAI.JSON`) : attend 2 s pleines quand le second appel IA n'arrive jamais (cas nominal des tests 7, 8, 9 : 3 × ≈ 2,06 s ≈ 6,2 s mesurés, séquentiels).
- `time.After(5 s)` : `loops_test.go:63`, `:110` : bornes hautes, non atteintes.

## Pistes (non implémentées)
1. Réduire le délai de `performance_test.go:2206` à ≈ 200 ms : gain ≈ 5,6 s sur 6,2 s mesurés (2,06 s × 3). Risque : un second appel IA tardif ne serait plus attendu, le test prouverait moins l'exclusion mutuelle ; à valider par mutation.
2. Écriture durable sans `fsync` dans les 4 tests 24 h (hook de test) : le fsync pèse 55-70 % d'un Tick selon `docs/PERF-TICK.md` ; gain sur ces tests ≈ jusqu'à 70 s si le plancher parallèle suivait, mais **non mesuré** pour ce changement. Risque : `TestPerfDiskFailure…` vérifie un échec disque ; ne pas masquer le chemin réel testé.
3. Moins de Tick simulés (pas de 2 min au lieu de 1) : gain proportionnel aux 5 763 Tick, non mesuré. Risque : perte de précision sur les seuils horaires que ces tests vérifient.
