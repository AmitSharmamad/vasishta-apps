/** The whole app for each test, on ports of its own: the API signed in, and the test controls. */

import assert from "node:assert/strict";
import { mkdtempSync, rmSync } from "node:fs";
import { createServer, type IncomingHttpHeaders, type Server } from "node:http";
import type { AddressInfo } from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
import type { TestContext } from "node:test";

import type { z } from "zod";

import { api } from "../src/api.ts";
import { controls } from "../src/controls.ts";
import { server } from "../src/http.ts";
import { Data, type Found, type Mail, type Thread } from "../src/shapes.ts";
import { challenge, SignIn } from "../src/signin.ts";
import { Store, type Change } from "../src/store.ts";
import { Sender } from "../src/webhooks.ts";

const ADDRESS = "http://127.0.0.1:4104";
const BACK = "http://127.0.0.1:9/back";
const CLIENT = { client_id: "test-client", client_secret: "test-secret" };

export const ANN = "ann@test.example";
export const BEN = "ben@test.example";
export const CARA = "cara@test.example";
export const DEV = "dev@test.example";
/** Nobody has this address, so a mail to it bounces. */
export const NOBODY = "nobody@test.example";

export type Given = z.input<typeof Data>;

/** A small mailbox with no mails. The user is ann. */
export const SMALL: Given = {
  now: "2027-03-22T08:00:00Z",
  user: ANN,
  people: [
    { name: "Ann", email: ANN },
    { name: "Ben Stone", email: BEN },
    { name: "Cára Lund", email: CARA },
    { name: "Dev Rao", email: DEV },
  ],
  labels: ["Home", "Work"],
  mails: [],
};

/** An answer, with its body read as JSON when it is. */
export interface Reply {
  status: number;
  headers: Headers;
  text: string;
  body: unknown;
}

export interface Tokens {
  access_token: string;
  refresh_token: string;
  expires_in: number;
}

export interface Received {
  headers: IncomingHttpHeaders;
  body: string;
}

async function listening(one: Server): Promise<string> {
  await new Promise<void>((done) => one.listen(0, "127.0.0.1", done));
  return `http://127.0.0.1:${String((one.address() as AddressInfo).port)}`;
}

async function call(url: string, method: string, token = "", body?: unknown): Promise<Reply> {
  const given = body === undefined ? {} : { body: JSON.stringify(body) };
  const headers: Record<string, string> = token === "" ? {} : { Authorization: `Bearer ${token}` };
  const answer = await fetch(url, { method, headers, ...given });
  const text = await answer.text();
  const isJson = answer.headers.get("content-type") === "application/json";
  const read: unknown = isJson ? JSON.parse(text) : null;
  return { status: answer.status, headers: answer.headers, text, body: read };
}

/** The body of an answer that must be a success. */
export function good(answer: Reply): unknown {
  assert.ok(answer.status >= 200 && answer.status < 300, `${String(answer.status)} ${answer.text}`);
  return answer.body;
}

/** The details of a refusal with this status and code, in the one error shape. */
export function refused(answer: Reply, status: number, code: string): Record<string, unknown> {
  assert.equal(answer.status, status, answer.text);
  const { error } = answer.body as {
    error: { code: string; message: string; details: Record<string, unknown> };
  };
  assert.equal(error.code, code, answer.text);
  assert.deepEqual(Object.keys(error), ["code", "message", "details"]);
  assert.notEqual(error.message, "");
  return error.details;
}

export class App {
  /** The real clock's stand-in for sign-in, in seconds, moved by hand. */
  clock = 1_000_000;
  tokens: Tokens = { access_token: "", refresh_token: "", expires_in: 0 };
  api = "";
  private second = "";
  private servers: Server[] = [];
  private store: Store | null = null;
  private readonly folder = mkdtempSync(join(tmpdir(), "mail-test-"));

  /** Starts the app, or starts it again on the same file. Retries come after 0.05 and 0.1 seconds. */
  async start(): Promise<void> {
    const sender = new Sender([0.05, 0.1]);
    const store = new Store(join(this.folder, "mail.db"), Data.parse(SMALL), (hooks, news) => {
      sender.tell(hooks, news);
    });
    const { client_id: id, client_secret: secret } = CLIENT;
    const signin = new SignIn(id, secret, store, () => this.clock);
    this.store = store;
    const now = () => store.read((box) => box.state.now);
    this.servers = [
      server(api(store, signin, sender, ADDRESS), now),
      server(controls(store, signin, sender), now),
    ];
    const [first = "", second = ""] = await Promise.all(this.servers.map(listening));
    this.api = first;
    this.second = second;
  }

  async stop(): Promise<void> {
    for (const one of this.servers) {
      one.closeAllConnections();
      await new Promise((done) => one.close(done));
    }
    this.store?.close();
  }

  async end(): Promise<void> {
    await this.stop();
    rmSync(this.folder, { recursive: true });
  }

