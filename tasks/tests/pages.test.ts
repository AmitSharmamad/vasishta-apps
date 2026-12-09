/** Rules 32 to 36: the form, order, search and filters of every list. */
import assert from "node:assert/strict";
import test from "node:test";
import { type App, SMALL, start, task } from "./app.ts";
import { BEN, CARA, codeOf, forward, ids, list, listOf, type Page } from "./ask.ts";

const person = (email: string, name: string) => ({
  email: `${email}@test.example`,
  name,
  role: "",
  time_zone: "Europe/Berlin",
});
const many = Array.from({ length: 130 }, (_, place) => task(place + 1));
const comment = (number: number, created_at = "2027-03-02T09:00:00Z", text = "x") => ({
  id: `comment_${String(number)}`,
  task_id: "task_1",
  author_email: BEN,
  text,
  created_at,
});

function cursorOf(page: Page): string {
  assert.ok(page.pageInfo.endCursor !== null);
  return JSON.stringify(page.pageInfo.endCursor);
}

/** Every id of a list, walked page by page, checked on the way. */
async function walk(size: number, ask: (given: string) => Promise<Page>): Promise<unknown[]> {
  const found: unknown[] = [];
  for (let given = `first: ${String(size)}`; ;) {
    const page = await ask(given);
    found.push(...ids(page));
    assert.deepEqual(
      page.edges.map((edge) => edge.node),
      page.nodes,
    );
    assert.equal(page.pageInfo.endCursor, page.edges.at(-1)?.cursor ?? null);
    assert.equal(page.pageInfo.hasNextPage, found.length < page.totalCount);
    if (!page.pageInfo.hasNextPage) return found;
    given = `first: ${String(size)}, after: ${cursorOf(page)}`;
  }
}

test("rule_32_a page has 25 unless told otherwise, and at most 100", async (t) => {
  const app = await start(t, { ...SMALL, tasks: many });
  const sizes = [
    ["", 25],
    ["(first: null)", 25],
    ["(first: null, after: null)", 25],
    ["(first: 1)", 1],
    ["(first: 100)", 100],
  ] as const;
  for (const [given, size] of sizes) {
    const page = await list(app, `tasks${given}`);
    assert.deepEqual([page.nodes.length, page.totalCount], [size, 130]);
    assert.equal(page.pageInfo.hasNextPage, true);
  }
  for (const first of ["0", "-1", "101"]) {
    const lists = [
      `people(first: ${first})`,
      `projects(first: ${first})`,
      `tasks(first: ${first})`,
    ];
    for (const one of lists) {
      assert.equal(await codeOf(app, `{ ${one} { totalCount } }`), "MALFORMED", one);
    }
    for (const one of ["blockedBy", "blocks", "comments"]) {
      const query = `{ task(id: "task_1") { ${one}(first: ${first}) { totalCount } } }`;
      assert.equal(await codeOf(app, query), "MALFORMED", query);
    }
  }
});

test("rule_32_an empty page has no end", async (t) => {
  const app = await start(t);
  assert.deepEqual(await list(app, "tasks"), {
    nodes: [],
    edges: [],
    pageInfo: { hasNextPage: false, endCursor: null },
    totalCount: 0,
  });
  const all = await list(app, "people", "email");
  const past = await list(app, `people(after: ${cursorOf(all)})`, "email");
  assert.deepEqual([past.nodes, past.totalCount], [[], 3]);
  assert.deepEqual(past.pageInfo, { hasNextPage: false, endCursor: null });
});

test("rule_32_a cursor works only in lists of the same kind and order", async (t) => {
  const tasks = [task(1), task(2, { blocked_by: ["task_1"] }), task(3, { blocked_by: ["task_1"] })];
  const app = await start(t, { ...SMALL, tasks, comments: [comment(1), comment(2)] });
  const from = {
    people: await list(app, "people(first: 1)", "email"),
    projects: await list(app, "projects(first: 1)"),
    DUE_DATE: await list(app, "tasks(first: 2)"),
    LAST_CHANGED: await list(app, "tasks(first: 2, orderBy: LAST_CHANGED)"),
    comments: await listOf(app, "task_1", "comments(first: 1)"),
  };
  const inside = (call: string) => `task(id: "task_1") { ${call} { totalCount } }`;
  const into: Record<keyof typeof from, (after: string) => string[]> = {
    people: (after) => [`people(after: ${after}) { totalCount }`],
    projects: (after) => [`projects(after: ${after}) { totalCount }`],
    DUE_DATE: (after) => [
      `tasks(after: ${after}) { totalCount }`,
      inside(`blocks(after: ${after})`),
      inside(`blockedBy(after: ${after})`),
    ],
    LAST_CHANGED: (after) => [`tasks(orderBy: LAST_CHANGED, after: ${after}) { totalCount }`],
    comments: (after) => [inside(`comments(after: ${after})`)],
  };
  for (const [source, page] of Object.entries(from)) {
    for (const [target, asks] of Object.entries(into)) {
      for (const ask of asks(cursorOf(page))) {
        const wanted = source === target ? undefined : "MALFORMED";
        assert.equal(await codeOf(app, `{ ${ask} }`), wanted, `${source} in ${ask}`);
      }
    }
  }
  assert.deepEqual(ids(await listOf(app, "task_1", `blocks(after: ${cursorOf(from.DUE_DATE)})`)), [
    "task_3",
  ]);
});

