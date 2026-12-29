// The permanent link opens this page, which is also the website. This finds the host's game of the moment
// the same way the program does; see friends.go. The code comes after the #,
// so browsers do not send it to the site that serves this page.
"use strict";
const relay = "https://ntfy.sh";
const $ = (id) => document.getElementById(id);
const bytes = (s) => new TextEncoder().encode(s);
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

async function derive(code, use) {
  const key = await crypto.subtle.importKey("raw", bytes(code), "HKDF", false, ["deriveBits"]);
  return new Uint8Array(await crypto.subtle.deriveBits(
    { name: "HKDF", hash: "SHA-256", salt: new Uint8Array(), info: bytes("polymath " + use) }, key, 256));
}

// lookup returns the newest address in the mailbox, or "" when there is none.
async function lookup(box, key) {
  const r = await fetch(`${relay}/${box}/json?poll=1&since=all`);
  if (!r.ok) throw new Error("the message service answered " + r.status);
  let base = "";
  for (const line of (await r.text()).split("\n")) {
    try {
      const m = JSON.parse(line);
      if (m.event !== "message") continue;
      const sealed = Uint8Array.from(atob(m.message), (c) => c.charCodeAt(0));
      const open = new TextDecoder().decode(await crypto.subtle.decrypt(
        { name: "AES-GCM", iv: sealed.slice(0, 12) }, key, sealed.slice(12)));
      if (/^https:\/\/([a-z0-9-]+\.){1,3}trycloudflare\.com$/.test(open)) base = open;
    } catch { /* not from the host */ }
  }
  return base;
}

// up tells whether the game at this address is still on.
async function up(base, code) {
  try {
    return (await fetch(base + "/hello?" + new URLSearchParams({ code }), { signal: AbortSignal.timeout(10000) })).ok;
  } catch {
    return false;
  }
}

async function find(code, name, own) {
  const box = Array.from((await derive(code, "mailbox")).slice(0, 20), (b) => b.toString(16).padStart(2, "0")).join("");
  const key = await crypto.subtle.importKey("raw", await derive(code, "key"), "AES-GCM", false, ["decrypt"]);
  for (let failed = 0; ; await sleep(8000)) {
    try {
      const base = await lookup(box, key);
      failed = 0;
      if (base && await up(base, code)) {
        location.replace(base + "/?" + new URLSearchParams({ code }) + "#" + new URLSearchParams(own ? { name, own: 1 } : { name }));
        return;
      }
      $("status").textContent = "Your friend is not hosting yet. Leave this page open and the game starts here when they do.";
    } catch {
      if (++failed > 3) $("status").textContent = "Cannot look up your friend's game right now. Still trying…";
    }
  }
}

function join(name, own) {
  if (!own) localStorage.setItem("name", name); // this browser may be somebody else's
  $("join").hidden = true;
  $("status").hidden = false;
  $("status").textContent = "Looking for the game…";
  find(code, name, own);
}

// A player's own link is the host's code, a slash, and the player's name.
const [code, given] = location.hash.slice(1).split("/");
let self = "";
try { self = decodeURIComponent(given || "").trim().slice(0, 18); } catch { /* damaged: ask */ }
const known = localStorage.getItem("name");
addEventListener("hashchange", () => location.reload());
$("join").addEventListener("submit", (e) => {
  e.preventDefault();
  const name = $("name").value.trim();
  if (name) join(name);
  else $("name").focus();
});
const visitor = location.hash.length < 2; // here for the website, not for a game
if (!visitor) document.documentElement.className = "game";
if (visitor) {
  // nobody to join
} else if (!/^[A-Z2-7]{26}$/.test(code)) {
  $("join").hidden = true;
  $("about").textContent = "This link is incomplete. Ask your friend to copy it again.";
} else if (self) {
  $("about").textContent = `This is ${self}'s own link. It works on any computer, so bookmark this page.`;
  join(self, true);
} else if (known) {
  join(known);
} else {
  $("name").focus();
}
