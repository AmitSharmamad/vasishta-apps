/** The test controls: what others do, reset, time, changes, and a restart. */
import assert from "node:assert/strict";
import { once } from "node:events";
import { type AddressInfo } from "node:net";
import test from "node:test";
import { api } from "../src/api.ts";
import { Database } from "../src/database.ts";
import { SignIn } from "../src/signin.ts";
import { type Data, open } from "../src/start.ts";
import { App, CLIENT, type Fields, SMALL, start, task } from "./app.ts";
import {
  ANN,
  BEN,
  CARA,
  forward,
  NOW,
  ownerUrl,
  reader,
  refusal,
  shown,
  stored,
  THREE,
} from "./ask.ts";

const person = { person: BEN };
const comment = {
  id: "comment_1",
  task_id: "task_1",
  author_email: BEN,
  text: "x",
  created_at: "2027-03-01T09:00:00Z",
};

test("happen_another person can do all that the user can with tasks", async (t) => {
  const app = await start(t, { ...SMALL, tasks: THREE });
  const asks: [string, Fields, Fields][] = [
    [
      "create_task",
      { projectId: "project_2", title: "y", blockedByIds: ["task_2"], dueDate: "2027-03-25" },
      { id: "task_4", moved: [] },
    ],
    [
      "update_task",
      { taskId: "task_1", dueDate: "2027-03-24" },
      {
        id: "task_1",
        moved: [
          { id: "task_2", from: "2027-03-24", to: "2027-03-25" },
          { id: "task_4", from: "2027-03-25", to: "2027-03-30" },
        ],
      },
    ],
    ["move_task", { taskId: "task_1", state: "IN_PROGRESS" }, { id: "task_1", moved: [] }],
    ["add_blocker", { taskId: "task_1", blockerId: "task_3" }, { id: "task_1", moved: [] }],
    ["remove_blocker", { taskId: "task_1", blockerId: "task_3" }, { id: "task_1", moved: [] }],
  ];
  for (const [name, input, body] of asks) {
    assert.deepEqual(await app.happen(name, { ...person, ...input }), { status: 200, body });
  }
  const { body } = await app.happen("add_comment", { ...person, taskId: "task_3", text: " Hi " });
  assert.equal(body.id, "comment_1");
  const client = await reader(t, app);
  assert.deepEqual((await stored(client)).comments, [
    { ...comment, task_id: "task_3", text: "Hi", created_at: NOW },
  ]);
  for (const id of ["task_1", "task_2", "task_4"]) {
    assert.deepEqual((await shown(app, id)).changedBy, { email: BEN });
  }
});

test("happen_others obey the rules, and a refusal has its details", async (t) => {
  const app = await start(t, { ...SMALL, tasks: THREE });
  const { status, body } = await app.happen("update_task", {
    ...person,
    taskId: "task_2",
    dueDate: "2027-03-23",
  });
  const { message, ...error } = body.error as Fields;
  assert.equal(typeof message, "string");
  assert.deepEqual([status, error], [400, { code: "TOO_EARLY", details: { earliest: THREE_DUE } }]);
  const asks: [string, string, Fields][] = [
    ["MALFORMED", "move_task", { person: ANN, taskId: "task_99", state: "DONE" }],
    ["UNKNOWN_PERSON", "move_task", { person: "nobody", taskId: 5 }],
    ["UNKNOWN_PERSON", "move_task", { person: "Ben@test.example" }],
    ["MALFORMED", "move_task", { taskId: "task_1", state: "IN_PROGRESS" }],
    ["MALFORMED", "move_task", { ...person, taskId: "task_1" }],
    ["MALFORMED", "move_task", { ...person, taskId: "task_1", state: "IN_PROGRESS", extra: 1 }],
    ["MALFORMED", "update_task", { ...person, taskId: "task_1" }],
    ["MALFORMED", "create_task", { ...person, projectId: "project_1", title: "x", workDays: "2" }],
    ["MALFORMED", "create_project", { ...person, name: "x" }],
    ["MALFORMED", "constructor", person],
    ["WRONG_STEP", "move_task", { ...person, taskId: "task_1", state: "DONE" }],
    ["TASK_CLOSED", "update_task", { ...person, taskId: "task_3", title: "x" }],
    ["CIRCLE", "add_blocker", { ...person, taskId: "task_1", blockerId: "task_2" }],
    ["NOT_LINKED", "remove_blocker", { ...person, taskId: "task_1", blockerId: "task_2" }],
    ["NOT_FOUND", "add_comment", { ...person, taskId: "task_99", text: "x" }],
  ];
  for (const [code, name, input] of asks) {
    assert.deepEqual(refusal(await app.happen(name, input)), [400, code], JSON.stringify(input));
  }
  assert.deepEqual(await app.changes(), []);
});
const THREE_DUE = "2027-03-24";

