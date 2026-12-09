/** The whole app for one test: both servers on free ports, small data, and an address for webhooks. */

import assert from "node:assert/strict";
import { mkdtempSync, rmSync } from "node:fs";
import { createServer } from "node:http";
import type { IncomingHttpHeaders, Server } from "node:http";
import type { AddressInfo } from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
import type { TestContext } from "node:test";
import { api } from "../src/api.ts";
import { controls } from "../src/controls.ts";
import type { Delivery, ShownMessage, ShownScheduled } from "../src/shapes.ts";
import { Store } from "../src/store.ts";
import type { Change } from "../src/store.ts";
import { Sender } from "../src/webhooks.ts";

export const ANN = "ann@test.example";
export const BEN = "ben@test.example";
export const CARA = "cara@test.example";
export const TOKEN = "test-token";

function person(name: string, time_zone: string): object {
  const email = `${name.toLowerCase()}@test.example`;
  return { name, email, role: "Tester", time_zone, works_from: "09:00", works_to: "17:00" };
}

/** The user is ann; ch_1 has everyone, ann is not in ch_2, and ben is not in ch_3. No messages. */
export const SMALL = {
  now: "2027-03-22T08:00:00Z",
  user: ANN,
  people: [
    person("Ann", "Europe/Berlin"),
    person("Ben", "Europe/London"),
    person("Cara", "America/New_York"),
  ],
  channels: [
    { name: "general", topic: "Everything", members: [ANN, BEN, CARA] },
    { name: "sales", topic: "", members: [BEN, CARA] },
    { name: "design", topic: "", members: [CARA, ANN] },
  ],
  messages: [] as object[],
  scheduled: [] as object[],
};

/** Any answer's body; a test reads the parts it expects. */
export interface Body {
  ok?: boolean;
  error?: string;
  message?: ShownMessage;
  messages?: ShownMessage[];
  first?: ShownMessage;
  replies?: ShownMessage[];
  scheduled?: ShownScheduled | ShownScheduled[];
  next_cursor?: string | null;
  [name: string]: unknown;
}

type Fields = Record<string, string | string[]>;

function encoded(fields: Fields): string {
  const pairs = Object.entries(fields).flatMap(([name, value]) =>
    [value].flat().map((one): [string, string] => [name, one]),
  );
  return new URLSearchParams(pairs).toString();
}

