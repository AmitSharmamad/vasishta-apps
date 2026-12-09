/** Rules 14 to 23: working days, what a delay moves, and what it leaves where it was. */
import assert from "node:assert/strict";
import test from "node:test";
import { type App, SMALL, start, task } from "./app.ts";
import { BEN, forward, ids, list, movedIn, NOW, reader, shown, stored } from "./ask.ts";

const FAR = "2028-12-29";
const create = { projectId: "project_1", title: "x" };

/** A task for the data with a due date. */
const due = (number: number, due_date: string, given: Partial<ReturnType<typeof task>> = {}) =>
  task(number, { due_date, ...given });

async function delay(app: App, taskId: string, dueDate: string): Promise<string[][]> {
  return movedIn(await app.done("updateTask", { taskId, dueDate }));
}

async function dates(app: App): Promise<unknown[]> {
  const rows = await app.sql("SELECT due_date::text AS day FROM tasks ORDER BY number");
  return rows.map((one) => one.day);
}

test("rule_14_15_16_the day before and after Easter", async (t) => {
  const app = await start(t, { ...SMALL, tasks: [due(1, "2027-03-25")] });
  const off = ["2027-03-26", "2027-03-27", "2027-03-28", "2027-03-29"];
  for (const dueDate of off) {
    const refused = { code: "BAD_DATE", before: "2027-03-25", after: "2027-03-30" };
    assert.deepEqual(await app.refused("createTask", { ...create, dueDate }), refused);
    assert.deepEqual(await app.refused("updateTask", { taskId: "task_1", dueDate }), refused);
  }
  const blocked = { ...create, blockedByIds: ["task_1"] };
  const early = await app.refused("createTask", { ...blocked, dueDate: "2027-03-25" });
  assert.deepEqual(early, { code: "TOO_EARLY", earliest: "2027-03-30" });
  await app.done("createTask", { ...blocked, dueDate: "2027-03-30" });
});

test("rule_14_the holidays are those of the data, for everyone", async (t) => {
  const app = await start(t, { ...SMALL, holidays: [{ day: "2027-03-24", name: "Our day" }] });
  const input = { ...create, ownerEmail: "cara@test.example" };
  assert.deepEqual(await app.refused("createTask", { ...input, dueDate: "2027-03-24" }), {
    code: "BAD_DATE",
    before: "2027-03-23",
    after: "2027-03-25",
  });
  await app.done("createTask", { ...input, dueDate: "2027-03-26" });
});

test("rule_15_the range of days has both ends in it", async (t) => {
  const app = await start(t);
  for (const dueDate of ["2026-01-01", FAR]) {
    await app.done("createTask", { ...create, dueDate });
  }
  for (const dueDate of ["2025-12-31", "2029-01-01", "0001-01-01", "9999-12-31"]) {
    assert.equal((await app.refused("createTask", { ...create, dueDate })).code, "BAD_DATE");
  }
  const end = { code: "BAD_DATE", before: FAR, after: null };
  for (const dueDate of ["2028-12-30", "2028-12-31"]) {
    assert.deepEqual(await app.refused("createTask", { ...create, dueDate }), end);
  }
  await app.reset({ holidays: [{ day: "2026-01-01", name: "New Year's Day" }] });
  const first = await app.refused("createTask", { ...create, dueDate: "2026-01-01" });
  assert.deepEqual(first, { code: "BAD_DATE", before: null, after: "2026-01-02" });
});

test("rule_15_a day that does not exist is malformed", async (t) => {
  const app = await start(t);
  for (const dueDate of ["2027-02-29", "2027-4-7", "2027-04-07T00:00:00Z", "", 20270407]) {
    const { status, errors, data } = await app.change("createTask", { ...create, dueDate });
    assert.deepEqual([status, errors?.[0]?.extensions.code, data], [400, "MALFORMED", undefined]);
  }
});

test("rule_17_time and finishing a task late or early move nothing", async (t) => {
  const tasks = [
    due(1, "2027-03-23", { state: "IN_REVIEW" }),
    due(2, "2027-03-24", { blocked_by: ["task_1"], state: "IN_REVIEW" }),
    due(3, "2027-04-07", { blocked_by: ["task_2"] }),
  ];
  const app = await start(t, { ...SMALL, tasks });
  await forward(app, "2027-03-31T08:00:00Z");
  assert.deepEqual(await app.changes(), []);
  for (const taskId of ["task_1", "task_2"]) {
    assert.deepEqual(movedIn(await app.done("moveTask", { taskId, state: "DONE" })), []);
  }
  assert.deepEqual(await dates(app), ["2027-03-23", "2027-03-24", "2027-04-07"]);
});

