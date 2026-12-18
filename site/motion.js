// The one script of the site. It loads in the head with no defer, so the
// page is marked as scripted before the first paint: the style sheet may then
// hide the parts that fade in, and they never show, hide and show again.
// Each part shows once when it scrolls into view.
var root = document.documentElement;
// A page that just loaded is at its top and shows the large download button.
// These two marks are set here for the same reason as `js`: the bar must not
// show solid first and clear after.
root.classList.add('js', 'top', 'cta');

function setupDemoControls(demo) {
  var frame = demo.parentElement;
  var toggle = frame.querySelector('.demo-toggle');
  var fullscreen = frame.querySelector('.demo-fullscreen');
  // A cached page may still have only the native player.
  if (!toggle || !fullscreen) { return; }

  // If a browser rejects an explicit tap, give it back its own controls.
  function useNativeControls() {
    toggle.hidden = true;
    fullscreen.hidden = true;
    demo.controls = true;
  }

  // Scrolling out of view and browser playback policies can also pause the demo.
  function syncPlayback() {
    var action = demo.ended ? 'Replay' : demo.paused ? 'Play' : 'Pause';
    toggle.dataset.state = action.toLowerCase();
    toggle.setAttribute('aria-label', action + ' demo');
  }
  ['play', 'pause', 'ended'].forEach(function (event) {
    demo.addEventListener(event, syncPlayback);
  });
  toggle.addEventListener('click', function () {
    if (demo.paused || demo.ended) {
      demo.play().catch(useNativeControls);
    } else {
      demo.pause();
    }
  });

  // Keep the buttons in fullscreen where possible. Older iPhones can only
  // open the video itself, with the system player.
  if (document.fullscreenEnabled && frame.requestFullscreen) {
    fullscreen.addEventListener('click', function () {
      var change = document.fullscreenElement === frame ? document.exitFullscreen() : frame.requestFullscreen();
      change.catch(useNativeControls);
    });
    document.addEventListener('fullscreenchange', function () {
      fullscreen.setAttribute('aria-label', document.fullscreenElement === frame ? 'Exit fullscreen' : 'Enter fullscreen');
    });
    fullscreen.hidden = false;
  } else if (demo.webkitEnterFullscreen) {
    // Safari cannot enter video fullscreen until it knows the track dimensions.
    fullscreen.addEventListener('click', function () {
      try { demo.webkitEnterFullscreen(); } catch (error) { useNativeControls(); }
    });
    if (demo.readyState >= 1) {
      fullscreen.hidden = false;
    } else {
      demo.addEventListener('loadedmetadata', function () { fullscreen.hidden = demo.controls; });
    }
  }
  syncPlayback();
  toggle.hidden = false;
  demo.controls = false;
}

document.addEventListener('DOMContentLoaded', function () {
  var parts = document.querySelectorAll('.reveal');
  var buttons = document.querySelectorAll('main .button');

  // `top` stays while the page is at its top. The bar is clear then.
  function markTop() { root.classList.toggle('top', window.scrollY < 8); }
  markTop();
  window.addEventListener('scroll', markTop, { passive: true });

  if (!('IntersectionObserver' in window)) {
    parts.forEach(function (p) { p.classList.add('shown'); });
    root.classList.remove('cta');
    return;
  }
  var seen = new IntersectionObserver(function (entries) {
    entries.forEach(function (e) {
      if (e.isIntersecting) {
        e.target.classList.add('shown');
        seen.unobserve(e.target);
      }
    });
  }, { threshold: 0.12 });
  parts.forEach(function (p) { seen.observe(p); });

  // Start only once, so scrolling never overrides Pause or replays the demo.
  var demo = document.querySelector('.spot video');
  if (demo) {
    demo.muted = true;
    demo.playsInline = true;
    setupDemoControls(demo);
    var canAutoplay = true;
    // A phone in landscape may never show half of the portrait video.
    var startAt = 0.25;
    demo.addEventListener('play', function () { canAutoplay = false; });
    var player = new IntersectionObserver(function (entries) {
      entries.forEach(function (entry) {
        if (!entry.isIntersecting) {
          if (!demo.paused && !demo.webkitDisplayingFullscreen) { demo.pause(); }
        } else if (canAutoplay && entry.intersectionRatio >= startAt &&
                   window.matchMedia('(prefers-reduced-motion: no-preference)').matches &&
                   !(navigator.connection && navigator.connection.saveData)) {
          canAutoplay = false;
          demo.play().catch(function () {});
        }
      });
    }, { threshold: [0, startAt], rootMargin: '-56px 0px 0px 0px' });
    player.observe(demo);
  }

  // `cta` stays while a large download button is in view. The small button
  // of the bar is quiet then, and takes the accent color when none shows, so
  // that one button leads at a time. The margin is the height of the bar: a
  // button under the bar does not show.
  var showing = [];
  var lead = new IntersectionObserver(function (entries) {
    entries.forEach(function (e) {
      var i = showing.indexOf(e.target);
      if (e.isIntersecting && i < 0) { showing.push(e.target); }
      if (!e.isIntersecting && i >= 0) { showing.splice(i, 1); }
    });
    root.classList.toggle('cta', showing.length > 0);
  }, { rootMargin: '-56px 0px 0px 0px' });
  buttons.forEach(function (b) { lead.observe(b); });
});
