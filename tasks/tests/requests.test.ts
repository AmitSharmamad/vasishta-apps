/** Rules 37 to 41: request ids, mutations that stand alone, changes at once, one moment a query. */
import assert from "node:assert/strict";
import test from "node:test";
import { type App, type Fields, SMALL, start, task } from "./app.ts";
import { BEN, CARA, codeOf, forward, movedIn, reader, shown, stored, THREE } from "./ask.ts";

const project = { projectId: "project_1" };
const numbered = (count: number) => Array.from({ length: count }, (_, place) => place + 1);

async function counts(app: App): Promise<Fields | undefined> {
  const [found] = await app.sql(`SELECT (SELECT count(*)::int FROM projects) AS projects,
    (SELECT count(*)::int FROM tasks) AS tasks, (SELECT count(*)::int FROM comments) AS comments`);
  return found;
}

test("rule_37_every mutation is done once and answers with how things are now", async (t) => {
  const tasks = [...THREE, task(4, { due_date: "2027-03-31" })];
  const app = await start(t, { ...SMALL, tasks });
  const asks = [
    ["createProject", { name: "Gamma" }],
    ["createTask", { ...project, title: "x" }],
    ["updateTask", { taskId: "task_1", dueDate: "2027-03-24" }],
    ["moveTask", { taskId: "task_1", state: "IN_PROGRESS" }],
    ["addBlocker", { taskId: "task_2", blockerId: "task_4" }],
    ["removeBlocker", { taskId: "task_2", blockerId: "task_4" }],
    ["addComment", { taskId: "task_3", text: "x" }],
  ] as const;
  const first: Fields[] = [];
  for (const [place, [name, input]] of asks.entries()) {
    first.push(await app.done(name, { ...input, requestId: `r${String(place)}` }));
  }
  const client = await reader(t, app);
  await app.done("updateTask", { taskId: "task_1", title: "Now" });
  await forward(app, "2027-03-24T08:00:00Z");
  const before = await stored(client);
  for (const [place, [name, input]] of asks.entries()) {
    const again = await app.done(name, { ...input, requestId: `r${String(place)}` });
    const { task: now, ...rest } = again;
    const { task: old, ...same } = first[place] ?? {};
    assert.deepEqual(rest, same, name);
    if ("moved" in rest) assert.deepEqual(now, await shown(app, (old as { id: string }).id));
  }
  assert.deepEqual(await stored(client), before);
  assert.deepEqual(movedIn(first[2] ?? {}), [["task_2", "2027-03-24", "2027-03-25"]]);
  assert.deepEqual(movedIn(first[4] ?? {}), [["task_2", "2027-03-25", "2027-04-01"]]);
});

test("rule_37_an id used with another mutation or input is refused", async (t) => {
  const app = await start(t, { ...SMALL, tasks: [task(1, { owner_email: BEN }), task(2)] });
  const id = { requestId: "r1" };
  await app.done("updateTask", { ...id, taskId: "task_1", title: "x" });
  const asks = [
    ["updateTask", { taskId: "task_1", title: "X" }],
    ["updateTask", { taskId: "task_2", title: "x" }],
    ["updateTask", { taskId: "task_1", title: "x", ownerEmail: null }],
    ["updateTask", { taskId: "task_1", title: "x", ownerEmail: BEN }],
    ["updateTask", { taskId: "task_1" }],
    ["updateTask", { taskId: "task_9", title: "" }],
    ["addComment", { taskId: "task_1", text: "x" }],
    ["createProject", { name: "x" }],
  ] as const;
  for (const [name, input] of asks) {
    const refused = await app.refused(name, { ...id, ...input });
    assert.equal(refused.code, "REQUEST_ID_USED", JSON.stringify(input));
  }
  await app.done("addBlocker", { requestId: "r2", taskId: "task_1", blockerId: "task_2" });
  const link = { requestId: "r2", taskId: "task_1", blockerId: "task_2" };
  assert.equal((await app.refused("removeBlocker", link)).code, "REQUEST_ID_USED");
});

test("rule_37_left out and null differ, but a default and the order of fields do not", async (t) => {
  const app = await start(t);
  const made = await app.done("createTask", { ...project, title: "x", requestId: "r1" });
  const same = { requestId: "r1", workDays: 1, title: "x", ...project };
  assert.deepEqual(await app.done("createTask", same), made);
  const other = { ...project, title: "x", description: null, requestId: "r1" };
  assert.equal((await app.refused("createTask", other)).code, "REQUEST_ID_USED");
  const inline = await app.graphql(`mutation {
    createTask(input: {title: "x", requestId: "r1", projectId: "project_1"}) { task { id } } }`);
  assert.deepEqual(inline.data, { createTask: { task: { id: "task_1" } } });
  assert.deepEqual(await counts(app), { projects: 2, tasks: 1, comments: 0 });
});

