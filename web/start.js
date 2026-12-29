"use strict";
const token = location.hash.slice(1);
const $ = (id) => document.getElementById(id);
const gone = "Polymath is no longer running. Start it again.";
let asking = null; // the request under way
let known = 0; // how many friends are saved

// show opens the part of the page that belongs to the chosen button.
function show(what) {
  document.querySelector(`[name=what][value=${what}]`).checked = true;
  $("friends").hidden = what !== "saved" || !known;
  $("nobody").hidden = what !== "saved" || known > 0;
  $("join").hidden = what !== "new" && $("nobody").hidden;
  $("host").hidden = $("moved").hidden = what !== "host";
  $("solo").hidden = what !== "solo";
}

// go sends one action to the program and opens the game it answers with.
async function go(what, more = {}, wait = "") {
  const name = $("name").value.trim();
  if (!name) {
    $("error").textContent = "Enter your name first.";
    $("name").focus();
    return;
  }
  if (asking) asking.abort();
  const mine = asking = new AbortController();
  $("error").textContent = "";
  $("waiting").hidden = !wait;
  $("waiting").firstElementChild.textContent = wait;
  try {
    const r = await fetch(`/${token}/${what}`, { method: "POST", body: new URLSearchParams({ name, ...more }), signal: mine.signal });
    const m = await r.json();
    if (m.error) throw new Error(m.error);
    // A player's own link says who they are, even if they still sit at the table from another computer.
    location.href = m.url + "#" + new URLSearchParams({ name, ...(more.link && linkName(more.link) ? { own: 1 } : {}) });
  } catch (e) {
    if (mine.signal.aborted) return;
    $("waiting").hidden = true;
    $("error").textContent = e instanceof TypeError || e instanceof SyntaxError ? gone : e.message;
  }
}

// linkName is the player's name at the end of their own link, or "".
function linkName(link) {
  const m = /\/polymath\/#[A-Z2-7]{26}\/([^/#]+)$/.exec(link.trim());
  try { return m ? decodeURIComponent(m[1]) : ""; } catch { return ""; }
}

function friendRow(f) {
  const who = f.name || "your friend";
  const row = document.createElement("div"), join = document.createElement("button"), forget = document.createElement("button");
  row.className = "friend";
  join.className = "primary";
  join.textContent = `Join ${who}`;
  join.addEventListener("click", () => go("find", { friend: f.id }, `Looking for the game. If ${who} is not hosting yet, this waits.`));
  forget.textContent = "Forget";
  forget.title = `Remove ${who} from this list`;
  forget.addEventListener("click", async () => {
    await fetch(`/${token}/forget`, { method: "POST", body: new URLSearchParams({ friend: f.id }) });
    row.remove();
    known--;
    show("saved");
  });
  row.append(join, forget);
  return row;
}

async function start() {
  try {
    const me = await (await fetch(`/${token}/me`)).json();
    $("name").value ||= me.name;
    $("friends").replaceChildren(...me.friends.map(friendRow));
    $("sharing").checked = me.sharing;
    known = me.friends.length;
    if (known) $("who").textContent = `Join ${me.friends.map((f) => f.name || "your friend").join(", ")} again, without a new link`;
    show(known ? "saved" : "new"); // whoever joined last time probably wants to again
  } catch {
    $("error").textContent = gone;
  }
  if (!$("name").value) $("name").focus();
}

for (const e of document.querySelectorAll("[name=what]")) e.addEventListener("change", () => show(e.value));
$("sharing").addEventListener("change", (e) => fetch(`/${token}/sharing`, { method: "POST", body: new URLSearchParams({ on: e.target.checked ? "1" : "0" }) }));
$("host").addEventListener("click", () => go("host"));
$("solo").addEventListener("click", () => go("solo"));
$("join").addEventListener("submit", (e) => {
  e.preventDefault();
  go("join", { link: $("link").value }, "Looking for the game. If your friend is not hosting yet, this waits.");
});
for (const id of ["link", "minelink"]) $(id).addEventListener("input", (e) => {
  const name = linkName(e.target.value);
  if (name) $("name").value = name;
});
$("mine").addEventListener("submit", async (e) => {
  e.preventDefault();
  $("error").textContent = $("mined").textContent = "";
  try {
    const r = await fetch(`/${token}/mine`, { method: "POST", body: new URLSearchParams({ name: $("name").value, link: $("minelink").value }) });
    const m = await r.json();
    if (m.error) $("error").textContent = m.error;
    else $("mined").textContent = "Done. Your friends' links now find you here as well.";
  } catch {
    $("error").textContent = gone;
  }
});
$("stop").addEventListener("click", () => { asking.abort(); $("waiting").hidden = true; });
show("new");
start();
