/** The app as the tests use it: started in this process with small data of its own. */

import assert from "node:assert/strict";
import { mkdtempSync, rmSync } from "node:fs";
import type { Server } from "node:http";
import { createServer, type AddressInfo, type Socket as NetSocket } from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { WebSocket } from "ws";

import { api } from "../src/api.ts";
import { controls } from "../src/controls.ts";
import type { Problem } from "../src/errors.ts";
import type { Call, Message, MessageDetail } from "../src/forms.ts";
import { server } from "../src/http.ts";
import { Media } from "../src/media.ts";
import { SignIn } from "../src/signin.ts";
import { Store, type Change } from "../src/store.ts";

export const TOKEN = "test-token";
export const NOW = "2027-03-22T08:00:00Z";

/** Anna is con_1, Ben con_2 and Cem con_3, with chat_1 to chat_3; the club of Anna and Ben is chat_4. */
export const SMALL = {
  now: NOW,
  user: {
    name: "Kim Lund",
    email: "kim@lund.example",
    phone: "+49 171 0000001",
    time_zone: "Europe/Berlin",
  },
  contacts: [
    { name: "Anna Berg", phone: "+49 171 0000002", note: "Sister" },
    { name: "Ben Krüger", phone: "+49 171 0000003", note: "" },
    { name: "Cem Aydin", phone: "+49 171 0000004", note: "Dentist" },
  ],
  groups: [{ name: "Club", contact_ids: ["con_1", "con_2"] }],
  history: [] as object[],
};

export interface Reply {
  status: number;
  headers: Headers;
  text: string;
}

/** The body of an answer that must be a success. */
export function good(answer: Reply): unknown {
  assert.ok(answer.status >= 200 && answer.status < 300, `${String(answer.status)} ${answer.text}`);
  return JSON.parse(answer.text) as unknown;
}

/** The details of a refusal with this status and code, in the one error form. */
export function refused(answer: Reply, status: number, code: string): Problem["details"] {
  assert.equal(answer.status, status, answer.text);
  const { error } = JSON.parse(answer.text) as { error: Problem };
  assert.equal(error.code, code, answer.text);
  assert.deepEqual(Object.keys(error), ["code", "message", "details"]);
  assert.notEqual(error.message, "");
  return error.details;
}

/** Anything the server says over a WebSocket. */
export interface Said {
  type: string;
  id?: string | number | null;
  ok?: boolean;
  error?: Problem;
  call?: Call;
  message?: Message;
  position?: number;
  [field: string]: unknown;
}

/** A WebSocket client that keeps all it hears, in order. */
export class Socket {
  readonly heard: Said[] = [];
  /** The code it was closed with; null while it is open. */
  closed: number | null = null;
  readonly socket: WebSocket;
  private read = 0;
  private asked = 0;
  private wake: () => void = () => undefined;

  constructor(socket: WebSocket) {
    this.socket = socket;
    socket.on("message", (data: Buffer) => {
      this.heard.push(JSON.parse(data.toString()) as Said);
      this.wake();
    });
    socket.on("close", (code) => {
      this.closed = code;
      this.wake();
    });
  }

  /** The next thing heard that is no reply. */
  async next(): Promise<Said> {
    for (;;) {
      const one = await this.at(this.read);
      this.read += 1;
      if (one.type !== "reply") {
        return one;
      }
    }
  }

  /** Asks for something, and gives the reply to it. */
  async ask(name: string, fields: object = {}): Promise<Said> {
    this.asked += 1;
    const id = this.asked;
    this.socket.send(JSON.stringify({ id, do: name, ...fields }));
    for (let at = 0; ; at += 1) {
      const one = await this.at(at);
      if (one.type === "reply" && one.id === id) {
        return one;
      }
    }
  }

  /** Sends any text or bytes, and gives whatever is heard next after it. */
  async sendRaw(data: string | Buffer): Promise<Said> {
    const at = this.heard.length;
    this.socket.send(data);
    return this.at(at);
  }

  /** Waits until the server closed the connection, and gives the code. */
  async whenClosed(): Promise<number> {
    while (this.closed === null) {
      await this.change();
    }
    return this.closed;
  }

  close(): void {
    this.socket.close();
  }

  private async at(index: number): Promise<Said> {
    for (;;) {
      const one = this.heard[index];
      if (one) {
        return one;
      }
      assert.equal(this.closed, null, "the connection was closed");
      await this.change();
    }
  }

  /** Waits 5 seconds at most until something is heard or the connection is closed. */
  private change(): Promise<void> {
    return new Promise((done, fail) => {
      const late = setTimeout(() => {
        fail(new Error(`nothing more was heard after ${JSON.stringify(this.heard.at(-1))}`));
      }, 5000);
      const others = this.wake;
      this.wake = () => {
        clearTimeout(late);
        others();
        done();
      };
    });
  }
}

/** A connection, or the answer that refused it. */
export async function connect(url: string, origin?: string): Promise<Socket | Reply> {
  const socket = new WebSocket(url, origin === undefined ? {} : { origin });
  const made = new Socket(socket);
  return new Promise((done, fail) => {
    socket.on("open", () => {
      done(made);
    });
    socket.on("error", fail);
    socket.on("unexpected-response", (_, response) => {
      const chunks: Buffer[] = [];
      response.on("data", (chunk: Buffer) => chunks.push(chunk));
      response.on("end", () => {
        const { statusCode: status = 0 } = response;
        const headers = new Headers(
          Object.entries(response.headers).map(([name, value]) => [name, String(value)]),
        );
        done({ status, headers, text: Buffer.concat(chunks).toString() });
      });
    });
  });
}