const THREE_DATED = [
  task(1, { due_date: "2027-03-23" }),
  task(2, { due_date: "2027-03-24" }),
  task(3, { due_date: "2027-03-25" }),
  task(4),
];

async function refusedCursors(app: App, wrong: string[]): Promise<void> {
  for (const after of wrong) {
    const query = `{ tasks(after: ${JSON.stringify(after)}) { totalCount } }`;
    assert.equal(await codeOf(app, query), "MALFORMED", JSON.stringify(after));
  }
}

test("rule_32_a cursor that the app did not give is malformed", async (t) => {
  const app = await start(t, { ...SMALL, tasks: THREE_DATED });
  const cursor = (await list(app, "tasks(first: 1)")).pageInfo.endCursor ?? "";
  const made = ["null", "[]", "{}", "1", '["DUE_DATE"]', '["DUE_DATE",null,null]'];
  const coded = made.map((text) => Buffer.from(text).toString("base64url"));
  await refusedCursors(app, ["", " ", "\u0000", "task_1", ...coded, cursor.slice(0, -4)]);
  await refusedCursors(app, [cursor + cursor]);
});

test("rule_32_a cursor with something added to it is malformed", async (t) => {
  const app = await start(t, { ...SMALL, tasks: THREE_DATED });
  const cursor = (await list(app, "tasks(first: 1)")).pageInfo.endCursor ?? "";
  await refusedCursors(app, [`${cursor} `, ` ${cursor}`, `${cursor}!`]);
});

test("rule_33_a list goes on from the old place of a task that has moved", async (t) => {
  const app = await start(t, { ...SMALL, tasks: THREE_DATED });
  const next = async (after: string) => ids(await list(app, `tasks(after: ${after})`));
  const after = cursorOf(await list(app, "tasks(first: 2)"));
  await app.done("updateTask", { taskId: "task_2", dueDate: "2027-04-07" });
  assert.deepEqual(await next(after), ["task_3", "task_2", "task_4"]);
  await app.done("updateTask", { taskId: "task_2", dueDate: "2027-03-22" });
  assert.deepEqual(await next(after), ["task_3", "task_4"]);
  await app.done("updateTask", { taskId: "task_2", dueDate: null });
  assert.deepEqual(await next(after), ["task_3", "task_2", "task_4"]);
  await app.done("updateTask", { taskId: "task_3", dueDate: "2027-03-24" });
  assert.deepEqual(await next(after), ["task_3", "task_2", "task_4"]);
});

test("rule_33_the order by last change goes on from the old place too", async (t) => {
  const app = await start(t, { ...SMALL, tasks: THREE_DATED });
  const order = "orderBy: LAST_CHANGED";
  const first = await list(app, `tasks(${order}, first: 2)`);
  assert.deepEqual(ids(first), ["task_4", "task_3"]);
  await app.done("updateTask", { taskId: "task_3", title: "x" });
  const rest = await list(app, `tasks(${order}, after: ${cursorOf(first)})`);
  assert.deepEqual(ids(rest), ["task_2", "task_1"]);
  await app.done("updateTask", { taskId: "task_2", title: "x" });
  const last = await list(app, `tasks(${order}, after: ${cursorOf(first)})`);
  assert.deepEqual([ids(last), last.pageInfo.hasNextPage], [["task_1"], false]);
});

test("rule_33_a cursor without a date goes on among the undated tasks", async (t) => {
  const app = await start(t, { ...SMALL, tasks: [task(1), task(2), task(3), task(10)] });
  const after = cursorOf(await list(app, "tasks(first: 2)"));
  await app.done("updateTask", { taskId: "task_3", dueDate: "2027-03-23" });
  assert.deepEqual(ids(await list(app, `tasks(after: ${after})`)), ["task_10"]);
});

