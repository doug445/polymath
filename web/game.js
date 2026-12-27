"use strict";
const $ = (id) => document.getElementById(id);
const params = new URLSearchParams(location.search);

// el builds an element. Text always goes in as text, never as HTML, because
// names come from the other player.
function el(tag, props = {}, ...kids) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(props)) {
    if (k === "class") e.className = v;
    else if (k.startsWith("on")) e.addEventListener(k.slice(2), v);
    else if (k in e) e[k] = v;
    else e.setAttribute(k, v);
  }
  e.append(...kids.flat().filter((x) => x !== null && x !== undefined && x !== false));
  return e;
}

// ---- connection ----

let sock = null, state = null, clockEnd = 0, clockLen = 1, over = false, tries = 0;
let myName = "", drawn = "", copied = false, newLink = false;

let id = sessionStorage.getItem("id");
if (!id) {
  id = Array.from(crypto.getRandomValues(new Uint8Array(12)), (b) => b.toString(16).padStart(2, "0")).join("");
  sessionStorage.setItem("id", id);
}

function notice(text) {
  $("notice").hidden = !text;
  $("notice").textContent = text || "";
}

function connect() {
  const u = new URL("ws", location.href);
  u.protocol = u.protocol === "https:" ? "wss:" : "ws:";
  u.hash = "";
  u.search = new URLSearchParams({ code: params.get("code") || "", host: params.get("host") || "", id, name: myName });
  const s = sock = new WebSocket(u);
  s.onmessage = (e) => {
    tries = 0;
    notice("");
    const before = state;
    state = JSON.parse(e.data);
    clockEnd = state.remainMs < 0 ? 0 : performance.now() + state.remainMs;
    clockLen = (state.phase === "question" ? state.secs * 1000 : 60000);
    if (!before) {
      sound.set(me().record.quiet, me().record.noMusic);
      sound.begin();
      drawAudio();
    }
    render();
    playFor(before, state);
  };
  s.onclose = (e) => {
    if (s !== sock || over) return;
    if (e.code === 4001) { over = true; return notice("This game is open in another window. Close this one."); }
    if (e.code === 4002) { over = true; return notice("Two people are already playing here. Ask the host for a new game."); }
    if (e.code === 4003) {
      notice("Your friend is playing alone right now. You join as soon as that game is over.");
      return setTimeout(connect, 4000);
    }
    tries++;
    notice(!state && tries > 2
      ? "Cannot reach the game. Check that the host is still running it and that you have the newest link. Still trying…"
      : "Connection lost. Reconnecting…");
    setTimeout(connect, Math.min(500 * tries, 4000));
  };
}

const act = (t, more = {}) => {
  if (sock && sock.readyState === WebSocket.OPEN) sock.send(JSON.stringify({ t, ...more }));
};

// ---- sounds ----

let lastTick = 0;

// playFor picks the one sound that fits the change between two states. The
// first state after (re)connecting is silent.
function playFor(a, b) {
  if (!a) return;
  const my = b.players[b.you], other = b.players[1 - b.you];
  if (!a.knock && b.knock) sound.play("joined");
  if (a.phase !== b.phase) {
    lastTick = 0;
    if (b.phase === "pick") sound.play(a.phase === "lobby" || a.phase === "over" ? "start" : b.picker === b.you ? "yourPick" : "theirPick");
    if (b.phase === "question") sound.play("question");
    if (b.phase === "over") sound.play(b.solo ? (b.newBest ? "win" : "soloOver") : my.score > other.score ? "win" : my.score < other.score ? "lose" : "tie");
    if (b.phase === "reveal") {
      const cat = b.question.cat;
      sound.play(my.bonus ? "wheel" : my.points ? (a.players[a.you].wedges[cat] ? "right" : "wedge") : my.choice < 0 ? "timeUp" : "wrong");
    }
    return;
  }
  if (b.phase === "lobby" && !a.players[1 - a.you] && other) sound.play("joined");
  if (b.phase === "question") {
    if (my.tip && !a.players[a.you].tip) sound.play("tip");
    else if (!a.players[a.you].locked && my.locked) sound.play("lock");
    else if (other && !a.players[1 - a.you].locked && other.locked) sound.play("theyLocked");
  }
}

