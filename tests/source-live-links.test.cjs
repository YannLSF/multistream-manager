'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');

const {
  validToken,
  validSelection,
  validLink,
  normalizeLinks,
  publicURL,
  describeLink
} = require('../web/source-live-links.js');

const TOKEN_A = 'A'.repeat(43);
const TOKEN_B = 'B'.repeat(42) + 'A';

function link(overrides = {}) {
  return {
    token: TOKEN_A,
    selection: {
      source_id: 'primary',
      video_track: 0,
      audio_track: 0
    },
    created_at: '2026-12-10T18:00:00Z',
    ...overrides
  };
}

function fixture() {
  return {
    sources: [
      {
        id: 'primary',
        label: 'OBS Twitch',
        state: { online: true },
        tracks: [
          {
            codec_type: 'video',
            codec_name: 'h264',
            video_order: 0,
            width: 1920,
            height: 1080
          },
          {
            codec_type: 'audio',
            codec_name: 'aac',
            audio_order: 0
          }
        ]
      },
      {
        id: 'sources/portrait',
        label: 'OBS portrait',
        state: { online: true },
        tracks: [
          {
            codec_type: 'video',
            codec_name: 'h264',
            video_order: 1,
            width: 1080,
            height: 1920
          },
          {
            codec_type: 'audio',
            codec_name: 'aac',
            audio_order: 2
          }
        ]
      }
    ]
  };
}

test('canonical token validation', () => {
  assert.equal(validToken(TOKEN_A), true);
  assert.equal(validToken(TOKEN_B), true);
  assert.equal(validToken(''), false);
  assert.equal(validToken('A'.repeat(42)), false);
  assert.equal(validToken('A'.repeat(42) + 'B'), false);
  assert.equal(validToken('A'.repeat(42) + '/'), false);
  assert.equal(validToken('../' + TOKEN_A), false);
});

test('selection validation', () => {
  assert.equal(validSelection(link().selection), true);

  for (const selection of [
    null,
    {},
    { source_id: '', video_track: 0, audio_track: 0 },
    { source_id: 'primary', video_track: -1, audio_track: 0 },
    { source_id: 'primary', video_track: 0, audio_track: -2 },
    { source_id: 'primary', video_track: '0', audio_track: 0 }
  ]) {
    assert.equal(validSelection(selection), false);
  }
});

test('silent selection is valid', () => {
  assert.equal(validSelection({
    source_id: 'primary',
    video_track: 0,
    audio_track: -1
  }), true);
});

test('valid persistent link structure', () => {
  assert.equal(validLink(link()), true);

  assert.equal(
    validLink(link({ created_at: 'invalid' })),
    false
  );

  assert.equal(
    validLink(link({ token: 'invalid' })),
    false
  );
});

test('public URL uses the current origin', () => {
  assert.equal(
    publicURL(TOKEN_A, 'https://manager.example:8443'),
    'https://manager.example:8443/live/' + TOKEN_A
  );

  assert.equal(
    publicURL(TOKEN_A, 'http://127.0.0.1:18090'),
    'http://127.0.0.1:18090/live/' + TOKEN_A
  );
});

test('public URL contains only the capability token', () => {
  const url = new URL(
    publicURL(TOKEN_A, 'https://manager.example')
  );

  assert.equal(url.search, '');
  assert.equal(url.hash, '');
  assert.equal(url.pathname, '/live/' + TOKEN_A);
});

test('invalid token cannot construct a public URL', () => {
  assert.throws(() =>
    publicURL('../api/status', 'https://manager.example')
  );
});

test('non HTTP protocol is rejected', () => {
  assert.throws(() =>
    publicURL(TOKEN_A, 'file:///tmp/test.html')
  );
});

test('links sorted by creation date descending', () => {
  const older = link();

  const newer = link({
    token: TOKEN_B,
    created_at: '2026-12-10T19:00:00Z'
  });

  assert.deepEqual(
    normalizeLinks([older, newer]),
    [newer, older]
  );
});

test('duplicate tokens rejected', () => {
  assert.throws(() =>
    normalizeLinks([link(), link()])
  );
});

test('invalid list rejected', () => {
  assert.throws(() => normalizeLinks(null));
  assert.throws(() => normalizeLinks({}));
  assert.throws(() => normalizeLinks([{}]));
  assert.throws(() => normalizeLinks(Array(129).fill(link())));
});

test('empty list accepted', () => {
  assert.deepEqual(normalizeLinks([]), []);
});

test('primary link description', () => {
  const result = describeLink(link(), fixture());

  assert.equal(result.label, 'OBS Twitch');
  assert.equal(result.online, true);
  assert.equal(result.ready, true);

  assert.match(result.details, /1920 × 1080/);
  assert.match(result.details, /AAC/);
});

test('portrait link preserves exact track orders', () => {
  const result = describeLink(
    link({
      selection: {
        source_id: 'sources/portrait',
        video_track: 1,
        audio_track: 2
      }
    }),
    fixture()
  );

  assert.equal(result.ready, true);
  assert.equal(result.video.width, 1080);
  assert.equal(result.video.height, 1920);

  assert.match(result.details, /Vidéo 2/);
  assert.match(result.details, /Audio 3/);
});

test('silent link description', () => {
  const result = describeLink(
    link({
      selection: {
        source_id: 'primary',
        video_track: 0,
        audio_track: -1
      }
    }),
    fixture()
  );

  assert.equal(result.ready, true);
  assert.match(result.details, /Sans audio/);
});

test('offline link remains describable', () => {
  const data = fixture();

  data.sources[0].state.online = false;
  data.sources[0].tracks = [];

  const result = describeLink(link(), data);

  assert.equal(result.online, false);
  assert.equal(result.ready, false);

  assert.equal(
    result.availability,
    'SOURCE HORS LIGNE'
  );
});

test('missing source does not invalidate saved link', () => {
  const saved = link({
    selection: {
      source_id: 'sources/missing',
      video_track: 0,
      audio_track: -1
    }
  });

  const result = describeLink(saved, fixture());

  assert.equal(validLink(saved), true);
  assert.equal(result.ready, false);
  assert.equal(result.label, 'sources/missing');
});

test('missing selected track is reported unavailable', () => {
  const data = fixture();

  data.sources[0].tracks.pop();

  const result = describeLink(link(), data);

  assert.equal(result.online, true);
  assert.equal(result.ready, false);

  assert.equal(
    result.availability,
    'PISTES INDISPONIBLES'
  );
});

test('incompatible codec is reported unavailable', () => {
  const data = fixture();

  data.sources[0].tracks[0].codec_name = 'hevc';

  assert.equal(
    describeLink(link(), data).ready,
    false
  );
});

test('probe error prevents available status', () => {
  const data = fixture();

  data.sources[0].state.probe_error = 'probe failed';

  assert.equal(
    describeLink(link(), data).ready,
    false
  );
});
