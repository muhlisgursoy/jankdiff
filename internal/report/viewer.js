'use strict';
const $ = (id) => document.getElementById(id);
const report = JSON.parse($('data').textContent);
const { base, candidate, summary, timeline, budget } = report;
const frameLimit =
  budget.max_loaf_delta_ms == null
    ? budget.max_loaf_ms
    : Math.max(budget.max_loaf_ms, summary.base.loaf_ms + budget.max_loaf_delta_ms);
candidate.shifts ??= [];
candidate.long_frames ??= [];
const issues = summary.findings,
  duration = timeline.at(-1).t_ms;
const names = {
  layout: 'Layout shift',
  long_frame: 'Long frame',
  visual: 'Visual change',
  flicker: 'Flicker',
};
const accents = { layout: 'purple', long_frame: 'coral', visual: 'mint', flicker: 'orange' };
const color = (key) =>
  getComputedStyle(document.documentElement)
    .getPropertyValue('--' + key)
    .trim();
const clamp = (n, min, max) => Math.min(max, Math.max(min, n));
const fmt = (n) => (n / 1000).toFixed(3) + ' s';
const pct = (n) => n.toFixed(2) + '%';
const signed = (n) => (n > 0 ? '+' : '') + n.toFixed(3);
const at = (t) => timeline.findLastIndex((p) => p.t_ms <= t);
const make = (parent, tag, text, cls) => {
  const el = document.createElement(tag);
  if (text != null) el.textContent = text;
  if (cls) el.className = cls;
  parent.append(el);
  return el;
};
function icon(parent, id) {
  const ns = 'http://www.w3.org/2000/svg';
  const svg = document.createElementNS(ns, 'svg');
  const use = document.createElementNS(ns, 'use');
  use.setAttribute('href', '#i-' + id);
  svg.append(use);
  parent.append(svg);
}
let t = 0,
  index = -1,
  selected = -1,
  playing = false,
  loop = true,
  lastTime;
let mode = 'side',
  scale = 1,
  x = 0,
  y = 0,
  drag,
  toastTimer;
const ratio = base.width / base.height;
const screens = $('screens'),
  track = $('track');
const modes = [...$('modes').children];
const images = report.images.map((data) => 'data:image/jpeg;base64,' + data);
const source = (id) => images[id];
document.title = report.title + ' · jankdiff';
$('title').textContent = report.title;
$('subtitle').textContent = [
  base.trigger,
  base.width + ' × ' + base.height,
  base.browser.split('.')[0].replace('/', ' '),
].join('  /  ');
$('footer').textContent = 'jankdiff  ·  ' + timeline.length + ' samples  ·  ' + fmt(duration);
$('footer').title = 'Base ' + base.url + '   /   Candidate ' + candidate.url;
$('verdict').textContent = issues.length ? 'Failed' : 'Passed';
$('verdict').style.setProperty('--accent', color(issues.length ? 'coral' : 'mint'));
$('count').textContent = issues.length;
track.setAttribute('aria-valuemax', duration);
screens.style.setProperty('--ratio', String(ratio));
screens.style.setProperty('--max', Math.round(495 * ratio) + 'px');
screens.style.setProperty('--max-single', Math.round(420 * ratio) + 'px');
if (summary.final_pct === 0) $('endpoint').className = 'match';
$('endpoint').textContent =
  summary.final_pct === 0 ? '✓ Final frames match' : 'Final Δ ' + pct(summary.final_pct);

const motion = [
  ...(base.animations ?? []).map((event) => ({ ...event, side: 'Base' })),
  ...(candidate.animations ?? []).map((event) => ({ ...event, side: 'Candidate' })),
].sort((a, b) => a.t_ms - b.t_ms);
if (motion.length) {
  $('events').hidden = false;
  $('events').textContent = motion.length + ' CSS starts';
  $('events').onclick = () => {
    stop();
    $('motion').showModal();
  };
  $('dismiss').onclick = () => $('motion').close();
  for (const event of motion) {
    const row = make($('eventList'), 'button');
    make(row, 'span', event.side, event.side.toLowerCase());
    make(row, 'time', event.t_ms + ' ms');
    make(row, 'code', event.selector + '  ·  ' + event.name);
    row.onclick = () => {
      $('motion').close();
      seek(event.t_ms);
    };
  }
}

