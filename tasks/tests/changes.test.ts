/** Rules 24 to 31: what a change may hold, whom it shows, and the form of every text. */
import assert from "node:assert/strict";
import test from "node:test";
import { type App, type Fields, SMALL, start, task } from "./app.ts";
import { ANN, BEN, CARA, forward, NOW, shown, THREE } from "./ask.ts";

const LATER = "2027-03-22T10:30:00Z";
const project = { projectId: "project_1" };
const one = { taskId: "task_1" };

async function refusedWith(app: App, code: string, asks: [string, Fields][]): Promise<void> {
  for (const [name, input] of asks) {
    const refused = await app.refused(name as "createTask", input);
    assert.equal(refused.code, code, `${name} ${JSON.stringify(input).slice(0, 100)}`);
  }
  assert.deepEqual(await app.changes(), []);
}

test("rule_24_each field changes alone", async (t) => {
  const tasks = [task(1, { description: "Old", owner_email: BEN, due_date: "2027-03-23" })];
  const app = await start(t, { ...SMALL, tasks });
  const fields = [
    [{ projectId: "project_2" }, { project: { id: "project_2" } }],
    [{ title: "New" }, { title: "New" }],
    [{ description: "" }, { description: "" }],
    [{ ownerEmail: CARA }, { owner: { email: CARA } }],
    [{ dueDate: "2027-03-24" }, { dueDate: "2027-03-24" }],
    [{ workDays: 60 }, { workDays: 60 }],
  ];
  for (const [given, wanted] of fields) {
    await app.reset({ tasks });
    const before = await shown(app, "task_1");
    const { task: after } = await app.done("updateTask", { ...one, ...given });
    assert.deepEqual(after, { ...before, ...wanted, changedAt: NOW });
    assert.deepEqual(await shown(app, "task_1"), after);
  }
});

test("rule_24_25_no field, or null where it can't be, is malformed", async (t) => {
  const app = await start(t, { ...SMALL, tasks: THREE });
  await refusedWith(app, "MALFORMED", [
    ["updateTask", one],
    ["updateTask", { ...one, requestId: "r1" }],
    ["updateTask", { ...one, title: null }],
    ["updateTask", { ...one, description: null }],
    ["updateTask", { ...one, projectId: null }],
    ["updateTask", { ...one, workDays: null }],
    ["updateTask", { ...one, title: "x", workDays: null }],
  ]);
});

test("rule_25_null takes away the owner and the due date", async (t) => {
  const tasks = [task(1, { owner_email: BEN, due_date: "2027-03-23" })];
  const app = await start(t, { ...SMALL, tasks });
  await app.done("updateTask", { ...one, ownerEmail: null });
  const half = await shown(app, "task_1");
  assert.deepEqual([half.owner, half.dueDate], [null, "2027-03-23"]);
  await app.done("updateTask", { ...one, dueDate: null });
  assert.equal((await shown(app, "task_1")).dueDate, null);
});

test("rule_25_null when creating means the same as leaving it out", async (t) => {
  const app = await start(t);
  const empty = { description: null, requestId: null };
  const { task: made } = await app.done("createTask", {
    ...project,
    ...empty,
    title: "x",
    ownerEmail: null,
    dueDate: null,
    workDays: null,
    blockedByIds: null,
  });
  const { description, owner, dueDate, workDays, blockedBy } = made as Fields;
  assert.deepEqual(
    [description, owner, dueDate, workDays, blockedBy],
    ["", null, null, 1, { nodes: [] }],
  );
  const other = await app.done("createProject", { ...empty, name: "x", leadEmail: null });
  assert.deepEqual([other.description, other.lead], ["", null]);
});

