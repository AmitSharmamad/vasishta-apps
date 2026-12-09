/** Reading the tracker: records by id, and lists by filter, order and page. */
import { type State } from "./board.ts";
import { type Queries } from "./database.ts";
import { Refused } from "./errors.ts";
import { tidy } from "./texts.ts";

export interface PersonRow {
  email: string;
  name: string;
  role: string;
  time_zone: string;
}

export interface ProjectRow {
  id: string;
  name: string;
  description: string;
  lead_email: string | null;
  created_by: string;
  created_at: Date;
}

export interface TaskRow {
  id: string;
  project_id: string;
  title: string;
  description: string;
  owner_email: string | null;
  state: State;
  due_date: string | null;
  work_days: number;
  blocked: boolean;
  overdue: boolean;
  created_by: string;
  created_at: Date;
  changed_by: string;
  changed_at: Date;
}

export interface CommentRow {
  id: string;
  task_id: string;
  author_email: string;
  text: string;
  created_at: Date;
}

export interface TaskFilter {
  search?: string | null;
  projectId?: string | null;
  ownerEmail?: string | null;
  hasOwner?: boolean | null;
  states?: State[] | null;
  blocked?: boolean | null;
  overdue?: boolean | null;
  dueFrom?: string | null;
  dueTo?: string | null;
}

export interface Paging {
  first?: number | null;
  after?: string | null;
}

export interface Page<Row> {
  edges: { cursor: string; row: Row }[];
  hasNextPage: boolean;
  totalCount: number;
}

/** A condition with one ? for its value. */
type Condition = [string, unknown];

/** Where rows come from, and the two texts that put them in order. */
interface Order {
  from: string;
  key: string;
  tie: string;
  latestFirst?: true;
}

const NUMBER = "lpad(number::text, 10, '0')";
const TASKS = `(
  SELECT *, is_open AND due_date IS NOT NULL AND due_date < (SELECT today FROM app_time) AS overdue,
    is_open AND EXISTS (
      SELECT FROM blockers JOIN tasks AS blocker ON blocker.id = blocked_by_id
      WHERE task_id = task.id AND blocker.state NOT IN ('DONE', 'CANCELLED')
    ) AS blocked
  FROM (SELECT *, state NOT IN ('DONE', 'CANCELLED') AS is_open FROM tasks) AS task
) AS tasks`;
const ORDERS = {
  DUE_DATE: { from: TASKS, key: "coalesce(due_date::text, 'none')", tie: NUMBER },
  LAST_CHANGED: { from: TASKS, key: "kept.shown(changed_at)", tie: NUMBER, latestFirst: true },
  COMMENTS: { from: "comments", key: "kept.shown(created_at)", tie: NUMBER },
  PEOPLE: { from: "people", key: "fold(name)", tie: "email" },
  PROJECTS: { from: "projects", key: "fold(name)", tie: NUMBER },
} satisfies Record<string, Order>;

const MOST = 100;
const NORMAL = 25;

/** Postgres can't take U+0000; with U+FFFD in its place, the text still matches nothing. */
function plain(text: string): string {
  return text.replaceAll("\u0000", "�");
}

function written(held: unknown): string {
  return Buffer.from(JSON.stringify(held)).toString("base64url");
}

function readCursor(order: string, cursor: string): [string, string] {
  try {
    const held: unknown = JSON.parse(Buffer.from(cursor, "base64url").toString());
    const exact = written(held) === cursor;
    if (exact && Array.isArray(held) && held.length === 3 && held[0] === order) {
      const [, key, tie] = held as unknown[];
      if (typeof key === "string" && typeof tie === "string") return [plain(key), plain(tie)];
    }
  } catch {
    // Not JSON, so no cursor of this app.
  }
  throw new Refused("MALFORMED", "after must be an endCursor or cursor from this list and order");
}

