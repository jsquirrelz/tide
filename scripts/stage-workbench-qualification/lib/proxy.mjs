// A loopback TCP relay in front of the dashboard port-forward. Chrome's
// offline emulation fails new requests but leaves an established EventSource
// connected, so a driver that must drop a live stream severs it here instead.
import net from "node:net";

const LOOPBACK = new Set(["127.0.0.1", "localhost", "[::1]"]);

export async function startProxy(target) {
  const { hostname, port } = new URL(target);
  if (!LOOPBACK.has(hostname)) throw new Error("the proxy forwards only to a loopback dashboard");
  const pairs = new Set();
  let down = false;
  const server = net.createServer(client => {
    if (down) { client.resetAndDestroy(); return; }
    const upstream = net.connect(Number(port), hostname);
    const pair = { client, upstream };
    pairs.add(pair);
    const close = () => { pairs.delete(pair); client.destroy(); upstream.destroy(); };
    for (const socket of [client, upstream]) { socket.on("error", close); socket.on("close", close); }
    client.pipe(upstream);
    upstream.pipe(client);
  });
  await new Promise((resolve, reject) => { server.once("error", reject); server.listen(0, "127.0.0.1", resolve); });
  return {
    origin: `http://127.0.0.1:${server.address().port}`,
    /** Resets every open connection and every new one until reconnect(); returns how many were open. */
    disconnect() {
      down = true;
      const open = [...pairs];
      for (const { client, upstream } of open) { client.resetAndDestroy(); upstream.destroy(); }
      return open.length;
    },
    reconnect() { down = false; },
    close() {
      down = true;
      for (const { client, upstream } of [...pairs]) { client.destroy(); upstream.destroy(); }
      return new Promise(resolve => server.close(resolve));
    },
  };
}