function drawAudio() {
  $("mute").textContent = sound.quiet ? "Sound off" : "Sound on";
  $("mute").classList.toggle("off", sound.quiet);
  $("music").textContent = sound.noMusic ? "Music off" : "Music on";
  $("music").classList.toggle("off", sound.noMusic);
  $("music").title = "Press N to switch." + (sound.track ? ` Now playing: ${sound.track}` : "");
}
// The host's computer remembers both settings for this player.
function setAudio(quiet, noMusic) {
  sound.set(quiet, noMusic);
  drawAudio();
  act("audio", { quiet, noMusic });
}
const toggleMute = () => setAudio(!sound.quiet, sound.noMusic);
const toggleMusic = () => setAudio(sound.quiet, !sound.noMusic);
$("mute").addEventListener("click", toggleMute);
$("music").addEventListener("click", toggleMusic);
$("leave").addEventListener("click", () => act("lobby"));
sound.onTrack = drawAudio;
drawAudio();

// ---- player panels ----

const SVG = "http://www.w3.org/2000/svg";
function svg(tag, attrs, text) {
  const e = document.createElementNS(SVG, tag);
  for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, v);
  if (text !== undefined) e.textContent = text;
  return e;
}

function ring(p) {
  const s = svg("svg", { viewBox: "-50 -50 100 100", class: "ring", role: "img",
    "aria-label": `${p.score} points, ${p.wedges.filter(Boolean).length} of 8 wedges` });
  p.wedges.forEach((won, i) => {
    const at = (r, deg) => {
      const t = (deg - 90) * Math.PI / 180;
      return `${(r * Math.cos(t)).toFixed(2)} ${(r * Math.sin(t)).toFixed(2)}`;
    };
    const a = i * 45 + 2, b = i * 45 + 43;
    s.append(svg("path", { class: `c${i}${won ? " won" : ""}`,
      d: `M${at(31, a)}L${at(49, a)}A49 49 0 0 1 ${at(49, b)}L${at(31, b)}A31 31 0 0 0 ${at(31, a)}Z` }));
  });
  s.append(svg("text", { x: 0, y: 7 }, p.score));
  return s;
}

const secs = (ms) => (ms / 1000).toFixed(1) + " s";
const total = (cats) => cats.reduce((t, c) => ({ asked: t.asked + c.asked, right: t.right + c.right }), { asked: 0, right: 0 });
const accuracy = (cats) => { const t = total(cats); return t.asked ? Math.round(100 * t.right / t.asked) + "%" : "–"; };

// form ranks categories over all games, the current one included. A category
// counts once it has been asked twice.
function form(p) {
  const all = Object.entries(p.record.cats).map(([name, t]) => ({ i: state.categories.indexOf(name), name, asked: t.asked, rate: t.right / t.asked })).filter((c) => c.asked >= 2).sort((x, y) => y.rate - x.rate || y.asked - x.asked);
  const top = all[0], low = all[all.length - 1];
  if (!top || top.rate === low.rate) return null;
  return { strong: all.filter((c) => c.rate === top.rate).slice(0, 2), weak: all.filter((c) => c.rate === low.rate).slice(-2) };
}
const names = (list) => list.map((c) => el("span", { class: "chip c" + c.i }, `${c.name} ${Math.round(100 * c.rate)}%`));

function ratio(r) {
  if (!r.wins && !r.losses) return "–";
  return r.losses ? (r.wins / r.losses).toFixed(2) : "Unbeaten";
}
const wonLost = (r) => `${r.wins}–${r.losses}` + (r.ties ? `–${r.ties}` : "");

function status(p, seat) {
  const s = state;
  if (!p.here) return ["Disconnected", ""];
  if (s.phase === "pick") return [s.picker === seat ? "Choosing a category" : "", ""];
  if (s.phase === "question") return [p.locked ? "Answer locked in" : "Thinking", ""];
  if (s.phase === "reveal") return p.points ? [`+${p.points}${p.bonus ? ", full wheel!" : ""}`, "up"] : ["+0", ""];
  if (s.phase === "over" && p.ready) return ["Wants a rematch", ""];
  return ["", ""];
}