/** The connection, which must stand. */
export function open(made: Socket | Reply): Socket {
  assert.ok(made instanceof Socket, JSON.stringify(made));
  return made;
}

async function freePort(): Promise<number> {
  const probe = createServer();
  await new Promise<void>((done) => probe.listen(0, "127.0.0.1", done));
  const { port } = probe.address() as AddressInfo;
  await new Promise((done) => probe.close(done));
  return port;
}

export interface Options {
  origins?: string[];
  pingMilliseconds?: number;
}

export class App {
  /** The real clock's stand-in for tickets and ringing, in milliseconds; `wait` moves it. */
  clock = 1_000_000_000;
  api = "";
  second = "";
  private servers: Server[] = [];
  private readonly connections = new Set<NetSocket>();
  private store: Store | null = null;
  private readonly folder = mkdtempSync(join(tmpdir(), "pigeon-test-"));

  /** Starts the app, or starts it again on the same file. */
  async start({ origins = [], pingMilliseconds = 20_000 }: Options = {}): Promise<void> {
    const ports = [await freePort(), await freePort()];
    const [address = "", second = ""] = ports.map((port) => `http://127.0.0.1:${String(port)}`);
    this.api = address;
    this.second = second;
    const clock = (): number => this.clock;
    const store = new Store(join(this.folder, "pigeon.db"), SMALL, clock);
    const media = new Media(store);
    const signin = new SignIn(TOKEN, clock);
    this.store = store;
    this.servers = [api(store, signin, media, address), controls(store, media)].map((one) =>
      server({ ...one, origins, pingMilliseconds }),
    );
    for (const [index, one] of this.servers.entries()) {
      one.on("connection", (connection: NetSocket) => this.connections.add(connection));
      await new Promise<void>((done) => one.listen(ports[index], "127.0.0.1", done));
    }
  }

  /** Stops the app as a kill would: connections just break. */
  async stop(): Promise<void> {
    for (const one of this.servers) {
      const closed = new Promise((done) => one.close(done));
      for (const connection of this.connections) {
        connection.destroy();
      }
      await closed;
    }
    this.connections.clear();
    this.store?.close();
  }

  async end(): Promise<void> {
    await this.stop();
    rmSync(this.folder, { recursive: true });
  }

  /** Lets real time pass: rings run out and tickets grow old, but the app's own time stands still. */
  wait(seconds: number): void {
    this.clock += seconds * 1000;
    this.store?.settle();
  }

  /** A call to the API, signed in unless another token, or an empty one, is given. */
  call(method: string, path: string, body?: unknown, token = TOKEN): Promise<Reply> {
    const headers: Record<string, string> = token ? { Authorization: `Bearer ${token}` } : {};
    return this.fetch(`${this.api}${path}`, method, headers, body);
  }

  control(method: string, path: string, body?: unknown): Promise<Reply> {
    return this.fetch(`${this.second}${path}`, method, {}, body);
  }

  happen(name: string, fields: object = {}): Promise<Reply> {
    return this.control("POST", "/happen", { name, ...fields });
  }

  /** The small data with these parts replaced, such as { history: [...] }. */
  async reset(changes: Partial<typeof SMALL> = {}): Promise<void> {
    good(await this.control("POST", "/reset", { ...SMALL, ...changes }));
  }

  async time(now: string): Promise<void> {
    good(await this.control("PUT", "/time", { now }));
  }

  async changes(): Promise<Change[]> {
    return (good(await this.control("GET", "/changes")) as { changes: Change[] }).changes;
  }

  /** The address for a new connection, with a fresh ticket in it. */
  async liveUrl(): Promise<string> {
    return (good(await this.call("POST", "/live-ticket")) as { url: string }).url;
  }

  /** A client of the user's, after its hello; what it missed since `after` comes next. */
  async live(after?: number): Promise<{ client: Socket; hello: Said }> {
    const more = after === undefined ? "" : `&after=${String(after)}`;
    const client = open(await connect(`${await this.liveUrl()}${more}`));
    return { client, hello: await client.next() };
  }

  contactUrl(id: string): string {
    return `${this.second.replace("http:", "ws:")}/as/${id}`;
  }

  /** A contact's end of calls, after its hello. */
  async contact(id: string): Promise<{ client: Socket; hello: Said }> {
    const client = open(await connect(this.contactUrl(id)));
    return { client, hello: await client.next() };
  }

  /** A message of the user's, to Anna if no chat is named. */
  async send(text = "Hello", chat = "chat_1", more: object = {}): Promise<Message> {
    return good(await this.call("POST", `/chats/${chat}/messages`, { text, ...more })) as Message;
  }

  /** A message from a contact, Anna if nobody is named. */
  async arrive(text = "Hi", contact_id = "con_1", more: object = {}): Promise<MessageDetail> {
    return good(await this.happen("message", { contact_id, text, ...more })) as MessageDetail;
  }

  /** A contact rings, Anna if nobody is named. */
  async ring(contact_id = "con_1", more: object = {}): Promise<Call> {
    return good(await this.happen("ring", { contact_id, kind: "voice", ...more })) as Call;
  }

  async seeCall(id: string): Promise<Call> {
    return good(await this.call("GET", `/calls/${id}`)) as Call;
  }

  private async fetch(
    url: string,
    method: string,
    headers: Record<string, string>,
    body?: unknown,
  ): Promise<Reply> {
    const given = body === undefined ? {} : { body: JSON.stringify(body) };
    const answer = await fetch(url, { method, headers, ...given });
    return { status: answer.status, headers: answer.headers, text: await answer.text() };
  }
}
