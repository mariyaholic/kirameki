// Runs before every page in the Kirameki window. A YouTube watch address on a
// YouTube page is cancelled and sent back to the local page, which opens the
// watch view and hands the link to the embedded player. The player page (and
// its AV1 stream) never loads in the browser engine.
(function () {
  if (window.__kirameki) return;
  window.__kirameki = 1;
  var sent = {};
  var HOME = '{{HOME}}';

  // The local page runs its own play path (title and channel hints, then the
  // watch view). Interception exists for YouTube pages inside the window.
  function onHome() {
    try { return HOME && location.href.indexOf(HOME) === 0; } catch (e) { return false; }
  }

  // The video draws into a native child window placed by this page. When a
  // document goes away, hide that child and end the embedded player, because
  // whatever replaces the page has no stage.
  function leave() {
    try {
      if (typeof window.kiramekiStage === 'function') window.kiramekiStage(0, 0, 0, 0);
    } catch (e) {}
    try {
      if (typeof window.kiramekiLeave === 'function') window.kiramekiLeave();
    } catch (e) {}
  }
  window.addEventListener('pagehide', leave, true);

  function watchURL(href) {
    try {
      var u = new URL(href, location.href);
      var h = u.hostname.replace(/^www\./, '').replace(/^m\./, '');
      if (h === 'youtu.be') {
        var p = u.pathname.slice(1);
        return p ? 'https://www.youtube.com/watch?v=' + p : null;
      }
      if (h !== 'youtube.com' && h !== 'music.youtube.com' && h !== 'youtube-nocookie.com') return null;
      if (u.pathname === '/watch' && u.searchParams.get('v')) {
        return 'https://www.youtube.com/watch?v=' + u.searchParams.get('v');
      }
      var m = u.pathname.match(/^\/(shorts|live|embed|v)\/([A-Za-z0-9_-]{11})/);
      if (m) return 'https://www.youtube.com/watch?v=' + m[2];
    } catch (e) {}
    return null;
  }

  function notice(text) {
    if (document.getElementById('kirameki-notice')) return;
    var n = document.createElement('div');
    n.id = 'kirameki-notice';
    n.textContent = text;
    n.style.cssText = 'position:fixed;left:50%;top:16px;transform:translateX(-50%);z-index:2147483647;' +
      'padding:9px 14px;border-radius:8px;border:1px solid #a2434d;background:#14101c;color:#e9e4da;' +
      'font:600 13px/1.3 system-ui,sans-serif';
    document.documentElement.appendChild(n);
  }

  // A watch link is never allowed to become a page load. On a YouTube page
  // inside the window it sends the window back to the local page, which opens
  // the watch view and hands the link to the embedded player. Starting mpv
  // here would draw into a stage the current page does not show.
  function hand(href) {
    if (onHome()) return false;
    var t = watchURL(href);
    if (!t) return false;
    // Coalesce per link: a repeat click on the same video is dropped, while a
    // click on a different video is never delayed.
    if (sent[t]) return true;
    sent[t] = 1;
    setTimeout(function () { delete sent[t]; }, 2000);
    if (!HOME) {
      notice('Kirameki could not reach its player. Restart the app.');
      return true;
    }
    location.href = HOME + '#play=' + encodeURIComponent(t);
    return true;
  }

  function backIfWatch() {
    hand(location.href);
  }

  function linkHref(a) {
    return typeof a.href === 'string' ? a.href : (a.href && a.href.baseVal) ||
      (a.getAttribute && a.getAttribute('href'));
  }

  document.addEventListener('click', function (e) {
    var a = e.target && e.target.closest && e.target.closest('a[href]');
    if (a && hand(linkHref(a))) { e.preventDefault(); e.stopPropagation(); }
  }, true);

  // A middle click opens no new window for a watch link.
  document.addEventListener('auxclick', function (e) {
    var a = e.target && e.target.closest && e.target.closest('a[href]');
    if (a && e.button === 1 && hand(linkHref(a))) { e.preventDefault(); e.stopPropagation(); }
  }, true);

  // Script-opened windows go through the same hand-off.
  var open = window.open;
  window.open = function (url) {
    if (url && hand(String(url))) return null;
    return open ? open.apply(window, arguments) : null;
  };

  // YouTube can change its address without loading a new document.
  ['pushState', 'replaceState'].forEach(function (name) {
    var orig = history[name];
    history[name] = function () {
      var r = orig.apply(this, arguments);
      backIfWatch();
      return r;
    };
  });
  window.addEventListener('yt-navigate-finish', backIfWatch);
  window.addEventListener('popstate', backIfWatch);
  document.addEventListener('DOMContentLoaded', backIfWatch);

  // YouTube previews and trailers can request progressive MP4 without
  // MediaSource, so block stream URLs as well as playback.
  var site = location.hostname.replace(/^www\./, '').replace(/^m\./, '');
  if (!onHome() && /(^|\.)youtube(-nocookie)?\.com$/.test(site)) {
    function isVideoStream(u) {
      try {
        var url = new URL(u && typeof u.url === 'string' ? u.url : u, location.href);
        return url.protocol === 'blob:' ||
          (/(^|\.)googlevideo\.com$/i.test(url.hostname) && url.pathname !== '/generate_204');
      } catch (e) { return false; }
    }

    ['MediaSource', 'ManagedMediaSource', 'WebKitMediaSource'].forEach(function (name) {
      var source = window[name];
      if (!source) return;
      source.isTypeSupported = function () { return false; };
      if (source.prototype && typeof source.prototype.addSourceBuffer === 'function') {
        source.prototype.addSourceBuffer = function () { throw new Error('Kirameki plays video in mpv'); };
      }
    });
    if (window.HTMLMediaElement) {
      var media = window.HTMLMediaElement.prototype;
      media.play = function () {
        return Promise.reject(new Error('Kirameki plays video in mpv'));
      };
      media.canPlayType = function () { return ''; };
      media.load = function () {};
    }

    ['HTMLMediaElement', 'HTMLSourceElement'].forEach(function (name) {
      if (!window[name]) return;
      var proto = window[name].prototype;
      var src = Object.getOwnPropertyDescriptor(proto, 'src');
      if (!src || !src.configurable || typeof src.set !== 'function') return;
      var setSrc = src.set;
      src.set = function (value) {
        if (!isVideoStream(value)) setSrc.call(this, value);
      };
      Object.defineProperty(proto, 'src', src);
    });

    function blocksMediaSrc(node, name, value) {
      return /^(VIDEO|AUDIO|SOURCE)$/.test(node.tagName) &&
        String(name).toLowerCase() === 'src' && isVideoStream(value);
    }

    var element = window.Element || (typeof Element !== 'undefined' && Element);
    if (element && typeof element.prototype.setAttribute === 'function') {
      var setAttribute = element.prototype.setAttribute;
      element.prototype.setAttribute = function (name, value) {
        if (blocksMediaSrc(this, name, value)) return;
        return setAttribute.apply(this, arguments);
      };
    }
    if (element && typeof element.prototype.setAttributeNS === 'function') {
      var setAttributeNS = element.prototype.setAttributeNS;
      element.prototype.setAttributeNS = function (namespace, name, value) {
        if (blocksMediaSrc(this, name, value)) return;
        return setAttributeNS.apply(this, arguments);
      };
    }

    if (typeof window.fetch === 'function') {
      var fetch = window.fetch;
      window.fetch = function (input) {
        if (isVideoStream(input)) return Promise.reject(new TypeError('Kirameki plays video in mpv'));
        return fetch.apply(this, arguments);
      };
    }

    var xhr = window.XMLHttpRequest && window.XMLHttpRequest.prototype;
    if (xhr && typeof xhr.open === 'function' && typeof xhr.send === 'function') {
      var xhrOpen = xhr.open;
      var xhrSend = xhr.send;
      var xhrSetRequestHeader = xhr.setRequestHeader;
      xhr.open = function (method, url) {
        if (isVideoStream(url)) {
          this.__kiramekiBlocked = true;
          return;
        }
        if (this.__kiramekiBlocked) this.__kiramekiBlocked = false;
        return xhrOpen.apply(this, arguments);
      };
      if (typeof xhrSetRequestHeader === 'function') {
        xhr.setRequestHeader = function () {
          if (this.__kiramekiBlocked) return;
          return xhrSetRequestHeader.apply(this, arguments);
        };
      }
      xhr.send = function () {
        if (this.__kiramekiBlocked) {
          var request = this;
          setTimeout(function () {
            ['error', 'loadend'].forEach(function (type) {
              var event = typeof Event === 'function' ? new Event(type) : {type: type};
              if (typeof request.dispatchEvent === 'function') request.dispatchEvent(event);
              else if (typeof request['on' + type] === 'function') request['on' + type](event);
            });
          }, 0);
          return;
        }
        return xhrSend.apply(this, arguments);
      };
    }
  }

  // Outside Kirameki's own page, keep a way back to the shelf.
  function homeButton() {
    if (!HOME || location.href.indexOf(HOME) === 0 || document.getElementById('kirameki-home')) return;
    var b = document.createElement('button');
    b.id = 'kirameki-home';
    b.textContent = '✦ Kirameki';
    b.title = 'Back to search and recent videos';
    b.style.cssText = 'position:fixed;left:12px;top:12px;z-index:2147483647;padding:7px 12px;' +
      'border-radius:8px;border:1px solid #2e2440;background:#14101c;color:#e9e4da;' +
      'font:600 13px/1 system-ui,sans-serif;cursor:pointer;box-shadow:0 2px 10px rgba(0,0,0,.4)';
    b.addEventListener('click', function (e) { e.stopPropagation(); location.href = HOME; });
    document.documentElement.appendChild(b);
  }
  document.addEventListener('DOMContentLoaded', homeButton);
})();