test("rule_37_a refused request does not use up its id", async (t) => {
  const app = await start(t, { ...SMALL, tasks: THREE });
  const id = { requestId: "r1" };
  await app.refused("createTask", { ...id, projectId: "project_9", title: "x" });
  await app.refused("createTask", { ...id, ...project, title: "" });
  await app.refused("moveTask", { ...id, taskId: "task_1", state: "DONE" });
  const made = await app.done("createTask", { ...id, ...project, title: "x" });
  assert.equal((made.task as Fields).id, "task_4");
});

test("rule_30_37_white space round a request id is taken off", async (t) => {
  const app = await start(t);
  const first = await app.done("createTask", { ...project, title: "x", requestId: "ré" });
  const again = await app.done("createTask", { ...project, title: "x", requestId: "  ré " });
  assert.deepEqual(again, first);
  assert.deepEqual(await counts(app), { projects: 2, tasks: 1, comments: 0 });
});

test("rule_37_without an id the same request is done twice", async (t) => {
  const app = await start(t);
  for (const requestId of [undefined, undefined, null, null]) {
    const id = requestId === undefined ? {} : { requestId };
    await app.done("createTask", { ...project, title: "x", ...id });
  }
  assert.deepEqual(await counts(app), { projects: 2, tasks: 4, comments: 0 });
});

test("rule_38_mutations of one request run in order, also with one id twice", async (t) => {
  const app = await start(t, { ...SMALL, tasks: THREE });
  const { data, errors, status } = await app.graphql(`mutation {
    z: createTask(input: {projectId: "project_1", title: "x", requestId: "r"}) { task { id } }
    y: updateTask(input: {taskId: "task_4", dueDate: "2027-03-26"}) { task { id } }
    x: createTask(input: {projectId: "project_1", title: "x", requestId: "r"}) { task { id } }
    w: addBlocker(input: {taskId: "task_4", blockerId: "task_2"}) { task { blocked } }
    v: updateTask(input: {taskId: "task_4", title: "y"}) { task { title } }
  }`);
  assert.equal(status, 200);
  assert.deepEqual(data, {
    z: { task: { id: "task_4" } },
    y: null,
    x: { task: { id: "task_4" } },
    w: { task: { blocked: true } },
    v: { task: { title: "y" } },
  });
  assert.equal(errors?.length, 1);
  assert.deepEqual(errors[0]?.path, ["y"]);
});

test("rule_38_one malformed type stops the whole request before it runs", async (t) => {
  const app = await start(t);
  const answer = await app.graphql(`mutation {
    a: createProject(input: {name: "Gamma"}) { id }
    b: createTask(input: {projectId: "project_1", title: 5}) { task { id } }
  }`);
  assert.deepEqual([answer.status, answer.data], [400, undefined]);
  assert.deepEqual(await app.changes(), []);
});

test("rule_38_a mutation answered with an error has changed nothing", async (t) => {
  const app = await start(t, { ...SMALL, tasks: THREE });
  const { data, errors } = await app.graphql(`mutation {
    moveTask(input: {taskId: "task_1", state: IN_PROGRESS}) {
      task { id comments(first: 0) { totalCount } }
    }
  }`);
  assert.equal(errors?.[0]?.extensions.code, "MALFORMED");
  assert.equal(data?.moveTask ?? null, null);
  assert.deepEqual(await app.changes(), []);
});

test("rule_39_people who change different fields at once all succeed", async (t) => {
  const app = await start(t);
  for (const round of numbered(10)) {
    await app.reset({ tasks: [task(1), task(2)] });
    const title = `Title ${String(round)}`;
    await Promise.all([
      app.done("updateTask", { taskId: "task_1", title }),
      app.happen("update_task", { person: BEN, taskId: "task_1", ownerEmail: CARA }),
      app.happen("update_task", { person: CARA, taskId: "task_1", workDays: 7 }),
      app.done("updateTask", { taskId: "task_1", description: "All" }),
      app.done("updateTask", { taskId: "task_1", dueDate: "2027-04-07" }),
      app.done("moveTask", { taskId: "task_1", state: "IN_PROGRESS" }),
      app.done("addBlocker", { taskId: "task_1", blockerId: "task_2" }),
    ]);
    const { changedBy, changedAt, ...rest } = await shown(app, "task_1");
    assert.ok(changedBy && changedAt);
    assert.deepEqual(rest, {
      id: "task_1",
      title,
      description: "All",
      state: "IN_PROGRESS",
      dueDate: "2027-04-07",
      workDays: 7,
      blocked: true,
      overdue: false,
      project: { id: "project_1" },
      owner: { email: CARA },
      blockedBy: { nodes: [{ id: "task_2" }] },
      blocks: { nodes: [] },
    });
  }
});

test("rule_39_the same move at once works for one only", async (t) => {
  const app = await start(t, { ...SMALL, tasks: [task(1)] });
  const move = { taskId: "task_1", state: "IN_PROGRESS" };
  const answers = await Promise.all(numbered(12).map(() => app.change("moveTask", move)));
  const codes = answers.map((one) => one.errors?.[0]?.extensions.code ?? "");
  assert.deepEqual(codes.sort(), ["", ...Array<string>(11).fill("WRONG_STEP")]);
});

