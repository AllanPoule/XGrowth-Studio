# Coût d'un Tick et plancher de `go test ./...`


Mesure seule : aucun code de production modifié. Machine : arm64, 4 cœurs, ext4, Go 1.26.11
(`GOTOOLCHAIN=local`), data dir temporaire, données fictives. Les durées dépendent de la machine et de sa charge.

## 1. Profil mesuré d'un Tick au repos (3 comptes, 30 posts)

Mesures d'avant les sections 6 et 7 : `Snapshot` passait alors par du JSON.

Commande (`benchstat` absent : moyennes à la main). Rejeu du 11/12/2026, `-count=3`, charge machine 5,6 à 6,8 (`uptime`, 4 cœurs) :

    go test -run '^$' -bench . -benchmem -count=3
    go test -run '^$' -bench TickIdle -benchtime=300x -cpuprofile cpu.prof . && go tool pprof -top -cum xg.test cpu.prof

| Mesure (`tick_bench_test.go`) | Par appel (3 passages) | Par Tick |
|---|---|---|
| `Tick` complet au repos | 17,3 à 21,5 ms (moy. ~19,3), ~6 700 allocs | 1 |
| `writeFileDurable` (2 fsync + rename) | 3,5 à 3,9 ms (data.json ~16 Ko) | 3 : 1 data.json + 2 scheduler.json |
| même écriture sans fsync (borne haute du gain) | 0,47 à 0,99 ms (bruit, charge) | |
| `json.MarshalIndent` de l'état | 0,29 à 0,31 ms | ~1 (1 `save`) |
| `Store.Snapshot` (Marshal + Unmarshal) | 0,47 à 0,50 ms | 10 |
| `Store.reload` (ReadFile + Unmarshal) | 0,41 à 0,46 ms | ~0 (un seul processus) |

Comptes par Tick (instrumentation temporaire de `store.go`, retirée, et `/proc/self/io`) : `Update` ×2 mais un seul atteint `save` (~1,02 `save` par Tick), `Snapshot` ×10, `View` ×4. Écritures durables : **1 data.json (`Store.save`, ~16 Ko) + 2 scheduler.json (`recordLoop`, `control.go:156`, petit fichier)**. L'écart des mesures précédentes (28-42 ms) venait d'une charge machine différente, non rejouée.

