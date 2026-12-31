// A permanent link opens this page, with the code after the #, so browsers do
// not send it to the site that serves the page. It goes on to the game in
// play/, which waits there for the host. Without a code, this is the website.
"use strict";
const $ = (id) => document.getElementById(id);
addEventListener("hashchange", () => location.reload());

const play = (more) => "play/#" + new URLSearchParams(more);

if (location.hash.length > 1) {
  document.documentElement.className = "game";
  // A player's own link is the host's code, a slash, and the player's name.
  const [code, given] = location.hash.slice(1).split("/");
  let name = "";
  try { name = decodeURIComponent(given || "").trim().slice(0, 18); } catch { /* damaged: they are asked */ }
  if (/^[A-Z2-7]{26}$/.test(code)) location.replace(play(name ? { code, name, own: 1 } : { code }));
  else $("about").textContent = "This link is incomplete. Ask your friend to copy it again.";
}

$("name").value = localStorage.getItem("name") || "";
let gate = null;
$("ask").addEventListener("submit", async (e) => {
  e.preventDefault();
  const name = $("name").value.trim(), friend = $("friend").value.trim();
  if (!name || !friend) return $(name ? "friend" : "name").focus();
  localStorage.setItem("name", name);
  if (gate) gate.abort();
  const mine = gate = new AbortController();
  $("status").hidden = false;
  try {
    const a = await wire.ask(friend, name, (number) => {
      $("status").textContent = `Asking ${friend}. They need to have Polymath open, and see your request with the number ${number}. Is “${friend}” exactly the name at the top of their Polymath?`;
    }, mine.signal);
    if (mine.signal.aborted) return;
    if (a.code) location.href = play({ code: a.code, name, host: a.name });
    else $("status").textContent = `${friend} said no.`;
  } catch {
    if (!mine.signal.aborted) $("status").textContent = "That did not work. Try again.";
  }
});
