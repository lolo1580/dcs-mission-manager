# Atterrissages - notation du touché

Les lignes issues d'une mission d'entraînement portent un badge
**Entraînement** dans la carte du dernier touché et l'historique, pour
distinguer les vols d'entraînement des sorties réelles.

Le journal des atterrissages note chaque touché à partir de l'état de l'avion
au moment de `S_EVENT_LAND` : taux de descente, roulis, assiette et vitesse,
plus l'aérodrome rapporté par DCS. Les données sont stockées en SQLite,
affichées dans l'onglet **Atterrissages**, annoncées sur SRS et exposées aux
agents MCP.

La capture utilise le même hook que le camp de tir, mais un port UDP séparé
(`5006`). Elle fonctionne **sans MOOSE et sans le camp de tir** : le hook se
rabat sur les vecteurs d'orientation de `getPosition()`. MOOSE n'est utilisé que
s'il est déjà chargé, pour son wrapper `UNIT`.

L'ingestion DCS est réservée au poste de travail. Rien n'est envoyé au profil
serveur.

## Flux de données

```
État mission DCS (S_EVENT_LAND)
        │  net.dostring_in("gui", ...)
        ▼
Hooks/dcsmanager-range.lua ── UDP/JSON :5006 ──▶ internal/landing
                                                       │
                                             SQLite landing_scores
                                                       │
                         ┌─────────────────────────────┼──────────────────────┐
                         ▼                             ▼                      ▼
                   /api/landing/*                 outils MCP            internal/srs
                   (panneau Svelte)          (dcsmanager mcp, /api/mcp)  DCS-SR-ExternalAudio.exe
```

Ports : `7776/udp` télémétrie, `7779/tcp` événements, `5005/udp` passes du
camp de tir, `5006/udp` atterrissages.

## Côté DCS

`dcsmanager install-lua` installe `Scripts/Hooks/dcsmanager-range.lua` et
`Config/dcsmanager-range.cfg`. Le hook est chargé pour chaque mission et
enregistre un listener `world.addEventHandler` sur `S_EVENT_LAND`.

Clés d'atterrissage dans `Saved Games\DCS\Config\dcsmanager-range.cfg` :

```lua
dcsmanager_landing_enabled = true
dcsmanager_landing_udp_port = 5006

-- Missions d'entraînement : noms exacts (insensible à la casse), * pour un préfixe.
dcsmanager_training_missions = {
  "Mission d'entraînement",
  "Weapons Practice*",
}
```

Une mission est d'entraînement si elle définit `DCSM_TRAINING = true`
(MISSION START → DO SCRIPT) ou si son nom correspond à la liste. Le flag est lu
à chaque événement : un trigger de mission peut donc le définir après le
démarrage de DCS. Un ancien fichier sans liste accepte quand même le flag ; le
hook lit la config au démarrage de DCS.

`dcsmanager_range_enabled` ne contrôle que le camp de tir. Les atterrissages
continuent quand il vaut `false`, tant que `dcsmanager_landing_enabled` n'est
pas `false`. Un ancien fichier sans ces clés utilise les défauts (`true`, port
`5006`) : la mise à jour fonctionne sans édition manuelle.

Le script de mission autonome `dcs-lua/Missions/dcsmanager-range.lua` capture
aussi les atterrissages, pour les missions qui chargent déjà MOOSE. Ne le lancez
pas en même temps que le hook global : le camp de tir compterait chaque passe
deux fois et le journal recevrait deux lignes par touché.

## Charge utile

Un objet JSON par datagramme :