  /** A call to the API, signed in unless another token, or an empty one, is given. */
  call(
    method: string,
    path: string,
    body?: unknown,
    token = this.tokens.access_token,
  ): Promise<Reply> {
    return call(`${this.api}${path}`, method, token, body);
  }

  control(method: string, path: string, body?: unknown): Promise<Reply> {
    return call(`${this.second}${path}`, method, "", body);
  }

  happen(name: string, more: object = {}): Promise<Reply> {
    return this.control("POST", "/happen", { name, ...more });
  }

  /** The small mailbox with these parts replaced, such as { mails: [...] }. */
  async reset(changes: Partial<Given> = {}): Promise<void> {
    good(await this.control("POST", "/reset", { ...SMALL, ...changes }));
  }

  async time(now: string): Promise<void> {
    good(await this.control("PUT", "/time", { now }));
  }

  async changes(): Promise<Change[]> {
    const { changes } = good(await this.control("GET", "/changes")) as { changes: Change[] };
    return changes;
  }

  /** A mail from another person, ben if nobody is named. */
  async arrive(more: object = {}): Promise<Mail> {
    const given = { from: BEN, subject: "Lunch", text: "At noon?", ...more };
    return good(await this.happen("mail_arrives", given)) as Mail;
  }

  /** A new mail the user sends, to ben if nobody is named. */
  async send(more: object = {}): Promise<Mail> {
    const given = { to: [BEN], subject: "Plan", text: "Here it is.", ...more };
    return good(await this.call("POST", "/mails", given)) as Mail;
  }

  async thread(id: string): Promise<Thread> {
    return good(await this.call("GET", `/threads/${id}`)) as Thread;
  }

  /** One page of a search. */
  async page(search: Record<string, string> = {}): Promise<Found> {
    const query = new URLSearchParams(search).toString();
    return good(await this.call("GET", `/mails?${query}`)) as Found;
  }

  /** The ids on every page of a search. */
  async found(search: Record<string, string> = {}): Promise<string[]> {
    const ids: string[] = [];
    for (let page: string | null = ""; page !== null;) {
      const seen: Found = await this.page(page === "" ? search : { ...search, page });
      ids.push(...seen.mails.map(({ id }) => id));
      page = seen.next_page;
    }
    return ids;
  }

  /** A call with form fields to one of the sign-in addresses, with the right client. */
  async form(path: string, given: Record<string, string>): Promise<Reply> {
    const body = new URLSearchParams({ ...CLIENT, ...given });
    const answer = await fetch(`${this.api}${path}`, { method: "POST", body });
    const text = await answer.text();
    const read: unknown = text === "" ? null : JSON.parse(text);
    return { status: answer.status, headers: answer.headers, text, body: read };
  }

  /** The code the sign-in page sends the browser back with. */
  async code(verifier: string): Promise<string> {
    const query = new URLSearchParams({
      response_type: "code",
      client_id: CLIENT.client_id,
      redirect_uri: BACK,
      state: "s1",
      code_challenge: challenge(verifier),
      code_challenge_method: "S256",
    });
    const url = `${this.api}/oauth/authorize?${query.toString()}`;
    const sent = await fetch(url, { redirect: "manual" });
    const back = new URL(sent.headers.get("location") ?? "");
    assert.equal(back.searchParams.get("state"), "s1");
    return back.searchParams.get("code") ?? "";
  }

  exchange(code: string, verifier: string): Promise<Reply> {
    const given = { grant_type: "authorization_code", redirect_uri: BACK };
    return this.form("/oauth/token", { ...given, code, code_verifier: verifier });
  }

  async signIn(): Promise<void> {
    const verifier = "v".repeat(50);
    this.tokens = good(await this.exchange(await this.code(verifier), verifier)) as Tokens;
  }
}

/** The app, started and signed in, and stopped when the test ends. */
export async function started(t: TestContext): Promise<App> {
  const app = new App();
  await app.start();
  t.after(() => app.end());
  await app.signIn();
  return app;
}

/** An address that keeps what it is sent and answers with `status`, which a test can change. */
export class Receiver {
  status = 200;
  url = "";
  readonly received: Received[] = [];
  private readonly server = createServer((request, response) => {
    let body = "";
    request.setEncoding("utf8").on("data", (chunk: string) => (body += chunk));
    request.on("end", () => {
      this.received.push({ headers: request.headers, body });
      response.writeHead(this.status).end();
    });
  });

  async start(t: TestContext): Promise<this> {
    this.url = await listening(this.server);
    t.after(() => {
      this.server.closeAllConnections();
      this.server.close();
    });
    return this;
  }

  /** Waits until this many have come, two seconds at most. */
  async until(count: number): Promise<Received[]> {
    for (let left = 200; this.received.length < count && left > 0; left -= 1) {
      await new Promise((done) => setTimeout(done, 10));
    }
    assert.ok(this.received.length >= count, `only ${String(this.received.length)} came`);
    return this.received;
  }
}