test("rule_18_the latest of several blockers counts, if it is open and has a date", async (t) => {
  const tasks = [
    due(1, "2027-03-23"),
    due(2, "2027-03-31"),
    due(3, "2027-04-09", { state: "DONE" }),
    due(4, "2027-04-09", { state: "CANCELLED" }),
    task(5),
  ];
  const app = await start(t, { ...SMALL, tasks });
  const input = { ...create, workDays: 3, blockedByIds: tasks.map((one) => one.id) };
  const early = await app.refused("createTask", { ...input, dueDate: "2027-04-02" });
  assert.deepEqual(early, { code: "TOO_EARLY", earliest: "2027-04-05" });
  await app.done("createTask", { ...input, dueDate: "2027-04-05" });
  const free = { ...create, workDays: 60, blockedByIds: ["task_3", "task_4", "task_5"] };
  await app.done("createTask", { ...free, dueDate: "2026-01-02" });
});

test("rule_19_a gap is used up first, and only what is missing moves", async (t) => {
  const tasks = [
    due(1, "2027-03-22"),
    due(2, "2027-03-31", { blocked_by: ["task_1"], work_days: 2 }),
    due(3, "2027-04-05", { blocked_by: ["task_2"] }),
  ];
  const app = await start(t, { ...SMALL, tasks });
  assert.deepEqual(await delay(app, "task_1", "2027-03-25"), []);
  assert.deepEqual(await delay(app, "task_1", "2027-03-30"), [
    ["task_2", "2027-03-31", "2027-04-01"],
  ]);
  assert.deepEqual(await delay(app, "task_1", "2027-04-01"), [
    ["task_2", "2027-04-01", "2027-04-05"],
    ["task_3", "2027-04-05", "2027-04-06"],
  ]);
});

test("rule_19_with two blockers only the one that is later moves the task", async (t) => {
  const tasks = [
    due(1, "2027-03-23"),
    due(2, "2027-03-25"),
    due(3, "2027-03-30", { blocked_by: ["task_1", "task_2"] }),
  ];
  const app = await start(t, { ...SMALL, tasks });
  assert.deepEqual(await delay(app, "task_1", "2027-03-25"), []);
  assert.deepEqual(await delay(app, "task_1", "2027-03-30"), [
    ["task_3", "2027-03-30", "2027-03-31"],
  ]);
  assert.deepEqual(await delay(app, "task_2", "2027-03-30"), []);
  assert.deepEqual(await delay(app, "task_2", "2027-04-01"), [
    ["task_3", "2027-03-31", "2027-04-02"],
  ]);
});

test("rule_19_a task reached by a short and a long way moves for the later one", async (t) => {
  const tasks = [
    due(1, "2027-03-22"),
    due(2, "2027-03-23", { blocked_by: ["task_1", "task_5"] }),
    due(3, "2027-04-01", { blocked_by: ["task_2", "task_4", "task_1"] }),
    due(4, "2027-03-31", { blocked_by: ["task_2"], work_days: 4 }),
    due(5, "2027-03-22", { blocked_by: [] }),
  ];
  const app = await start(t, { ...SMALL, tasks });
  assert.deepEqual(await delay(app, "task_1", "2027-03-23"), [
    ["task_2", "2027-03-23", "2027-03-24"],
    ["task_3", "2027-04-01", "2027-04-02"],
    ["task_4", "2027-03-31", "2027-04-01"],
  ]);
});

test("rule_19_a delay goes into another project and back, and shows who made it", async (t) => {
  const other = { project_id: "project_2" };
  const tasks = [
    due(1, "2027-03-24"),
    due(2, "2027-03-30", { blocked_by: ["task_10"] }),
    due(10, "2027-03-25", { ...other, blocked_by: ["task_1"] }),
  ];
  const app = await start(t, { ...SMALL, tasks });
  await forward(app, "2027-03-22T12:00:00Z");
  const delayed = { person: BEN, taskId: "task_1", dueDate: "2027-03-25" };
  assert.deepEqual((await app.happen("update_task", delayed)).body, {
    id: "task_1",
    moved: [
      { id: "task_2", from: "2027-03-30", to: "2027-03-31" },
      { id: "task_10", from: "2027-03-25", to: "2027-03-30" },
    ],
  });
  for (const id of ["task_1", "task_2", "task_10"]) {
    const { changedBy, changedAt } = await shown(app, id);
    assert.deepEqual([changedBy, changedAt], [{ email: BEN }, "2027-03-22T12:00:00Z"]);
  }
});

