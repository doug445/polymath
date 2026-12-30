"use strict";
// Wire connects a guest's page to the host through public message services.
// See relay.go and guests.go, which are the host's side of the same thing.
const wire = (() => {
  // The same list is in relay.go. The page also looks for newer ones.
  const relays = [
    { url: "wss://broker.emqx.io:8084/mqtt" },
    { url: "wss://broker.hivemq.com:8884/mqtt" },
    { url: "wss://public:public@public.cloud.shiftr.io/mqtt" },
  ];
  const moreRelays = "https://doug445.github.io/polymath/relays.json";
  const maxRelays = 6;

  const enc = new TextEncoder(), dec = new TextDecoder();
  const bytes = (s) => typeof s === "string" ? enc.encode(s) : s;
  const hex = (b) => Array.from(b, (x) => x.toString(16).padStart(2, "0")).join("");
  const random = (n) => hex(crypto.getRandomValues(new Uint8Array(n)));
  const base64 = (b) => btoa(String.fromCharCode(...b));

  async function derive(code, use) {
    const key = await crypto.subtle.importKey("raw", bytes(code), "HKDF", false, ["deriveBits"]);
    return new Uint8Array(await crypto.subtle.deriveBits(
      { name: "HKDF", hash: "SHA-256", salt: new Uint8Array(), info: bytes("polymath " + use) }, key, 256));
  }
  const place = async (code, use) => "polymath/" + hex((await derive(code, "topic " + use)).slice(0, 20));
  const newKey = (secret) => crypto.subtle.importKey("raw", secret, "AES-GCM", false, ["encrypt", "decrypt"]);

  async function seal(key, topic, v) {
    const iv = crypto.getRandomValues(new Uint8Array(12));
    const b = await crypto.subtle.encrypt({ name: "AES-GCM", iv, additionalData: bytes(topic) }, key, bytes(JSON.stringify(v)));
    return concat(iv, new Uint8Array(b));
  }
  // open returns null for whatever is not meant for us.
  async function open(key, topic, b) {
    try {
      return JSON.parse(dec.decode(await crypto.subtle.decrypt(
        { name: "AES-GCM", iv: b.slice(0, 12), additionalData: bytes(topic) }, key, b.slice(12))));
    } catch {
      return null;
    }
  }

  function concat(...parts) {
    const out = new Uint8Array(parts.reduce((n, p) => n + p.length, 0));
    let at = 0;
    for (const p of parts) { out.set(p, at); at += p.length; }
    return out;
  }

  // ---- the services, with just enough MQTT 3.1.1 ----

  const text = (s) => { const b = bytes(s); return concat([b.length >> 8, b.length & 255], b); };
  function packet(kind, ...parts) {
    const body = concat(...parts), head = [kind];
    let n = body.length;
    do { const d = n % 128; n = Math.floor(n / 128); head.push(n ? d | 128 : d); } while (n);
    return concat(head, body);
  }

  const links = [], topics = new Map(); // what to do with a message, by topic
  const seen = new Set(); // each message arrives once from each service

  function add(list) {
    for (const r of list) {
      if (links.length < maxRelays && /^wss?:\/\//.test(r.url) && !links.some((l) => l.url === r.url)) links.push(new Link(r.url));
    }
  }

  class Link {
    constructor(url) {
      this.url = url;
      this.wait = 1000;
      this.up = false;
      this.open();
    }

    open() {
      clearTimeout(this.timer);
      const u = new URL(this.url), user = decodeURIComponent(u.username), pass = decodeURIComponent(u.password);
      u.username = u.password = "";
      this.heard = Date.now();
      this.rest = new Uint8Array();
      let ws;
      try { ws = this.ws = new WebSocket(u.href, ["mqtt"]); } catch { return this.lost(null); }
      ws.binaryType = "arraybuffer";
      ws.onopen = () => ws.send(packet(0x10, text("MQTT"), [4, user ? 0xC2 : 2, 0, 60], text("pm" + random(9)), ...(user ? [text(user), text(pass)] : [])));
      ws.onmessage = (e) => { if (ws === this.ws) this.read(new Uint8Array(e.data)); };
      ws.onclose = ws.onerror = () => this.lost(ws);
    }

    lost(ws) {
      if (ws && ws !== this.ws) return;
      this.ws = null;
      this.up = false;
      if (ws) try { ws.close(); } catch { /* it never opened */ }
      this.timer = setTimeout(() => this.open(), this.wait);
      this.wait = Math.min(this.wait * 2, 15000);
    }

    read(b) {
      this.heard = Date.now();
      b = this.rest.length ? concat(this.rest, b) : b;
      for (;;) {
        let n = 0, at = 1, m = 1, d = 128;
        while (d & 128) {
          if (at >= b.length) { this.rest = b; return; }
          d = b[at++];
          n += (d & 127) * m;
          m *= 128;
        }
        if (b.length < at + n) { this.rest = b; return; }
        const kind = b[0] >> 4, body = b.slice(at, at + n);
        b = b.slice(at + n);
        if (kind === 2) {
          if (body[1]) return this.lost(this.ws);
          this.up = true;
          this.wait = 1000;
          for (const t of topics.keys()) this.listen(t);
          for (const f of ready) f();
        } else if (kind === 3) {
          const end = 2 + (body[0] << 8) + body[1];
          hear(dec.decode(body.slice(2, end)), body.slice(end));
        }
      }
    }

    listen(t) { this.send(packet(0x82, [0, 1], text(t), [0])); }
    send(p) { if (this.up && this.ws && this.ws.readyState === 1) this.ws.send(p); }

    // check notices a connection that died without saying so, as after sleep.
    check(quick) {
      if (this.ws && Date.now() - this.heard > 50000) this.lost(this.ws);
      else if (this.up) this.send(new Uint8Array([0xC0, 0]));
      if (quick && !this.ws) { this.wait = 1000; this.open(); }
    }
  }

  const ready = new Set(); // called when one more service is there
  const online = () => links.some((l) => l.up);
  const publish = (topic, b) => { const p = packet(0x30, text(topic), b); for (const l of links) l.send(p); };

  function hear(topic, b) {
    const f = topics.get(topic), nonce = hex(b.slice(0, 12));
    if (!f || seen.has(nonce)) return;
    seen.add(nonce);
    if (seen.size > 3000) seen.delete(seen.values().next().value);
    f(b);
  }

  function listen(topic, f) {
    const news = !topics.has(topic);
    topics.set(topic, f);
    if (news) for (const l of links) if (l.up) l.listen(topic);
  }

  let begun = false;
  function begin() {
    if (begun) return;
    begun = true;
    add(relays);
    fetch(moreRelays).then((r) => r.ok ? r.json() : []).then(add).catch(() => {});
    setInterval(() => links.forEach((l) => l.check(false)), 20000);
    const again = () => { if (!document.hidden) links.forEach((l) => l.check(true)); };
    if (typeof document !== "undefined") {
      addEventListener("online", again);
      document.addEventListener("visibilitychange", again);
      addEventListener("pageshow", (e) => { if (e.persisted) location.reload(); });
    }
  }

  // ---- a guest's connection ----

  const page = random(16);

  // connect returns something that behaves like a WebSocket to the host. While
  // nobody hosts, it calls onwait now and then, and keeps trying.
  function connect(code, who) {
    begin();
    const k = random(8), s = { readyState: 1, onmessage() {}, onclose() {}, onwait() {} };
    let up, down, key, bye, epoch = "", got = 0, heard = 0, sent = 0, count = 0, acts = [], began = Date.now(), waited = 0;

    async function flush() {
      if (!key || s.readyState !== 1) return;
      sent = Date.now();
      publish(up, await seal(key, up, { s: page, k, e: epoch, g: got, a: acts, ...who }));
    }

    function end(code) {
      if (s.readyState !== 1) return;
      s.readyState = 3;
      clearInterval(timer);
      ready.delete(flush);
      if (typeof removeEventListener === "function") removeEventListener("pagehide", leave);
      s.onclose({ code });
    }

    async function read(b) {
      const m = await open(key, down, b);
      if (!m || m.k !== k || s.readyState !== 1 || (epoch && m.e !== epoch)) return;
      epoch = m.e;
      heard = Date.now();
      acts = acts.filter((a) => a.n > m.a);
      if (m.c) return end(m.c);
      const fresh = m.v && m.n > got;
      if (fresh) got = m.n;
      // Always in reply to a message: timers are slow in a tab in the background.
      if (fresh || Date.now() - sent > 1000) flush();
      if (fresh) s.onmessage({ data: m.v });
    }

    const leave = () => { if (bye) publish(up, bye); };
    s.send = (t) => { acts.push({ n: ++count, a: JSON.parse(t) }); flush(); };
    s.close = () => { leave(); end(1000); };

    const timer = setInterval(() => {
      const now = Date.now();
      if (!epoch) {
        if (now - sent > (now - began < 90000 ? 1500 : 4000)) flush();
        if (now - waited > 1000) { waited = now; s.onwait(online(), now - began); }
      } else if (now - heard > 12000) {
        end(1006);
      } else if (now - sent > (acts.length ? 700 : 5000)) {
        flush();
      }
    }, 300);

    (async () => {
      up = await place(code, "host");
      down = await place(code, "guest " + page);
      const k1 = await newKey(await derive(code, "wire"));
      bye = await seal(k1, up, { s: page, k, bye: true });
      if (s.readyState !== 1) return;
      listen(down, read);
      key = k1;
      ready.add(flush);
      if (typeof addEventListener === "function") addEventListener("pagehide", leave);
      flush();
    })();
    return s;
  }

  // ---- asking a host without having a link ----

  // ask leaves a request under the host's player name until the host answers.
  // told gets the number that both see. The promise gives { code, name };
  // the code is "" when the host said no.
  async function ask(host, from, told, signal) {
    begin();
    const secret = "name " + host.trim().split(/\s+/).join(" ").toLowerCase();
    const to = await place(secret, "ask"), key = await newKey(await derive(secret, "wire"));
    const mine = await crypto.subtle.generateKey({ name: "ECDH", namedCurve: "P-256" }, false, ["deriveBits"]);
    const pub = new Uint8Array(await crypto.subtle.exportKey("raw", mine.publicKey));
    const back = await place(pub, "answer");
    const h = new Uint8Array(await crypto.subtle.digest("SHA-256", concat(bytes("polymath number "), pub)));
    told(String((h[0] << 8 | h[1]) % 90 + 10));
    const wish = async (stop) => publish(to, await seal(key, to, { from, pub: base64(pub), stop }));
    return new Promise((yes, no) => {
      const timer = setInterval(() => wish(false), 2000);
      const now = () => wish(false);
      const end = () => { clearInterval(timer); ready.delete(now); topics.delete(back); };
      ready.add(now);
      listen(back, async (b) => {
        try {
          const theirs = await crypto.subtle.importKey("raw", b.slice(-65), { name: "ECDH", namedCurve: "P-256" }, false, []);
          const shared = new Uint8Array(await crypto.subtle.deriveBits({ name: "ECDH", public: theirs }, mine.privateKey, 256));
          const a = await open(await newKey(await derive(shared, "admission")), back, b.slice(0, -65));
          if (a) { end(); wish(true); yes(a); }
        } catch { /* not from the host */ }
      });
      if (signal) signal.addEventListener("abort", () => { end(); wish(true); no(new DOMException("stopped", "AbortError")); });
      now();
    });
  }

  return { connect, ask, online, relays, add };
})();
if (typeof module !== "undefined") module.exports = wire; // for the test