function drawPlayer(box, seat) {
  const p = state.players[seat];
  if (!p) {
    box.replaceChildren(el("p", { class: "muted" }, "Waiting for your friend to join."));
    return;
  }
  const [text, cls] = status(p, seat);
  const r = p.record, games = r.wins + r.losses + r.ties;
  const stat = (k, now, all) => el("tr", {}, el("th", { scope: "row" }, k), el("td", {}, now), el("td", {}, all));
  const f = form(p);
  const marks = [];
  for (let i = 0; i < state.rounds; i++) {
    const m = p.marks[i];
    marks.push(el("i", { class: m === undefined ? "" : "m" + m, title: `Round ${i + 1}` },
      m === undefined ? "" : { 1: "✓", 0: "✕", "-1": "–" }[m]));
  }
  box.replaceChildren(
    el("div", { class: "who" }, el("b", { title: p.name }, p.name), seat === state.you && el("span", {}, "you")),
    ring(p),
    el("p", { class: "state " + cls }, text),
    el("table", { class: "stats" },
      el("thead", {}, el("tr", {}, el("td", {}), el("th", { scope: "col" }, "This game"), el("th", { scope: "col" }, "All time"))),
      el("tbody", {},
        stat("Accuracy", accuracy(p.cats), accuracy(Object.values(r.cats))),
        stat("Average time", p.avgMs ? secs(p.avgMs) : "–", r.timed ? secs(r.timeMs / r.timed) : "–"),
        stat("Streak now", p.streak, ""),
        stat("Best streak", p.best, r.streak || "–"),
        stat("Tips used", p.tips, r.tips),
        alone()
          ? [stat("Best alone", "", r.alone ? r.bestAlone : "–"), stat("Games alone", "", r.alone)]
          : [stat("Best score", "", games ? r.best : "–"), stat("Won–lost", "", wonLost(r)), stat("W/L ratio", "", ratio(r))])),
    el("div", { class: "form" }, f
      ? [el("p", {}, "Strong ", names(f.strong)), el("p", {}, "Weak ", names(f.weak))]
      : el("p", { class: "muted" }, "Strong and weak areas show up once a category has come up twice.")),
    el("ul", { class: "cats" }, state.categories.map((c, i) =>
      el("li", { class: "c" + i }, c, el("span", {}, `${p.cats[i].right}/${p.cats[i].asked}`)))),
    el("div", { class: "marks" }, marks));
}

// ---- the middle ----

const me = () => state.players[state.you];
const them = () => state.players[1 - state.you];
const alone = () => state.solo || (state.alone && !them());
const allHere = () => state.solo || (them() && them().here);
const theirName = () => them() ? them().name : "your friend";

// library is the host's question browser: search it, choose the eight categories
// for the game, or have Claude write more.
let search = "", amount = 20;

function library() {
  const want = search.trim().toLowerCase();
  const exact = state.library.find((t) => t.name.toLowerCase() === want);
  const hits = state.library.map((t, i) => ({ ...t, i })).filter((t) => !want || t.name.toLowerCase().includes(want));
  const full = state.categories.length >= 8;
  const write = () => {
    if (!search.trim() || state.writing) return;
    act("write", { topic: search, count: amount });
    search = "";
    redrawLibrary();
  };
  return el("section", { id: "library" },
    el("h3", {}, "Questions"),
    el("p", { class: "muted" }, `${state.categories.length} of 8 categories chosen. Click one to add it or take it off.`),
    el("div", { class: "chips" },
      hits.map((t) => el("button", { id: "topic" + t.i, class: `topic c${t.slot}`, "aria-pressed": t.slot >= 0, disabled: t.slot < 0 && (full || t.count < 3),
        title: t.slot < 0 && full ? "Take another category off first" : "", onclick: () => act("board", { cat: t.i }) }, t.name, el("small", {}, t.count))),
      !hits.length && el("span", { class: "muted" }, `Nothing on “${search.trim()}” yet. Claude can write it.`)),
    el("form", { class: "ask", onsubmit: (e) => { e.preventDefault(); write(); } },
      el("div", {},
        el("label", { for: "search" }, "Search, or name a new topic for Claude to write"),
        el("input", { id: "search", value: search, maxLength: 80, autocomplete: "off", placeholder: "Roman law, space exploration, jazz…",
          oninput: (e) => { search = e.target.value; redrawLibrary(); } })),
      el("div", {},
        el("label", { for: "amount" }, "Questions"),
        el("select", { id: "amount", onchange: (e) => { amount = +e.target.value; } }, [10, 20, 30].map((n) => el("option", { value: n, selected: n === amount }, n)))),
      el("button", { id: "write", disabled: !want || state.writing }, exact ? `Add more to ${exact.name}` : "Write a new category")),
    el("label", { class: "check" },
      el("input", { id: "sharing", type: "checkbox", checked: state.sharing, onchange: (e) => act("share", { on: e.target.checked }) }),
      "Swap added questions with your friend's Polymath app"),
    state.news && el("p", { id: "news", role: "status", class: state.newsBad ? "error" : state.writing ? "busy" : "good" }, state.news));
}