test("happen_a request id works for others too", async (t) => {
  const app = await start(t);
  const input = { ...person, projectId: "project_1", title: "x", requestId: "r1" };
  for (let time = 0; time < 3; time += 1) {
    assert.deepEqual((await app.happen("create_task", input)).body, { id: "task_1", moved: [] });
  }
  assert.equal((await app.changes()).length, 1);
});

test("time_goes forward in whole seconds of UTC only", async (t) => {
  const app = await start(t);
  await forward(app, NOW);
  await forward(app, "2027-03-22T08:00:01Z");
  const wrong = [
    NOW,
    "2027-03-22T09:00:01.500Z",
    "2027-03-22T10:00:00+01:00",
    "2027-03-23T08:00:00",
    "2027-03-23",
    "2027-02-30T08:00:00Z",
    "2027-03-23T24:00:00Z",
    "",
    null,
    1_900_000_000,
  ];
  for (const now of wrong) {
    assert.deepEqual(refusal(await app.control("PUT", "/time", { now })), [400, "MALFORMED"]);
  }
  for (const body of [{}, [], "x", undefined]) {
    assert.deepEqual(refusal(await app.control("PUT", "/time", body)), [400, "MALFORMED"]);
  }
  assert.deepEqual((await app.control("GET", "/health")).body, { now: "2027-03-22T08:00:01Z" });
});

test("time_one big step gives the same as many small ones", async (t) => {
  const app = await start(t);
  const client = await reader(t, app);
  const seen: unknown[] = [];
  for (const hours of [[24 * 20], Array.from({ length: 40 }, (_, place) => (place + 1) * 12)]) {
    await app.reset({ tasks: THREE });
    for (const one of hours) {
      const now = new Date(Date.parse(NOW) + one * 3_600_000).toISOString();
      await forward(app, now.replace(".000", ""));
    }
    const { data } = await app.graphql("{ tasks { nodes { id overdue dueDate } } }");
    seen.push([data, await stored(client), await app.changes()]);
  }
  assert.deepEqual(seen[0], seen[1]);
  assert.deepEqual((seen[0] as unknown[])[2], []);
});

test("changes_come by kind and number, with the fields of the database", async (t) => {
  const tasks = [task(2), task(10, { blocked_by: ["task_2"] })];
  const app = await start(t, { ...SMALL, tasks });
  await app.done("addComment", { taskId: "task_2", text: "x" });
  await app.done("createTask", {
    projectId: "project_1",
    title: "New",
    blockedByIds: ["task_10", "task_2"],
  });
  await app.done("moveTask", { taskId: "task_10", state: "IN_PROGRESS" });
  await app.done("updateTask", { taskId: "task_2", ownerEmail: CARA });
  await app.done("createProject", { name: "Gamma" });
  const now = { changed_by: ANN, changed_at: NOW };
  const made = { created_by: ANN, created_at: NOW };
  const added = { change: "added", before: null };
  const fresh = { ...task(11, { title: "New", blocked_by: ["task_2", "task_10"] }) };
  assert.deepEqual(await app.changes(), [
    {
      ...added,
      kind: "project",
      id: "project_3",
      after: { id: "project_3", name: "Gamma", description: "", lead_email: null, ...made },
    },
    {
      kind: "task",
      id: "task_2",
      change: "changed",
      before: tasks[0],
      after: { ...tasks[0], owner_email: CARA, ...now },
    },
    {
      kind: "task",
      id: "task_10",
      change: "changed",
      before: tasks[1],
      after: { ...tasks[1], state: "IN_PROGRESS", ...now },
    },
    { ...added, kind: "task", id: "task_11", after: { ...fresh, ...made, ...now } },
    {
      ...added,
      kind: "comment",
      id: "comment_1",
      after: { ...comment, task_id: "task_2", author_email: ANN, created_at: NOW },
    },
  ]);
});

