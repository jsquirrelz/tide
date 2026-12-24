import assert from "node:assert/strict";
import http from "node:http";
import { test } from "node:test";
import { startProxy } from "../lib/proxy.mjs";

/** Opens a GET and resolves the response once its first chunk arrives. */
function firstChunk(origin) {
  return new Promise((resolve, reject) => {
    const request = http.get(origin + "/stream", response => response.once("data", chunk => resolve({ response, chunk: String(chunk) })));
    request.on("error", reject);
  });
}

test("disconnect severs an established stream and refuses new connections until reconnect", async t => {
  const upstream = http.createServer((req, res) => { res.writeHead(200, { "content-type": "text/event-stream" }); res.write("data: hello\n\n"); });
  await new Promise(resolve => upstream.listen(0, "127.0.0.1", resolve));
  const proxy = await startProxy("http://127.0.0.1:" + upstream.address().port);
  t.after(async () => { await proxy.close(); upstream.closeAllConnections(); await new Promise(resolve => upstream.close(resolve)); });
  assert.match(proxy.origin, /^http:\/\/127\.0\.0\.1:\d+$/);

  const { response, chunk } = await firstChunk(proxy.origin);
  assert.equal(chunk, "data: hello\n\n");
  const ended = new Promise(resolve => { response.once("close", resolve); response.once("error", resolve); });
  assert.equal(proxy.disconnect(), 1);
  await ended;
  await assert.rejects(firstChunk(proxy.origin));

  proxy.reconnect();
  const again = await firstChunk(proxy.origin);
  assert.equal(again.chunk, "data: hello\n\n");
  again.response.destroy();
});

test("the proxy forwards only to a loopback dashboard", async () => {
  await assert.rejects(startProxy("http://10.0.0.5:80"), /loopback/);
});
