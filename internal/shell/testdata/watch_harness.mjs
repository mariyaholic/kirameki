// Headless harness for internal/shell/watch.js. It builds a tiny page context
// (no browser engine) and drives the real script, so the interception rules are
// checked without a WebView2 session.
//
// usage: node watch_harness.mjs <path to watch.js> <home url>
import { readFileSync } from 'node:fs';
import vm from 'node:vm';

const [, , scriptPath, home] = process.argv;
if (!scriptPath || !home) {
  console.error('usage: watch_harness.mjs <watch.js> <home url>');
  process.exit(2);
}
const source = readFileSync(scriptPath, 'utf8');

let failures = 0;
function check(name, cond, detail) {
  if (cond) {
    console.log('ok - ' + name);
  } else {
    failures++;
    console.error('FAIL - ' + name + (detail ? ': ' + detail : ''));
  }
}

function boot(opts = {}) {
  const nav = [];
  const backs = [];
    const docListeners = {};
  const winListeners = {};
  const els = new Map();
  const timers = [];
  let clock = 0;
  let href = opts.href || 'https://www.youtube.com/';

  function advance(ms) {
    const until = clock + ms;
    while (timers.length && timers[0].at <= until) {
      const { fn, at } = timers.shift();
      clock = at;
      fn();
    }
    clock = until;
  }

  const location = {};
  Object.defineProperty(location, 'href', {
    get: () => href,
    // A navigation is requested, not finished: the old page keeps running
    // until it unloads. A second click before that sees the same old page.
    set: (v) => { nav.push(v); },
  });
  location.assign = (v) => { nav.push(v); };
  location.replace = (v) => { nav.push(v); };

  const document = {
    addEventListener(type, fn) { (docListeners[type] ||= []).push(fn); },
    getElementById(id) { return els.get(id) || null; },
    createElement(tag) {
      const el = {
        tagName: tag, id: '', textContent: '', style: { cssText: '' }, handlers: {},
        addEventListener(type, fn) { (this.handlers[type] ||= []).push(fn); },
        click() { for (const fn of this.handlers.click || []) fn({ stopPropagation() {} }); },
      };
      return el;
    },
    documentElement: {
      appendChild(el) { if (el.id) els.set(el.id, el); },
    },
  };

  const history = {
    pushState(_state, _title, url) {
      if (url) href = new URL(url, href).href;
    },
    replaceState(_state, _title, url) {
      if (url) href = new URL(url, href).href;
    },
    back() { backs.push(href); },
  };
  Object.defineProperty(location, 'hostname', { get: () => new URL(href).hostname });

  const opened = [];
  const fetchCalls = [];
  class MediaSource {
    static isTypeSupported() { return true; }
    addSourceBuffer() { return 'buffer'; }
  }
  class ManagedMediaSource extends MediaSource {}
  class WebKitMediaSource extends MediaSource {}
  class Element {
    attributes = new Map();
    constructor(tagName) { this.tagName = tagName; }
    setAttribute(name, value) { this.attributes.set(name.toLowerCase(), String(value)); }
    setAttributeNS(_namespace, name, value) { this.attributes.set(name.toLowerCase(), String(value)); }
    getAttribute(name) { return this.attributes.get(name.toLowerCase()) ?? null; }
  }
  class HTMLMediaElement extends Element {
    loadCalls = 0;
    play() { return Promise.resolve('played'); }
    canPlayType() { return 'probably'; }
    load() { this.loadCalls++; }
    get src() { return this.getAttribute('src') ?? ''; }
    set src(value) { this.attributes.set('src', String(value)); }
  }
  class HTMLSourceElement extends Element {
    constructor() { super('SOURCE'); }
    get src() { return this.getAttribute('src') ?? ''; }
    set src(value) { this.attributes.set('src', String(value)); }
  }
  class XMLHttpRequest {
    openCalls = [];
    sendCalls = [];
    headerCalls = [];
    events = [];
    open(...args) { this.openCalls.push(args); }
    send(...args) { this.sendCalls.push(args); }
    setRequestHeader(...args) {
      if (!this.openCalls.length) throw new Error('InvalidStateError');
      this.headerCalls.push(args);
    }
    dispatchEvent(event) {
      this.events.push(event.type);
      this['on' + event.type]?.(event);
    }
  }
  const stageCalls = [];
  const leaveCalls = [];
  const window = {
    addEventListener(type, fn) { (winListeners[type] ||= []).push(fn); },
    open(url) { opened.push(url); return {}; },
    fetch(...args) {
      fetchCalls.push(args);
      return Promise.resolve('fetched');
    },
    Element,
    MediaSource,
    ManagedMediaSource,
    WebKitMediaSource,
    HTMLMediaElement,
    HTMLSourceElement,
    XMLHttpRequest,
    kiramekiStage(...args) { stageCalls.push(args); },
    kiramekiLeave(...args) { leaveCalls.push(args); },
  };

  const sandbox = {
    window, document, history, location, URL, Date, Event, console,
    setTimeout(fn, delay) {
      timers.push({ fn, at: clock + delay });
      timers.sort((a, b) => a.at - b.at);
    },
    encodeURIComponent, Promise,
  };
  sandbox.globalThis = sandbox;
  vm.createContext(sandbox);
  const inject = () => vm.runInContext(source.replaceAll('{{HOME}}', opts.home ?? home), sandbox,
    { filename: 'watch.js' });
  inject();

  function fire(type, event) {
    for (const fn of docListeners[type] || []) fn(event);
  }

  function fireWindow(type) {
    for (const fn of winListeners[type] || []) fn({ type });
  }

  function click(url) {
    const target = {
      href: url,
      getAttribute(name) { return name === 'href' ? url?.attribute : null; },
      closest(sel) { return sel === 'a[href]' ? this : null; },
    };
    let prevented = 0;
    let stopped = 0;
    fire('click', {
      target,
      preventDefault() { prevented++; },
      stopPropagation() { stopped++; },
    });
    return { prevented, stopped };
  }

  function middleClick(url) {
    const target = { href: url, closest(sel) { return sel === 'a[href]' ? this : null; } };
    let prevented = 0;
    fire('auxclick', { target, button: 1, preventDefault() { prevented++; }, stopPropagation() {} });
    return { prevented };
  }

  return { nav, backs, els, click, middleClick, fire, fireWindow, location, history, window, opened,
    fetchCalls, advance, inject, stageCalls, leaveCalls };
}

