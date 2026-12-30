// tpom widget for Scriptable (iOS). Free App Store app, no sideloading, no expiry.
//
// Shows today's hours against a daily goal, the streak, the week, per-category
// progress and the live timer. Reads the public stats endpoint
// (supabase/functions/stats): a plain GET with no key at all, so nothing secret
// lives on the phone. Only profiles on the public board are readable there.
//
// Sizes: small, medium, large (home screen) and circular, rectangular, inline
// (lock screen). Install steps: widgets/scriptable/README.md.
//
// Optional widget Parameter (long-press the widget, Edit Widget, Parameter):
//   goal=5                        daily goal in hours (overrides DAILY_GOAL_HOURS)
//   handle=someone                another public handle
//   view=total                    lifetime hours and level (all sizes but large)
//   goal=5;mathematics=2;programming=1.5   per-category daily goals

// ---- settings you may edit ------------------------------------------------
const HANDLE = 'maximus';
const STATS_URL = 'https://dqnvsgtksqhbrmqchlds.supabase.co/functions/v1/stats';
const DAILY_GOAL_HOURS = 4;
// Per-category daily goals in hours, e.g. { mathematics: 2, programming: 1.5 }.
// A category without a goal shows its hours only.
const CATEGORY_GOALS = {};
// Opened when you tap the widget. Empty string: opens this script in Scriptable.
const TAP_URL = '';
// ---------------------------------------------------------------------------

const REFRESH_MINUTES = 15; // iOS treats this as a hint; it decides the real cadence
const CACHE_FILE = 'tpom-widget-cache.json';

const C = {
  bg: '#1a1b26',
  card: '#24283b',
  fg: '#c0caf5',
  muted: '#787c99',
  dim: '#3b4261',
  accent: '#7aa2f7',
  goalDone: '#9ece6a',
  streak: '#ff9e64'
};

// ---- pure logic (also run by tpom-widget.test.mjs under node) -------------

function parseParameter(raw) {
  const out = { handle: null, goal: null, view: null, categoryGoals: {} };
  if (!raw) return out;
  for (const part of String(raw).split(/[;,\n]/)) {
    const [k, v] = part.split('=').map((s) => (s || '').trim());
    if (!k || v === undefined || v === '') continue;
    const key = k.toLowerCase();
    if (key === 'handle') out.handle = v;
    else if (key === 'view') out.view = v.toLowerCase();
    else {
      const n = Number(v.replace(',', '.'));
      if (!Number.isFinite(n) || n < 0) continue;
      if (key === 'goal') out.goal = n;
      else out.categoryGoals[key] = n;
    }
  }
  return out;
}

// Monday-based index (0..6) of a YYYY-MM-DD key.
function weekdayIndex(key) {
  const dow = new Date(`${key}T00:00:00Z`).getUTCDay();
  return dow === 0 ? 6 : dow - 1;
}

// tpom's day starts at 04:00 local time.
function effectiveKey(date) {
  const d = new Date(date.getTime() - 4 * 3600 * 1000);
  const p = (n) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
}

// The endpoint's streak counts leeway days even when no studied day follows
// them (a run of pure leeway days reads as a streak). Trim the oldest end of the
// run while those days have zero hours, so the number only counts leeway that
// actually bridged a gap between studied days.
function honestStreak(stats) {
  const raw = (stats.streak && stats.streak.current) || 0;
  const heat = stats.heatmap || [];
  if (raw <= 0 || heat.length < 2) return raw;
  const yesterday = heat.length - 2; // last entry is today
  let n = raw;
  for (let i = yesterday - raw + 1; i <= yesterday && n > 0; i++) {
    if (i < 0 || heat[i].hours > 0) break;
    n--;
  }
  return n;
}

const LEVEL_HOURS = 100;

// Lifetime hours and the level they put you in: one level per 100 h.
function levelInfo(hours) {
  const h = Math.round(Math.max(0, hours) * 100) / 100;
  const level = Math.floor(h / LEVEL_HOURS);
  const into = h - level * LEVEL_HOURS;
  return { hours: h, level, progress: into / LEVEL_HOURS, toNext: LEVEL_HOURS - into };
}

// Lifetime hours at 0 or 1 decimals, rounded but never up into a level not yet
// reached (299.96 h is still level 2, so it must not read as 300).
function fmtTotal(total, decimals) {
  if (!total) return '–';
  const step = 10 ** -decimals;
  const cap = (total.level + 1) * LEVEL_HOURS - step;
  return Math.min(total.hours, cap).toFixed(decimals);
}

