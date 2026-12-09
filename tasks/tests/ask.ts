/** What the tests of the rules share: reading everything the app holds, in the form of its data. */
import assert from "node:assert/strict";
import { type TestContext } from "node:test";
import pg from "pg";
import { type App, type Fields, TASK, task } from "./app.ts";
import { byNumber, type Kept } from "./model.ts";

export const ANN = "ann@test.example";
export const BEN = "ben@test.example";
export const CARA = "cara@test.example";
/** The time in SMALL. */
export const NOW = "2027-03-22T08:00:00Z";

/** A chain, a gap and a closed task, for tests that need no more than something to act on. */
export const THREE = [
  task(1, { due_date: "2027-03-23" }),
  task(2, { due_date: "2027-03-24", blocked_by: ["task_1"] }),
  task(3, { due_date: "2027-03-24", state: "DONE" }),
];

export interface Page {
  nodes: Fields[];
  edges: { cursor: string; node: Fields }[];
  pageInfo: { hasNextPage: boolean; endCursor: string | null };
  totalCount: number;
}
function wide(asked: string): string {
  return `nodes { ${asked} } edges { cursor node { ${asked} } }
    pageInfo { hasNextPage endCursor } totalCount`;
}

const AT = `'YYYY-MM-DD"T"HH24:MI:SS"Z"'`;
const at = (column: string) => `to_char(${column} AT TIME ZONE 'UTC', ${AT}) AS ${column}`;
const PROJECTS = `SELECT id, name, description, lead_email, created_by, ${at("created_at")}
  FROM projects ORDER BY number`;
const TASKS = `SELECT id, project_id, title, description, owner_email, state, due_date::text,
  work_days, ARRAY(SELECT blocked_by_id FROM blockers WHERE task_id = tasks.id) AS blocked_by,
  created_by, ${at("created_at")}, changed_by, ${at("changed_at")} FROM tasks ORDER BY number`;
const COMMENTS = `SELECT id, task_id, author_email, text, ${at("created_at")}
  FROM comments ORDER BY number`;

/** The connection string of the database's owner, as which the app itself works. */
export function ownerUrl(app: App): string {
  const given = process.env.TASKS_TEST_DATABASE;
  const url = new URL(given ?? "postgres://tasks:tasks-test-owner@127.0.0.1:4308/tasks");
  url.pathname = new URL(app.readerUrl).pathname;
  return url.href;
}

/** A connection of the role that only reads, closed when the test ends. */
export async function reader(test: TestContext, app: App, url = app.readerUrl) {
  const client = new pg.Client(url);
  // A connection that the app cuts off must not end the tests.
  client.on("error", () => undefined);
  await client.connect();
  test.after(() => client.end());
  return client;
}

/** All that the database holds, read as the role that only reads. */
export async function stored(client: pg.Client): Promise<Kept> {
  const tasks = (await client.query<Kept["tasks"][number]>(TASKS)).rows;
  for (const one of tasks) one.blocked_by.sort(byNumber);
  return {
    projects: (await client.query<Kept["projects"][number]>(PROJECTS)).rows,
    tasks,
    comments: (await client.query<Kept["comments"][number]>(COMMENTS)).rows,
  };
}

/** The starting records with GET /changes put on top of them. */
export async function rebuilt(app: App, from: Kept): Promise<Kept> {
  const found = { project: [...from.projects], task: [...from.tasks], comment: [...from.comments] };
  for (const { kind, id, change, before, after } of await app.changes()) {
    const records = found[kind as keyof typeof found] as unknown as Fields[];
    const place = records.findIndex((one) => one.id === id);
    assert.equal(change, place === -1 ? "added" : "changed");
    assert.deepEqual(before, place === -1 ? null : records[place]);
    assert.ok(after);
    assert.notDeepEqual(before, after);
    if (place === -1) records.push(after);
    else records[place] = after;
  }
  return { projects: found.project, tasks: found.task, comments: found.comment };
}

/** A list by its call, such as tasks(first: 2), with the same asked of each node. */
export async function list(app: App, call: string, asked = "id"): Promise<Page> {
  const { data, errors } = await app.graphql(`{ found: ${call} { ${wide(asked)} } }`);
  assert.equal(errors, undefined, call);
  return data?.found as Page;
}

/** A list inside a task, such as comments(first: 2). */
export async function listOf(app: App, id: string, call: string): Promise<Page> {
  const { data, errors } = await app.graphql(
    `{ task(id: "${id}") { found: ${call} { ${wide("id")} } } }`,
  );
  assert.equal(errors, undefined, call);
  return (data?.task as { found: Page }).found;
}

export function ids(page: Page): unknown[] {
  return page.nodes.map((node) => node.id);
}

/** The code of a query's first error, if it has one. */
export async function codeOf(app: App, query: string): Promise<string | undefined> {
  return (await app.graphql(query)).errors?.[0]?.extensions.code;
}

/** The moved tasks of a mutation's answer, as [id, from, to]. */
export function movedIn(answer: Fields): string[][] {
  const moved = answer.moved as { task: { id: string }; from: string; to: string }[];
  return moved.map((one) => [one.task.id, one.from, one.to]);
}

/** One task as the API shows it. */
export async function shown(app: App, id: string): Promise<Fields> {
  const { data, errors } = await app.graphql(`{ task(id: "${id}") { ${TASK} } }`);
  assert.equal(errors, undefined);
  return data?.task as Fields;
}

/** Puts the app's time forward. */
export async function forward(app: App, now: string): Promise<void> {
  assert.deepEqual(await app.control("PUT", "/time", { now }), { status: 200, body: { now } });
}

/** The status and code of a refusal by the test controls. */
export function refusal(answer: { status: number; body: Fields }) {
  return [answer.status, (answer.body.error as { code: string } | undefined)?.code];
}
