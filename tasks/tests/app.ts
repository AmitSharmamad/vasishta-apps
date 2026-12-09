/**
 * The whole app for each test, on ports and in a database of its own, with a small team's data.
 * It needs only the database service: docker compose up --wait db
 */
import assert from "node:assert/strict";
import { randomBytes } from "node:crypto";
import { once } from "node:events";
import { type Server } from "node:http";
import { type AddressInfo } from "node:net";
import { type TestContext } from "node:test";
import pg from "pg";
import { api } from "../src/api.ts";
import { controls } from "../src/controls.ts";
import { Database } from "../src/database.ts";
import { SignIn } from "../src/signin.ts";
import { type Change, type Data, open } from "../src/start.ts";

const OWNER =
  process.env.TASKS_TEST_DATABASE ?? "postgres://tasks:tasks-test-owner@127.0.0.1:4308/tasks";
const MADE = { created_by: "ann@test.example", created_at: "2027-03-01T09:00:00Z" };

export const CLIENT = { id: "test-client", secret: "test-secret" };

export type Fields = Record<string, unknown>;

/** Monday 22 March 2027 in Berlin, four days before Good Friday. The user is ann. */
export const SMALL: Data = {
  now: { local: "2027-03-22T09:00:00", time_zone: "Europe/Berlin" },
  user: "ann@test.example",
  people: [
    { email: "ann@test.example", name: "Ann", role: "Lead", time_zone: "Europe/Berlin" },
    { email: "ben@test.example", name: "Ben", role: "Engineer", time_zone: "Europe/Berlin" },
    { email: "cara@test.example", name: "Cara", role: "Designer", time_zone: "America/New_York" },
  ],
  holidays: [
    { day: "2027-03-26", name: "Good Friday" },
    { day: "2027-03-29", name: "Easter Monday" },
  ],
  projects: [
    { ...MADE, id: "project_1", name: "Alpha", description: "" },
    { ...MADE, id: "project_2", name: "Beta", description: "" },
  ],
  tasks: [],
  comments: [],
};

/** A task for the data of a reset; what is not given is as plain as can be. */
export function task(number: number, given: Partial<Data["tasks"][number]> = {}) {
  return {
    ...MADE,
    id: `task_${String(number)}`,
    project_id: "project_1",
    title: `Task ${String(number)}`,
    description: "",
    owner_email: null,
    state: "TODO" as const,
    due_date: null,
    work_days: 1,
    blocked_by: [],
    changed_by: MADE.created_by,
    changed_at: MADE.created_at,
    ...given,
  };
}

export interface Answer {
  status: number;
  data?: Fields | null;
  errors?: {
    message: string;
    path?: (string | number)[];
    extensions: { code: string; [detail: string]: unknown };
  }[];
}

/** The state, dates and links of a task, enough for most tests. */
export const TASK = `id title description state dueDate workDays blocked overdue
  project { id } owner { email } blockedBy { nodes { id } } blocks { nodes { id } }
  changedBy { email } changedAt`;
const CHANGE = `task { ${TASK} } moved { task { id } from to }`;
const ANSWERS = {
  createProject: "id name description lead { email } createdBy { email } createdAt",
  createTask: CHANGE,
  updateTask: CHANGE,
  moveTask: CHANGE,
  addBlocker: CHANGE,
  removeBlocker: CHANGE,
  addComment: "id text author { email } createdAt task { id }",
};

async function listening(server: Server): Promise<string> {
  server.listen(0, "127.0.0.1");
  await once(server, "listening");
  return `http://127.0.0.1:${String((server.address() as AddressInfo).port)}`;
}

export class App {
  readonly database: Database;
  readonly apiUrl: string;
  readonly controlsUrl: string;
  /** The connection string of the role that only reads. */
  readonly readerUrl: string;
  /** The real clock's stand-in for sign-in, in milliseconds, moved by hand. */
  readonly clock: { at: number };
  token = "";

  constructor(
    database: Database,
    apiUrl: string,
    controlsUrl: string,
    readerUrl: string,
    clock: { at: number },
  ) {
    this.database = database;
    this.apiUrl = apiUrl;
    this.controlsUrl = controlsUrl;
    this.readerUrl = readerUrl;
    this.clock = clock;
  }

  /** A request for a token with these form fields. */
  askToken(form: Record<string, string>, headers: Record<string, string> = {}) {
    return fetch(`${this.apiUrl}/oauth/token`, {
      method: "POST",
      headers,
      body: new URLSearchParams(form),
    });
  }