function summarize(stats, opts = {}) {
  const goal = opts.goal != null ? opts.goal : DAILY_GOAL_HOURS;
  const catGoals = Object.assign({}, lowerKeys(CATEGORY_GOALS), lowerKeys(opts.categoryGoals || {}));
  const heat = stats.heatmap || [];
  const todayKey = heat.length ? heat[heat.length - 1].date : null;
  // A cached response from an earlier tpom day must not show as today.
  const stale = !!(opts.nowKey && todayKey && opts.nowKey !== todayKey);
  const idx = todayKey ? weekdayIndex(todayKey) : 0;

  const allTime = {};
  for (const t of stats.habitTotals || []) allTime[t.habit] = t.hours || 0;
  // Busiest today first; on a quiet day the categories you use most overall
  // lead, rather than an alphabetical list of zeros.
  const categories = (stats.weekByHabit || [])
    .map((w) => {
      const daily = w.daily || [];
      const week = daily.reduce((a, b) => a + b, 0);
      const today = stale ? 0 : daily[idx] || 0;
      const g = catGoals[String(w.habit).toLowerCase()];
      return { name: w.habit, color: w.color, today, week, allTime: allTime[w.habit] || 0, goal: g != null ? g : null };
    })
    .sort(
      (a, b) =>
        b.today - a.today || b.week - a.week || b.allTime - a.allTime || a.name.localeCompare(b.name)
    );

  // Seven Monday-based day totals for the current week.
  const weekDaily = [0, 0, 0, 0, 0, 0, 0];
  for (const w of stats.weekByHabit || []) (w.daily || []).forEach((h, i) => (weekDaily[i] += h));

  const today = stale ? 0 : stats.today || 0;
  const live = stats.now && stats.now.working ? stats.now : null;
  return {
    today,
    goal,
    progress: goal > 0 ? Math.min(1, today / goal) : 0,
    goalMet: goal > 0 && today >= goal,
    week: stale ? null : stats.week || 0,
    weekDaily: stale ? null : weekDaily,
    todayIndex: idx,
    streak: honestStreak(stats),
    leewayRemaining: stats.streak ? stats.streak.leewayRemaining : 0,
    categories,
    // Lifetime figure, so a stale cache still counts. Null without the data.
    total: stats.habitTotals ? levelInfo(stats.habitTotals.reduce((a, t) => a + (t.hours || 0), 0)) : null,
    live: stale ? null : live,
    generatedAt: stats.generatedAt ? new Date(stats.generatedAt) : null,
    stale
  };
}

const SHORT_NAMES = { mathematics: 'Maths', programming: 'Code', japanese: 'Japanese', finance: 'Finance', physics: 'Physics', reading: 'Reading' };

// Short, capitalised category label for the lock screen (at most 8 letters).
function shortName(name) {
  const n = String(name || 'focus').toLowerCase();
  if (SHORT_NAMES[n]) return SHORT_NAMES[n];
  const cap = n.charAt(0).toUpperCase() + n.slice(1);
  return cap.length > 8 ? cap.slice(0, 7) + '.' : cap;
}

function lowerKeys(o) {
  const out = {};
  for (const k of Object.keys(o)) out[k.toLowerCase()] = o[k];
  return out;
}

function fmtHours(h) {
  if (h == null) return '–';
  if (h > 0 && h < 1) return `${Math.round(h * 60)}m`;
  const r = Math.round(h * 10) / 10;
  return `${r % 1 === 0 ? r.toFixed(0) : r.toFixed(1)}h`;
}

function fmtClock(sec) {
  const s = Math.max(0, Math.round(sec));
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
}

// ---- Scriptable rendering -------------------------------------------------

async function loadStats(handle) {
  const fm = FileManager.local();
  const path = fm.joinPath(fm.documentsDirectory(), CACHE_FILE);
  const url = `${STATS_URL}?handle=${encodeURIComponent(handle)}`;
  try {
    const req = new Request(url);
    req.timeoutInterval = 12;
    const json = await req.loadJSON();
    const code = req.response && req.response.statusCode;
    if (code !== 200 || !json || json.error) throw new Error(json && json.error ? json.error : `HTTP ${code}`);
    fm.writeString(path, JSON.stringify(json));
    return { stats: json, offline: false, error: null };
  } catch (e) {
    if (fm.fileExists(path)) {
      try {
        return { stats: JSON.parse(fm.readString(path)), offline: true, error: String(e.message || e) };
      } catch (_) {}
    }
    return { stats: null, offline: true, error: String(e.message || e) };
  }
}


const col = (hex, a) => (a == null ? new Color(hex) : new Color(hex, a));

// Widget sizes in points by screen width (Apple's published sizes). Unknown
// screens take the next smaller known size so nothing overflows.
const SIZES = [
  // [screen width, small, medium w, medium h, large h]
  [428, 170, 364, 170, 382],
  [414, 169, 360, 169, 379],
  [390, 158, 338, 158, 354],
  [375, 155, 329, 155, 345],
  [320, 141, 292, 141, 311]
];

function familySize(family) {
  const s = Device.screenSize();
  const width = Math.min(s.width, s.height);
  const row = SIZES.find((r) => width >= r[0]) || SIZES[SIZES.length - 1];
  if (family === 'small') return { w: row[1], h: row[1] };
  if (family === 'large' || family === 'extraLarge') return { w: row[2], h: row[4] };
  // Lock screen: circular is square, rectangular about 2.2 : 1.
  const big = row[0] >= 428;
  const mid = row[0] >= 390;
  if (family === 'accessoryCircular') return { w: big ? 76 : mid ? 72 : 68, h: big ? 76 : mid ? 72 : 68 };
  if (family === 'accessoryRectangular') return { w: big ? 172 : mid ? 158 : 150, h: big ? 76 : mid ? 72 : 68 };
  return { w: row[2], h: row[3] };
}

// Type scale, shared by every size.
const T = {
  label: () => Font.semiboldRoundedSystemFont(11),
  body: () => Font.mediumRoundedSystemFont(13),
  num: () => Font.semiboldRoundedSystemFont(13),
  chip: () => Font.semiboldRoundedSystemFont(12),
  small: () => Font.mediumRoundedSystemFont(11)
};