const watch = 'https://www.youtube.com/watch?v=aqz-KE-bpKQ';
const stream = 'https://rr3---sn-test.googlevideo.com/videoplayback?itag=18';
const blob = 'blob:https://www.youtube.com/preview';
const browse = 'https://www.youtube.com/youtubei/v1/browse';
const dest = (u) => home + '#play=' + encodeURIComponent(u);
const isWatchNav = (u) => /youtube\.com\/watch\?v=/.test(u);

// 1. A watch link on a YouTube page sends the window back to the local watch
// view instead of starting a player behind a page that has no stage.
{
  const page = boot({});
  const r = page.click(watch);
  check('watch click is cancelled', r.prevented === 1 && r.stopped === 1, JSON.stringify(r));
  check('watch click opens the local watch view', page.nav.length === 1 && page.nav[0] === dest(watch),
    JSON.stringify(page.nav));
  check('watch click loads no watch page', page.nav.every((u) => !isWatchNav(u)), JSON.stringify(page.nav));
}

// 2. A second click while the first navigation is pending is coalesced.
{
  const page = boot({});
  page.click(watch);
  page.click(watch);
  check('repeat click coalesces', page.nav.length === 1, JSON.stringify(page.nav));
  page.advance(1999);
  page.click(watch);
  check('repeat click is still coalesced after 1999 ms', page.nav.length === 1);
  page.advance(1);
  page.click(watch);
  check('repeat click hands off again after 2000 ms', page.nav.length === 2);
}

