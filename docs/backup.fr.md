# Sauvegarde du profil joueur

Le manager archive les parties du dossier `Saved Games` de DCS qui sont
pénibles à perdre dans un zip portable (un `manifest.json` et une arborescence
`files/`). Le même moteur sert à la page **Paramètres > Sauvegarde du profil**,
à l'API REST et aux commandes `dcsmanager backup` / `dcsmanager restore`.

## Catégories

| Id | Contenu | Par défaut |
|---|---|---|
| `logbook` | `MissionEditor/logbook.lua`, `MissionEditor/modules.lua` | oui |
| `input` | `Config/Input` (mappings de commandes) | oui |
| `config` | `Config/options.lua`, `Config/dcsmanager.cfg` | oui |
| `scripts` | `Scripts` (`Export.lua`, hooks) | oui |
| `kneeboard` | `Kneeboard` | non, volumineux |
| `missions` | `Missions` | non, volumineux |
| `mods` | `Mods`, `Mods.disabled` | non, volumineux |
| `liveries` | `Liveries` | non, volumineux |

Les archives sont stockées à côté de la base, sous `data/backups/` en portable
et dans le dossier de données de l'utilisateur pour une installation. Une
restauration écrit toujours une copie de sécurité `.prerestore.zip` de l'état
courant avant de toucher à Saved Games, et refuse de s'exécuter pendant que DCS
tourne.

## Sauvegardes automatiques

Le bloc **Sauvegarde automatique** de la même page enregistre sa planification
dans `settings.json` :

```json
{
  "backup": {
    "auto": true,
    "interval": "daily",
    "hour": 3,
    "retention": 5,
    "categories": ["logbook", "input", "config", "scripts"],
    "mappings": true,
    "lastRun": 1795811251375,
    "lastResult": "dcsmanager-auto-20261127-212731.zip: 5 file(s), 1.4 KB"
  }
}
```

- `interval` vaut `daily` ou `weekly` ; `hour` est l'heure locale (0–23).
- `retention` conserve les N archives **planifiées** les plus récentes. Les
  archives manuelles et les copies `.prerestore.zip` ne sont jamais purgées.
- `mappings` crée en plus une archive séparée de `Config/Input`.
- Une archive planifiée est marquée `auto` dans son manifeste et nommée
  `dcsmanager-auto-AAAAMMJJ-HHMMSS.zip` (mappings :
  `dcsmanager-mappings-auto-…zip`).
- Le planificateur s'exécute au démarrage puis toutes les cinq minutes. Un échec
  enregistre `lastResult` et est retenté après 30 minutes.

## Restauration des mappings par appareil

`Config/Input` contient un dossier par appareil, plus des fichiers globaux comme
`disabled.lua`. La boîte de restauration des mappings peut ne restaurer que les
appareils sélectionnés :

```
POST /api/backup/mappings/restore
{ "name": "dcsmanager-mappings-20261127-212639.zip",
  "dryRun": false,
  "aircraft": ["F-16C_50"] }
```

Quand `aircraft` est vide, toute l'archive est restaurée (fichiers racine
inclus). Quand la liste est non vide, seules les entrées
`Config/Input/<appareil sélectionné>/…` sont restaurées ; `disabled.lua` et les
autres fichiers racine sont laissés intacts. Les anciennes archives qui ne
listaient pas leurs appareils dans le manifeste voient leur liste déduite des
entrées du zip, pour que la boîte propose quand même une restauration filtrée.

## Résumé de l'API

| Méthode | Chemin | Rôle |
|---|---|---|
| `GET` | `/api/backup/categories` | Catalogue des catégories et défauts |
| `GET` | `/api/backup` | Lister les archives |
| `POST` | `/api/backup` | Créer une archive manuelle (`{categories}`) |
| `GET` | `/api/backup/settings` | Lire la planification |
| `PUT` | `/api/backup/settings` | Enregistrer la planification |
| `POST` | `/api/backup/restore` | Restaurer une archive (`{name, dryRun}`) |
| `GET` | `/api/backup/mappings` | Inventaire de `Config/Input` et des archives de mappings |
| `POST` | `/api/backup/mappings` | Créer une archive de mappings (`{aircraft}`) |
| `POST` | `/api/backup/mappings/restore` | Restaurer les mappings (`{name, dryRun, aircraft}`) |
| `GET` | `/api/backup/download/{name}` | Télécharger une archive |

Les endpoints de planification sont réservés au desktop ; les archives d'un
serveur sont gérées par son volume Docker.
