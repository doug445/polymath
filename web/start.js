"use strict";
const token = location.hash.slice(1);
const $ = (id) => document.getElementById(id);
const gone = "Polymath is no longer running. Start it again.";
let asking = null; // the request under way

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
    location.href = m.url + "#name=" + encodeURIComponent(name);
  } catch (e) {
    if (mine.signal.aborted) return;
    $("waiting").hidden = true;
    $("error").textContent = e instanceof TypeError || e instanceof SyntaxError ? gone : e.message;
  }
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
  });
  row.append(join, forget);
  return row;
}

async function start() {
  try {
    const me = await (await fetch(`/${token}/me`)).json();
    $("name").value ||= me.name;
    $("friends").replaceChildren(...me.friends.map(friendRow));
    // Whoever joined last time probably wants to do so again.
    if (me.friends.length) $("host").classList.remove("primary");
  } catch {
    $("error").textContent = gone;
  }
  if (!$("name").value) $("name").focus();
}

$("host").addEventListener("click", () => go("host"));
$("join").addEventListener("submit", (e) => {
  e.preventDefault();
  go("join", { link: $("link").value }, "Looking for the game. If your friend is not hosting yet, this waits.");
});
$("stop").addEventListener("click", () => { asking.abort(); $("waiting").hidden = true; });
start();
