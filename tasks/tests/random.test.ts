/** Thousands of random actions from fixed seeds, each compared with the model of RULES.md. */
import assert from "node:assert/strict";
import test, { type TestContext } from "node:test";
import { type App, type Fields, SMALL, start, task } from "./app.ts";
import { ANN, BEN, CARA, forward, movedIn, NOW, reader, rebuilt, stored } from "./ask.ts";
import {
  ALLOWED,
  byNumber,
  type Input,
  isOpen,
  type Kept,
  Model,
  No,
  numberOf,
  plain,
  STATES,
  type Task,
} from "./model.ts";

const EASTER = ["2027-03-22", "2027-03-23", "2027-03-24", "2027-03-25", "2027-03-30", "2027-04-01"];
const END = ["2028-12-18", "2028-12-20", "2028-12-21", "2028-12-27", "2028-12-28", "2028-12-29"];
const WRONG = ["2027-03-26", "2027-03-28", "2028-12-30", "2029-01-02", "2025-12-31"];
/** The refusals that the random actions must meet. */
const CODES = [
  ...["NOT_FOUND", "TASK_CLOSED", "UNKNOWN_PERSON", "NAME_TAKEN", "BAD_DATE", "WRONG_STEP"],
  ...["BLOCKED", "FOLLOWER_DONE", "CIRCLE", "ALREADY_LINKED", "NOT_LINKED", "TOO_EARLY"],
];
/** Sorts after every due date. */
const LAST = "9999-12-31";
const HAPPENINGS: Record<string, string> = {
  createTask: "create_task",
  updateTask: "update_task",
  moveTask: "move_task",
  addBlocker: "add_blocker",
  removeBlocker: "remove_blocker",
  addComment: "add_comment",
};

type Outcome = { id: string; moved: unknown[] } | { refused: Fields };
interface Action {
  person: string;
  name: string;
  input: Input & { requestId?: string };
}

/** Random choices that are the same for the same seed. */
class Choice {
  seed: number;

  constructor(seed: number) {
    this.seed = seed;
  }

  /** A whole number from 0 up to, not including, `limit`. */
  below(limit: number): number {
    this.seed = (this.seed * 48_271) % 2_147_483_647;
    return Math.floor((this.seed / 2_147_483_647) * limit);
  }

  of<One>(all: readonly One[]): One {
    return all[this.below(all.length)] as One;
  }

  in100(chance: number): boolean {
    return this.below(100) < chance;
  }
}

function dated(choice: Choice, days: string[]): string | null {
  return choice.in100(4) ? null : choice.of(choice.in100(5) ? WRONG : days);
}

function anyId(choice: Choice, model: Model): string {
  return choice.in100(1) ? "task_999" : choice.of(model.data.tasks).id;
}

/** Mostly a step that is allowed, and seldom CANCELLED, or soon every task would be closed. */
function anyState(choice: Choice, model: Model, id: string): Task["state"] {
  const found = model.data.tasks.find((one) => one.id === id);
  if (!found || choice.in100(20)) return choice.of(STATES);
  const steps = ALLOWED[found.state].filter((one) => one !== "CANCELLED");
  return choice.in100(70) ? (steps.at(-1) ?? "TODO") : choice.of(steps);
}

function anyFields(choice: Choice, days: string[]): Input {
  const email = choice.in100(25) ? "nobody" : choice.of([ANN, BEN, CARA, null]);
  return {
    ...(choice.in100(60) && { dueDate: dated(choice, days) }),
    ...(choice.in100(30) && { workDays: 1 + choice.below(4) }),
    ...(choice.in100(15) && { ownerEmail: email }),
    ...(choice.in100(10) && { title: choice.of(["Map", "Straight", "Été"]) }),
    ...(choice.in100(10) && { description: choice.of(["", "Two\nlines"]) }),
  };
}

