"use strict";
const $ = id => document.getElementById(id);
const form = $("form");

// ---------------------------------------------------------------- the converter, in its worker

let worker, waiting = new Map(), lastId = 0, onProgress = () => {};

function startWorker() {
  worker = new Worker("web/worker.js");
  worker.onmessage = ({ data }) => {
    if (data.progress !== undefined) return onProgress(data.progress);
    if (data.dead) return stopWorker("the converter ran out of memory or failed; try a shorter part");
    const w = waiting.get(data.id);
    waiting.delete(data.id);
    if (!w) return;
    if (data.error) w.reject(new Error(data.error));
    else w.resolve(data);
  };
  worker.onerror = e => {
    e.preventDefault();
    stopWorker("the converter could not be started");
  };
}

// stopWorker ends whatever is running. The next call gets a new worker with the same file.
function stopWorker(why) {
  worker.terminate();
  for (const w of waiting.values()) w.reject(new Error(why));
  waiting.clear();
  startWorker();
  if (file) call("open", { name: file.name }, file.bytes.slice()).catch(() => {});
}

function call(name, settings, bytes) {
  return new Promise((resolve, reject) => {
    const id = ++lastId;
    waiting.set(id, { resolve, reject });
    worker.postMessage({ id, name, settings, bytes }, bytes ? [bytes.buffer] : []);
  });
}

// ---------------------------------------------------------------- times, written as in Go

const UNITS = { ns: 1e-9, us: 1e-6, "µs": 1e-6, "μs": 1e-6, ms: 1e-3, s: 1, m: 60, h: 3600 };

function toSeconds(text) {
  text = text.trim();
  if (text === "0") return 0;
  let sum = 0, rest = text;
  do {
    const m = /^(\d+\.?\d*|\.\d+)(ns|us|µs|μs|ms|s|m|h)/.exec(rest);
    if (!m) return NaN;
    sum += m[1] * UNITS[m[2]];
    rest = rest.slice(m[0].length);
  } while (rest);
  return sum;
}

const toText = s => s < 10 ? Math.round(s * 1000) + "ms" : +s.toFixed(2) + "s";
const pretty = s => s < 60 ? +s.toFixed(s < 10 ? 2 : 0) + " s" : Math.floor(s / 60) + " min " + Math.round(s % 60) + " s";

// ---------------------------------------------------------------- the open file

let file = null;    // { name, bytes, kind, seconds, sound: {rate, samples} or null }
let made = null;    // the C64 version: { rate, samples }, and the part it was made of
let from = 0, to = 0;
let busy = false;

function say(text) {
  $("message").textContent = text ? text[0].toUpperCase() + text.slice(1) + (/[.!?]$/.test(text) ? "" : ".") : "";
  $("message").hidden = !text;
}

async function openFile(f) {
  if (!f || busy) return;
  stopPlaying();
  say("");
  setBusy(true, "Reading " + f.name);
  try {
    let bytes = new Uint8Array(await f.arrayBuffer()), r;
    try {
      r = await call("open", { name: f.name }, bytes.slice());
    } catch (e) { // perhaps the browser knows the format: m4a, opus, webm, ...
      bytes = await decodeByBrowser(bytes);
      if (!bytes) throw e;
      r = await call("open", { name: f.name }, bytes.slice());
    }
    const samples = r.result.kind === "sound" ? new Float32Array(r.bytes.buffer) : null;
    file = { name: f.name, bytes, ...r.result, sound: samples && { rate: r.result.rate, samples } };
    made = null;
    showFile();
  } catch (e) {
    say("Could not open " + f.name + ": " + e.message);
  }
  setBusy(false);
}

async function decodeByBrowser(bytes) {
  try {
    const b = await new OfflineAudioContext(1, 1, 44100).decodeAudioData(bytes.slice().buffer);
    const n = b.length, out = new DataView(new ArrayBuffer(44 + 4 * n));
    const text = (at, s) => [...s].forEach((c, i) => out.setUint8(at + i, c.charCodeAt(0)));
    text(0, "RIFF"); out.setUint32(4, 36 + 4 * n, true); text(8, "WAVEfmt ");
    out.setUint32(16, 16, true); out.setUint16(20, 3, true); out.setUint16(22, 1, true); // 32-bit float, mono
    out.setUint32(24, b.sampleRate, true); out.setUint32(28, 4 * b.sampleRate, true);
    out.setUint16(32, 4, true); out.setUint16(34, 32, true); text(36, "data"); out.setUint32(40, 4 * n, true);
    for (let c = 0; c < b.numberOfChannels; c++) {
      const x = b.getChannelData(c);
      for (let i = 0; i < n; i++) out.setFloat32(44 + 4 * i, out.getFloat32(44 + 4 * i, true) + x[i] / b.numberOfChannels, true);
    }
    return new Uint8Array(out.buffer);
  } catch {
    return null;
  }
}

