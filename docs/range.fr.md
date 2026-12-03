# Camp de tir - notation et annonces radio

Le camp de tir transforme les résultats MOOSE `RANGE` en carnet
d'entraînement : une ligne par passe (bombe, roquette ou canon), avec CEP, biais
systématique, débrief instructeur, outils MCP pour un agent IA et, en option,
des annonces radio temps réel via DCS-SimpleRadio-Standalone (SRS).

Cette brique est **réservée au poste desktop**. DCS envoie l'UDP au gestionnaire
qui tourne sur la même machine Windows ; rien n'est envoyé au serveur.

## Flux de données

```
Mission DCS (MOOSE RANGE)
        │  net.dostring_in("gui", …)
        ▼
Hooks/dcsmanager-range.lua  ── UDP/JSON :7781 ──►  internal/training
                                                        │
                                          SQLite range_sessions / range_passes
                                                        │
                         ┌──────────────────────────────┼──────────────────────────┐
                         ▼                              ▼                          ▼
                  /api/range/*                    outils MCP                 internal/srs
                  (panneau Svelte)           (dcsmanager mcp, /api/mcp)   DCS-SR-ExternalAudio.exe
```

Ports : `7776/udp` télémétrie, `7779/tcp` événements, `7781/udp` passes du camp
de tir. `7778` appartient à DCS-BIOS et n'est jamais utilisé.

## Côté DCS

`dcsmanager install-lua` installe :

- `Scripts/Hooks/dcsmanager-range.lua`
- `Config/dcsmanager-range.cfg` (créé une fois, les éditions suivantes sont
  conservées)

Éditer ensuite `Saved Games\DCS\Config\dcsmanager-range.cfg` :

```lua
dcsmanager_range_enabled = true
dcsmanager_range_host = "127.0.0.1"
dcsmanager_range_udp_port = 7781

dcsmanager_range = {
  name = "Camp d'entraînement",
  center = { lat = 42.300000, lng = 41.700000 },
  radius = 3000, -- mètres (convertis en kilomètres pour MOOSE)
  goodHitM = 50,
  scoreDistanceM = 1000,
  trackRockets = true,
  targets = {
    { name = "Target 1", lat = 42.301000, lng = 41.701000 },
  },
  strafePits = {
    -- { targets = { "Strafe Target 1" }, boxLength = 1000, boxWidth = 300,
    --   heading = 0, inverseHeading = false, goodPass = 20, foulLine = 100 },
  },
}
```

Le hook est chargé par DCS à chaque mission. MOOSE vivant dans l'état mission,
le hook injecte un bootstrap avec `net.dostring_in("mission", …)` jusqu'à ce que
MOOSE et `RANGE` soient disponibles. Les hooks n'ayant pas d'API de timer, le
hook `Hooks/dcsmanager.lua` du gestionnaire appelle `DCSM_RANGE_POLL` depuis son
callback `onSimulationFrame`, et le hook du camp de tir limite les tentatives à
une toutes les 15 secondes. L'état mission construit le JSON ; le hook garde le
socket UDP LuaSocket. Si une version de DCS interdit ce pont, copier le bootstrap
de `Hooks/dcsmanager-range.lua` dans la mission en DO SCRIPT (le code entre
`local CFG = __CFG__` et `return "ok"`), avec la table de configuration en clair.

Correspondance des notes : `SHACK`/`EXCELLENT` → excellent, `GOOD` → good,
`INEFFECTIVE` → fair, `POOR` → poor. Une passe canon invalide est une miss ;
sinon la note est dérivée du pourcentage de coups au but.

## Payload

Un objet JSON par datagramme (64 Kio maximum) :

```json
{
  "type": "range_pass",
  "session": {
    "uid": "range-1796243824-Camp",
    "name": "Weapon Practice",
    "theatre": "Caucasus",
    "aircraft": "FA-18C_hornet",
    "pilot": "Cellar"
  },
  "pass": {
    "seq": 12,
    "weaponKind": "bomb",
    "weaponName": "Mk 118",
    "targetName": "Target 1",
    "targetLat": 42.301,
    "targetLng": 41.701,
    "impactLat": 42.3011,
    "impactLng": 41.7012,
    "distanceM": 96.4,
    "bearingDeg": 178,
    "headingDeg": 271,
    "altReleaseM": 1150,
    "iasReleaseMs": 148,
    "quality": "fair",
    "missionTimeS": 812.5
  }
}
```

La validation est partagée par l'UDP et `POST /api/range/ingest` : une passe par
datagramme, `weaponKind` dans `bomb|rocket|gun`, coordonnées/distances/altitudes
bornées, `roundsHit <= roundsFired`, pourcentage recalculé côté serveur. Un
payload invalide est compté et journalisé, sans jamais faire tomber le listener.