function anyAction(choice: Choice, model: Model, days: string[]): Action {
  const person = choice.of([ANN, ANN, BEN, CARA]);
  const taskId = anyId(choice, model);
  const name = choice.of([
    ...["updateTask", "updateTask", "updateTask", "moveTask", "moveTask", "moveTask", "moveTask"],
    ...["addBlocker", "addBlocker", "addBlocker", "removeBlocker", "createTask", "addComment"],
    "createProject",
  ]);
  const projectId = choice.of(["project_1", "project_2", "project_1", "project_2", "project_99"]);
  switch (name) {
    case "createProject":
      return { person: ANN, name, input: { name: choice.of(["Gamma", "GÁMMA", "Delta", "beta"]) } };
    case "createTask": {
      // Few tasks stay dense with links, so most turns that would make one more move one instead.
      if (model.data.tasks.length > 14) {
        return {
          person,
          name: "moveTask",
          input: { taskId, state: anyState(choice, model, taskId) },
        };
      }
      const blockedByIds = [anyId(choice, model), anyId(choice, model)];
      const fields = { title: "New", ...anyFields(choice, days) };
      return { person, name, input: { projectId, ...fields, blockedByIds } };
    }
    case "updateTask": {
      const fields = anyFields(choice, days);
      const given = Object.keys(fields).length > 0 ? fields : { projectId };
      return { person, name, input: { taskId, ...given } };
    }
    case "moveTask":
      return { person, name, input: { taskId, state: anyState(choice, model, taskId) } };
    case "removeBlocker": {
      const linked = model.data.tasks.filter((one) => one.blocked_by.length > 0);
      const one = linked.length > 0 && choice.in100(80) ? choice.of(linked) : null;
      const blockerId = one ? choice.of(one.blocked_by) : anyId(choice, model);
      return { person, name, input: { taskId: one?.id ?? taskId, blockerId } };
    }
    case "addBlocker":
      return { person, name, input: { taskId, blockerId: anyId(choice, model) } };
    default:
      return { person, name, input: { taskId, text: "Said" } };
  }
}

/** Lists of ids in an error, whose order no rule gives, sorted. */
function sorted(extensions: Fields): Fields {
  const found = { ...extensions };
  for (const key of ["openBlockers", "doneTasks"]) {
    if (key in found) found[key] = (found[key] as string[]).toSorted(byNumber);
  }
  return found;
}

/** The action in the app: by the API for the user, from outside for the others. */
async function acted(app: App, { person, name, input }: Action): Promise<Outcome> {
  if (person !== ANN) {
    const { status, body } = await app.happen(HAPPENINGS[name] ?? "", { person, ...input });
    if (status === 200) return body as unknown as Outcome;
    const { code, details } = body.error as { code: string; details: Fields };
    return { refused: sorted({ code, ...details }) };
  }
  const { data, errors } = await app.change(name as "createTask", { ...input });
  if (errors?.[0]) return { refused: sorted(errors[0].extensions) };
  const answer = data?.[name] as Fields;
  if (!("moved" in answer)) return { id: answer.id as string, moved: [] };
  const moved = movedIn(answer).map(([id, from, to]) => ({ id, from, to }));
  return { id: (answer.task as { id: string }).id, moved };
}

function expected(model: Model, { person, name, input }: Action): Outcome {
  try {
    return model.act(person, name, input);
  } catch (error) {
    if (!(error instanceof No)) throw error;
    return { refused: sorted(error.extensions) };
  }
}

/** No rule says which code a given date gets if the earliest day is after the last one. */
function isUnclear(outcome: Outcome): boolean {
  return "refused" in outcome && ((outcome.refused.earliest as string | null) ?? "") > "2028-12-31";
}

/** What the API shows of every task's own fields, in its order; fast enough for every step. */
async function compareFields(app: App, model: Model): Promise<void> {
  const { data } = await app.graphql(
    "{ tasks(first: 100) { nodes { id title state dueDate workDays blocked changedAt } } }",
  );
  const wanted = model.data.tasks.toSorted(byDueDate).map((one) => ({
    id: one.id,
    title: one.title,
    state: one.state,
    dueDate: one.due_date,
    workDays: one.work_days,
    blocked: model.isBlocked(one),
    changedAt: one.changed_at,
  }));
  assert.deepEqual(data?.tasks, { nodes: wanted });
}

