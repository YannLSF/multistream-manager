(() => {
  'use strict';

  const video = document.getElementById('liveVideo');

  const capacityOverlay =
    document.getElementById('capacityOverlay');

  const capacityRetry =
    document.getElementById('capacityRetry');

  let capacityUnavailable = false;
  const params = new URLSearchParams(location.search);
  const publicPlayer = video.dataset.public === '1';

  const sourceID = params.get('source_id') || 'primary';
  const videoTrack = params.get('video_track') ?? '0';
  const audioTrack = params.get('audio_track') ?? '0';

  const hasAudio = publicPlayer
    ? video.dataset.hasAudio === '1'
    : audioTrack !== '-1';
  const debug = !publicPlayer && params.get('debug') === '1';

  const retryDelay = 2000;
  const stallTimeout = 15000;

  let player = null;
  let retryTimer = null;
  let watchdog = null;

  let stopped = false;
  let generation = 0;

  let preferredMuted =
    !hasAudio || (!publicPlayer && params.get('muted') === '1');

  video.controls = debug;
  video.muted = preferredMuted;

  function log(...args) {
    if (debug) {
      console.log('[Ylyxium Live]', ...args);
    }
  }

  if (!publicPlayer && params.get('embed') === '1') {
    window.SourceLiveAudio = {
      setMuted(muted) {
        preferredMuted = !hasAudio || Boolean(muted);
        video.muted = preferredMuted;
        return video.muted;
      },

      getState() {
        return {
          muted: video.muted,
          playing: !video.paused &&
            !video.ended &&
            video.readyState >= 2
        };
      }
    };
  }

  function buildStreamURL() {
    if (publicPlayer) {
      return location.pathname + '/stream.flv';
    }

    const query = new URLSearchParams({
      source_id: sourceID,
      video_track: videoTrack,
      audio_track: audioTrack
    });

    return '/api/source-live/stream?' + query.toString();
  }

  function destroyPlayer() {
    generation++;

    if (watchdog !== null) {
      clearInterval(watchdog);
      watchdog = null;
    }

    const old = player;
    player = null;

    if (old) {
      try { old.pause(); } catch (_) {}
      try { old.unload(); } catch (_) {}
      try { old.detachMediaElement(); } catch (_) {}
      try { old.destroy(); } catch (_) {}
    }

    video.pause();
    video.removeAttribute('src');
    video.load();
  }

  function scheduleReconnect(reason, currentGeneration) {
    if (
      stopped ||
      capacityUnavailable ||
      currentGeneration !== generation ||
      retryTimer !== null
    ) {
      return;
    }

    log('Reconnect:', reason);

    retryTimer = setTimeout(() => {
      retryTimer = null;

      if (!stopped && !capacityUnavailable) {
        startPlayer();
      }
    }, retryDelay);

    // Defer cleanup until the library has finished
    // dispatching its current event.
    queueMicrotask(() => {
      if (
        !stopped &&
        currentGeneration === generation
      ) {
        destroyPlayer();
      }
    });
  }

  async function tryPlayback(currentGeneration) {
    try {
      await video.play();

    } catch (error) {
      if (
        stopped ||
        currentGeneration !== generation
      ) {
        return;
      }

      if (error.name === 'NotAllowedError') {
        video.muted = true;

        log('Autoplay audio bloque, lecture muette');

        try {
          await video.play();
        } catch (secondError) {
          if (currentGeneration === generation) {
            log('Autoplay indisponible', secondError.name);
          }
        }
      } else {
        log('Erreur lecture', error.name);
      }
    }
  }

  function showCapacityUnavailable(currentGeneration) {
    if (
      stopped ||
      currentGeneration !== generation ||
      capacityUnavailable
    ) {
      return;
    }

    capacityUnavailable = true;

    if (retryTimer !== null) {
      clearTimeout(retryTimer);
      retryTimer = null;
    }

    if (watchdog !== null) {
      clearInterval(watchdog);
      watchdog = null;
    }

    if (capacityOverlay) {
      capacityOverlay.hidden = false;
    }

    log('Capacité maximale de visualisation atteinte');

    queueMicrotask(() => {
      if (
        !stopped &&
        currentGeneration === generation
      ) {
        destroyPlayer();
      }
    });
  }

  function startPlayer() {
    if (stopped) {
      return;
    }

    capacityUnavailable = false;

    if (capacityOverlay) {
      capacityOverlay.hidden = true;
    }

    destroyPlayer();

    if (
      !window.mpegts ||
      !mpegts.isSupported()
    ) {
      console.error(
        '[Ylyxium Live] Media Source Extensions unavailable'
      );
      return;
    }

    const currentGeneration = generation;

    video.muted = preferredMuted;

    let previousTime = 0;
    let lastProgress = performance.now();

    try {
      player = mpegts.createPlayer(
        {
          type: 'flv',
          isLive: true,
          hasVideo: true,
          hasAudio: hasAudio,
          withCredentials: !publicPlayer,
          url: buildStreamURL()
        },
        {
          enableWorker: false,
          enableStashBuffer: false,

          isLive: true,
          lazyLoad: false,

          liveBufferLatencyChasing: true,
          liveBufferLatencyMaxLatency: 0.8,
          liveBufferLatencyMinRemain: 0.5,

          autoCleanupSourceBuffer: true,
          autoCleanupMaxBackwardDuration: 10,
          autoCleanupMinBackwardDuration: 3
        }
      );

      player.on(
        mpegts.Events.ERROR,
        (type, detail, info) => {

          if (
            type === mpegts.ErrorTypes.NETWORK_ERROR &&
            detail ===
              mpegts.ErrorDetails.NETWORK_STATUS_CODE_INVALID &&
            Number(info?.code) === 429
          ) {
            showCapacityUnavailable(currentGeneration);
            return;
          }

          scheduleReconnect(
            type + ': ' + detail,
            currentGeneration
          );
        }
      );

      player.on(
        mpegts.Events.LOADING_COMPLETE,
        () => {
          scheduleReconnect(
            'end of stream',
            currentGeneration
          );
        }
      );

      player.attachMediaElement(video);
      player.load();

      void tryPlayback(currentGeneration);

      log('Connexion au flux');

      watchdog = setInterval(() => {
        if (
          stopped ||
          currentGeneration !== generation
        ) {
          return;
        }

        const now = performance.now();
        const currentTime = video.currentTime;

        if (
          Math.abs(currentTime - previousTime) > 0.01
        ) {
          previousTime = currentTime;
          lastProgress = now;
        }

        if (now - lastProgress > stallTimeout) {
          scheduleReconnect(
            'playback stalled',
            currentGeneration
          );
        }
      }, 1000);

    } catch (error) {
      scheduleReconnect(
        error.name || 'startup error',
        currentGeneration
      );
    }
  }

  video.addEventListener('loadedmetadata', () => {
    log(
      'Resolution:',
      video.videoWidth + 'x' + video.videoHeight
    );
  });

  video.addEventListener('playing', () => {
    log('Lecture active');
  });

  video.addEventListener('click', () => {
    if (hasAudio) {
      preferredMuted = false;
      video.muted = false;
    }

    void tryPlayback(generation);
  });

  video.addEventListener('ended', () => {
    if (player) {
      scheduleReconnect('video ended', generation);
    }
  });

  if (capacityRetry) {
    capacityRetry.addEventListener('click', () => {
      if (stopped || !capacityUnavailable) {
        return;
      }

      capacityUnavailable = false;

      if (capacityOverlay) {
        capacityOverlay.hidden = true;
      }

      log('Nouvelle tentative après refus de capacité');

      startPlayer();
    });
  }

  function stop() {
    stopped = true;

    if (retryTimer !== null) {
      clearTimeout(retryTimer);
      retryTimer = null;
    }

    destroyPlayer();
  }

  window.addEventListener('pagehide', stop);

  window.addEventListener('pageshow', event => {
    if (event.persisted) {
      stopped = false;
      startPlayer();
    }
  });

  startPlayer();
})();