function ctxOf(w, h) {
  const ctx = new DrawContext();
  ctx.size = new Size(w, h);
  ctx.opaque = false;
  ctx.respectScreenScale = true;
  return ctx;
}

function fillRounded(ctx, rect, r, color) {
  const p = new Path();
  p.addRoundedRect(rect, r, r);
  ctx.addPath(p);
  ctx.setFillColor(color);
  ctx.fillPath();
}

function barImage(width, height, fraction, fill, track) {
  const ctx = ctxOf(width, height);
  const r = height / 2;
  fillRounded(ctx, new Rect(0, 0, width, height), r, track);
  const f = Math.max(0, Math.min(1, fraction));
  if (f > 0) fillRounded(ctx, new Rect(0, 0, Math.max(height, width * f), height), r, fill);
  return ctx.getImage();
}

function arcPoints(cx, cy, radius, fraction) {
  const pts = [];
  const steps = Math.max(2, Math.ceil(160 * fraction));
  for (let i = 0; i <= steps; i++) {
    const a = -Math.PI / 2 + 2 * Math.PI * fraction * (i / steps);
    pts.push(new Point(cx + radius * Math.cos(a), cy + radius * Math.sin(a)));
  }
  return pts;
}

// Progress ring with round caps, the hours in the middle and the goal under it.
function ringImage(size, line, fraction, fill, track, label, sublabel, textColor, subColor) {
  const ctx = ctxOf(size, size);
  const c = size / 2;
  const radius = c - line / 2 - 1;
  const stroke = (pts, color) => {
    const p = new Path();
    p.addLines(pts);
    ctx.addPath(p);
    ctx.setStrokeColor(color);
    ctx.setLineWidth(line);
    ctx.strokePath();
  };
  stroke(arcPoints(c, c, radius, 1), track);
  const f = Math.max(0, Math.min(1, fraction));
  if (f > 0) {
    const pts = arcPoints(c, c, radius, f);
    stroke(pts, fill);
    ctx.setFillColor(fill);
    for (const pt of [pts[0], pts[pts.length - 1]]) {
      ctx.fillEllipse(new Rect(pt.x - line / 2, pt.y - line / 2, line, line));
    }
  }
  ctx.setTextAlignedCenter();
  const big = size * 0.27;
  const sub = size * 0.12;
  const block = big * 1.2 + (sublabel ? sub * 1.3 : 0);
  let y = c - block / 2;
  ctx.setFont(Font.boldRoundedSystemFont(big));
  ctx.setTextColor(textColor);
  ctx.drawTextInRect(label, new Rect(0, y, size, big * 1.25));
  if (sublabel) {
    y += big * 1.2;
    ctx.setFont(Font.semiboldRoundedSystemFont(sub));
    ctx.setTextColor(subColor || textColor);
    ctx.drawTextInRect(sublabel, new Rect(0, y, size, sub * 1.4));
  }
  return ctx.getImage();
}

function weekBarsImage(width, height, values, todayIndex, goal) {
  const ctx = ctxOf(width, height);
  const labelH = 14;
  const chartH = height - labelH - 4;
  const max = Math.max(goal || 0, ...values, 0.01);
  const gap = 8;
  const bw = (width - gap * 6) / 7;
  const days = ['M', 'T', 'W', 'T', 'F', 'S', 'S'];
  ctx.setFont(Font.semiboldRoundedSystemFont(10));
  ctx.setTextAlignedCenter();
  for (let i = 0; i < 7; i++) {
    const x = i * (bw + gap);
    fillRounded(ctx, new Rect(x, 0, bw, chartH), 5, col(C.dim, 0.35));
    const v = values[i] || 0;
    if (v > 0) {
      const h = Math.max(bw < 10 ? 4 : 8, (chartH * v) / max);
      const met = goal > 0 && v >= goal;
      fillRounded(ctx, new Rect(x, chartH - h, bw, h), 5, col(met ? C.goalDone : C.accent, i === todayIndex ? 1 : 0.7));
    }
    ctx.setTextColor(col(i === todayIndex ? C.fg : C.muted));
    ctx.drawTextInRect(days[i], new Rect(x, chartH + 4, bw, labelH));
  }
  if (goal > 0 && goal <= max) {
    const y = chartH - (chartH * goal) / max;
    for (let x = 0; x < width; x += 6) {
      fillRounded(ctx, new Rect(x, y - 0.5, 3, 1), 0.5, col(C.goalDone, 0.7));
    }
  }
  return ctx.getImage();
}

function text(stack, str, font, color, opts = {}) {
  const t = stack.addText(str);
  t.font = font;
  t.textColor = color;
  t.lineLimit = opts.lines || 1;
  if (opts.scale) t.minimumScaleFactor = opts.scale;
  return t;
}

function symbol(stack, name, size, color) {
  const s = SFSymbol.named(name);
  if (!s) return null;
  const img = stack.addImage(s.image);
  img.imageSize = new Size(size, size);
  img.tintColor = color;
  return img;
}

function hstack(parent, opts = {}) {
  const s = parent.addStack();
  s.layoutHorizontally();
  s.centerAlignContent();
  if (opts.bg) s.backgroundColor = opts.bg;
  if (opts.radius) s.cornerRadius = opts.radius;
  if (opts.pad) s.setPadding(...opts.pad);
  if (opts.size) s.size = opts.size;
  return s;
}