/** All that the API shows of every task, with its people and links; slow. */
async function compareAll(app: App, model: Model): Promise<void> {
  const { data } = await app.graphql(`{ tasks(first: 100) { nodes {
    id project { id } title description owner { email } state dueDate workDays blocked overdue
    blockedBy { nodes { id } } blocks { nodes { id } } createdBy { email } createdAt
    changedBy { email } changedAt } } }`);
  const all = model.data.tasks.toSorted(byDueDate);
  const today = berlin(model.now);
  const wanted = all.map((one) => ({
    id: one.id,
    project: { id: one.project_id },
    title: one.title,
    description: one.description,
    owner: one.owner_email ? { email: one.owner_email } : null,
    state: one.state,
    dueDate: one.due_date,
    workDays: one.work_days,
    blocked: model.isBlocked(one),
    overdue: isOpen(one) && (one.due_date ?? LAST) < today,
    blockedBy: { nodes: all.filter((other) => one.blocked_by.includes(other.id)).map(idOf) },
    blocks: { nodes: all.filter((other) => other.blocked_by.includes(one.id)).map(idOf) },
    createdBy: { email: one.created_by },
    createdAt: one.created_at,
    changedBy: { email: one.changed_by },
    changedAt: one.changed_at,
  }));
  assert.deepEqual(data?.tasks, { nodes: wanted });
}

function byDueDate(one: Task, other: Task): number {
  return (one.due_date ?? LAST).localeCompare(other.due_date ?? LAST) || byNumber(one.id, other.id);
}

function idOf({ id }: Task): { id: string } {
  return { id };
}

function berlin(now: string): string {
  return new Date(now).toLocaleDateString("sv-SE", { timeZone: "Europe/Berlin" });
}

/** Numbers 1, 2, 3 and 5 of "What must always hold", on what the database has. */
function checkAlways(days: Model, before: Kept, after: Kept, moved: { id: string }[]): void {
  const model = new Model({ ...days.data, ...after }, days.now);
  const done = new Set<string>();
  const visit = (one: Task, way: string[]) => {
    assert.ok(!way.includes(one.id), `circle ${way.join(" ")}`);
    if (done.has(one.id)) return;
    for (const id of one.blocked_by) visit(model.task(id), [...way, one.id]);
    done.add(one.id);
  };
  for (const one of after.tasks) {
    visit(one, []);
    if (one.state === "DONE") assert.deepEqual(model.openBlockers(one), []);
    if (!one.due_date) continue;
    assert.ok(model.isWorking(one.due_date) && one.due_date <= "2028-12-31");
    if (isOpen(one)) assert.ok(one.due_date >= (model.earliest(one) ?? ""));
  }
  for (const { id } of moved) {
    const old = before.tasks.find((one) => one.id === id)?.due_date ?? "";
    assert.ok((model.task(id).due_date ?? "") > old);
    assert.equal(model.task(id).due_date, model.earliest(model.task(id)));
  }
}

interface Run {
  outcomes: Outcome[];
  kept: Kept;
}

async function run(t: TestContext, seed: number, count: number, days: string[]): Promise<Run> {
  const tasks = Array.from({ length: 8 }, (_, place) => task(place + 1));
  const data = {
    ...SMALL,
    projects: SMALL.projects.map((one) => ({ ...one, lead_email: null })),
    tasks,
  };
  const app = await start(t, data);
  const client = await reader(t, app);
  const choice = new Choice(seed);
  const model = new Model(data, NOW);
  const begun = structuredClone(model.kept);
  const outcomes: Outcome[] = [];
  const named: [Action, Outcome][] = [];
  let before = begun;
  for (let step = 0; step < count; step += 1) {
    if (choice.in100(5)) {
      const later = Date.parse(model.now) + choice.below(90_000) * 1000;
      model.now = new Date(later).toISOString().replace(".000", "");
      await forward(app, model.now);
    }
    const label = `seed ${String(seed)} step ${String(step)}`;
    if (named.length > 0 && choice.in100(5)) {
      const [again, first] = choice.of(named);
      assert.deepEqual(await acted(app, again), first, `${label} again`);
      assert.deepEqual(await stored(client), model.kept, `${label} again`);
    }
    const action = anyAction(choice, model, days);
    if (choice.in100(30)) action.input.requestId = `r${String(step)}`;
    const wanted = expected(model, action);
    const found = await acted(app, action);
    const told = `${label} ${JSON.stringify(action)}`;
    if (isUnclear(wanted)) {
      assert.ok("refused" in found, told);
      assert.ok(["TOO_EARLY", "BAD_DATE"].includes(found.refused.code as string), told);
    } else {
      assert.deepEqual(found, wanted, told);
    }
    if (action.input.requestId && "id" in wanted) named.push([action, wanted]);
    const after = await stored(client);
    assert.deepEqual(after, model.kept, told);
    assert.deepEqual(await rebuilt(app, begun), after, told);
    checkAlways(model, before, after, "moved" in wanted ? (wanted.moved as { id: string }[]) : []);
    await compareFields(app, model);
    if (step % 10 === 0) await compareAll(app, model);
    outcomes.push(found);
    before = after;
  }
  return { outcomes, kept: before };
}