function redrawLibrary() {
  const old = $("library");
  if (old) keepFocus(() => old.replaceWith(library()));
}

// keepFocus redraws part of the page without losing the player's place in it.
function keepFocus(draw) {
  const was = document.activeElement, id = was && was.id, at = was && was.tagName === "INPUT" ? was.selectionStart : null;
  draw();
  const now = id && $(id);
  if (!now || now === document.activeElement || now.disabled) return;
  now.focus();
  if (at !== null && now.setSelectionRange) now.setSelectionRange(at, at);
}

const stages = {
  lobby() {
    const host = state.you === 0;
    const pick = (key, label, choices) => el("div", {},
      el("label", { for: key }, label),
      el("select", { id: key, disabled: !host, onchange: () => act("config", { rounds: +$("rounds").value, secs: +$("secs").value }) },
        choices.map(([v, t]) => el("option", { value: v, selected: v === state[key] }, t))));
    const lasting = state.permanent && !newLink;
    const kind = (id, on, title, text) => el("label", { class: "kind" },
      el("input", { id, type: "radio", name: "kind", checked: on, disabled: !state.permanent, onchange: () => { newLink = id === "newlink"; render(); } }),
      el("span", {}, el("b", {}, title), el("small", {}, text)));
    const invite = host && !state.alone && (state.inviteErr ? el("p", { class: "error" }, state.inviteErr)
      : !state.invite ? el("p", { class: "busy", role: "status" }, state.inviteNews)
      : el("div", {},
          el("div", { class: "kinds", role: "radiogroup", ariaLabel: "Who is joining" },
            kind("established", lasting, "Established player", state.permanent ? "Permanent link, the same for every game" : "Not available right now. Still trying."),
            kind("newlink", !lasting, "New link", "For this game only, changes every time")),
          el("label", { for: "invite" }, lasting ? "Your friend needs this only once. After that they reopen it, or click your name in the Polymath app." : "Send this link to your friend."),
          el("div", { class: "invite" },
            el("input", { id: "invite", readOnly: true, value: lasting ? state.permanent : state.invite, onfocus: (e) => e.target.select() }),
            el("button", { id: "copy", onclick: copyInvite }, copied ? "Copied" : "Copy"))));
    return [
      el("h2", {}, them() ? `${theirName()} is here` : state.alone ? "Play alone" : host ? "Invite your friend" : "Joining the game"),
      invite,
      el("div", { class: "settings" },
        pick("rounds", "Length", [[8, "8 rounds"], [16, "16 rounds"], [24, "24 rounds"]]),
        pick("secs", "Time per question", [[20, "20 seconds"], [30, "30 seconds"], [45, "45 seconds"], [0, "No time limit"]])),
      host ? el("div", { class: "row" },
          !state.alone && el("button", { id: "go", class: "primary", disabled: !them() || state.categories.length !== 8, onclick: () => act("start") }, "Start the game"),
          !them() && el("button", { id: "solo", class: state.alone ? "primary" : "", disabled: state.categories.length !== 8, onclick: () => act("solo") }, state.alone ? "Start the game" : "Play alone"),
          el("span", { class: "muted" }, state.categories.length !== 8 ? "Choose eight categories below." : !them() && !state.alone ? "Start once your friend has joined, or play alone while you wait." : ""))
           : el("p", { class: "muted" }, `${theirName()} starts the game.`),
      state.gave && el("p", { class: "good" }, `New questions from ${theirName()}, saved in your Polymath app: ${state.gave}.`),
      host && library(),
      el("ul", { class: "rules" },
        el("li", {}, state.alone ? "You choose every category yourself, and play against your own best score." : "You take turns choosing a category. Both of you answer the same question."),
        el("li", {}, state.secs ? "A right answer is worth 100, plus up to 50 for speed." : "A right answer is worth 100. Without a time limit, speed earns nothing."),
        !state.alone && el("li", {}, "Get it right on your own pick for 50 more, so choose what you know."),
        el("li", {}, "Your first right answer in a category fills its wedge. All eight wedges add 200."),
        el("li", {}, "Stuck? A tip takes away two wrong answers for 30 points, whether or not you then get it right.")),
    ];
  },

  pick() {
    const mine = state.picker === state.you;
    return [
      el("h2", {}, mine ? "Choose a category" : `${theirName()} is choosing a category`),
      el("p", { class: "muted" }, state.solo ? "Each one comes up equally often." : mine ? "You earn 50 extra points if you get this one right." : "You will both get the question."),
      el("div", { class: "tiles" }, state.categories.map((c, i) =>
        el("button", { id: "tile" + i, class: `tile c${i}${state.left[i] ? "" : " used"}`, disabled: !mine || !state.left[i] || !allHere(),
          onclick: () => act("pick", { cat: i }) },
          el("b", {}, c), el("small", {}, state.left[i] ? `${state.left[i]} left` : "none left")))),
    ];
  },

  question() {
    const q = state.question, open = state.phase === "reveal";
    const picker = state.players[state.picker];
    const options = q.options.map((text, i) => {
      const cls = ["option"];
      if (me().choice === i) cls.push("mine");
      const out = !open && me().tip && me().tip.includes(i);
      if (out) cls.push("out");
      if (open && i === q.correct) cls.push("right");
      else if (open && me().choice === i) cls.push("wrong");
      const tags = open ? state.players.filter((p) => p && p.choice === i).map((p) => el("span", { class: "tag" }, `${p.name}${state.secs ? ", " + secs(p.tookMs) : ""}${p.tip ? ", with a tip" : ""}`)) : [];
      return el("button", { id: "opt" + i, class: cls.join(" "), disabled: open || out || me().locked, onclick: () => answer(i) },
        el("kbd", {}, "ABCD"[i]), el("span", {}, text), el("span", { class: "tags" }, tags));
    });
    let foot;
    if (!open) {
      foot = el("div", { class: "row" },
        !me().locked && el("button", { id: "tip", class: "tipper", disabled: !!me().tip, onclick: tip }, me().tip ? "Tip used" : "Tip: remove two wrong answers (−30)"),
        el("p", { class: "muted" }, me().locked ? `Locked in. Waiting for ${theirName()}.` : "Press A to D to answer, T for a tip. An answer is final."));
    } else {
      const last = state.round === state.rounds;
      foot = [
        el("p", { class: "note" }, q.note),
        el("div", { class: "row" },
          el("button", { id: "go", class: "primary", disabled: me().ready, onclick: next }, last ? "See the result" : "Next round"),
          el("span", { class: "muted" }, me().ready ? `Waiting for ${theirName()}.` : !state.solo && them().ready ? `${theirName()} is ready.` : "")),
      ];
    }
    return [
      el("p", { class: "catname" }, state.categories[q.cat] + (state.solo ? "" : `, picked by ${state.picker === state.you ? "you" : picker.name}`)),
      el("h2", { class: "question" }, q.text),
      el("div", { class: "options" + (me().locked || open ? " locked" : "") }, options),
      foot,
    ].flat();
  },

  over() {
    if (state.solo) return soloOver();
    const [a, b] = state.players, diff = me().score - them().score;
    const row = (name, x, y, better) => el("tr", {}, el("th", { scope: "row" }, name),
      el("td", { class: better > 0 ? "win" : "" }, x), el("td", { class: better < 0 ? "win" : "" }, y));
    const ta = total(a.cats), tb = total(b.cats);
    return [
      el("h2", {}, diff > 0 ? "You win" : diff < 0 ? `${theirName()} wins` : "A draw"),
      el("p", { class: "muted" }, diff ? `By ${Math.abs(diff)} points. All-time record: ${a.name} ${wonLost(a.record)}, ${b.name} ${wonLost(b.record)}.` : "Dead level. That calls for a rematch."),
      el("table", {},
        el("thead", {}, el("tr", {}, el("th", {}, ""), el("th", { scope: "col" }, a.name), el("th", { scope: "col" }, b.name))),
        el("tbody", {},
          row("Score", a.score, b.score, a.score - b.score),
          row("Accuracy", accuracy(a.cats), accuracy(b.cats), ta.right - tb.right),
          row("Average time", a.avgMs ? secs(a.avgMs) : "–", b.avgMs ? secs(b.avgMs) : "–", a.avgMs && b.avgMs ? b.avgMs - a.avgMs : 0),
          row("Tips used", a.tips, b.tips, 0),
          row("Best streak", a.best, b.best, a.best - b.best),
          state.categories.map((c, i) => row(c, `${a.cats[i].right}/${a.cats[i].asked}`, `${b.cats[i].right}/${b.cats[i].asked}`, a.cats[i].right - b.cats[i].right)))),
      el("div", { class: "row" },
        el("button", { id: "go", class: "primary", disabled: me().ready || !them().here, onclick: () => act("rematch") }, "Rematch"),
        state.you === 0 && el("button", { id: "tolobby", onclick: () => act("lobby") }, "Change settings"),
        el("span", { class: "muted" }, !them().here ? `${theirName()} has left.` : me().ready ? `Waiting for ${theirName()}.` : them().ready ? `${theirName()} wants a rematch.` : "")),
    ];
  },
};
stages.reveal = stages.question;