function showFile() {
  const sound = file.kind === "sound";
  $("ask").hidden = true;
  $("source").hidden = form.hidden = false;
  $("result").hidden = true;
  $("part").hidden = !sound;
  $("contents").hidden = sound;
  $("contents-text").textContent = file.text;
  $("file-name").textContent = file.name;
  $("file-info").textContent = sound ? pretty(file.seconds) + " at " + file.rate + " Hz" : pretty(file.seconds) + (file.kind === "midi" ? ", MIDI" : ", module");
  form.name.value = file.name.replace(/\.[^.]*$/, "").slice(0, 30);
  for (const r of form.as) r.disabled = !sound && r.value !== "music";
  form.as.value = !sound || file.seconds > 20 ? "music" : "samples";
  for (const e of document.querySelectorAll("[data-recording]")) e.hidden = !sound;
  for (const e of document.querySelectorAll("[data-notes]")) e.hidden = sound;
  for (const e of document.querySelectorAll("[data-module]")) e.hidden = file.kind !== "module";
  $("music-text").textContent = sound
    ? "Finds the melody, the bass and the chords in the recording and gives them to the three voices. Takes about as long as the recording lasts. Expect to correct the notes: download them as MIDI."
    : "Fits all instruments into the three voices of the sound chip.";
  // these belong to one file, so every file starts with its own
  parts = {}; planned = null;
  $("rows").replaceChildren();
  form.loop.checked = !!file.loops;
  form.steady.checked = !!file.steady;
  form.grid.value = form.first.value = form.last.value = "";
  form.last.placeholder = file.positions || "";
  form.first.max = Math.max(0, file.positions - 1);
  form.last.max = Math.max(1, file.positions);
  $("tempos").textContent = file.tempos ? " instead of " + file.tempos + (file.tempos === 1 ? " change" : " changes") : "";
  select(0, file.seconds);
  showKind();
}

function select(a, b) {
  from = Math.max(0, Math.min(a, b));
  to = Math.min(file.seconds, Math.max(a, b));
  $("start").value = toText(from);
  $("end").value = to >= file.seconds ? toText(Math.ceil(to * 1000) / 1000) : toText(to);
  for (const e of [$("start"), $("end")]) e.setCustomValidity("");
  showHint();
  draw();
}

function readTimes() {
  const a = toSeconds($("start").value), b = toSeconds($("end").value);
  const wrong = "Write a time with its unit, such as 1400ms, 2.5s or 1m10s.";
  $("start").setCustomValidity(isNaN(a) ? wrong : a >= file.seconds ? "The recording ends before this time." : "");
  $("end").setCustomValidity(isNaN(b) ? wrong : b <= a ? "The end must be after the start." : "");
  if (!$("start").reportValidity() || !$("end").reportValidity()) return false;
  from = a;
  to = Math.min(b, file.seconds);
  showHint();
  draw();
  return true;
}

function showKind() {
  for (const d of form.querySelectorAll("[data-for]")) {
    d.hidden = d.dataset.for !== form.as.value;
    for (const e of d.querySelectorAll("input, select")) e.disabled = d.hidden;
  }
  showHint();
  makePlan();
}

function showHint() {
  const s = to - from, as = form.as.value;
  let t = "";
  if (as === "effect" && s > 2.5) t = "The chosen part lasts " + pretty(s) + ". A sound effect works best with less than two seconds: drag over the part you want on the screen above.";
  if (as === "samples" && s > 12) t = "The chosen part lasts " + pretty(s) + " and takes about " + Math.round(s * 1.4) + " to " + Math.round(s * 4) + " kB. A C64 has room for about 45.";
  $("hint").textContent = t;
  $("hint").hidden = !t;
}

// ---------------------------------------------------------------- the table of tracks