function metric(title, value, unit, desc) {
  const cell = make($('metrics'), 'div', null, 'metric');
  cell.title = desc;
  make(cell, 'span', title);
  const b = make(cell, 'b', value);
  if (unit) make(b, 'small', unit);
}
metric('Peak change', summary.peak_pct.toFixed(1), '%', 'Largest difference at any sampled moment');
metric('CLS delta', signed(summary.candidate.cls - summary.base.cls), '', 'Budget +' + budget.max_cls_delta);
metric(
  'Longest frame',
  summary.candidate.loaf_ms.toFixed(1),
  'ms',
  'Longest reported long animation frame. Budget ' + frameLimit + ' ms',
);
metric(
  'Flickers',
  summary.candidate.flickers,
  '',
  'Base ' + summary.base.flickers + ', extra allowed ' + budget.max_extra_flickers,
);
function label(f) {
  if (f.type === 'long_frame') return f.value.toFixed(1) + ' ms';
  if (f.type === 'layout') return signed(f.value);
  if (f.type === 'flicker') return f.end_ms - f.t_ms + ' ms';
  return pct(f.value);
}
const rows = issues.map((f, i) => {
  const el = make($('findings'), 'button', null, 'issue');
  el.style.setProperty('--accent', 'var(--' + accents[f.type] + ')');
  icon(make(el, 'span', null, 'symbol'), f.type);
  const group = make(el, 'span');
  make(group, 'b', names[f.type]);
  make(group, 'small', f.t_ms + ' ms');
  make(el, 'span', label(f), 'value');
  el.onclick = () => jump(i);
  return el;
});
function inspect(f) {
  const area = $('evidence');
  area.replaceChildren();
  const line = (s) => make(area, 'p', s);
  const code = (s) => make(area, 'code', s);
  make(area, 'strong', f ? 'Evidence' : 'Within budget');
  if (!f) return line('No budget exceeded. Scrub the timeline to compare the recorded frames.');
  if (f.type === 'long_frame') {
    const frame = candidate.long_frames.find((l) => l.t_ms === f.t_ms);
    const script = frame?.scripts?.[0];
    if (script) {
      code(script.function_name ? script.function_name + '()' : script.invoker || 'Script');
      if (script.source_url) {
        const link = line(
          script.source_url.split('/').pop() +
            (script.char_position >= 0 ? ' · char ' + script.char_position : ''),
        );
        link.title = script.source_url;
      }
      line(
        script.forced_layout_ms.toFixed(1) +
          ' ms forced layout · ' +
          frame.blocking_ms.toFixed(1) +
          ' ms blocking',
      );
    } else line('Chrome reported no script attribution for this frame.');
    line('Frame budget ' + frameLimit + ' ms');
  } else if (f.type === 'layout') {
    const s = candidate.shifts.find((s) => s.t_ms === f.t_ms)?.sources?.[0];
    if (s) {
      code(s.selector);
      line(
        'Moved ' +
          Math.round(Math.hypot(s.after[0] - s.before[0], s.after[1] - s.before[1])) +
          ' px at ' +
          f.t_ms +
          ' ms',
      );
    }
    line(
      'Window vs. base CLS ' +
        summary.base.cls.toFixed(3) +
        ' → ' +
        (summary.base.cls + f.value).toFixed(3) +
        '  ·  Budget +' +
        budget.max_cls_delta,
    );
  } else if (f.type === 'visual') {
    code(pct(f.value) + ' of sampled pixels');
    line('Above ' + budget.max_changed_pct + '% for at least 100 ms or still different at the final frame.');
    line('Use Heatmap to locate changed regions.');
  } else {
    code(f.t_ms + ' ms → ' + f.end_ms + ' ms');
    line(pct(f.value) + ' of pixels changed as the flash ended. Step through the flash with the arrow keys.');
  }
  if (f.visual)
    line('Visual change ' + pct(f.visual.peak_pct) + ' for ' + (f.visual.end_ms - f.visual.start_ms) + ' ms');
}
function jump(i) {
  if (!issues.length) return;
  stop();
  selected = (i + issues.length) % issues.length;
  const f = issues[selected];
  rows.forEach((r, j) => r.setAttribute('aria-pressed', j === selected));
  const el = rows[selected],
    list = $('findings');
  list.scrollTop +=
    el.getBoundingClientRect().top -
    list.getBoundingClientRect().top -
    (list.clientHeight - el.offsetHeight) / 2;
  inspect(f);
  // The compositor may deliver the shifted pixels a paint after the observer.
  const after = timeline.find((p) => p.t_ms >= f.t_ms && p.t_ms < f.t_ms + 65);
  seek(f.visual?.start_ms ?? (f.type === 'layout' && after ? after.t_ms : f.t_ms));
}
$('nextIssue').onclick = () => jump(selected + 1);
$('prevIssue').onclick = () => jump(selected - 1);
if (!issues.length) {
  $('nextIssue').disabled = $('prevIssue').disabled = true;
  inspect(null);
}

