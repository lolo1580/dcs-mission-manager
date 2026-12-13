# Camp de tir - notation et débrief

Le camp de tir transforme les résultats MOOSE `RANGE` en carnet
d'entraînement : une ligne par passe (bombe, roquette ou canon), avec CEP, biais
systématique, débrief instructeur et outils MCP pour un agent IA.

L'ingestion DCS est réservée au poste desktop : DCS envoie l'UDP au gestionnaire
qui tourne sur la même machine Windows, et rien n'est envoyé au serveur.

## Flux de données

```mermaid
flowchart LR
  D[Mission DCS - MOOSE RANGE] --> H[Hooks/dcsmanager-range.lua]
  H -->|UDP/JSON :5005| T[internal/training]
  T --> DB[(range_sessions / range_passes)]
  DB --> API[/api/range/*]
  DB --> MCP[outils MCP]
```
Ports : `7776/udp` télémétrie, `7779/tcp` événements, `5005/udp` passes du camp
de tir. `7778` appartient à DCS-BIOS et n'est jamais utilisé.

## Côté DCS

`dcsmanager install-lua` installe :

- `Scripts/Hooks/dcsmanager-range.lua`
- `Config/dcsmanager-range.cfg` (créé une fois, les éditions suivantes sont
  conservées)

Le hook et le générateur sont testés avec **MOOSE 2.9.19** (`Moose.lua`,
9,87 Mo, publié le 11/10/2026). MOOSE n'affiche pas son numéro de version : le
fichier commence par `*** MOOSE GITHUB Commit Hash ID: <date>-<hash> ***`, que
DCS écrit aussi dans `dcs.log`. Si la notation s'arrête après une mise à jour de
MOOSE, relève cette ligne et vérifie que les signatures de handler ci-dessous
existent toujours.

Éditer ensuite `Saved Games\DCS\Config\dcsmanager-range.cfg` :

```lua
dcsmanager_range_enabled = true
dcsmanager_range_host = "127.0.0.1"
dcsmanager_range_udp_port = 5005

-- Missions d'entraînement : noms exacts (insensible à la casse), * pour un préfixe.
dcsmanager_training_missions = {
  "Mission d'entraînement",
  "Weapons Practice*",
}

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
socket UDP LuaSocket.

### Missions d'entraînement vs missions réelles

Les données du range et le drapeau d'entraînement sont deux choses distinctes.
Une mission est considérée comme entraînement si l'une de ces conditions est
vraie :

1. son état mission définit `DCSM_TRAINING = true`. Ajouter un trigger
   **MISSION START → DO SCRIPT** :
   ```lua
   DCSM_TRAINING = true
   ```
2. son nom correspond à `dcsmanager_training_missions` (exact, insensible à la
   casse ; un `*` final signifie préfixe).

Le hook envoie `"training": true|false` dans la session. Ce drapeau est une
métadonnée : les passes sont enregistrées pour toute mission où le range est
configuré, quel que soit le drapeau. Les sessions d'entraînement affichent un
badge **Entraînement** dans la liste. Les mêmes compteurs (CEP 50/90, écart
moyen, précision canon, nombre de passes) apparaissent sur la page **Vols**
pour toute mission ayant des passes notées, quel que soit son type ;
`/api/range/mission/{id}` les expose.

La map/théâtre ne suffit pas : une mission réelle peut utiliser le même
Caucase/Syrie. Utiliser le flag ou la liste de noms. Un ancien fichier sans
`dcsmanager_training_missions` accepte quand même le flag `DCSM_TRAINING` ; le
hook lit la config au démarrage de DCS.

Les missions d'entraînement générées (MCP/API) utilisent le même script via
`DCSM_RANGE_CONFIG` et définissent `DCSM_TRAINING = true` ; voir
[missions.fr.md](missions.fr.md).

Un script mission autonome est aussi fourni :
`dcs-lua/Missions/dcsmanager-range.lua`. L'ajouter en trigger
MISSION START → DO SCRIPT FILE. Il utilise les signatures MOOSE exactes
`function range:OnAfterImpact(From, Event, To, result, player)` et
`function range:OnAfterStrafeResult(From, Event, To, player, result)`, capture le
piqué via `S_EVENT_SHOT` et envoie sur `127.0.0.1:5005`. Ne pas le lancer en même
temps que le hook global : deux RANGE noteraient chaque passe deux fois. Si ni
LuaSocket ni le pont GUI ne sont disponibles, copier le constructeur de payload
dans la mission et désanitiser LuaSocket. Le script autonome possède sa propre
liste `CONFIG.trainingMissions` ; renseignez-la si vous n'utilisez pas la
config du hook.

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
    "pilot": "Cellar",
    "training": true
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
    "slantRangeM": 3200,
    "quality": "fair",
    "missionTimeS": 812.5
  }
}
```

