# Générateur de missions - .miz et camps d'entraînement

Le générateur crée un fichier `.miz` DCS jouable à partir du catalogue
d'aérodromes et, pour l'entraînement, injecte le script de camp de tir DCS
Manager avec les coordonnées des cibles. Le même appel enregistre un plan de
vol dans DCS Manager, visible dans **Flights → Missions planifiées**.

Fonctionnalité réservée au poste de travail : elle écrit dans
`Saved Games\DCS\Missions` et n'est jamais exposée au profil serveur.

## Depuis un agent MCP

Le serveur `dcsmanager mcp` existant (stdio) et `/api/mcp` (HTTP) exposent :

- `create_training_mission` — un slot joueur, des cibles et le script range ;
- `create_mission` — un slot joueur, vol libre ;
- `list_mission_airfields` — noms, OACI, coordonnées et altitude ;
- `list_mission_plans` — plans récents.

Exemple de prompt :

> Crée une mission d'entraînement nommée « Syria Range », théâtre Syria,
> F/A-18C, départ Incirlik, avec trois cibles à 36.20/37.10, 36.21/37.11 et
> 36.22/37.12, good hit 50 m.

L'agent doit d'abord appeler `list_mission_airfields` pour vérifier le nom de
l'aérodrome, puis `create_training_mission`. La réponse contient le chemin du
`.miz`, sa taille, un avertissement si MOOSE manque et le plan enregistré.

## API REST

| Méthode | Route | Rôle |
|---|---|---|
| GET | `/api/missions/airfields?theatre=Syria` | Aérodromes disponibles |
| POST | `/api/missions/generate` | Génère le `.miz` et enregistre le plan |
| GET | `/api/missions/plans` | Missions planifiées récentes |

Exemple de requête :

```json
{
  "name": "Syria Range",
  "theatre": "Syria",
  "aircraft": "FA-18C_hornet",
  "airfield": "Incirlik",
  "training": true,
  "altitudeM": 2500,
  "speedMps": 180,
  "radiusM": 5000,
  "rangeName": "Syria Range",
  "targets": [
    { "name": "Target 1", "lat": 36.20, "lng": 37.10, "goodHitM": 50 },
    { "name": "Target 2", "lat": 36.21, "lng": 37.11, "goodHitM": 50 }
  ]
}
```

La mission démarre en vol au-dessus de l'aérodrome choisi, à `altitudeM`, et
met cap sur le centre du camp (moyenne des cibles). Un second point ramène à
l'aérodrome. Chaque cible reçoit un ensemble visible (bâtiment, containers et
barils) à ses coordonnées ; le briefing les liste et le menu F10 du range permet
de les marquer à la fumée.

## MOOSE et notation du range

Le script range utilise MOOSE `RANGE` : une mission d'entraînement générée ne
note les passes que si MOOSE est embarqué. Indiquez le chemin :

```env
DCSMANAGER_MOOSE_LUA=D:\DCS Mod\Tech\Moose.lua
```

Le gestionnaire cherche aussi `Saved Games\DCS\Scripts\Moose.lua`,
`Saved Games\DCS\Mods\Tech\Moose\Moose.lua` et sous l'installation DCS
détectée. Testé avec **MOOSE 2.9.19** (publié le 11/10/2026) ; MOOSE s'identifie
par un hash de commit, pas par un numéro de version, donc relève la ligne
`MOOSE GITHUB Commit Hash ID` dans `dcs.log` pour signaler un problème de
notation.
Sans MOOSE, la mission est quand même générée et jouable avec des
cibles visibles, mais la réponse contient un avertissement et la notation reste
inactive. Le trigger de départ utilise **DO SCRIPT FILE** pour exécuter
`l10n/DEFAULT/dcsmanager-range.lua`. Ce fichier définit `DCSM_TRAINING = true`,
pose `DCSM_RANGE_CONFIG`, puis exécute `dcs-lua/Missions/dcsmanager-range.lua`.
Le script est stocké en fichier volontairement : DCS tronque les grosses chaînes
DO SCRIPT, ce qui casse le chargement de MOOSE avec `'=' expected near '<eof>'`.

Le fichier MOOSE est lu localement et embarqué dans le `.miz` sous forme de ce
fichier Lua ; il n'est pas livré dans l'installeur. Un MOOSE de 9,8 Mo donne une
mission d'environ 10 Mo non compressée.

La mission générée utilise le script de mission autonome, qui a besoin d'un
transport UDP. Lancez `dcsmanager install-lua` pour que le hook fournisse le
pont GUI, et désactivez la notation **globale** du camp de tir
(`dcsmanager_range_enabled = false`) quand vous volez une mission générée :
sinon le hook et le script embarqué créeraient deux objets RANGE et noteraient
chaque passe deux fois. La partie atterrissage du hook peut rester active ;
elle maintient aussi le pont disponible.

## Fichier généré

Le `.miz` est un zip contenant :

- `mission` — un avion joueur (`Client`), route et triggers ;
- `options`, `warehouses`, `theatre` ;
- `l10n/DEFAULT/dictionary` — briefing et drapeau d'entraînement ;
- `l10n/DEFAULT/dcsmanager-range.lua` — MOOSE et le script range, chargés au
  départ par DO SCRIPT FILE (clé `mapResource` `ResKey_1`) ;
- `l10n/DEFAULT/mapResource`.

Les noms sont nettoyés. Un fichier existant n'est jamais écrasé : `Mission.miz`,
`Mission (2).miz`, etc.

## Coordonnées

Les missions DCS stockent des X/Y de carte, pas de la latitude/longitude. Le
générateur embarque les paramètres Transverse Mercator utilisés par pydcs pour
Caucasus, Nevada, Persian Gulf, Normandy, The Channel, Syria, Marianas, South
Atlantic, Sinai, Kola, Afghanistan, Iraq et Cold War Germany. Les coordonnées
d'aérodrome viennent du même catalogue que la page Aerodromes (données
embarquées + fichiers terrain DCS quand ils sont disponibles).

## Limites

- Un seul slot joueur, **F/A-18C uniquement**, avec une charge air-sol
  embarquée ; pas d'ailier IA, de menaces ni de porte-avions pour l'instant.
- Chaque cible est à la fois un objet statique visible et une coordonnée de
  notation MOOSE : un bâtiment, un container et des barils. Aucune passe de
  strafing ni menace IA n'est créée ; le menu F10 du range peut les marquer à la
  fumée.
- Départ en vol uniquement ; l'aérodrome sert de référence, pas de slot de
  piste/parking.
- La structure `.miz` vient d'un template minimal ; les fonctions complexes
  (météo, triggers, groupes multiples, scripts) ne sont pas exposées.
- MOOSE est embarqué à la génération : une mise à jour de MOOSE impose de
  régénérer la mission.
