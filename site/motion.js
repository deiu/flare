// The one script of the site. It loads in the head with no defer, so the
// page is marked as scripted before the first paint: the style sheet may then
// hide the parts that fade in, and they never show, hide and show again.
// Each part shows once when it scrolls into view. The demo loads on play.
var root = document.documentElement;
// A page that just loaded is at its top and shows the large download button.
// These two marks are set here for the same reason as `js`: the bar must not
// show solid first and clear after.
root.classList.add('js', 'top', 'cta');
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
  // The native controls work even if the browser declines muted playback.
  var demo = document.querySelector('.spot video');
  if (demo) {
    var canAutoplay = true;
    demo.addEventListener('play', function () { canAutoplay = false; });
    var player = new IntersectionObserver(function (entries) {
      entries.forEach(function (entry) {
        if (!entry.isIntersecting) {
          if (!demo.paused) { demo.pause(); }
        } else if (canAutoplay && entry.intersectionRatio >= 0.5 &&
                   window.matchMedia('(prefers-reduced-motion: no-preference)').matches &&
                   !(navigator.connection && navigator.connection.saveData)) {
          canAutoplay = false;
          demo.play().catch(function () {});
        }
      });
    }, { threshold: [0, 0.5], rootMargin: '-56px 0px 0px 0px' });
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