const heat = $('heat');
function drawHeat() {
  const a = $('under'),
    b = $('over');
  if (mode !== 'heat' || !a.complete || !b.complete || !a.naturalWidth || !b.naturalWidth) return;
  const w = (heat.width = a.naturalWidth),
    h = (heat.height = a.naturalHeight);
  const ctx = heat.getContext('2d', { willReadFrequently: true });
  ctx.drawImage(a, 0, 0, w, h);
  const first = ctx.getImageData(0, 0, w, h).data;
  ctx.drawImage(b, 0, 0, w, h);
  const next = ctx.getImageData(0, 0, w, h);
  const d = next.data;
  for (let i = 0; i < d.length; i += 4) {
    const change =
      Math.max(
        Math.abs(first[i] - d[i]),
        Math.abs(first[i + 1] - d[i + 1]),
        Math.abs(first[i + 2] - d[i + 2]),
      ) > 28;
    const l = d[i + 1] / 5;
    d[i] = change ? 255 : l + 10;
    d[i + 1] = change ? 94 : l + 13;
    d[i + 2] = change ? 91 : l + 20;
  }
  ctx.putImageData(next, 0, 0);
}
$('under').onload = $('over').onload = drawHeat;
function seek(ms) {
  t = clamp(Math.round(ms), 0, duration);
  const next = at(t);
  if (index !== next) {
    index = next;
    const p = timeline[index];
    const set = (id, n) => {
      if ($(id).dataset.id !== String(n)) {
        $(id).dataset.id = n;
        $(id).src = source(n);
      }
    };
    set('a', p.base);
    set('under', p.base);
    set('b', p.candidate);
    set('over', p.candidate);
    $('readout').textContent = 'Δ ' + pct(p.changed_pct) + ' pixels';
    if (mode === 'heat') drawHeat();
  }
  $('time').replaceChildren();
  make($('time'), 'b', fmt(t));
  $('time').append(' / ' + fmt(duration));
  $('cursor').style.left = (t / duration) * 100 + '%';
  track.setAttribute('aria-valuenow', t);
  track.setAttribute('aria-valuetext', t + ' milliseconds');
}
function updatePlay() {
  $('play')
    .querySelector('use')
    .setAttribute('href', playing ? '#i-pause' : '#i-play');
  $('play').setAttribute('aria-label', playing ? 'Pause' : 'Play');
}
let raf;
function stop() {
  playing = false;
  cancelAnimationFrame(raf);
  updatePlay();
}
function tick(now) {
  if (!playing) return;
  const elapsed = (now - lastTime) * Number($('speed').value);
  if (elapsed >= 1) {
    lastTime += Math.floor(elapsed) / Number($('speed').value);
    seek(t + Math.floor(elapsed));
  }
  if (t >= duration) {
    if (loop) seek(0);
    else return stop();
  }
  raf = requestAnimationFrame(tick);
}
function play() {
  if (playing) return stop();
  if (t === duration) seek(0);
  playing = true;
  lastTime = performance.now();
  updatePlay();
  raf = requestAnimationFrame(tick);
}
function step(n) {
  stop();
  const i = n < 0 && t > timeline[index].t_ms ? index : clamp(index + n, 0, timeline.length - 1);
  seek(timeline[i].t_ms);
}
$('play').onclick = play;
$('start').onclick = () => {
  stop();
  seek(0);
};
$('loop').onclick = () => {
  $('loop').setAttribute('aria-pressed', (loop = !loop));
};
$('prev').onclick = () => step(-1);
$('next').onclick = () => step(1);