test("rule_26_the user shows on all that the API makes, others on theirs", async (t) => {
  const app = await start(t, { ...SMALL, user: BEN, tasks: [task(1)] });
  await forward(app, LATER);
  const made = await app.done("createProject", { name: "Gamma", leadEmail: CARA });
  assert.deepEqual(made, {
    id: "project_3",
    name: "Gamma",
    description: "",
    lead: { email: CARA },
    createdBy: { email: BEN },
    createdAt: LATER,
  });
  await app.done("createTask", { projectId: "project_3", title: "x", ownerEmail: CARA });
  const { data } = await app.graphql(`{ me { email name role timeZone }
    task(id: "task_2") { createdBy { email } createdAt changedBy { email } changedAt } }`);
  const ben = { email: BEN };
  assert.deepEqual(data, {
    me: { ...ben, name: "Ben", role: "Engineer", timeZone: "Europe/Berlin" },
    task: { createdBy: ben, createdAt: LATER, changedBy: ben, changedAt: LATER },
  });
  assert.deepEqual(await app.done("addComment", { ...one, text: "Hi" }), {
    id: "comment_1",
    text: "Hi",
    author: ben,
    createdAt: LATER,
    task: { id: "task_1" },
  });
  await app.happen("create_task", { person: ANN, ...project, title: "y" });
  assert.deepEqual((await shown(app, "task_3")).changedBy, { email: ANN });
});

test("rule_27_only a real change of the task itself counts as one", async (t) => {
  const tasks = [
    task(1, { changed_by: BEN, owner_email: BEN, due_date: "2027-03-23" }),
    task(2, { changed_by: BEN }),
  ];
  const app = await start(t, { ...SMALL, tasks });
  await forward(app, LATER);
  const changed = async (id: string) => {
    const { changedBy, changedAt } = await shown(app, id);
    return (changedBy as Fields).email === ANN && changedAt === LATER;
  };
  await app.done("addComment", { ...one, text: "x" });
  const same = { title: " Task 1 ", description: "", ownerEmail: BEN, workDays: 1, ...project };
  await app.done("updateTask", { ...one, ...same, dueDate: "2027-03-23" });
  await app.done("updateTask", { taskId: "task_2", ownerEmail: null, dueDate: null });
  assert.deepEqual([await changed("task_1"), await changed("task_2")], [false, false]);
  await app.done("addBlocker", { taskId: "task_2", blockerId: "task_1" });
  assert.deepEqual([await changed("task_1"), await changed("task_2")], [false, true]);
  await app.reset({ tasks: [tasks[0], { ...task(2), blocked_by: ["task_1"] }] as typeof tasks });
  await forward(app, LATER);
  await app.done("removeBlocker", { taskId: "task_2", blockerId: "task_1" });
  assert.deepEqual([await changed("task_1"), await changed("task_2")], [false, true]);
  await app.done("moveTask", { ...one, state: "IN_PROGRESS" });
  assert.equal(await changed("task_1"), true);
});

test("rule_28_a person is named by the exact email", async (t) => {
  const app = await start(t, { ...SMALL, tasks: THREE });
  const asks = ["Ben@test.example", "Ben", "", "dan@test.example", ` ${BEN}`, `${BEN}\u0000`];
  await refusedWith(
    app,
    "UNKNOWN_PERSON",
    asks.flatMap((email): [string, Fields][] => [
      ["createProject", { name: "x", leadEmail: email }],
      ["createTask", { ...project, title: "x", ownerEmail: email }],
      ["updateTask", { ...one, ownerEmail: email }],
    ]),
  );
});

test("rule_29_a project name is taken whatever its case, accents and ends", async (t) => {
  const projects = [{ ...SMALL.projects[0], name: "Atlântico Über" }] as typeof SMALL.projects;
  const app = await start(t, { ...SMALL, projects });
  const names = ["Atlântico Über", "atlantico uber", "ATLÂNTICO ÜBER", " Atlântico Uber\t"];
  await refusedWith(
    app,
    "NAME_TAKEN",
    names.map((name) => ["createProject", { name }]),
  );
  await app.done("createProject", { name: "Atlantico  Uber 2" });
  for (const title of ["Same", "Same"]) await app.done("createTask", { ...project, title });
});