```json
{
  "type": "landing",
  "session": {
    "uid": "range-1796243824",
    "name": "Weapon Practice",
    "theatre": "Caucasus",
    "aircraft": "FA-18C_hornet",
    "pilot": "Cellar",
    "callsign": "Cellar",
    "startedAt": 1796243824000,
    "training": true
  },
  "landing": {
    "uid": "landing-range-1796243824-3",
    "aircraft": "FA-18C_hornet",
    "pilot": "Cellar",
    "callsign": "Cellar",
    "airfield": "Kutaisi",
    "sinkMps": 1.2,
    "rollDeg": 2.0,
    "pitchDeg": 8.0,
    "speedMps": 65.0,
    "bounced": false
  }
}
```

`uid` est unique par touché : les retransmissions sont ignorées. `sinkMps` est
positif vers le bas, déduit de la vitesse verticale au moment de l'événement.
Roulis et assiette sont en degrés ; la vitesse est la vitesse sol en m/s.
`airfield` vient du `placeDisplayName` de DCS (piste ou porte-avions).

Le hook marque `bounced` quand le même avion déclenche deux `S_EVENT_LAND` en
moins de cinq secondes. C'est une heuristique : une remise de gaz suivie d'un
touché très rapide peut être signalée, et un long flottement ne l'est pas. La
détection est par avion : un atterrissage en formation ne marque pas le second
pilote.

Bornes de validation : `sinkMps` 0-50, roulis et assiette -90..90, `speedMps`
0-1000, chaînes courtes, UID obligatoire. Les datagrammes invalides sont
comptés et journalisés, sans jamais faire tomber le listener.

## Notation

La note part de 100 :

| Critère | Pénalité |
|---|---|
| Taux de descente au-dessus de 1,0 m/s | 18 points par m/s |
| Roulis au-dessus de 3° | 4 points par degré |
| Assiette sous 2° ou au-dessus de 15° | 3 points par degré hors plage |

Le résultat est borné à 0-100 puis arrondi. Qualités :

| Note | Qualité |
|---|---|
| 90-100 | excellent |
| 75-89 | bon |
| 55-74 | moyen |
| 30-54 | à reprendre |
| 0-29 | dur |

Un touché type à 1,2 m/s et 2° de roulis donne 96. Une arrivée à 5 m/s avec 9°
de roulis tombe dans `dur`. L'échelle est volontairement simple et identique
pour tous les appareils dans ce MVP.

## Auto-test sans DCS

L'onglet Atterrissages propose **Simuler un atterrissage**, via
`POST /api/landing/simulate` :

```json
{ "sinkMps": 1.2, "rollDeg": 2, "pitchDeg": 8, "airfield": "Kutaisi" }
```

L'endpoint injecte une vraie enveloppe UDP, stocke la ligne, déclenche
l'annonce SRS et renvoie l'atterrissage enregistré avec la phrase générée. Les
lignes simulées utilisent un UID de session `sim-`, sont masquées de la vue
d'ensemble, de l'historique et des requêtes MCP, puis sont **purgées
immédiatement** après la réponse. Une purge au démarrage nettoie les restes
d'un crash ou d'une ancienne version.

## SRS

Quand SRS est activé, chaque touché est annoncé par l'annonceur existant. Avec
**Annoncer uniquement en mission d'entraînement** (défaut), un touché hors
mission d'entraînement est enregistré mais pas annoncé ; idem pour les passes
du camp de tir.

```
Colt 1-1, landing, 236 feet per minute, roll 2 degrees, Kutaisi, excellent landing.
```

Avec `DCSMANAGER_SRS_LANG=fr` :

```
Colt 1-1, atterrissage, 236 pieds par minute, roulis 2 degrés, Kutaisi, excellent atterrissage.
```

Un rebond ajoute `, avec rebond.`. L'appel utilise la même file sérialisée, la
même voix Kokoro/SAPI et le même agent Windows que l'annonceur du camp de tir ;
voir [range.fr.md](range.fr.md).

## Configuration du backend