function zoom(n) {
  scale = clamp(n, 1, 4);
  const bound = (scale - 1) * 50;
  x = clamp(x, -bound, bound);
  y = clamp(y, -bound, bound);
  screens.style.setProperty('--x', x + '%');
  screens.style.setProperty('--y', y + '%');
  screens.style.setProperty('--z', scale);
  screens.style.cursor = scale > 1 ? 'grab' : '';
  screens.style.touchAction = scale > 1 ? 'none' : '';
  $('reset').textContent = Math.round(100 * scale) + '%';
}
function mix(n) {
  $('mix').value = n;
  screens.style.setProperty('--split', n + '%');
  screens.style.setProperty('--alpha', n / 100);
}
$('mix').oninput = () => mix(Number($('mix').value));
$('minus').onclick = () => zoom(scale - 0.25);
$('plus').onclick = () => zoom(scale + 0.25);
$('reset').onclick = () => zoom(1);
screens.onpointerdown = (e) => {
  const pane = e.target.closest('.screen');
  if (!pane) return;
  const rect = pane.getBoundingClientRect();
  const wipe = mode === 'wipe' && (scale === 1 || e.target.closest('#divider'));
  if (!wipe && scale === 1) return;
  drag = { wipe, rect, px: e.clientX, py: e.clientY, x, y };
  screens.setPointerCapture(e.pointerId);
  screens.onpointermove(e);
};
screens.onpointermove = (e) => {
  if (!drag) return;
  if (drag.wipe) mix(clamp(((e.clientX - drag.rect.left) / drag.rect.width) * 100, 0, 100));
  else {
    x = drag.x + (100 * (e.clientX - drag.px)) / drag.rect.width;
    y = drag.y + (100 * (e.clientY - drag.py)) / drag.rect.height;
    zoom(scale);
  }
};
screens.onlostpointercapture = () => (drag = null);
function view(i) {
  mode = modes[i].dataset.mode;
  $('stage').dataset.mode = mode;
  modes.forEach((b, j) => b.setAttribute('aria-pressed', i === j));
  drawHeat();
}
modes.forEach((button, i) => (button.onclick = () => view(i)));

