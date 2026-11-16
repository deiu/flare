// The one script of the site. It marks the page as scripted, so that the
// style sheet may hide the parts that fade in, and it shows each part once
// when it scrolls into view. It sends no request.
document.documentElement.classList.add('js');
(function () {
  var parts = document.querySelectorAll('.reveal');
  if (!('IntersectionObserver' in window)) {
    parts.forEach(function (p) { p.classList.add('shown'); });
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
})();
