"use strict";
const token = location.hash.slice(1);
const $ = (id) => document.getElementById(id);

async function go(what, body) {
  const name = $("name").value.trim();
  if (!name) {
    $("error").textContent = "Enter your name first.";
    $("name").focus();
    return;
  }
  $("error").textContent = "";
  try {
    const r = await fetch(`/${token}/${what}`, { method: "POST", body });
    const m = await r.json();
    if (m.error) throw new Error(m.error);
    location.href = m.url + "#name=" + encodeURIComponent(name);
  } catch (e) {
    $("error").textContent = e instanceof TypeError || e instanceof SyntaxError
      ? "Polymath is no longer running. Start it again." : e.message;
  }
}

$("host").addEventListener("click", () => go("host"));
$("join").addEventListener("submit", (e) => {
  e.preventDefault();
  go("join", new URLSearchParams({ link: $("link").value }));
});
$("name").focus();
