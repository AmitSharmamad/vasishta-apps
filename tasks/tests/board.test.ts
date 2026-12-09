/** Random changes on a board of tasks: what must always hold does, and a date moves no more than needed. */
import assert from "node:assert/strict";
import test from "node:test";
import fc from "fast-check";
import { Board, isOpen, type Moved, STATES, type Task } from "../src/board.ts";
import { WorkingDays } from "../src/days.ts";
import { Refused } from "../src/errors.ts";

const ids = [1, 2, 3, 4, 5, 6, 7].map((number) => `task_${String(number)}`);
const id = fc.constantFrom(...ids);
const dueDate = fc.constantFrom("2027-03-22", "2027-03-24", "2027-03-25", "2027-04-01", null);
const workDays = fc.integer({ min: 1, max: 4 });

const action = fc.oneof(
  fc.record({ kind: fc.constant("link" as const), id, other: id }),
  fc.record({ kind: fc.constant("unlink" as const), id, other: id }),
  fc.record({ kind: fc.constant("move" as const), id, state: fc.constantFrom(...STATES) }),
  fc.record({
    kind: fc.constant("update" as const),
    id,
    fields: fc.record({ dueDate, workDays }, { requiredKeys: [] }),
  }),
);
type Action = typeof action extends fc.Arbitrary<infer One> ? One : never;

function boardOf(tasks: Iterable<Task>): Board {
  const days = new WorkingDays(["2027-03-26", "2027-03-29"]);
  return new Board([], ["project_1"], days, structuredClone(Array.from(tasks)));
}

function act(board: Board, one: Action): Moved[] {
  if (one.kind === "link") return board.link(one.id, one.other);
  if (one.kind === "move") return board.move(one.id, one.state);
  if (one.kind === "update") return board.update(one.id, one.fields);
  board.unlink(one.id, one.other);
  return [];
}

/** The least dates that fit, found by raising any date that is too early until none is. */
function raised(after: Board, before: Board, one: Action): (string | null)[] {
  const board = boardOf(after.tasks.values());
  for (const task of board.tasks.values()) {
    const given = one.kind === "update" && one.id === task.id ? one.fields.dueDate : undefined;
    task.due_date = given === undefined ? before.task(task.id).due_date : given;
  }
  for (let again = true; again;) {
    again = false;
    for (const task of board.tasks.values()) {
      for (const blocker of task.blocked_by.map((other) => board.task(other))) {
        if (!isOpen(task) || !isOpen(blocker) || !task.due_date || !blocker.due_date) continue;
        const least = board.days.after(blocker.due_date, task.work_days);
        if (task.due_date >= least) continue;
        task.due_date = least;
        again = true;
      }
    }
  }
  return Array.from(board.tasks.values(), (task) => task.due_date);
}

test("random changes never break the board, and move each date only as far as needed", () => {
  let worked = 0;
  let moves = 0;
  fc.assert(
    fc.property(fc.array(action, { minLength: 20, maxLength: 80 }), (actions) => {
      let board = boardOf([]);
      for (const one of ids) board.create(one, { projectId: "project_1", title: one });
      for (const one of actions) {
        const next = boardOf(board.tasks.values());
        let moved: Moved[];
        try {
          moved = act(next, one);
        } catch (error) {
          assert.ok(error instanceof Refused, String(error));
          continue;
        }
        next.check();
        const dates = Array.from(next.tasks.values(), (task) => task.due_date);
        assert.deepEqual(dates, raised(next, board, one));
        for (const { id: name, from, to } of moved) {
          assert.equal(from, board.task(name).due_date);
          assert.equal(to, next.task(name).due_date);
          assert.ok(to > from);
        }
        worked += 1;
        moves += moved.length;
        board = next;
      }
    }),
    { numRuns: 1500 },
  );
  assert.ok(
    worked > 10_000 && moves > 500,
    `only ${String(worked)} changes, ${String(moves)} moves`,
  );
});

test("the shortest circle is named, through the lower numbers", () => {
  const board = boardOf([]);
  const make = (name: string, blockedByIds: string[]) =>
    board.create(name, { projectId: "project_1", title: name, blockedByIds });
  make("task_1", []);
  make("task_2", ["task_1"]);
  make("task_10", ["task_1"]);
  make("task_11", ["task_10", "task_2"]);
  assert.throws(
    () => board.link("task_1", "task_11"),
    (error: Refused) => {
      assert.deepEqual(error.details, { circle: ["task_1", "task_11", "task_2", "task_1"] });
      return error.code === "CIRCLE";
    },
  );
});
