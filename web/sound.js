"use strict";
// Every sound is synthesized here, so there are no audio files to ship.
const sound = (() => {
  let ctx = null, out = null;
  let muted = localStorage.getItem("muted") === "1";

  // Browsers keep audio off until the first click or key press on the page.
  function wake() {
    if (!ctx) {
      ctx = new AudioContext();
      out = ctx.createGain();
      out.gain.value = muted ? 0 : 0.35;
      out.connect(ctx.destination);
    }
    if (ctx.state === "suspended") ctx.resume();
  }
  for (const e of ["pointerdown", "keydown"]) document.addEventListener(e, wake, true);

  // note plays one tone: when (s from now), MIDI pitch, length, options.
  function note(when, pitch, len, { type = "triangle", vol = 0.5, slide = 0 } = {}) {
    const t = ctx.currentTime + 0.02 + when;
    const hz = (p) => 440 * 2 ** ((p - 69) / 12);
    const o = ctx.createOscillator(), g = ctx.createGain();
    o.type = type;
    o.frequency.setValueAtTime(hz(pitch), t);
    if (slide) o.frequency.exponentialRampToValueAtTime(hz(pitch + slide), t + len);
    g.gain.setValueAtTime(0.0001, t);
    g.gain.exponentialRampToValueAtTime(vol, t + 0.012);
    g.gain.exponentialRampToValueAtTime(0.0001, t + len);
    o.connect(g).connect(out);
    o.start(t);
    o.stop(t + len + 0.05);
  }
  const chord = (when, pitches, len, opt) => pitches.forEach((p) => note(when, p, len, opt));
  const run = (pitches, step, len, opt) => pitches.forEach((p, i) => note(i * step, p, len, opt));

  const sounds = {
    joined: () => run([67, 72, 76], 0.09, 0.3),
    start: () => { run([60, 64, 67], 0.12, 0.25); chord(0.36, [72, 76, 79], 0.6, { vol: 0.3 }); },
    yourPick: () => run([76, 81], 0.11, 0.3),
    question: () => run([64, 71], 0.08, 0.22, { type: "sine" }),
    lock: () => note(0, 60, 0.09, { type: "square", vol: 0.16 }),
    theyLocked: () => note(0, 84, 0.07, { type: "sine", vol: 0.25 }),
    tip: () => { note(0, 86, 0.12, { type: "sine", vol: 0.35 }); note(0.1, 74, 0.3, { type: "sine", vol: 0.35, slide: -7 }); },
    tick: () => note(0, 91, 0.05, { type: "square", vol: 0.12 }),
    right: () => run([72, 76, 79, 84], 0.075, 0.32),
    wrong: () => { note(0, 51, 0.24, { type: "sawtooth", vol: 0.22 }); note(0.2, 45, 0.5, { type: "sawtooth", vol: 0.22, slide: -2 }); },
    timeUp: () => { for (let i = 0; i < 3; i++) note(i * 0.15, 58, 0.11, { type: "square", vol: 0.18 }); },
    wedge: () => { run([72, 76, 79, 84], 0.075, 0.32); note(0.34, 88, 0.4, { vol: 0.3 }); note(0.43, 91, 0.6, { vol: 0.3 }); },
    wheel: () => { run([60, 64, 67, 72, 76, 79, 84, 88], 0.07, 0.5); chord(0.6, [84, 88, 91, 96], 1.2, { vol: 0.22 }); },
    // The game-over sting comes first, then the result.
    win: () => {
      gameOver();
      [[67, 0], [67, 0.15], [67, 0.3], [72, 0.45], [67, 0.75], [72, 0.9]].forEach(([p, t]) => note(0.9 + t, p, 0.28, { type: "square", vol: 0.16 }));
      chord(1.8, [60, 72, 76, 79, 84], 1.6, { vol: 0.28 });
    },
    lose: () => {
      gameOver();
      [[67, 0], [66, 0.32], [65, 0.64]].forEach(([p, t]) => note(0.9 + t, p, 0.3, { type: "sawtooth", vol: 0.2 }));
      note(1.86, 64, 1.3, { type: "sawtooth", vol: 0.2, slide: -5 });
    },
    tie: () => {
      gameOver();
      [[72, 0], [67, 0.22], [72, 0.44], [67, 0.66]].forEach(([p, t]) => note(0.9 + t, p, 0.26));
      chord(1.8, [60, 67, 72], 1.2, { vol: 0.3 });
    },
  };
  function gameOver() {
    chord(0, [48, 60, 67], 0.35, { vol: 0.3 });
    chord(0.35, [43, 55, 62], 0.5, { vol: 0.3 });
  }

  return {
    names: Object.keys(sounds),
    play(name) { if (ctx && ctx.state === "running" && !muted) sounds[name](); },
    get muted() { return muted; },
    toggle() {
      muted = !muted;
      localStorage.setItem("muted", muted ? "1" : "0");
      if (out) out.gain.value = muted ? 0 : 0.35;
      return muted;
    },
  };
})();