/** How often each code came, and how many tasks were moved, so that no run tests too little. */
function tally(outcomes: Outcome[]): Map<string, number> {
  const counts = new Map<string, number>();
  for (const one of outcomes) {
    const key = "refused" in one ? (one.refused.code as string) : "done";
    counts.set(key, (counts.get(key) ?? 0) + 1);
    const moved = "moved" in one ? one.moved.length : 0;
    counts.set("moved", (counts.get("moved") ?? 0) + moved);
  }
  return counts;
}

test("always_hold_5000 random actions, 1000 from each seed", { concurrency: 5 }, async (t) => {
  const outcomes: Outcome[] = [];
  const asks: [number, string[]][] = [
    [11, EASTER],
    [12, EASTER],
    [13, EASTER],
    [14, EASTER],
    [21, END],
  ];
  await Promise.all(
    asks.map(([seed, days]) =>
      t.test(`seed ${String(seed)}, around ${String(days[0])}`, async (one) => {
        outcomes.push(...(await run(one, seed, 1000, days)).outcomes);
      }),
    ),
  );
  const counts = tally(outcomes);
  t.diagnostic(JSON.stringify(Object.fromEntries(counts)));
  const few = [...CODES, "moved"].filter((code) => (counts.get(code) ?? 0) < 10);
  assert.deepEqual(few, [], "too few of these came to test them");
});

test("always_hold_the same actions give the same answers and data", async (t) => {
  assert.deepEqual(await run(t, 31, 150, EASTER), await run(t, 31, 150, EASTER));
});

test("always_hold_200 random changes at once leave a board that keeps the rules", async (t) => {
  const tasks = Array.from({ length: 10 }, (_, place) => task(place + 1));
  const data = { ...SMALL, tasks };
  const app = await start(t, data);
  const client = await reader(t, app);
  const choice = new Choice(41);
  const model = new Model(data, NOW);
  for (let round = 0; round < 10; round += 1) {
    const actions = Array.from({ length: 20 }, () => anyAction(choice, model, EASTER));
    const outcomes = await Promise.all(actions.map((one) => acted(app, one)));
    for (const one of outcomes) {
      assert.ok(!("refused" in one) || one.refused.code !== "INTERNAL", JSON.stringify(one));
    }
    const after = await stored(client);
    checkAlways(model, after, after, []);
    model.data = { ...model.data, ...after };
  }
});

interface Filter {
  search?: string;
  projectId?: string;
  ownerEmail?: string;
  hasOwner?: boolean;
  states?: Task["state"][];
  blocked?: boolean;
  overdue?: boolean;
  dueFrom?: string;
  dueTo?: string;
}

function fits(model: Model, one: Task, filter: Filter): boolean {
  const texts = [plain(one.title), plain(one.description)];
  const words = plain(filter.search ?? "").split(" ");
  const overdue = isOpen(one) && one.due_date != null && one.due_date < berlin(model.now);
  return (
    words.every((word) => texts.some((text) => text.includes(word))) &&
    one.project_id === (filter.projectId ?? one.project_id) &&
    (filter.ownerEmail === undefined || one.owner_email === filter.ownerEmail) &&
    (one.owner_email != null) === (filter.hasOwner ?? one.owner_email != null) &&
    (filter.states ?? STATES).includes(one.state) &&
    model.isBlocked(one) === (filter.blocked ?? model.isBlocked(one)) &&
    overdue === (filter.overdue ?? overdue) &&
    (filter.dueFrom === undefined || (one.due_date ?? "") >= filter.dueFrom) &&
    (filter.dueTo === undefined || (one.due_date ?? "9") <= filter.dueTo)
  );
}