function soloOver() {
  const p = me(), row = (name, x) => el("tr", {}, el("th", { scope: "row" }, name), el("td", {}, x));
  return [
    el("h2", {}, state.newBest ? "Your best score yet" : "Game over"),
    el("p", { class: "muted" }, state.newBest ? (p.record.alone > 1 ? "Better than every game you have played alone." : "Your first game alone. Now there is a score to beat.")
      : p.score === p.record.bestAlone ? "Exactly your best score. One more?" : `${p.record.bestAlone - p.score} points short of your best.`),
    el("table", {}, el("tbody", {},
      row("Score", p.score), row("Best score alone", p.record.bestAlone), row("Accuracy", accuracy(p.cats)),
      row("Average time", p.avgMs ? secs(p.avgMs) : "–"), row("Tips used", p.tips), row("Best streak", p.best),
      state.categories.map((c, i) => row(c, `${p.cats[i].right}/${p.cats[i].asked}`)))),
    el("div", { class: "row" },
      el("button", { id: "go", class: "primary", onclick: () => act("rematch") }, "Play again"),
      el("button", { id: "tolobby", onclick: () => act("lobby") }, state.knock ? `Play with ${state.knock}` : "Change settings")),
  ];
}

const answer = (i) => act("answer", { choice: i, round: state.round });
const tip = () => act("tip", { round: state.round });
const next = () => act("next", { round: state.round });

