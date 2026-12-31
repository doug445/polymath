"use strict";
// The effects are synthesized the way 1980s arcade boards did it: pulse waves,
// a triangle for the bass, noise, and pitches that jump in steps. The music is
// a set of public domain chiptunes in music/; see the README for who made them.
const sound = (() => {
  let ctx = null, effects = null, music = null; // the two volume controls
  let quiet = false, noMusic = false;
  const FRAME = 1 / 60; // the old machines changed a note once per screen
  const LOUD = 0.45; // the music, when nothing else is going on
  const waves = {};
  let noise = null;

  function setUp() {
    ctx = new AudioContext();
    effects = ctx.createGain();
    music = ctx.createGain();
    effects.connect(ctx.destination);
    music.connect(ctx.destination);
    // The number is the share of the time that the pulse is high: thin to full.
    for (const duty of [0.125, 0.25, 0.5]) {
      const re = new Float32Array(48), im = new Float32Array(48);
      for (let n = 1; n < 48; n++) re[n] = 2 / (n * Math.PI) * Math.sin(n * Math.PI * duty);
      waves[duty] = ctx.createPeriodicWave(re, im);
    }
    noise = ctx.createBuffer(1, ctx.sampleRate, ctx.sampleRate);
    const d = noise.getChannelData(0);
    for (let i = 0, v = 0; i < d.length; i++) {
      if (i % 4 === 0) v = Math.random() < 0.5 ? -1 : 1;
      d[i] = v;
    }
    levels();
  }

  function levels() {
    if (!ctx) return;
    effects.gain.value = quiet ? 0 : 0.5;
    music.gain.cancelScheduledValues(ctx.currentTime);
    music.gain.value = noMusic ? 0 : LOUD;
  }

  // Browsers keep audio off until the first click or key press on the page. Our
  // own window does not, so there it starts by itself.
  function wake() {
    if (!ctx) setUp();
    if (ctx.state === "suspended") ctx.resume();
  }
  for (const e of ["pointerdown", "keydown"]) document.addEventListener(e, wake, true);

  const hz = (p) => 440 * 2 ** ((p - 69) / 12);

  // tone plays MIDI pitches one after the other on one voice, step seconds each.
  // slide bends the last one by so many half tones; vib makes it wobble; fade
  // lets it die away instead of stopping dead. hold is the length of the last.
  function tone(when, pitches, step, { wave = 0.5, vol = 0.2, hold = step, slide = 0, vib = 0, fade = false } = {}) {
    const t = ctx.currentTime + 0.02 + when, last = t + (pitches.length - 1) * step, end = last + hold;
    const o = ctx.createOscillator(), g = ctx.createGain();
    if (waves[wave]) {
      o.setPeriodicWave(waves[wave]);
      vol *= 2.2; // the browser makes these quieter than its own waves
    } else {
      o.type = wave;
    }
    pitches.forEach((p, i) => o.frequency.setValueAtTime(hz(p), t + i * step));
    if (slide || vib) {
      const p = pitches[pitches.length - 1];
      for (let s = 0; s < hold; s += FRAME) {
        o.frequency.setValueAtTime(hz(p + slide * s / hold + vib * Math.sin(s * 44)), last + s);
      }
    }
    g.gain.setValueAtTime(vol, t);
    if (fade) {
      g.gain.setValueAtTime(vol, last);
      g.gain.linearRampToValueAtTime(0, end);
    } else {
      g.gain.setValueAtTime(vol, end - 0.008);
      g.gain.linearRampToValueAtTime(0, end);
    }
    o.connect(g).connect(effects);
    o.start(t);
    o.stop(end + 0.02);
  }

  // hiss is the noise channel: from bright to dull as rate goes from 1 to 0.
  function hiss(when, len, vol, from, to = from) {
    const t = ctx.currentTime + 0.02 + when;
    const s = ctx.createBufferSource(), g = ctx.createGain();
    s.buffer = noise;
    s.loop = true;
    for (let at = 0; at < len; at += FRAME * 2) s.playbackRate.setValueAtTime(from + (to - from) * at / len, t + at);
    g.gain.setValueAtTime(vol, t);
    g.gain.linearRampToValueAtTime(0, t + len);
    s.connect(g).connect(effects);
    s.start(t);
    s.stop(t + len);
  }

  // tune plays "pitch length" pairs in beats; a pitch of 0 is a rest.
  function tune(when, beat, notes, opt) {
    let t = when;
    for (const [p, n] of notes) {
      if (p) tone(t, [p], n * beat * 0.88, opt);
      t += n * beat;
    }
  }
  const drums = (when, beat, hits) => [...hits].forEach((h, i) => {
    if (h === "x") hiss(when + i * beat, 0.09, 0.16, 0.9, 0.5); // snare
    if (h === "o") tone(when + i * beat, [45], 0.1, { wave: "triangle", vol: 0.5, slide: -20 }); // kick
  });

  // duck turns the music down while a jingle plays.
  function duck(len) {
    if (noMusic) return;
    const t = ctx.currentTime;
    music.gain.cancelScheduledValues(t);
    music.gain.setValueAtTime(0.08, t);
    music.gain.setValueAtTime(0.08, t + len);
    music.gain.linearRampToValueAtTime(LOUD, t + len + 1.2);
  }

  const sounds = {
    // A coin drops into the machine.
    joined: () => { hiss(0, 0.04, 0.12, 1); tone(0.05, [79, 86], 0.06, { wave: 0.25 }); tone(0.17, [91], 0.55, { wave: 0.25, fade: true }); },
    // Ready, player one: a short march.
    start: () => {
      duck(1.7);
      tune(0, 0.1, [[60, 1], [60, 1], [67, 2], [64, 1], [67, 1], [72, 2], [71, 1], [72, 1], [76, 4]], { wave: 0.25, vol: 0.2 });
      tune(0, 0.1, [[36, 2], [43, 2], [36, 2], [43, 2], [31, 2], [36, 4]], { wave: "triangle", vol: 0.4 });
      drums(0, 0.1, "o.x.o.xxo.x");
    },
    // Your turn: a swoop upward and two calls.
    yourPick: () => { tone(0, [55], 0.28, { wave: 0.125, slide: 24, vol: 0.18 }); tone(0.32, [86], 0.06, { vol: 0.16 }); tone(0.44, [86], 0.06, { vol: 0.16 }); },
    // Their turn: two low knocks.
    theirPick: () => tone(0, [48, 43], 0.12, { wave: "triangle", vol: 0.5 }),
    // A new question: red alert.
    question: () => tone(0, [69, 76, 69, 76, 69, 76], 0.065, { wave: 0.25, vol: 0.17 }),
    // Your shot is fired.
    lock: () => tone(0, [93], 0.17, { wave: 0.25, vol: 0.2, slide: -40 }),
    // The other player is done: two high pips.
    theyLocked: () => { tone(0, [98], 0.035, { wave: 0.125, vol: 0.13 }); tone(0.08, [98], 0.035, { wave: 0.125, vol: 0.13 }); },
    // Stars trickle down, and the money is gone.
    tip: () => { tone(0, [98, 91, 95, 88, 91, 84, 88, 79, 84, 76], 0.035, { wave: 0.125, vol: 0.15 }); tone(0.38, [38], 0.16, { wave: "triangle", vol: 0.5, slide: -7 }); },
    // The invaders come closer, one step a second.
    tick: (left) => tone(0, [[38, 39, 41, 43][left % 4]], 0.11, { wave: 0.5, vol: 0.18 }),
    // Points: a quick climb.
    right: () => tone(0, [72, 76, 79, 84, 88, 91, 96], 0.04, { wave: 0.5, vol: 0.17, hold: 0.22, fade: true }),
    // Your ship blows up.
    wrong: () => { hiss(0, 0.75, 0.34, 0.6, 0.04); tone(0, [58], 0.5, { wave: 0.5, vol: 0.16, slide: -30 }); },
    // Out of time: a falling siren, three times, then a buzz.
    timeUp: () => { for (let i = 0; i < 3; i++) tone(i * 0.2, [79 - 4 * i], 0.18, { wave: 0.25, vol: 0.18, slide: -12 }); tone(0.62, [34, 35, 34, 35, 34, 35, 34, 35], 0.04, { wave: 0.125, vol: 0.3 }); },
    // Power-up: the same climb, each time a step higher.
    wedge: () => { [0, 3, 6].forEach((up, i) => tone(i * 0.17, [60, 64, 67, 72].map((p) => p + up), 0.04, { wave: 0.25, vol: 0.18 })); tone(0.51, [81, 93, 81, 93, 81, 93], 0.05, { wave: 0.25, vol: 0.16, hold: 0.3, fade: true }); },
    // Jackpot: all eight wedges.
    wheel: () => {
      duck(2.6);
      [[60, 64, 67, 72], [65, 69, 72, 77], [67, 71, 74, 79], [72, 76, 79, 84]].forEach((c, i) => {
        tone(i * 0.36, [...c, ...c.map((p) => p + 12)], 0.045, { wave: 0.125, vol: 0.17 });
        tone(i * 0.36, [c[0] - 24], 0.32, { wave: "triangle", vol: 0.45 });
      });
      drums(0, 0.09, "o.xxo.xxo.xxo.xx");
      tone(1.44, [96, 91, 88, 91, 96, 91, 88, 91, 96, 91, 88, 91, 100], 0.05, { wave: 0.25, vol: 0.16, hold: 0.5, fade: true });
    },
    // The game-over phrase comes first, then the result.
    win: () => {
      gameOver();
      duck(4.2);
      tune(1.1, 0.11, [[67, 1], [72, 1], [76, 1], [79, 3], [76, 1], [79, 5], [77, 1], [77, 1], [77, 1], [81, 3], [79, 1], [84, 6]], { wave: 0.25, vol: 0.19 });
      tune(1.1, 0.11, [[64, 1], [67, 1], [72, 1], [76, 3], [72, 1], [76, 5], [72, 1], [72, 1], [72, 1], [77, 3], [74, 1], [79, 6]], { wave: 0.5, vol: 0.09 });
      tune(1.1, 0.11, [[0, 3], [36, 2], [43, 2], [36, 2], [43, 2], [0, 1], [41, 3], [43, 4], [36, 6]], { wave: "triangle", vol: 0.45 });
      drums(1.43, 0.11, "o.x.o.x.o.xxo.x.o.xxo");
    },
    // Alone, and no record this time.
    soloOver: () => { gameOver(); duck(1.6); tone(1.05, [60, 67, 72], 0.12, { wave: 0.25, vol: 0.18, hold: 0.4, fade: true }); },
    lose: () => {
      gameOver();
      duck(3.2);
      [70, 67, 64, 61].forEach((p, i) => tone(1.1 + i * 0.3, [p], 0.27, { wave: 0.5, vol: 0.19, slide: -5, vib: 0.7 }));
      tone(2.3, [48], 0.7, { wave: 0.5, vol: 0.2, slide: -24 });
      hiss(2.95, 0.12, 0.25, 0.12);
    },
    tie: () => {
      gameOver();
      duck(3);
      tune(1.1, 0.12, [[72, 1], [74, 1], [76, 2]], { wave: 0.125, vol: 0.2 });
      tune(1.7, 0.12, [[60, 1], [62, 1], [64, 2]], { wave: 0.5, vol: 0.2 });
      tone(2.3, [76, 64, 76, 64, 76, 64, 76, 64, 70], 0.07, { wave: 0.25, vol: 0.18, hold: 0.45, fade: true });
    },
  };
  function gameOver() {
    tune(0, 0.13, [[76, 1], [72, 1], [69, 1], [65, 1], [64, 3]], { wave: 0.5, vol: 0.18 });
    tune(0, 0.13, [[45, 2], [41, 2], [40, 3]], { wave: "triangle", vol: 0.45 });
  }

  // ---- music ----

  const tracks = {
    upbeat: [["upbeat-1", "Stage 1", "Juhani Junkala"], ["upbeat-2", "Stage 2", "Juhani Junkala"], ["upbeat-3", "Shanty", "Skrjablin"],
      ["upbeat-4", "Rondo alla Turca", "Wolfgang Amadeus Mozart"], ["upbeat-5", "Bourrée in E minor", "Johann Sebastian Bach"]],
    slow: [["slow-1", "Epics", "Skrjablin"], ["slow-2", "Slow Chiptune Theme", "nihilocrat"], ["slow-3", "Freddie the Spider Swamp Theme", "Skrjablin"],
      ["slow-4", "Für Elise", "Ludwig van Beethoven"]],
    fast: [["fast-1", "Level 1", "Juhani Junkala"], ["fast-2", "Level 3", "Juhani Junkala"], ["fast-3", "Uptempo Chiptune", "Skrjablin"],
      ["fast-4", "In the Hall of the Mountain King", "Edvard Grieg"], ["fast-5", "Fifth Symphony", "Ludwig van Beethoven"]],
    sober: [["sober-1", "Slow Melancholic Theme", "Skrjablin"], ["sober-2", "Forgotten Path", "johndekale"], ["sober-3", "Truth", "HydroGene"],
      ["sober-4", "Toccata in D minor", "Johann Sebastian Bach"]],
  };
  const moods = Object.keys(tracks);
  const shuffled = (a) => a.map((v) => [Math.random(), v]).sort((x, y) => x[0] - y[0]).map((x) => x[1]);
  let queue = [], player = null, now = null, plays = 0, failed = 0, wanted = false;

  // The queue goes through every track once, with a new mood each time.
  function fill() {
    const deck = moods.map((m) => shuffled(tracks[m]));
    while (deck.some((d) => d.length)) for (const d of deck) if (d.length) queue.push(d.pop());
  }

  function nextTrack() {
    if (!queue.length) fill();
    now = queue.shift();
    plays = 0;
    player.src = `music/${now[0]}.ogg`;
    player.play().catch(() => {}); // "error" below hears about real trouble
    api.onTrack();
  }

  function playMusic() {
    if (!wanted || !ctx || ctx.state !== "running") return;
    if (noMusic) {
      if (player) player.pause();
      return;
    }
    if (player) {
      player.play().catch(() => {});
      return;
    }
    player = new Audio();
    ctx.createMediaElementSource(player).connect(music);
    player.addEventListener("playing", () => { failed = 0; });
    player.addEventListener("ended", () => {
      if (++plays < 2 && player.duration < 60) player.play().catch(() => {}); // short ones twice
      else setTimeout(nextTrack, 1200);
    });
    player.addEventListener("error", () => { if (++failed < 4) setTimeout(nextTrack, 3000); });
    nextTrack();
  }

  const api = {
    names: Object.keys(sounds),
    onTrack() {},
    play(name, arg) { if (ctx && ctx.state === "running" && !quiet) sounds[name](arg); },
    get quiet() { return quiet; },
    get noMusic() { return noMusic; },
    get track() { return now && !noMusic ? `${now[1]} by ${now[2]}` : ""; },
    set(q, n) {
      quiet = q;
      noMusic = n;
      levels();
      playMusic();
    },
    // begin lets the music start, now or as soon as the browser allows sound.
    begin() {
      if (wanted) return;
      wanted = true;
      if (!ctx) setUp();
      ctx.addEventListener("statechange", playMusic);
      playMusic();
    },
  };
  return api;
})();
