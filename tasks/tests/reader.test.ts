/** The database role that only reads: what it sees, what it can't do, and its limits. */
import assert from "node:assert/strict";
import test, { type TestContext } from "node:test";
import pg from "pg";
import { open } from "../src/start.ts";
import { SMALL, start, task } from "./app.ts";
import { BEN, forward, list, ownerUrl, reader, THREE } from "./ask.ts";
import { plain } from "./model.ts";

const TABLES = ["app_time", "blockers", "comments", "holidays", "people", "projects", "tasks"];
const DENIED = { code: "42501" };
const CUT = { code: "57014" };

test("database_the role has the right to read seven tables and to nothing more", async (t) => {
  const app = await start(t);
  const role = new URL(app.readerUrl).username;
  const client = await reader(t, app, ownerUrl(app));
  const rights = async (right: string) => {
    const { rows } = await client.query<{ name: string }>(
      `SELECT relname AS name FROM pg_class JOIN pg_namespace space ON space.oid = relnamespace
       WHERE nspname NOT IN ('pg_catalog', 'information_schema', 'pg_toast')
         AND relkind IN ('r', 'v', 'm', 'p', 'f')
         AND has_schema_privilege($1, space.oid, 'USAGE')
         AND has_table_privilege($1, pg_class.oid, $2)
       ORDER BY 1`,
      [role, right],
    );
    return rows.map((one) => one.name);
  };
  assert.deepEqual(await rights("SELECT"), TABLES);
  for (const right of ["INSERT", "UPDATE", "DELETE", "TRUNCATE", "TRIGGER", "REFERENCES"]) {
    assert.deepEqual(await rights(right), [], right);
  }
  const { rows } = await client.query(
    `SELECT rolsuper, rolcreaterole, rolcreatedb, rolreplication, rolbypassrls, rolconnlimit,
       (SELECT count(*)::int FROM pg_auth_members WHERE member = pg_roles.oid) AS groups,
       has_database_privilege(rolname, current_database(), 'CREATE') AS makes,
       has_database_privilege(rolname, current_database(), 'TEMP') AS temporary
     FROM pg_roles WHERE rolname = $1`,
    [role],
  );
  assert.deepEqual(rows, [
    {
      rolsuper: false,
      rolcreaterole: false,
      rolcreatedb: false,
      rolreplication: false,
      rolbypassrls: false,
      rolconnlimit: 10,
      groups: 0,
      makes: false,
      temporary: false,
    },
  ]);
});

test("database_writing is refused also in a session that asks for it", async (t) => {
  const app = await start(t, { ...SMALL, tasks: THREE });
  const client = await reader(t, app);
  await client.query("SET default_transaction_read_only = off");
  const writes = TABLES.flatMap((table) => [
    `DELETE FROM ${table}`,
    `INSERT INTO ${table} DEFAULT VALUES`,
    `TRUNCATE ${table}`,
    `LOCK TABLE ${table} IN EXCLUSIVE MODE`,
    `COMMENT ON TABLE ${table} IS 'x'`,
    `DROP TABLE ${table}`,
    `ALTER TABLE ${table} ADD mine integer`,
  ]);
  const others = [
    "UPDATE app_time SET now = now",
    "CREATE FUNCTION mine() RETURNS integer LANGUAGE sql AS 'SELECT 1'",
    "CREATE VIEW mine AS SELECT 1",
    "SELECT 1 AS one INTO mine",
    "SELECT 1 AS one INTO TEMP mine",
    "CREATE ROLE mine",
    "CREATE DATABASE mine",
    "SET ROLE tasks",
    "COPY (SELECT 1) TO PROGRAM 'true'",
    "COPY (SELECT 1) TO '/tmp/mine'",
    "SELECT pg_ls_dir('.')",
  ];
  for (const text of [...writes, ...others]) {
    // LOCK needs a transaction, which CREATE DATABASE can't have.
    if (text.startsWith("LOCK")) await client.query("BEGIN");
    await assert.rejects(client.query(text), DENIED, text);
    if (text.startsWith("LOCK")) await client.query("ROLLBACK");
  }
  assert.deepEqual(await app.changes(), []);
});

