/** A small server for HTTP and WebSockets: finds the route, reads what was given, and answers. */

import {
  createServer,
  STATUS_CODES,
  type IncomingMessage,
  type Server,
  type ServerOptions,
} from "node:http";
import type { Duplex } from "node:stream";

import { WebSocketServer } from "ws";

import { Client, MOST_IN_TEXT } from "./client.ts";
import { Refused } from "./errors.ts";
import { parse } from "./json.ts";
import { form, type Shape } from "./shapes.ts";

const MOST_BYTES = 1_000_000;
const PING_MILLISECONDS = 20_000;

/** What a request gave, read in the shapes of its route; `id` is the one in the path. */
export interface Given<Query, Body> {
  id: string;
  query: Query;
  body: Body;
}

export interface Route {
  method: string;
  /** Such as /chats/{id}. */
  path: string;
  status: number;
  query: Shape<unknown>;
  body: Shape<unknown>;
  /** Refuses those who are not signed in. */
  guard: (authorization: string | undefined) => void;
  act: (given: Given<unknown, unknown>) => unknown;
}

export interface Door {
  path: string;
  query: Shape<unknown>;
  /** Refuses those who are not signed in, before the fields of the address are read. */
  guard: (query: string) => void;
  /** Refuses the connection, or gives what to do once it stands. */
  open: (given: { id: string; query: unknown }) => (client: Client) => void;
}

/** No fields: in a body, `{}` or nothing at all. */
export const nothing: Shape<object> = {
  schema: form({}).schema,
  read: (given, at) => form({}).read(given === undefined ? {} : given, at),
};

/** A route whose `act` gets what the shapes read. */
export function route<Query = object, Body = object>(
  one: Pick<Route, "method" | "path"> & {
    status?: number;
    query?: Shape<Query>;
    body?: Shape<Body>;
    guard?: Route["guard"];
    act: (given: Given<Query, Body>) => unknown;
  },
): Route {
  return {
    status: 200,
    query: nothing,
    body: nothing,
    guard: () => undefined,
    ...one,
    act: (given) => one.act(given as Given<Query, Body>),
  };
}

/** A door whose `open` gets what the shape read. */
export function door<Query = object>(one: {
  path: string;
  query?: Shape<Query>;
  guard?: Door["guard"];
  open: (given: { id: string; query: Query }) => (client: Client) => void;
}): Door {
  const open: Door["open"] = ({ id, query }) => one.open({ id, query: query as Query });
  return { query: nothing, guard: () => undefined, ...one, open };
}

interface Answer {
  status: number;
  headers: Record<string, string>;
  body: string;
}

function json(status: number, body: unknown, headers: Record<string, string> = {}): Answer {
  const type = { "Content-Type": "application/json" };
  return { status, headers: { ...type, ...headers }, body: JSON.stringify(body) };
}

function failed(error: unknown): Answer {
  if (error instanceof Refused) {
    return json(error.status, error.body());
  }
  console.error(error);
  const message = "something went wrong in the app; nothing was changed";
  return json(500, { error: { code: "failed", message, details: {} } });
}

function decoded(text: string): string {
  try {
    return decodeURIComponent(text.replaceAll("+", " "));
  } catch {
    throw new Refused("malformed", "the address is not UTF-8; write ê as %C3%AA and % as %25");
  }
}

/** The fields of the address, each given once. */
function fields(query: string): Record<string, string> {
  const pairs = query
    .split("&")
    .filter((pair) => pair !== "")
    .map((pair) => {
      const [name = "", ...value] = pair.split("=");
      return [decoded(name), decoded(value.join("="))] as const;
    });
  const given = new Map(pairs);
  if (given.size < pairs.length) {
    throw new Refused("malformed", "a field stands twice in the address; give it once");
  }
  return Object.fromEntries(given);
}

/** The {id} of a path, "" when it has none, or null when the path is another one. */
function matched(pattern: string, path: string): string | null {
  const wanted = pattern.split("/");
  const given = path.split("/");
  const at = wanted.indexOf("{id}");
  const fits = wanted.every((part, index) =>
    index === at ? given[at] !== "" : part === given[index],
  );
  return fits && wanted.length === given.length ? (given[at] ?? "") : null;
}

/** The routes for a path, each with the id in it, and the fields' part of the address. */
function find<One extends { path: string }>(
  all: One[],
  url: string,
): { found: { one: One; id: string }[]; query: string } {
  const end = url.includes("?") ? url.indexOf("?") : url.length;
  const path = url.slice(0, end);
  const found = all.flatMap((one) => {
    const id = matched(one.path, path);
    return id === null ? [] : [{ one, id }];
  });
  if (found.length === 0) {
    throw new Refused("not_found", "there is no such path");
  }
  return { found, query: url.slice(end + 1) };
}

/** Refuses web pages, except those of the origins allowed. */
function mustBeAllowed(origins: string[], { headers }: IncomingMessage): void {
  if (headers.origin !== undefined && !origins.includes(headers.origin)) {
    throw new Refused("wrong_origin", `pages of ${headers.origin} may not use this app`);
  }
}