La session est upsertée par `uid` ; la passe est unique sur `(session_id, seq)`,
donc les retransmissions sont idempotentes.

## Configuration backend

| Variable | Défaut | Rôle |
|---|---|---|
| `DCSMANAGER_RANGE_UDP_ADDR` | `127.0.0.1:7781` | Adresse d'ingestion |
| `DCSMANAGER_RANGE_UDP_ENABLED` | `true` | Active le listener (forcé off en mode serveur) |
| `DCSMANAGER_SRS_ENABLED` | `false` | Active les annonces radio |
| `DCSMANAGER_SRS_EXE` | auto-détection | Chemin de `DCS-SR-ExternalAudio.exe` |
| `DCSMANAGER_SRS_FREQ` | `251.0` | Fréquence (MHz) |
| `DCSMANAGER_SRS_MODULATION` | `AM` | `AM` ou `FM` |
| `DCSMANAGER_SRS_COALITION` | `blue` | `blue` (2), `red` (1) ou `spectators` (0) |
| `DCSMANAGER_SRS_PORT` | `5002` | Port du serveur SRS local |
| `DCSMANAGER_SRS_NAME` | `DCS Manager Range` | Nom de l'émetteur |
| `DCSMANAGER_SRS_VOLUME` | `1.0` | Volume de `0` à `1` (pas en pourcentage) |
| `DCSMANAGER_SRS_SPEED` | `1.0` | Vitesse de parole |
| `DCSMANAGER_SRS_LANG` | `fr-FR` | Culture TTS Windows |
| `DCSMANAGER_SRS_GENDER` | *(vide)* | `male`/`female` optionnel |
| `DCSMANAGER_SRS_VOICE` | *(vide)* | Voix Windows exacte (prioritaire sur langue/genre) |
| `DCSMANAGER_SRS_TTS` | `native` | `native`, `external` ou `off` |
| `DCSMANAGER_SRS_TTS_CMD` | *(vide)* | Template TTS externe avec `{text}` et `{out}` |
| `DCSMANAGER_SRS_LLM_URL` | *(vide)* | Endpoint compatible OpenAI pour reformulation |
| `DCSMANAGER_SRS_LLM_TOKEN` | *(vide)* | Jeton Bearer de cet endpoint |
| `DCSMANAGER_SRS_LLM_MODEL` | *(vide)* | Modèle (défaut `gpt-4o-mini`) |
| `DCSMANAGER_SRS_COALESCE` | `aggregate` | `off`, `latest` ou `aggregate` |
| `DCSMANAGER_SRS_MIN_GAP` | `4` | Secondes minimum entre deux annonces d'un pilote |
| `DCSMANAGER_SRS_AGGREGATE_WINDOW` | `2` | Fenêtre de regroupement d'une salve |
| `DCSMANAGER_SRS_TRANSMIT_AT_TARGET` | `true` | Ajoute `-L/-O/-A` au point d'impact |
| `DCSMANAGER_SRS_TIMEOUT` | `30` | Timeout d'un appel audio externe (secondes) |
| `DCSMANAGER_SRS_ANNOUNCE` | `all` | `all`, `scored` ou `poor` |

L'auto-détection cherche dans `%ProgramFiles%\DCS-SimpleRadio-Standalone`,
`%ProgramFiles(x86)%` et `%LOCALAPPDATA%\Programs`.

### Chaîne d'annonce

`internal/srs` possède une file bornée (64) et un seul worker : deux annonces ne
se superposent jamais. Une file pleine abandonne l'annonce et incrémente un
compteur ; l'ingestion n'est jamais bloquée. En mode `aggregate`, les passes
d'un même pilote dans la fenêtre deviennent un seul appel (« salve de 6 passes,
distance moyenne 87 mètres »). `latest` ne garde que la dernière passe par
pilote ; `off` annonce chaque passe.

La phrase déterministe est utilisée par défaut :

```
Cellar, impact à 96 mètres, 2 heures, passe excellente.
Cellar, rafale, 12 coups sur 30, précision 40 pour cent, passe moyenne.
```

Si `DCSMANAGER_SRS_LLM_URL` est défini, un court completion (timeout 3 s,
60 jetons) peut la reformuler. Toute erreur retombe silencieusement sur la
phrase déterministe. `DCSMANAGER_SRS_TTS=external` exécute le template configuré
et passe le fichier audio avec `-i` ; sinon la voix Windows native est utilisée
avec `-t`. La ligne de commande suit la référence DCS-SimpleTextToSpeech :
`-f -m -c -p -n -h`, puis `-V` ou `-l/-g`, `-s`, `-v`, éventuellement
`-L/-O/-A`, et enfin `-t` ou `-i`.

