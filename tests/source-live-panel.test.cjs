'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');

const {
  buildModel,
  getSources,
  trackOption
} = require('../web/source-live-panel.js');

function fixture() {
  return {
    sources: [
      {
        id: 'primary',
        label: 'OBS Twitch',
        primary: true,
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
            codec_type: 'video',
            codec_name: 'h264',
            video_order: 1,
            width: 1280,
            height: 720
          },
          {
            codec_type: 'video',
            codec_name: 'hevc',
            video_order: 2,
            width: 1920,
            height: 1080
          },
          {
            codec_type: 'audio',
            codec_name: 'aac',
            audio_order: 0,
            sample_rate: 48000,
            channels: 2
          },
          {
            codec_type: 'audio',
            codec_name: 'aac',
            audio_order: 1,
            sample_rate: 48000,
            channels: 2
          },
          {
            codec_type: 'audio',
            codec_name: 'opus',
            audio_order: 2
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
            video_order: 0,
            width: 1080,
            height: 1920
          },
          {
            codec_type: 'audio',
            codec_name: 'aac',
            audio_order: 0
          }
        ]
      }
    ]
  };
}

test('default primary selection', () => {
  const m = buildModel(fixture(), 'primary');

  assert.equal(m.ready, true);

  assert.deepEqual(m.selection, {
    source_id: 'primary',
    video_track: 0,
    audio_track: 0
  });
});

test('secondary portrait selection', () => {
  const m = buildModel(fixture(), 'sources/portrait');

  assert.equal(m.ready, true);
  assert.equal(m.video.width, 1080);
  assert.equal(m.video.height, 1920);
});

test('independent video and audio tracks', () => {
  const m = buildModel(fixture(), 'primary', {
    videoOrder: 1,
    audioOrder: 1
  });

  assert.equal(m.ready, true);
  assert.equal(m.selection.video_track, 1);
  assert.equal(m.selection.audio_track, 1);
});

test('unsupported tracks are disabled', () => {
  const m = buildModel(fixture(), 'primary');

  assert.equal(
    m.videoOptions.find(o => o.value === '2').disabled,
    true
  );

  assert.equal(
    m.audioOptions.find(o => o.value === '2').disabled,
    true
  );
});

test('explicit incompatible selection is rejected', () => {
  const video = buildModel(fixture(), 'primary', {
    videoOrder: 2,
    audioOrder: 0
  });

  const audio = buildModel(fixture(), 'primary', {
    videoOrder: 0,
    audioOrder: 2
  });

  assert.equal(video.selection, null);
  assert.equal(audio.selection, null);
  assert.equal(video.videoOrder, 2);
  assert.equal(audio.audioOrder, 2);
});

test('silent selection remains valid', () => {
  const m = buildModel(fixture(), 'primary', {
    videoOrder: 1,
    audioOrder: -1
  });

  assert.equal(m.ready, true);
  assert.equal(m.selection.audio_track, -1);
});

test('offline source keeps the chosen tracks', () => {
  const data = fixture();

  data.sources[0].state.online = false;
  data.sources[0].tracks = [];

  const m = buildModel(data, 'primary', {
    videoOrder: 1,
    audioOrder: 1
  });

  assert.equal(m.ready, false);
  assert.equal(m.selection, null);
  assert.equal(m.videoOrder, 1);
  assert.equal(m.audioOrder, 1);

  const restored = buildModel(fixture(), 'primary', m);

  assert.equal(restored.ready, true);
  assert.equal(restored.selection.video_track, 1);
  assert.equal(restored.selection.audio_track, 1);
});

test('missing selected track is never silently replaced', () => {
  const data = fixture();

  data.sources[0].tracks = data.sources[0].tracks.filter(
    t => !(t.codec_type === 'video' && t.video_order === 1)
  );

  const m = buildModel(data, 'primary', {
    videoOrder: 1,
    audioOrder: 0
  });

  assert.equal(m.ready, false);
  assert.equal(m.videoOrder, 1);

  assert.equal(
    m.videoOptions.find(o => o.value === '1').disabled,
    true
  );
});

test('missing selected source remains selectable', () => {
  const m = buildModel(
    fixture(),
    'sources/missing',
    { videoOrder: 0, audioOrder: 0 }
  );

  assert.equal(m.ready, false);

  assert.ok(
    m.sourceOptions.some(o => o.value === 'sources/missing')
  );
});