`slantRangeM` est optionnel : c'est la distance de largage à la cible, utilisée
pour dériver `mils` et `moa` (1 mil = 3,43775 MOA) à la lecture. MOOSE RANGE ne
la fournit pas, donc ces champs restent à zéro pour les passes MOOSE ; une
source qui la fournit (traqueur natif) obtient l'erreur angulaire gratuitement.

La validation est partagée par l'UDP et `POST /api/range/ingest` : une passe par
datagramme, `weaponKind` dans `bomb|rocket|gun`, coordonnées/distances/altitudes
bornées, `roundsHit <= roundsFired`, pourcentage recalculé côté serveur. Un
payload invalide est compté et journalisé, sans jamais faire tomber le listener.

La session est upsertée par `uid` ; la passe est unique sur `(session_id, seq)`,
donc les retransmissions sont idempotentes.

## Exportateur natif (sans MOOSE)

`dcs-lua/Missions/dcsmanager-export.lua` note les passes bombes, roquettes et
canon à partir des événements DCS, sans MOOSE ni MIST. L'état de mission ne peut
pas ouvrir de socket : il sérialise chaque passe et appelle
`DCSM_EXPORT_SEND(json)`, exposé par `Hooks/dcsmanager-export.lua` ; le hook
envoie un lot JSON à `DCSMANAGER_EXPORTER_UDP_ADDR` (défaut
`127.0.0.1:5007`).

Mise en place :

1. `dcsmanager install-lua` installe le hook, sa config et une copie du script
   de mission dans `Scripts/DCSManager/dcsmanager-export.lua`.
2. Dans la mission, ajouter un trigger **MISSION START → DO SCRIPT FILE** vers
   ce fichier.
3. Optionnel : renseigner `DCSM_EXPORT_CONFIG.targets` avant le trigger pour
   mesurer un tir raté contre une liste de cibles connues. Sans cela, la cible
   est l'objet réellement touché ; une passe sans impact n'a pas de distance.
4. Activer l'écouteur du manager (`DCSMANAGER_EXPORTER_UDP_ENABLED=true`,
   défaut).

Ne pas faire tourner MOOSE RANGE et l'exportateur dans la même mission : deux
sources noteraient la même passe. L'exportateur écrit dans les mêmes tables avec
`source = "dcs-exporter"`.

> L'exportateur est un prototype. Il doit être validé en mission réelle (une
> passe Mk-82 et une rafale canon sur des cibles connues) avant d'être présenté
> comme une source de scoring.

## Auto-test sans DCS

`POST /api/range/simulate` injecte une passe bombe, roquette ou canon :

```json
{ "kind": "bomb" }
```