/** Every text of the table in rule 30: the mutation, the field, the most it takes, line breaks. */
const TEXTS = [
  ["createTask", "title", 200, false, { ...project }],
  ["updateTask", "title", 200, false, one],
  ["createProject", "name", 100, false, {}],
  ["createTask", "description", 10_000, true, { ...project, title: "x" }],
  ["updateTask", "description", 10_000, true, one],
  ["createProject", "description", 10_000, true, { name: "Other" }],
  ["addComment", "text", 5_000, true, one],
  ["addComment", "requestId", 100, false, { ...one, text: "x" }],
] as const;

test("rule_30_a text may have its full length in code points, and no more", async (t) => {
  const app = await start(t);
  for (const [name, field, most, , rest] of TEXTS) {
    // Two UTF-16 units each, then two code points that compose to one.
    for (const letter of ["🙂", "é"]) {
      await app.reset({ tasks: [task(1)] });
      await refusedWith(app, "MALFORMED", [[name, { ...rest, [field]: letter.repeat(most + 1) }]]);
      const answer = await app.done(name, { ...rest, [field]: `  ${letter.repeat(most)}  ` });
      if (field === "requestId") continue;
      const made = name.endsWith("Task") ? (answer.task as Fields) : answer;
      assert.equal(made[field], letter.repeat(most).normalize("NFC"), `${name} ${field}`);
    }
  }
});

test("rule_30_only a description may be empty", async (t) => {
  const app = await start(t, { ...SMALL, tasks: [task(1)] });
  for (const [name, field, , , rest] of TEXTS) {
    for (const text of ["", "   "]) {
      await app.reset({ tasks: [task(1, { description: "Old" })] });
      const input = { ...rest, [field]: text };
      if (field !== "description") {
        await refusedWith(app, "MALFORMED", [[name, input]]);
        continue;
      }
      const answer = await app.done(name, input);
      const made = name.endsWith("Task") ? (answer.task as Fields) : answer;
      assert.equal(made.description, "");
    }
  }
});

test("rule_31_control characters and halves of pairs are refused", async (t) => {
  const app = await start(t, { ...SMALL, tasks: [task(1)] });
  const always = ["\u0000", "\u0001", "\u0008", "\u000b", "\u001f", "\u007f", "\ud83d", "\ude42"];
  for (const [name, field, , breaks, rest] of TEXTS) {
    const wrong = breaks ? always : [...always, "\t", "\n", "\r"];
    await refusedWith(
      app,
      "MALFORMED",
      wrong.map((letter) => [name, { ...rest, [field]: `a${letter}b` }]),
    );
  }
  for (const [name, field, , breaks, rest] of TEXTS) {
    if (field === "requestId") continue;
    await app.reset({ tasks: [task(1)] });
    const text = breaks ? "a\tb\r\nc\nd \u0080🙂" : "a \u0080🙂";
    const answer = await app.done(name, { ...rest, [field]: text });
    const made = name.endsWith("Task") ? (answer.task as Fields) : answer;
    assert.equal(made[field], text);
  }
});

test("rule_31_work days go from 1 to 60", async (t) => {
  const app = await start(t, { ...SMALL, tasks: [task(1)] });
  const wrong = [0, -1, 61, 2_147_483_647];
  await refusedWith(
    app,
    "MALFORMED",
    wrong.flatMap((workDays): [string, Fields][] => [
      ["createTask", { ...project, title: "x", workDays }],
      ["updateTask", { ...one, workDays }],
    ]),
  );
  for (const workDays of [1.5, "2", 2_147_483_648]) {
    assert.equal((await app.change("updateTask", { ...one, workDays })).status, 400);
  }
  for (const workDays of [60, 1]) {
    await app.done("createTask", { ...project, title: "x", workDays });
    await app.done("updateTask", { ...one, workDays });
  }
});
