"use strict";
const $ = (id) => document.getElementById(id);
const params = new URLSearchParams(location.search);
const hash = new URLSearchParams(location.hash.slice(1));
const invited = hash.get("code"); // to a game somewhere on the internet

// el builds an element. Text always goes in as text, never as HTML, because
// names come from the other players.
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
let myName = "", drawn = "", copied = "";
let lostAt = 0, cut = false; // the connection, and whether we gave up waiting for it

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
  u.search = new URLSearchParams({ code: params.get("code") || "", host: params.get("host") || "", id, name: myName, own });
  const s = sock = invited ? wire.connect(invited, { id, name: myName, own: !!own }) : new WebSocket(u);
  s.onwait = (online, ms) => { if (s === sock && !state) waitForHost(online, ms); };
  s.onmessage = (e) => {
    tries = lostAt = 0;
    cut = false;
    notice("");
    const before = state;
    state = typeof e.data === "string" ? JSON.parse(e.data) : e.data;
    if (state.go) { over = true; return location.replace(state.go); } // to a friend's game
    // Somebody typed the host's name instead of their own.
    if (!before && state.you !== 0 && state.players[0] && state.players[0].name.toLowerCase() === myName.toLowerCase()) {
      const host = state.players[0].name;
      sock = state = null;
      s.close();
      return askName(`${host} is the name of the host. What is your own name?`);
    }
    idleEnd = performance.now() + state.idleMs;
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
    if (!state) { $("stage").replaceChildren(); notice(""); }
    if (e.code === 4001) { over = true; return notice("This game is open in another window. Close this one."); }
    if (e.code === 4002) { over = true; return notice("Eight people are already playing here, and that is the limit."); }
    if (e.code === 4003) {
      notice("Your friend is playing alone right now. You join as soon as that game is over.");
      return setTimeout(connect, 4000);
    }
    tries++;
    lostAt ||= performance.now();
    // The host's computer runs the game, so without it the last state is all there is.
    if (state && state.you !== 0 && !cut && playing() && performance.now() - lostAt > 10000) {
      cut = true;
      render();
    }
    notice(cut ? "The host has left, or lost the connection. If they come back, the game goes on here."
      : !state && tries > 2
        ? "Cannot reach the game. Check that the host is still running it. Still trying…"
        : "Connection lost. Reconnecting…");
    setTimeout(connect, Math.min(500 * tries, 4000));
  };
}