// 3. Browse and search links are left alone.
{
  const page = boot({});
  const r = page.click('https://www.youtube.com/results?search_query=lofi');
  check('browse link is not intercepted', r.prevented === 0 && page.nav.length === 0);
}

// 3b. On the app page the card handler owns the link: it carries the title and
// channel, enters the watch view first, then posts. Interception would bypass
// that ordering.
{
  const page = boot({ href: home });
  const r = page.click(watch);
  check('app page keeps its own play path', r.prevented === 0 && page.nav.length === 0,
    JSON.stringify({ r, nav: page.nav }));
}

// 4. Shorts and youtu.be become canonical watch links in the destination.
{
  const page = boot({});
  page.click('https://www.youtube.com/shorts/dQw4w9WgXcQ');
  page.click('https://youtu.be/abcdefghijk');
  check('shorts canonicalised', page.nav[0] === dest('https://www.youtube.com/watch?v=dQw4w9WgXcQ'),
    JSON.stringify(page.nav));
  check('short link canonicalised', page.nav[1] === dest('https://www.youtube.com/watch?v=abcdefghijk'),
    JSON.stringify(page.nav));
}

for (const [kind, url] of [
  ['live', 'https://www.youtube.com/live/aqz-KE-bpKQ'],
  ['embed', 'https://www.youtube.com/embed/aqz-KE-bpKQ'],
  ['legacy v', 'https://www.youtube.com/v/aqz-KE-bpKQ'],
  ['music', 'https://music.youtube.com/watch?v=aqz-KE-bpKQ'],
  ['no-cookie', 'https://www.youtube-nocookie.com/embed/aqz-KE-bpKQ'],
]) {
  const page = boot();
  check(`${kind} link is canonicalised`, page.click(url).prevented === 1 && page.nav[0] === dest(watch));
}

for (const type of ['yt-navigate-finish', 'DOMContentLoaded', 'popstate']) {
  const page = boot({ href: watch });
  if (type === 'DOMContentLoaded') page.fire(type, {});
  else page.fireWindow(type);
  check(`${type} hands off a watch location`, page.nav.length === 1 && page.nav[0] === dest(watch));
}

{
  const page = boot({ home: '' });
  const click = page.click(watch);
  const notice = page.els.get('kirameki-notice');
  check('missing HOME cancels the watch click and shows the restart notice',
    click.prevented === 1 && page.nav.length === 0 &&
    notice?.textContent === 'Kirameki could not reach its player. Restart the app.');
  page.advance(2000);
  page.click(watch);
  check('missing HOME reuses the notice', !!notice && page.els.get('kirameki-notice') === notice);
}

{
  const page = boot();
  const open = page.window.open;
  page.inject();
  check('reinjection leaves window.open alone', page.window.__kirameki === 1 && page.window.open === open);
  page.fireWindow('pagehide');
  check('pagehide hides the stage', JSON.stringify(page.stageCalls) === '[[0,0,0,0]]');
  check('pagehide calls leave once', JSON.stringify(page.leaveCalls) === '[[]]');
  check('reinjection registers only one click handler', page.click(watch).prevented === 1);
}

// 5. SPA navigation to a watch page goes to the local watch view.
{
  const page = boot({});
  page.history.pushState(null, '', '/watch?v=aqz-KE-bpKQ');
  check('spa watch navigation opens the watch view', page.nav.length === 1 && page.nav[0] === dest(watch),
    JSON.stringify(page.nav));
  check('spa watch navigation does not step back', page.backs.length === 0, JSON.stringify(page.backs));
}

// 6. The app's own page gets no return button.
{
  const page = boot({ href: home });
  page.fire('DOMContentLoaded', {});
  check('no return button on the app page', !page.els.get('kirameki-home'));
}

// 7. The return button exists off the app page and goes home.
{
  const page = boot({});
  page.fire('DOMContentLoaded', {});
  const button = page.els.get('kirameki-home');
  check('return button appears on youtube', !!button);
  if (button) {
    button.click();
    check('return button goes home', page.nav[0] === home, JSON.stringify(page.nav));
  }
}

