/** The little that both servers need of HTTP. */
import { isUtf8 } from "node:buffer";
import { createServer, type IncomingMessage, type Server } from "node:http";
import { Refused } from "./errors.ts";

const MOST_BYTES = 1_000_000;

export interface Reply {
  status: number;
  body: unknown;
  headers?: Record<string, string>;
}

/** The body is longer than the app takes. */
export class TooLong extends Refused {
  constructor() {
    super("MALFORMED", `the body may have ${String(MOST_BYTES)} bytes at most`);
  }
}

export async function bodyOf(request: IncomingMessage): Promise<string> {
  const parts: Buffer[] = [];
  let size = 0;
  for await (const part of request as AsyncIterable<Buffer>) {
    size += part.length;
    // The rest is still read, so that the client gets the answer, but not kept.
    if (size <= MOST_BYTES) parts.push(part);
  }
  if (size > MOST_BYTES) throw new TooLong();
  const body = Buffer.concat(parts);
  if (!isUtf8(body)) throw new Refused("MALFORMED", "the body must be in UTF-8");
  return body.toString();
}

export function json(text: string): unknown {
  try {
    return JSON.parse(text);
  } catch {
    throw new Refused("MALFORMED", "the body must be JSON");
  }
}

export function isObject(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/** A JSON body that is an object. */
export function fields(text: string): Record<string, unknown> {
  const value = json(text);
  if (!isObject(value)) throw new Refused("MALFORMED", "the body must be a JSON object");
  return value;
}

export function pathOf(request: IncomingMessage): string {
  return (request.url ?? "/").split("?")[0] ?? "/";
}

/**
 * A server that answers with JSON; `answer` turns every refusal into a reply of its own. The only
 * date it sends is the app's, where the reply gives it, so that no real one contradicts the data.
 */
export function serve(answer: (request: IncomingMessage) => Promise<Reply>): Server {
  return createServer((request, response) => {
    response.sendDate = false;
    answer(request)
      .then(({ status, body, headers }) => {
        response.writeHead(status, { "content-type": "application/json", ...headers });
        response.end(JSON.stringify(body));
      })
      .catch((error: unknown) => {
        console.error(error);
        response.destroy();
      });
  });
}