/** The body; null when it was too large to keep. */
function answer(routes: Route[], request: IncomingMessage, body: Buffer | null): Answer {
  const { method = "", url = "", headers } = request;
  const { found, query } = find(routes, url);
  const chosen = found.find(({ one }) => one.method === method);
  if (!chosen) {
    const allowed = found.map(({ one }) => one.method).join(", ");
    const refusal = new Refused("wrong_method", `this path takes ${allowed}`);
    return json(refusal.status, refusal.body(), { Allow: allowed });
  }
  const { one, id } = chosen;
  one.guard(headers.authorization);
  const asked = one.query.read(fields(query), "address");
  if (body === null) {
    throw new Refused("malformed", `a body has ${String(MOST_BYTES)} bytes at most`);
  }
  if (body.length > 0 && (method === "GET" || method === "DELETE")) {
    throw new Refused("malformed", `${method} takes no body`);
  }
  const given = one.body.read(body.length > 0 ? parse(body) : undefined, "body");
  return json(one.status, one.act({ id, query: asked, body: given }));
}

/** An answer written by hand, where Node gives only the connection; with a Date when one is given. */
function raw({ status, headers, body }: Answer, date?: string): string {
  const all = {
    ...headers,
    ...(date === undefined ? {} : { Date: date }),
    "Content-Length": String(Buffer.byteLength(body)),
    Connection: "close",
  };
  const lines = Object.entries(all).map(([name, value]) => `${name}: ${value}`);
  return [`HTTP/1.1 ${String(status)} ${STATUS_CODES[status] ?? ""}`, ...lines, "", body].join(
    "\r\n",
  );
}

const UNREADABLE = new Refused(
  "malformed",
  "the request can't be read; in the address write ê as %C3%AA and a space as %20, and keep the " +
    "address and the headers under 16,000 bytes",
);

const NO_HANDSHAKE = new Refused("malformed", "connect here with a WebSocket, version 13");

export interface Serving {
  routes: Route[];
  doors: Door[];
  /** Web pages of these origins may connect; those of others never. */
  origins: string[];
  /** The app's own time, for the Date of each answer, so that no real one contradicts the data. */
  now?: () => string;
  pingMilliseconds?: number;
}

export function server({ routes, doors, origins, now, pingMilliseconds }: Serving): Server {
  const options: ServerOptions & { shouldUpgradeCallback: (one: IncomingMessage) => boolean } = {
    // A program that offers another protocol, as Java does with h2c, gets its normal answer.
    shouldUpgradeCallback: ({ headers }: IncomingMessage) =>
      headers.upgrade?.toLowerCase() === "websocket",
  };
  const made = createServer(options, (request, response) => {
    const chunks: Buffer[] = [];
    let size = 0;
    request.on("data", (chunk: Buffer) => {
      size += chunk.length;
      if (size <= MOST_BYTES) {
        chunks.push(chunk);
      }
    });
    request.on("end", () => {
      let given: Answer;
      try {
        mustBeAllowed(origins, request);
        given = answer(routes, request, size <= MOST_BYTES ? Buffer.concat(chunks) : null);
      } catch (error) {
        given = failed(error);
      }
      if (now) {
        response.setHeader("Date", new Date(now()).toUTCString());
      }
      response.writeHead(given.status, given.headers).end(given.body);
    });
  });
  made.on("clientError", (_, socket) => {
    if (socket.writable) {
      socket.end(raw(failed(UNREADABLE)));
    } else {
      socket.destroy();
    }
  });

  /** The app's own time for an answer that was read as HTTP, as the Date header wants it. */
  const date = (): string | undefined => (now ? new Date(now()).toUTCString() : undefined);
  const sockets = new WebSocketServer({ noServer: true, maxPayload: MOST_IN_TEXT });
  sockets.on("wsClientError", (_, connection) => {
    connection.end(raw(failed(NO_HANDSHAKE), date()));
  });
  sockets.on("headers", (headers) => {
    const given = date();
    if (given !== undefined) {
      headers.push(`Date: ${given}`);
    }
  });
  const clients = new Set<Client>();
  made.on("upgrade", (request: IncomingMessage, connection: Duplex, head: Buffer) => {
    const drop = (): void => {
      connection.destroy();
    };
    connection.on("error", drop);
    try {
      mustBeAllowed(origins, request);
      const { found, query } = find(doors, request.url ?? "");
      for (const { one, id } of found) {
        one.guard(query);
        const enter = one.open({ id, query: one.query.read(fields(query), "address") });
        sockets.handleUpgrade(request, connection, head, (socket) => {
          connection.off("error", drop);
          const client = new Client(socket);
          clients.add(client);
          client.whenGone(() => clients.delete(client));
          enter(client);
        });
      }
    } catch (error) {
      connection.end(raw(failed(error), date()));
    }
  });
  const pings = setInterval(() => {
    for (const client of clients) {
      client.ping();
    }
  }, pingMilliseconds ?? PING_MILLISECONDS);
  made.on("close", () => {
    clearInterval(pings);
  });
  return made;
}
