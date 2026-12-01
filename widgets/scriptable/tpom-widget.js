// tpom widget for Scriptable (iOS). Free App Store app, no sideloading, no expiry.
//
// Shows today's hours against a daily goal, the streak, the week, per-category
// progress and the live timer. Reads the public stats endpoint
// (supabase/functions/stats): a plain GET with no key at all, so nothing secret
// lives on the phone. Only the opt-in public profile is readable there.
//
// Sizes: small, medium, large (home screen) and circular, rectangular, inline
// (lock screen). Install steps: widgets/scriptable/README.md.
//
// Optional widget Parameter (long-press the widget, Edit Widget, Parameter):
//   goal=5                        daily goal in hours (overrides DAILY_GOAL_HOURS)
//   handle=someone                another public handle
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
  const out = { handle: null, goal: null, categoryGoals: {} };
  if (!raw) return out;
  for (const part of String(raw).split(/[;,\n]/)) {
    const [k, v] = part.split('=').map((s) => (s || '').trim());
    if (!k || v === undefined || v === '') continue;
    const key = k.toLowerCase();
    if (key === 'handle') out.handle = v;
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

function summarize(stats, opts = {}) {
  const goal = opts.goal != null ? opts.goal : DAILY_GOAL_HOURS;
  const catGoals = Object.assign({}, lowerKeys(CATEGORY_GOALS), lowerKeys(opts.categoryGoals || {}));
  const heat = stats.heatmap || [];
  const todayKey = heat.length ? heat[heat.length - 1].date : null;
  // A cached response from an earlier tpom day must not show as today.
  const stale = !!(opts.nowKey && todayKey && opts.nowKey !== todayKey);
  const idx = todayKey ? weekdayIndex(todayKey) : 0;

  const categories = (stats.weekByHabit || [])
    .map((w) => {
      const daily = w.daily || [];
      const week = daily.reduce((a, b) => a + b, 0);
      const today = stale ? 0 : daily[idx] || 0;
      const g = catGoals[String(w.habit).toLowerCase()];
      return { name: w.habit, color: w.color, today, week, goal: g != null ? g : null };
    })
    .sort((a, b) => b.today - a.today || b.week - a.week || a.name.localeCompare(b.name));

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
    live: stale ? null : live,
    generatedAt: stats.generatedAt ? new Date(stats.generatedAt) : null,
    stale
  };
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

function barImage(width, height, fraction, fill, track) {
  const ctx = new DrawContext();
  ctx.size = new Size(width, height);
  ctx.opaque = false;
  ctx.respectScreenScale = true;
  const r = height / 2;
  const bg = new Path();
  bg.addRoundedRect(new Rect(0, 0, width, height), r, r);
  ctx.addPath(bg);
  ctx.setFillColor(track);
  ctx.fillPath();
  const f = Math.max(0, Math.min(1, fraction));
  if (f > 0) {
    const w = Math.max(height, width * f);
    const fg = new Path();
    fg.addRoundedRect(new Rect(0, 0, w, height), r, r);
    ctx.addPath(fg);
    ctx.setFillColor(fill);
    ctx.fillPath();
  }
  return ctx.getImage();
}

function arcPoints(cx, cy, radius, fraction) {
  const pts = [];
  const steps = Math.max(2, Math.ceil(120 * fraction));
  for (let i = 0; i <= steps; i++) {
    const a = -Math.PI / 2 + 2 * Math.PI * fraction * (i / steps);
    pts.push(new Point(cx + radius * Math.cos(a), cy + radius * Math.sin(a)));
  }
  return pts;
}

function ringImage(size, lineWidth, fraction, fill, track, label, sublabel, textColor) {
  const ctx = new DrawContext();
  ctx.size = new Size(size, size);
  ctx.opaque = false;
  ctx.respectScreenScale = true;
  const c = size / 2;
  const radius = c - lineWidth / 2 - 1;
  const t = new Path();
  t.addLines(arcPoints(c, c, radius, 1));
  ctx.addPath(t);
  ctx.setStrokeColor(track);
  ctx.setLineWidth(lineWidth);
  ctx.strokePath();
  const f = Math.max(0, Math.min(1, fraction));
  if (f > 0) {
    const p = new Path();
    p.addLines(arcPoints(c, c, radius, f));
    ctx.addPath(p);
    ctx.setStrokeColor(fill);
    ctx.setLineWidth(lineWidth);
    ctx.strokePath();
  }
  if (label) {
    ctx.setTextAlignedCenter();
    ctx.setTextColor(textColor);
    ctx.setFont(Font.boldRoundedSystemFont(size * 0.26));
    const h = size * 0.32;
    const top = sublabel ? c - h * 0.75 : c - h / 2;
    ctx.drawTextInRect(label, new Rect(0, top, size, h));
    if (sublabel) {
      ctx.setFont(Font.mediumRoundedSystemFont(size * 0.14));
      ctx.drawTextInRect(sublabel, new Rect(0, top + h * 0.9, size, size * 0.2));
    }
  }
  return ctx.getImage();
}

function weekBarsImage(width, height, values, todayIndex, goal) {
  const ctx = new DrawContext();
  ctx.size = new Size(width, height);
  ctx.opaque = false;
  ctx.respectScreenScale = true;
  const labelH = 14;
  const chartH = height - labelH - 2;
  const max = Math.max(goal || 0, ...values, 0.01);
  const gap = 6;
  const bw = (width - gap * 6) / 7;
  const days = ['M', 'T', 'W', 'T', 'F', 'S', 'S'];
  ctx.setFont(Font.mediumRoundedSystemFont(10));
  ctx.setTextAlignedCenter();
  for (let i = 0; i < 7; i++) {
    const x = i * (bw + gap);
    const track = new Path();
    track.addRoundedRect(new Rect(x, 0, bw, chartH), 3, 3);
    ctx.addPath(track);
    ctx.setFillColor(col(C.dim, 0.35));
    ctx.fillPath();
    const v = values[i] || 0;
    if (v > 0) {
      const h = Math.max(3, (chartH * v) / max);
      const bar = new Path();
      bar.addRoundedRect(new Rect(x, chartH - h, bw, h), 3, 3);
      ctx.addPath(bar);
      const met = goal > 0 && v >= goal;
      ctx.setFillColor(col(met ? C.goalDone : C.accent, i === todayIndex ? 1 : 0.75));
      ctx.fillPath();
    }
    ctx.setTextColor(col(i === todayIndex ? C.fg : C.muted));
    ctx.drawTextInRect(days[i], new Rect(x, chartH + 2, bw, labelH));
  }
  if (goal > 0 && goal <= max) {
    const y = chartH - (chartH * goal) / max;
    const line = new Path();
    line.move(new Point(0, y));
    line.addLine(new Point(width, y));
    ctx.addPath(line);
    ctx.setStrokeColor(col(C.goalDone, 0.6));
    ctx.setLineWidth(1);
    ctx.strokePath();
  }
  return ctx.getImage();
}

function text(stack, str, font, color, opts = {}) {
  const t = stack.addText(str);
  t.font = font;
  t.textColor = color;
  if (opts.lines) t.lineLimit = opts.lines;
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

// Live timer row. A running timer counts down (or up in overtime) on its own via
// a timer-style date, so it ticks between widget refreshes.
function addLive(stack, v, fontSize) {
  const live = v.live;
  if (!live) return false;
  const row = stack.addStack();
  row.layoutHorizontally();
  row.centerAlignContent();
  const color = col(live.color || C.accent);
  symbol(row, live.state === 'paused' ? 'pause.circle.fill' : 'timer', fontSize + 1, color);
  row.addSpacer(4);
  const name = (live.habit || 'focus') + ' ';
  text(row, name, Font.mediumRoundedSystemFont(fontSize), col(C.fg), { lines: 1, scale: 0.7 });
  const base = v.generatedAt ? v.generatedAt.getTime() : Date.now();
  if (live.state === 'paused') {
    text(row, `paused ${fmtClock(live.remainingSeconds)}`, Font.mediumMonospacedSystemFont(fontSize), col(C.muted));
  } else if (live.isOvertime) {
    text(row, '+', Font.mediumMonospacedSystemFont(fontSize), col(C.streak));
    const d = row.addDate(new Date(base - live.overtimeSeconds * 1000));
    d.applyTimerStyle();
    d.font = Font.mediumMonospacedSystemFont(fontSize);
    d.textColor = col(C.streak);
  } else {
    const d = row.addDate(new Date(base + live.remainingSeconds * 1000));
    d.applyTimerStyle();
    d.font = Font.mediumMonospacedSystemFont(fontSize);
    d.textColor = col(C.fg);
  }
  return true;
}

function addHeader(stack, v, compact) {
  const row = stack.addStack();
  row.layoutHorizontally();
  row.centerAlignContent();
  text(row, 'TODAY', Font.semiboldRoundedSystemFont(compact ? 11 : 12), col(C.muted));
  row.addSpacer();
  symbol(row, 'flame.fill', compact ? 11 : 12, col(v.streak > 0 ? C.streak : C.dim));
  row.addSpacer(2);
  text(row, String(v.streak), Font.boldRoundedSystemFont(compact ? 12 : 13), col(v.streak > 0 ? C.streak : C.muted));
}

function addTodayBlock(stack, v, width, big) {
  const hrs = stack.addStack();
  hrs.layoutHorizontally();
  hrs.bottomAlignContent();
  text(hrs, fmtHours(v.today), Font.boldRoundedSystemFont(big), col(v.goalMet ? C.goalDone : C.fg), { lines: 1, scale: 0.6 });
  hrs.addSpacer(4);
  if (v.goal > 0) text(hrs, `/ ${fmtHours(v.goal)}`, Font.mediumRoundedSystemFont(Math.round(big * 0.42)), col(C.muted), { lines: 1 });
  stack.addSpacer(6);
  if (v.goal > 0) {
    stack.addImage(barImage(width, 7, v.progress, col(v.goalMet ? C.goalDone : C.accent), col(C.dim, 0.5)));
  }
}

function addCategoryRows(stack, v, width, max) {
  const rows = v.categories.filter((c) => c.today > 0 || c.goal != null).slice(0, max);
  const show = rows.length ? rows : v.categories.slice(0, Math.min(max, 2));
  show.forEach((c, i) => {
    if (i > 0) stack.addSpacer(5);
    const r = stack.addStack();
    r.layoutHorizontally();
    r.centerAlignContent();
    text(r, c.name, Font.mediumRoundedSystemFont(12), col(C.fg), { lines: 1, scale: 0.7 });
    r.addSpacer();
    const label = c.goal != null ? `${fmtHours(c.today)} / ${fmtHours(c.goal)}` : fmtHours(c.today);
    text(r, label, Font.mediumMonospacedSystemFont(11), col(c.today > 0 ? C.fg : C.muted), { lines: 1 });
    stack.addSpacer(3);
    const frac = c.goal != null && c.goal > 0 ? c.today / c.goal : v.today > 0 ? c.today / Math.max(v.today, v.goal || 0) : 0;
    stack.addImage(barImage(width, 4, frac, col(c.color || C.accent), col(C.dim, 0.45)));
  });
}

function addFooter(stack, v, offline) {
  const row = stack.addStack();
  row.layoutHorizontally();
  if (v.week != null) text(row, `week ${fmtHours(v.week)}`, Font.mediumRoundedSystemFont(11), col(C.muted));
  row.addSpacer();
  if (offline) {
    const at = v.generatedAt ? ` ${fmtTime(v.generatedAt)}` : '';
    text(row, `offline${at}`, Font.mediumRoundedSystemFont(11), col(C.streak), { lines: 1 });
  } else if (v.leewayRemaining > 0) {
    text(row, `${v.leewayRemaining} leeway`, Font.mediumRoundedSystemFont(11), col(C.muted));
  }
}

function fmtTime(d) {
  const df = new DateFormatter();
  df.useNoDateStyle();
  df.useShortTimeStyle();
  return df.string(d);
}

function buildSmall(w, v, offline) {
  w.setPadding(14, 14, 14, 14);
  addHeader(w, v, true);
  w.addSpacer();
  addTodayBlock(w, v, 128, 34);
  w.addSpacer();
  // Offline: say so instead of showing a cached (possibly finished) timer.
  if (offline || !addLive(w, v, 11)) addFooter(w, v, offline);
}

function buildMedium(w, v, offline) {
  w.setPadding(14, 16, 14, 16);
  const row = w.addStack();
  row.layoutHorizontally();
  const left = row.addStack();
  left.layoutVertically();
  left.size = new Size(118, 0);
  addHeader(left, v, true);
  left.addSpacer();
  addTodayBlock(left, v, 118, 34);
  left.addSpacer();
  if (v.week != null) text(left, `week ${fmtHours(v.week)}`, Font.mediumRoundedSystemFont(11), col(C.muted));
  row.addSpacer(16);
  const right = row.addStack();
  right.layoutVertically();
  if (v.live) {
    addLive(right, v, 12);
    right.addSpacer(8);
  }
  addCategoryRows(right, v, 160, v.live ? 2 : 3);
  right.addSpacer();
  if (offline) addFooter(right, { ...v, week: null }, offline);
}

function buildLarge(w, v, offline) {
  w.setPadding(16, 16, 16, 16);
  addHeader(w, v, false);
  w.addSpacer(8);
  addTodayBlock(w, v, 296, 44);
  w.addSpacer(10);
  if (addLive(w, v, 13)) w.addSpacer(10);
  addCategoryRows(w, v, 296, 5);
  w.addSpacer();
  if (v.weekDaily) {
    text(w, 'THIS WEEK', Font.semiboldRoundedSystemFont(11), col(C.muted));
    w.addSpacer(6);
    w.addImage(weekBarsImage(296, 78, v.weekDaily, v.todayIndex, v.goal));
    w.addSpacer(6);
  }
  addFooter(w, v, offline);
}

// Lock screen widgets are tinted by iOS, so they use white at varying opacity.
function buildCircular(w, v) {
  w.addAccessoryWidgetBackground = true;
  const sub = v.goal > 0 ? `/${fmtHours(v.goal)}` : null;
  const img = w.addImage(ringImage(76, 6, v.progress, Color.white(), new Color('#ffffff', 0.25), fmtHours(v.today), sub, Color.white()));
  img.centerAlignImage();
}

function buildRectangular(w, v) {
  const top = w.addStack();
  top.layoutHorizontally();
  top.centerAlignContent();
  text(top, fmtHours(v.today), Font.boldRoundedSystemFont(17), Color.white());
  if (v.goal > 0) text(top, ` / ${fmtHours(v.goal)}`, Font.mediumRoundedSystemFont(13), new Color('#ffffff', 0.7));
  top.addSpacer();
  symbol(top, 'flame.fill', 12, Color.white());
  top.addSpacer(2);
  text(top, String(v.streak), Font.boldRoundedSystemFont(14), Color.white());
  w.addSpacer(3);
  w.addImage(barImage(150, 5, v.progress, Color.white(), new Color('#ffffff', 0.25)));
  w.addSpacer(3);
  if (v.live) {
    addLive(w, { ...v, live: { ...v.live, color: '#ffffff' } }, 12);
  } else {
    const top2 = v.categories.filter((c) => c.today > 0).slice(0, 2);
    const line = top2.length ? top2.map((c) => `${c.name.slice(0, 5)} ${fmtHours(c.today)}`).join(' · ') : `week ${fmtHours(v.week)}`;
    text(w, line, Font.mediumRoundedSystemFont(12), new Color('#ffffff', 0.8), { lines: 1, scale: 0.7 });
  }
}

function buildInline(w, v) {
  const goal = v.goal > 0 ? `/${fmtHours(v.goal)}` : '';
  text(w, `⏱ ${fmtHours(v.today)}${goal} · 🔥${v.streak}`, Font.mediumSystemFont(12), Color.white());
}

function buildError(w, family, message) {
  w.setPadding(14, 14, 14, 14);
  if (family.startsWith('accessory')) {
    text(w, 'tpom offline', Font.mediumSystemFont(12), Color.white());
    return;
  }
  text(w, 'tpom', Font.boldRoundedSystemFont(16), col(C.fg));
  w.addSpacer(4);
  text(w, 'Cannot reach the stats endpoint.', Font.mediumRoundedSystemFont(12), col(C.muted), { lines: 3 });
  w.addSpacer(4);
  text(w, message, Font.regularMonospacedSystemFont(10), col(C.streak), { lines: 3, scale: 0.7 });
}

async function main() {
  const param = parseParameter(args.widgetParameter);
  const handle = param.handle || HANDLE;
  const family = config.widgetFamily || 'medium';
  const accessory = family.startsWith('accessory');

  const { stats, offline, error } = await loadStats(handle);
  const w = new ListWidget();
  if (!accessory) {
    w.backgroundColor = col(C.bg);
  }
  if (TAP_URL) w.url = TAP_URL;

  if (!stats) {
    buildError(w, family, error || 'no data');
  } else {
    const v = summarize(stats, { goal: param.goal, categoryGoals: param.categoryGoals, nowKey: effectiveKey(new Date()) });
    if (family === 'small') buildSmall(w, v, offline);
    else if (family === 'large' || family === 'extraLarge') buildLarge(w, v, offline);
    else if (family === 'accessoryCircular') buildCircular(w, v);
    else if (family === 'accessoryRectangular') buildRectangular(w, v);
    else if (family === 'accessoryInline') buildInline(w, v);
    else buildMedium(w, v, offline);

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
  module.exports = { parseParameter, summarize, honestStreak, weekdayIndex, effectiveKey, fmtHours, fmtClock };
}
if (typeof Script !== 'undefined') {
  main();
}
