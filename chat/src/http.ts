/** What both servers share: reading a request whole, and answering in JSON. */

import { STATUS_CODES, createServer } from "node:http";
import type { IncomingMessage, Server } from "node:http";
import { Refused } from "./errors.ts";

export interface Request {
  method: string;
  path: string;
  query: string;
  headers: IncomingMessage["headers"];
  /** The raw body; null when it is larger than the server takes. */
  body: Buffer | null;
}

async function read(incoming: IncomingMessage, largest: number): Promise<Buffer | null> {
  const parts: Buffer[] = [];
  let size = 0;
  for await (const part of incoming as AsyncIterable<Buffer>) {
    size += part.length;
    if (size <= largest) parts.push(part);
  }
  return size > largest ? null : Buffer.concat(parts);
}

async function taken(incoming: IncomingMessage, largest: number): Promise<Request> {
  const [path = "", ...query] = (incoming.url ?? "").split("?");
  return {
    method: incoming.method ?? "",
    path,
    query: query.join("?"),
    headers: incoming.headers,
    body: await read(incoming, largest),
  };
}

/** The whole answer to a request that Node itself can't read, such as one with ê in its address. */
function unreadable(status: number): string {
  const refused = new Refused(
    "malformed",
    "the request can't be read; in the address write ê as %C3%AA and a space as %20, and keep the " +
      "address and the headers under 16,000 bytes together",
  );
  const body = JSON.stringify(refused.body());
  return [
    `HTTP/1.1 ${status} ${STATUS_CODES[status] ?? ""}`,
    "Content-Type: application/json; charset=utf-8",
    `Content-Length: ${Buffer.byteLength(body)}`,
    "Connection: close",
    "",
    body,
  ].join("\r\n");
}

/**
 * A server whose refusals all have one status, and whose own faults are 500. Its Date is the
 * app's own time, so that no real date contradicts the data.
 */
export function server(
  largest: number,
  refusedStatus: number,
  now: () => string,
  answer: (request: Request) => unknown,
): Server {
  return createServer((incoming, outgoing) => {
    taken(incoming, largest)
      .then(answer)
      .then(
        (body) => [200, body] as const,
        (error: unknown) => {
          if (error instanceof Refused) return [refusedStatus, error.body()] as const;
          console.error(error);
          const message = "the app itself failed; nothing was changed";
          return [500, { ok: false, error: "app_failed", message }] as const;
        },
      )
      .then(([status, body]) => {
        outgoing.writeHead(status, {
          "Content-Type": "application/json; charset=utf-8",
          Date: new Date(now()).toUTCString(),
        });
        outgoing.end(JSON.stringify(body));
      })
      .catch(console.error);
  }).on("clientError", (_, socket) => {
    if (socket.writable) socket.end(unreadable(refusedStatus));
    else socket.destroy();
  });
}
