// Runs the converter (cmd/c64web, compiled from Go) next to the page, so that the page never stops.
importScripts("wasm_exec.js");

async function load() {
  const r = await fetch("c64snd.wasm.gz");
  if (!r.ok) throw new Error("the converter could not be loaded (" + r.status + ")");
  let code = await r.arrayBuffer();
  const head = new Uint8Array(code, 0, 2);
  if (head[0] === 0x1f && head[1] === 0x8b) { // some servers unpack it on the way
    code = await new Response(new Blob([code]).stream().pipeThrough(new DecompressionStream("gzip"))).arrayBuffer();
  }
  const go = new Go();
  const { instance } = await WebAssembly.instantiate(code, go.importObject);
  go.run(instance).then(() => postMessage({ dead: true }));
}
const ready = load();
ready.catch(() => {});

self.c64reply = (id, error, json, bytes) =>
  postMessage({ id, error, result: json && JSON.parse(json), bytes }, bytes ? [bytes.buffer] : []);
self.c64progress = done => postMessage({ progress: done });

onmessage = async ({ data }) => {
  try {
    await ready;
    if (data.stop) c64stop();
    else c64call(data.id, data.name, JSON.stringify(data.settings), data.bytes || null);
  } catch (e) {
    postMessage({ id: data.id, error: e.message });
  }
};