test("database_the role reaches no other database", async (t) => {
  const app = await start(t);
  for (const name of ["postgres", "template1"]) {
    const url = new URL(app.readerUrl);
    url.pathname = `/${name}`;
    const client = new pg.Client(url.href);
    await assert.rejects(client.connect(), DENIED);
  }
});

test("database_every table and column has a comment", async (t) => {
  const app = await start(t);
  const bare = await app.sql(`
    SELECT relname AS name, '' AS column FROM pg_class
    WHERE relnamespace = 'public'::regnamespace AND relkind IN ('r', 'v')
      AND coalesce(obj_description(oid, 'pg_class'), '') = ''
    UNION ALL
    SELECT relname, attname FROM pg_class JOIN pg_attribute ON attrelid = pg_class.oid
    WHERE relnamespace = 'public'::regnamespace AND relkind IN ('r', 'v') AND attnum > 0
      AND NOT attisdropped AND coalesce(col_description(pg_class.oid, attnum), '') = ''`);
  assert.deepEqual(bare, []);
  const tables = await app.sql(`SELECT table_name AS name FROM information_schema.tables
    WHERE table_schema = 'public' ORDER BY 1`);
  assert.deepEqual(
    tables.map((one) => one.name),
    TABLES,
  );
});

test("database_app_time has the app's time and its date in Berlin", async (t) => {
  const app = await start(t);
  const times = [
    ["2027-03-22T22:59:59Z", "2027-03-22"],
    ["2027-03-22T23:00:00Z", "2027-03-23"],
    ["2027-06-30T22:00:00Z", "2027-07-01"],
  ] as const;
  for (const [now, today] of times) {
    await forward(app, now);
    const rows = await app.sql("SELECT now, today::text FROM app_time");
    assert.deepEqual(rows, [{ now: new Date(now), today }]);
  }
});

test("database_fold compares as search does", async (t) => {
  const words = ["Straße", "STRASSE", "Łódź", "Ørsted", "Ångström", "İstanbul", "ΣΊΣΥΦΟΣ", "Ñandú"];
  const tasks = words.map((title, place) => task(place + 1, { title }));
  const app = await start(t, { ...SMALL, tasks });
  for (const word of [...words, "strasse", "lodz", "orsted", "angstrom", "istanbul", "nandu"]) {
    const rows = await app.sql(`SELECT id FROM tasks
      WHERE strpos(fold(title), fold(${pg.escapeLiteral(word)})) > 0 ORDER BY number`);
    const found = await list(app, `tasks(filter: {search: "${word}"})`);
    assert.deepEqual(found.nodes, rows, word);
  }
  const folded = await app.sql("SELECT fold('Ångström ÉÜñç') AS text");
  assert.deepEqual(folded, [{ text: "angstrom eunc" }]);
});

test("rule_35_fold takes every accent off a Latin letter", async (t) => {
  const app = await start(t);
  const letters = Array.from({ length: 0x1f00 - 0xc0 }, (_, place) =>
    String.fromCodePoint(0xc0 + place),
  ).filter((letter) => {
    const [base = "", mark] = letter.normalize("NFD");
    return mark !== undefined && base <= "z" && letter.normalize("NFC") === letter;
  });
  assert.ok(letters.length > 400);
  const [found] = await app.sql(`SELECT fold(${pg.escapeLiteral(letters.join(""))}) AS text`);
  assert.equal(found?.text, plain(letters.join("")));
});

test("database_the role has ten connections and no more", async (t) => {
  const app = await start(t);
  for (let count = 0; count < 10; count += 1) await reader(t, app);
  const more = new pg.Client(app.readerUrl);
  await assert.rejects(more.connect(), { code: "53300" });
  // The app itself is not held up by them.
  await app.done("createTask", { projectId: "project_1", title: "x" });
  await app.reset();
});

async function took(work: () => Promise<unknown>): Promise<number> {
  const from = performance.now();
  await work();
  return (performance.now() - from) / 1000;
}