test("rule_34_people and projects go by name without case and accents", async (t) => {
  const people = [
    ...SMALL.people,
    person("z", "Äb"),
    person("y", "ac"),
    person("x", "AA"),
    person("b", "josé"),
    person("a", "Jose"),
    person("c", "JOSE"),
  ];
  const [made] = SMALL.projects;
  assert.ok(made);
  const names = ["Zeta", "öl", "Oma", "eta", "Éta 2", "opa"];
  const projects = names.map((name, place) => ({
    ...made,
    id: `project_${String(place + 1)}`,
    name,
  }));
  const app = await start(t, { ...SMALL, people, projects });
  const named = (page: Page, key: string) => page.nodes.map((node) => node[key]);
  const emails = ["x", "z", "y", "ann", "ben", "cara", "a", "b", "c"];
  assert.deepEqual(
    named(await list(app, "people", "email"), "email"),
    emails.map((one) => `${one}@test.example`),
  );
  const sorted = ["eta", "Éta 2", "öl", "Oma", "opa", "Zeta"];
  assert.deepEqual(named(await list(app, "projects", "name"), "name"), sorted);
  const walked = await walk(2, (given) => list(app, `projects(${given})`));
  assert.deepEqual(
    walked,
    sorted.map((name) => `project_${String(names.indexOf(name) + 1)}`),
  );
  const halves = await list(app, "people(first: 7)", "email");
  const rest = await list(app, `people(after: ${cursorOf(halves)})`, "email");
  assert.deepEqual(named(rest, "email"), ["b@test.example", "c@test.example"]);
});

test("rule_34_lists inside a task hold their order on pages of every size", async (t) => {
  const tasks = [
    task(1),
    task(2, { blocked_by: ["task_1"] }),
    task(9, { blocked_by: ["task_1"], due_date: "2027-04-07" }),
    task(10, { blocked_by: ["task_1"], due_date: "2027-04-07", state: "CANCELLED" }),
    task(11, { blocked_by: ["task_1"], due_date: "2027-04-06" }),
    task(12, { blocked_by: ["task_2", "task_9", "task_10", "task_11"] }),
  ];
  const comments = [
    comment(1, "2027-03-05T09:00:00Z"),
    comment(2, "2027-03-03T09:00:00Z"),
    comment(9, "2027-03-04T09:00:00Z"),
    comment(10, "2027-03-04T09:00:00Z"),
  ];
  const app = await start(t, { ...SMALL, tasks, comments });
  const linked = ["task_11", "task_9", "task_10", "task_2"];
  for (const size of [1, 2, 3, 4, 100]) {
    const inside = (id: string, name: string) =>
      walk(size, (given) => listOf(app, id, `${name}(${given})`));
    assert.deepEqual(await inside("task_1", "blocks"), linked);
    assert.deepEqual(await inside("task_12", "blockedBy"), linked);
    const oldest = ["comment_2", "comment_9", "comment_10", "comment_1"];
    assert.deepEqual(await inside("task_1", "comments"), oldest);
  }
});

async function found(app: App, filter: object): Promise<unknown[]> {
  const { data, errors } = await app.graphql(
    "query ($filter: TaskFilter) { tasks(filter: $filter) { nodes { id } totalCount } }",
    { filter },
  );
  assert.equal(errors, undefined);
  return ids(data?.tasks as Page);
}

test("rule_35_every word must be found, anywhere in the title and description", async (t) => {
  const tasks = [
    task(1, { title: "Atlântico map", description: "Über Lisbon\nroutes" }),
    task(2, { title: "Map only", description: "50% off\\now" }),
    task(3, { title: "abc", description: "def" }),
  ];
  const app = await start(t, { ...SMALL, tasks, comments: [comment(1, undefined, "secret")] });
  const asks: [string, number[]][] = [
    ["MAP", [1, 2]],
    ["  routes   ATLANTICO ", [1]],
    ["lant uber", [1]],
    ["atlântico ÜBER", [1]],
    ["map map", [1, 2]],
    ["map nothing", []],
    ["secret", []],
    ["cd", []],
    ["abcdef", []],
    ["%", [2]],
    ["\\n", [2]],
    ["o_l", []],
    ["", [1, 2, 3]],
    ["   ", [1, 2, 3]],
  ];
  for (const [search, numbers] of asks) {
    const wanted = numbers.map((number) => `task_${String(number)}`);
    assert.deepEqual(await found(app, { search }), wanted, search);
  }
});

test("rule_35_people are found by name and email, projects by name and description", async (t) => {
  const projects = SMALL.projects.map((one) => ({ ...one, description: `The ${one.id} Café` }));
  const people = [...SMALL.people, person("li", "José Lindqvist")];
  const app = await start(t, { ...SMALL, projects, people, comments: [] });
  const asks = [
    ['people(search: "JOSE li@")', "li@test.example"],
    ['people(search: "cara")', CARA],
    ['people(search: "designer")', undefined],
    ['projects(search: "cafe beta")', "project_2"],
    ['projects(search: "project_1")', "project_1"],
    ['projects(search: "ann@")', undefined],
  ] as const;
  for (const [call, wanted] of asks) {
    const key = call.startsWith("people") ? "email" : "id";
    const { nodes, totalCount } = await list(app, call, key);
    assert.deepEqual([nodes[0]?.[key], totalCount], [wanted, wanted ? 1 : 0], call);
  }
});