function vstack(parent, opts = {}) {
  const s = parent.addStack();
  s.layoutVertically();
  if (opts.size) s.size = opts.size;
  return s;
}

// Compact chip: icon + value on a card background.
function chip(parent, icon, value, iconColor, valueColor) {
  const c = hstack(parent, { bg: col(C.card), radius: 9, pad: [4, 8, 4, 9] });
  symbol(c, icon, 11, iconColor);
  c.addSpacer(4);
  text(c, value, T.chip(), valueColor || col(C.fg));
  return c;
}

function streakChip(parent, v) {
  const on = v.streak > 0;
  return chip(parent, 'flame.fill', String(v.streak), col(on ? C.streak : C.muted), col(on ? C.fg : C.muted));
}

function weekChip(parent, v) {
  return chip(parent, 'calendar', v.week == null ? '–' : fmtHours(v.week), col(C.accent), col(C.fg));
}

function offlineChip(parent, v) {
  const at = v.generatedAt ? fmtTime(v.generatedAt) : '';
  return chip(parent, 'wifi.slash', at || 'offline', col(C.streak), col(C.muted));
}

// Timer pill, tinted with the habit's colour. A running timer counts down (or up
// in overtime) by itself through a timer-style date, between widget refreshes.
function timerPill(parent, v, opts = {}) {
  const live = v.live;
  const tint = live.color || C.accent;
  const p = hstack(parent, { bg: col(tint, 0.18), radius: 11, pad: [4, 9, 4, 10] });
  const paused = live.state === 'paused';
  const over = !paused && live.isOvertime;
  symbol(p, paused ? 'pause.fill' : over ? 'plus' : 'play.fill', 10, col(tint));
  p.addSpacer(5);
  if (!opts.compact) {
    text(p, opts.short ? shortName(live.habit) : live.habit || 'focus', T.chip(), col(C.fg), { scale: 0.7 });
    p.addSpacer(6);
  }
  const base = v.generatedAt ? v.generatedAt.getTime() : Date.now();
  const font = Font.semiboldMonospacedSystemFont(12);
  if (paused) {
    if (!opts.compact) text(p, 'paused ', T.chip(), col(C.muted));
    text(p, fmtClock(live.remainingSeconds), font, col(C.muted));
  } else {
    const d = p.addDate(new Date(over ? base - live.overtimeSeconds * 1000 : base + live.remainingSeconds * 1000));
    d.applyTimerStyle();
    d.font = font;
    d.textColor = col(over ? C.streak : C.fg);
    d.lineLimit = 1;
  }
  if (!opts.compact) p.addSpacer();
  return p;
}

// One category: colour dot, name, hours, and a bar in the category's colour
// (scaled against the category goal, or else the day goal).
function categoryRow(parent, v, c, width) {
  const box = vstack(parent);
  const top = hstack(box);
  top.size = new Size(width, 0);
  const dot = top.addImage(barImage(7, 7, 1, col(c.color || C.accent), col(C.dim)));
  dot.imageSize = new Size(7, 7);
  top.addSpacer(6);
  text(top, c.name, T.body(), col(C.fg), { scale: 0.75 });
  top.addSpacer();
  const label = c.goal != null ? `${fmtHours(c.today)} / ${fmtHours(c.goal)}` : fmtHours(c.today);
  text(top, label, T.num(), col(c.today > 0 ? C.fg : C.muted));
  box.addSpacer(4);
  const denom = c.goal != null && c.goal > 0 ? c.goal : Math.max(v.goal || 0, ...v.categories.map((x) => x.today), 0.01);
  box.addImage(barImage(width, 5, c.today / denom, col(c.color || C.accent), col(c.color || C.accent, 0.16)));
}

function categoryList(parent, v, width, count) {
  const rows = v.categories.slice(0, count);
  rows.forEach((c, i) => {
    if (i > 0) parent.addSpacer();
    categoryRow(parent, v, c, width);
  });
}

function goalRing(parent, v, size) {
  const met = v.goalMet;
  const sub = v.goal > 0 ? `of ${fmtHours(v.goal)}` : 'today';
  const img = parent.addImage(
    ringImage(size, Math.max(7, size * 0.085), v.progress, col(met ? C.goalDone : C.accent), col(C.dim, 0.55),
      fmtHours(v.today), sub, col(met ? C.goalDone : C.fg), col(C.muted))
  );
  img.imageSize = new Size(size, size);
  return img;
}

function background(w) {
  const g = new LinearGradient();
  g.colors = [col('#1f2335'), col(C.bg)];
  g.locations = [0, 1];
  w.backgroundGradient = g;
}

function fmtTime(d) {
  const df = new DateFormatter();
  df.useNoDateStyle();
  df.useShortTimeStyle();
  return df.string(d);
}

const PAD = 14;

function buildSmall(w, v, offline) {
  const { h: H } = familySize('small');
  w.setPadding(PAD, PAD, PAD, PAD);
  const inner = H - PAD * 2;
  const ringSize = Math.round(inner - 22 - 8);
  const top = hstack(w);
  top.addSpacer();
  goalRing(top, v, ringSize);
  top.addSpacer();
  w.addSpacer();
  const bottom = hstack(w);
  streakChip(bottom, v);
  bottom.addSpacer();
  if (offline) offlineChip(bottom, v);
  else if (v.live) timerPill(bottom, v, { compact: true });
  else weekChip(bottom, v);
}

