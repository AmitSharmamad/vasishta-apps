/** The starting data, loaded through the rules, and what has changed since. */
import { Board, byNumber, type State } from "./board.ts";
import { type Database, type Queries } from "./database.ts";
import { isMoment, WorkingDays } from "./days.ts";
import { Refused } from "./errors.ts";
import { shaped } from "./shapes.ts";
import { tidy } from "./texts.ts";

interface Made {
  id: string;
  created_at: string;
}

export interface Data {
  now: { local: string; time_zone: string };
  user: string;
  people: { email: string; name: string; role: string; time_zone: string }[];
  holidays: { day: string; name: string }[];
  projects: (Made & {
    name: string;
    description: string;
    lead_email?: string | null;
    created_by: string;
  })[];
  tasks: (Made & {
    project_id: string;
    title: string;
    description: string;
    owner_email?: string | null;
    state: State;
    due_date?: string | null;
    work_days: number;
    blocked_by: string[];
    created_by: string;
    changed_by: string;
    changed_at: string;
  })[];
  comments: (Made & { task_id: string; author_email: string; text: string })[];
}

export interface Change {
  kind: string;
  id: string;
  change: "added" | "changed" | "deleted";
  before: Record<string, unknown> | null;
  after: Record<string, unknown> | null;
}

/** The largest number that an id in the database can have. */
const MOST = 2_147_483_647;

function check(fits: boolean, message: string): void {
  if (!fits) throw new Refused("MALFORMED", message);
}

function checkOnce(values: string[], what: string): void {
  const seen = new Set<string>();
  for (const value of values) {
    check(!seen.has(value), `${what} '${value}' is given twice`);
    seen.add(value);
  }
}

function checkIds(kind: string, ids: string[]): void {
  for (const id of ids) {
    const number = Number(id.slice(kind.length + 1));
    const fits = Number.isInteger(number) && number >= 1 && number <= MOST;
    check(fits && id === `${kind}_${String(number)}`, `'${id}' must be like ${kind}_12`);
  }
  checkOnce(ids, "the id");
}

function checkZone(name: string): void {
  try {
    new Intl.DateTimeFormat("en", { timeZone: name });
  } catch {
    throw new Refused("MALFORMED", `'${name}' is not a time zone`);
  }
}

/** The data with its texts as they are stored, or a refusal if it breaks a rule. */
function checked(data: Data, now: string): Data {
  const projects = data.projects.map((one) => ({
    ...one,
    name: tidy("name", one.name),
    description: tidy("description", one.description),
  }));
  const tasks = data.tasks.map((one) => ({
    ...one,
    title: tidy("title", one.title),
    description: tidy("description", one.description),
    owner_email: one.owner_email ?? null,
    due_date: one.due_date ?? null,
    blocked_by: one.blocked_by.toSorted(byNumber),
  }));
  const comments = data.comments.map((one) => ({ ...one, text: tidy("text", one.text) }));

  for (const text of [...data.people, ...data.holidays].flatMap((one) => Object.values(one))) {
    check(
      text.isWellFormed() && !text.includes("\u0000"),
      "people and holidays can't have half characters or U+0000",
    );
  }
  for (const person of data.people) checkZone(person.time_zone);
  checkOnce(
    data.people.map((one) => one.email),
    "the person",
  );
  checkOnce(
    data.holidays.map((one) => one.day),
    "the holiday",
  );
  for (const [kind, made] of Object.entries({
    project: projects,
    task: tasks,
    comment: comments,
  })) {
    checkIds(
      kind,
      made.map((one) => one.id),
    );
    for (const one of made) check(one.created_at <= now, `${one.id} is made after now`);
  }
  for (const task of tasks) {
    checkOnce(task.blocked_by, `${task.id}: the blocker`);
    check(task.changed_at >= task.created_at, `${task.id} is changed before it is made`);
    check(task.changed_at <= now, `${task.id} is changed after now`);
  }

  const board = new Board(
    data.people.map((one) => one.email),
    projects.map((one) => one.id),
    new WorkingDays(data.holidays.map((one) => one.day)),
    tasks,
  );
  board.person(data.user);
  for (const project of projects) {
    board.person(project.created_by);
    if (typeof project.lead_email === "string") board.person(project.lead_email);
  }
  for (const task of tasks) {
    board.person(task.created_by);
    board.person(task.changed_by);
  }
  board.check();
  const made = new Map(tasks.map((task) => [task.id, task.created_at]));
  for (const comment of comments) {
    board.person(comment.author_email);
    board.task(comment.task_id);
    const after = comment.created_at >= (made.get(comment.task_id) ?? "");
    check(after, `${comment.id} is written before its task is made`);
  }
  return { ...data, projects, tasks, comments };
}

