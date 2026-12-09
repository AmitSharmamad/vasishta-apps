/** Each change to the tracker, made by one person in one transaction. */
import { isDeepStrictEqual } from "node:util";
import {
  Board,
  type Moved,
  type NewTask,
  type State,
  type Task,
  type TaskFields,
} from "./board.ts";
import { type Queries } from "./database.ts";
import { shown, WorkingDays } from "./days.ts";
import { Refused } from "./errors.ts";
import { tidy } from "./texts.ts";

/** What each change takes; the schema has the same shapes. */
export interface Inputs {
  createProject: { name: string; description?: string | null; leadEmail?: string | null };
  createTask: NewTask;
  updateTask: TaskFields & { taskId: string };
  moveTask: { taskId: string; state: State };
  addBlocker: { taskId: string; blockerId: string };
  removeBlocker: { taskId: string; blockerId: string };
  addComment: { taskId: string; text: string };
}
export type Name = keyof Inputs;

/** The id of the project, task or comment, and the tasks whose due date the app moved. */
export interface Done {
  id: string;
  moved: Moved[];
}

interface Desk {
  queries: Queries;
  board: Board;
  person: string;
  now: string;
}

const ACTS: { [Act in Name]: (desk: Desk, input: Inputs[Act]) => Promise<Done> | Done } = {
  createProject: async ({ queries, board, person, now }, input) => {
    const name = tidy("name", input.name);
    const description = tidy("description", input.description ?? "");
    const lead = input.leadEmail ?? null;
    if (lead !== null) board.person(lead);
    const same = await queries.rows<{ id: string; name: string }>(
      "SELECT id, name FROM projects WHERE fold(name) = fold($1)",
      [name],
    );
    if (same[0]) {
      throw new Refused("NAME_TAKEN", `${same[0].id} has the name '${same[0].name}' already`);
    }
    const id = await nextId(queries, "project");
    await queries.rows(
      `INSERT INTO projects (id, name, description, lead_email, created_by, created_at)
       VALUES ($1, $2, $3, $4, $5, $6)`,
      [id, name, description, lead, person, now],
    );
    return { id, moved: [] };
  },
  createTask: async ({ queries, board }, input) => {
    const task = board.create(await nextId(queries, "task"), input);
    return { id: task.id, moved: [] };
  },
  updateTask: ({ board }, input) => ({
    id: input.taskId,
    moved: board.update(input.taskId, input),
  }),
  moveTask: ({ board }, input) => ({
    id: input.taskId,
    moved: board.move(input.taskId, input.state),
  }),
  addBlocker: ({ board }, input) => ({
    id: input.taskId,
    moved: board.link(input.taskId, input.blockerId),
  }),
  removeBlocker: ({ board }, input) => {
    board.unlink(input.taskId, input.blockerId);
    return { id: input.taskId, moved: [] };
  },
  addComment: async ({ queries, board, person, now }, input) => {
    const text = tidy("text", input.text);
    board.task(input.taskId);
    const id = await nextId(queries, "comment");
    await queries.rows(
      `INSERT INTO comments (id, task_id, author_email, text, created_at)
       VALUES ($1, $2, $3, $4, $5)`,
      [id, input.taskId, person, text, now],
    );
    return { id, moved: [] };
  },
};

async function nextId(queries: Queries, kind: "project" | "task" | "comment"): Promise<string> {
  const [found] = await queries.rows<{ number: number }>(
    `SELECT coalesce(max(number), 0) + 1 AS number FROM ${kind}s`,
  );
  return `${kind}_${String(found?.number)}`;
}