function buildMedium(w, v, offline) {
  const { w: W, h: H } = familySize('medium');
  w.setPadding(PAD, PAD + 2, PAD, PAD + 2);
  const innerW = W - (PAD + 2) * 2;
  const innerH = H - PAD * 2;
  const ringSize = Math.round(innerH - 24 - 8);
  const leftW = Math.max(ringSize, 116);
  const gap = 16;
  const rightW = innerW - leftW - gap;

  const row = hstack(w);
  row.topAlignContent();
  const left = vstack(row, { size: new Size(leftW, innerH) });
  const ringRow = hstack(left);
  ringRow.addSpacer();
  goalRing(ringRow, v, ringSize);
  ringRow.addSpacer();
  left.addSpacer();
  const chips = hstack(left);
  chips.addSpacer();
  streakChip(chips, v);
  chips.addSpacer(6);
  if (offline) offlineChip(chips, v);
  else weekChip(chips, v);
  chips.addSpacer();

  row.addSpacer(gap);
  const right = vstack(row, { size: new Size(rightW, innerH) });
  let avail = innerH;
  if (v.live && !offline) {
    const p = timerPill(right, v, { short: rightW < 190 });
    p.size = new Size(rightW, 24);
    right.addSpacer(10);
    avail -= 34;
  } else {
    text(right, 'TODAY BY CATEGORY', T.label(), col(C.muted));
    right.addSpacer(8);
    avail -= 21;
  }
  const rowH = 26; // 16 text + 4 gap + 5 bar, plus breathing room
  const count = Math.max(1, Math.min(v.categories.length, Math.floor((avail + 6) / (rowH + 6))));
  categoryList(right, v, rightW, count);
}

function buildLarge(w, v, offline) {
  const { w: W, h: H } = familySize('large');
  w.setPadding(PAD + 2, PAD + 2, PAD + 2, PAD + 2);
  const innerW = W - (PAD + 2) * 2;
  const roomy = H >= 375;
  const ringSize = roomy ? 118 : 100;
  const chartH = roomy ? 70 : 56;

  const top = hstack(w);
  top.topAlignContent();
  goalRing(top, v, ringSize);
  top.addSpacer(16);
  const side = vstack(top, { size: new Size(innerW - ringSize - 16, ringSize) });
  text(side, 'TODAY', T.label(), col(C.muted));
  side.addSpacer(4);
  const remaining = v.goal > 0 ? Math.max(0, v.goal - v.today) : 0;
  const msg = v.goal <= 0 ? `${fmtHours(v.today)} studied` : v.goalMet ? 'Goal reached' : `${fmtHours(remaining)} to go`;
  text(side, msg, Font.boldRoundedSystemFont(20), col(v.goalMet ? C.goalDone : C.fg), { scale: 0.7 });
  side.addSpacer();
  if (v.live && !offline) {
    const p = timerPill(side, v, { short: innerW - ringSize - 16 < 190 });
    p.size = new Size(innerW - ringSize - 16, 24);
    side.addSpacer(8);
  }
  const chips = hstack(side);
  streakChip(chips, v);
  chips.addSpacer(6);
  if (offline) offlineChip(chips, v);
  else weekChip(chips, v);
  if (v.leewayRemaining > 0 && !offline) {
    chips.addSpacer(6);
    chip(chips, 'shield.fill', String(v.leewayRemaining), col(C.goalDone), col(C.fg));
  }
  chips.addSpacer();

  w.addSpacer();
  text(w, 'TODAY BY CATEGORY', T.label(), col(C.muted));
  w.addSpacer(8);
  // Two columns, up to three rows.
  const colW = Math.floor((innerW - 18) / 2);
  const cats = v.categories.slice(0, 6);
  const grid = vstack(w);
  for (let r = 0; r < Math.ceil(cats.length / 2); r++) {
    if (r > 0) grid.addSpacer(10);
    const line = hstack(grid);
    line.topAlignContent();
    const a = vstack(line, { size: new Size(colW, 0) });
    categoryRow(a, v, cats[r * 2], colW);
    line.addSpacer(18);
    const b = vstack(line, { size: new Size(colW, 0) });
    if (cats[r * 2 + 1]) categoryRow(b, v, cats[r * 2 + 1], colW);
  }

  w.addSpacer();
  text(w, 'THIS WEEK', T.label(), col(C.muted));
  w.addSpacer(8);
  w.addImage(weekBarsImage(innerW, chartH, v.weekDaily || [0, 0, 0, 0, 0, 0, 0], v.todayIndex, v.goal));
}

// Lock screen widgets are tinted by iOS over the wallpaper, so they carry no
// colour: hierarchy comes from weight, size, opacity and SF Symbols only.
const WHITE = (a) => new Color('#ffffff', a == null ? 1 : a);

function arcRange(cx, cy, radius, from, sweep) {
  const pts = [];
  const steps = Math.max(2, Math.ceil(120 * (sweep / (2 * Math.PI))));
  for (let i = 0; i <= steps; i++) {
    const a = from + sweep * (i / steps);
    pts.push(new Point(cx + radius * Math.cos(a), cy + radius * Math.sin(a)));
  }
  return pts;
}

