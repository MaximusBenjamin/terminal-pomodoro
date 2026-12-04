// Tests for the widget's pure logic (no Scriptable APIs). Run: node --test widgets/scriptable/
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
const w = require('./tpom-widget.js');

// Heatmap of `n` days ending today (2026-12-01, a Tuesday), all zero unless set.
function heatmap(set = {}, n = 30) {
  const end = Date.UTC(2026, 11, 1);
  const out = [];
  for (let o = n - 1; o >= 0; o--) {
    const date = new Date(end - o * 86400000).toISOString().slice(0, 10);
    out.push({ date, hours: set[date] ?? 0 });
  }
  return out;
}

function stats(over = {}) {
  return {
    handle: 'maximus',
    now: { working: false },
    today: 1.5,
    week: 4.25,
    streak: { current: 3, leewayRemaining: 1, leewayPerWeek: 1 },
    heatmap: heatmap({ '2026-11-28': 2, '2026-11-29': 1, '2026-11-30': 2.75, '2026-12-01': 1.5 }),
    weekByHabit: [
      { habit: 'finance', color: '#9ece6a', daily: [0, 0, 0, 0, 0, 0, 0] },
      { habit: 'mathematics', color: '#bb9af7', daily: [2, 1, 0, 0, 0, 0, 0] },
      { habit: 'programming', color: '#ff9e64', daily: [0.75, 0.5, 0, 0, 0, 0, 0] }
    ],
    generatedAt: '2026-12-01T18:00:00.000Z',
    ...over
  };
}

test('parseParameter reads goal, handle and per-category goals', () => {
  assert.deepEqual(w.parseParameter('goal=5; handle=alice ;Mathematics=2,programming=1,5;view=Timer'), {
    handle: 'alice',
    goal: 5,
    view: 'timer',
    categoryGoals: { mathematics: 2, programming: 1 }
  });
  assert.equal(w.parseParameter('goal=4,5').goal, 4); // comma separates entries
  assert.equal(w.parseParameter('goal=4.5').goal, 4.5);
  assert.deepEqual(w.parseParameter(''), { handle: null, goal: null, view: null, categoryGoals: {} });
  assert.equal(w.parseParameter('goal=abc').goal, null);
});

test('summarize picks today per category from the Monday-based week', () => {
  const v = w.summarize(stats(), { goal: 3, categoryGoals: { mathematics: 1 }, nowKey: '2026-12-01' });
  assert.equal(v.todayIndex, 1); // Tuesday
  assert.equal(v.today, 1.5);
  assert.equal(v.progress, 0.5);
  assert.equal(v.goalMet, false);
  assert.deepEqual(
    v.categories.map((c) => [c.name, c.today, c.goal]),
    [
      ['mathematics', 1, 1],
      ['programming', 0.5, null],
      ['finance', 0, null]
    ]
  );
  assert.deepEqual(v.weekDaily, [2.75, 1.5, 0, 0, 0, 0, 0]);
  assert.equal(v.streak, 3);
  assert.equal(v.stale, false);
});

test('a cached response from an earlier tpom day does not show as today', () => {
  const v = w.summarize(stats(), { goal: 3, nowKey: '2026-12-02' });
  assert.equal(v.stale, true);
  assert.equal(v.today, 0);
  assert.equal(v.week, null);
  assert.ok(v.categories.every((c) => c.today === 0));
});

test('honestStreak drops leeway days that never bridged a studied day', () => {
  // Endpoint says 2 with nothing studied for months (two leeway days).
  assert.equal(w.honestStreak(stats({ streak: { current: 2 }, heatmap: heatmap({}) })), 0);
  // Studied Nov 28, leeway Nov 29 (bridges) and Nov 30 (yesterday, protects): all 3 count.
  assert.equal(w.honestStreak(stats({ streak: { current: 3 }, heatmap: heatmap({ '2026-11-28': 1 }) })), 3);
  // Oldest end of the run is a leeway day before any study: trimmed.
  assert.equal(w.honestStreak(stats({ streak: { current: 3 }, heatmap: heatmap({ '2026-11-29': 1, '2026-11-30': 1 }) })), 2);
  assert.equal(w.honestStreak(stats({ streak: { current: 0 } })), 0);
});

test('live timer is passed through only when working', () => {
  const live = { working: true, state: 'running', habit: 'mathematics', remainingSeconds: 600, overtimeSeconds: 0, isOvertime: false };
  assert.equal(w.summarize(stats({ now: live }), { nowKey: '2026-12-01' }).live.habit, 'mathematics');
  assert.equal(w.summarize(stats(), { nowKey: '2026-12-01' }).live, null);
});

test('quiet days order categories by all-time hours, not the alphabet', () => {
  const st = stats({
    weekByHabit: [
      { habit: 'finance', color: '#9ece6a', daily: [0, 0, 0, 0, 0, 0, 0] },
      { habit: 'japanese', color: '#e0af68', daily: [0, 0, 0, 0, 0, 0, 0] },
      { habit: 'mathematics', color: '#bb9af7', daily: [0, 0, 0, 0, 0, 0, 0] }
    ],
    habitTotals: [
      { habit: 'mathematics', hours: 200 },
      { habit: 'japanese', hours: 54 },
      { habit: 'finance', hours: 3 }
    ]
  });
  const v = w.summarize(st, { nowKey: '2026-12-01' });
  assert.deepEqual(v.categories.map((c) => c.name), ['mathematics', 'japanese', 'finance']);
});