function drawChart() {
  const canvas = $('chart'),
    w = canvas.clientWidth,
    h = canvas.clientHeight,
    dpr = devicePixelRatio || 1;
  canvas.width = w * dpr;
  canvas.height = h * dpr;
  const g = canvas.getContext('2d');
  g.scale(dpr, dpr);
  const X = (ms) => (ms * w) / duration,
    lane = (h - 23) / 3;
  const line = (x, y, x2, y2, c) => {
    g.strokeStyle = c;
    g.beginPath();
    g.moveTo(x, y);
    g.lineTo(x2, y2);
    g.stroke();
  };
  const ticks = Math.max(2, Math.floor(w / 105));
  const steps = [
    10, 20, 50, 100, 200, 250, 500, 1000, 2000, 5000, 10000, 15000, 30000, 60000, 120000, 300000,
  ];
  const interval = steps.find((i) => i >= duration / ticks) || duration;
  g.fillStyle = color('muted');
  g.font = '11px Consolas,monospace';
  for (let ms = 0; ms < duration; ms += interval) {
    const x = X(ms);
    if (ms && x > w - 42) continue;
    g.textAlign = ms ? 'center' : 'left';
    g.fillText(ms < 1000 ? ms + 'ms' : +(ms / 1000).toFixed(2) + 's', x, 11);
    line(x + 0.5, 23, x + 0.5, h, color('line'));
  }
  for (let i = 0; i <= 3; i++) line(0, 23 + i * lane, w, 23 + i * lane, color('line'));
  const bottom = 23 + lane - 2;
  g.beginPath();
  g.moveTo(0, bottom);
  let prev = bottom;
  for (const p of timeline) {
    const x = X(p.t_ms);
    g.lineTo(x, prev);
    prev = bottom - ((lane - 6) * p.changed_pct) / Math.max(1, summary.peak_pct);
    g.lineTo(x, prev);
  }
  g.strokeStyle = color('mint');
  g.lineWidth = 1.6;
  g.stroke();
  g.lineTo(w, bottom);
  g.closePath();
  g.globalAlpha = 0.2;
  g.fillStyle = color('mint');
  g.fill();
  g.globalAlpha = 1;
  const maxShift = Math.max(0.001, ...candidate.shifts.map((s) => s.value));
  for (const s of candidate.shifts) {
    const height = ((lane - 7) * s.value) / maxShift;
    g.fillStyle = color('purple');
    g.fillRect(X(s.t_ms) - 2, 23 + 2 * lane - 2 - height, 4, height);
  }
  const maxFrame = Math.max(frameLimit * 1.3, summary.candidate.loaf_ms, 1);
  const Y = (v) => h - 2 - ((lane - 6) * v) / maxFrame;
  for (const f of candidate.long_frames) {
    const p = X(f.t_ms),
      q = Y(f.duration_ms);
    g.fillStyle = color(f.duration_ms > frameLimit ? 'coral' : 'muted');
    g.fillRect(p, q, Math.max(3, X(f.duration_ms)), h - q - 2);
  }
  g.lineWidth = 1;
  g.setLineDash([4, 5]);
  g.globalAlpha = 0.55;
  const y = Y(frameLimit);
  line(0, y, w, y, color('coral'));
  g.globalAlpha = 1;
  g.fillStyle = color('coral');
  g.textAlign = 'right';
  g.fillText(frameLimit + 'ms', w - 3, Math.max(h - lane + 11, y - 4));
}
new ResizeObserver(drawChart).observe(track);
function point(e) {
  const box = track.getBoundingClientRect(),
    x = clamp(e.clientX - box.left, 0, box.width);
  const ms = Math.round((duration * x) / box.width);
  const lane = Math.floor(((e.clientY - box.top - 23) * 3) / (box.height - 23));
  const near = (t) => Math.abs(t - ms) < (duration * 9) / box.width;
  const f = issues.find(
    (i) =>
      (i.type === 'layout' && lane === 1 && near(i.t_ms)) ||
      (i.type === 'long_frame' && lane === 2 && ms >= i.t_ms && ms <= i.end_ms) ||
      (i.type === 'flicker' && lane === 0 && ms >= i.t_ms && ms < i.end_ms),
  );
  const shift = lane === 1 && candidate.shifts.find((s) => near(s.t_ms));
  const slow = lane === 2 && candidate.long_frames.find((l) => ms >= l.t_ms && ms <= l.t_ms + l.duration_ms);
  const msg = shift
    ? (shift.sources?.[0]?.selector || 'Shift') + '  +' + shift.value.toFixed(3)
    : slow
      ? (slow.scripts?.[0]?.function_name || 'Long frame') + '  ' + slow.duration_ms + ' ms'
      : pct(timeline[at(ms)].changed_pct) + ' pixels';
  const tip = $('tip');
  tip.textContent = ms + ' ms  ·  ' + msg;
  tip.style.display = 'block';
  tip.style.left = clamp(x, tip.offsetWidth / 2, box.width - tip.offsetWidth / 2) + 'px';
  return { ms, f };
}
track.onpointerdown = (e) => {
  stop();
  track.setPointerCapture(e.pointerId);
  const { ms, f } = point(e);
  if (f) jump(issues.indexOf(f));
  else seek(ms);
};
track.onpointermove = (e) => {
  const { ms } = point(e);
  if (track.hasPointerCapture(e.pointerId)) seek(ms);
};
track.onpointerleave = track.onpointerup = () => {
  $('tip').style.display = 'none';
};