test('probe error prevents a ready selection', () => {
  const data = fixture();

  data.sources[0].state.probe_error = 'probe failed';

  const m = buildModel(data, 'primary');

  assert.equal(m.ready, false);
  assert.equal(m.selection, null);
});

test('primary source fallback', () => {
  const sources = getSources(null);

  assert.equal(sources.length, 1);
  assert.equal(sources[0].id, 'primary');
});

test('video-only source defaults to silence', () => {
  const data = fixture();

  data.sources[0].tracks = data.sources[0].tracks.filter(
    t => t.codec_type === 'video'
  );

  const m = buildModel(data, 'primary');

  assert.equal(m.ready, true);
  assert.equal(m.selection.audio_track, -1);
});

test('stable options across identical catalogue updates', () => {
  const a = buildModel(fixture(), 'primary');
  const b = buildModel(fixture(), 'primary', a);

  assert.deepEqual(a.sourceOptions, b.sourceOptions);
  assert.deepEqual(a.videoOptions, b.videoOptions);
  assert.deepEqual(a.audioOptions, b.audioOptions);
  assert.deepEqual(a.selection, b.selection);
});

test('track label contains resolution', () => {
  const track = fixture().sources[0].tracks[0];

  assert.match(trackOption(track, 'video').label, /1920 × 1080/);
});

const {
  sameSelection,
  playerURL,
  videoDimensions,
  popupDimensions
} = require('../web/source-live-panel.js');

test('private embedded player URL', () => {
  const selection = {
    source_id: 'sources/portrait',
    video_track: 2,
    audio_track: 1
  };

  const url = new URL(
    playerURL(selection, true, true),
    'http://localhost:8090'
  );

  assert.equal(url.pathname, '/live.html');
  assert.equal(url.searchParams.get('source_id'), 'sources/portrait');
  assert.equal(url.searchParams.get('video_track'), '2');
  assert.equal(url.searchParams.get('audio_track'), '1');
  assert.equal(url.searchParams.get('embed'), '1');
  assert.equal(url.searchParams.get('muted'), '1');
});

test('independent player URL', () => {
  const url = new URL(
    playerURL({
      source_id: 'primary',
      video_track: 0,
      audio_track: 0
    }, false, false),
    'http://localhost:8090'
  );

  assert.equal(url.searchParams.has('embed'), false);
  assert.equal(url.searchParams.get('muted'), '0');
});

test('silent player URL preserves audio minus one', () => {
  const url = new URL(
    playerURL({
      source_id: 'primary',
      video_track: 0,
      audio_track: -1
    }),
    'http://localhost:8090'
  );

  assert.equal(url.searchParams.get('audio_track'), '-1');
});

test('same selection does not require player restart', () => {
  const a = {
    source_id: 'primary',
    video_track: 1,
    audio_track: 0
  };

  assert.equal(sameSelection(a, { ...a }), true);

  assert.equal(
    sameSelection(a, { ...a, audio_track: -1 }),
    false
  );

  assert.equal(
    sameSelection(a, { ...a, video_track: 0 }),
    false
  );

  assert.equal(
    sameSelection(a, { ...a, source_id: 'sources/portrait' }),
    false
  );

  assert.equal(sameSelection(a, null), false);
});

test('popup preserves native dimensions when possible', () => {
  assert.deepEqual(
    popupDimensions(
      { width: 640, height: 360 },
      1920, 1080
    ),
    { width: 640, height: 360 }
  );
});

test('portrait popup fits available screen height', () => {
  const size = popupDimensions(
    { width: 1080, height: 1920 },
    1920, 1080
  );

  assert.equal(size.height, 960);
  assert.equal(size.width, 540);
});

test('large landscape popup fits screen', () => {
  const size = popupDimensions(
    { width: 3840, height: 2160 },
    1920, 1080
  );

  assert.ok(size.width <= 1840);
  assert.ok(size.height <= 960);

  assert.ok(
    Math.abs(size.width / size.height - 16 / 9) < 0.01
  );
});

test('unknown dimensions use a safe default', () => {
  assert.deepEqual(
    videoDimensions(null),
    { width: 640, height: 360 }
  );
});

test('plural audio channels label', () => {
  assert.match(
    trackOption({
      codec_type: 'audio',
      codec_name: 'aac',
      audio_order: 0,
      channels: 2
    }, 'audio').label,
    /2 canaux/
  );
});
