// Draws every [data-chart] element with ECharts. The option is built on the
// server as JSON; strings starting with "@" name a formatter, since JSON
// cannot carry functions. window.chartsReady tells the PDF renderer when
// the charts are drawn.
(function () {
  "use strict";

  function inr(v) {
    if (typeof v !== "number" || isNaN(v)) return v;
    var a = Math.abs(v), s = v < 0 ? "-₹" : "₹";
    if (a >= 1e7) return s + (a / 1e7).toFixed(2) + " Cr";
    if (a >= 1e5) return s + (a / 1e5).toFixed(1) + " L";
    return s + Math.round(a).toLocaleString("en-IN");
  }
  function pct(v) {
    if (typeof v !== "number" || isNaN(v)) return v;
    return (v > 0 ? "+" : "") + v.toFixed(1) + "%";
  }
  var formatters = {
    "@inr": inr,
    "@pct": pct,
    "@pctLabel": function (p) { return pct(p.value[2]); }
  };

  function resolve(o) {
    if (Array.isArray(o)) return o.map(resolve);
    if (o && typeof o === "object") {
      for (var k in o) {
        if (typeof o[k] === "string" && formatters[o[k]]) o[k] = formatters[o[k]];
        else o[k] = resolve(o[k]);
      }
    }
    return o;
  }

  // Animate in a browser only: the PDF renderer loads the page from a file
  // and must capture the finished charts, and some readers ask for less motion.
  var animate = /^https?:$/.test(location.protocol) &&
    !(window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches);

  function draw() {
    var charts = [];
    document.querySelectorAll("[data-chart]").forEach(function (el) {
      try {
        var c = echarts.init(el, null, { renderer: "svg" });
        var o = resolve(JSON.parse(el.getAttribute("data-chart")));
        if (animate) {
          o.animation = true;
          o.animationDuration = 900;
          o.animationEasing = "cubicOut";
        }
        c.setOption(o);
        charts.push(c);
      } catch (e) {
        el.textContent = "This chart could not be drawn; see the table below.";
      }
    });
    window.addEventListener("resize", function () {
      charts.forEach(function (c) { c.resize(); });
    });
    window.chartsReady = true;
  }

  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", draw);
  else draw();
})();
