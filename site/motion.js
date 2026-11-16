// The one script of the site. It loads in the head with no defer, so the
// page is marked as scripted before the first paint: the style sheet may then
// hide the parts that fade in, and they never show, hide and show again.
// Each part shows once when it scrolls into view. It sends no request.
document.documentElement.classList.add('js');
document.addEventListener('DOMContentLoaded', function () {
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
});
