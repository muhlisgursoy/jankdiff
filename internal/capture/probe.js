(() => {
  const shifts = [],
    long_frames = [],
    animations = [];
  const supported = PerformanceObserver.supportedEntryTypes;
  let trigger;
  const selector = (node) => {
    if (!node?.localName) return '(removed element)';
    if (node.id) return '#' + CSS.escape(node.id);
    return (
      node.localName +
      Array.from(node.classList)
        .slice(0, 2)
        .map((c) => '.' + CSS.escape(c))
        .join('')
    );
  };
  const rect = (r) => [r.x, r.y, r.width, r.height].map(Math.round);
  const round = (n) => Math.round(n * 10) / 10;
  const safeURL = (str) => {
    try {
      const url = new URL(str);
      return /^https?:$/.test(url.protocol) ? url.origin + url.pathname : url.protocol;
    } catch {
      return '';
    }
  };
  const observe = (type, fn) => {
    if (!supported.includes(type)) return;
    new PerformanceObserver((list) => list.getEntries().forEach(fn)).observe({ type, buffered: true });
  };
  observe('layout-shift', (e) => {
    if (e.hadRecentInput) return;
    shifts.push({
      t_ms: e.startTime,
      value: e.value,
      sources: (e.sources || []).map((s) => ({
        selector: selector(s.node),
        before: rect(s.previousRect),
        after: rect(s.currentRect),
      })),
    });
  });
  observe('long-animation-frame', (e) => {
    long_frames.push({
      t_ms: e.startTime,
      duration_ms: round(e.duration),
      blocking_ms: round(e.blockingDuration),
      scripts: e.scripts
        .map((s) => ({
          source_url: safeURL(s.sourceURL),
          invoker: s.invoker,
          function_name: s.sourceFunctionName,
          char_position: s.sourceCharPosition ?? -1,
          duration_ms: round(s.duration),
          forced_layout_ms: round(s.forcedStyleAndLayoutDuration),
        }))
        .sort((a, b) => b.duration_ms - a.duration_ms),
    });
  });
  for (const type of ['transitionstart', 'animationstart']) {
    addEventListener(
      type,
      (e) => {
        if (animations.length < 500)
          animations.push({
            t_ms: e.timeStamp,
            name: e.animationName || e.propertyName,
            selector: selector(e.target),
          });
      },
      true,
    );
  }
  window.__jankdiff = {
    start(event) {
      trigger = performance.now();
      if (event)
        addEventListener(
          event,
          (e) => {
            trigger = e.timeStamp;
          },
          { once: true, capture: true },
        );
    },
    read() {
      const zero = trigger ?? 0;
      const relative = (rows) =>
        rows.filter((e) => e.t_ms >= zero).map((e) => ({ ...e, t_ms: Math.round(e.t_ms - zero) }));
      const first = performance.getEntriesByName('first-paint', 'paint')[0];
      return {
        epoch: performance.timeOrigin + zero,
        // paintTime precedes presentation. Older browsers can round the
        // presentation time up, so leave a small margin on the fallback.
        firstPaint: Math.max(0, first?.paintTime ?? (first?.startTime ?? 0) - 5),
        started: trigger != null,
        supported: supported.includes('layout-shift') && supported.includes('long-animation-frame'),
        trace: {
          duration_ms: Math.round(performance.now() - zero),
          shifts: relative(shifts),
          long_frames: relative(long_frames),
          animations: relative(animations),
        },
      };
    },
  };
})();