// Open-bottom gauge (like iOS's capacity gauges): today's hours in the middle,
// the goal in the gap at the bottom.
function gaugeImage(size, fraction, label, goalLabel) {
  const ctx = ctxOf(size, size);
  const line = Math.round(size * 0.1);
  const c = size / 2;
  const radius = c - line / 2 - 1;
  const from = (135 * Math.PI) / 180;
  const sweep = (270 * Math.PI) / 180;
  const stroke = (pts, color) => {
    const p = new Path();
    p.addLines(pts);
    ctx.addPath(p);
    ctx.setStrokeColor(color);
    ctx.setLineWidth(line);
    ctx.strokePath();
  };
  const caps = (pts, color) => {
    ctx.setFillColor(color);
    for (const pt of [pts[0], pts[pts.length - 1]]) ctx.fillEllipse(new Rect(pt.x - line / 2, pt.y - line / 2, line, line));
  };
  const track = arcRange(c, c, radius, from, sweep);
  stroke(track, WHITE(0.25));
  caps(track, WHITE(0.25));
  const f = Math.max(0, Math.min(1, fraction));
  if (f > 0) {
    const fill = arcRange(c, c, radius, from, sweep * f);
    stroke(fill, WHITE());
    caps(fill, WHITE());
  }
  ctx.setTextAlignedCenter();
  const big = size * 0.28;
  ctx.setFont(Font.boldRoundedSystemFont(big));
  ctx.setTextColor(WHITE());
  ctx.drawTextInRect(label, new Rect(0, c - big * 0.68, size, big * 1.3));
  if (goalLabel) {
    const sub = size * 0.15;
    ctx.setFont(Font.semiboldRoundedSystemFont(sub));
    ctx.setTextColor(WHITE(0.75));
    ctx.drawTextInRect(goalLabel, new Rect(0, size - sub * 1.45, size, sub * 1.4));
  }
  return ctx.getImage();
}

function buildCircular(w, v) {
  const { w: S } = familySize('accessoryCircular');
  w.setPadding(0, 0, 0, 0);
  w.addAccessoryWidgetBackground = true;
  const img = w.addImage(gaugeImage(S, v.progress, fmtHours(v.today), v.goal > 0 ? fmtHours(v.goal) : null));
  img.imageSize = new Size(S, S);
  img.centerAlignImage();
}

// A live timer's time: ticking for running/overtime, frozen for paused.
function liveTime(stack, v, font, color) {
  const live = v.live;
  if (live.state === 'paused') return text(stack, fmtClock(live.remainingSeconds), font, color);
  const base = v.generatedAt ? v.generatedAt.getTime() : Date.now();
  const over = live.isOvertime;
  const d = stack.addDate(new Date(over ? base - live.overtimeSeconds * 1000 : base + live.remainingSeconds * 1000));
  d.applyTimerStyle();
  d.font = font;
  d.textColor = color;
  d.lineLimit = 1;
  return d;
}

function liveStatus(v) {
  const s = v.live.state;
  return s === 'paused' ? 'paused' : v.live.isOvertime ? 'overtime' : 'focus';
}

// view=today: gauge on the left, what's left and the streak on the right.
function rectToday(w, v, W, H) {
  const row = hstack(w);
  const g = row.addImage(gaugeImage(H - 4, v.progress, fmtHours(v.today), null));
  g.imageSize = new Size(H - 4, H - 4);
  row.addSpacer(10);
  const col2 = vstack(row);
  const remaining = v.goal > 0 ? Math.max(0, v.goal - v.today) : 0;
  text(col2, v.goal <= 0 ? 'today' : v.goalMet ? 'Goal done' : `${fmtHours(remaining)} to go`,
    Font.boldRoundedSystemFont(15), WHITE(), { scale: 0.7 });
  if (v.goal > 0) text(col2, `of ${fmtHours(v.goal)} today`, Font.mediumRoundedSystemFont(12), WHITE(0.7), { scale: 0.7 });
  col2.addSpacer(4);
  const st = hstack(col2);
  symbol(st, 'flame.fill', 12, WHITE());
  st.addSpacer(3);
  text(st, v.streak === 1 ? '1 day' : `${v.streak} days`, Font.semiboldRoundedSystemFont(13), WHITE());
  row.addSpacer();
}

// view=timer: the live timer large; without one, falls back to categories.
function rectTimer(w, v, W, H) {
  if (!v.live) return rectCategories(w, v, W, H);
  const live = v.live;
  w.addSpacer();
  const top = hstack(w);
  symbol(top, live.state === 'paused' ? 'pause.circle.fill' : 'timer', 13, WHITE());
  top.addSpacer(4);
  text(top, `${shortName(live.habit)} · ${liveStatus(v)}`, Font.semiboldRoundedSystemFont(13), WHITE(0.85), { scale: 0.75 });
  top.addSpacer();
  w.addSpacer(2);
  const mid = hstack(w);
  liveTime(mid, v, Font.boldMonospacedSystemFont(26), WHITE());
  mid.addSpacer();
  w.addSpacer(3);
  const planned = Math.max(1, (live.plannedMinutes || 25) * 60);
  const done = live.isOvertime ? 1 : 1 - live.remainingSeconds / planned;
  w.addImage(barImage(W, 5, done, WHITE(), WHITE(0.25)));
  w.addSpacer();
}