Il envoie un vrai datagramme UDP au listener, attend la ligne en SQLite et
exécute éventuellement le commentaire IA. La réponse contient une étape par
brique avec sa latence (`udp`, `db`, `llm`), le texte IA et les tokens. Les
sessions simulées utilisent un UID `sim-`, sont volontairement masquées de
l'historique du camp de tir, du CEP et des requêtes MCP, et sont **purgées**
(passes et lignes d'audit IA incluses) immédiatement après la réponse. Une purge
au démarrage nettoie les restes d'un crash ou d'une ancienne version.

## Commentaire IA (optionnel)

Quand `DCSMANAGER_RANGE_AI_COMMENT=true` et `DCSMANAGER_RANGE_LLM_URL` est
renseigné, chaque passe persistée part dans une file bornée (256, deux
travailleurs). Le LLM renvoie une courte phrase d'instructeur, stockée dans
`range_passes.ai_comment` avec `ai_model`, `ai_tokens_in`, `ai_tokens_out`,
`ai_latency_ms` et `ai_error`. Chaque appel est aussi écrit dans
`range_ai_calls`, qui alimente `/api/range/ai/usage`. Le listener UDP n'attend
jamais le LLM : un échec est enregistré dans `ai_error` et la passe garde ses
mesures. Il n'y a ni voix ni radio : le commentaire est du texte, affiché dans
la page du camp de tir et exposé par l'API et MCP.

La configuration est lue dans `settings.json` (`radio.aiComment`, `radio.llmUrl`,
`radio.llmModel`, `radio.llmToken`, `radio.lang`) ou, en priorité, dans les
variables `DCSMANAGER_RANGE_LLM_*`.

## Configuration backend

| Variable | Défaut | Rôle |
|---|---|---|
| `DCSMANAGER_RANGE_UDP_ADDR` | `127.0.0.1:5005` | Adresse d'ingestion du range |
| `DCSMANAGER_RANGE_UDP_ENABLED` | `true` | Active le listener (forcé à off en mode serveur) |
| `DCSMANAGER_RANGE_AI_COMMENT` | `true` | Génère un commentaire texte par passe |
| `DCSMANAGER_RANGE_LLM_URL` | *(vide)* | Endpoint LiteLLM `/v1` pour le commentaire |
| `DCSMANAGER_RANGE_LLM_TOKEN` | *(vide)* | Jeton Bearer |
| `DCSMANAGER_RANGE_LLM_MODEL` | `nemotron-mini:4b` | Nom du modèle |
| `DCSMANAGER_RANGE_LLM_TIMEOUT` | `25` | Délai du LLM (secondes) |
| `DCSMANAGER_RANGE_LLM_MAX_TOKENS` | `60` | Tokens de complétion maximum |
| `DCSMANAGER_RANGE_LLM_LANG` | `fr` | Langue du commentaire |

`DCSMANAGER_SRS_LLM_*` reste lu en repli pour ne pas casser un déploiement
existant.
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
| GET | `/api/range/last-session?lang=fr` | Dernière session, passes, commentaires IA et débrief |
| GET | `/api/range/ai/usage?days=30` | Appels LLM, tokens, latence et échecs |
| GET | `/api/range/status` | Compteurs d'ingestion et IA |
| POST | `/api/range/ingest` | Ingestion de test/fallback (desktop seulement) |
| POST | `/api/range/simulate` | Auto-test : étapes UDP + DB + IA optionnelle (desktop seulement) |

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
`range_bias_analysis`, `range_debrief`, `get_recent_range_passes`,
`analyze_weapon_accuracy`, `debrief_last_session` et `range_ai_usage`. Chacun
renvoie du texte JSON ; `analyze_weapon_accuracy` combine CEP 50/90, précision
canon et biais, et `debrief_last_session` renvoie la dernière session avec ses
commentaires IA.

## Tester sans DCS

Le dépôt fournit un émetteur qui parle la même enveloppe que le hook :

```bash
node tools/send-range.mjs --kind bomb --distance 96
node tools/send-range.mjs --kind rocket --count 6 --interval 300
node tools/send-range.mjs --kind gun
node tools/send-range.mjs --kind bomb --training true
```

Il cible `127.0.0.1:5005` par défaut (`--host`, `--port`, `--count`,
`--interval`, `--training`). Le fallback HTTP fait la même chose :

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
- **Gestionnaire fermé pendant une passe** : le hook écrit le JSON dans
  `Scripts/DCSManager/range-spool.jsonl` (plafond 512 Ko) et le rejoue toutes
  les 15 s. Le backend déduplique sur `(session, seq)`, donc un rejeu ne crée
  pas de doublon. `dcs.log` affiche `pass spooled` puis `spool: replayed`.
- **L'écouteur répond-il ?** La carte **État de l'ingestion** de la page du
  camp de tir montre l'adresse, les compteurs reçus/ingérés/invalides/abandonnés,
  la dernière passe et la dernière erreur. **Tester l'ingestion** injecte une
  passe dans toute la chaîne (UDP, validation, SQLite, API) sans DCS ; la ligne
  de test est purgée ensuite.
- **Coordonnées fausses** : `center` et `targets` sont en degrés décimaux, pas
  en X/Y de l'éditeur de mission. Utiliser l'outil de coordonnées.
- **Outils MCP en échec** : le gestionnaire doit tourner ; vérifier
  `DCSMANAGER_MCP_API_URL` et le jeton API si l'interface est exposée hors
  loopback.