const ROLES = { "": "", lead: "Melody", gaps: "Melody in gaps", harmony: "Second melody", bass: "Bass", chords: "Chords", drums: "Drums", off: "Leave out" };
const PLAYS = { "": "all notes", lead: "melody", harmony: "second melody", bass: "bass", chords: "chords", drums: "drums" };
const DRUMS = { "": "", kick: "Kick", snare: "Snare", hat: "Hi-hat", tom: "Tom", crash: "Crash" };

let parts = {};     // what was changed in the table: { role, sound, drum, transpose, voice } by the key of the track
let planned = null; // what the converter makes of the settings, for every track
let lastPlan = 0;

// makePlan asks the converter what it would do and shows that as the automatic choices.
async function makePlan() {
  if (!file || form.as.value !== "music" || !$("start").validity.valid || !$("end").validity.valid) return;
  const id = ++lastPlan;
  let p, wrong = "";
  try {
    p = (await call("plan", settings())).result;
  } catch (e) {
    wrong = e.message;
  }
  if (id !== lastPlan) return;
  $("tracks-wrong").textContent = wrong && "There are no tracks to show: " + wrong + ".";
  $("tracks-wrong").hidden = !wrong;
  $("tracks").hidden = !!wrong;
  if (wrong) return;
  if (!planned || p.by !== planned.by || String(p.rows.map(r => r.key)) !== String(planned.rows.map(r => r.key))) {
    $("rows").replaceChildren(...p.rows.map(r => makeRow(r, p)));
  }
  planned = p;
  showPlan();
}

const make = (tag, set = {}, ...inside) => {
  const e = Object.assign(document.createElement(tag), set);
  e.append(...inside);
  return e;
};
const capital = s => s && s[0].toUpperCase() + s.slice(1);
const auto = s => capital(s) + " (auto)";

function fill(select, names) { // keeps the options there are, so that an open list stays open
  if (String([...select.options].map(o => o.value)) !== String(Object.keys(names))) {
    select.replaceChildren(...Object.keys(names).map(v => make("option", { value: v })));
  }
  for (const o of select.options) if (o.textContent !== names[o.value]) o.textContent = names[o.value];
}

function makeRow(r, p) {
  const cell = (what, control, label) => {
    control.dataset.what = what;
    control.setAttribute("aria-label", label + ", " + r.name);
    const td = make("td", {}, control);
    td.dataset.label = label;
    if (what === "voice") td.className = "voice";
    return td;
  };
  const name = make("th", { scope: "row" }, r.name || (p.by === "track" ? "Track " : "Instrument ") + r.key, make("small"));
  const tr = make("tr", {}, name, cell("role", make("select"), "Role"), cell("sound", make("select"), "Sound"),
    cell("transpose", make("input", { type: "number", min: -48, max: 48, step: 1 }), "Semitones"), cell("voice", make("select"), "Voice"));
  tr.dataset.key = r.key;
  return tr;
}

