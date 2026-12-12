'use strict';

const byId = id => document.getElementById(id);
const themes = [...document.querySelectorAll('[data-theme]')];
const views = [...document.querySelectorAll('[data-view]')];
const viewer = byId('viewer');
const shot = byId('shot');
const large = byId('large');
const params = new URLSearchParams(location.search);
let theme = themes.find(b => b.dataset.theme === params.get('theme')) || themes[0];
let mode = views.find(b => b.dataset.view === params.get('view')) || views[0];

function press(group, active) {
  for (const button of group) button.setAttribute('aria-pressed', String(button === active));
}

function update() {
  press(themes, theme);
  press(views, mode);
  const title = theme.querySelector('span').textContent;
  const number = themes.indexOf(theme) + 1;
  const src = `shots/${theme.dataset.theme}-${mode.dataset.view}.webp`;
  byId('label').textContent = '0' + number + ' / ' + title;
  byId('current').textContent = `${number}/${themes.length} · ${title} · ${mode.textContent}`;
  byId('swap').textContent = mode === views[0] ? 'Watch' : 'Browse';
  shot.alt = large.alt = title + ', ' + mode.textContent;
  shot.src = large.src = src;
}

function step(delta) {
  theme = themes[(themes.indexOf(theme) + delta + themes.length) % themes.length];
  update();
}

for (const button of themes) button.onclick = () => {
  theme = button;
  update();
};
for (const button of views) button.onclick = () => {
  mode = button;
  update();
};
shot.onload = () => shot.classList.add('loading');
shot.onanimationend = () => shot.classList.remove('loading');
byId('prev').onclick = () => step(-1);
byId('next').onclick = () => step(1);
byId('swap').onclick = () => {
  mode = mode === views[0] ? views[1] : views[0];
  update();
};
byId('expand').onclick = () => viewer.showModal();
byId('close').onclick = () => viewer.close();
function zoom(active) {
  large.parentElement.classList.toggle('zoom', active);
  byId('zoom').textContent = active ? 'Fit' : 'Zoom in';
}
byId('zoom').onclick = large.onclick = () => zoom(!large.parentElement.classList.contains('zoom'));
viewer.onclose = () => zoom(false);
viewer.onkeydown = e => {
  if (large.parentElement.classList.contains('zoom')) return;
  if (e.key === 'ArrowLeft') step(-1);
  if (e.key === 'ArrowRight') step(1);
};
update();

function copyButton(id, value) {
  const button = byId(id), original = button.textContent;
  let timer;
  button.setAttribute('aria-live', 'polite');
  button.onclick = async () => {
    try {
      await navigator.clipboard.writeText(value());
      button.textContent = 'Copied';
    } catch {
      window.prompt(original, value());
    }
    clearTimeout(timer);
    timer = setTimeout(() => button.textContent = original, 1800);
  };
}
copyButton('copy', () => byId('commands').textContent);
copyButton('share', () => {
  const url = new URL(location.href);
  url.search = new URLSearchParams({theme:theme.dataset.theme, view:mode.dataset.view});
  url.hash = 'themes';
  return url.href;
});

const lights = byId('lights');
function switchLights(dark) {
  document.documentElement.classList.toggle('night', dark);
  lights.lastElementChild.textContent = dark ? 'Light mode' : 'Night mode';
}
switchLights(document.documentElement.classList.contains('night'));
lights.onclick = () => {
  const dark = !document.documentElement.classList.contains('night');
  switchLights(dark);
  try { localStorage.setItem('kirameki-night', String(dark)); } catch { /* Session only. */ }
};

const replay = byId('replay');
const tape = document.querySelector('.tape');
tape.onanimationend = () => tape.classList.remove('spinning');
replay.onclick = () => {
  const cached = replay.textContent === 'Show cached replay';
  document.querySelector('.path').textContent = cached ? 'Disk → Player' : 'Network → Disk → Player';
  replay.textContent = cached ? 'Show first playback' : 'Show cached replay';
  tape.classList.add('spinning');
};

// The scale uses the 1.2 GB benchmark reference. Inequalities remain in the readout.
const readings = { '720p':['340 MB',28.3], '480p':['<320 MB',26.7], Edge:['>1.2 GB',100] };
const memory = document.querySelectorAll('[data-memory]');
for (const button of memory) button.onclick = () => {
  const [label, width] = readings[button.dataset.memory];
  press(memory, button);
  byId('meter').textContent = label;
  document.querySelector('.scale').style.setProperty('--reading', width + '%');
};

// Let the page stay visible without motion support and when visitors jump to a link.
if ('IntersectionObserver' in window && Element.prototype.animate) {
  const reduced = matchMedia('(prefers-reduced-motion: reduce)');
  const active = new Map();
  const visible = new WeakSet();
  const groups = [
    '.clerk, .poster h1, .poster p, .poster .actions, .poster small, .tv',
    '.library .line, .rack',
    '.chapter .line',
    '.guide > div',
    '.bench > div',
    '.manual .lead, .manual li, .manual .actions, footer'
  ];
  const delays = new Map();
  function enter(item, fromTop) {
    if (visible.has(item)) return;
    visible.add(item);
    if (reduced.matches || active.has(item) || item.matches(':focus-within')) return;
    const animation = item.animate([
      { opacity:0, translate:fromTop ? '0 -18px' : '0 18px' },
      { opacity:1, translate:'0 0' }
    ], {
      duration:560, easing:'cubic-bezier(.22,1,.36,1)', fill:'backwards',
      delay:delays.get(item)
    });
    active.set(item, animation);
    animation.onfinish = animation.oncancel = () => active.delete(item);
  }
  const observer = new IntersectionObserver(entries => {
    for (const entry of entries) {
      if (entry.isIntersecting) enter(entry.target, entry.boundingClientRect.top < 0);
      else visible.delete(entry.target);
    }
  });
  for (const selector of groups) {
    document.querySelectorAll(selector).forEach((item, i) => {
      delays.set(item, Math.min(i, 4) * 48);
      observer.observe(item);
    });
  }
  // Start the first frame before the observer's asynchronous callback.
  if (!reduced.matches) {
    const initial = [...delays.keys()].filter(item => {
      const rect = item.getBoundingClientRect();
      return rect.bottom > 0 && rect.top < innerHeight;
    });
    initial.forEach(item => enter(item, false));
  }
  reduced.addEventListener('change', () => {
    if (reduced.matches) for (const animation of active.values()) animation.cancel();
  });
  document.addEventListener('focusin', event => {
    for (const [item, animation] of active) if (item.contains(event.target)) animation.finish();
  });
}
