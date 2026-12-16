# Ylyxium Multistream Manager v0.6.0

## Nouvelles fonctionnalités

- Visualisation en direct des sources MediaMTX.
- Sélection des pistes vidéo et audio compatibles.
- Lecteur HTTP-FLV intégré à la WebUI.
- Liens publics persistants et révocables.
- Lecture à faible latence sans transcodage.
- Gestion des ressources à la demande.
- Limite globale de quatre lecteurs simultanés.
- Reconnexion automatique après interruption.

## Correctifs

- Gestion explicite du refus de capacité HTTP 429.
- Affichage d'un message lorsque les quatre lecteurs
  disponibles sont utilisés.
- Nouvelle tentative manuelle après libération d'une place.
- Arrêt des reconnexions automatiques en cas de saturation.

## Validation

- Tests JavaScript : 61/61 lors de la validation finale.
- Tests Go et compilations Linux/Windows validés.
- Essais réels OBS Enhanced Broadcasting multipiste.
- Quatre lecteurs simultanés pendant quinze minutes.
- Test fonctionnel de saturation : 11/11.
- Surveillance de saturation : 95 échantillons,
  aucun dépassement observé.
- Aucun processus FFmpeg résiduel après fermeture.
- Latence médiane OBS réel : 1191,5 ms
  sur dix mesures dans la WebUI integree, en mode muet.
- Tests de reconnexion après interruptions de la source.

## Composants

- MediaMTX v1.21.1-enhanced-rtmp.1.
- FFmpeg 9, selon le mode de distribution.
- mpegts.js 1.8.2.

## Limitations connues

- Les pistes HEVC ne sont pas sélectionnables
  dans le lecteur HTTP-FLV actuel.
- Quatre lecteurs simultanés au maximum.
- La lecture dépend des capacités du navigateur.
- La lecture automatique avec audio peut être bloquée
  par les politiques du navigateur.

## Distribution

- Code source et Dockerfile pour construction locale.
- Archives portables Linux x64 et Windows x64,
  sous réserve de validation finale et de conformité
  des composants tiers.
- Aucune redistribution d'image Docker nonfree.
