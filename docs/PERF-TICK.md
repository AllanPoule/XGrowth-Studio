# Coût d'un Tick et plancher de `go test ./...`

Mesure seule : aucun code de production modifié. Machine : arm64, 4 cœurs, ext4,
Go 1.26.11 (`GOTOOLCHAIN=local`), data dir temporaire, données fictives.

## 1. Profil mesuré d'un Tick au repos (3 comptes, 30 posts)

Commande (3 passages ; `benchstat` n'est pas installé, moyennes faites à la main) :

    go test -run '^$' -bench . -benchmem -count=3
    go test -run '^$' -bench TickIdle -benchtime=300x -cpuprofile cpu.prof . && go tool pprof -top -cum xg.test cpu.prof

| Mesure (fichier `tick_bench_test.go`) | Par appel | Par Tick |
|---|---|---|
| `Tick` complet au repos | 28 à 42 ms (moy. ~35 ms), 6 700 allocs | 1 |
| `writeFileDurable` (2 fsync + rename), ~16 Ko | 5,3 à 6,0 ms | 3 écritures, dont 2 `Store.Update` |
| même écriture sans fsync (borne haute du gain) | 0,65 ms | |
| `json.MarshalIndent` de l'état | 0,45 à 0,53 ms | 2 |
| `Store.Snapshot` (Marshal + Unmarshal) | 0,48 à 0,57 ms | 10 |
| `Store.reload` (ReadFile + Unmarshal) | 0,49 à 0,75 ms | ~0 (voir plus bas) |

Comptes par Tick obtenus en instrumentant temporairement `store.go` (retiré) et par `/proc/self/io` : 2 `Update`, 10 `Snapshot`, 4 `View`, 3 écritures durables (data.json ×2, scheduler.json).

Répartition du temps d'un Tick (~35 ms) :
- **fsync** : 3 × ~4,9 ms ≈ 15 ms, soit **~43 %** (temps d'attente disque, invisible dans le profil CPU) ;
- **relecture JSON** : les 10 `Snapshot` ≈ 5 ms, soit **~15 %** ; ils font 61 % du temps CPU du profil (`json.Unmarshal` 54 %) ;
- **sérialisation** : `MarshalIndent` + copie de travail d'`Update` ≈ 2 ms, **~6 %** ;
- **`reload`** : négligeable en un seul processus (`save` mémorise la date de modification, aucune relecture) ; il ne coûte 0,5 ms que si un autre processus écrit ;
- reste (logique des boucles, GC) ≈ 12 ms, **~35 %**.

## 2. Nombre de Tick dans les trois tests 24 h

| Test | Tick | Durée seul |
|---|---|---|
| `TestPerfTransientAIFailureRetriedWithinHours` | 1 441 | 56,7 s |
| `TestPerfPermanentFailureBackoffOver24h` | 1 441 | 61,0 s |
| `TestPerfDiskFailureDoesNotRecallAIEveryHour` (2 sous-tests) | 2 × 1 440 | 61,4 s et 63,6 s |

Total 5 762 Tick, soit ~39 à 44 ms par Tick (concorde avec le benchmark). Séquentiel : ~243 s ; en parallèle, le plancher est la durée du plus long (~60 s seul, 64 s mesurés). Rappel : même avec l'échec disque simulé, le fsync du fichier temporaire est payé avant le rename qui échoue.

## 3. Deux pistes, non implémentées

**A. fsync désactivé dans les tests (option du `Store`, par défaut durable).** Gain attendu : ~15 ms sur 35 ms par Tick (−43 %), soit ~86 s de travail cumulé sur 5 762 Tick, plancher ~60 s → ~35 s. Risque : nul en production si l'option n'existe que pour les tests et reste fausse par défaut ; `writeFileDurable` n'est pas touché pour les autres appelants. À garder : `backup_durable_test.go` doit rester en fsync réel, et les tests de panne disque (`breakSave`) ne doivent pas changer de chemin d'erreur.

**B. Écritures groupées (fusionner les 2 `Update` d'un Tick, ou différer scheduler.json).** Gain attendu : 1 écriture durable de moins sur 3, ~5 ms (−15 %) ; en y ajoutant la réduction des 10 `Snapshot` à un par Tick, ~5 ms de plus (−15 %). Risque pour la durabilité : fenêtre de perte plus large (un état écrit en mémoire d'abord, sur disque plus tard) ; l'envoi sur X doit rester écrit avant tout nouvel envoi. Le write-then-swap d'`Update` et toute sonde de panne disque (`SaveFailing` de la règle d'équipe, absente du code actuel) ne doivent PAS être affaiblis ; le partage d'un `Snapshot` impose une copie profonde (pas d'alias de pointeurs).

Recommandation : A seule suffit pour atteindre le plancher visé sans toucher à la durabilité ; B est un chantier de production à relire séparément.