function showPlan() {
  const p = planned, sounds = Object.fromEntries(p.sounds.map(n => [n, capital(n)])), fixed = form.reduce.value === "fixed";
  $("tracks-title").textContent = file.sound ? "Parts" : p.by === "track" ? "Tracks" : "Instruments";
  $("tracks-what").textContent = file.sound ? "Part" : p.by === "track" ? "Track" : "Instrument";
  $("reset").hidden = !Object.keys(parts).length;
  document.querySelector(".tracks").classList.toggle("fixed", fixed);
  for (const r of p.rows) {
    const tr = [...$("rows").children].find(e => e.dataset.key === r.key), mine = parts[r.key] || {};
    const [role, sound, transpose, voice] = tr.querySelectorAll("[data-what]");
    const drums = r.role === "drums", silent = !r.plays;
    const plays = drums ? "drums" : (r.plays || []).map(x => PLAYS[x]).join(", ");
    fill(role, { ...ROLES, "": mine.role ? "Auto" : auto(plays || "not heard") });
    fill(sound, drums ? { ...DRUMS, "": mine.drum ? "Auto" : auto(r.drum || "as in the file") }
      : { "": mine.sound || silent ? "Auto" : auto([...new Set(r.sounds)].join(", ")), ...sounds });
    fill(voice, { "": r.voice < 0 || mine.voice ? "Auto" : auto(String(r.voice + 1)), 0: "1", 1: "2", 2: "3" });
    voice.options[3].disabled = form.voices.value === "2";
    role.value = mine.role || "";
    sound.value = (drums ? mine.drum : mine.sound) || "";
    voice.value = mine.voice || "";
    if (mine.transpose === undefined) tr.dataset.transpose = r.transpose; // what the converter measured
    if (document.activeElement !== transpose || mine.transpose === undefined) transpose.value = mine.transpose ?? r.transpose;
    sound.disabled = silent;
    transpose.disabled = silent || drums;
    voice.disabled = drums || r.role === "off";
    tr.classList.toggle("silent", silent);
    role.classList.toggle("changed", !!mine.role);
    sound.classList.toggle("changed", !!sound.value);
    transpose.classList.toggle("changed", mine.transpose !== undefined);
    voice.classList.toggle("changed", !!mine.voice);
    let info = r.notes ? r.notes + (r.notes === 1 ? " note" : " notes") + (r.low ? ", " + (r.low === r.high ? r.low : r.low + " to " + r.high) : "") : "";
    if (silent && r.role !== "off" || fixed && r.voice >= +form.voices.value) info += (info ? ". " : "") + "Not heard with these settings";
    tr.querySelector("small").textContent = info;
  }
  const g = form.grid;
  g.placeholder = p.grid && !g.value ? p.grid + ", found" : "find it";
  g.setCustomValidity(g.value && p.wrong ? "The player follows at most 50 steps per second, so this must be at least " + p.finest + "." : "");
  $("grid-text").textContent = p.grid ? "Notes start on steps of " + p.grid + (p.grid === 1 ? " tick" : " ticks") + (p.beat ? ", and a beat has " + p.beat : "") + ". That makes " + +p.hz.toFixed(1) + " steps per second."
    : "Found when you convert the recording.";
}

$("rows").addEventListener("change", e => {
  const what = e.target.dataset.what, tr = e.target.closest("tr"), key = tr.dataset.key, mine = { ...parts[key] };
  const drums = planned.rows.find(r => r.key === key).role === "drums";
  if (what === "transpose") {
    if (!e.target.validity.valid) return void e.target.reportValidity();
    mine.transpose = e.target.value === "" || e.target.value === tr.dataset.transpose ? undefined : +e.target.value;
  } else {
    mine[what === "sound" && drums ? "drum" : what] = e.target.value || undefined;
  }
  for (const k in mine) if (mine[k] === undefined) delete mine[k];
  if (Object.keys(mine).length) parts[key] = mine;
  else delete parts[key];
});
$("reset").addEventListener("click", () => { parts = {}; makePlan(); $("tracks-title").scrollIntoView({ block: "nearest" }); });

// chosen gives the changes in the table the form that the converter knows.
function chosen() {
  const out = {};
  for (const [key, m] of Object.entries(parts)) {
    const p = out[key] = {};
    if (m.role) p.role = m.role === "gaps" ? "lead" : m.role;
    if (m.role === "gaps") p.priority = -1; // another melody comes first
    if (m.sound) p.sound = m.sound;
    if (m.drum && (!m.role || m.role === "drums")) p.drum = m.drum;
    if (m.transpose !== undefined) p.transpose = m.transpose;
    if (m.voice) p.voice = +m.voice;
  }
  return out;
}

// ---------------------------------------------------------------- the screen

const canvas = $("wave"), pen = canvas.getContext("2d");
const BLOCK = 4; // everything is drawn in blocks, as wide as the C64's multicolour pixels