// view=categories: the top three categories today, in aligned columns.
function rectCategories(w, v, W, H) {
  const rows = v.categories.slice(0, 3);
  const barW = 40;
  const hoursW = 40;
  const nameW = W - barW - hoursW - 12;
  w.addSpacer();
  rows.forEach((c, i) => {
    if (i > 0) w.addSpacer(4);
    const r = hstack(w);
    const on = c.today > 0;
    const name = hstack(r, { size: new Size(nameW, 0) });
    text(name, shortName(c.name), Font.semiboldRoundedSystemFont(13), WHITE(on ? 1 : 0.65), { scale: 0.75 });
    name.addSpacer();
    r.addSpacer(6);
    const denom = c.goal != null && c.goal > 0 ? c.goal : Math.max(v.goal || 0, 0.01);
    const bar = r.addImage(barImage(barW, 5, c.today / denom, WHITE(), WHITE(0.25)));
    bar.imageSize = new Size(barW, 5);
    r.addSpacer(6);
    const hours = hstack(r, { size: new Size(hoursW, 0) });
    hours.addSpacer();
    text(hours, fmtHours(c.today), Font.semiboldMonospacedSystemFont(13), WHITE(on ? 1 : 0.65));
  });
  w.addSpacer();
}

// Default (one widget): today / goal with streak, a bar, and one status line.
function rectCombined(w, v, W, H) {
  w.addSpacer();
  const top = hstack(w);
  text(top, fmtHours(v.today), Font.boldRoundedSystemFont(20), WHITE());
  if (v.goal > 0) text(top, ` / ${fmtHours(v.goal)}`, Font.semiboldRoundedSystemFont(14), WHITE(0.65));
  top.addSpacer();
  symbol(top, 'flame.fill', 13, WHITE());
  top.addSpacer(3);
  text(top, String(v.streak), Font.boldRoundedSystemFont(16), WHITE());
  w.addSpacer(4);
  w.addImage(barImage(W, 6, v.progress, WHITE(), WHITE(0.25)));
  w.addSpacer(5);
  const line = hstack(w);
  if (v.live) {
    symbol(line, v.live.state === 'paused' ? 'pause.fill' : 'play.fill', 10, WHITE(0.85));
    line.addSpacer(4);
    text(line, `${shortName(v.live.habit)} · ${liveStatus(v)}`, Font.semiboldRoundedSystemFont(13), WHITE(0.85), { scale: 0.75 });
    line.addSpacer();
    liveTime(line, v, Font.semiboldMonospacedSystemFont(13), WHITE());
  } else {
    const active = v.categories.filter((c) => c.today > 0).slice(0, 2);
    const msg = active.length
      ? active.map((c) => `${shortName(c.name)} ${fmtHours(c.today)}`).join(' · ')
      : `This week ${fmtHours(v.week)}`;
    text(line, msg, Font.semiboldRoundedSystemFont(13), WHITE(0.85), { scale: 0.7 });
    line.addSpacer();
  }
  w.addSpacer();
}

// view=total: lifetime hours, the level, and progress to the next one.
function rectTotal(w, v, W) {
  const t = v.total;
  w.addSpacer();
  const top = hstack(w);
  text(top, `${fmtTotal(t, 1)}h`, Font.boldRoundedSystemFont(26), WHITE(), { scale: 0.7 });
  top.addSpacer();
  w.addSpacer(1);
  const mid = hstack(w);
  text(mid, t ? `Level ${t.level}` : 'Level –', Font.semiboldRoundedSystemFont(13), WHITE(0.85));
  mid.addSpacer();
  w.addSpacer(4);
  w.addImage(barImage(W, 6, t ? t.progress : 0, WHITE(), WHITE(0.25)));
  w.addSpacer();
}

function buildCircularTotal(w, v) {
  const { w: S } = familySize('accessoryCircular');
  w.setPadding(0, 0, 0, 0);
  w.addAccessoryWidgetBackground = true;
  const t = v.total;
  const img = w.addImage(gaugeImage(S, t ? t.progress : 0, fmtTotal(t, 0), t ? `Lv ${t.level}` : null));
  img.imageSize = new Size(S, S);
  img.centerAlignImage();
}

function buildInlineTotal(w, v) {
  const t = v.total;
  text(w, t ? `${fmtTotal(t, 0)}h · Lv ${t.level}` : 'total –', Font.mediumSystemFont(12), Color.white());
}

// The home-screen total: label, big number, level, bar, hours to the next level.
function totalColumn(parent, v, width) {
  const t = v.total;
  text(parent, 'TOTAL STUDIED', T.label(), col(C.muted));
  parent.addSpacer(4);
  text(parent, `${fmtTotal(t, 1)}h`, Font.boldRoundedSystemFont(34), col(C.fg), { scale: 0.6 });
  parent.addSpacer();
  text(parent, t ? `Level ${t.level}` : 'Level –', Font.boldRoundedSystemFont(15), col(C.accent));
  parent.addSpacer(6);
  const bar = parent.addImage(barImage(width, 7, t ? t.progress : 0, col(C.accent), col(C.dim, 0.55)));
  bar.imageSize = new Size(width, 7);
  parent.addSpacer(5);
  text(parent, t ? `${Math.ceil(t.toNext)}h to level ${t.level + 1}` : 'no totals yet', T.small(), col(C.muted), { scale: 0.7 });
}