test('shortName keeps lock-screen labels short', () => {
  assert.equal(w.shortName('mathematics'), 'Maths');
  assert.equal(w.shortName('programming'), 'Code');
  assert.equal(w.shortName('cooking'), 'Cooking');
  assert.equal(w.shortName('neuroscience'), 'Neurosc.');
  assert.equal(w.shortName(null), 'Focus');
});

test('formatting', () => {
  assert.equal(w.fmtHours(0), '0h');
  assert.equal(w.fmtHours(0.5), '30m');
  assert.equal(w.fmtHours(2), '2h');
  assert.equal(w.fmtHours(2.44), '2.4h');
  assert.equal(w.fmtClock(1063), '17:43');
  assert.equal(w.effectiveKey(new Date(2026, 11, 2, 3, 59)), '2026-12-01');
  assert.equal(w.effectiveKey(new Date(2026, 11, 2, 4, 0)), '2026-12-02');
});

test('lifetime total sums every category and levels up every 100 h', () => {
  const habitTotals = [{ habit: 'mathematics', hours: 200.1 }, { habit: 'japanese', hours: 80.2 }, { habit: 'finance', hours: 3.1 }];
  const { total } = w.summarize(stats({ habitTotals }), { nowKey: '2026-12-01' });
  assert.equal(total.hours, 283.4);
  assert.equal(total.level, 2);
  assert.ok(Math.abs(total.progress - 0.834) < 1e-9);
  assert.ok(Math.abs(total.toNext - 16.6) < 1e-9);
  // A stale cache keeps the lifetime figure; missing data is not zero hours.
  assert.equal(w.summarize(stats({ habitTotals }), { nowKey: '2026-12-02' }).total.hours, 283.4);
  assert.equal(w.summarize(stats(), {}).total, null);
});

test('level boundaries and total formatting', () => {
  assert.deepEqual(w.levelInfo(0), { hours: 0, level: 0, progress: 0, toNext: 100 });
  assert.equal(w.levelInfo(99.99).level, 0);
  assert.equal(w.levelInfo(100).level, 1);
  assert.equal(w.levelInfo(100).progress, 0);
  // Float noise from summing must not hold a reached level back.
  assert.equal(w.levelInfo(99.99999999999999).level, 1);
  assert.equal(w.fmtTotal(w.levelInfo(283.4), 1), '283.4');
  assert.equal(w.fmtTotal(w.levelInfo(283.6), 0), '284');
  assert.equal(w.fmtTotal(w.levelInfo(299.96), 1), '299.9');
  assert.equal(w.fmtTotal(w.levelInfo(299.6), 0), '299');
  assert.equal(w.fmtTotal(null, 1), '–');
});

// Just enough of Scriptable's drawing API to record the text a layout shows.
function render(family, view, v, offline = false) {
  const shown = [];
  const any = () =>
    new Proxy(function () {}, {
      get: (_, k) => (k === Symbol.toPrimitive ? () => 0 : any()),
      set: () => true,
      apply: (_, __, args) => {
        if (typeof args[0] === 'string') shown.push(args[0]);
        return any();
      },
      construct: () => any()
    });
  const node = () =>
    new Proxy(
      {},
      {
        get: (_, k) => (...args) => {
          if (k === 'addText' || k === 'drawTextInRect') shown.push(args[0]);
          return node();
        },
        set: () => true
      }
    );
  for (const name of ['Color', 'Font', 'Size', 'Point', 'Rect', 'Path', 'SFSymbol', 'DateFormatter']) globalThis[name] = any();
  globalThis.DrawContext = function () {
    return node();
  };
  globalThis.Device = { screenSize: () => ({ width: 390, height: 844 }) };
  w.buildWidget(node(), family, v, offline, view);
  return shown.filter((s) => typeof s === 'string');
}

test('view=total selects the lifetime layout on every supported size', () => {
  assert.equal(w.parseParameter('view=Total;goal=5').view, 'total');
  const v = w.summarize(stats({ habitTotals: [{ habit: 'mathematics', hours: 283.4 }] }), { nowKey: '2026-12-01' });

  assert.ok(render('accessoryInline', 'total', v).includes('283h · Lv 2'));
  const circular = render('accessoryCircular', 'total', v);
  assert.ok(circular.includes('283') && circular.includes('Lv 2'));
  for (const family of ['accessoryRectangular', 'small', 'medium']) {
    const shown = render(family, 'total', v);
    assert.ok(shown.includes('283.4h') && shown.includes('Level 2'), family);
  }
  const medium = render('medium', 'total', v);
  assert.ok(medium.includes('TODAY') && medium.includes('THIS WEEK'));
});

test('without view=total, and on the large widget, the total is not shown', () => {
  const v = w.summarize(stats({ habitTotals: [{ habit: 'mathematics', hours: 283.4 }] }), { nowKey: '2026-12-01' });
  const isTotal = (s) => /283|Level|Lv /.test(s);
  for (const family of ['accessoryInline', 'accessoryCircular', 'accessoryRectangular', 'small', 'medium']) {
    assert.ok(!render(family, null, v).some(isTotal), family);
  }
  assert.ok(!render('large', 'total', v).some(isTotal));
});