// 8. replaceState onto a watch address opens the watch view too.
{
  const page = boot({});
  page.history.replaceState(null, '', '/watch?v=aqz-KE-bpKQ');
  check('replaceState opens the watch view', page.nav.length === 1 && page.nav[0] === dest(watch),
    JSON.stringify(page.nav));
  check('replaceState does not step back', page.backs.length === 0, JSON.stringify(page.backs));
}

// 9. A middle click on a watch link opens nothing and opens the watch view.
{
  const page = boot({});
  const r = page.middleClick(watch);
  check('middle click is cancelled', r.prevented === 1, JSON.stringify(r));
  check('middle click opens the watch view', page.nav.length === 1 && page.nav[0] === dest(watch),
    JSON.stringify(page.nav));
}

{
  const page = boot();
  check('SVG click reads href.baseVal', page.click({ baseVal: '/watch?v=aqz-KE-bpKQ' }).prevented === 1 &&
    page.nav[0] === dest(watch));
  check('SVG middle click reads href.baseVal',
    page.middleClick({ baseVal: '/watch?v=dQw4w9WgXcQ' }).prevented === 1 &&
    page.nav[1] === dest('https://www.youtube.com/watch?v=dQw4w9WgXcQ'));
  page.advance(2000);
  check('click falls back to the href attribute', page.click({ attribute: watch }).prevented === 1 &&
    page.nav[2] === dest(watch));
}

// 10. window.open of a watch link opens nothing and opens the watch view.
{
  const page = boot({});
  const w = page.window.open('https://youtu.be/aqz-KE-bpKQ');
  check('window.open of a watch link opens the watch view',
    w === null && page.nav.length === 1 && page.nav[0] === dest(watch) && page.opened.length === 0,
    JSON.stringify({ nav: page.nav, opened: page.opened }));
  page.window.open('https://www.youtube.com/about');
  check('window.open of another page still opens', page.opened.length === 1, JSON.stringify(page.opened));
}