async function copyInvite() {
  const box = $("invite");
  try {
    await navigator.clipboard.writeText(box.value);
  } catch {
    box.select();
    document.execCommand("copy");
  }
  copied = true;
  setTimeout(() => { copied = false; const b = $("copy"); if (b) b.textContent = "Copy"; }, 2000);
  const b = $("copy");
  if (b) b.textContent = "Copied";
}

function render() {
  $("table").className = alone() ? "alone" : "";
  drawPlayer($("p0"), state.you);
  drawPlayer($("p1"), 1 - state.you);

  const stage = $("stage");
  // Only a new screen animates in. The reveal keeps the question where it was.
  const key = (state.phase === "reveal" ? "question" : state.phase) + state.round;
  const cat = state.question ? " c" + state.question.cat : "";
  document.body.className = cat.trim(); // tints the background
  keepFocus(() => stage.replaceChildren(...stages[state.phase]().filter(Boolean)));
  if (key !== drawn) {
    drawn = key;
    stage.className = "";
    void stage.offsetWidth; // restart the animation
    stage.className = "enter at-" + state.phase + cat;
  } else {
    stage.className = "at-" + state.phase + cat + (stage.classList.contains("enter") ? " enter" : "");
  }
  $("clock").hidden = state.phase === "lobby" || state.phase === "over";
  $("round").textContent = `Round ${state.round} of ${state.rounds}`;
  $("leave").hidden = !state.solo || state.phase === "over";
  if (state.solo) notice(state.knock && `${state.knock} is waiting to join you. They come in when you leave this game.`);
  else if (them() && !them().here && state.phase !== "lobby" && state.phase !== "over") {
    notice(`${theirName()} lost the connection. The game continues when they are back.`);
  }
  tick();
}