Répartition d'un Tick (~19,3 ms, charge 5,6 à 6,8, 4 cœurs) :
- **fsync** : 3 × ~3,7 ms ≈ 11 ms, soit **~55-70 %** (attente disque, invisible dans le profil CPU ; la fourchette couvre la dispersion de 17 à 21 ms) ;
- **`Snapshot`** : 10 × ~0,5 ms ≈ 5 ms, soit **~20-25 %** (`json.Unmarshal` domine le profil CPU) ;
- **sérialisation** : `MarshalIndent` 0,28-0,34 ms, soit **~3 %** ;
- **`reload`** : négligeable en un seul processus (`save` mémorise la date de modification) ; ~0,4 ms seulement si un autre processus écrit ;
- le reste (logique des boucles, GC, copie de travail d'`Update`) n'est pas mesuré séparément : « non mesuré ».

## 2. Nombre de Tick dans les trois tests 24 h

| Test | Tick | Durée seul (mesure antérieure, non rejouée) |
|---|---|---|
| `TestPerfTransientAIFailureRetriedWithinHours` | 1 442 | 56,7 s |
| `TestPerfPermanentFailureBackoffOver24h` | 1 441 | 61,0 s |
| `TestPerfDiskFailureDoesNotRecallAIEveryHour` (2 sous-tests) | 2 × 1 440 | 61,4 s et 63,6 s |

Total 5 763 Tick (1 442 + 1 441 + 2 880). Ces durées dépendent de la machine et de sa charge : plancher en parallèle ≈ durée du plus long test. Même avec l'échec disque simulé, le fsync du fichier temporaire est payé avant le rename qui échoue.

## 3. Deux pistes, non implémentées

**A. fsync désactivé dans les tests (option du `Store`, par défaut durable).** Gain attendu au repos : ~11 ms sur ~19 ms par Tick (**−55 à −70 %**) ; sur 5 763 Tick, ~63 s de travail cumulé évitées si le coût par Tick des tests égale celui du benchmark (non mesuré dans les tests eux-mêmes). Risque : nul en production si l'option n'existe que pour les tests et reste fausse par défaut ; `writeFileDurable` n'est pas touché pour les autres appelants. À garder : `backup_durable_test.go` reste en fsync réel, et les tests de panne disque (`breakSave`) ne changent pas de chemin d'erreur.

**B. Grouper les 2 écritures scheduler.json de `recordLoop`** (en une seule, ou différées). Gain : 1 écriture durable de moins sur 3, ~3,7 ms (**~−19 %**) ; en y ajoutant 10 `Snapshot` ramenés à 1, ~4,5 ms de plus (**~−23 %**). Risque : fenêtre de perte plus large pour l'heure des passages ; l'envoi sur X doit rester écrit avant tout nouvel envoi. Invariant à préserver dans `Store.Update` : **la mémoire est conservée si l'écriture échoue** (permutation puis écriture, comportement A5 voulu ; ce n'est pas un write-then-swap). Seule exception, `Store.Reserve` (réservation d'un post avant envoi) : écriture échouée, rien ne change. La sonde de panne disque `Store.SaveFailing` (section 5) ne doit pas être affaiblie ; partager un `Snapshot` impose une copie profonde.

Recommandation : A seule atteint l'essentiel du gain sans toucher à la durabilité ; B est un chantier de production à relire séparément.

## 4. Piste A implémentée : `Store.noFsync` (résultat mesuré)

Réglage **non exporté** `Store.noFsync` (faux par défaut = durable). Il n'existe ni variable d'environnement ni drapeau : seuls les trois tests 24 h le positionnent (`e.st.store.noFsync = true`). `Store.save` et `recordLoop` passent par `Store.writeFile` → `writeFileAtomic(path, b, sync)` ; `writeFileDurable` reste le wrapper `sync=true` (sauvegardes quotidiennes, tests de `backup_durable_test.go` inchangés). Le chemin d'erreur est identique (ouverture, écriture, chmod, rename) : seuls `f.Sync()` et `syncDir` sont sautés. L'invariant « mémoire conservée si l'écriture échoue » (`Store.Update`) n'est pas touché. Tests : `TestStoreFsyncActiveByDefault`, `TestStoreNoFsyncWritesAndFailsLikeDurable`.

Mesures, machine à 4 cœurs **très chargée par d'autres missions** (load 7 à 18 pendant les passages : bruit fort). Binaires de test compilés une fois (`go test -c`), exécutés l'un après l'autre :

| Test (seul, `-test.run`) | Avant | Après |
|---|---|---|
| `TestPerfPermanentFailureBackoffOver24h` | 40,1 s (passage dédié) ; 48,4 / 48,9 / 88,1 s (en parallèle) | 10,6 s ; 30,6 / 25,3 / 52,1 s |
| `TestPerfDiskFailureDoesNotRecallAIEveryHour` (2 sous-tests) | 30,8 s et 32,3 s | 16,0 s et 17,5 s |
| `TestPerfTransientAIFailureRetriedWithinHours` (3 passages, load 6 à 9) | 29,2 / 23,0 / 23,1 s (médiane 23,1 s) | 9,1 / 6,5 / 7,5 s (médiane 7,5 s) |

Les trois tests 24 h gagnent donc (Transient : environ −68 % en médiane). Une mesure « après » antérieure (30,7 s, « aucun gain ») était erronée : le test ne positionnait pas encore `noFsync` ; corrigé, remesuré avec binaires `go test -c` avant/après.

`go test -count=1 ./...` (3 passages, médiane, load 12 à 18 : non concluant) :
- avant : 115,2 s ; 83,7 s ; 73,7 s → médiane 83,7 s
- après : 84,5 s ; 104,8 s ; 107,5 s → médiane 104,8 s

La variation de charge (5 à 6 fois les cœurs) dépasse l'écart attendu : **aucun gain mesurable de la suite complète n'est démontré** ; la suite complète n'a pas été remesurée après la correction du test `Transient` (l'ancienne médiane « après » ci-dessus incluait un test qui fsyncait encore). Couverture : 85,0 % avant et après. `go vet ./...` propre, `go test -race .` vert (349,8 s).

## 5. Panne d'écriture : garde en tête de chaque Tick

`TickPublish` et `TickAI` commencent par `Store.SaveFailing`, un essai d'écriture (section 6) : `data.json` lui-même
s'il reste quelque chose à y écrire, un petit fichier sinon.

- **Écriture refusée** : le passage s'arrête, ni publication ni appel IA. La mémoire garde ce qui n'a pas pu être écrit, et seule l'écriture est réessayée au passage suivant. Aucune opération n'est rejouée.
- **Avant tout envoi**, la réservation du post passe par `Store.Reserve` : si elle n'est pas écrite, rien ne part et le post reste programmé, en mémoire comme sur le disque.
- **Journal** : une ligne au début de la panne, une au retour. Jamais une par passage.
- **Limite** : ce qui n'est qu'en mémoire est perdu si le processus s'arrête avant le retour du disque, ou remplacé si un autre processus écrit `data.json` avant le passage suivant. Un envoi parti dont le résultat n'a pas été écrit finit alors en `uncertain`, jamais relancé.