async function listening(server: Server): Promise<string> {
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  return `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
}

function stopped(server: Server): void {
  server.close().closeAllConnections();
}

/** The app under test. `clock.at` is the real time in milliseconds that signatures use. */
export class App {
  readonly clock = { at: 1_800_000_000_000 };
  readonly folder = mkdtempSync(join(tmpdir(), "chat-"));
  address = "";
  controls = "";
  private stop: () => void = () => undefined;

  async start(data: object, again: number[]): Promise<void> {
    const store = new Store(join(this.folder, "chat.db"), data);
    const sender = new Sender(store, () => this.clock.at, again);
    const servers = [
      api(store, sender, TOKEN, "http://127.0.0.1:4102"),
      controls(store, sender),
    ] as const;
    [this.address, this.controls] = [await listening(servers[0]), await listening(servers[1])];
    sender.wake();
    this.stop = () => {
      sender.clear();
      servers.forEach(stopped);
      store.close();
    };
  }

  /** Stops the app and starts it again on the same file. */
  async restart(again = [30, 60]): Promise<void> {
    this.stop();
    await this.start(SMALL, again);
  }

  end(): void {
    this.stop();
    rmSync(this.folder, { recursive: true });
  }

  /** A call as it goes over the wire; the token can be left out or replaced through `headers`. */
  async raw(path: string, init: RequestInit = {}): Promise<{ status: number; body: Body }> {
    const headers = { Authorization: `Bearer ${TOKEN}`, ...(init.headers as object) };
    const answer = await fetch(this.address + path, { ...init, headers });
    return { status: answer.status, body: (await answer.json()) as Body };
  }

  /** A signed-in call with its fields where the method has them, whatever its answer. */
  async call(method: string, path: string, fields: Fields = {}): Promise<Body> {
    const text = encoded(fields);
    const inQuery = method === "GET" || method === "DELETE";
    const { status, body } = await this.raw(
      inQuery && text !== "" ? `${path}?${text}` : path,
      inQuery || text === ""
        ? { method }
        : { method, body: text, headers: { "Content-Type": "application/x-www-form-urlencoded" } },
    );
    assert.equal(status, 200, JSON.stringify(body));
    return body;
  }

  /** A signed-in call that must succeed. */
  async good(method: string, path: string, fields: Fields = {}): Promise<Body> {
    const body = await this.call(method, path, fields);
    assert.equal(body.ok, true, JSON.stringify(body));
    return body;
  }

  /** A signed-in call that must be refused with this code. */
  async refused(code: string, method: string, path: string, fields: Fields = {}): Promise<void> {
    const body = await this.call(method, path, fields);
    assert.deepEqual(Object.keys(body), ["ok", "error", "message"], JSON.stringify(body));
    assert.deepEqual([body.ok, body.error], [false, code], JSON.stringify(body));
  }

  /** The user's message, sent now. */
  async send(fields: Fields): Promise<ShownMessage> {
    return messageOf(await this.good("POST", "/messages", fields));
  }

  async schedule(fields: Fields): Promise<ShownScheduled> {
    return (await this.good("POST", "/scheduled", fields)).scheduled as ShownScheduled;
  }

  async control(method: string, path: string, body?: object): Promise<Body & { status: number }> {
    const sent = body === undefined ? {} : { body: JSON.stringify(body) };
    const answer = await fetch(this.controls + path, { method, ...sent });
    return { ...((await answer.json()) as Body), status: answer.status };
  }

  /** Something from outside that must be accepted. */
  async happen(name: string, fields: object = {}): Promise<Body> {
    const { status, ...body } = await this.control("POST", "/happen", { name, ...fields });
    assert.equal(status, 200, JSON.stringify(body));
    return body;
  }

  /** The small data with these parts replaced, such as messages: [...]. */
  async reset(parts: Partial<Record<keyof typeof SMALL, unknown>> = {}): Promise<void> {
    const answer = await this.control("POST", "/reset", { ...SMALL, ...parts });
    assert.equal(answer.status, 200, JSON.stringify(answer));
  }

  async forward(now: string): Promise<void> {
    const answer = await this.control("PUT", "/time", { now });
    assert.equal(answer.status, 200, JSON.stringify(answer));
  }

  async changes(): Promise<Change[]> {
    return (await this.control("GET", "/changes")).changes as Change[];
  }

  async deliveries(): Promise<Delivery[]> {
    return (await this.control("GET", "/deliveries")).deliveries as Delivery[];
  }

  /** Every page of a list, put together; `list` is its name in the answer. */
  async all(list: string, path: string, fields: Fields = {}): Promise<{ id: string }[]> {
    const found: { id: string }[] = [];
    let cursor: string | null | undefined = "";
    while (typeof cursor === "string") {
      const page: Body = await this.good("GET", path, { ...fields, cursor });
      found.push(...(page[list] as { id: string }[]));
      cursor = page.next_cursor;
    }
    return found;
  }
}

/** An app of its own for this test, stopped when the test ends. `again` is the waits in ms. */
export async function started(test: TestContext, again = [30, 60]): Promise<App> {
  const app = new App();
  await app.start(SMALL, again);
  test.after(() => {
    app.end();
  });
  return app;
}

export function messageOf(body: Body): ShownMessage {
  assert.ok(body.message);
  return body.message;
}

export interface Received {
  headers: IncomingHttpHeaders;
  /** The raw body. */
  body: string;
}

/** An address that takes webhooks. It echoes challenges and answers deliveries with `status`. */
export class Receiver {
  readonly received: Received[] = [];
  echo = true;
  status = 200;
  url = "";

  /** The deliveries, without the challenges. */
  get events(): Received[] {
    return this.received.filter((one) => one.headers["x-chat-event"] !== "challenge");
  }
}

export async function receiver(test: TestContext): Promise<Receiver> {
  const made = new Receiver();
  const server = createServer((incoming, outgoing) => {
    const parts: Buffer[] = [];
    incoming.on("data", (part: Buffer) => parts.push(part));
    incoming.on("end", () => {
      const body = Buffer.concat(parts).toString("utf8");
      made.received.push({ headers: incoming.headers, body });
      const { challenge } = JSON.parse(body) as { challenge?: string };
      outgoing.statusCode = challenge === undefined ? made.status : 200;
      outgoing.end(JSON.stringify(made.echo ? { challenge } : {}));
    });
  });
  made.url = `${await listening(server)}/events`;
  test.after(() => {
    stopped(server);
  });
  return made;
}

/** Waits until something that happens on its own has come true. */
export async function until(isSo: () => boolean | Promise<boolean>): Promise<void> {
  for (let tries = 0; tries < 200; tries++) {
    if (await isSo()) return;
    await new Promise((resolve) => setTimeout(resolve, 10));
  }
  assert.fail("it did not come true within two seconds");
}