test("reset_puts all back, clears the request ids and counts from the highest id", async (t) => {
  const app = await start(t, { ...SMALL, tasks: [task(3), task(40)], comments: [] });
  const create = { projectId: "project_1", title: "x", requestId: "r1" };
  assert.equal(((await app.done("createTask", create)).task as Fields).id, "task_41");
  await forward(app, "2027-04-22T08:00:00Z");
  const other = { ...SMALL, user: CARA, projects: [], tasks: [] };
  assert.equal((await app.control("POST", "/reset", other)).status, 200);
  assert.deepEqual((await app.graphql("{ me { email } projects { totalCount } }")).data, {
    me: { email: CARA },
    projects: { totalCount: 0 },
  });
  assert.equal((await app.done("createProject", { name: "x" })).id, "project_1");
  // No body means the data the app started with, not that of the last reset.
  assert.deepEqual(await app.control("POST", "/reset"), { status: 200, body: { now: NOW } });
  assert.deepEqual(await app.changes(), []);
  const again = await app.done("createTask", { ...create, title: "Another" });
  assert.equal((again.task as Fields).id, "task_41");
  assert.deepEqual((await shown(app, "task_41")).changedBy, { email: ANN });
});

test("reset_takes the time of any zone", async (t) => {
  const app = await start(t);
  const now = { local: "2027-03-28T04:00:00", time_zone: "Europe/Berlin" };
  for (const [time_zone, wanted] of [
    ["Europe/Berlin", "2027-03-28T02:00:00Z"],
    ["America/New_York", "2027-03-28T08:00:00Z"],
    ["Asia/Kolkata", "2027-03-27T22:30:00Z"],
  ] as const) {
    const answer = await app.control("POST", "/reset", { ...SMALL, now: { ...now, time_zone } });
    assert.deepEqual(answer, { status: 200, body: { now: wanted } });
  }
});

test("reset_refuses data that breaks a rule, whole", async (t) => {
  const app = await start(t, { ...SMALL, tasks: THREE });
  await app.done("updateTask", { taskId: "task_1", title: "Kept" });
  const client = await reader(t, app);
  const before = await stored(client);
  const [first] = SMALL.projects;
  assert.ok(first);
  const withTasks = (...tasks: Data["tasks"]): Partial<Data> => ({ tasks });
  const late = "2027-03-22T08:00:01Z";
  const malformed: object[] = [
    withTasks(task(1), task(1)),
    withTasks(task(1, { work_days: 0 })),
    withTasks(task(1, { work_days: 61 })),
    withTasks(task(1, { title: "" })),
    withTasks(task(1, { title: "a\nb" })),
    withTasks(task(1, { title: "x".repeat(201) })),
    withTasks(task(1, { created_at: late, changed_at: late })),
    withTasks(task(1, { changed_at: late })),
    withTasks(task(1, { changed_at: "2027-03-01T08:59:59Z" })),
    withTasks(task(1, { id: "one" })),
    withTasks(task(1, { state: "OPEN" as "TODO" })),
    { projects: [{ ...first, created_at: late }] },
    { projects: [first, { ...first, name: "Other" }] },
    { tasks: [task(1)], comments: [{ ...comment, created_at: late }] },
    { tasks: [task(1)], comments: [{ ...comment, created_at: "2027-03-01T08:59:59Z" }] },
    { tasks: [task(1)], comments: [comment, comment] },
    { tasks: [task(1)], comments: [{ ...comment, text: " " }] },
    { extra: [] },
    { tasks: null },
    { now: { local: "2027-03-22", time_zone: "Europe/Berlin" } },
    { now: { local: "2027-03-22T09:00:00", time_zone: "Europe/Nowhere" } },
    { now: { local: "2027-03-22T09:00:00", time_zone: "+02:00" } },
    { now: { local: "0000-03-22T09:00:00", time_zone: "Europe/Berlin" } },
    { projects: [{ ...first, created_at: "0000-03-01T09:00:00Z" }] },
    { holidays: [{ day: "2027-03-26", name: "Good\u0000Friday" }] },
    { people: SMALL.people.map((one) => ({ ...one, role: "\ud83d" })) },
  ];
  for (const parts of malformed) {
    const answer = await app.control("POST", "/reset", { ...SMALL, ...parts });
    assert.deepEqual(refusal(answer), [400, "MALFORMED"], JSON.stringify(parts).slice(0, 300));
  }
  // The rules say that these are refused, not with which code.
  const refused: object[] = [
    { user: "nobody@test.example" },
    withTasks(task(1, { project_id: "project_9" })),
    withTasks(task(1, { blocked_by: ["task_1"] })),
    withTasks(task(1, { due_date: "2025-12-31" })),
    withTasks(task(1, { due_date: "2027-03-27", state: "DONE" })),
    withTasks(task(1, { created_by: "nobody" })),
    withTasks(task(1, { changed_by: "nobody" })),
    withTasks(
      task(1, { due_date: "2027-03-25" }),
      task(2, { due_date: "2027-03-30", work_days: 2, blocked_by: ["task_1"] }),
    ),
    { comments: [comment] },
    { tasks: [task(1)], comments: [{ ...comment, author_email: "nobody" }] },
    { projects: [{ ...first, lead_email: "nobody" }] },
  ];
  for (const parts of refused) {
    const { status } = await app.control("POST", "/reset", { ...SMALL, ...parts });
    assert.equal(status, 400, JSON.stringify(parts).slice(0, 300));
  }
  assert.deepEqual(await stored(client), before);
  assert.equal((await app.changes()).length, 1);
});