async function readBoard(queries: Queries): Promise<Board> {
  const people = await queries.rows<{ email: string }>("SELECT email FROM people");
  const projects = await queries.rows<{ id: string }>("SELECT id FROM projects");
  const holidays = await queries.rows<{ day: string }>("SELECT day FROM holidays");
  const tasks = await queries.rows<Task>(`
    SELECT id, project_id, title, description, owner_email, state, due_date, work_days, ARRAY(
      SELECT blocker.id FROM blockers JOIN tasks AS blocker ON blocker.id = blocked_by_id
      WHERE task_id = tasks.id ORDER BY blocker.number
    ) AS blocked_by
    FROM tasks
  `);
  return new Board(
    people.map((one) => one.email),
    projects.map((one) => one.id),
    new WorkingDays(holidays.map((one) => one.day)),
    tasks,
  );
}

/** Writes a new or changed task whole; who made it stays. */
async function save({ queries, person, now }: Desk, task: Task): Promise<void> {
  await queries.rows(
    `INSERT INTO tasks (id, project_id, title, description, owner_email, state, due_date,
       work_days, created_by, created_at, changed_by, changed_at)
     VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $9, $10)
     ON CONFLICT (id) DO UPDATE SET project_id = $2, title = $3, description = $4,
       owner_email = $5, state = $6, due_date = $7, work_days = $8, changed_by = $9,
       changed_at = $10`,
    [
      task.id,
      task.project_id,
      task.title,
      task.description,
      task.owner_email,
      task.state,
      task.due_date,
      task.work_days,
      person,
      now,
    ],
  );
  await queries.rows("DELETE FROM blockers WHERE task_id = $1", [task.id]);
  await queries.rows(
    "INSERT INTO blockers (task_id, blocked_by_id) SELECT $1, unnest($2::text[])",
    [task.id, task.blocked_by],
  );
}

/** The app's time, held until the transaction ends, so that changes run one after the other. */
export async function holdTime(queries: Queries): Promise<string> {
  const [found] = await queries.rows<{ now: Date }>("SELECT now FROM app_time FOR UPDATE");
  if (!found) throw new Error("the database has no time");
  return shown(found.now);
}

/** What the same request got before, or a refusal if its id stands for another one. */
async function answered(queries: Queries, key: string, request: object): Promise<Done | undefined> {
  const [first] = await queries.rows<{ request: unknown; answer: Done }>(
    "SELECT request, answer FROM kept.requests WHERE id = $1",
    [key],
  );
  // Compared here, since a text that is yet to be checked may hold what Postgres can't take.
  if (first && !isDeepStrictEqual(first.request, JSON.parse(JSON.stringify(request)))) {
    throw new Refused(
      "REQUEST_ID_USED",
      `the requestId '${key}' stands for another request; give a new one`,
    );
  }
  return first?.answer;
}

/** Makes one change in the transaction given; with no person named, the user makes it. */
export async function change<Act extends Name>(
  queries: Queries,
  person: string | null,
  name: Act,
  given: Inputs[Act] & { requestId?: string | null },
): Promise<Done> {
  const { requestId, ...input } = given;
  const key = typeof requestId === "string" ? tidy("requestId", requestId) : null;
  const now = await holdTime(queries);
  const actor = person ?? (await userOf(queries));
  const request = { person: actor, name, input };
  const first = key === null ? undefined : await answered(queries, key, request);
  if (first) return first;
  const board = await readBoard(queries);
  const before = structuredClone(board.tasks);
  const desk = { queries, board, person: actor, now };
  const done = await ACTS[name](desk, input as unknown as Inputs[Act]);
  for (const task of board.tasks.values()) {
    if (!isDeepStrictEqual(task, before.get(task.id))) await save(desk, task);
  }
  if (key !== null) {
    await queries.rows("INSERT INTO kept.requests (id, request, answer) VALUES ($1, $2, $3)", [
      key,
      JSON.stringify(request),
      JSON.stringify(done),
    ]);
  }
  return done;
}

export async function userOf(queries: Queries): Promise<string> {
  const [found] = await queries.rows<{ email: string }>("SELECT email FROM people WHERE is_me");
  if (!found) throw new Error("the database has no user");
  return found.email;
}