// Picks have no time limit, and some games have none at all.
const untimed = () => state.phase === "pick" || !state.secs;

function tick() {
  if (!state || $("clock").hidden) return;
  $("seconds").hidden = untimed();
  $("track").style.visibility = untimed() ? "hidden" : ""; // keeps its space
  const left = clockEnd ? Math.max(0, clockEnd - performance.now()) : 0;
  const bar = $("bar");
  $("seconds").textContent = clockEnd ? Math.ceil(left / 1000) + " s" : "paused";
  bar.style.transform = `scaleX(${clockEnd ? Math.min(1, left / clockLen) : 0})`;
  bar.classList.toggle("low", state.phase === "question" && left < 6000);
  const whole = Math.ceil(left / 1000);
  if (state.phase === "question" && !me().locked && whole <= 5 && whole >= 1 && whole !== lastTick) {
    lastTick = whole;
    sound.play("tick", whole);
  }
}
setInterval(tick, 100);

document.addEventListener("keydown", (e) => {
  if (!state || e.repeat || e.ctrlKey || e.altKey || e.metaKey) return;
  if (/^(INPUT|SELECT)$/.test(e.target.tagName)) return;
  if (e.key.toLowerCase() === "m") return toggleMute();
  if (e.key.toLowerCase() === "n") return toggleMusic();
  if (state.phase === "question" && !me().locked) {
    const k = e.key.toLowerCase();
    const i = "abcd".includes(k) ? "abcd".indexOf(k) : "1234".indexOf(k);
    if (k === "t") tip();
    else if (k.length === 1 && i >= 0) answer(i);
  } else if (state.phase === "reveal" && e.key === "Enter" && document.activeElement.id !== "go") {
    next();
  }
});

// ---- start ----

function askName() {
  $("table").className = "solo";
  const input = el("input", { id: "name", maxLength: 18, autocomplete: "off", spellcheck: false, value: localStorage.getItem("name") || "" });
  $("stage").replaceChildren(el("form", { class: "card", onsubmit: (e) => {
    e.preventDefault();
    if (!input.value.trim()) return input.focus();
    enter(input.value.trim());
  } },
    el("h1", {}, "Polymath"),
    el("p", { class: "muted" }, "Hard trivia for two. You have been invited to a game."),
    el("label", { for: "name" }, "Your name"), input,
    el("button", { class: "primary" }, "Join the game")));
  input.focus();
}

function enter(name) {
  myName = name;
  localStorage.setItem("name", name);
  sessionStorage.setItem("in", "1");
  connect();
}

const given = new URLSearchParams(location.hash.slice(1)).get("name") ||
  (sessionStorage.getItem("in") && localStorage.getItem("name"));
if (!params.get("code")) {
  notice("This link is incomplete. Ask the host to copy it again.");
} else if (given) {
  $("table").className = "solo";
  enter(given);
} else {
  askName();
}