async function fill(queries: Queries, table: string, columns: string, rows: object[]) {
  await queries.rows(
    `INSERT INTO ${table} (${columns})
     SELECT ${columns} FROM jsonb_populate_recordset(NULL::${table}, $1::jsonb)`,
    [JSON.stringify(rows)],
  );
}

async function moment(queries: Queries, { local, time_zone }: Data["now"]): Promise<string> {
  check(isMoment(`${local}Z`), "now.local must be like 2027-03-22T09:00:00");
  checkZone(time_zone);
  // Only a full name means the same to Postgres as elsewhere: it takes +02:00 as west of Greenwich.
  const [found] = await queries.rows<{ now: string }>(
    `SELECT kept.shown($1::timestamp AT TIME ZONE name) AS now FROM pg_timezone_names
     WHERE name = $2`,
    [local, time_zone],
  );
  if (!found) throw new Refused("MALFORMED", "now.time_zone must be a name like Europe/Berlin");
  return found.now;
}

/** Puts this data in place of everything but the sign-ins. */
export async function load(queries: Queries, given: unknown): Promise<void> {
  const asked = shaped("Data", given) as Data;
  const now = await moment(queries, asked.now);
  await queries.rows(
    "INSERT INTO app_time (now) VALUES ($1) ON CONFLICT (only_row) DO UPDATE SET now = excluded.now",
    [now],
  );
  const data = checked(asked, now);
  await queries.rows(`
    DELETE FROM comments; DELETE FROM blockers; DELETE FROM tasks; DELETE FROM projects;
    DELETE FROM holidays; DELETE FROM people; DELETE FROM kept.requests; DELETE FROM kept.start;
  `);
  const people = data.people.map((one) => ({ ...one, is_me: one.email === data.user }));
  const links = data.tasks.flatMap((task) =>
    task.blocked_by.map((blocker) => ({ task_id: task.id, blocked_by_id: blocker })),
  );
  await fill(queries, "people", "email, name, role, time_zone, is_me", people);
  await fill(queries, "holidays", "day, name", data.holidays);
  const ofProjects = "id, name, description, lead_email, created_by, created_at";
  await fill(queries, "projects", ofProjects, data.projects);
  const [twin] = await queries.rows<{ ids: string }>(
    "SELECT string_agg(id, ' and ') AS ids FROM projects GROUP BY fold(name) HAVING count(*) > 1",
  );
  if (twin) throw new Refused("NAME_TAKEN", `${twin.ids} have the same name`);
  const ofTasks =
    "id, project_id, title, description, owner_email, state, due_date, work_days, " +
    "created_by, created_at, changed_by, changed_at";
  await fill(queries, "tasks", ofTasks, data.tasks);
  await fill(queries, "blockers", "task_id, blocked_by_id", links);
  await fill(queries, "comments", "id, task_id, author_email, text, created_at", data.comments);
  await queries.rows("INSERT INTO kept.start SELECT * FROM kept.records");
}

/** Makes what is missing: on an empty database everything, later nothing but the role's limits. */
export async function open(database: Database, data: unknown): Promise<void> {
  await database.transaction("READ WRITE", async (queries) => {
    await database.makeTables(queries);
    await database.resetReader(queries);
    const filled = await queries.rows("SELECT FROM app_time");
    if (filled.length === 0) await load(queries, data);
  });
}

export async function changes(queries: Queries): Promise<Change[]> {
  return queries.rows<Change>(`
    SELECT kind, id,
      CASE WHEN start.body IS NULL THEN 'added' WHEN records.body IS NULL THEN 'deleted'
        ELSE 'changed' END AS change,
      start.body AS before, records.body AS after
    FROM kept.start FULL JOIN kept.records USING (place, kind, id, number)
    WHERE start.body IS DISTINCT FROM records.body
    ORDER BY place, number
  `);
}