test("rule_19_no delay passes through a closed or an undated task", async (t) => {
  const app = await start(t);
  const middles = [
    due(2, "2027-03-24", { state: "CANCELLED" }),
    due(2, "2027-03-24", { state: "DONE", blocked_by: [] }),
    task(2),
  ];
  for (const middle of middles) {
    const blocked_by = middle.state === "DONE" ? [] : ["task_1"];
    const after = due(3, "2027-03-25", { blocked_by: ["task_2"] });
    await app.reset({ tasks: [due(1, "2027-03-23"), { ...middle, blocked_by }, after] });
    assert.deepEqual(await delay(app, "task_1", "2027-04-07"), []);
    assert.deepEqual(await dates(app), ["2027-04-07", middle.due_date, "2027-03-25"]);
  }
});

test("rule_19_what makes room moves nothing", async (t) => {
  const chain = [
    due(1, "2027-03-30", { state: "IN_REVIEW", work_days: 3 }),
    due(2, "2027-03-31", { blocked_by: ["task_1"] }),
  ];
  const app = await start(t);
  const asks = [
    ["updateTask", { taskId: "task_1", dueDate: "2027-03-22" }],
    ["updateTask", { taskId: "task_1", dueDate: null }],
    ["updateTask", { taskId: "task_1", workDays: 1 }],
    ["moveTask", { taskId: "task_1", state: "DONE" }],
    ["moveTask", { taskId: "task_1", state: "CANCELLED" }],
    ["removeBlocker", { taskId: "task_2", blockerId: "task_1" }],
  ] as const;
  for (const [name, input] of asks) {
    await app.reset({ tasks: chain });
    assert.deepEqual(movedIn(await app.done(name, input)), [], JSON.stringify(input));
    assert.equal((await shown(app, "task_2")).dueDate, "2027-03-31");
    assert.equal((await shown(app, "task_2")).changedAt === NOW, name === "removeBlocker");
  }
});

test("rule_19_a date given is refused, not moved, also if it stays the same", async (t) => {
  const tasks = [due(1, "2027-03-23"), due(2, "2027-03-25", { blocked_by: ["task_1"] })];
  const app = await start(t, { ...SMALL, tasks });
  const same = { taskId: "task_2", dueDate: "2027-03-25" };
  assert.deepEqual(await app.refused("updateTask", { ...same, workDays: 3 }), {
    code: "TOO_EARLY",
    earliest: "2027-03-30",
  });
  assert.deepEqual(await app.refused("updateTask", { taskId: "task_2", dueDate: "2027-03-23" }), {
    code: "TOO_EARLY",
    earliest: "2027-03-24",
  });
  assert.deepEqual(await app.changes(), []);
  assert.deepEqual(movedIn(await app.done("updateTask", { ...same, workDays: 2 })), []);
  const both = { taskId: "task_2", dueDate: "2027-03-30", workDays: 3 };
  assert.deepEqual(movedIn(await app.done("updateTask", both)), []);
});

test("rule_20_a task is overdue from the day after, in Berlin, in winter and summer", async (t) => {
  const tasks = [
    due(1, "2027-03-22"),
    due(2, "2027-03-30"),
    due(3, "2027-03-22", { state: "DONE" }),
    due(4, "2027-03-22", { state: "CANCELLED" }),
    due(5, "2027-03-22", { state: "IN_REVIEW" }),
    task(6),
  ];
  const app = await start(t, { ...SMALL, tasks });
  const steps = [
    ["2027-03-22T22:59:59Z", []],
    ["2027-03-22T23:00:00Z", ["task_1", "task_5"]],
    ["2027-03-30T21:59:59Z", ["task_1", "task_5"]],
    ["2027-03-30T22:00:00Z", ["task_1", "task_5", "task_2"]],
  ] as const;
  for (const [now, overdue] of steps) {
    await forward(app, now);
    assert.deepEqual(ids(await list(app, "tasks(filter: {overdue: true})")), overdue, now);
    const rest = await list(app, "tasks(filter: {overdue: false})", "overdue");
    assert.equal(rest.totalCount, 6 - overdue.length);
    assert.ok(rest.nodes.every((one) => one.overdue === false));
    for (const id of overdue) assert.equal((await shown(app, id)).overdue, true);
  }
});

test("rule_21_a first due date moves the tasks after it", async (t) => {
  const tasks = [
    due(1, "2027-03-23"),
    task(2, { blocked_by: ["task_1"] }),
    due(3, "2027-03-22", { blocked_by: ["task_2"] }),
  ];
  const app = await start(t, { ...SMALL, tasks });
  const early = await app.refused("updateTask", { taskId: "task_2", dueDate: "2027-03-23" });
  assert.deepEqual(early, { code: "TOO_EARLY", earliest: "2027-03-24" });
  const moved = await delay(app, "task_2", "2027-03-24");
  assert.deepEqual(moved, [["task_3", "2027-03-22", "2027-03-25"]]);
});