test("database_a statement has 10 seconds, or 12 if the session raised its limit", async (t) => {
  const app = await start(t);
  const raised = async () => {
    const client = await reader(t, app);
    await client.query("SET statement_timeout = 0");
    return client;
  };
  const [plain, idle, apart, whole, held] = [
    await reader(t, app),
    await reader(t, app),
    await raised(),
    await raised(),
    await raised(),
  ];
  const sleep = (seconds: number) => `SELECT pg_sleep(${String(seconds)})`;
  const [first, , , second, third] = await Promise.all([
    took(() => assert.rejects(plain.query(sleep(30)), CUT)),
    new Promise((done) => setTimeout(done, 13_000)).then(() => idle.query("SELECT 1")),
    apart.query(sleep(7)).then(() => apart.query(sleep(7))),
    took(() => assert.rejects(whole.query(`${sleep(7)}; ${sleep(7)}`), CUT)),
    held.query("BEGIN").then(() => took(() => assert.rejects(held.query(sleep(30)), CUT))),
  ]);
  for (const seconds of [first, second, third]) {
    assert.ok(seconds > 9.9 && seconds < 12.3, String([first, second, third]));
  }
  assert.ok(first < 10.5, String(first));
});

/** Changes the role's settings as the role itself, and sees that a reset undoes it. */
async function putBack(t: TestContext, change: (role: string) => string[]): Promise<void> {
  const app = await start(t);
  const limit = async () => {
    const client = await reader(t, app);
    const { rows } = await client.query<{ limit: string }>(
      "SELECT current_setting('statement_timeout') AS limit",
    );
    return rows[0]?.limit;
  };
  assert.equal(await limit(), "10s");
  for (const statement of change(new URL(app.readerUrl).username)) await app.sql(statement);
  assert.equal(await limit(), "0");
  await app.reset();
  assert.equal(await limit(), "10s");
}

test("database_a reset puts back the limit the role changed for itself", async (t) => {
  await putBack(t, (role) => [`ALTER ROLE ${role} SET statement_timeout = 0`]);
});

test("database_a reset puts back the limit the role changed for this database", async (t) => {
  // In a test the role and the database have the same name.
  await putBack(t, (role) => [`ALTER ROLE ${role} IN DATABASE ${role} SET statement_timeout = 0`]);
});

test("database_a start puts back the password and the limit", async (t) => {
  const app = await start(t);
  const role = new URL(app.readerUrl).username;
  await app.sql(`ALTER ROLE ${role} SET statement_timeout = 0`);
  await app.sql(`ALTER ROLE ${role} PASSWORD 'mine'`);
  await assert.rejects(app.sql("SELECT 1"));
  await open(app.database, SMALL);
  assert.deepEqual(await app.sql("SHOW statement_timeout"), [{ statement_timeout: "10s" }]);
});

test("database_an open transaction of the role holds up no change and no reset", async (t) => {
  const app = await start(t, { ...SMALL, tasks: THREE });
  const client = await reader(t, app);
  await client.query("BEGIN ISOLATION LEVEL REPEATABLE READ");
  for (const table of TABLES) await client.query(`SELECT * FROM ${table}`);
  const seconds = await took(async () => {
    await app.done("updateTask", { taskId: "task_1", title: "x", ownerEmail: BEN });
    await forward(app, "2027-03-23T08:00:00Z");
    await app.reset();
  });
  assert.ok(seconds < 5, String(seconds));
});

test("database_locks that anyone may take do not stop the app", async (t) => {
  const app = await start(t, { ...SMALL, tasks: THREE });
  const client = await reader(t, app);
  await client.query("BEGIN");
  for (const table of TABLES) await client.query(`LOCK TABLE ${table} IN ACCESS SHARE MODE`);
  await client.query("SELECT pg_advisory_lock(number) FROM generate_series(0, 100) AS number");
  const seconds = await took(async () => {
    await app.done("updateTask", { taskId: "task_1", title: "x" });
    await app.reset();
  });
  assert.ok(seconds < 5, String(seconds));
});