| Variable | Défaut | Rôle |
|---|---|---|
| `DCSMANAGER_LANDING_UDP_ADDR` | `127.0.0.1:5006` | Adresse d'ingestion des atterrissages |
| `DCSMANAGER_LANDING_UDP_ENABLED` | `true` | Active le listener (forcé à l'arrêt en mode serveur) |
| `DCSMANAGER_SRS_TRAINING_ONLY` | `true` | Annoncer uniquement dans les missions d'entraînement |

Les variables SRS sont partagées avec le camp de tir ; `DCSMANAGER_SRS_ENABLED`
doit valoir `true` pour les annonces vocales.

## API REST

| Méthode | Route | Rôle |
|---|---|---|
| GET | `/api/landing/overview` | Touchés, note moyenne/meilleure, descente, roulis, qualités |
| GET | `/api/landing/recent` | Dernier touché et historique |
| GET | `/api/landing/status` | Compteurs du listener |
| POST | `/api/landing/simulate` | Auto-test (poste de travail uniquement) |

Filtres : `airfield`, `aircraft`, `pilot`, `days`, `from`, `before`
(millisecondes Unix ou RFC 3339), `limit` (défaut 50, maximum 2000).

## MCP

Les outils utilisent les transports existants (`dcsmanager mcp` en stdio ou
`POST /api/mcp`) :

- `landing_overview` - indicateurs et répartition des qualités.
- `landing_recent` - touchés récents avec descente, roulis, assiette et note.
- `get_recent_landings` - alias de `landing_recent`.

Tous acceptent `airfield`, `aircraft`, `pilot`, `days` ; les outils récents
acceptent aussi `limit` (défaut 20).

## Tester sans DCS

Le dépôt fournit un émetteur UDP :

```bash
node tools/send-landing.mjs --sink 1.2 --roll 2 --airfield Kutaisi
node tools/send-landing.mjs --sink 5.5 --roll 9 --airfield Batumi
node tools/send-landing.mjs --count 3 --interval 500
node tools/send-landing.mjs --training true
```

Il cible `127.0.0.1:5006` (`--host`, `--port`, `--count`, `--interval`).
L'auto-test HTTP est l'autre option :

```bash
curl -X POST http://127.0.0.1:8080/api/landing/simulate \
  -H 'Content-Type: application/json' \
  -d '{"sinkMps":1.2,"rollDeg":2,"pitchDeg":8,"airfield":"Kutaisi"}'
```

## Limites

- L'écart à l'axe de piste et la distance de flottement ne sont **pas** notés :
  l'événement n'expose pas la géométrie de piste. Il faudrait les données de
  piste par aérodrome.
- Le G au touché n'est pas disponible dans l'événement ; le MVP l'omet.
- Les appontages utilisent les mêmes seuils qu'une piste terrestre. Un profil
  porte-avions (plan de descente, rampe, brins) reste à faire.
- Le drapeau de rebond est une heuristique à cinq secondes, pas un vrai
  contact roues-sol.

## Dépannage

- **Aucun atterrissage dans l'interface** : cherchez les lignes `DCSM-RANGE`
  dans `Logs\dcs.log`. Le hook journalise `range and landings disabled` quand
  les deux clés sont fausses, `injection failed` quand le pont vers l'état
  mission est indisponible, `LuaSocket not found` quand il ne peut pas émettre,
  et `landing UDP connect failed` quand le port `5006` est faux ou déjà pris.
- **Hook absent** : relancez `dcsmanager install-lua`. Un
  `Config/dcsmanager-range.cfg` existant est préservé ; les défauts
  d'atterrissage s'appliquent quand même.
- **Des lignes existent mais le panneau est vide** : les lignes simulées sont
  purgées par conception ; utilisez l'émetteur ou faites un vrai touché.
- **SRS silencieux** : activez SRS dans les réglages et lancez le bouton de
  test. L'annonce d'atterrissage partage la configuration vocale du camp de tir.
- **Outils MCP en échec** : le gestionnaire doit tourner ; vérifiez
  `DCSMANAGER_MCP_API_URL` et le jeton API si l'interface est exposée hors
  boucle locale.