test("reset_takes data at the edge of the rules", async (t) => {
  const app = await start(t);
  const at = { created_at: NOW, changed_at: NOW };
  await app.reset({
    tasks: [
      task(1, { ...at, due_date: "2027-03-25", work_days: 60, title: "x".repeat(200) }),
      task(2, { due_date: "2027-03-31", work_days: 2, blocked_by: ["task_1"] }),
      task(3, { due_date: "2027-03-22", state: "CANCELLED", blocked_by: ["task_2"] }),
      task(4, { due_date: "2027-03-22", state: "DONE", blocked_by: ["task_3"] }),
    ],
    comments: [{ ...comment, created_at: NOW }],
  });
  assert.deepEqual(await app.changes(), []);
});

test("reset_at the same time as changes breaks nothing", async (t) => {
  const app = await start(t, { ...SMALL, tasks: THREE });
  const many = Array.from({ length: 40 }, (_, place) => place);
  const answers = await Promise.all(
    many.map(async (place) => {
      if (place % 4 === 0) return (await app.control("POST", "/reset")).status;
      if (place % 4 === 1) return (await app.control("GET", "/changes")).status;
      const { status, errors } = await app.change("createTask", {
        projectId: "project_1",
        title: "x",
        blockedByIds: ["task_2"],
        requestId: `r${String(place)}`,
      });
      assert.equal(errors, undefined);
      return status;
    }),
  );
  assert.deepEqual(new Set(answers), new Set([200]));
});

test("restart_keeps the data, the time, the sign-ins, the ids and the changes", async (t) => {
  const app = await start(t, { ...SMALL, tasks: THREE });
  const create = { projectId: "project_1", title: "Stays", requestId: "r1" };
  const made = await app.done("createTask", create);
  await app.done("updateTask", { taskId: "task_1", dueDate: "2027-03-25" });
  await forward(app, "2027-03-23T08:00:00Z");
  const before = await app.changes();
  const { pathname, password } = new URL(app.readerUrl);
  const database = new Database(ownerUrl(app), { name: pathname.slice(1), password });
  await open(database, { ...SMALL, tasks: [] });
  const server = api(database, new SignIn(database, CLIENT.id, CLIENT.secret, () => app.clock.at));
  server.listen(0, "127.0.0.1");
  await once(server, "listening");
  const address = `http://127.0.0.1:${String((server.address() as AddressInfo).port)}`;
  const second = new App(database, address, app.controlsUrl, app.readerUrl, app.clock);
  second.token = app.token;
  try {
    assert.deepEqual(await second.done("createTask", create), made);
    const next = await second.done("createTask", { ...create, requestId: "r2" });
    assert.equal((next.task as Fields).id, "task_5");
    assert.equal((next.task as Fields).changedAt, "2027-03-23T08:00:00Z");
    assert.deepEqual((await app.changes()).slice(0, before.length), before);
  } finally {
    server.close();
    server.closeAllConnections();
    await database.close();
  }
});