async function page<Row>(
  queries: Queries,
  name: keyof typeof ORDERS,
  conditions: Condition[],
  { first, after }: Paging,
): Promise<Page<Row>> {
  const size = first ?? NORMAL;
  if (size < 1 || size > MOST) {
    throw new Refused("MALFORMED", `first must be 1 to ${String(MOST)}`);
  }
  const { from, key, tie, latestFirst }: Order = ORDERS[name];
  const values = conditions.map(([, value]) => value);
  const fits = conditions
    .map(([text], index) => `AND ${text.replace("?", () => `$${String(index + 1)}`)}`)
    .join(" ");
  const [count] = await queries.rows<{ count: number }>(
    `SELECT count(*)::integer AS count FROM ${from} WHERE true ${fits}`,
    values,
  );

  const place = `${key} COLLATE "C", ${tie} COLLATE "C"`;
  let further = "";
  if (typeof after === "string") {
    const [least, next] = [values.length + 1, values.length + 2].map((one) => `$${String(one)}`);
    further = `AND (${place}) ${latestFirst ? "<" : ">"} (${String(least)}, ${String(next)})`;
    values.push(...readCursor(name, after));
  }
  const way = latestFirst ? "DESC" : "ASC";
  const rows = await queries.rows<Row & { place: [string, string] }>(
    `SELECT *, ARRAY[${key}, ${tie}] AS place FROM ${from} WHERE true ${fits} ${further}
     ORDER BY ${key} COLLATE "C" ${way}, ${tie} COLLATE "C" ${way} LIMIT ${String(size + 1)}`,
    values,
  );
  const edges = rows.slice(0, size).map((row) => ({
    cursor: written([name, ...row.place]),
    row,
  }));
  return { edges, hasNextPage: rows.length > size, totalCount: count?.count ?? 0 };
}

/** One condition for each word of a search. */
function words(search: string | null | undefined, one: string, other: string): Condition[] {
  return tidy("search", search ?? "")
    .split(" ")
    .filter((word) => word !== "")
    .map((word) => [`position(fold(?) IN fold(${one} || ' ' || ${other})) > 0`, word]);
}

export function findPeople(queries: Queries, search: string | null | undefined, paging: Paging) {
  return page<PersonRow>(queries, "PEOPLE", words(search, "name", "email"), paging);
}

export function findProjects(queries: Queries, search: string | null | undefined, paging: Paging) {
  return page<ProjectRow>(queries, "PROJECTS", words(search, "name", "description"), paging);
}

export function findTasks(
  queries: Queries,
  filter: TaskFilter,
  order: "DUE_DATE" | "LAST_CHANGED",
  paging: Paging,
) {
  const given: [string, string | boolean | string[] | null | undefined][] = [
    ["project_id = ?", filter.projectId],
    ["owner_email = ?", filter.ownerEmail],
    ["(owner_email IS NOT NULL) = ?", filter.hasOwner],
    ["state = ANY (?::text[])", filter.states],
    ["blocked = ?", filter.blocked],
    ["overdue = ?", filter.overdue],
    ["due_date >= ?::date", filter.dueFrom],
    ["due_date <= ?::date", filter.dueTo],
  ];
  const conditions: Condition[] = given
    .filter(([, value]) => value !== null && value !== undefined)
    .map(([text, value]) => [text, typeof value === "string" ? plain(value) : value]);
  conditions.push(...words(filter.search, "title", "description"));
  return page<TaskRow>(queries, order, conditions, paging);
}

export function findBlockers(queries: Queries, task: string, paging: Paging) {
  const linked = "id IN (SELECT blocked_by_id FROM blockers WHERE task_id = ?)";
  return page<TaskRow>(queries, "DUE_DATE", [[linked, task]], paging);
}

export function findBlocked(queries: Queries, task: string, paging: Paging) {
  const linked = "id IN (SELECT task_id FROM blockers WHERE blocked_by_id = ?)";
  return page<TaskRow>(queries, "DUE_DATE", [[linked, task]], paging);
}

export function findComments(queries: Queries, task: string, paging: Paging) {
  return page<CommentRow>(queries, "COMMENTS", [["task_id = ?", task]], paging);
}

async function one<Row>(queries: Queries, from: string, what: string, id: string): Promise<Row> {
  const [found] = await queries.rows<Row>(`SELECT * FROM ${from} WHERE id = $1`, [plain(id)]);
  if (!found) throw new Refused("NOT_FOUND", `there is no ${what} '${id}'`);
  return found;
}

export function getProject(queries: Queries, id: string) {
  return one<ProjectRow>(queries, "projects", "project", id);
}

export function getTask(queries: Queries, id: string) {
  return one<TaskRow>(queries, TASKS, "task", id);
}

export function getComment(queries: Queries, id: string) {
  return one<CommentRow>(queries, "comments", "comment", id);
}