function anyFilter(choice: Choice): Filter {
  const days = ["2027-03-19", "2027-03-21", "2027-03-23", "2027-03-28", "2027-04-02"];
  return {
    ...(choice.in100(40) && { search: choice.of(["map", "A", "ETE  m", "lisboa", "ã", "x"]) }),
    ...(choice.in100(20) && { projectId: choice.of(["project_1", "project_2", "project_3"]) }),
    ...(choice.in100(15) && { ownerEmail: choice.of([BEN, CARA]) }),
    ...(choice.in100(20) && { hasOwner: choice.in100(50) }),
    ...(choice.in100(25) && { states: [choice.of(STATES), choice.of(STATES)] }),
    ...(choice.in100(20) && { blocked: choice.in100(50) }),
    ...(choice.in100(20) && { overdue: choice.in100(50) }),
    ...(choice.in100(20) && { dueFrom: choice.of(days) }),
    ...(choice.in100(20) && { dueTo: choice.of(days) }),
  };
}

test("rule_32_34_35_36_600 random lists, walked to the end, are those of the model", async (t) => {
  const choice = new Choice(51);
  const day = () => choice.of(["2027-03-18", "2027-03-19", "2027-03-22", "2027-03-23", null]);
  const tasks: Task[] = Array.from({ length: 60 }, (_, place) =>
    task(place * 2 + 1, {
      title: choice.of(["Map été", "São map", "Lisboa", "x"]),
      description: choice.of(["", "A MAP\nof Lisboa", "Ete"]),
      owner_email: choice.of([null, BEN, CARA]),
      project_id: choice.of(["project_1", "project_2"]),
      state: choice.of(["TODO", "IN_PROGRESS", "IN_REVIEW", "CANCELLED", "DONE"]),
      due_date: day(),
      changed_at: choice.of(["2027-03-02T09:00:00Z", "2027-03-03T09:00:00Z"]),
    }),
  );
  for (const [place, one] of tasks.entries()) {
    const other = tasks[choice.below(place + 1)];
    if (one.state === "DONE" || !other || other === one || (other.due_date && one.due_date))
      continue;
    one.blocked_by.push(other.id);
  }
  const app = await start(t, { ...SMALL, tasks });
  const model = new Model({ ...SMALL, tasks }, NOW);
  const orders = {
    DUE_DATE: byDueDate,
    LAST_CHANGED: (one: Task, other: Task) =>
      other.changed_at.localeCompare(one.changed_at) || byNumber(other.id, one.id),
  };
  const query = `query ($filter: TaskFilter, $orderBy: TaskOrder!, $first: Int, $after: String) {
    tasks(filter: $filter, orderBy: $orderBy, first: $first, after: $after) {
      nodes { id } pageInfo { hasNextPage endCursor } totalCount } }`;
  let found = 0;
  for (let round = 0; round < 600; round += 1) {
    const filter = anyFilter(choice);
    const orderBy = choice.of(["DUE_DATE", "LAST_CHANGED"] as const);
    const first = choice.of([7, 20, 100]);
    const wanted = model.data.tasks.filter((one) => fits(model, one, filter)).sort(orders[orderBy]);
    const walked: number[] = [];
    for (let after: string | null = null, more = true; more;) {
      const { data } = await app.graphql(query, { filter, orderBy, first, after });
      const page = data?.tasks as {
        nodes: { id: string }[];
        pageInfo: { hasNextPage: boolean; endCursor: string | null };
        totalCount: number;
      };
      assert.equal(page.totalCount, wanted.length, JSON.stringify(filter));
      walked.push(...page.nodes.map((node) => numberOf(node.id)));
      more = page.pageInfo.hasNextPage;
      after = page.pageInfo.endCursor;
    }
    const numbers = wanted.map((one) => numberOf(one.id));
    assert.deepEqual(walked, numbers, JSON.stringify({ filter, orderBy, first }));
    found += walked.length;
  }
  assert.ok(found > 3000, String(found));
});
