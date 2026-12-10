'use strict';

(function () {
  const PRIMARY = 'primary';
  const VIDEO_CODEC = 'h264';
  const AUDIO_CODEC = 'aac';

  function getSources(status) {
    const sources = Array.isArray(status?.sources)
      ? status.sources.filter(s => s && typeof s.id === 'string')
      : [];

    if (sources.some(s => s.id === PRIMARY)) {
      return sources;
    }

    return [{
      id: PRIMARY,
      label: 'Twitch / Enhanced RTMP',
      primary: true,
      state: status?.source || {},
      tracks: status?.tracks || []
    }, ...sources];
  }

  function codec(track) {
    return String(track?.codec_name || '').toLowerCase();
  }

  function tracksOf(source, kind) {
    const field = kind === 'video' ? 'video_order' : 'audio_order';

    return (Array.isArray(source?.tracks) ? source.tracks : [])
      .filter(t =>
        t &&
        t.codec_type === kind &&
        Number.isInteger(t[field]) &&
        t[field] >= 0
      )
      .slice()
      .sort((a, b) => a[field] - b[field]);
  }

  function trackOption(track, kind) {
    const video = kind === 'video';
    const order = video ? track.video_order : track.audio_order;
    const name = video ? 'Vidéo' : 'Audio';
    const supported = codec(track) === (
      video ? VIDEO_CODEC : AUDIO_CODEC
    );

    const parts = [
      `${name} ${order + 1}`,
      codec(track).toUpperCase() || 'Codec inconnu'
    ];

    if (video && track.width > 0 && track.height > 0) {
      parts.push(`${track.width} × ${track.height}`);
    }

    if (!video) {
      if (Number(track.sample_rate) > 0) {
        parts.push(`${Number(track.sample_rate) / 1000} kHz`);
      }

      if (track.channels > 0) {
        parts.push(`${track.channels} ${track.channels > 1 ? 'canaux' : 'canal'}`);
      }
    }

    if (!supported) {
      parts.push('Non compatible');
    }

    return {
      value: String(order),
      label: parts.join(' · '),
      disabled: !supported
    };
  }

  function trackOptions(tracks, kind, selected) {
    const options = tracks.map(track => trackOption(track, kind));

    if (kind === 'audio') {
      options.push({
        value: '-1',
        label: 'Sans audio',
        disabled: false
      });
    }

    if (selected === null) {
      options.unshift({
        value: '',
        label: 'Aucune piste compatible détectée',
        disabled: true
      });
    } else if (!options.some(o => o.value === String(selected))) {
      options.unshift({
        value: String(selected),
        label: `${kind === 'video' ? 'Vidéo' : 'Audio'} ${selected + 1} · Indisponible`,
        disabled: true
      });
    }

    return options;
  }

  function buildModel(status, sourceID, previous = {}) {
    const sources = getSources(status);

    const source = sources.find(s => s.id === sourceID) || null;

    const online = source?.state?.online === true;
    const probeError = String(source?.state?.probe_error || '');

    const videos = tracksOf(source, 'video');
    const audios = tracksOf(source, 'audio');

    const supportedVideos = videos.filter(t => codec(t) === VIDEO_CODEC);
    const supportedAudios = audios.filter(t => codec(t) === AUDIO_CODEC);

    let videoOrder = Number.isInteger(previous.videoOrder)
      ? previous.videoOrder : null;

    let audioOrder = Number.isInteger(previous.audioOrder)
      ? previous.audioOrder : null;

    // Choose defaults only until a selection exists.
    // Never replace a previously chosen track automatically.
    if (online && !probeError && supportedVideos.length) {
      if (videoOrder === null) {
        videoOrder = supportedVideos[0].video_order;
      }

      if (audioOrder === null) {
        audioOrder = supportedAudios.length
          ? supportedAudios[0].audio_order
          : -1;
      }
    }

    const video = supportedVideos.find(
      t => t.video_order === videoOrder
    ) || null;

    const audio = supportedAudios.find(
      t => t.audio_order === audioOrder
    ) || null;

    const sourceOptions = sources.map(s => ({
      value: s.id,
      label: `${s.label || s.id} · ${
        s.state?.online ? 'En ligne' : 'Hors ligne'
      }`,
      disabled: false
    }));

    if (!source) {
      sourceOptions.push({
        value: sourceID,
        label: `${sourceID} · Indisponible`,
        disabled: false
      });
    }

    let warning = '';

    if (!online) {
      warning = 'Source hors ligne. La sélection est conservée.';
    } else if (probeError) {
      warning = 'Analyse des pistes indisponible : ' + probeError;
    } else if (!supportedVideos.length) {
      warning = 'Aucune piste vidéo H.264 compatible.';
    } else if (!video) {
      warning = 'La piste vidéo sélectionnée est indisponible ou incompatible.';
    } else if (audioOrder !== -1 && !audio) {
      warning = 'La piste audio sélectionnée est indisponible ou incompatible.';
    }

    const ready = online &&
      !probeError &&
      video !== null &&
      (audioOrder === -1 || audio !== null);

    return {
      sourceID,
      source,
      online,
      ready,
      warning,
      video,
      audio,
      videoOrder,
      audioOrder,
      sourceOptions,
      videoOptions: trackOptions(videos, 'video', videoOrder),
      audioOptions: trackOptions(audios, 'audio', audioOrder),
      selection: ready ? {
        source_id: sourceID,
        video_track: videoOrder,
        audio_track: audioOrder
      } : null
    };
  }

  function sameSelection(a, b) {
    return Boolean(a && b &&
      a.source_id === b.source_id &&
      a.video_track === b.video_track &&
      a.audio_track === b.audio_track);
  }

  function playerURL(selection, embedded = false, muted = true) {
    const query = new URLSearchParams({
      source_id: selection.source_id,
      video_track: String(selection.video_track),
      audio_track: String(selection.audio_track),
      muted: muted ? '1' : '0'
    });

    if (embedded) {
      query.set('embed', '1');
    }

    return '/live.html?' + query.toString();
  }

  function videoDimensions(track) {
    const width = Number(track?.width);
    const height = Number(track?.height);

    if (Number.isFinite(width) &&
        Number.isFinite(height) &&
        width > 0 && height > 0) {
      return { width, height };
    }

    return { width: 640, height: 360 };
  }

  function popupDimensions(track, availableWidth, availableHeight) {
    const size = videoDimensions(track);

    const maxWidth = Math.max(
      1, (Number(availableWidth) || 1280) - 80
    );

    const maxHeight = Math.max(
      1, (Number(availableHeight) || 800) - 120
    );

    const scale = Math.min(
      1,
      maxWidth / size.width,
      maxHeight / size.height
    );

    return {
      width: Math.max(1, Math.floor(size.width * scale)),
      height: Math.max(1, Math.floor(size.height * scale))
    };
  }

  // Node.js tests use the same selection logic as the browser.
  if (typeof module !== 'undefined' && module.exports) {
    module.exports = {
      getSources,
      tracksOf,
      trackOption,
      buildModel,
      sameSelection,
      playerURL,
      videoDimensions,
      popupDimensions
    };
    return;
  }

  const panel = document.getElementById('sourceLivePanel');
  const sourceSelect = document.getElementById('sourceLiveSource');
  const videoSelect = document.getElementById('sourceLiveVideo');
  const audioSelect = document.getElementById('sourceLiveAudio');
  const statusBadge = document.getElementById('sourceLiveStatus');
  const warningBox = document.getElementById('sourceLiveWarning');
  const info = document.getElementById('sourceLiveInfo');

  const placeholder = document.getElementById('sourceLivePlayerArea');
  const placeholderTitle = document.getElementById('sourceLivePlaceholderTitle');
  const placeholderText = document.getElementById('sourceLivePlaceholderText');
  const frameHost = document.getElementById('sourceLiveFrameHost');
  const toggleButton = document.getElementById('sourceLiveToggle');
  const soundButton = document.getElementById('sourceLiveSound');
  const windowButton = document.getElementById('sourceLiveWindow');
  const playbackStatus = document.getElementById('sourceLivePlaybackStatus');

  const selections = new Map();

  let requestedSelection = null;
  let frame = null;
  let preferredMuted = true;

  let latestStatus = null;
  let sourceID = PRIMARY;
  let model = null;

  function syncOptions(select, options, value) {
    const signature = JSON.stringify(options);

    // Keep existing DOM elements when the catalogue is unchanged.
    if (select.dataset.optionsSignature !== signature) {
      const fragment = document.createDocumentFragment();

      for (const option of options) {
        const element = document.createElement('option');

        element.value = option.value;
        element.textContent = option.label;
        element.disabled = option.disabled;

        fragment.appendChild(element);
      }

      select.replaceChildren(fragment);
      select.dataset.optionsSignature = signature;
    }

    const desired = value === null ? '' : String(value);

    if (select.value !== desired) {
      select.value = desired;
    }
  }

  function detachFrame() {
    if (!frame) return;

    const old = frame;

    frame = null;

    // Removing the iframe destroys its browsing context.
    // The existing player and HTTP stream are then released.
    old.remove();
  }

  function stopPlayer() {
    requestedSelection = null;
    preferredMuted = true;
    detachFrame();
  }

  function frameAudio() {
    try {
      return frame?.contentWindow?.SourceLiveAudio || null;
    } catch (_) {
      return null;
    }
  }

  function syncFrameSize() {
    if (!frame) return;

    const size = videoDimensions(model?.video);
    const ratio = size.width / size.height;

    frame.style.aspectRatio = size.width + ' / ' + size.height;

    // Keep portrait previews reasonably sized inside the WebUI.
    frame.style.maxWidth = Math.min(120, 65 * ratio) + 'vh';
  }

  function createFrame() {
    if (frame || !requestedSelection) return;

    const element = document.createElement('iframe');

    element.className = 'source-live-frame';
    element.title = 'Visualisation directe de la source OBS';
    element.referrerPolicy = 'no-referrer';
    element.setAttribute('allow', 'autoplay');

    element.addEventListener('load', () => {
      if (frame === element) renderPlayer();
    });

    element.src = playerURL(
      requestedSelection,
      true,
      preferredMuted
    );

    frame = element;

    syncFrameSize();

    frameHost.appendChild(element);
  }

  function setText(element, value) {
    if (element.textContent !== value) {
      element.textContent = value;
    }
  }

  function renderPlayer() {
    if (!panel) return;

    let message = 'Lecteur arrêté.';

    if (requestedSelection) {
      if (model?.ready) {
        if (sameSelection(model.selection, requestedSelection)) {
          createFrame();
          syncFrameSize();
          message = 'Connexion ou reconnexion au flux en direct…';
        } else {
          stopPlayer();
          message = 'Sélection modifiée. Relance la visualisation.';
        }
      } else {
        detachFrame();
        message = 'En attente du retour de la source et des pistes sélectionnées.';
      }
    }

    const audio = frameAudio();

    let playback = null;

    if (audio) {
      try {
        playback = audio.getState();

        preferredMuted = requestedSelection.audio_track === -1 ||
          playback.muted === true;

        if (playback.playing) {
          message = 'Lecture en direct.';
        }
      } catch (_) {
        playback = null;
      }
    }

    toggleButton.disabled = !requestedSelection && !model?.ready;

    toggleButton.className = requestedSelection
      ? 'danger' : 'success';

    setText(
      toggleButton,
      requestedSelection ? '■ Arrêter' : '▶ Visualiser'
    );

    soundButton.disabled = !frame ||
      !playback ||
      requestedSelection?.audio_track === -1;

    setText(
      soundButton,
      preferredMuted ? 'Activer le son' : 'Couper le son'
    );

    windowButton.disabled = !model?.ready;

    frameHost.classList.toggle('hidden', !frame);
    placeholder.classList.toggle('hidden', Boolean(frame));

    setText(
      placeholderTitle,
      requestedSelection
        ? 'Visualisation en attente'
        : 'Visualisation désactivée'
    );

    setText(
      placeholderText,
      requestedSelection
        ? 'Reprise automatique lorsque les pistes seront disponibles.'
        : 'Aucun processus de lecture demandé.'
    );

    setText(playbackStatus, message);
  }

  function togglePlayer() {
    if (requestedSelection) {
      stopPlayer();
    } else if (model?.ready) {
      requestedSelection = { ...model.selection };
      preferredMuted = true;
    }

    renderPlayer();
  }

  function toggleSound() {
    if (!requestedSelection ||
        requestedSelection.audio_track === -1) return;

    const audio = frameAudio();

    if (!audio) return;

    try {
      preferredMuted = audio.setMuted(!audio.getState().muted);
    } catch (_) {
      return;
    }

    renderPlayer();
  }

  function openIndependentWindow() {
    if (!model?.ready) return;

    const size = popupDimensions(
      model.video,
      window.screen.availWidth,
      window.screen.availHeight
    );

    const features = [
      'popup=yes',
      'noopener',
      'width=' + size.width,
      'height=' + size.height,
      'resizable=yes'
    ].join(',');

    window.open(
      playerURL(model.selection, false, false),
      '_blank',
      features
    );
  }

  function update(status) {
    if (!panel) return;

    latestStatus = status;

    model = buildModel(
      status,
      sourceID,
      selections.get(sourceID) || {}
    );

    selections.set(sourceID, {
      videoOrder: model.videoOrder,
      audioOrder: model.audioOrder
    });

    syncOptions(sourceSelect, model.sourceOptions, sourceID);
    syncOptions(videoSelect, model.videoOptions, model.videoOrder);
    syncOptions(audioSelect, model.audioOptions, model.audioOrder);

    statusBadge.className = 'badge ' + (
      model.online ? 'live' : 'off'
    );

    statusBadge.textContent = model.online
      ? 'EN LIGNE' : 'HORS LIGNE';

    warningBox.textContent = model.warning;
    warningBox.classList.toggle('hidden', !model.warning);

    const details = [];

    if (model.video?.width > 0 && model.video?.height > 0) {
      details.push(`${model.video.width} × ${model.video.height}`);
    }

    if (model.video) {
      details.push('H.264');
    }

    if (model.audioOrder === -1) {
      details.push('Sans audio');
    } else if (model.audio) {
      details.push('AAC');
    }

    if (model.ready) {
      details.push('Compatible avec le lecteur direct');
    }

    info.textContent = details.join(' · ');

    renderPlayer();
  }

  function changeTrack(field, select) {
    if (select.value === '') return;

    const option = select.selectedOptions[0];

    if (!option || option.disabled) return;

    const value = Number(select.value);

    if (!Number.isInteger(value)) return;

    if (model?.[field] === value) return;

    stopPlayer();

    selections.set(sourceID, {
      ...selections.get(sourceID),
      [field]: value
    });

    update(latestStatus);
  }

  if (panel) {
    sourceSelect.addEventListener('change', () => {
      if (sourceID === sourceSelect.value) return;

      stopPlayer();

      sourceID = sourceSelect.value;
      update(latestStatus);
    });

    videoSelect.addEventListener('change', () => {
      changeTrack('videoOrder', videoSelect);
    });

    audioSelect.addEventListener('change', () => {
      changeTrack('audioOrder', audioSelect);
    });

    toggleButton.addEventListener('click', togglePlayer);
    soundButton.addEventListener('click', toggleSound);
    windowButton.addEventListener('click', openIndependentWindow);

    window.addEventListener('pagehide', () => {
      stopPlayer();
    });

    window.addEventListener('pageshow', event => {
      if (event.persisted) renderPlayer();
    });

    update(null);
  }

  window.SourceLivePanel = {
    update,
    popupDimensions,
    getSelection() {
      return model?.selection
        ? { ...model.selection }
        : null;
    },
    getModel() {
      return model;
    }
  };
})();