// 13. On YouTube the page finds no stream format and play() is refused.
{
  const page = boot({});
  const video = new page.window.HTMLMediaElement('VIDEO');
  check('no stream format is supported on youtube',
    page.window.MediaSource.isTypeSupported('video/webm; codecs="av01.0.08M.08"') === false);
  for (const name of ['MediaSource', 'ManagedMediaSource', 'WebKitMediaSource']) {
    let error;
    try { new page.window[name]().addSourceBuffer('video/mp4'); } catch (e) { error = e; }
    check(`${name} rejects direct source buffer creation`, error?.message === 'Kirameki plays video in mpv');
  }
  let refused = false;
  await video.play().catch(() => { refused = true; });
  check('play() is refused on youtube', refused);
  check('canPlayType rejects progressive MP4 on youtube', video.canPlayType('video/mp4') === '');
  video.load();
  check('load() is suppressed on youtube', video.loadCalls === 0);

  for (const [kind, url] of [['progressive', stream], ['blob', blob]]) {
    video.src = url;
    check(`video src property blocks ${kind} URLs on youtube`, video.src === '');

    const audio = new page.window.HTMLMediaElement('AUDIO');
    const source = new page.window.HTMLSourceElement();
    source.src = url;
    check(`source src property blocks ${kind} URLs on youtube`, source.src === '');
    for (const media of [video, audio, source]) media.setAttribute('SrC', url);
    check(`media src attributes block ${kind} URLs on youtube`,
      [video, audio, source].every((media) => media.getAttribute('src') === null));
    for (const media of [video, audio, source]) media.setAttributeNS(null, 'src', url);
    check(`namespaced setter blocks ${kind} URLs on youtube`,
      [video, audio, source].every((media) => media.getAttribute('src') === null));
  }
  const poster = 'https://i.ytimg.com/vi/aqz-KE-bpKQ/hqdefault.jpg';
  const image = new page.window.Element('IMG');
  const source = new page.window.HTMLSourceElement();
  source.src = 'https://www.youtube.com/example.mp4';
  video.src = 'https://www.youtube.com/example.mp4';
  video.setAttribute('poster', poster);
  image.setAttribute('src', poster);
  image.setAttributeNS(null, 'src', stream);
  check('other media properties and attributes pass through',
    video.src === 'https://www.youtube.com/example.mp4' && video.getAttribute('poster') === poster &&
    source.src === video.src && image.getAttribute('src') === stream);

  for (const [kind, input] of [['string', stream], ['Request-like object', { url: stream }],
    ['URL object', new URL(stream)], ['relative URL', '//rr3---sn-test.googlevideo.com/videoplayback?itag=18']]) {
    const error = await page.window.fetch(input).catch((error) => error);
    check(`fetch blocks a progressive stream from a ${kind}`,
      error?.name === 'TypeError' && error.message === 'Kirameki plays video in mpv');
  }
  const nonstandardStream = await page.window.fetch('https://googlevideo.com/some/other/path').catch((error) => error);
  check('fetch blocks another googlevideo path', nonstandardStream?.name === 'TypeError');
  const init = { method: 'POST' };
  const result = await page.window.fetch(browse, init);
  check('fetch passes through youtubei requests', result === 'fetched' && page.fetchCalls.length === 1 &&
    page.fetchCalls[0][0] === browse && page.fetchCalls[0][1] === init);
  check('fetch permits googlevideo generate_204',
    await page.window.fetch('https://rr3.googlevideo.com/generate_204?test=1') === 'fetched');

  const xhr = new page.window.XMLHttpRequest();
  xhr.open('GET', stream);
  let headerError;
  try { xhr.setRequestHeader('Range', 'bytes=0-1'); } catch (e) { headerError = e; }
  check('XHR ignores headers after blocked open', !headerError && xhr.headerCalls.length === 0);
  xhr.send();
  check('XHR blocks a progressive stream', xhr.openCalls.length === 0 && xhr.sendCalls.length === 0);
  check('blocked XHR events are asynchronous', xhr.events.length === 0);
  page.advance(0);
  check('blocked XHR dispatches error then loadend', String(xhr.events) === 'error,loadend');
  xhr.open('GET', browse);
  xhr.setRequestHeader('Accept', 'application/json');
  xhr.send();
  check('XHR passes through youtubei requests after a blocked request',
    xhr.openCalls.length === 1 && xhr.openCalls[0][0] === 'GET' && xhr.openCalls[0][1] === browse &&
    xhr.headerCalls.length === 1 && xhr.sendCalls.length === 1);

  const fallback = new page.window.XMLHttpRequest();
  fallback.dispatchEvent = undefined;
  fallback.onerror = fallback.onloadend = (event) => fallback.events.push(event.type);
  fallback.open('GET', stream);
  fallback.send();
  page.advance(0);
  check('blocked XHR calls handlers when dispatchEvent is unavailable', String(fallback.events) === 'error,loadend');
}

// 14. The app's own page keeps its media untouched.
{
  const page = boot({ href: home });
  const video = new page.window.HTMLMediaElement('VIDEO');
  check('app page keeps stream formats', page.window.MediaSource.isTypeSupported('video/mp4') === true);
  check('app page keeps canPlayType', video.canPlayType('video/mp4') === 'probably');
  const result = await page.window.fetch(stream);
  check('app page keeps fetch', result === 'fetched' && page.fetchCalls[0]?.[0] === stream);
  const xhr = new page.window.XMLHttpRequest();
  xhr.open('GET', stream);
  xhr.send();
  check('app page keeps XHR', xhr.openCalls[0]?.[1] === stream && xhr.sendCalls.length === 1);
}

if (failures) {
  console.error(`${failures} check(s) failed`);
  process.exit(1);
}
console.log('all watch.js checks passed');