function buildSmallTotal(w, v, offline) {
  const { w: W } = familySize('small');
  w.setPadding(PAD, PAD, PAD, PAD);
  totalColumn(w, v, W - PAD * 2);
  if (offline) {
    w.addSpacer(4);
    offlineChip(w, v);
  }
}

function buildMediumTotal(w, v, offline) {
  const { w: W, h: H } = familySize('medium');
  w.setPadding(PAD, PAD + 2, PAD, PAD + 2);
  const innerW = W - (PAD + 2) * 2;
  const innerH = H - PAD * 2;
  const sideW = 86;
  const gap = 18;
  const mainW = innerW - sideW - gap;

  const row = hstack(w);
  row.topAlignContent();
  totalColumn(vstack(row, { size: new Size(mainW, innerH) }), v, mainW);
  row.addSpacer(gap);
  const side = vstack(row, { size: new Size(sideW, innerH) });
  const figure = (label, value) => {
    text(side, label, T.label(), col(C.muted));
    side.addSpacer(2);
    text(side, value, Font.boldRoundedSystemFont(20), col(C.fg), { scale: 0.7 });
  };
  figure('TODAY', fmtHours(v.today));
  side.addSpacer(12);
  figure('THIS WEEK', fmtHours(v.week));
  side.addSpacer();
  if (offline) offlineChip(side, v);
}

// Pick the layout for a widget family and the `view=` parameter.
function buildWidget(w, family, v, offline, view) {
  const total = view === 'total';
  if (family === 'small') (total ? buildSmallTotal : buildSmall)(w, v, offline);
  else if (family === 'large' || family === 'extraLarge') buildLarge(w, v, offline);
  else if (family === 'accessoryCircular') (total ? buildCircularTotal : buildCircular)(w, v);
  else if (family === 'accessoryRectangular') buildRectangular(w, v, view);
  else if (family === 'accessoryInline') (total ? buildInlineTotal : buildInline)(w, v);
  else (total ? buildMediumTotal : buildMedium)(w, v, offline);
}

function buildRectangular(w, v, view) {
  const { w: W, h: H } = familySize('accessoryRectangular');
  w.setPadding(0, 0, 0, 0);
  if (view === 'total') rectTotal(w, v, W);
  else if (view === 'today') rectToday(w, v, W, H);
  else if (view === 'timer') rectTimer(w, v, W, H);
  else if (view === 'categories' || view === 'cats') rectCategories(w, v, W, H);
  else rectCombined(w, v, W, H);
}

function buildInline(w, v) {
  const goal = v.goal > 0 ? `/${fmtHours(v.goal)}` : '';
  text(w, `⏱ ${fmtHours(v.today)}${goal} · 🔥${v.streak}`, Font.mediumSystemFont(12), Color.white());
}

function buildError(w, family, message) {
  if (family.startsWith('accessory')) {
    text(w, 'tpom offline', Font.mediumSystemFont(12), Color.white());
    return;
  }
  w.setPadding(PAD, PAD, PAD, PAD);
  const head = hstack(w);
  symbol(head, 'wifi.slash', 14, col(C.streak));
  head.addSpacer(6);
  text(head, 'tpom', Font.boldRoundedSystemFont(16), col(C.fg));
  w.addSpacer(6);
  text(w, 'Cannot reach the stats endpoint.', T.body(), col(C.muted), { lines: 3 });
  w.addSpacer(4);
  text(w, message, Font.regularMonospacedSystemFont(10), col(C.streak), { lines: 3, scale: 0.7 });
  w.addSpacer();
}

async function main() {
  const param = parseParameter(args.widgetParameter);
  const handle = param.handle || HANDLE;
  const family = config.widgetFamily || 'medium';
  const accessory = family.startsWith('accessory');

  const { stats, offline, error } = await loadStats(handle);
  const w = new ListWidget();
  if (!accessory) background(w);
  if (TAP_URL) w.url = TAP_URL;

  if (!stats) {
    buildError(w, family, error || 'no data');
  } else {
    const v = summarize(stats, { goal: param.goal, categoryGoals: param.categoryGoals, nowKey: effectiveKey(new Date()) });
    buildWidget(w, family, v, offline, param.view);

    // Refresh hint: sooner when a running timer is about to finish.
    let next = Date.now() + REFRESH_MINUTES * 60 * 1000;
    if (v.live && v.live.state === 'running' && !v.live.isOvertime && v.generatedAt) {
      const end = v.generatedAt.getTime() + v.live.remainingSeconds * 1000 + 30 * 1000;
      if (end > Date.now()) next = Math.min(next, end);
    }
    w.refreshAfterDate = new Date(next);
  }

  if (config.runsInWidget) {
    Script.setWidget(w);
  } else if (family === 'small') await w.presentSmall();
  else if (family === 'large') await w.presentLarge();
  else await w.presentMedium();
  Script.complete();
}

if (typeof module !== 'undefined') {
  module.exports = { parseParameter, summarize, honestStreak, weekdayIndex, effectiveKey, fmtHours, fmtClock, shortName, levelInfo, fmtTotal, buildWidget };
}
if (typeof Script !== 'undefined') {
  main();
}