Coût de la première version, qui réécrivait `data.json` à chaque essai (avant la section 6) : 2 écritures durables de `data.json` en plus par Tick (une par boucle), que les mesures des sections 1 à 3 n'incluent pas. `BenchmarkTickIdle` (`-benchtime=100x -count=3`, 23/12/2026) : 17,5 à 19,4 ms avant la garde, 22,8 à 23,7 ms après, charge machine non contrôlée (7 à 8 pendant la seconde mesure).

## 6. `data.json` n'est réécrit que s'il le faut

Avant, un passage au repos réécrivait `data.json` trois fois : un essai en tête de chaque boucle, et un `Update` qui ne
changeait rien. Les comptes de la section 1 datent d'avant ce changement.

- **Essai du disque** (`Store.SaveFailing`) : si une écriture est due (`Store.unsaved` : écriture ratée, fichier absent,
  migration à la relecture), `data.json` est réécrit. Sinon `probeWrite` écrit `data.json.tmp` (4 Ko), le synchronise, le
  retire et synchronise le dossier, sous le verrou des écritures. C'est le fichier temporaire de toute écriture de
  `data.json` : un reste d'arrêt brutal est écrasé, puis retiré.
- **`Update`** compare l'empreinte SHA-256 du contenu à écrire à celle du dernier contenu lu ou écrit. Identique et
  rien de dû : pas d'écriture. Les fonctions appelantes n'ont rien à déclarer.
- **`Reserve`** écrit toujours : l'action externe attend une écriture réussie.
- **Sauvegarde du jour** : vérifiée aussi quand `data.json` n'est pas réécrit.
- **`sources.json`** : toujours écrit dans la transaction de `data.json`.
- **Limite, disque presque plein** : le petit fichier peut passer alors que `data.json` ne passerait plus. La première
  écriture ratée est gardée en mémoire (ou annulée pour `Reserve`, donc rien ne part), et l'essai suivant porte sur
  `data.json` : la pause arrive au plus tard au passage suivant.

`BenchmarkTickIdleLarge` (5 Mo de données fictives, aucune source suivie), par passage au repos :

| | Avant | Après |
|---|---|---|
| Écritures complètes de `data.json` | 3 | 0 |
| Octets écrits par le `Store` | 14,9 Mo | 8,4 Ko (2 essais et `scheduler.json`) |
| Durée (une série de 25 passages, machine partagée) | 821 ms | 682 ms |

Le reste de la durée est surtout la copie des données en mémoire (`Snapshot`, copie de travail d'`Update`) : voir la
section 7.
Rejouer : `go test -run '^$' -bench TickIdleLarge -benchtime 25x .`

## 7. Copie champ par champ et réponses compressées

- **`Data.Clone`** remplace l'aller-retour JSON de `Snapshot` et de la copie de travail d'`Update`. Tout nouveau champ de
  `Data` qui contient une liste, une carte ou un pointeur doit y être copié : `TestDataCloneCompleteness` remplit chaque
  champ par réflexion et échoue si l'un d'eux est oublié ou partagé avec l'original.
- **`gzipGET`** compresse les réponses JSON des requêtes GET, en plus des fichiers du studio, avec des compresseurs
  réutilisés (`gzipWriters`). Les réponses JSON restent en `no-store`.
- **Images des posts** : `ETag` et `private, no-cache`. Le navigateur redemande l'image à chaque fois et reçoit un 304
  sans contenu si elle n'a pas changé ; la connexion est contrôlée avant.

Données fictives, 26/12/2026, Go 1.27.5, une série de 12 appels, machine partagée (charge 5 à 7) : ordres de grandeur.

| | Avant | Après |
|---|---|---|
| Passage au repos, 5 Mo (`BenchmarkTickIdleLarge`) | 710 ms | 84 ms |

| `/api/state`, 1 000 posts (`BenchmarkStateLarge`) | Sans gzip | Avec gzip |
|---|---|---|
| Taille | 745 Ko | 235 Ko |
| Durée côté serveur | 10 ms | 16 ms |

La compression coûte donc environ 6 ms de calcul par réponse de cette taille.
Rejouer : `go test -run '^$' -bench 'TickIdleLarge|StateLarge' -benchtime 12x .`
