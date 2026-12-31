"use strict";
const token = location.hash.slice(1);
const $ = (id) => document.getElementById(id);
const gone = "Polymath is no longer running. Start it again.";
const post = async (what, more) => (await fetch(`/${token}/${what}`, { method: "POST", body: new URLSearchParams(more) })).json();
let busy = false, known = 0;

function problem(text, again = null, name = "") {
  $("problem").hidden = !text;
  $("error").textContent = text.charAt(0).toUpperCase() + text.slice(1);
  $("sure").hidden = !again;
  $("sure").textContent = `${name} is my name too`;
  $("sure").onclick = again;
  if (text) $("problem").scrollIntoView({ block: "nearest" });
}

// go sends one action to the program and opens the game it answers with.
async function go(what, more = {}) {
  const name = $("name").value.trim();
  problem("");
  if (!name) {
    problem("Type your own name first.");
    return $("name").focus();
  }
  if (busy) return;
  busy = true;
  try {
    const m = await post(what, { name, ...more });
    if (m.error) {
      problem(m.error, m.same && (() => go(what, { ...more, sure: 1 })), m.same);
      if (m.same) $("name").select();
      return;
    }
    // A player's own link says who they are, even if they still sit at the table from another computer.
    location.href = m.url + (m.url.includes("#") ? "&" : "#") + new URLSearchParams({ name });
  } catch {
    problem(gone);
  } finally {
    busy = false;
  }
}

function button(text, primary, click) {
  const b = document.createElement("button");
  b.type = "button";
  b.className = primary ? "primary" : "";
  b.textContent = text;
  b.addEventListener("click", click);
  return b;
}

function friendRow(f) {
  const who = f.name || "your friend", row = document.createElement("div");
  const forget = button("Forget", false, async () => {
    await post("forget", { friend: f.id });
    row.remove();
    known--;
    label();
  });
  forget.title = `Remove ${who} from this list`;
  row.className = "friend";
  row.dataset.id = f.id;
  row.dataset.name = who;
  row.append(button(`Play with ${who}`, true, () => go("find", { friend: f.id })), forget);
  return row;
}

function label() {
  $("asklabel").textContent = known ? "Or play with somebody new. What is their player name?" : "Play with a friend. What is their player name?";
}

const doing = { idle: "is here", open: "is waiting for players", meet: "is waiting", busy: "is playing alone", away: "is in a game" };

// drawCalls shows who wants to play with us right now.
let drawn = "";
function drawCalls(calls) {
  const now = JSON.stringify(calls);
  document.title = calls.length ? `${calls[0].name} wants to play!` : "Polymath";
  if (now === drawn) return;
  drawn = now;
  $("calls").replaceChildren(...calls.map((c) => {
    const row = document.createElement("div"), p = document.createElement("p"), b = document.createElement("b");
    row.className = "call";
    b.textContent = c.name;
    p.append(b, " wants to play with you now.", ...(c.number ? [` If you know them: their screen shows the number ${c.number}.`] : []));
    row.append(p, button(`Play with ${c.name}`, true, () => go("welcome", { id: c.id })));
    if (c.number) row.append(button("No", false, () => post("refuse", { id: c.id })));
    return row;
  }));
}

// drawUpdate offers a new version, and follows the update.
let running = "", updating = 0;
function drawUpdate(version, u) {
  if (running && version !== running) { // the new version has taken over
    sessionStorage.setItem("name", $("name").value);
    return location.reload();
  }
  running = version;
  const newest = u && !u.newer, busy = u && u.step;
  $("version").textContent = /^\d/.test(version || "") ? `Version ${version}${newest ? ", the newest" : ""}` : "";
  $("update").hidden = !u || newest;
  if (!u || newest) return;
  updating = busy ? Date.now() : 0;
  const text = u.error || { load: `Downloading Polymath ${u.latest}…`, install: `Installing Polymath ${u.latest}…`, restart: "Starting the new version…" }[u.step] ||
    `Polymath ${u.latest} is out. You have ${version}.`;
  if ($("updatetext").textContent !== text) $("updatetext").textContent = text;
  $("updatetext").className = u.error ? "error" : "";
  $("updatebar").hidden = u.step !== "load";
  if (u.size > 0) { $("updatebar").max = u.size; $("updatebar").value = u.got; }
  $("updatego").hidden = busy;
  $("updatego").textContent = u.error ? "Try again" : "Update now";
}

// look shows which friends are there, and keeps looking.
async function look() {
  try {
    const m = await (await fetch(`/${token}/online`)).json();
    drawCalls(m.calls || []);
    $("net").hidden = !m.offline;
    for (const row of document.querySelectorAll(".friend")) {
      const f = (m.friends || {})[row.dataset.id], name = (f && f.name) || row.dataset.name;
      row.dataset.name = name;
      row.classList.toggle("live", !!f);
      row.firstElementChild.textContent = `Play with ${name}` + (f ? `, who ${doing[f.where] || "is here"}` : "");
    }
    if ($("error").textContent === gone) problem("");
    drawUpdate(m.version, m.update);
  } catch {
    if (Date.now() - updating < 60000) $("updatetext").textContent = "Starting the new version…";
    else problem(gone);
  }
  setTimeout(look, 1500);
}

async function start() {
  try {
    const me = await (await fetch(`/${token}/me`)).json();
    $("name").value ||= sessionStorage.getItem("name") || me.name;
    sessionStorage.removeItem("name");
    $("friends").replaceChildren(...me.friends.map(friendRow));
    $("sharing").checked = me.sharing;
    known = me.friends.length;
    label();
  } catch {
    problem(gone);
  }
  if (!$("name").value) $("name").focus();
}

$("updatego").addEventListener("click", async () => {
  problem("");
  try {
    const m = await post("update");
    if (m.error) problem(m.error);
    else $("updatego").hidden = true;
  } catch {
    problem(gone);
  }
});
$("sharing").addEventListener("change", (e) => post("sharing", { on: e.target.checked ? "1" : "0" }));
$("host").addEventListener("click", () => go("host"));
$("solo").addEventListener("click", () => go("solo"));
$("ask").addEventListener("submit", (e) => { e.preventDefault(); go("ask", { friend: $("friend").value }); });
$("join").addEventListener("submit", (e) => {
  e.preventDefault();
  // A player's own link has their name at the end.
  const m = /\/polymath\/#[A-Z2-7]{26}\/([^/#]+)$/.exec($("link").value.trim());
  try { if (m && !$("name").value.trim()) $("name").value = decodeURIComponent(m[1]); } catch { /* damaged */ }
  go("join", { link: $("link").value });
});
$("mine").addEventListener("submit", async (e) => {
  e.preventDefault();
  problem("");
  $("mined").textContent = "";
  try {
    const m = await post("mine", { name: $("name").value, link: $("minelink").value });
    if (m.error) problem(m.error);
    else $("mined").textContent = "Done. Your friends now find you here as well.";
  } catch {
    problem(gone);
  }
});
addEventListener("pageshow", (e) => { if (e.persisted) location.reload(); });
start().then(look);
