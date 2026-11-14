// Live part of the tyson hub page. The server renders the first paint; this
// keeps it current from /api/events and opens Detail without a reload.
// Every piece of text goes in through textContent, never as markup.
(function () {
  "use strict";

  var MAX_LOG_ROWS = 2000;
  var params = new URLSearchParams(location.search);
  var filter = params.get("state") || "";
  var repoFilter = params.get("repo") || "";
  var selected = params.get("loop") || "";
  var selectedStep = parseInt(params.get("step") || "0", 10) || 0;
  var loops = [];
  var loopState = {};

  function $(sel) { return document.querySelector(sel); }

  function el(tag, cls, text) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text !== undefined && text !== null) e.textContent = String(text);
    return e;
  }

  function clear(node) {
    while (node.firstChild) node.removeChild(node.firstChild);
  }

  function getJSON(url) {
    return fetch(url, { headers: { Accept: "application/json" } }).then(function (r) {
      if (!r.ok) throw new Error(url + ": " + r.status);
      return r.json();
    });
  }

  function group(state) {
    if (state === "needs-you" || state === "crashed") return "need";
    if (state === "done" || state === "stopped") return "done";
    return state;
  }

  var rank = { "needs-you": 0, crashed: 1, running: 2, waiting: 3, done: 4, stopped: 5 };

  function ago(ms) {
    var s = Math.max(0, Math.floor(ms / 1000));
    if (s < 60) return s + "s";
    var m = Math.floor(s / 60);
    if (m < 60) return m + "m";
    var h = Math.floor(m / 60);
    if (h < 48) return h + "h " + String(m % 60).padStart(2, "0") + "m";
    return Math.floor(h / 24) + "d";
  }

  function clock(ms) {
    var d = new Date(ms);
    return [d.getHours(), d.getMinutes(), d.getSeconds()].map(function (n) {
      return String(n).padStart(2, "0");
    }).join(":");
  }

  function loopHref(id, step) {
    var q = new URLSearchParams();
    q.set("loop", id);
    if (step) q.set("step", String(step));
    if (filter) q.set("state", filter);
    if (repoFilter) q.set("repo", repoFilter);
    return "/?" + q.toString();
  }

  // ---- Loops and counts ----

  function renderCounts() {
    var c = { need: 0, running: 0, waiting: 0, done: 0 };
    loops.forEach(function (l) { c[group(l.state)]++; });
    document.querySelectorAll(".counts .count[data-filter]").forEach(function (a) {
      var b = a.querySelector("b");
      if (b) b.textContent = String(c[a.getAttribute("data-filter")] || 0);
    });
  }

  function renderLoops() {
    var ul = $("#loops .loops");
    if (!ul) return;
    var now = Date.now();
    var shown = loops.slice().sort(function (a, b) {
      return (rank[a.state] || 0) - (rank[b.state] || 0);
    }).filter(function (l) {
      return (!filter || group(l.state) === filter) && (!repoFilter || l.repo === repoFilter);
    });
    clear(ul);
    if (!shown.length) ul.appendChild(el("li", "empty", "No loops."));
    shown.forEach(function (l) {
      var li = el("li", "loop state-" + l.state + (l.id === selected ? " sel" : ""));
      li.setAttribute("data-loop", l.id);
      li.setAttribute("data-state", l.state);
      var a = el("a", "open");
      a.href = loopHref(l.id, 0);
      a.appendChild(el("span", "icon state-" + l.state)).setAttribute("aria-hidden", "true");
      var name = el("span", "name", l.repo + " · " + l.scope);
      if (l.restarts) name.appendChild(el("span", "restarts", " ↻" + l.restarts));
      a.appendChild(name);
      a.appendChild(el("span", "state-label state-" + l.state, l.state));
      if (l.stage) a.appendChild(el("span", "stage role-" + l.stage.who, l.stage.icon + " " + l.stage.who));
      var what = el("span", "what");
      what.appendChild(el("span", "item", l.item));
      what.appendChild(document.createTextNode(" " + l.title));
      a.appendChild(what);
      a.appendChild(el("span", "now", "step " + l.step + (l.stage ? " · " + l.stage.doing : "")));
      a.appendChild(el("span", "since", ago(now - l.since)));
      li.appendChild(a);
      if (l.ask) li.appendChild(el("p", "ask", l.ask));
      if (l.note) li.appendChild(el("p", "note", l.note));
      ul.appendChild(li);
    });
  }

  function refreshLoops() {
    return getJSON("/api/loops").then(function (list) {
      loops = list;
      loopState = {};
      list.forEach(function (l) { loopState[l.id] = l.state; });
      renderCounts();
      renderLoops();
    }).catch(function () {});
  }

  // ---- Detail ----

  function renderDetail(d) {
    var box = $("#detail");
    if (!box) return;
    clear(box);
    box.appendChild(el("h2", "", "Detail"));
    var head = el("div", "head state-" + d.state);
    head.setAttribute("data-loop", d.id);
    head.appendChild(el("b", "state-label state-" + d.state, d.state));
    head.appendChild(document.createTextNode(" " + d.repo + " · " + d.scope));
    head.appendChild(el("span", "meta", "run " + d.run + " · up " + d.up + " · $" +
      Number(d.cost || 0).toFixed(2) + " · ↻" + (d.restarts || 0)));
    if (d.ask) head.appendChild(el("p", "ask", d.ask));
    if (d.note) head.appendChild(el("p", "note", d.note));
    box.appendChild(head);

    var is = d.issue || {};
    var issue = el("div", "issue");
    var link = el("a", "", (is.ref || "") + " " + (is.title || ""));
    if (/^https?:\/\//.test(is.url || "")) {
      link.href = is.url;
      link.rel = "noopener noreferrer";
    }
    issue.appendChild(link);
    issue.appendChild(el("span", "status", is.status || ""));
    (is.labels || []).forEach(function (t) { issue.appendChild(el("span", "label", t)); });
    var acc = el("ul", "accept");
    (is.accept || []).forEach(function (c) {
      acc.appendChild(el("li", c[0] ? "done" : "open", (c[0] ? "☑ " : "☐ ") + c[1]));
    });
    issue.appendChild(acc);
    if (is.last && is.last[2]) issue.appendChild(el("p", "last", is.last[2]));
    box.appendChild(issue);

    var strip = el("ol", "strip");
    (d.steps || []).forEach(function (s) {
      var li = el("li", "s-" + s.end + (s.n === d.stepN ? " cur" : ""));
      li.setAttribute("data-step", String(s.n));
      var a = el("a", "", s.n + " " + s.item + " " + s.what);
      a.href = loopHref(d.id, s.n);
      li.appendChild(a);
      strip.appendChild(li);
    });
    box.appendChild(strip);

    var agents = el("ul", "agents");
    (d.agents || []).forEach(function (a) {
      var li = el("li", "agent role-" + a.who);
      li.setAttribute("data-state", a.state);
      li.appendChild(el("b", "", a.who));
      li.appendChild(document.createTextNode(" " + a.model + " · " + a.state + " · " + a.doing));
      agents.appendChild(li);
    });
    box.appendChild(agents);

    var feed = el("ol", "feed");
    (d.feed || []).forEach(function (f) {
      var li = el("li", "line role-" + f[1]);
      li.appendChild(el("time", "", f[0]));
      li.appendChild(document.createTextNode(" "));
      li.appendChild(el("span", "who", f[1]));
      li.appendChild(document.createTextNode(" "));
      li.appendChild(el("span", "kind", f[2]));
      li.appendChild(document.createTextNode(" "));
      li.appendChild(el("span", "text", f[3]));
      feed.appendChild(li);
    });
    box.appendChild(feed);
  }

  function openDetail(id, step) {
    selected = id;
    selectedStep = step || 0;
    var url = "/api/loops/" + encodeURIComponent(id) + (selectedStep ? "?step=" + selectedStep : "");
    return getJSON(url).then(function (d) {
      renderDetail(d);
      renderLoops();
      history.replaceState(null, "", loopHref(id, selectedStep));
    }).catch(function () {});
  }

  // ---- Log ----

  function logRow(e) {
    var li = el("li", "entry" + (e.marker ? " marker marker-" + e.marker : ""));
    li.setAttribute("data-loop", e.loop);
    li.setAttribute("data-step", String(e.step));
    li.setAttribute("data-at", String(e.at));
    li.appendChild(el("time", "", clock(e.at)));
    li.appendChild(el("span", "tag", e.repo));
    if (e.marker) {
      li.appendChild(el("span", "mk", e.marker + " " + (e.item || "") + " " + (e.what || "")));
      if (e.desc) {
        li.appendChild(document.createTextNode(" "));
        li.appendChild(el("span", "desc", e.desc));
      }
    } else {
      li.appendChild(el("span", "who role-" + e.who, e.who));
      li.appendChild(document.createTextNode(" "));
      li.appendChild(el("span", "text", e.text));
    }
    return li;
  }

  function addLog(e) {
    var ol = $("#log .log");
    if (!ol || !e) return;
    if (repoFilter && e.repo !== repoFilter) return;
    if (filter && loopState[e.loop] && group(loopState[e.loop]) !== filter) return;
    var empty = ol.querySelector(".empty");
    if (empty) ol.removeChild(empty);
    ol.appendChild(logRow(e));
    while (ol.children.length > MAX_LOG_ROWS) ol.removeChild(ol.firstChild);
  }

  // ---- Wiring ----

  document.addEventListener("click", function (ev) {
    if (ev.defaultPrevented || ev.button !== 0 || ev.metaKey || ev.ctrlKey || ev.shiftKey || ev.altKey) return;
    var t = ev.target;
    if (!t || !t.closest) return;
    var strip = t.closest(".strip li");
    if (strip && selected) {
      ev.preventDefault();
      openDetail(selected, parseInt(strip.getAttribute("data-step"), 10) || 0);
      return;
    }
    var row = t.closest(".loops li.loop");
    if (row) {
      ev.preventDefault();
      openDetail(row.getAttribute("data-loop"), 0);
    }
  });

  function connect() {
    if (typeof EventSource === "undefined") return;
    var es = new EventSource("/api/events");
    es.addEventListener("loop", function (ev) {
      var m = {};
      try { m = JSON.parse(ev.data); } catch (e) { return; }
      refreshLoops();
      if (m.loop && m.loop === selected && !selectedStep) openDetail(selected, 0);
    });
    es.addEventListener("step", function (ev) {
      var m = {};
      try { m = JSON.parse(ev.data); } catch (e) { return; }
      refreshLoops();
      if (m.loop && m.loop === selected && !selectedStep) openDetail(selected, 0);
    });
    es.addEventListener("log", function (ev) {
      try { addLog(JSON.parse(ev.data).data); } catch (e) { /* ignore a bad frame */ }
    });
    // EventSource reconnects by itself; resync once it does.
    es.addEventListener("open", function () { refreshLoops(); });
  }

  setInterval(renderLoops, 30000);
  refreshLoops();
  connect();
})();
