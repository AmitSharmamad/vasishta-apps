/** Rules 1 to 6 and 8 to 10: the steps of a task, what closes it and what blocks it. */
import assert from "node:assert/strict";
import test from "node:test";
import { SMALL, start, task } from "./app.ts";
import { ids, list, NOW, shown } from "./ask.ts";
import { ALLOWED, STATES } from "./model.ts";

test("rule_1_a new task is TODO", async (t) => {
  const app = await start(t);
  const made = await app.done("createTask", { projectId: "project_1", title: "New" });
  assert.deepEqual(made, {
    task: {
      id: "task_1",
      title: "New",
      description: "",
      state: "TODO",
      dueDate: null,
      workDays: 1,
      blocked: false,
      overdue: false,
      project: { id: "project_1" },
      owner: null,
      blockedBy: { nodes: [] },
      blocks: { nodes: [] },
      changedBy: { email: "ann@test.example" },
      changedAt: NOW,
    },
    moved: [],
  });
});

test("rule_2_3_4_every pair of states is allowed or refused as written", async (t) => {
  const app = await start(t);
  for (const from of STATES) {
    for (const to of STATES) {
      await app.reset({ tasks: [task(1, { state: from })] });
      const input = { taskId: "task_1", state: to };
      if (ALLOWED[from].includes(to)) {
        await app.done("moveTask", input);
        assert.equal((await shown(app, "task_1")).state, to);
      } else {
        const refused = await app.refused("moveTask", input);
        assert.deepEqual(refused, { code: "WRONG_STEP", allowed: ALLOWED[from] }, `${from} ${to}`);
        assert.equal((await shown(app, "task_1")).state, from);
      }
    }
  }
});

test("rule_4_allowed lists DONE also while the task is blocked", async (t) => {
  const tasks = [task(1), task(2, { state: "IN_REVIEW", blocked_by: ["task_1"] })];
  const app = await start(t, { ...SMALL, tasks });
  const refused = await app.refused("moveTask", { taskId: "task_2", state: "TODO" });
  assert.deepEqual(refused.allowed, ["IN_PROGRESS", "DONE", "CANCELLED"]);
});

test("rule_5_a closed task takes only comments and a move", async (t) => {
  const app = await start(t);
  for (const state of ["DONE", "CANCELLED"] as const) {
    await app.reset({ tasks: [task(1), task(2, { state, blocked_by: [] }), task(3)] });
    const link = { taskId: "task_2", blockerId: "task_1" };
    const asks = [
      await app.refused("updateTask", { taskId: "task_2", title: "x" }),
      await app.refused("updateTask", { taskId: "task_2", title: "Task 2" }),
      await app.refused("addBlocker", link),
      await app.refused("removeBlocker", link),
    ];
    for (const one of asks) assert.deepEqual(one, { code: "TASK_CLOSED" });
    await app.done("addComment", { taskId: "task_2", text: "Still here" });
    await app.done("moveTask", {
      taskId: "task_2",
      state: state === "DONE" ? "IN_REVIEW" : "TODO",
    });
    await app.done("updateTask", { taskId: "task_2", title: "x" });
  }
});

test("rule_6_the API has no way to delete anything", async (t) => {
  const app = await start(t);
  const { data } = await app.graphql("{ __schema { mutationType { fields { name } } } }");
  const schema = data as { __schema: { mutationType: { fields: { name: string }[] } } };
  assert.deepEqual(schema.__schema.mutationType.fields.map((one) => one.name).sort(), [
    "addBlocker",
    "addComment",
    "createProject",
    "createTask",
    "moveTask",
    "removeBlocker",
    "updateTask",
  ]);
});

test("rule_8_a task is blocked while it and one of its blockers are open", async (t) => {
  const app = await start(t);
  for (const mine of STATES) {
    for (const other of STATES) {
      const isOpen = (state: string) => state !== "DONE" && state !== "CANCELLED";
      // Data with a DONE task and an open blocker breaks rule 9.
      if (mine === "DONE" && isOpen(other)) continue;
      await app.reset({
        tasks: [
          task(1, { state: other }),
          task(2, { state: "DONE" }),
          task(3, { state: mine, blocked_by: ["task_1", "task_2"] }),
        ],
      });
      const blocked = isOpen(mine) && isOpen(other);
      const found = await shown(app, "task_3");
      assert.equal(found.blocked, blocked, `${mine} after ${other}`);
      assert.equal((found.blockedBy as { nodes: object[] }).nodes.length, 2);
      const wanted = blocked ? ["task_3"] : [];
      assert.deepEqual(ids(await list(app, "tasks(filter: {blocked: true})")), wanted);
      assert.equal((await list(app, "tasks(filter: {blocked: false})")).totalCount, 3 - +blocked);
    }
  }
});

test("rule_9_only the last open blocker keeps a task from DONE", async (t) => {
  const review = { state: "IN_REVIEW" as const };
  const tasks = [
    task(2, review),
    task(3, { state: "DONE" }),
    task(4, { blocked_by: ["task_2", "task_3", "task_10"] }),
    task(10, review),
  ];
  const app = await start(t, { ...SMALL, tasks });
  const move = { taskId: "task_4" };
  await app.done("moveTask", { ...move, state: "CANCELLED" });
  for (const state of ["TODO", "IN_PROGRESS", "TODO", "IN_PROGRESS", "IN_REVIEW"]) {
    await app.done("moveTask", { ...move, state });
  }
  const { code, openBlockers } = await app.refused("moveTask", { ...move, state: "DONE" });
  assert.deepEqual([code, (openBlockers as string[]).sort()], ["BLOCKED", ["task_10", "task_2"]]);
  await app.done("moveTask", { taskId: "task_2", state: "DONE" });
  const one = await app.refused("moveTask", { ...move, state: "DONE" });
  assert.deepEqual(one, { code: "BLOCKED", openBlockers: ["task_10"] });
  await app.done("moveTask", { taskId: "task_10", state: "CANCELLED" });
  await app.done("moveTask", { ...move, state: "DONE" });
  assert.equal((await shown(app, "task_4")).state, "DONE");
});

test("rule_10_a closed task stays closed while a task after it is DONE", async (t) => {
  const app = await start(t);
  for (const state of ["DONE", "CANCELLED"] as const) {
    const after = { blocked_by: ["task_1"] };
    await app.reset({
      tasks: [
        task(1, { state }),
        task(2, { ...after, state: "DONE" }),
        task(3, after),
        task(4, { ...after, state: "CANCELLED" }),
      ],
    });
    const open = { taskId: "task_1", state: state === "DONE" ? "IN_REVIEW" : "TODO" };
    const refused = await app.refused("moveTask", open);
    assert.deepEqual(refused, { code: "FOLLOWER_DONE", doneTasks: ["task_2"] });
    await app.done("moveTask", { taskId: "task_2", state: "IN_REVIEW" });
    await app.done("moveTask", open);
    assert.equal((await shown(app, "task_2")).blocked, true);
  }
});

test("rule_10_only the tasks right after it count", async (t) => {
  const tasks = [
    task(1, { state: "DONE" }),
    task(2, { state: "CANCELLED", blocked_by: ["task_1"] }),
    task(3, { state: "DONE", blocked_by: ["task_2"] }),
  ];
  const app = await start(t, { ...SMALL, tasks });
  await app.done("moveTask", { taskId: "task_1", state: "IN_REVIEW" });
  assert.equal((await shown(app, "task_1")).state, "IN_REVIEW");
});