// waitForHost is what a guest sees until the host is there.
function waitForHost(online, ms) {
  const who = hash.get("host") || "your friend";
  const back = location.hostname === "127.0.0.1" && history.length > 1;
  $("table").className = "solo";
  if (!$("waitnews")) $("stage").replaceChildren(el("div", { class: "card" },
    el("h1", {}, `Waiting for ${who}`),
    el("p", { id: "waitnews", class: "busy", role: "status" }),
    el("p", { id: "waithint", class: "muted" }),
    back && el("div", { class: "row" }, el("button", { onclick: () => history.back() }, "Back"))));
  const news = online ? "The game opens here by itself." : ms < 6000 ? "Connecting…" : "This device cannot get through to the internet right now. Still trying.";
  if ($("waitnews").textContent !== news) $("waitnews").textContent = news;
  $("waithint").textContent = online ? `${hash.get("host") || "Your friend"} only has to open Polymath, and then sees that you are waiting.` : "";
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
  const my = b.players[b.you], rest = b.players.filter((p, i) => p && i !== b.you);
  const best = Math.max(...rest.filter(played).map((p) => p.score));
  if ((!a.knock && b.knock) || (b.requests || []).length > (a.requests || []).length) sound.play("joined");
  if (a.phase !== b.phase) {
    lastTick = 0;
    if (b.phase === "pick") sound.play(a.phase === "lobby" || a.phase === "over" ? "start" : b.picker === b.you ? "yourPick" : "theirPick");
    if (b.phase === "question") sound.play("question");
    if (b.phase === "over") sound.play(b.solo ? (b.newBest ? "win" : "soloOver") : my.score > best ? "win" : my.score < best ? "lose" : "tie");
    if (b.phase === "reveal") {
      const cat = b.question.cat;
      sound.play(my.bonus ? "wheel" : my.points ? (a.players[a.you].wedges[cat] ? "right" : "wedge") : my.choice < 0 ? "timeUp" : "wrong");
    }
    return;
  }
  if (b.players.some((p, i) => p && !a.players[i])) sound.play("joined");
  if (b.phase === "question") {
    if (my.tip && !a.players[a.you].tip) sound.play("tip");
    else if (!a.players[a.you].locked && my.locked) sound.play("lock");
    else if (b.players.some((p, i) => p && i !== b.you && p.locked && a.players[i] && !a.players[i].locked)) sound.play("theyLocked");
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
// Ending the game is for everybody, so it takes a second click.
let sure = 0;
$("finish").addEventListener("click", () => {
  if (sure) {
    clearTimeout(sure);
    sure = 0;
    act("finish");
  } else {
    sure = setTimeout(() => { sure = 0; drawButtons(); }, 4000);
  }
  drawButtons();
});
$("mylink").addEventListener("click", () => copy("mylink", ownLink(me().name)));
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
  if (cut) return ["", ""];
  if (!p.here) return [playing() && !p.out ? "Lost the connection" : "Has left", ""];
  if (p.out && playing()) return ["Away, so skipped", ""];
  if (s.phase === "pick") return [s.picker === seat ? "Choosing a category" : "", ""];
  if (s.phase === "question") return [p.locked ? "Answer locked in" : "Thinking", ""];
  if (s.phase === "reveal" && p.marks[s.round - 1] === -2) return ["Not there for this one", ""];
  if (s.phase === "reveal") return p.points ? [`+${p.points}${p.bonus ? ", full wheel!" : ""}`, "up"] : ["+0", ""];
  if (s.phase === "over" && p.ready) return ["Wants a rematch", ""];
  return ["", ""];
}

function drawPlayer(box, seat) {
  const p = state.players[seat];
  if (!p) {
    box.replaceChildren(el("p", { class: "muted" }, "Waiting for your friends to join."));
    return;
  }
  const [text, cls] = status(p, seat);
  const r = p.record, games = r.wins + r.losses + r.ties;
  const stat = (k, now, all) => el("tr", {}, el("th", { scope: "row" }, k), now !== "" && el("td", {}, now), el("td", { colSpan: now === "" ? 2 : 1 }, all));
  const f = form(p);
  const marks = [];
  for (let i = 0; i < state.rounds; i++) {
    const m = p.marks[i];
    marks.push(el("i", { class: m === undefined ? "" : "m" + m, title: `Round ${i + 1}` },
      { 1: "✓", 0: "✕", "-1": "–" }[m] || ""));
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

// drawCrowd lists everybody in short when there are more than two. The style
// sheet hides your own line where your full panel is on the screen.
function drawCrowd(box) {
  box.replaceChildren(el("ol", { class: "crowd" }, seats().map((seat) => {
    const p = state.players[seat], [text, cls] = status(p, seat), won = p.wedges.filter(Boolean).length;
    return el("li", { class: `s${seat}${seat === state.you ? " self" : ""}${p.here && !p.out ? "" : " off"}` },
      el("div", { class: "who" }, el("b", { title: p.name }, p.name), el("strong", {}, p.score)),
      state.phase === "lobby"
        ? el("p", { class: "brief" }, el("span", {}, "All time"), el("span", {}, `won–lost ${wonLost(p.record)}`))
        : el("p", { class: "brief" }, el("span", { title: "Right answers" }, `${accuracy(p.cats)} right`),
            el("span", { class: "dots", role: "img", "aria-label": `${won} of 8 wedges` }, p.wedges.map((w, i) => el("i", { class: `c${i}${w ? " won" : ""}` })))),
      el("p", { class: "state " + cls }, text));
  })));
}

// ---- the middle ----

const me = () => state.players[state.you];
const seats = () => state.players.map((p, i) => p ? i : -1).filter((i) => i >= 0);
const rest = () => seats().filter((i) => i !== state.you);
const crowd = () => seats().length > 2;
const alone = () => state.solo || (state.alone && !rest().length);
const playing = () => ["pick", "question", "reveal"].includes(state.phase);
const played = (p) => p && p.marks.some((m) => m !== -2); // was there for a question
const deserted = () => !state.solo && playing() && rest().length > 0 && rest().every((i) => state.players[i].out);
const ownLink = (name) => `${state.permanent}/${encodeURIComponent(name)}`;

function list(names) {
  if (names.length > 4) names = [...names.slice(0, 3), `${names.length - 3} others`];
  return names.length < 2 ? names.join("") : `${names.slice(0, -1).join(", ")} and ${names[names.length - 1]}`;
}
const nameOf = (i) => i === state.you ? "you" : state.players[i] ? state.players[i].name : "somebody";
const hostName = () => state.players[0] ? state.players[0].name : "The host";
const holding = () => state.waiting.filter((i) => i !== state.you);
const waitText = () => holding().length ? `Waiting for ${list(holding().map(nameOf))}.` : "";
// The host need not wait for somebody who walked away.
const skips = () => state.you === 0 ? holding().map((i) =>
  el("button", { id: "skip" + i, class: "small", title: "Go on without them until they are back", onclick: () => act("skip", { seat: i }) }, `Skip ${nameOf(i)}`)) : [];

// library is the host's question browser: search it, choose the eight categories
// for the game, or have Claude write more.
let search = "", amount = 20, whose = "";

function library() {
  const want = search.trim().toLowerCase();
  const exact = state.library.find((t) => t.name.toLowerCase() === want);
  const hits = state.library.filter((t) => !want || t.name.toLowerCase().includes(want));
  const full = state.categories.length >= 8;
  const write = () => {
    if (!search.trim() || state.writing) return;
    act("write", { topic: search, count: amount });
    search = "";
    redrawLibrary();
  };
  return el("section", { id: "library" },
    el("div", { class: "row" }, el("h3", {}, "Questions"),
      el("button", { id: "random", class: "small", title: "Prefers categories that you have not had yet. Click again for another eight.", onclick: () => act("random") }, "Random categories")),
    el("p", { class: "muted" }, `${state.categories.length} of 8 categories chosen. Click one to add it or take it off. The questions you added yourself are in both the hard and the easier game.`),
    el("div", { class: "chips" },
      hits.map((t) => el("button", { id: "topic" + t.id, class: `topic c${t.slot}`, "aria-pressed": t.slot >= 0, disabled: t.slot < 0 && (full || t.count < 3),
        title: t.slot < 0 && full ? "Take another category off first" : "", onclick: () => act("board", { cat: t.id }) }, t.name, el("small", {}, t.count))),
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
      "Swap added questions with your friends' Polymath apps"),
    sendingPart(),
    state.news && el("p", { id: "news", role: "status", class: state.newsBad ? "error" : state.writing ? "busy" : "good" }, state.news));
}

// sendingPart lets the host send Claude's questions to Polymath, for everybody.
function sendingPart() {
  const s = state.sending;
  if (!s) return null;
  const save = () => act("sending", { on: $("sending").checked, name: $("creditname").value, contact: $("contact").value });
  const field = (id, label, value, placeholder, most) => el("div", {},
    el("label", { for: id }, label),
    el("input", { id, value, placeholder, maxLength: most, autocomplete: "off", spellcheck: false, onchange: save }));
  return el("div", { class: "sending" },
    el("label", { class: "check" },
      el("input", { id: "sending", type: "checkbox", checked: s.on, onchange: save }),
      el("span", {}, "Send the categories that Claude writes for me to Polymath, for everybody",
        el("small", { class: "muted" }, "You will receive credit in the README on GitHub once they are checked and in the game."))),
    el("div", { hidden: !s.on },
      el("div", { class: "credit" },
        field("creditname", "Your name for the credits (optional)", s.name, "Or leave it empty to stay anonymous", 60),
        field("contact", "GitHub address or e-mail (optional)", s.contact, "github.com/yourname", 100)),
      el("p", { class: "muted" }, "The credit looks like this: “Ann, with Claude: Jazz”. Everybody can read what you enter here. When Claude is done, a button appears that opens a form on GitHub. Nothing is sent before you send that form.")),
    (state.ready || []).map((p, i) => el("p", {},
      el("button", { id: "send" + i, class: "primary", disabled: p.count < 20, onclick: () => { copy("send" + i, p.text); act("send", { topic: p.topic }); } }, `Send ${p.topic} to Polymath`),
      " ", el("span", { class: "muted" }, p.count < 20 ? `${p.count} questions. It takes 20, so let Claude add more to ${p.topic}.` : `${p.count} questions`))));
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

// meeting tells the host how the search for their friend goes, and what the
// friend has to do, if anything.
let linksOpen = false;
function meeting(m) {
  const who = m.name || "your friend", Who = m.name || "Your friend";
  const [good, text] = {
    "": [false, `${Who} only has to open Polymath and click “Play with ${me().name}”. Then you are together, whoever comes first.`],
    idle: [true, `${Who} is there, and sees that you want to play. They only have to click “Play with ${me().name}”.`],
    busy: [true, `${Who} is playing alone right now, and sees that you are waiting.`],
    away: [false, `${Who} is in another game right now.`],
    no: [false, "You can try again from the start screen."],
  }[m.where] || [true, `Found ${who}. Connecting…`];
  return el("div", { class: "ways" },
    el("p", { id: "meet", class: m.where === "no" ? "" : good ? "good" : "busy", role: "status" }, text),
    m.number && el("p", { class: "muted" }, `${m.where ? "" : `Is “${who}” exactly the name at the top of their Polymath? If not, go back and type that one. `}If ${who} sees a number next to your name, it is ${m.number}.`),
    history.length > 1 && el("button", { id: "back", class: "small", onclick: () => history.back() }, "Back"));
}

const stages = {
  lobby() {
    const host = state.you === 0;
    const pick = (key, label, choices) => el("div", {},
      el("label", { for: key }, label),
      el("select", { id: key, disabled: !host, onchange: () => act("config", { rounds: +$("rounds").value, secs: +$("secs").value }) },
        choices.map(([v, t]) => el("option", { value: v, selected: v === state[key] }, t))));
    const link = () => !state.permanent ? state.invite : whose.trim() ? ownLink(whose.trim()) : state.permanent;
    const level = (id, easy, title, text) => el("label", { class: "kind" },
      el("input", { id, type: "radio", name: "level", checked: state.easy === easy, disabled: !host, onchange: () => act("level", { on: easy }) }),
      el("span", {}, el("b", {}, title), el("small", {}, text)));
    const invite = host && !state.alone && (state.inviteErr ? el("p", { class: "error" }, state.inviteErr) : el("div", {},
      state.permanent && el("p", { class: state.online ? "good" : state.offline ? "error" : "busy", role: "status" },
        state.online ? "Ready. Friends can join now." : state.offline ? "No connection to the internet. Friends can join as soon as it is back." : "Connecting…"),
      state.named && el("div", { class: "ways" },
        el("p", {}, el("b", {}, "Without a link: "), "your friend opens Polymath, or doug445.github.io/polymath, and asks to join ", el("b", { class: "name" }, state.named), ". You let them in here.")),
      el("label", { for: "invite" }, state.permanent ? "Or send your link. It is the same for every game, forever." : "Send this link to your friends."),
      el("div", { class: "invite" },
        el("input", { id: "invite", readOnly: true, value: link(), onfocus: (e) => e.target.select() }),
        el("button", { id: "copy", onclick: () => copy("copy", $("invite").value) }, copied === "copy" ? "Copied" : "Copy")),
      state.permanent && el("label", { for: "whose" }, "For one player only? With a name, it opens your game with their name and stats on any computer."),
      state.permanent && el("input", { id: "whose", value: whose, maxLength: 18, autocomplete: "off", spellcheck: false, placeholder: "Their name, or leave this empty for everybody",
        oninput: (e) => { whose = e.target.value; $("invite").value = link(); } })));
    const meet = host && !rest().length && state.meet, near = host && !rest().length && state.near || [];
    const others = rest().map(nameOf), ready = state.categories.length === 8;
    return [
      el("h2", {}, others.length ? `${list(others)} ${others.length > 1 ? "are" : "is"} here` : state.alone ? "Play alone" : meet ? (meet.where === "no" ? `${meet.name} said no` : `Waiting for ${meet.name || "your friend"}`) : host ? "Invite your friends" : "Joining the game"),
      state.alone && state.knock && el("p", {}, el("button", { id: "letin", class: "primary", onclick: () => act("lobby") }, `Play with ${state.knock}`)),
      meet && meeting(meet),
      near.map((f) => el("p", { class: "ways" }, el("b", { class: "name" }, f.name), " is waiting in a game of their own. ",
        el("button", { id: "hop" + f.id, class: "primary", onclick: () => act("hop", { id: f.id }) }, `Go to ${f.name}`))),
      meet ? el("details", { id: "links", open: linksOpen, ontoggle: (e) => { linksOpen = e.target.open; } }, el("summary", {}, "Invite somebody with a link instead"), invite) : invite,
      el("div", { class: "kinds", role: "radiogroup", ariaLabel: "Difficulty" },
        level("hard", false, "Hard trivia", "Polymath's own questions, the harder ones from Open Trivia DB, and hard sports questions"),
        level("easy", true, "Easier trivia", "The easy ones from Open Trivia DB, OpenTriviaQA, and Polymath's own on sports and US government")),
      el("div", { class: "settings" },
        pick("rounds", "Length", [[8, "8 rounds"], [16, "16 rounds"], [24, "24 rounds"]]),
        pick("secs", "Time per question", [[20, "20 seconds"], [30, "30 seconds"], [45, "45 seconds"], [60, "1 minute"], [0, "No time limit"]])),
      host ? el("div", { class: "row" },
          !state.alone && !meet && el("button", { id: "go", class: "primary", disabled: !ready, onclick: () => act("start") }, others.length ? "Start the game" : "Start without waiting"),
          !others.length && el("button", { id: "solo", class: state.alone ? "primary" : "", disabled: !ready, onclick: () => act("solo") }, state.alone ? "Start the game" : "Play alone"),
          el("span", { class: "muted" }, !ready ? "Choose eight categories below." : state.alone || meet ? "" : others.length === 7 ? "The table is full." : "Up to 8 can play. Whoever is late can still join after the start."))
           : el("p", { class: "muted" }, `${hostName()} starts the game.`),
      !host && state.permanent && el("div", {},
        el("label", { for: "own" }, "Your own link, for life. Keep it, and open it on any computer to play here with your name and stats."),
        el("div", { class: "invite" },
          el("input", { id: "own", readOnly: true, value: ownLink(me().name), onfocus: (e) => e.target.select() }),
          el("button", { id: "copyown", onclick: () => copy("copyown", $("own").value) }, copied === "copyown" ? "Copied" : "Copy"))),
      state.gave && el("p", { class: "good" }, `New questions from ${hostName()}, saved in your Polymath app: ${state.gave}.`),
      host && library(),
      el("ul", { class: "rules" },
        el("li", {}, state.alone ? "You choose every category yourself, and play against your own best score." : "You take turns choosing a category, and everybody answers the same question."),
        el("li", {}, state.secs ? "A right answer is worth 100, plus up to 50 for speed." : "A right answer is worth 100. Without a time limit, speed earns nothing."),
        !state.alone && el("li", {}, "Get it right on your own pick for 50 more, so choose what you know."),
        el("li", {}, "Your first right answer in a category fills its wedge. All eight wedges add 200."),
        el("li", {}, "Stuck? A tip takes away two wrong answers for 30 points, whether or not you then get it right.")),
    ];
  },

  pick() {
    const mine = state.picker === state.you;
    return [
      el("h2", {}, mine ? "Choose a category" : `${nameOf(state.picker)} is choosing a category`),
      el("div", { class: "row" },
        el("p", { class: "muted" }, state.solo ? "Each one comes up equally often." : !mine ? "Everybody will get the question." : deserted() ? "Each one comes up equally often." : "You earn 50 extra points if you get this one right."),
        skips()),
      el("div", { class: "tiles" }, state.categories.map((c, i) =>
        el("button", { id: "tile" + i, class: `tile c${i}${state.left[i] ? "" : " used"}`, disabled: !mine || !state.left[i],
          onclick: () => act("pick", { cat: i }) },
          el("b", {}, c), el("small", {}, state.left[i] ? `${state.left[i]} left` : "none left")))),
    ];
  },

  question() {
    const q = state.question, open = state.phase === "reveal";
    const options = q.options.map((text, i) => {
      const cls = ["option"];
      if (me().choice === i) cls.push("mine");
      const out = !open && me().tip && me().tip.includes(i);
      if (out) cls.push("out");
      if (open && i === q.correct) cls.push("right");
      else if (open && me().choice === i) cls.push("wrong");
      const tags = open ? state.players.filter((p) => p && p.choice === i).map((p) => el("span", { class: "tag" }, `${p.name}${state.secs ? ", " + secs(p.tookMs) : ""}${p.tip ? crowd() ? ", tip" : ", with a tip" : ""}`)) : [];
      return el("button", { id: "opt" + i, class: cls.join(" "), disabled: open || out || me().locked, onclick: () => answer(i) },
        el("kbd", {}, "ABCD"[i]), el("span", {}, text), el("span", { class: "tags" }, tags));
    });
    let foot;
    if (!open) {
      foot = el("div", { class: "row" },
        !me().locked && el("button", { id: "tip", class: "tipper", disabled: !!me().tip, onclick: tip }, me().tip ? "Tip used" : "Tip: remove two wrong answers (−30)"),
        el("p", { class: "muted" }, me().locked ? `Locked in. ${waitText()}` : "Press A to D to answer, T for a tip. An answer is final."),
        me().locked && skips());
    } else {
      const last = state.round === state.rounds;
      foot = [
        el("p", { class: "note" }, q.note),
        el("div", { class: "row" },
          el("button", { id: "go", class: "primary", disabled: me().ready, onclick: next }, last ? "See the result" : "Next round"),
          el("span", { class: "muted" }, me().ready ? waitText() : readyText("is ready", "are ready")),
          me().ready && skips()),
      ];
    }
    return [
      el("p", { class: "catname" }, state.categories[q.cat] + (state.solo ? "" : `, picked by ${nameOf(state.picker)}`)),
      el("h2", { class: "question" }, q.text),
      el("div", { class: "options" + (me().locked || open ? " locked" : "") }, options),
      foot,
    ].flat();
  },

  over() {
    if (state.solo) return soloOver();
    const ranked = seats().map((i) => state.players[i]).filter(played).sort((a, b) => b.score - a.score);
    const top = ranked.filter((p) => p.score === ranked[0].score), diff = ranked.length > 1 ? ranked[0].score - ranked[1].score : 0;
    const here = rest().filter((i) => state.players[i].here), more = here.length > 0;
    const title = ranked.length < 2 ? "Game over" : top.length > 1 ? (top.length === ranked.length ? "A draw" : `A draw between ${list(top.map((p) => p === me() ? "you" : p.name))}`)
      : top[0] === me() ? "You win" : `${top[0].name} wins`;
    const text = cut || state.early ? "The game ended early, so it does not count as won or lost."
      : ranked.length < 2 ? "" : diff ? `By ${diff} points.` : "Dead level. That calls for a rematch.";
    return [
      el("h2", {}, title),
      text && el("p", { class: "muted" }, text),
      !ranked.length ? el("p", { class: "muted" }, "Nobody answered a question.") : ranked.length > 2 ? ranking(ranked) : versus(ranked),
      !cut && el("div", { class: "row" },
        el("button", { id: "go", class: "primary", disabled: me().ready || !more, onclick: () => act("rematch") }, "Rematch"),
        state.you === 0 && more && me().ready && el("button", { id: "now", onclick: () => act("start") }, "Start without waiting"),
        state.you === 0 && el("button", { id: "tolobby", onclick: () => act("lobby") }, more ? "Change settings" : "Back to the lobby"),
        el("span", { class: "muted" }, !more ? "Everybody else has left."
          : me().ready ? `Waiting for ${list(here.filter((i) => !state.players[i].ready).map(nameOf))}.` : readyText("wants a rematch", "want a rematch"))),
    ];
  },
};
stages.reveal = stages.question;

function readyText(one, many) {
  const who = rest().filter((i) => state.players[i].ready).map(nameOf);
  return who.length ? `${list(who)} ${who.length > 1 ? many : one}.` : "";
}

const gone = (p) => p.here ? "" : ", left";
const avg = (p) => p.avgMs ? secs(p.avgMs) : "–";

// versus compares one or two players in every detail.
function versus([a, b]) {
  const row = (name, show, by = () => 0) => {
    const d = b ? by(a) - by(b) : 0;
    return el("tr", {}, el("th", { scope: "row" }, name), el("td", { class: d > 0 ? "win" : "" }, show(a)), b && el("td", { class: d < 0 ? "win" : "" }, show(b)));
  };
  return el("table", {},
    el("thead", {}, el("tr", {}, el("th", {}, ""), [a, b].map((p) => p && el("th", { scope: "col" }, p.name + gone(p))))),
    el("tbody", {},
      row("Score", (p) => p.score, (p) => p.score),
      row("Accuracy", (p) => accuracy(p.cats), (p) => { const t = total(p.cats); return t.asked ? t.right / t.asked : 0; }),
      row("Average time", avg, (p) => a.avgMs && b.avgMs ? -p.avgMs : 0),
      row("Tips used", (p) => p.tips),
      row("Best streak", (p) => p.best, (p) => p.best),
      row("Won–lost, all time", (p) => wonLost(p.record)),
      state.categories.map((c, i) => row(c, (p) => `${p.cats[i].right}/${p.cats[i].asked}`, (p) => p.cats[i].right))));
}

// ranking has one line for each player, so that eight fit.
function ranking(ps) {
  const head = (t, wide) => el("th", { scope: "col", class: wide ? "wide" : "" }, t);
  return el("table", { class: "ranking" },
    el("thead", {}, el("tr", {}, head("Player"), head("Score"), head("Right"), head("Time", true), head("Streak", true), head("Wedges", true), head("Won–lost", true))),
    el("tbody", {}, ps.map((p) => el("tr", { class: p === me() ? "self" : "" },
      el("th", { scope: "row" }, `${1 + ps.filter((o) => o.score > p.score).length}. ${p.name}${gone(p)}`),
      el("td", { class: p.score === ps[0].score ? "win" : "" }, p.score), el("td", {}, accuracy(p.cats)),
      el("td", { class: "wide" }, avg(p)), el("td", { class: "wide" }, p.best),
      el("td", { class: "wide" }, `${p.wedges.filter(Boolean).length}/8`), el("td", { class: "wide" }, wonLost(p.record))))));
}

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

// copy puts a link on the clipboard, and says so on the button with that id.
async function copy(button, text) {
  try {
    await navigator.clipboard.writeText(text);
  } catch {
    const box = el("textarea", { value: text });
    document.body.append(box);
    box.select();
    document.execCommand("copy");
    box.remove();
  }
  if (button.startsWith("send")) return; // the news says it
  const say = () => { const b = $(button); if (b) b.textContent = copied === button ? "Copied" : button === "mylink" ? "Copy my link" : "Copy"; };
  copied = button;
  say();
  setTimeout(() => { copied = ""; say(); }, 2000);
}

// drawRequests shows the host who wants to join without having a link.
function drawRequests() {
  const list = state.requests || [];
  $("requests").hidden = !list.length;
  $("requests").replaceChildren(...list.map((r) => el("div", { class: "request" },
    el("span", {}, el("b", {}, r.name), " asks to join. Their number is ", el("b", {}, r.number), "."),
    el("button", { id: "yes" + r.id, class: "primary", onclick: () => act("admit", { id: r.id, on: true }) }, "Let them in"),
    el("button", { id: "no" + r.id, onclick: () => act("admit", { id: r.id, on: false }) }, "No"))));
}

function drawButtons() {
  $("leave").hidden = !state.solo || state.phase === "over";
  $("finish").hidden = cut || state.solo || !playing() || (state.you !== 0 && !deserted());
  $("finish").textContent = sure ? (deserted() ? "Really end it?" : "End it for everybody?") : "End the game";
  $("mylink").hidden = state.you === 0 || !state.permanent || state.phase === "lobby";
}

function render() {
  $("table").className = alone() ? "alone" : crowd() ? "many" : "";
  drawPlayer($("p0"), state.you);
  if (crowd()) drawCrowd($("p1"));
  else drawPlayer($("p1"), rest()[0]);
  $("p0").className = "player s" + state.you;
  $("p1").className = "player" + (crowd() ? "" : " s" + (rest()[0] ?? 1));

  const stage = $("stage");
  // Only a new screen animates in. The reveal keeps the question where it was.
  const phase = cut ? "over" : state.phase;
  const key = (phase === "reveal" ? "question" : phase) + state.round;
  const cat = state.question ? " c" + state.question.cat : "";
  document.body.className = cat.trim(); // tints the background
  keepFocus(() => stage.replaceChildren(...stages[phase]().filter(Boolean)));
  if (key !== drawn) {
    drawn = key;
    stage.className = "";
    void stage.offsetWidth; // restart the animation
    stage.className = "enter at-" + phase + cat;
  } else {
    stage.className = "at-" + phase + cat + (stage.classList.contains("enter") ? " enter" : "");
  }
  $("clock").hidden = cut || !playing();
  $("round").textContent = `Round ${state.round} of ${state.rounds}`;
  drawButtons();
  keepFocus(drawRequests);
  say();
  tick();
}

// say shows what matters most right now above the game.
function say() {
  if (!state || cut || lostAt) return;
  const lost = holding().filter((i) => !state.players[i].here);
  const left = state.idleMs < 0 ? Infinity : idleEnd - performance.now();
  if (state.alone && !state.solo) notice(state.knock && `${state.knock} ${state.knock.includes(",") ? "want" : "wants"} to play with you.`);
  else if (state.solo) notice(state.knock && `${state.knock} ${state.knock.includes(",") ? "are" : "is"} waiting to join you. They come in when you leave this game.`);
  else if (left < 45000) notice(`Are you still there? In ${Math.max(0, Math.ceil(left / 1000))} seconds the game goes on without you. Press a key or move the mouse to stay.`);
  else if (deserted()) notice(`Everybody else has left. Play on, or click “End the game” for the final stats.`);
  else if (lost.length) notice(`${list(lost.map(nameOf))} lost the connection. The game goes on without them in a moment, and they can come back at any time.`);
  else notice("");
}

// The host's side only skips players who give no sign of life.
let idleEnd = 0, lastSign = 0;
function sign() {
  if (!state || cut || state.solo || !playing()) return;
  const now = performance.now();
  if (now - lastSign < (me().out ? 1000 : 8000)) return;
  lastSign = now;
  act("awake");
}
for (const e of ["pointermove", "pointerdown", "keydown", "wheel", "touchstart"]) addEventListener(e, sign, { passive: true });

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
setInterval(say, 1000);

document.addEventListener("keydown", (e) => {
  if (!state || e.repeat || e.ctrlKey || e.altKey || e.metaKey) return;
  if (/^(INPUT|SELECT)$/.test(e.target.tagName)) return;
  if (e.key.toLowerCase() === "m") return toggleMute();
  if (e.key.toLowerCase() === "n") return toggleMusic();
  if (cut) return;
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

function askName(why = "") {
  $("table").className = "solo";
  const input = el("input", { id: "name", maxLength: 18, autocomplete: "off", spellcheck: false, value: why ? "" : localStorage.getItem("name") || "" });
  $("stage").replaceChildren(el("form", { class: "card", onsubmit: (e) => {
    e.preventDefault();
    if (!input.value.trim()) return input.focus();
    enter(input.value.trim());
  } },
    el("h1", {}, "Polymath"),
    why ? el("p", { class: "error", role: "alert" }, why) : el("p", { class: "muted" }, "Trivia for up to eight. You have been invited to a game."),
    el("label", { for: "name" }, "Your own name"), input,
    el("button", { class: "primary" }, "Join the game")));
  input.focus();
}

function enter(name) {
  myName = name;
  localStorage.setItem("name", name);
  sessionStorage.setItem("in", "1");
  connect();
}

const own = hash.get("own") || ""; // came by their own link, which says who they are
const given = hash.get("name") ||
  (sessionStorage.getItem("in") && localStorage.getItem("name"));
if (!params.get("code") && !invited) {
  notice("This link is incomplete. Ask the host to copy it again.");
} else if (given) {
  $("table").className = "solo";
  enter(given);
} else {
  askName();
}
addEventListener("hashchange", () => location.reload());
// A browser may keep this page, and its connection, for when somebody comes back.
addEventListener("pagehide", () => { over = true; if (sock) sock.close(); });
addEventListener("pageshow", (e) => { if (e.persisted) location.reload(); });