function draw() {
  const w = canvas.clientWidth, h = canvas.clientHeight, scale = devicePixelRatio || 1;
  canvas.width = w * scale;
  canvas.height = h * scale;
  pen.setTransform(scale, 0, 0, scale, 0, 0);
  const sound = file && file.sound;
  document.body.classList.toggle("open", !!sound);
  document.body.classList.toggle("alone", !!file && !made);
  $("lane-a").hidden = !sound;
  $("lane-b").hidden = !made;
  $("score").hidden = !file || !!sound;
  $("score").textContent = made ? "Notes from " + (file && file.name) : "This file has notes, no recording. Convert it to hear it.";
  if (!file) return drawVoices(w, h);
  const half = made ? h / 2 : h;
  if (sound) {
    const a = from / file.seconds * w, b = to / file.seconds * w;
    pen.fillStyle = "#43359a";
    pen.fillRect(a, 0, Math.max(b - a, 1), half);
    drawWave(sound, 0, sound.samples.length, 0, w, half / 2, half, x => x + BLOCK > a && x < b ? "#9ad284" : "#6c5eb5");
    pen.fillStyle = "#ffffff";
    pen.fillRect(Math.min(a, w - 2), 0, 2, half);
    pen.fillRect(Math.max(b - 2, 0), 0, 2, half);
  }
  if (made) { // under the part it was made of, in the same scale
    const x0 = sound ? made.from / file.seconds * w : 0;
    const wide = sound ? made.samples.length / made.rate / file.seconds * w : w;
    drawWave(made, 0, made.samples.length, x0, Math.min(wide, w - x0), half + half / 2, half, () => "#b8c76f", wide);
  }
  if (playing) {
    const t = Math.min(playing.at + audio.currentTime - playing.since, playing.end);
    const x = playing.what === "a" ? t / file.seconds * w
      : sound ? (made.from + t) / file.seconds * w : t / (made.samples.length / made.rate) * w;
    pen.fillStyle = "#ffffff";
    pen.fillRect(x, playing.what === "a" ? 0 : half, 2, half);
  }
}

function drawWave(s, a, b, x0, width, middle, height, colour, whole = width) {
  let top = .05;
  if (s.top === undefined) {
    for (const v of s.samples) top = Math.max(top, Math.abs(v));
    s.top = top;
  }
  const rows = Math.floor((height / 2 - 8) / BLOCK);
  for (let x = 0; x < width; x += BLOCK) {
    let i = Math.floor(a + x / whole * (b - a)), end = Math.min(Math.max(i + 1, Math.floor(a + (x + BLOCK) / whole * (b - a))), b), peak = 0;
    const step = Math.max(1, Math.floor((end - i) / 400));
    for (; i < end; i += step) peak = Math.max(peak, Math.abs(s.samples[i]));
    const n = Math.round(peak / s.top * rows);
    pen.fillStyle = colour(x0 + x);
    pen.fillRect(x0 + x, middle - Math.max(n * BLOCK, 1), BLOCK - 1, Math.max(2 * n * BLOCK, 2));
  }
}

// Without a file the screen shows what the sound chip has to work with: triangle, sawtooth, pulse and noise.
function drawVoices(w, h) {
  const period = Math.ceil(w / 16 / BLOCK), high = Math.floor(h * .11 / BLOCK), middle = Math.round(h * .83);
  let noise = 12345, last = 0;
  pen.fillStyle = "#6c5eb5";
  for (let c = 0; c * BLOCK < w; c++) {
    const p = c % period / period;
    if (c % 2 === 0) noise = noise * 1103515245 + 12345 & 0x7fffffff;
    const v = [1 - 4 * Math.abs(p - .5), 2 * p - 1, p < .5 ? 1 : -1, (noise >> 16 & 255) / 127.5 - 1][Math.min(3, Math.floor(c / period / 4))];
    const y = Math.round(v * high), top = Math.max(y, last), low = Math.min(y, last);
    pen.fillRect(c * BLOCK, middle - top * BLOCK, BLOCK, (top - low + 1) * BLOCK);
    last = y;
  }
}

// choose a part by dragging: near an edge moves the edge, elsewhere starts a new part
let drag = null;
canvas.addEventListener("pointerdown", e => {
  if (!file || !file.sound || busy || e.button) return;
  const box = canvas.getBoundingClientRect(), x = e.clientX - box.left, per = file.seconds / box.width;
  const near = Math.abs(x * per - from) < Math.abs(x * per - to) ? from : to;
  drag = { fixed: Math.abs(x * per - near) < 10 * per ? (near === from ? to : from) : x * per, x, per, left: box.left, moved: false };
  canvas.setPointerCapture(e.pointerId);
});
canvas.addEventListener("pointermove", e => {
  if (!drag) return;
  const x = e.clientX - drag.left;
  if (!drag.moved && Math.abs(x - drag.x) < 4) return;
  drag.moved = true;
  select(drag.fixed, x * drag.per);
});
for (const n of ["pointerup", "pointercancel"]) canvas.addEventListener(n, () => {
  if (drag && drag.moved && to - from < .01) select(0, file.seconds);
  if (drag && drag.moved) makePlan();
  drag = null;
});