test("rule_30_31_a search has at most 200 characters and no control characters", async (t) => {
  const app = await start(t);
  for (const one of ["people", "projects", "tasks"]) {
    const ask = (search: string) => {
      const text = JSON.stringify(search);
      const given = one === "tasks" ? `filter: {search: ${text}}` : `search: ${text}`;
      return codeOf(app, `{ ${one}(${given}) { totalCount } }`);
    };
    assert.equal(await ask(` ${"🙂".repeat(200)} `), undefined);
    for (const search of ["🙂".repeat(201), "a\u0000b", "a\nb", "a\tb", "a\u007fb", "a\ud83db"]) {
      assert.equal(await ask(search), "MALFORMED", JSON.stringify(search).slice(0, 20));
    }
  }
});

test("rule_36_a task must fit all filters that count", async (t) => {
  const tasks = [
    task(1, { due_date: "2027-03-18", owner_email: BEN }),
    task(2, { due_date: "2027-03-23", owner_email: BEN, project_id: "project_2" }),
    task(3, { due_date: "2027-03-25", state: "DONE" }),
    task(4, { blocked_by: ["task_1"], state: "IN_PROGRESS" }),
    task(5, { due_date: "2027-03-18", state: "CANCELLED", owner_email: CARA }),
  ];
  const app = await start(t, { ...SMALL, tasks });
  const nothing = {
    search: null,
    projectId: null,
    ownerEmail: null,
    hasOwner: null,
    states: null,
    blocked: null,
    overdue: null,
    dueFrom: null,
    dueTo: null,
  };
  const asks: [object, number[]][] = [
    [{}, [1, 5, 2, 3, 4]],
    [nothing, [1, 5, 2, 3, 4]],
    [{ states: [] }, []],
    [{ states: ["TODO", "CANCELLED", "TODO"] }, [1, 5, 2]],
    [{ hasOwner: true }, [1, 5, 2]],
    [{ hasOwner: false }, [3, 4]],
    [{ hasOwner: false, ownerEmail: BEN }, []],
    [{ ownerEmail: BEN }, [1, 2]],
    [{ ownerEmail: "BEN@test.example" }, []],
    [{ ownerEmail: "" }, []],
    [{ projectId: "project_2", ownerEmail: BEN }, [2]],
    [{ projectId: "project_9" }, []],
    [{ projectId: "" }, []],
    [{ overdue: true }, [1]],
    [{ overdue: false }, [5, 2, 3, 4]],
    [{ blocked: true }, [4]],
    [{ blocked: false, states: ["IN_PROGRESS"] }, []],
    [{ dueFrom: "2027-03-23", dueTo: "2027-03-25" }, [2, 3]],
    [{ dueFrom: "2027-03-24", dueTo: "2027-03-28" }, [3]],
    [{ dueFrom: "2027-03-25", dueTo: "2027-03-23" }, []],
    [{ dueFrom: "0001-01-01" }, [1, 5, 2, 3]],
    [{ dueTo: "9999-12-31" }, [1, 5, 2, 3]],
    [{ dueTo: "2027-03-17" }, []],
  ];
  for (const [filter, numbers] of asks) {
    const wanted = numbers.map((number) => `task_${String(number)}`);
    assert.deepEqual(await found(app, filter), wanted, JSON.stringify(filter));
  }
  assert.equal((await list(app, "tasks(filter: null)")).totalCount, 5);
  for (const filter of [{ states: [null] }, { states: ["OPEN"] }, { dueTo: "2027-02-30" }]) {
    const query = "query ($filter: TaskFilter) { tasks(filter: $filter) { totalCount } }";
    assert.equal((await app.graphql(query, { filter })).status, 400);
  }
});

test("rule_36_overdue and blocked follow the time and the blockers on later pages", async (t) => {
  const tasks = Array.from({ length: 9 }, (_, place) =>
    task(place + 1, { due_date: "2027-03-22", ...(place % 2 === 0 && { state: "DONE" }) }),
  );
  const app = await start(t, { ...SMALL, tasks });
  await forward(app, "2027-03-23T08:00:00Z");
  const walked = await walk(3, (given) => list(app, `tasks(filter: {overdue: true}, ${given})`));
  assert.deepEqual(walked, ["task_2", "task_4", "task_6", "task_8"]);
});
