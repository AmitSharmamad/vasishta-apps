/** The database itself: what the role that only reads can't do, changes at once, and a restart. */
import assert from "node:assert/strict";
import test from "node:test";
import pg from "pg";
import { open } from "../src/start.ts";
import { SMALL, start, task } from "./app.ts";
import { ownerUrl, reader } from "./ask.ts";

test("the reader can select the app's tables and nothing else", async (t) => {
  const app = await start(t, { ...SMALL, tasks: [task(1), task(2, { blocked_by: ["task_1"] })] });
  for (const table of ["people", "holidays", "projects", "tasks", "blockers", "app_time"]) {
    assert.ok((await app.sql(`SELECT * FROM ${table}`)).length > 0, table);
  }
  assert.deepEqual(await app.sql("SELECT fold('Atlântico') AS found"), [{ found: "atlantico" }]);
  const refused = [
    "INSERT INTO holidays VALUES ('2027-05-01', 'May')",
    "UPDATE tasks SET title = 'x'",
    "DELETE FROM comments",
    "TRUNCATE tasks",
    "SELECT * FROM tasks FOR UPDATE",
    "CREATE TABLE mine (id integer)",
    "CREATE TEMP TABLE mine (id integer)",
    "CREATE SCHEMA mine",
    "SELECT lo_create(0)",
    "SELECT lo_from_bytea(0, 'x')",
    "SELECT * FROM kept.tokens",
    "SELECT * FROM kept.requests",
    "SELECT * FROM kept.start",
    "SELECT * FROM kept.records",
    "SELECT rolpassword FROM pg_authid",
    "SELECT pg_read_file('/etc/passwd')",
  ];
  for (const text of refused) {
    await assert.rejects(app.sql(text), { code: "42501" }, text);
  }
});

test("the reader's statements end after 10 seconds, also if it raises its limit", async (t) => {
  const app = await start(t);
  const from = Date.now();
  const cut = { code: "57014" };
  await Promise.all([
    assert.rejects(app.sql("SELECT pg_sleep(20)"), cut),
    assert.rejects(app.sql("SET statement_timeout = 0; SELECT pg_sleep(20)"), cut),
  ]);
  const took = Date.now() - from;
  assert.ok(took >= 9_900 && took < 12_500, `${String(took)} ms`);
});

test("statements sent together have 10 seconds each, and 10 to 12 in all", async (t) => {
  const app = await start(t);
  const from = Date.now();
  await Promise.all([
    app.sql("SELECT pg_sleep(4); SELECT pg_sleep(4)"),
    assert.rejects(app.sql("SELECT pg_sleep(7); SELECT pg_sleep(7)"), { code: "57014" }),
  ]);
  const took = Date.now() - from;
  assert.ok(took >= 9_900 && took < 12_500, `${String(took)} ms`);
});

test("accents fold away in every alphabet that writes them apart", async (t) => {
  const app = await start(t, { ...SMALL, tasks: [task(1, { title: "Новый Йод" })] });
  const [found] = await app.sql("SELECT fold('Йё Ά ß Ø Ł Æ 한') AS text");
  assert.equal(found?.text, "ие α ss o l ae 한".normalize("NFC"));
  const { data } = await app.graphql('{ tasks(filter: {search: "иод"}) { totalCount } }');
  assert.deepEqual(data, { tasks: { totalCount: 1 } });
});

test("a reset puts back a password the reader changed", async (t) => {
  const app = await start(t);
  const name = pg.escapeIdentifier(new URL(app.readerUrl).username);
  await app.sql(`ALTER ROLE ${name} PASSWORD 'mine'`);
  await assert.rejects(app.sql("SELECT 1"));
  await app.reset();
  assert.equal((await app.sql("SELECT 1")).length, 1);
});

test("links made at the same time never close a circle", async (t) => {
  const app = await start(t);
  for (let round = 0; round < 5; round += 1) {
    await app.reset({ tasks: [1, 2, 3, 4].map((number) => task(number)) });
    const links = [1, 2, 3, 4].map((number) =>
      app.change("addBlocker", {
        taskId: `task_${String(number)}`,
        blockerId: `task_${String((number % 4) + 1)}`,
      }),
    );
    const codes = (await Promise.all(links)).map((one) => one.errors?.[0]?.extensions.code);
    assert.deepEqual(codes.sort(), ["CIRCLE", undefined, undefined, undefined]);
  }
});