// ---------------------------------------------------------------- listening

let audio = null, playing = null;

function play(what) {
  const again = playing && playing.what === what;
  stopPlaying();
  if (again || what === "a" && !readTimes()) return;
  audio ??= new AudioContext();
  audio.resume();
  const s = what === "a" ? file.sound : made;
  const [a, b] = what === "a" ? [from, to] : [0, s.samples.length / s.rate];
  let part = s.samples.subarray(Math.round(a * s.rate), Math.round(b * s.rate)), rate = s.rate;
  while (rate < 8000) { // browsers refuse lower rates
    part = Float32Array.from({ length: part.length * 2 }, (_, i) => part[i >> 1]);
    rate *= 2;
  }
  if (!part.length) return;
  const buffer = audio.createBuffer(1, part.length, rate), node = audio.createBufferSource();
  buffer.copyToChannel(part, 0);
  node.buffer = buffer;
  node.connect(audio.destination);
  node.onended = () => { if (playing && playing.node === node) stopPlaying(); };
  node.start();
  playing = { what, node, at: a, end: b, since: audio.currentTime };
  $("play-" + what).textContent = "Stop";
  requestAnimationFrame(function move() { if (playing) { draw(); requestAnimationFrame(move); } });
}

function stopPlaying() {
  if (!playing) return;
  const { node } = playing;
  playing = null;
  node.stop();
  $("play-a").textContent = "Play recording";
  $("play-b").textContent = "Play C64 version";
  draw();
}

// ---------------------------------------------------------------- converting

const still = matchMedia("(prefers-reduced-motion: reduce)");

function setBusy(on, text = "") {
  busy = on;
  $("monitor").classList.toggle("busy", on);
  $("monitor").style.setProperty("--done", 0);
  $("progress").textContent = text;
  $("convert").disabled = $("other").disabled = $("all").disabled = $("start").disabled = $("end").disabled = on;
  if (!on) $("stop").hidden = true;
}

onProgress = done => {
  if (!busy) return;
  $("monitor").style.setProperty("--done", done);
  if (!still.matches) $("monitor").style.setProperty("--shift", Math.floor(Math.random() * 42) + "px");
  $("progress").textContent = Math.floor(done * 100) + " %";
};

// settings are all that the form says, as cmd/c64web/session.go wants it.
function settings() {
  const f = form, number = e => e.validity.valid ? +e.value || 0 : 0;
  const s = {
    as: f.as.value, name: f.name.value, segment: f.segment.validity.valid ? f.segment.value : "",
    codec: f.codec.value, rate: number(f.rate), budget: number(f.budget), length: number(f.per_byte),
    fit: number(f.fit), priority: number(f.priority),
    reduce: f.reduce.value, voices: number(f.voices), transpose: number(f.transpose), loop: f.loop.checked,
    no_drums: f.no_drums.checked, keep_pitch: f.keep_pitch.checked, no_parts: f.no_parts.checked,
    grid: +f.grid.value || 0, hold: number(f.hold), [planned && planned.by || "track"]: chosen(),
  };
  if (file.sound) return Object.assign(s, { start: $("start").value.trim(), end: $("end").value.trim(), bpm: number(f.bpm), free: f.free.checked, threshold: number(f.threshold) });
  s.steady = f.steady.checked;
  if (file.kind === "module") Object.assign(s, { first: number(f.first), last: number(f.last) });
  return s;
}

async function convert() {
  if (busy || file.sound && !readTimes()) return;
  stopPlaying();
  say("");
  const as = form.as.value, all = settings();
  setBusy(true, "0 %");
  $("stop").textContent = as === "effect" ? "Stop and use the best so far" : "Cancel";
  $("stop").hidden = false;
  try {
    const { result } = await call("convert", all);
    made = { from: file.sound ? from : 0, ...await listen() };
    showResult(as, result);
    if (file.sound) makePlan(); // now the notes are known
  } catch (e) {
    if (e.message !== "cancelled") say(e.message);
  }
  setBusy(false);
  draw();
}

const machine = () => ({ chip: $("chip").value, system: $("system").value });

async function listen() {
  const r = await call("listen", machine());
  return { rate: r.result.rate, samples: new Float32Array(r.bytes.buffer) };
}

