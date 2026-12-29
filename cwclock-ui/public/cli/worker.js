/* Web CLI worker: runs the cwclock CLI, compiled to WebAssembly, off the main
 * thread so a command can't freeze the page and can be cancelled (the modal
 * terminates and recreates the worker). It is a plain static classic worker
 * (not bundled) so `importScripts` of the Go runtime glue just works.
 *
 * Protocol (main -> worker): { run: { args, env, input } }
 * Protocol (worker -> main): { ready: true } | { out, error } | { code } | { loading: true }
 *
 * The program and its glue are served next to this file by the Docker build
 * (see the cli-wasm stage): /cli/cwclock.wasm.gz and /cli/wasm_exec.js. For a
 * local `react-scripts start`, build them once with:
 *   cwclock-cli/web.sh cwclock-ui/public/cli
 */

/* eslint-disable */

let compiled = null; // cached WebAssembly.Module, loaded on the first command
let runtimeLoaded = false;
const stdin = { data: new Uint8Array(0), at: 0 };

// Capture everything the program writes to stdout (fd 1) and stderr (fd 2) and
// forward it to the terminal; every other descriptor is refused. The Go
// browser runtime defines globalThis.fs with an enosys stub, which we extend.
function wireStdio() {
  const decoders = { 1: new TextDecoder(), 2: new TextDecoder() };
  const emit = (fd, buf) => {
    self.postMessage({ out: decoders[fd === 2 ? 2 : 1].decode(buf, { stream: true }), error: fd === 2 });
    return buf.length;
  };
  const fail = (code) => Object.assign(new Error(code), { code });
  Object.assign(self.fs, {
    writeSync: (fd, buf) => (fd === 1 || fd === 2 ? emit(fd, buf) : buf.length),
    write: (fd, buf, offset, length, _position, callback) => {
      if (fd !== 1 && fd !== 2) return callback(fail("EBADF"));
      callback(null, emit(fd, buf.subarray(offset, offset + length)));
    },
    // Reads only ever touch stdin (fd 0); the Web CLI has no filesystem, so an
    // attempt to open a file fails cleanly and the config falls back to the env.
    read: (fd, buffer, offset, length, position, callback) => {
      if (fd !== 0) return callback(null, 0);
      const part = stdin.data.subarray(stdin.at, stdin.at + length);
      buffer.set(part, offset);
      stdin.at += part.length;
      callback(null, part.length);
    },
    open: (_path, _flags, _mode, callback) => callback(fail("ENOENT")),
  });
}

async function loadRuntime() {
  if (!runtimeLoaded) {
    importScripts(`${self.location.origin}/cli/wasm_exec.js`);
    runtimeLoaded = true;
  }
}

async function loadProgram() {
  if (compiled) return compiled;
  const res = await fetch("/cli/cwclock.wasm.gz");
  if (!res.ok || (res.headers.get("Content-Type") || "").startsWith("text/html")) {
    throw new Error("the Web CLI program is not available on this server");
  }
  let data = await res.arrayBuffer();
  // Only inflate when the server handed us the raw .gz (magic byte 0x1f); some
  // servers advertise the gzip encoding and the browser has already inflated it.
  if (new Uint8Array(data)[0] === 0x1f) {
    data = await new Response(new Blob([data]).stream().pipeThrough(new DecompressionStream("gzip"))).arrayBuffer();
  }
  compiled = await WebAssembly.compile(data);
  return compiled;
}

async function run({ args, env, input }) {
  let code = 0;
  try {
    await loadRuntime();
    self.postMessage({ loading: !compiled });
    const module = await loadProgram();
    wireStdio();
    stdin.data = new TextEncoder().encode(input || "");
    stdin.at = 0;
    self.postMessage({ ready: true });
    // A fresh instance per command: the Go runtime is one-shot (a command that
    // calls os.Exit ends its instance), so the cached module is re-instantiated.
    const go = new self.Go();
    go.argv = ["cwclock", ...args];
    go.env = env || {};
    go.exit = (n) => { code = n; };
    await go.run(await WebAssembly.instantiate(module, go.importObject));
  } catch (e) {
    compiled = null; // a failed compile/instantiate must not poison later runs
    code = 1;
    self.postMessage({ out: `cwclock: ${(e && e.message) || e}\n`, error: true });
  }
  self.postMessage({ code });
}

self.onmessage = ({ data }) => {
  if (data && data.run) run(data.run);
};
