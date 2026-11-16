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
  var viewLog = params.get("view") === "log";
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
    if (state === "needs-you") return "need";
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
    if (viewLog) q.set("view", "log");
    if (filter) q.set("state", filter);
    if (repoFilter) q.set("repo", repoFilter);
    return "/?" + q.toString();
  }

  // ---- Loops and counts ----

  function renderCounts() {
    var c = { need: 0, running: 0, waiting: 0, crashed: 0, done: 0 };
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
    shown.forEach(function (l) { ul.appendChild(loopRow(l, now)); });
  }

  var KNOWN_ICONS = { coordinator: 1, implementer: 1, reviewer: 1, gate: 1, compare: 1, you: 1, hourglass: 1, land: 1, stop: 1, alert: 1 };
  var KNOWN_ROLES = { coordinator: 1, implementer: 1, reviewer: 1, gate: 1, compare: 1 };
  var STATE_ICON = { running: "ring", "needs-you": "alert", crashed: "alert", waiting: "pause", done: "done" };
  var TONE = { "needs-you": "tone-blocked", crashed: "tone-blocked", waiting: "tone-wait", done: "tone-done" };

  function icon(name, extra) {
    var s = el("span", "ic ic-" + name + (extra ? " " + extra : ""));
    s.setAttribute("aria-hidden", "true");
    return s;
  }

  // The chip and line 2, as the server renders them (web.go stage()): the note is never part of a row.
  function stageOf(l) {
    var tone = TONE[l.state] || "tone-dim";
    var st = l.stage;
    if (st) {
      var cls = tone;
      if (st.working) cls = KNOWN_ROLES[st.who] ? "role-" + st.who : "role-muted";
      return { icon: KNOWN_ICONS[st.icon] ? st.icon : "coordinator", label: st.who, cls: cls, doing: st.doing };
    }
    switch (l.state) {
      case "needs-you": return { icon: "you", label: "you", cls: tone, doing: l.phase };
      case "waiting": return { icon: "hourglass", label: "idle", cls: tone, doing: l.wait ? l.phase + " · " + l.wait : l.phase };
      case "done": return { icon: "land", label: "ready to land", cls: tone, doing: l.phase };
      case "crashed": return { icon: "alert", label: "crashed", cls: tone, doing: l.phase };
      case "stopped": return { icon: "stop", label: "stopped", cls: tone, doing: l.phase };
    }
    return { icon: "coordinator", label: "coordinator", cls: "role-coordinator", doing: l.phase };
  }

  function itemUrl(l) {
    var p = String(l.item || "").split("#");
    if (p.length !== 2 || !/^[0-9]+$/.test(p[1])) return "";
    var name = p[0] || l.repo;
    if (name.indexOf("/") < 0) name = "acme/" + name;
    return "https://github.com/" + name + "/issues/" + p[1];
  }

  function loopRow(l, now) {
    var li = el("li", "loop state-" + l.state + (l.id === selected ? " sel" : ""));
    li.setAttribute("data-loop", l.id);
    li.setAttribute("data-state", l.state);
    li.appendChild(icon(STATE_ICON[l.state] || "stop", "state-" + l.state));
    var a = el("a", "open name");
    a.href = loopHref(l.id, 0);
    a.appendChild(el("b", "repo", l.repo));
    a.appendChild(document.createTextNode(" "));
    a.appendChild(el("span", "scope", shortScope(l.scope)));
    if (l.progress) {
      a.appendChild(document.createTextNode(" "));
      a.appendChild(el("span", "progress" + (l.progress.total && l.progress.done === l.progress.total ? " state-done" : ""), l.progress.done + "/" + l.progress.total));
    }
    if (l.restarts) {
      var r = el("span", "restarts");
      r.appendChild(icon("restart"));
      r.appendChild(document.createTextNode(String(l.restarts)));
      a.appendChild(document.createTextNode(" "));
      a.appendChild(r);
    }
    li.appendChild(a);
    var sg = stageOf(l);
    var stage = el("span", "stage " + sg.cls);
    stage.appendChild(icon(sg.icon));
    stage.appendChild(el("span", "label", sg.label));
    li.appendChild(stage);
    var what = el("span", "what");
    var url = itemUrl(l);
    var gh = el(url ? "a" : "span", "gh", l.item);
    if (url) {
      gh.href = url;
      gh.rel = "noopener noreferrer";
      gh.appendChild(icon("external"));
    }
    what.appendChild(gh);
    what.appendChild(el("span", "title", l.title));
    li.appendChild(what);
    li.appendChild(el("span", "now", "step " + l.step + (sg.doing ? " \u00b7 " + sg.doing : "")));
    li.appendChild(el("span", "since", ago(now - l.since)));
    if (l.ask) li.appendChild(el("span", "ask", l.ask));
    return li;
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

  var FAMILIES = ["sonnet", "opus", "haiku", "fable"];

  // The mod's shortScope (format.js): "a#3 a#2 a#1" becomes "a#3 +2"; one item stays as it is.
  function shortScope(scope) {
    if (!scope) return "";
    var s = String(scope);
    var items = s.split(/\s+/).filter(Boolean);
    return items.length < 2 ? s : items[0] + " +" + (items.length - 1);
  }

  // The mod's shortModel (format.js): claude-sonnet-5-5 becomes sonnet; anything else is cut to 8 characters.
  function shortModel(name) {
    if (!name) return "";
    var s = String(name);
    for (var i = 0; i < FAMILIES.length; i++) {
      if (s.indexOf("claude-" + FAMILIES[i]) === 0) return FAMILIES[i];
    }
    return s.length > 8 ? s.slice(0, 8) : s;
  }

  var STEP_GLYPH = { ok: "\u2713", sidelined: "\u2717", waits: "!", waiting: "\u2026", live: "\u25cf", cut: "\u2702", blocked: "\u25a0" };
  var AGENT_GLYPH = { done: "\u2713", failed: "\u2717", waiting: "\u25d4", queued: "\u25cb" };
  var TOOL_CLASS = { Bash: "tool-bash", Read: "tool-read", Grep: "tool-read", Edit: "tool-edit", Write: "tool-edit", Agent: "tool-agent" };

  function mood(text) {
    if (/BLOCKED|FAILED|CHANGES REQUIRED/.test(text)) return "bad";
    if (/CONTINUE|GATE OK|passed/.test(text)) return "good";
    return "";
  }

  function add(parent, tag, cls, text) {
    var e = el(tag, cls, text);
    parent.appendChild(e);
    return e;
  }

  function span(parent, cls, text) { return add(parent, "span", cls, text); }

  // Shows "more" under a note that the 3-line clamp cuts off.
  function noteMore(box) {
    var note = box.querySelector ? box.querySelector(".note") : null;
    var more = box.querySelector ? box.querySelector(".more") : null;
    if (note && more) more.hidden = !(note.scrollHeight > note.clientHeight + 1);
  }

  function renderDetail(d) {
    var box = $("#detail");
    if (!box) return;
    clear(box);
    var head = el("div", "head state-" + d.state);
    head.setAttribute("data-loop", d.id);
    var title = add(head, "div", "title");
    title.appendChild(icon(STATE_ICON[d.state] || "stop", "state-" + d.state));
    add(title, "b", "repo", d.repo);
    span(title, "scope", "\u00b7 " + d.scope);
    if (d.host) span(title, "pill host", "builds " + d.host);
    span(title, "pill state-label state-" + d.state, d.state);
    var run = add(head, "div", "runline");
    span(run, "", "run " + d.run);
    span(run, "", "up " + d.up);
    span(run, "", "step " + d.step);
    span(run, "", "$" + Number(d.cost || 0).toFixed(2) + " this run");
    if (d.progress) span(run, "plan", "plan " + d.progress.plan + " · " + d.progress.done + "/" + d.progress.total + " tasks");
    if (d.restarts) span(run, "restarted", "\u21bb restarted " + d.restarts + "\u00d7");
    if (d.ask) add(head, "p", "ask", d.ask);
    if (d.note) {
      add(head, "p", "note clamp", d.note);
      var more = add(head, "button", "more", "more");
      more.type = "button";
      more.hidden = true;
    }
    box.appendChild(head);
    noteMore(head);

    var is = d.issue || {};
    var issue = el("div", "issue");
    var line = add(issue, "div", "issueline");
    span(line, "tri", "\u25be");
    var ref = add(line, "a", "ref", is.ref || "");
    var ok = /^https?:\/\//.test(is.url || "");
    if (ok) { ref.href = is.url; ref.rel = "noopener noreferrer"; }
    span(line, "ititle", is.title || "");
    if (is.status) span(line, "pill status", is.status);
    var gh = add(line, "a", "ghlink", "GitHub \u2197");
    if (ok) { gh.href = is.url; gh.rel = "noopener noreferrer"; }
    var accept = is.accept || [];
    var done = accept.filter(function (c) { return c[0]; }).length;
    var meta = add(issue, "div", "imeta");
    (is.labels || []).forEach(function (t) { span(meta, "pill label", t); });
    if (is.plan) span(meta, "", "\u00b7 " + is.plan);
    if (accept.length) span(meta, "", "\u00b7 " + done + "/" + accept.length + " done");
    var acc = add(issue, "ul", "accept");
    accept.forEach(function (c) {
      var li = add(acc, "li", c[0] ? "done" : "open");
      span(li, "box", c[0] ? "\u2611" : "\u2610");
      li.appendChild(document.createTextNode(" "));
      span(li, "atext", c[1]);
    });
    if (is.last && is.last[2]) {
      add(issue, "p", "last", "last comment " + (is.last[0] || "") + " \u00b7 " + (is.last[1] || "") + ": " + is.last[2]);
    }
    box.appendChild(issue);

    var steps = d.steps || [];
    var cur = null;
    steps.forEach(function (s) { if (s.n === d.stepN) cur = s; });
    if (!cur) cur = steps.length ? steps[steps.length - 1] : { n: d.step, item: d.item, what: d.title, end: "live" };
    var strip = el("ol", "strip");
    steps.forEach(function (s) {
      var li = add(strip, "li", "chip s-" + s.end + (s.n === cur.n ? " cur" : ""));
      li.setAttribute("data-step", String(s.n));
      var a = add(li, "a");
      a.href = loopHref(d.id, s.n);
      var c1 = add(a, "span", "c1");
      span(c1, "glyph", STEP_GLYPH[s.end] || "\u00b7");
      c1.appendChild(document.createTextNode(" "));
      add(c1, "b", "", "#" + s.n);
      c1.appendChild(document.createTextNode(" "));
      span(c1, "item", s.item);
      span(a, "c2", s.mins + "m \u00b7 $" + Number(s.cost || 0).toFixed(2) + " \u00b7 " + s.what);
    });
    box.appendChild(strip);

    var inside = el("div", "inside");
    add(inside, "h3", "", "INSIDE THIS STEP");
    var agents = add(inside, "ul", "agents");
    (d.agents || []).forEach(function (a) {
      var li = add(agents, "li", "agent" + (a.under ? " under" : ""));
      li.setAttribute("data-state", a.state);
      li.setAttribute("data-who", a.who);
      var mk = span(li, "amark st-" + a.state);
      if (a.state === "working") mk.appendChild(icon("ring"));
      else mk.textContent = AGENT_GLYPH[a.state] || "\u00b7";
      li.appendChild(icon(KNOWN_ROLES[a.who] ? a.who : "coordinator", "role-" + a.who));
      span(li, "who role-" + a.who, a.who);
      var proc = a.kind === "process";
      span(li, "model", proc ? "process" : shortModel(a.model));
      span(li, "doing", a.doing);
      span(li, "stats", proc ? a.mins + "m" : a.mins + "m \u00b7 " + a.tools + " tools \u00b7 $" + Number(a.cost || 0).toFixed(2));
    });
    box.appendChild(inside);

    var live = cur.end === "live";
    var rep = el("div", "replay");
    span(rep, "", live ? "LIVE" : "REPLAY");
    span(rep, "", "step " + cur.n + " \u00b7 " + cur.item + " \u00b7 " + cur.what);
    if (cur.why) span(rep, "why end-" + cur.end, "\u00b7 " + cur.why);
    box.appendChild(rep);

    var feed = el("ol", "feed");
    (d.feed || []).forEach(function (f) {
      var li = add(feed, "li", "line");
      add(li, "time", "", f[0]);
      span(li, "who role-" + f[1], f[1]);
      var say = f[2] === "say";
      if (!say) span(li, "kind " + (TOOL_CLASS[f[2]] || ""), f[2]);
      span(li, "text" + (say ? " say " + mood(f[3]) : ""), f[3]);
    });
    box.appendChild(feed);
  }

  function openDetail(id, step) {
    selected = id;
    selectedStep = step || 0;
    document.body.classList.add("has-detail");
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

  // The log is oldest at the top. It follows new entries while the view sits at the bottom;
  // once the user scrolls up it stays put and the "new lines" pill offers the way back.
  var following = true;

  // Wide: the Log panel scrolls itself (Builds sits under it). Narrow: the whole left pane scrolls.
  function scroller() {
    var narrow = typeof window !== "undefined" && window.matchMedia && window.matchMedia("(max-width: 899px)").matches;
    return narrow ? $(".pane.left") : $("#log");
  }

  function atEnd(sc) { return sc.scrollHeight - sc.scrollTop - sc.clientHeight < 24; }

  function showPill(on) {
    var p = $("#newlines");
    if (p) p.hidden = !on;
  }

  function scrollLogToEnd() {
    var sc = scroller();
    if (sc) sc.scrollTop = sc.scrollHeight - sc.clientHeight;
    following = true;
    showPill(false);
  }

  function onLogScroll() {
    var sc = scroller();
    if (!sc) return;
    following = atEnd(sc);
    if (following) showPill(false);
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
    if (!viewLog) return;
    if (following) scrollLogToEnd();
    else showPill(true);
  }

  // ---- Builds ----
  // Mirrors the Builds panel the server renders (buildsview.go): same classes, same time text.

  var BUILD_ICON = { running: "ring", queued: "pause", ok: "done", failed: "alert", stopped: "stop" };

  function safeUrl(u) {
    return /^https?:\/\//i.test(String(u || "")) ? String(u) : "";
  }

  // The time text of a run and the instant a live one counts from (0 when it does not tick).
  function buildWhen(r, now) {
    var since;
    if (r.state === "running") {
      since = r.started || r.created || 0;
      return { text: ago(now - since), since: since };
    }
    if (r.state === "queued") return { text: "queued " + ago(now - r.created), since: r.created || 0 };
    var parts = [];
    if (r.started > 0 && r.updated >= r.started) parts.push(ago(r.updated - r.started));
    if (r.updated > 0) parts.push(ago(now - r.updated) + " ago");
    return { text: parts.join(" \u00b7 "), since: 0 };
  }

  function buildRow(r, now) {
    var state = BUILD_ICON[r.state] ? r.state : "stopped";
    var li = el("li", "build build-" + state);
    li.setAttribute("data-run", r.id);
    li.setAttribute("data-state", state);
    var w = buildWhen(r, now);
    if (w.since) li.setAttribute("data-since", w.since);
    li.appendChild(icon(BUILD_ICON[state]));
    li.appendChild(el("b", "repo", r.repo));
    var url = safeUrl(r.url);
    var wf = el(url ? "a" : "span", "gh wf", r.workflow);
    if (url) {
      wf.href = url;
      wf.target = "_blank";
      wf.rel = "noopener noreferrer";
      wf.appendChild(icon("external"));
    }
    li.appendChild(wf);
    li.appendChild(el("span", "branch", r.branch));
    li.appendChild(el("span", "title", r.title));
    li.appendChild(el("span", "brunner", r.runner || "\u2014"));
    li.appendChild(el("span", "when", w.text));
    return li;
  }

  function runnerStatus(r) {
    return !r.online ? "offline" : r.busy ? "busy" : "idle";
  }

  // One runner chip; keep it identical to newRunnerChip and page.html on the server.
  function runnerChip(r) {
    var st = runnerStatus(r), text = st, action = "", label = "";
    var ring = st === "busy" || (r.switch && r.pending);
    if (r.switch) {
      if (r.online && r.draining) { st = "draining"; text = "off after this job"; action = "cancel-drain"; label = "Keep on"; }
      else if (r.online) { action = "off"; label = "Off"; }
      else { action = "on"; label = "On"; }
    }
    var chip = el("span", "rchip runner-" + st);
    if (ring) chip.appendChild(icon("ring"));
    chip.appendChild(el("span", "rname", r.name));
    chip.appendChild(el("span", "rstate", text));
    if (r.switch && r.err) {
      var e = el("span", "rerr", r.err);
      e.setAttribute("title", r.err);
      chip.appendChild(e);
    }
    if (r.switch) {
      var b = el("button", "rsw", label);
      b.setAttribute("type", "button");
      b.setAttribute("data-runner", r.name);
      b.setAttribute("data-action", action);
      if (r.pending) b.disabled = true;
      chip.appendChild(b);
    }
    return chip;
  }

  // Flip a runner. The builds SSE event re-renders the chip; one refresh after the answer covers SSE being down.
  function switchRunner(btn) {
    var name = btn.getAttribute("data-runner"), action = btn.getAttribute("data-action");
    if (!name || !action) return;
    if (action === "off" && !confirm("Turn " + name + " off as a runner?")) return;
    btn.disabled = true;
    var chip = btn.closest ? btn.closest(".rchip") : null;
    var fail = function (msg) {
      if (!chip) return;
      var e = chip.querySelector(".rerr");
      if (!e) { e = el("span", "rerr", ""); chip.insertBefore(e, btn); }
      e.textContent = msg;
      e.setAttribute("title", msg);
    };
    return fetch("/api/runners/" + encodeURIComponent(name) + "/" + action, { method: "POST", headers: { "X-Tyson-Action": "1" } })
      .then(function (res) {
        if (res.ok) return null;
        return res.json().then(function (j) { return (j && j.err) || res.statusText || ("error " + res.status); }, function () { return res.statusText || ("error " + res.status); })
          .then(fail);
      }, function () { fail("hub not reachable"); })
      .then(function () { btn.disabled = false; return refreshBuilds(); });
  }

  function renderBuilds(snap) {
    var ul = $("#builds ul.builds");
    if (!ul || !snap) return;
    var now = Date.now();
    var runners = $("#builds .runners");
    if (runners) {
      clear(runners);
      (snap.runners || []).forEach(function (r) { runners.appendChild(runnerChip(r)); });
    }
    var err = $("#builds .builds-err");
    if (err) {
      err.textContent = snap.err || "";
      if (snap.err) err.setAttribute("title", snap.err);
      err.hidden = !snap.err;
    }
    clear(ul);
    var runs = (snap.active || []).concat(snap.history || []);
    if (!runs.length) ul.appendChild(el("li", "empty", "No builds"));
    runs.forEach(function (r) { ul.appendChild(buildRow(r, now)); });
  }

  function refreshBuilds() {
    return getJSON("/api/builds").then(renderBuilds).catch(function () {});
  }

  // Once a second only the running and queued rows change their time.
  function tickBuilds() {
    var now = Date.now();
    document.querySelectorAll("#builds li[data-since]").forEach(function (li) {
      var since = parseInt(li.getAttribute("data-since"), 10) || 0;
      var w = li.querySelector(".when");
      if (!w || !since) return;
      var d = ago(now - since);
      w.textContent = li.getAttribute("data-state") === "queued" ? "queued " + d : d;
    });
  }

  // ---- Wiring ----

  document.addEventListener("click", function (ev) {
    if (ev.defaultPrevented || ev.button !== 0 || ev.metaKey || ev.ctrlKey || ev.shiftKey || ev.altKey) return;
    var t = ev.target;
    if (!t || !t.closest) return;
    var sw = t.closest("#builds button.rsw");
    if (sw) {
      ev.preventDefault();
      switchRunner(sw);
      return;
    }
    var more = t.closest(".more");
    if (more) {
      var note = $("#detail .note");
      if (note) {
        var open = note.className.indexOf(" clamp") >= 0;
        note.className = open ? "note" : "note clamp";
        more.textContent = open ? "less" : "more";
      }
      return;
    }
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

  var pill = $("#newlines");
  if (pill) pill.addEventListener("click", function (ev) {
    if (ev && ev.preventDefault) ev.preventDefault();
    scrollLogToEnd();
  });
  [$("#log"), $(".pane.left")].forEach(function (n) { if (n) n.addEventListener("scroll", onLogScroll); });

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
    es.addEventListener("builds", function (ev) {
      try { renderBuilds(JSON.parse(ev.data).data); } catch (e) { /* ignore a bad frame */ }
    });
    // EventSource reconnects by itself; resync once it does.
    es.addEventListener("open", function () { refreshLoops(); refreshBuilds(); });
  }

  // The hub line: the server prints repos and loops; uptime and tailnet come from /api/health.
  function refreshHub() {
    var h = $("#hub");
    if (!h) return;
    getJSON("/api/health").then(function (j) {
      h.textContent = "hub: up " + (j.up || "?") + " \u00b7 " + (j.repos || 0) + " repos \u00b7 " + (j.loops || 0) +
        " loops" + (j.tailnet ? " \u00b7 " + j.tailnet : "");
    }).catch(function () { h.textContent = "hub not reachable"; });
  }

  // The test hook: a test sets __TYSON_TEST__ before loading to reach the helpers.
  if (typeof globalThis !== "undefined" && globalThis.__TYSON_TEST__) {
    globalThis.__tyson = { shortModel: shortModel, shortScope: shortScope, addLog: addLog, scrollLogToEnd: scrollLogToEnd, onLogScroll: onLogScroll, renderBuilds: renderBuilds, tickBuilds: tickBuilds, buildWhen: buildWhen, switchRunner: switchRunner };
  }

  setInterval(renderLoops, 30000);
  setInterval(refreshHub, 30000);
  setInterval(tickBuilds, 1000);
  refreshHub();
  refreshLoops();
  connect();
  noteMore(document);
  if (viewLog) scrollLogToEnd();
})();