function toast(msg) {
  const el = $('toast');
  el.textContent = msg;
  el.style.display = 'block';
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => (el.style.display = 'none'), 2300);
}
$('theme').onclick = () => {
  document.documentElement.classList.toggle('light');
  $('verdict').style.setProperty('--accent', color(issues.length ? 'coral' : 'mint'));
  drawChart();
};
$('copy').onclick = async () => {
  try {
    await navigator.clipboard.writeText(report.markdown);
    toast('Markdown copied');
  } catch {
    window.prompt('Copy this Markdown', report.markdown);
  }
};
$('save').onclick = async () => {
  stop();
  const ms = t,
    p = timeline[index],
    a = $('a'),
    b = $('b');
  try {
    await Promise.all([a.decode(), b.decode()]);
  } catch {
    return toast('Frame is still loading. Try again.');
  }
  const canvas = document.createElement('canvas');
  const w = Math.min(750, Math.round(820 * ratio)),
    h = Math.round(w / ratio);
  canvas.width = 2 * w + 100;
  canvas.height = h + 182;
  const g = canvas.getContext('2d');
  g.fillStyle = '#13151a';
  g.fillRect(0, 0, canvas.width, canvas.height);
  g.font = 'bold 29px Arial';
  g.fillStyle = '#66e5c0';
  g.fillText('jankdiff', 40, 49);
  g.fillStyle = '#fff';
  g.fillText(report.title, 170, 49, canvas.width - 210);
  g.font = '20px monospace';
  g.fillStyle = '#b2b5c4';
  g.fillText('Base', 40, 98);
  g.fillText('Candidate', w + 60, 98);
  g.drawImage(a, 40, 115, w, h);
  g.drawImage(b, w + 60, 115, w, h);
  g.fillText(ms + ' ms    ' + pct(p.changed_pct) + ' pixels changed', 40, h + 157);
  const link = document.createElement('a');
  link.download = 'jankdiff-' + ms + 'ms.png';
  link.href = canvas.toDataURL();
  link.click();
};
$('help').onclick = () => $('shortcuts').showModal();
$('close').onclick = () => $('shortcuts').close();
addEventListener('keydown', (e) => {
  if (
    e.altKey ||
    e.metaKey ||
    e.ctrlKey ||
    $('motion').open ||
    $('shortcuts').open ||
    /INPUT|SELECT/.test(e.target.tagName)
  )
    return;
  const key = e.key.toLowerCase();
  if (key === ' ' && e.target.tagName === 'BUTTON' && e.target.matches(':focus-visible')) return;
  const actions = {
    ' ': play,
    ',': () => step(-1),
    '.': () => step(1),
    arrowleft: () => step(-1),
    arrowright: () => step(1),
    home: () => {
      stop();
      seek(0);
    },
    end: () => {
      stop();
      seek(duration);
    },
    f: () => jump(0),
    p: () => jump(selected - 1),
    n: () => jump(selected + 1),
    0: () => zoom(1),
    '?': $('help').onclick,
  };
  if (['1', '2', '3', '4'].includes(key)) view(Number(key) - 1);
  else if (actions[key]) {
    e.preventDefault();
    actions[key]();
  }
});
view(0);
seek(0);
if (issues.length)
  jump(
    Math.max(
      0,
      issues.findIndex((i) => i.type === 'long_frame'),
    ),
  );
