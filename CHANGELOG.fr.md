# Changelog

[🇬🇧 English](CHANGELOG.md) | 🇫🇷 Français

Toutes les modifications notables de ce projet sont documentées dans ce fichier.
Le format suit [Keep a Changelog](https://keepachangelog.com/fr/1.1.0/) et le
projet utilise le [versionnage sémantique](https://semver.org/lang/fr/).

La timeline courante commence à 0.1.0. L’historique de développement antérieur
(0.1.0 à 2.3.0), y compris les versions 2.x jamais taggées ni publiées, est
conservé dans [CHANGELOG.legacy.fr.md](CHANGELOG.legacy.fr.md).

## [0.1.0] - 2026-12-10

Première pré-version publique : un compagnon local pour DCS World, avec un
serveur multi-utilisateurs optionnel.

### Desktop

- Télémétrie des unités, événements de jeu, joueurs et chat reçus depuis
  `Export.lua` et le hook Lua, stockés dans SQLite et servis en REST/SSE.
- Page **Flights** fusionnant les missions live et les imports `debrief.log`,
  avec recherche, filtres, détails de vol et chronologie complète du débrief.
- Page **Replay** : lecture 2D en lecture seule des échantillons de position,
  filtrage des unités, pertes, vitesse variable et résolution supérieure par
  unité.
- Page **Career** depuis le carnet de vol DCS : heures, missions, atterrissages,
  cartes favorites et heatmap d’activité sur 30 jours.
- Page **Statistiques** : pilotes, armes, appareils, balance, réseau et tendances
  mission par mission.
- **Camp de tir** noté depuis MOOSE `RANGE` : CEP 50/90, répartition des notes,
  biais systématique, commentaire LLM optionnel, TTS et annonces SRS.
- **Atterrissages** notés depuis `S_EVENT_LAND` : taux de descente, roulis et
  assiette, historique, badge entraînement, répartition des notes et annonce SRS
  réservée à l’entraînement.
- **Générateur de missions** via REST/MCP : missions `.miz` jouables et camps
  d’entraînement depuis le catalogue d’aérodromes, cibles statiques visibles,
  MOOSE optionnel et plan de vol enregistré.
- **Serveur MCP** en stdio (`dcsmanager mcp`) et HTTP (`POST /api/mcp`), avec les
  outils range, landing, flights, missions, stats et school.
- **Check-lists** : modèles, création/édition/duplication/suppression, import et
  export JSON/CSV, vue d’exécution, favoris/ordre et historique des runs.
- **Aérodromes et cartes** lus depuis les fichiers de terrain DCS installés, avec
  un jeu de secours Caucase / Allemagne Guerre froide.
- Inventaire des **modules** (possédés vs installés), bibliothèque **Mods &
  skins** avec quarantaine, restauration, import d’archives et détection des
  liveries.
- **Sauvegarde du profil** : archives portables du carnet, des bindings, options
  et scripts, planification quotidienne/hebdomadaire avec rétention, et
  restauration des mappings par appareil.
- **Réglages** regroupant l’installation DCS, les scripts Lua, les modules, les
  sauvegardes, SRS, le template MCP et le journal de debug.

### Serveur

- Serveur Docker optionnel utilisant le même binaire et le même schéma SQLite.
- Comptes, rôles, jetons personnels, journal d’audit, récupération de mot de passe
  et liens de réinitialisation SMTP optionnels.
- Envoi unidirectionnel des missions depuis le desktop, tableau de bord
  d’escadrille agrégé et filtres pilote/uploader.
- Check-lists partagées avec propriétaire/visibilité, synchronisation
  last-write-wins, tombstones et copies de conflit.
- School et Culture G : leçons, progression, quiz, classement, fiches
  encyclopédiques et modération admin avec historique de révisions.
- API Homepage et endpoint MCP serveur avec permissions `homepage:read`,
  `mcp_*`, `school:read/write` et `stats:read`.

### Côté DCS

- Fusion sûre des scripts Lua embarqués dans Saved Games, avec détection d’état
  et marqueurs permettant le retrait.
- Hooks télémétrie, événements, joueurs, chat, débrief, camp de tir et
  atterrissages.
- Bootstrap du camp de tir global ou par mission, avec garde anti-double
  notation pour les missions générées.
- Annonces SRS réservées à l’entraînement par défaut, avec allowlist et opt-out
  explicite.

### Packaging

- Un exécutable Windows autonome avec l’interface Svelte embarquée.
- Installateur Inno Setup par utilisateur, installation Lua optionnelle,
  migration des données et nettoyage à la désinstallation.
- Dossier de l’application ajouté au `PATH` utilisateur pour que
  `dcsmanager mcp` fonctionne depuis n’importe quel client MCP.
- Image Docker multi-stage et fichier Compose pour le mode serveur.
- La CI couvre formatage, vet, tests, build frontend, smoke test du binaire
  Windows, health check Docker, smoke test de l’installateur et cohérence des
  métadonnées de version.

### Corrigé

- La carte « Données & synchro » de la vue d’ensemble reflète désormais un
  serveur de synchronisation configuré, au lieu d’afficher systématiquement que
  la web app Docker n’est pas configurée.
- Flights utilise désormais la durée du débrief pour le début, la fin et la
  durée quand la session live a été interrompue, et affiche « Débrief récupéré »
  au lieu d’une session interrompue lorsqu’un débrief est disponible.
- Les kills du joueur sont comptés depuis les événements du débrief et affichés
  séparément du total de la mission. Les anciennes lignes de statistiques
  importées avec le total sont réparées au démarrage.

### Notes

- Cette version remet la ligne publique à **0.1.0**. Les numéros 2.x étaient des
  builds de test internes, jamais taggés ; leur historique est archivé.
- Les tests automatisés et le packaging passent. La validation en vol dans DCS
  reste à refaire à chaque release ; voir les notes de release pour le périmètre
  exact.