test("rule_39_a task is never DONE with a blocker that was opened at the same time", async (t) => {
  const app = await start(t);
  for (const round of numbered(10)) {
    await app.reset({
      tasks: [
        task(1, { state: "DONE" }),
        task(2, { state: "IN_REVIEW", blocked_by: ["task_1"] }),
        task(3),
      ],
    });
    await Promise.all([
      app.change("moveTask", { taskId: "task_1", state: "IN_REVIEW" }),
      app.change("moveTask", { taskId: "task_2", state: "DONE" }),
      app.change("addBlocker", { taskId: "task_2", blockerId: "task_3" }),
    ]);
    const broken = await app.sql(`SELECT one.id FROM tasks one
      JOIN blockers ON task_id = one.id JOIN tasks other ON other.id = blocked_by_id
      WHERE one.state = 'DONE' AND other.state NOT IN ('DONE', 'CANCELLED')`);
    assert.deepEqual(broken, [], String(round));
  }
});

test("rule_39_records made at once are counted without a gap", async (t) => {
  const app = await start(t, { ...SMALL, tasks: [task(7)] });
  const made = await Promise.all(
    numbered(30).map((number) =>
      number % 3 === 0
        ? app.change("createTask", { projectId: "project_9", title: "x" })
        : app.change("createTask", { ...project, title: "x" }),
    ),
  );
  const ids = made.flatMap((one) => {
    const answer = one.data?.createTask as { task: { id: string } } | null;
    return answer ? [answer.task.id] : [];
  });
  const wanted = numbered(20).map((number) => `task_${String(number + 7)}`);
  assert.deepEqual(new Set(ids), new Set(wanted));
  const names = await Promise.all(
    ["Uno", "UNO", "uno", "Únó"].map((name) => app.change("createProject", { name })),
  );
  assert.equal(names.filter((one) => one.errors === undefined).length, 1);
});

test("rule_40_one query sees one moment, and dates that fit each other", async (t) => {
  const tasks = [
    task(1, { due_date: "2027-04-05" }),
    task(2, { due_date: "2027-04-06", blocked_by: ["task_1"] }),
  ];
  const app = await start(t, { ...SMALL, tasks });
  let going = true;
  const writing = (async () => {
    for (let round = 0; round < 60; round += 1) {
      const day = ["2027-04-07", "2027-04-05"][round % 2];
      await app.done("updateTask", { taskId: "task_1", dueDate: day, title: `T${String(round)}` });
      if (day === "2027-04-05") {
        await app.done("updateTask", { taskId: "task_2", dueDate: "2027-04-06" });
      }
    }
    going = false;
  })();
  const fields = numbered(12).map((n) => `a${String(n)}: task(id: "task_1") { title dueDate }`);
  const query = `{ ${fields.join(" ")}
    two: task(id: "task_2") { dueDate blockedBy { nodes { title dueDate } } } }`;
  const seen = new Set<string>();
  const ask = async () => {
    while (going) {
      const { two, ...ones } = (await app.graphql(query)).data as Record<string, Fields>;
      const all = Object.values(ones).map((one) => JSON.stringify(one));
      const inside = (two?.blockedBy as { nodes: Fields[] }).nodes[0];
      assert.equal(new Set([...all, JSON.stringify(inside)]).size, 1);
      assert.ok((two?.dueDate as string) > (inside?.dueDate as string));
      seen.add(all[0] ?? "");
    }
  };
  await Promise.all([writing, ask(), ask(), ask()]);
  assert.ok(seen.size > 5);
});

test("rule_41_what the schema does not know is refused", async (t) => {
  const app = await start(t, { ...SMALL, tasks: THREE });
  const asks = [
    "{ tasks(limit: 5) { totalCount } }",
    "{ tasks(filter: {label: 5}) { totalCount } }",
    '{ task(id: "task_1") { priority } }',
    '{ task(id: "task_1", at: 1) { id } }',
    "{ me(id: 1) { email } }",
    'mutation { createProject(input: {name: "x", color: "red"}) { id } }',
    'mutation { createProject(name: "x") { id } }',
    'mutation { deleteTask(input: {taskId: "task_1"}) { id } }',
  ];
  for (const query of asks) {
    const { status, data, errors } = await app.graphql(query);
    assert.deepEqual([status, data, errors?.[0]?.extensions.code], [400, undefined, "MALFORMED"]);
  }
  for (const [name, input] of [
    ["createTask", { ...project, title: "x", state: "DONE" }],
    ["updateTask", { taskId: "task_1", title: "x", blockedByIds: [] }],
    ["updateTask", { taskId: "task_1", state: "DONE" }],
    ["moveTask", { taskId: "task_1", state: "in_progress" }],
    ["addComment", { taskId: "task_1", text: "x", author: BEN }],
  ] as const) {
    assert.equal((await app.change(name, input)).status, 400);
  }
  assert.equal(await codeOf(app, "{ me { email } }"), undefined);
  assert.deepEqual(await app.changes(), []);
});
