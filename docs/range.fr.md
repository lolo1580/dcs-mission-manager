# Camp de tir - notation et annonces radio

Le camp de tir transforme les résultats MOOSE `RANGE` en carnet
d'entraînement : une ligne par passe (bombe, roquette ou canon), avec CEP, biais
systématique, débrief instructeur, outils MCP pour un agent IA et, en option,
des annonces radio temps réel via DCS-SimpleRadio-Standalone (SRS).

L'ingestion DCS est réservée au poste desktop : DCS envoie l'UDP au gestionnaire
qui tourne sur la même machine Windows, et rien n'est envoyé au serveur. Un
backend Linux peut néanmoins héberger le listener et utiliser
`dcsmanager srs-agent` sur le PC Windows pour la radio ; voir
« Backend Linux, SRS Windows ».

## Flux de données

```
Mission DCS (MOOSE RANGE)
        │  net.dostring_in("gui", …)
        ▼
Hooks/dcsmanager-range.lua  ── UDP/JSON :5005 ──►  internal/training
                                                        │
                                          SQLite range_sessions / range_passes
                                                        │
                         ┌──────────────────────────────┼──────────────────────────┐
                         ▼                              ▼                          ▼
                  /api/range/*                    outils MCP                 internal/srs
                  (panneau Svelte)           (dcsmanager mcp, /api/mcp)   DCS-SR-ExternalAudio.exe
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

Les données du range et la radio SRS sont deux choses distinctes. Une mission
est considérée comme entraînement si l'une de ces conditions est vraie :

1. son état mission définit `DCSM_TRAINING = true`. Ajouter un trigger
   **MISSION START → DO SCRIPT** :
   ```lua
   DCSM_TRAINING = true
   ```
2. son nom correspond à `dcsmanager_training_missions` (exact, insensible à la
   casse ; un `*` final signifie préfixe).

Le hook envoie `"training": true|false` dans la session. Avec **Réglages →
Radio SRS & IA → Annoncer uniquement en mission d'entraînement** (ou
`DCSMANAGER_SRS_TRAINING_ONLY=true`, le défaut), SRS reste muet pour les passes
et les atterrissages hors de ces missions. Le range continue d'être enregistré :
seule la radio est coupée. Les sessions d'entraînement affichent un badge
**Entraînement** dans la liste.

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

## Auto-test sans DCS

**Paramètres → Radio SRS & IA → Auto-test** injecte une passe bombe, roquette ou
canon. L'endpoint est `POST /api/range/simulate` :

```json
{ "kind": "bomb", "bypassSrs": true }
```

Il envoie un vrai datagramme UDP au listener, attend la ligne en SQLite, exécute
LiteLLM et Kokoro, puis envoie le résultat à SRS. La réponse contient une étape
par brique avec sa latence (`udp`, `db`, `llm`, `tts`, `srs`), le texte IA, les
tokens et le WAV généré en base64. Avec `bypassSrs=true`, l'exécutable est
ignoré et l'interface joue le WAV localement ; sinon SRS est aussi testé.
L'interface affiche les étapes et un lecteur audio. Les sessions simulées utilisent un UID `sim-`, sont volontairement masquées de
l'historique Camp de tir, du CEP et des requêtes MCP, et sont **purgées**
(passes et lignes d'audit IA incluses) immédiatement après la réponse. Une purge
au démarrage nettoie les restes d'un crash ou d'une ancienne version.

## Onglet Paramètres (recommandé)

Ouvrir **Paramètres → Radio SRS & IA**. Tout est enregistré dans
`settings.json` et appliqué immédiatement : aucune variable d'environnement,
aucun redémarrage.

- **Activer les annonces SRS**, **un commentaire IA par passe**, et
  **annoncer uniquement en mission d'entraînement**.
- Chemin de `DCS-SR-ExternalAudio.exe`, fréquence, modulation, coalition
  (`red` = `-c 1`), port SRS, nom de l'émetteur et volume.
- Moteur vocal (`http` pour Kokoro), URL, modèle, voix (`ff_siwis` /
  `am_adam`), format et jeton.
- URL, modèle (`nemotron-mini:4b`) et jeton LiteLLM.
- URL et jeton de l'agent Windows si le backend est sous Linux.
- **Tester l'annonce** émet une phrase fixe avec la configuration courante.

Les variables d'environnement restent disponibles pour le CI et les setups
avancés ; si l'une est définie explicitement, elle prioritaire sur la valeur
enregistrée.

## Configuration backend

| Variable | Défaut | Rôle |
|---|---|---|
| `DCSMANAGER_RANGE_UDP_ADDR` | `127.0.0.1:5005` | Adresse d'ingestion |
| `DCSMANAGER_RANGE_UDP_ENABLED` | `true` | Active le listener (forcé off en mode serveur) |
| `DCSMANAGER_RANGE_AI_COMMENT` | `true` | Génère une phrase IA persistée par passe |
| `DCSMANAGER_SRS_ENABLED` | `false` | Active les annonces radio |
| `DCSMANAGER_SRS_EXE` | auto-détection | Chemin de `DCS-SR-ExternalAudio.exe` |
| `DCSMANAGER_SRS_FREQ` | `251.0` | Fréquence (MHz) |
| `DCSMANAGER_SRS_MODULATION` | `AM` | `AM` ou `FM` |
| `DCSMANAGER_SRS_COALITION` | `red` | `red` (1), `blue` (2) ou `spectators` (0) |
| `DCSMANAGER_SRS_PORT` | `5002` | Port du serveur SRS local |
| `DCSMANAGER_SRS_NAME` | `DCS Manager Range` | Nom de l'émetteur |
| `DCSMANAGER_SRS_VOLUME` | `1.0` | Volume de `0` à `1` (pas en pourcentage) |
| `DCSMANAGER_SRS_SPEED` | `1.0` | Vitesse de parole |
| `DCSMANAGER_SRS_LANG` | `en-US` | Langue du texte/TTS (radio anglaise par défaut) |
| `DCSMANAGER_SRS_GENDER` | *(vide)* | `male`/`female` optionnel |
| `DCSMANAGER_SRS_VOICE` | *(vide)* | Voix Windows exacte (prioritaire sur langue/genre) |
| `DCSMANAGER_SRS_TTS` | `native` | `native`, `external`, `http` ou `off` |
| `DCSMANAGER_SRS_TTS_CMD` | *(vide)* | Template TTS externe avec `{text}` et `{out}` |
| `DCSMANAGER_SRS_TTS_URL` | *(vide)* | URL Kokoro `/v1/audio/speech` (mode `http`) |
| `DCSMANAGER_SRS_TTS_TOKEN` | *(vide)* | Jeton Bearer du TTS |
| `DCSMANAGER_SRS_TTS_MODEL` | `kokoro` | Modèle TTS |
| `DCSMANAGER_SRS_TTS_VOICE` | `am_adam` | Voix Kokoro anglaise ; voir la liste ci-dessous |
| `DCSMANAGER_SRS_TTS_FORMAT` | `wav` | Format audio demandé |
| `DCSMANAGER_SRS_TTS_TIMEOUT` | `10` | Timeout TTS (secondes) |
| `DCSMANAGER_SRS_LLM_URL` | *(vide)* | Endpoint LiteLLM `/v1` pour les commentaires IA |
| `DCSMANAGER_SRS_LLM_TOKEN` | *(vide)* | Jeton Bearer (`LITELLM_MASTER_KEY`) |
| `DCSMANAGER_SRS_LLM_MODEL` | `nemotron-mini:4b` | Modèle |
| `DCSMANAGER_SRS_LLM_TIMEOUT` | `25` | Timeout LLM (secondes ; le chargement à froid d'un 4B prend ~12 s) |
| `DCSMANAGER_SRS_LLM_MAX_TOKENS` | `60` | Tokens de complétion maximum |
| `DCSMANAGER_SRS_AGENT_URL` | *(vide)* | URL de l'agent SRS Windows (backend Linux) |
| `DCSMANAGER_SRS_AGENT_TOKEN` | *(vide)* | Jeton Bearer de l'agent |
| `DCSMANAGER_SRS_AGENT_LISTEN` | `127.0.0.1:7782` | Adresse d'écoute de l'agent |
| `DCSMANAGER_SRS_COALESCE` | `aggregate` | `off`, `latest` ou `aggregate` |
| `DCSMANAGER_SRS_MIN_GAP` | `4` | Secondes minimum entre deux annonces d'un pilote |
| `DCSMANAGER_SRS_AGGREGATE_WINDOW` | `2` | Fenêtre de regroupement d'une salve |
| `DCSMANAGER_SRS_TRANSMIT_AT_TARGET` | `true` | Ajoute `-L/-O/-A` au point d'impact |
| `DCSMANAGER_SRS_TIMEOUT` | `30` | Timeout d'un appel audio externe (secondes) |
| `DCSMANAGER_SRS_ANNOUNCE` | `all` | `all`, `scored` ou `poor` |
| `DCSMANAGER_SRS_TRAINING_ONLY` | `true` | Annoncer uniquement dans les missions marquées entraînement |

L'auto-détection cherche dans `%ProgramFiles%\DCS-SimpleRadio-Standalone`,
`%ProgramFiles(x86)%` et `%LOCALAPPDATA%\Programs`.

### Voix Kokoro

La radio est **en anglais uniquement** : le sélecteur propose des voix US et UK,
femmes et hommes, avec une courte description du timbre, et accepte toujours un
ID personnalisé. Choisir une voix US/UK règle aussi la langue du message sur
`en-US` / `en-GB`.

| Accent / type | Défaut | Exemples |
|---|---|---|
| Anglais US, femme | — | `af_heart`, `af_bella`, `af_nicole`, `af_sarah`, `af_sky`, `af_nova`, `af_jessica` |
| Anglais US, homme | `am_adam` | `am_michael`, `am_onyx`, `am_liam`, `am_eric`, `am_echo`, `am_fenrir` |
| Anglais UK, femme | — | `bf_emma`, `bf_isabella`, `bf_lily`, `bf_alice` |
| Anglais UK, homme | `bm_george` | `bm_lewis`, `bm_daniel`, `bm_fable` |

### Chaîne d'annonce

`internal/srs` possède une file bornée (64) et un seul worker : deux annonces ne
se superposent jamais. Une file pleine abandonne l'annonce et incrémente un
compteur ; l'ingestion n'est jamais bloquée. En mode `aggregate`, les passes
d'un même pilote dans la fenêtre deviennent un seul appel (« salve de 6 passes,
distance moyenne 87 mètres »). `latest` ne garde que la dernière passe par
pilote ; `off` annonce chaque passe.

La phrase déterministe est utilisée par défaut :

```
Colt 1-1, impact 96 metres, 2 o'clock, excellent pass.
Colt 1-1, strafe, 12 hits out of 30, 40 percent accuracy, fair pass.
```

Si `DCSMANAGER_SRS_LLM_URL` est défini, un court completion (timeout 3 s,
60 jetons) peut la reformuler. Toute erreur retombe silencieusement sur la
phrase déterministe. `DCSMANAGER_SRS_TTS=external` exécute le template configuré
et passe le fichier audio avec `-i` ; sinon la voix Windows native est utilisée
avec `-t`. La ligne de commande suit la référence DCS-SimpleTextToSpeech :
`-f -m -c -p -n -h`, puis `-V` ou `-l/-g`, `-s`, `-v`, éventuellement
`-L/-O/-A`, et enfin `-t` ou `-i`.

## Commentaire IA et voix

Avec `DCSMANAGER_RANGE_AI_COMMENT=true` et `DCSMANAGER_SRS_LLM_URL`, chaque passe
persistée part dans une file IA bornée (256, deux workers). Le LLM renvoie une
phrase d'instructeur courte, stockée dans `range_passes.ai_comment` avec
`ai_model`, `ai_tokens_in`, `ai_tokens_out`, `ai_latency_ms` et `ai_error`.
Chaque appel est aussi écrit dans `range_ai_calls`, exposé par
`/api/range/ai/usage`. L'UDP n'attend jamais le LLM : en cas d'échec, la phrase
déterministe est utilisée et la radio parle quand même.

Avec `DCSMANAGER_SRS_TTS=http`, la phrase part vers Kokoro
(`POST /v1/audio/speech`, `response_format=wav`). Le fichier est passé à
`DCS-SR-ExternalAudio.exe` avec `-i`. La voix par défaut est `ff_siwis` en
français, `am_adam` sinon. Un échec TTS retombe sur la voix Windows native
(`-t`).

### Backend Linux, SRS Windows

Lancer `dcsmanager srs-agent` sur le PC Windows qui possède SRS. Le backend Linux
définit `DCSMANAGER_SRS_AGENT_URL=http://<windows>:7782` et le même
`DCSMANAGER_SRS_AGENT_TOKEN` ; il envoie le texte ou le WAV en base64 avec les
coordonnées d'impact. L'agent écrit l'audio, lance
`DCS-SR-ExternalAudio.exe` et renvoie l'erreur en cas d'échec. Configurer la
fréquence, la modulation, la coalition et l'exécutable côté **agent** (ses
propres variables `DCSMANAGER_SRS_*`) ; le backend Linux n'a besoin que de l'URL
et du jeton. Garder l'agent sur le LAN, sans exposition publique.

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
| POST | `/api/range/simulate` | Auto-test : étapes UDP + DB + LLM + TTS + SRS (desktop seulement) |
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