  async signIn(): Promise<void> {
    const answer = await this.askToken({
      grant_type: "client_credentials",
      client_id: CLIENT.id,
      client_secret: CLIENT.secret,
    });
    assert.equal(answer.status, 200);
    this.token = ((await answer.json()) as { access_token: string }).access_token;
  }

  /** Any GraphQL request, signed in with `this.token`. */
  async graphql(query: string, variables: Fields = {}): Promise<Answer> {
    const answer = await fetch(`${this.apiUrl}/graphql`, {
      method: "POST",
      headers: { authorization: `Bearer ${this.token}`, "content-type": "application/json" },
      body: JSON.stringify({ query, variables }),
    });
    return { status: answer.status, ...((await answer.json()) as Omit<Answer, "status">) };
  }

  /** One mutation by its name, with a wide answer. */
  change(name: keyof typeof ANSWERS, input: Fields): Promise<Answer> {
    const type = name.endsWith("Blocker")
      ? "Blocker"
      : `${name.charAt(0).toUpperCase()}${name.slice(1)}`;
    return this.graphql(
      `mutation ($input: ${type}Input!) { ${name}(input: $input) { ${ANSWERS[name]} } }`,
      { input },
    );
  }

  /** A change that has to work: what the mutation's field answers. */
  async done(name: keyof typeof ANSWERS, input: Fields): Promise<Fields> {
    const { errors, data } = await this.change(name, input);
    assert.equal(errors, undefined);
    return data?.[name] as Fields;
  }

  /** A change that has to be refused: its code and details. */
  async refused(name: keyof typeof ANSWERS, input: Fields) {
    const { errors, data } = await this.change(name, input);
    assert.ok(errors?.[0], `${name} was not refused: ${JSON.stringify(data)}`);
    return errors[0].extensions;
  }

  async control(method: string, path: string, body?: unknown) {
    const answer = await fetch(this.controlsUrl + path, {
      method,
      ...(body !== undefined && { body: JSON.stringify(body) }),
    });
    return { status: answer.status, body: (await answer.json()) as Fields };
  }

  /** The small data with these parts replaced, such as { tasks: [task(1), task(2)] }. */
  async reset(parts: Partial<Data> = {}): Promise<void> {
    const { status, body } = await this.control("POST", "/reset", { ...SMALL, ...parts });
    assert.equal(status, 200, JSON.stringify(body));
  }

  happen(name: string, given: Fields = {}) {
    return this.control("POST", "/happen", { name, ...given });
  }

  async changes(): Promise<Change[]> {
    const { body } = await this.control("GET", "/changes");
    return body.changes as Change[];
  }

  /** Runs SQL as the role that only reads. */
  async sql(text: string): Promise<Fields[]> {
    const client = new pg.Client(this.readerUrl);
    await client.connect();
    try {
      return (await client.query<Fields>(text)).rows;
    } finally {
      await client.end();
    }
  }
}

async function asOwner(...statements: string[]): Promise<void> {
  const client = new pg.Client(OWNER);
  await client.connect();
  for (const statement of statements) await client.query(statement);
  await client.end();
}

/** An app that stops and takes its database along when the test ends. */
export async function start(test: TestContext, data: unknown = SMALL): Promise<App> {
  const name = `test_${randomBytes(6).toString("hex")}`;
  await asOwner(`CREATE DATABASE ${name}`);
  const [owner, reader] = [new URL(OWNER), new URL(OWNER)];
  owner.pathname = reader.pathname = `/${name}`;
  reader.username = name;
  reader.password = "test-reader";
  const database = new Database(owner.href, { name, password: "test-reader" });
  const clock = { at: 1_000_000_000 };
  const signin = new SignIn(database, CLIENT.id, CLIENT.secret, () => clock.at);
  const servers = [api(database, signin), controls(database, signin, data)] as const;
  test.after(async () => {
    for (const server of servers) {
      server.close();
      server.closeAllConnections();
    }
    await database.close();
    await asOwner(`DROP DATABASE ${name} WITH (FORCE)`, `DROP ROLE IF EXISTS ${name}`);
  });
  await open(database, data);
  const [first, second] = [await listening(servers[0]), await listening(servers[1])];
  const app = new App(database, first, second, reader.href, clock);
  await app.signIn();
  return app;
}