test("the same request sent many times at once makes one task", async (t) => {
  const app = await start(t);
  const input = { projectId: "project_1", title: "Once", requestId: "r1" };
  const made = await Promise.all(Array.from({ length: 12 }, () => app.done("createTask", input)));
  for (const one of made) assert.deepEqual(one, made[0]);
  assert.equal((await app.sql("SELECT FROM tasks")).length, 1);
  const other = await app.refused("createTask", { ...input, title: "Other" });
  assert.equal(other.code, "REQUEST_ID_USED");
});

test("a start on a filled database keeps its data, time and sign-ins", async (t) => {
  const app = await start(t);
  await app.done("createTask", { projectId: "project_1", title: "Stays" });
  await app.control("PUT", "/time", { now: "2027-03-23T08:00:00Z" });
  const before = await app.changes();
  await open(app.database, { ...SMALL, projects: [] });
  assert.deepEqual(await app.changes(), before);
  assert.deepEqual((await app.control("GET", "/health")).body, { now: "2027-03-23T08:00:00Z" });
  assert.equal((await app.graphql("{ me { email } }")).status, 200);
});

test("a connection lost in the middle of a change saves nothing, and the app goes on", async (t) => {
  const app = await start(t, { ...SMALL, tasks: [task(1)] });
  const owner = await reader(t, app, ownerUrl(app));
  const other = await reader(t, app, ownerUrl(app));
  const input = { taskId: "task_1", title: "New", requestId: "r1" };
  await owner.query("BEGIN; SELECT FROM app_time FOR UPDATE");
  const refused = app.refused("updateTask", input);
  let ended = 0;
  while (ended === 0) {
    const { rowCount } = await other.query(
      `SELECT pg_terminate_backend(pid) FROM pg_stat_activity
       WHERE datname = current_database() AND wait_event_type = 'Lock'`,
    );
    ended = rowCount ?? 0;
  }
  assert.equal((await refused).code, "INTERNAL");
  await owner.query("ROLLBACK");
  assert.deepEqual(await app.changes(), []);
  await app.done("updateTask", input);
});

test("a query or change whose client has left ends and gives its connection back", async (t) => {
  const first = { due_date: "2027-03-23" };
  const tasks = [task(1, first), task(2, first), task(3), task(4)].map((one, at) =>
    at < 2 ? one : { ...one, blocked_by: ["task_1", "task_2"] },
  );
  const app = await start(t, { ...SMALL, tasks });
  // Each step there and back doubles the tasks twice, so the answer would never be whole.
  const steps = Array.from(
    { length: 40 },
    (...[, at]) =>
      `fragment F${String(at)} on Task { blocks { nodes { blockedBy { nodes { ...F${String(at + 1)} } } } } }`,
  );
  const fragments = `${steps.join(" ")} fragment F40 on Task { id }`;
  const change = `updateTask(input: {taskId: "task_1", title: "New"}) { task { ...F0 } }`;
  const asked = [
    `mutation { ${change} }`,
    ...Array<string>(9).fill(`{ task(id: "task_1") { ...F0 } }`),
  ];
  const left = asked.map((query) =>
    fetch(`${app.apiUrl}/graphql`, {
      method: "POST",
      headers: { authorization: `Bearer ${app.token}` },
      body: JSON.stringify({ query: `${query} ${fragments}` }),
      signal: AbortSignal.timeout(1_000),
    }),
  );
  for (const answer of await Promise.allSettled(left)) assert.equal(answer.status, "rejected");
  const health = await fetch(`${app.controlsUrl}/health`, { signal: AbortSignal.timeout(5_000) });
  assert.equal(health.status, 200);
  assert.deepEqual(await app.changes(), []);
  await app.done("updateTask", { taskId: "task_1", title: "Newer" });
});

test("a change of the role that is never committed holds up no reset", async (t) => {
  const app = await start(t);
  const role = pg.escapeIdentifier(new URL(app.readerUrl).username);
  const client = await reader(t, app);
  // Ends the wait, and so the test, where the reset itself does not.
  const late = setTimeout(() => void client.end(), 8_000);
  await client.query(`BEGIN; ALTER ROLE ${role} SET statement_timeout = 0`);
  const from = Date.now();
  await app.reset();
  clearTimeout(late);
  assert.ok(Date.now() - from < 5_000);
  assert.deepEqual(await app.sql("SHOW statement_timeout"), [{ statement_timeout: "10s" }]);
});

test("the reader can run no block that catches its own cancellation", async (t) => {
  const app = await start(t);
  const block = `DO $$ BEGIN PERFORM pg_sleep(1); EXCEPTION WHEN query_canceled THEN END $$`;
  await assert.rejects(app.sql(block), { code: "42501" });
});
