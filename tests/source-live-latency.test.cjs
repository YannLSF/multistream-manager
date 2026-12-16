'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const source = fs.readFileSync(
  path.join(__dirname, '../web/live.js'),
  'utf8'
);

function initializePlayer({
  isPublic = false,
  hasAudio = true
} = {}) {
  const calls = [];

  const capacityOverlay = {
    hidden: true
  };

  const capacityRetry = {
    addEventListener() {}
  };

  const video = {
    dataset: isPublic
      ? {
          public: '1',
          hasAudio: hasAudio ? '1' : '0'
        }
      : {},

    muted: false,
    controls: false,
    paused: false,
    ended: false,
    readyState: 4,

    currentTime: 0,
    videoWidth: 640,
    videoHeight: 360,

    addEventListener() {},
    removeAttribute() {},
    load() {},
    pause() {},

    play() {
      return Promise.resolve();
    }
  };

  const player = {
    on() {},
    attachMediaElement() {},
    load() {},
    pause() {},
    unload() {},
    detachMediaElement() {},
    destroy() {}
  };

  const mpegts = {
    isSupported() {
      return true;
    },

    Events: {
      ERROR: 'error',
      LOADING_COMPLETE: 'complete'
    },

    createPlayer(mediaDataSource, config) {
      calls.push({
        mediaDataSource,
        config
      });

      return player;
    }
  };

  const window = {
    mpegts,
    addEventListener() {}
  };

  const location = {
    pathname: isPublic
      ? '/live/test-token'
      : '/live.html',

    search: isPublic
      ? ''
      : (
          '?source_id=primary' +
          '&video_track=0' +
          '&audio_track=' +
          (hasAudio ? '0' : '-1')
        )
  };

  const context = {
    window,
    mpegts,
    location,
    URLSearchParams,
    console,

    document: {
      getElementById(id) {
        if (id === 'liveVideo') {
          return video;
        }

        if (id === 'capacityOverlay') {
          return capacityOverlay;
        }

        if (id === 'capacityRetry') {
          return capacityRetry;
        }

        assert.fail('Unexpected element ID: ' + id);
      }
    },

    performance: {
      now() {
        return 0;
      }
    },

    setInterval() {
      return 1;
    },

    clearInterval() {},

    setTimeout() {
      return 1;
    },

    clearTimeout() {},

    queueMicrotask
  };

  vm.runInNewContext(
    source,
    context,
    {
      filename: 'web/live.js',
      timeout: 1000
    }
  );

  assert.equal(calls.length, 1);

  return calls[0];
}

function checkLatency(call, hasAudio, isPublic) {
  const { config, mediaDataSource } = call;

  assert.equal(
    config.liveBufferLatencyChasing,
    true
  );

  assert.equal(
    config.liveBufferLatencyMaxLatency,
    0.8
  );

  assert.equal(
    config.liveBufferLatencyMinRemain,
    0.5
  );

  assert.equal(
    config.enableStashBuffer,
    false
  );

  assert.equal(config.isLive, true);
  assert.equal(config.lazyLoad, false);

  assert.equal(
    config.autoCleanupSourceBuffer,
    true
  );

  assert.equal(
    mediaDataSource.type,
    'flv'
  );

  assert.equal(
    mediaDataSource.hasAudio,
    hasAudio
  );

  assert.equal(
    mediaDataSource.withCredentials,
    !isPublic
  );
}

test('private AAC player uses optimized latency', () => {
  const call = initializePlayer({
    hasAudio: true
  });

  checkLatency(call, true, false);

  assert.match(
    call.mediaDataSource.url,
    /audio_track=0/
  );
});

test('private silent player uses optimized latency', () => {
  const call = initializePlayer({
    hasAudio: false
  });

  checkLatency(call, false, false);

  assert.match(
    call.mediaDataSource.url,
    /audio_track=-1/
  );
});

test('public AAC player uses optimized latency', () => {
  const call = initializePlayer({
    isPublic: true,
    hasAudio: true
  });

  checkLatency(call, true, true);

  assert.equal(
    call.mediaDataSource.url,
    '/live/test-token/stream.flv'
  );
});

test('public silent player uses optimized latency', () => {
  const call = initializePlayer({
    isPublic: true,
    hasAudio: false
  });

  checkLatency(call, false, true);

  assert.equal(
    call.mediaDataSource.url,
    '/live/test-token/stream.flv'
  );
});
