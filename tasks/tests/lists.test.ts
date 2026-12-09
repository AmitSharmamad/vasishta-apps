/** Pages of lists: each order, walked in small steps, gives every record once and in its place. */
import assert from "node:assert/strict";
import test from "node:test";
import { type App, SMALL, start, task } from "./app.ts";

interface Connection {
  nodes: { id: string }[];
  pageInfo: { hasNextPage: boolean; endCursor: string | null };
  totalCount: number;
}

async function walked(app: App, orderBy: string, first: number): Promise<string[]> {
  const found: string[] = [];
  let after: string | null = null;
  for (;;) {
    const answer = await app.graphql(
      `query ($orderBy: TaskOrder!, $first: Int, $after: String) {
        tasks(orderBy: $orderBy, first: $first, after: $after) {
          nodes { id } pageInfo { hasNextPage endCursor } totalCount
        }
      }`,
      { orderBy, first, after },
    );
    const page = answer.data?.tasks as Connection;
    found.push(...page.nodes.map((node) => node.id));
    if (!page.pageInfo.hasNextPage) return found;
    assert.equal(page.nodes.length, first);
    after = page.pageInfo.endCursor;
  }
}

const tasks = [
  task(1),
  task(2, { due_date: "2027-04-01", changed_at: "2027-03-05T10:00:00Z" }),
  task(3, { due_date: "2027-03-23", description: "For Atlântico" }),
  task(9, { due_date: "2027-04-01", changed_at: "2027-03-05T10:00:00Z" }),
  task(10, { due_date: "2027-04-01", changed_at: "2027-03-06T10:00:00Z" }),
  task(11, { title: "100% _done_", owner_email: "ben@test.example" }),
];

test("both orders hold across pages of every size", async (t) => {
  const app = await start(t, { ...SMALL, tasks });
  const orders = {
    DUE_DATE: ["task_3", "task_2", "task_9", "task_10", "task_1", "task_11"],
    LAST_CHANGED: ["task_10", "task_9", "task_2", "task_11", "task_3", "task_1"],
  };
  for (const [orderBy, wanted] of Object.entries(orders)) {
    for (const first of [1, 2, 5, 6, 100]) {
      assert.deepEqual(await walked(app, orderBy, first), wanted);
    }
  }
});

test("filters and words find the right tasks", async (t) => {
  const app = await start(t, { ...SMALL, tasks });
  const found = async (filter: object) => {
    const query = "query ($filter: TaskFilter) { tasks(filter: $filter) { nodes { id } } }";
    const page = (await app.graphql(query, { filter })).data?.tasks as Connection;
    return page.nodes.map((node) => node.id);
  };
  assert.deepEqual(await found({ search: "ATLANTICO  for" }), ["task_3"]);
  assert.deepEqual(await found({ search: "% _" }), ["task_11"]);
  assert.deepEqual(await found({ ownerEmail: "ben@test.example" }), ["task_11"]);
  assert.deepEqual(await found({ ownerEmail: "ben\u0000", hasOwner: true }), []);
  assert.deepEqual(await found({ dueTo: "2027-03-23", states: ["TODO"] }), ["task_3"]);
  assert.deepEqual(await found({ states: [] }), []);
  assert.equal((await found({ overdue: false, blocked: false, search: " " })).length, 6);
});

test("a cursor of another order, a false one and a wrong size are refused", async (t) => {
  const app = await start(t, { ...SMALL, tasks });
  const { data } = await app.graphql("{ tasks { pageInfo { endCursor } } }");
  const cursor = (data?.tasks as Connection).pageInfo.endCursor ?? "";
  const asks = [
    `orderBy: LAST_CHANGED, after: "${cursor}"`,
    'after: "x"',
    'after: ""',
    "first: 0",
    "first: 101",
  ];
  for (const ask of asks) {
    const { errors } = await app.graphql(`{ tasks(${ask}) { totalCount } }`);
    assert.equal(errors?.[0]?.extensions.code, "MALFORMED", ask);
  }
});