const FORMS = {
  ".s": "Source code for ca65", ".asm": "Source code for your assembler", ".h": "Header for C, with the names",
  ".bin": "The data alone", ".sid": "For SID players on any computer", ".prg": "A program that plays it on the C64",
  ".wav": "What you hear here", ".mid": "The notes, to correct in a MIDI editor", ".toml": "The settings of the effect, for c64snd",
};

function showResult(as, r) {
  $("result").hidden = false;
  $("result-title").textContent = r.bytes.toLocaleString("en") + " bytes on the C64";
  $("notes").replaceChildren(...r.notes.map(n => Object.assign(document.createElement("li"), { textContent: n[0].toUpperCase() + n.slice(1) })));
  $("usage").textContent = r.usage;
  $("build").textContent = r.build;
  $("spare").textContent = r.spare;
  $("spare-box").hidden = !r.spare;
  $("result").dataset.as = as;
  $("result").dataset.name = form.name.value.trim();
  showDownloads();
}

function showDownloads() {
  const as = $("result").dataset.as, ca65 = $("assembler").value === "ca65";
  const list = [ca65 ? ".s" : ".asm", ...ca65 ? [".h"] : [], ".bin", ".prg", ".sid", ".wav", ...as === "music" ? [".mid"] : [], ...as === "effect" ? [".toml"] : []];
  $("downloads").replaceChildren(...list.map(ext => {
    const li = document.createElement("li"), b = document.createElement("button"), t = document.createElement("span");
    b.type = "button"; b.className = "key light"; b.dataset.ext = ext; b.textContent = ext;
    b.setAttribute("aria-label", "Download " + ext + ": " + FORMS[ext]);
    t.textContent = FORMS[ext];
    li.append(b, t);
    return li;
  }));
}

async function download(ext) {
  if (busy) return;
  try {
    const { bytes } = await call("export", { ext, assembler: $("assembler").value, ...machine() });
    const a = document.createElement("a");
    a.href = URL.createObjectURL(new Blob([bytes], { type: "application/octet-stream" }));
    a.download = ($("result").dataset.name.replace(/[^\p{L}\p{N}._-]+/gu, "_") || "sound") + ext;
    a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 60000);
  } catch (e) {
    say(ext + ": " + e.message);
  }
}

// ---------------------------------------------------------------- controls

$("file").addEventListener("change", e => { openFile(e.target.files[0]); e.target.value = ""; });
$("other").addEventListener("click", () => $("file").click());
$("all").addEventListener("click", () => { select(0, file.seconds); makePlan(); });
for (const id of ["start", "end"]) $(id).addEventListener("change", () => { if (readTimes()) makePlan(); });
$("play-a").addEventListener("click", () => play("a"));
$("play-b").addEventListener("click", () => play("b"));
form.addEventListener("change", e => { if (e.target.name === "as") showKind(); else makePlan(); });
form.addEventListener("invalid", e => { const d = e.target.closest("details"); if (d) d.open = true; }, true);
form.addEventListener("submit", e => { e.preventDefault(); convert(); });
$("stop").addEventListener("click", () => {
  if (form.as.value === "effect") worker.postMessage({ stop: true });
  else stopWorker("cancelled");
});
for (const id of ["chip", "system"]) $(id).addEventListener("change", async () => {
  if (!made || busy) return;
  stopPlaying();
  try { Object.assign(made, { top: undefined }, await listen()); } catch (e) { say(e.message); }
  draw();
});
$("assembler").addEventListener("change", showDownloads);
$("result").addEventListener("click", e => { const b = e.target.closest("[data-ext]"); if (b) download(b.dataset.ext); });

let depth = 0;
addEventListener("dragenter", e => { e.preventDefault(); if (++depth === 1) document.body.classList.add("over"); });
addEventListener("dragleave", () => { if (--depth === 0) document.body.classList.remove("over"); });
addEventListener("dragover", e => e.preventDefault());
addEventListener("drop", e => {
  e.preventDefault();
  depth = 0;
  document.body.classList.remove("over");
  openFile(e.dataTransfer.files[0]);
});
new ResizeObserver(draw).observe(canvas);

if (location.protocol === "file:") { // browsers start no workers there
  busy = $("file").disabled = true;
  say("Browsers do not run this page straight from the disk. Open it through a web server: run “python3 -m http.server” in its folder and go to http://localhost:8000.");
} else {
  startWorker();
}
