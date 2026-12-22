/** A small HTTP server: finds the route, reads what was given, and writes answers and refusals. */

import { isUtf8 } from "node:buffer";
import { createServer, type IncomingMessage, type Server } from "node:http";

import { z } from "zod";

import { Refused } from "./errors.ts";

const MOST_BYTES = 1_000_000;

/** The sign that stands for bytes that are not UTF-8, as a query writes it. */
const BROKEN = "%EF%BF%BD";

/** A request as a route sees it; `body` is null when it was too large to keep. */
export interface Asked {
  params: Record<string, string>;
  query: string;
  authorization: string | undefined;
  body: Buffer | null;
}

export interface Answer {
  status: number;
  headers: Record<string, string>;
  body: string | Buffer;
}

export interface Route {
  method: string;
  /** Such as /threads/{id}. */
  path: string;
  act: (asked: Asked) => Answer | Promise<Answer>;
}

export function json(body: unknown, status = 200): Answer {
  return { status, headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) };
}

/** What was given, in the shape asked for, or the refusal that says what is wrong with it. */
export function shaped<Shape extends z.ZodType>(shape: Shape, given: unknown): z.output<Shape> {
  const read = shape.safeParse(given);
  if (!read.success) {
    const faults = read.error.issues.map(
      ({ path, message }) => `${path.map(String).join(".") || "request"}: ${message}`,
    );
    throw new Refused("malformed", faults.join("; "));
  }
  return read.data;
}

/** How often that sign stands in a query, as it is or written with % signs. */
function signs(text: string): number {
  return text.toUpperCase().replaceAll("\ufffd", BROKEN).split(BROKEN).length - 1;
}

/** The fields of a query or a form, each given once. */
export function fields(text: string): Record<string, string> {
  const given = new URLSearchParams(text);
  if (signs(given.toString()) > signs(text)) {
    throw new Refused("malformed", "a field is not UTF-8; write ê as %C3%AA");
  }
  const twice = [...given.keys()].find((name) => given.getAll(name).length > 1);
  if (twice !== undefined) {
    throw new Refused("malformed", `${twice}: give it once`);
  }
  return Object.fromEntries(given);
}

/** The body as text. */
export function text({ body }: Asked): string {
  if (!body) {
    throw new Refused("malformed", `a body has ${String(MOST_BYTES)} bytes at most`);
  }
  if (!isUtf8(body)) {
    throw new Refused("malformed", "the body is not UTF-8");
  }
  return body.toString();
}

/** A part of a JSON body, once it has no half of a character, which could not be kept as it is. */
function whole(name: string, value: unknown): unknown {
  if (!name.isWellFormed() || (typeof value === "string" && !value.isWellFormed())) {
    throw new Refused("malformed", "a text in the body has half a character, like \\ud83d alone");
  }
  return value;
}

/** The body read as JSON; undefined when there is none. */
export function parsed(asked: Asked): unknown {
  const body = text(asked);
  if (body === "") {
    return undefined;
  }
  try {
    return JSON.parse(body, whole);
  } catch (error) {
    if (error instanceof Refused) {
      throw error;
    }
    throw new Refused("malformed", "the body is not JSON");
  }
}

/** The values of a path's {names}, or null when the path is another one. */
function matched(pattern: string, path: string): Record<string, string> | null {
  const wanted = pattern.split("/");
  const given = path.split("/");
  const params: Record<string, string> = {};
  const fits = wanted.every((part, at) => {
    const value = given[at];
    if (value === undefined || !part.startsWith("{")) {
      return part === value;
    }
    params[part.slice(1, -1)] = value;
    return value !== "";
  });
  return fits && wanted.length === given.length ? params : null;
}

async function answer(
  routes: Route[],
  method: string,
  url: string,
  asked: Pick<Asked, "authorization" | "body">,
): Promise<Answer> {
  const [path = "", ...query] = url.split("?");
  const found = routes.flatMap((route) => {
    const params = matched(route.path, path);
    return params ? [{ route, params }] : [];
  });
  if (found.length === 0) {
    throw new Refused("not_found", "there is no such path");
  }
  const chosen = found.find(({ route }) => route.method === method);
  if (!chosen) {
    return json(new Refused("malformed", "this path has no such method").body(), 405);
  }
  const { route, params } = chosen;
  return route.act({ ...asked, params, query: query.join("?") });
}

/** The answer to a request that is not HTTP, such as one with an ê as it is in its address. */
function unreadable(): string {
  const message =
    "the request can't be read; in the address write ê as %C3%AA and a space as %20, and keep " +
    "the address and the headers under 16,000 bytes";
  const { body } = json(new Refused("malformed", message).body());
  return [
    "HTTP/1.1 400 Bad Request",
    "Content-Type: application/json",
    `Content-Length: ${String(Buffer.byteLength(body))}`,
    "Connection: close",
    "",
    body,
  ].join("\r\n");
}

/** The Date of every answer is the app's own time, so that no real date contradicts the data. */
export function server(routes: Route[], now: () => string): Server {
  // Node would answer a request without a host by itself, with the real date.
  const made = createServer({ requireHostHeader: false }, (request, response) => {
    const { method = "", url = "", headers } = request;
    if (headers.host === undefined && request.httpVersion === "1.1") {
      request.socket.end(unreadable());
      return;
    }
    const chunks: Buffer[] = [];
    let size = 0;
    request.on("data", (chunk: Buffer) => {
      size += chunk.length;
      if (size <= MOST_BYTES) {
        chunks.push(chunk);
      }
    });
    request.on("end", () => {
      const body = size <= MOST_BYTES ? Buffer.concat(chunks) : null;
      answer(routes, method, url, { authorization: headers.authorization, body })
        .catch((error: unknown) => {
          if (error instanceof Refused) {
            return json(error.body(), error.status);
          }
          console.error(error);
          const message = "something went wrong in the app; nothing was changed";
          return json({ error: { code: "failed", message, details: {} } }, 500);
        })
        .then((made) => {
          response.setHeader("Date", new Date(now()).toUTCString());
          response.writeHead(made.status, made.headers).end(made.body);
        })
        .catch(console.error);
    });
  });
  made.on("checkExpectation", ({ socket }: IncomingMessage) => {
    socket.end(unreadable());
  });
  made.on("clientError", (_, socket) => {
    if (socket.writable) {
      socket.end(unreadable());
    } else {
      socket.destroy();
    }
  });
  return made;
}