test("rule_21_22_more work days move the task itself, and then it is in moved", async (t) => {
  const tasks = [
    due(1, "2027-03-23"),
    due(2, "2027-03-25", { blocked_by: ["task_1"] }),
    due(3, "2027-03-30", { blocked_by: ["task_2"] }),
  ];
  const app = await start(t, { ...SMALL, tasks });
  const more = (workDays: number) => app.done("updateTask", { taskId: "task_2", workDays });
  assert.deepEqual(movedIn(await more(2)), []);
  assert.deepEqual(movedIn(await more(4)), [
    ["task_2", "2027-03-25", "2027-03-31"],
    ["task_3", "2027-03-30", "2027-04-01"],
  ]);
});

test("rule_21_more work days of a task with no blocker move nothing", async (t) => {
  const tasks = [due(1, "2027-03-23"), due(2, "2027-03-24", { blocked_by: ["task_1"] })];
  const app = await start(t, { ...SMALL, tasks });
  assert.deepEqual(movedIn(await app.done("updateTask", { taskId: "task_1", workDays: 60 })), []);
});

test("rule_21_a new blocker moves the task itself and those after it", async (t) => {
  const tasks = [
    due(1, "2027-03-31"),
    due(2, "2027-03-24"),
    due(3, "2027-03-25", { blocked_by: ["task_2"] }),
    due(4, "2027-04-07", { state: "DONE" }),
    task(5),
  ];
  const app = await start(t, { ...SMALL, tasks });
  const add = async (blockerId: string) =>
    movedIn(await app.done("addBlocker", { taskId: "task_2", blockerId }));
  assert.deepEqual(await add("task_4"), []);
  assert.deepEqual(await add("task_5"), []);
  assert.deepEqual(await add("task_1"), [
    ["task_2", "2027-03-24", "2027-04-01"],
    ["task_3", "2027-03-25", "2027-04-02"],
  ]);
});

test("rule_21_opening a cancelled task again moves it and those after it", async (t) => {
  const tasks = [
    due(1, "2027-03-31"),
    due(2, "2027-03-24", { state: "CANCELLED", blocked_by: ["task_1"], work_days: 2 }),
    due(3, "2027-03-25", { blocked_by: ["task_2"] }),
  ];
  const app = await start(t, { ...SMALL, tasks });
  assert.deepEqual(movedIn(await app.done("moveTask", { taskId: "task_2", state: "TODO" })), [
    ["task_2", "2027-03-24", "2027-04-02"],
    ["task_3", "2027-03-25", "2027-04-05"],
  ]);
});

test("rule_21_opening a done task again moves those after it", async (t) => {
  const tasks = [
    due(1, "2027-03-31", { state: "DONE" }),
    due(2, "2027-03-24", { blocked_by: ["task_1"] }),
  ];
  const app = await start(t, { ...SMALL, tasks });
  const opened = await app.done("moveTask", { taskId: "task_1", state: "IN_REVIEW" });
  assert.deepEqual(movedIn(opened), [["task_2", "2027-03-24", "2027-04-01"]]);
  for (const state of ["IN_PROGRESS", "TODO", "IN_PROGRESS"]) {
    assert.deepEqual(movedIn(await app.done("moveTask", { taskId: "task_1", state })), []);
  }
});

test("rule_23_a move past the last day refuses the whole request", async (t) => {
  const tasks = [
    due(1, "2028-12-20"),
    due(2, "2028-12-21", { blocked_by: ["task_1"] }),
    due(3, "2028-12-28", { blocked_by: ["task_2"], project_id: "project_2" }),
    due(4, "2028-12-29", { state: "CANCELLED", blocked_by: ["task_3"], work_days: 2 }),
    due(5, "2028-12-29"),
  ];
  const app = await start(t, { ...SMALL, tasks });
  const client = await reader(t, app);
  const before = await stored(client);
  const refused = [
    await app.refused("updateTask", { taskId: "task_1", dueDate: "2028-12-28", title: "Late" }),
    await app.refused("updateTask", { taskId: "task_2", workDays: 8 }),
    await app.refused("addBlocker", { taskId: "task_3", blockerId: "task_5" }),
    await app.refused("moveTask", { taskId: "task_4", state: "TODO" }),
  ];
  for (const one of refused) assert.equal(one.code, "BAD_DATE");
  assert.deepEqual(await stored(client), before);
  assert.deepEqual(await delay(app, "task_1", "2028-12-27"), [
    ["task_2", "2028-12-21", "2028-12-28"],
    ["task_3", "2028-12-28", "2028-12-29"],
  ]);
});

test("rule_23_an undated task can wait for one due on the last day", async (t) => {
  const app = await start(t, { ...SMALL, tasks: [due(1, FAR), task(2)] });
  await app.done("addBlocker", { taskId: "task_2", blockerId: "task_1" });
  await app.done("createTask", { ...create, blockedByIds: ["task_1"], workDays: 60 });
});
