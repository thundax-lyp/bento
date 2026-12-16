import { randomUUID } from "node:crypto";
import { createServer as httpServer, request } from "node:http";
import { createServer as tcpServer, connect } from "node:net";
import { once } from "node:events";

async function listen(server) {
    server.listen(0, "127.0.0.1");
    await once(server, "listening");
    return server.address().port;
}

// Every proxy is scoped to a single test bridge. Other lanes still use their
// original Docker and Lima endpoints throughout the fault.
export async function startProviderFault(port, embed, apiPort = 3000) {
    let interrupted = false;
    let lostCreate = false;
    let creates = 0;
    const peers = new Set();
    const proxy = tcpServer((client) => {
        if (interrupted) {
            client.destroy();
            return;
        }
        const upstream = connect(port, "127.0.0.1");
        peers.add(client);
        const close = () => {
            peers.delete(client);
            client.destroy();
            upstream.destroy();
        };
        client.on("close", close);
        client.on("error", close);
        upstream.on("close", close);
        upstream.on("error", close);
        client.pipe(upstream).pipe(client);
    });
    const proxyPort = await listen(proxy);

    const management = embed
        ? httpServer((incoming, response) => {
              const creating =
                  incoming.method === "POST" &&
                  ["/sandboxes", "/v2/sandboxes"].includes(incoming.url);
              if (creating) creates++;
              const outgoing = request(
                  {
                      hostname: "127.0.0.1",
                      port: apiPort,
                      method: incoming.method,
                      path: incoming.url,
                      headers: incoming.headers,
                  },
                  (remote) => {
                      if (
                          creating &&
                          !lostCreate &&
                          remote.statusCode >= 200 &&
                          remote.statusCode < 300
                      ) {
                          lostCreate = true;
                          remote.resume();
                          remote.on("end", () => response.destroy());
                          return;
                      }
                      response.writeHead(remote.statusCode, remote.headers);
                      remote.pipe(response);
                  },
              );
              outgoing.on("error", () => response.destroy());
              incoming.pipe(outgoing);
          })
        : null;
    const managementPort = management && (await listen(management));

    const secret = randomUUID();
    const control = httpServer((incoming, response) => {
        if (
            incoming.headers.authorization !== "Bearer " + secret ||
            incoming.method !== "POST"
        ) {
            response.writeHead(404).end();
            return;
        }
        switch (incoming.url) {
            case "/interrupt":
                interrupted = true;
                for (const peer of peers) peer.destroy();
                break;
            case "/restore":
                interrupted = false;
                break;
            case "/evidence":
                response.writeHead(200, { "Content-Type": "application/json" });
                response.end(JSON.stringify({ lostCreate, creates }));
                return;
            default:
                response.writeHead(404).end();
                return;
        }
        response.writeHead(204).end();
    });
    const controlPort = await listen(control);
    return {
        env: {
            BENTO_TEST_PROVIDER_FAULT_URL: "http://127.0.0.1:" + controlPort,
            BENTO_TEST_PROVIDER_FAULT_SECRET: secret,
            ...(embed
                ? {
                      BENTO_LOCAL_EMBED_API_PORT: String(managementPort),
                      BENTO_LOCAL_EMBED_PROXY_PORT: String(proxyPort),
                  }
                : {
                      BENTO_OPENSHELL_ENDPOINT: "http://127.0.0.1:" + proxyPort,
                  }),
        },
        close() {
            for (const peer of peers) peer.destroy();
            proxy.close();
            management?.close();
            control.close();
        },
    };
}
