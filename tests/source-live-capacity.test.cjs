const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const path = require('node:path');

const source = fs.readFileSync(
  path.join(__dirname, '../web/live.js'),
  'utf8'
);

function setup(isPublic = false) {
  const players = [];
  const timers = new Map();
  const intervals = new Map();
  const microtasks = [];
  const videoEvents = {};
  const windowEvents = {};
  const buttonEvents = {};

  let nextID = 0;

  const overlay = { hidden: true };

  const button = {
    addEventListener(name, fn) {
      buttonEvents[name] = fn;
    }
  };

  const video = {
    dataset: isPublic
      ? { public: '1', hasAudio: '1' }
      : {},
    currentTime: 0,
    paused: true,
    ended: false,
    readyState: 0,
    pause() {},
    load() {},
    removeAttribute() {},
    play() {
      return Promise.resolve();
    },
    addEventListener(name, fn) {
      videoEvents[name] = fn;
    }
  };

  const mpegts = {
    Events: {
      ERROR: 'error',
      LOADING_COMPLETE: 'complete'
    },
    ErrorTypes: {
      NETWORK_ERROR: 'NetworkError'
    },
    ErrorDetails: {
      NETWORK_STATUS_CODE_INVALID:
        'HttpStatusCodeInvalid'
    },
    isSupported: () => true,
    createPlayer() {
      const events = {};

      const player = {
        events,
        destroyed: false,
        on(name, fn) {
          events[name] = fn;
        },
        pause() {},
        unload() {},
        detachMediaElement() {},
        attachMediaElement() {},
        load() {},
        destroy() {
          this.destroyed = true;
        }
      };

      players.push(player);
      return player;
    }
  };

  const window = {
    mpegts,
    addEventListener(name, fn) {
      windowEvents[name] = fn;
    }
  };

  vm.runInNewContext(source, {
    window,
    mpegts,
    URLSearchParams,
    console,
    location: {
      search: '',
      pathname: '/live/test'
    },
    performance: {
      now: () => 0
    },
    document: {
      getElementById(id) {
        return {
          liveVideo: video,
          capacityOverlay: overlay,
          capacityRetry: button
        }[id] || null;
      }
    },
    setTimeout(fn) {
      const id = ++nextID;
      timers.set(id, fn);
      return id;
    },
    clearTimeout(id) {
      timers.delete(id);
    },
    setInterval(fn) {
      const id = ++nextID;
      intervals.set(id, fn);
      return id;
    },
    clearInterval(id) {
      intervals.delete(id);
    },
    queueMicrotask(fn) {
      microtasks.push(fn);
    }
  });

  function flush() {
    while (microtasks.length) {
      microtasks.shift()();
    }
  }

  function error(code, player = players.at(-1)) {
    player.events.error(
      'NetworkError',
      'HttpStatusCodeInvalid',
      { code }
    );
  }

  function runTimers() {
    for (const [id, fn] of [...timers]) {
      timers.delete(id);
      fn();
    }
    flush();
  }

  return {
    players,
    overlay,
    timers,
    intervals,
    flush,
    error,
    runTimers,
    retry: () => buttonEvents.click(),
    stop: () => windowEvents.pagehide()
  };
}

for (const isPublic of [false, true]) {
  const mode = isPublic ? 'public' : 'private';

  test(`${mode}: 429 displays capacity overlay`, () => {
    const h = setup(isPublic);

    h.error(429);
    h.flush();

    assert.equal(h.overlay.hidden, false);
    assert.equal(h.players[0].destroyed, true);
    assert.equal(h.intervals.size, 0);
    assert.equal(h.timers.size, 0);
  });

  test(`${mode}: 429 prevents automatic reconnect`, () => {
    const h = setup(isPublic);

    h.error(429);

    // Events emitted before deferred destruction.
    h.players[0].events.complete();
    h.error(503);

    h.flush();

    assert.equal(h.timers.size, 0);

    h.runTimers();

    assert.equal(h.players.length, 1);
    assert.equal(h.overlay.hidden, false);
  });

  test(`${mode}: manual retry starts a new player`, () => {
    const h = setup(isPublic);

    h.error(429);
    h.flush();
    h.retry();

    assert.equal(h.players.length, 2);
    assert.equal(h.overlay.hidden, true);

    // A second click must not create another player.
    h.retry();
    assert.equal(h.players.length, 2);

    // Stale errors must not affect the new player.
    h.error(429, h.players[0]);
    h.flush();

    assert.equal(h.overlay.hidden, true);
    assert.equal(h.players[1].destroyed, false);

    // A new refusal must remain visible.
    h.error(429);
    h.flush();

    assert.equal(h.overlay.hidden, false);
    assert.equal(h.timers.size, 0);
  });
}

test('ordinary HTTP 503 still reconnects', () => {
  const h = setup();

  h.error(503);
  h.flush();

  assert.equal(h.overlay.hidden, true);
  assert.equal(h.timers.size, 1);

  h.runTimers();

  assert.equal(h.players.length, 2);
});

test('pagehide prevents retry after capacity refusal', () => {
  const h = setup();

  h.error(429);
  h.flush();
  h.stop();
  h.retry();
  h.runTimers();

  assert.equal(h.players.length, 1);
  assert.equal(h.timers.size, 0);
  assert.equal(h.intervals.size, 0);
});