## API REST

| Méthode | Route | Rôle |
|---|---|---|
| GET | `/api/range/overview` | Sessions, passes, CEP, distance moyenne, notes |
| GET | `/api/range/cep?groupBy=aircraft\|weapon\|pilot` | CEP par groupe |
| GET | `/api/range/sessions` | Sessions récentes avec nombre de passes |
| GET | `/api/range/sessions/{uid}` | Une session et ses passes |
| GET | `/api/range/passes` | Historique des passes |
| GET | `/api/range/bias` | Court/long, gauche/droite, par piqué et vitesse |
| GET | `/api/range/debrief?lang=fr` | Débrief instructeur déterministe |
| GET | `/api/range/status` | Compteurs du listener |
| POST | `/api/range/ingest` | Ingestion de test/fallback (desktop seulement) |
| GET | `/api/srs/status` | Configuration et compteurs de l'annonceur |
| POST | `/api/srs/test` | Émet une phrase de test (desktop seulement) |

Filtres : `aircraft`, `weapon` (`bomb|rocket|gun`), `pilot`, `days`, `from`,
`before` (millisecondes Unix ou RFC 3339), `limit`.

Le CEP est la distance médiane. Le biais décompose chaque écart en longitudinal
et latéral à partir du cap d'attaque ; rien n'est stocké, chaque filtre
recalcule.

## MCP

Deux transports partagent les mêmes outils :

- **stdio** : `dcsmanager mcp` (le gestionnaire doit tourner). Exemple OpenCode,
  Claude Desktop ou Cursor :

```json
{
  "mcpServers": {
    "dcs-range": {
      "command": "dcsmanager",
      "args": ["mcp"],
      "env": { "DCSMANAGER_MCP_API_URL": "http://127.0.0.1:8080" }
    }
  }
}
```

- **HTTP** : `POST http://<hôte>:8080/api/mcp` avec un message JSON-RPC. Si le
  desktop est exposé hors loopback, envoyer
  `Authorization: Bearer <DCSMANAGER_API_TOKEN>`. L'endpoint est masqué en mode
  serveur, comme toutes les routes desktop.

Outils : `range_overview`, `range_cep`, `range_recent_passes`,
`range_bias_analysis`, `range_debrief`. Chacun renvoie du texte JSON ; le
débrief est le même texte structuré que dans l'interface.

## Tester sans DCS

Le dépôt fournit un émetteur qui parle la même enveloppe que le hook :

```bash
node tools/send-range.mjs --kind bomb --distance 96
node tools/send-range.mjs --kind rocket --count 6 --interval 300
node tools/send-range.mjs --kind gun
```

Il cible `127.0.0.1:7781` par défaut (`--host`, `--port`, `--count`,
`--interval`). Le fallback HTTP fait la même chose :

```bash
curl -X POST http://127.0.0.1:8080/api/range/ingest \
  -H 'Content-Type: application/json' \
  -d '{"type":"range_pass","session":{"uid":"test-1","pilot":"Cellar"},"pass":{"seq":1,"weaponKind":"bomb","distanceM":96.4,"bearingDeg":90,"quality":"excellent"}}'
```

## Dépannage

- **Aucune passe dans l'interface** : chercher `DCSM-RANGE` dans
  `Logs\dcs.log`. Le hook journalise `disabled by Config/...` si la config est
  off, `no-moose` tant que MOOSE n'est pas chargé, et `no-targets` si la liste
  est vide. Le bootstrap est retenté toutes les 15 s, donc charger MOOSE en
  cours de mission fonctionne.
- **Coordonnées fausses** : `center` et `targets` sont en degrés décimaux, pas
  en X/Y de l'éditeur de mission. Utiliser l'outil de coordonnées.
- **SRS muet** : utiliser le bouton de test, vérifier `exeFound`. Le volume est
  un ratio (`1.0` = maximum), pas `100`. Le client SRS doit être connecté et
  calé sur la fréquence/modulation/coalition configurée.
- **SRS saturé ou superposé** : garder `aggregate`, augmenter `SRS_MIN_GAP`, ou
  réduire la fenêtre. La file abandonne plutôt que de bloquer DCS.
- **Outils MCP en échec** : le gestionnaire doit tourner ; vérifier
  `DCSMANAGER_MCP_API_URL` et le jeton API si l'interface est exposée hors
  loopback.
