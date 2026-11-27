# Replay de mission

La page **Replay** est une vue 2D en lecture seule des échantillons de position
déjà stockés par le tracker. Elle remplace la carte temps réel retirée par un
outil utilisable après le vol : trajectoires des aéronefs et véhicules, moment
où une unité a été perdue, déroulé de la sortie.

Le Replay est disponible sur le profil **desktop**. Le serveur reçoit les
événements et les débriefings des missions, mais pas les échantillons de
position ; il n'a donc pas encore de télémétrie à dessiner.

## Origine des données

Toutes les `DCSMANAGER_TRACK_INTERVAL` (3 secondes par défaut), `internal/tracker`
écrit une ligne par unité connue dans `track_positions`. Les unités détruites ou
désépawnées sont copiées dans `losses` avec leur dernière position connue.

Les échantillons sont conservés pendant `DCSMANAGER_TRACK_RETENTION` (24 heures
par défaut). Le tracker purge les lignes plus anciennes une fois par heure. La
page Replay affiche la rétention effective dans son état vide ; modifier la
variable nécessite un redémarrage.

## API

```
GET /api/missions/{id}/track?limit=4000&units=unit-1,unit-2
```

- `limit` est un budget **global** de points (100 à 20000, 4000 par défaut).
- `units` restreint éventuellement la réponse aux identifiants donnés. L'UI
  l'utilise pour recharger un appareil sélectionné avec un budget plus grand
  (`limit=12000`).
- La réponse contient la mission, `from`/`to`, les métadonnées et points par
  unité, les pertes et un drapeau `truncated`.

Les longues pistes sont décimées **côté serveur** avec un pas calculé à partir
du nombre d'échantillons de chaque unité. Le premier et le dernier point sont
toujours conservés, pour que la piste atteigne la dernière position connue. Une
mission sans échantillon renvoie un tableau `units` vide et la rétention
configurée, pas une erreur.

La route est additive : les anciens clients peuvent continuer à utiliser
`/api/history/missions`.

## Interface

- Timeline avec lecture/pause, curseur de déplacement et vitesses ×1, ×10, ×60
  et ×300.
- Une ligne par appareil, colorée par coalition ; l'ownship est plus épaisse.
- Les pertes sont dessinées par des croix.
- La légende filtre les appareils. Quand un seul appareil est visible,
  **Charger le détail** recharge ses points en haute résolution.
- Le HUD affiche le temps de mission, l'altitude, le cap et le nombre d'unités
  visibles.

## Tests

- `backend/internal/db/tracking_test.go` couvre la décimation, le budget global,
  le filtre d'unités, les missions vides et les pertes.
- `backend/internal/api/track_test.go` couvre la forme HTTP, les erreurs, le
  clamp du `limit` et le cas sans base.
- `frontend/tests/helpers.test.js` couvre la projection et l'interpolation.

## Limite

La télémétrie n'est pas envoyée au serveur en 2.2. Un Replay côté serveur
demanderait soit un envoi des positions (avec son propre budget de stockage et
sa rétention), soit une archive de snapshot attachée à la mission ; les deux sont
volontairement différés.
