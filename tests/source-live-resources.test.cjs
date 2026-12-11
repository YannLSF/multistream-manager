'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const source = fs.readFileSync(
  path.join(__dirname, '../web/app.js'),
  'utf8'
);

const startMarker = '// BEGIN RESOURCE DISPLAY';
const endMarker = '// END RESOURCE DISPLAY';

const start = source.indexOf(startMarker);
const end = source.indexOf(endMarker);

assert.ok(start >= 0);
assert.ok(end > start);

const renderCode = source.slice(
  start + startMarker.length,
  end
);

function render(resources) {
  const elements = new Map();

  function $(id) {
    if (!elements.has(id)) {
      elements.set(id, { textContent: '' });
    }

    return elements.get(id);
  }

  vm.runInNewContext(renderCode, {
    state: { resources },
    $,
    fmtCPU: value => value + ' %',
    fmtBytes: value => value + ' B'
  });

  return Object.fromEntries(
    Array.from(elements, ([id, element]) => [
      id,
      element.textContent
    ])
  );
}

function fixture() {
  return {
    metrics_available: true,
    metrics_complete: true,

    source_live_readers: 2,
    source_live_sampled: 2,
    source_live_max_readers: 4,

    manager: {
      cpu_percent: 1,
      rss_bytes: 100
    },

    forwards: {
      cpu_percent: 2,
      rss_bytes: 200
    },

    previews: {
      cpu_percent: 0,
      rss_bytes: 0
    },

    source_live: {
      cpu_percent: 3,
      rss_bytes: 300
    },

    total: {
      cpu_percent: 6,
      rss_bytes: 600
    },

    updated_at: '2026-12-11T12:00:00Z'
  };
}

test('complete metrics display all resource groups', () => {
  const result = render(fixture());

  assert.equal(result['#managerCPU'], '1 %');
  assert.equal(result['#forwardsCPU'], '2 %');
  assert.equal(result['#previewsCPU'], '0 %');
  assert.equal(result['#sourceLiveCPU'], '3 %');
  assert.equal(result['#sourceLiveRAM'], '300 B');
  assert.equal(result['#totalCPU'], '6 %');
  assert.equal(result['#totalRAM'], '600 B');

  assert.match(
    result['#sourceLiveResourceCount'],
    /2 \/ 4/
  );
});

test('unavailable metrics are not displayed as zero', () => {
  const data = fixture();

  data.metrics_available = false;
  data.metrics_complete = false;
  data.source_live_sampled = 0;

  const result = render(data);

  for (const prefix of [
    'manager',
    'forwards',
    'previews',
    'sourceLive',
    'total'
  ]) {
    assert.equal(result[`#${prefix}CPU`], '—');
    assert.equal(result[`#${prefix}RAM`], '—');
  }

  assert.match(
    result['#sourceLiveResourceCount'],
    /2 \/ 4/
  );
});

test('partial sample hides incomplete total', () => {
  const data = fixture();

  data.metrics_complete = false;
  data.source_live_sampled = 1;

  const result = render(data);

  assert.equal(result['#sourceLiveCPU'], '3 %');
  assert.equal(result['#totalCPU'], '—');
  assert.equal(result['#totalRAM'], '—');

  assert.match(
    result['#sourceLiveResourceCount'],
    /1\/2/
  );

  assert.match(
    result['#resourceMetricsNote'],
    /partielles/
  );
});

test('active but unmeasured readers have unavailable metrics', () => {
  const data = fixture();

  data.metrics_complete = false;
  data.source_live_sampled = 0;

  const result = render(data);

  assert.equal(result['#sourceLiveCPU'], '—');
  assert.equal(result['#sourceLiveRAM'], '—');
  assert.equal(result['#totalCPU'], '—');
});

test('idle readers display real zero measurements', () => {
  const data = fixture();

  data.source_live_readers = 0;
  data.source_live_sampled = 0;
  data.source_live = {
    cpu_percent: 0,
    rss_bytes: 0
  };

  data.total = {
    cpu_percent: 3,
    rss_bytes: 300
  };

  const result = render(data);

  assert.equal(result['#sourceLiveCPU'], '0 %');
  assert.equal(result['#sourceLiveRAM'], '0 B');

  assert.match(
    result['#sourceLiveResourceCount'],
    /0 \/ 4/
  );

  assert.equal(result['#totalCPU'], '3 %');
});

test('initial state does not invent resource measurements', () => {
  const result = render({});

  assert.equal(result['#managerCPU'], '—');
  assert.equal(result['#sourceLiveRAM'], '—');
  assert.equal(result['#totalCPU'], '—');
  assert.equal(result['#resourceUpdated'], '—');
  assert.equal(
    result['#sourceLiveResourceCount'],
    '— lecteur(s)'
  );
});
