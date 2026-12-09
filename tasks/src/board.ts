/** The rules on tasks, with no database and no protocol: states, blockers and due dates. */
import { type WorkingDays } from "./days.ts";
import { Refused } from "./errors.ts";
import { tidy } from "./texts.ts";

export const STATES = ["TODO", "IN_PROGRESS", "IN_REVIEW", "DONE", "CANCELLED"] as const;
export type State = (typeof STATES)[number];

const MOVES: Record<State, readonly State[]> = {
  TODO: ["IN_PROGRESS", "CANCELLED"],
  IN_PROGRESS: ["TODO", "IN_REVIEW", "CANCELLED"],
  IN_REVIEW: ["IN_PROGRESS", "DONE", "CANCELLED"],
  DONE: ["IN_REVIEW"],
  CANCELLED: ["TODO"],
};
const MOST_WORK_DAYS = 60;

export interface Task {
  id: string;
  project_id: string;
  title: string;
  description: string;
  owner_email: string | null;
  state: State;
  due_date: string | null;
  work_days: number;
  blocked_by: string[];
}

export interface Moved {
  id: string;
  from: string;
  to: string;
}

/** The fields a request may give; one left out is undefined. */
export interface TaskFields {
  projectId?: string | null;
  title?: string | null;
  description?: string | null;
  ownerEmail?: string | null;
  dueDate?: string | null;
  workDays?: number | null;
}

export interface NewTask extends TaskFields {
  projectId: string;
  title: string;
  blockedByIds?: string[] | null;
}

/** The count in an id such as task_12. */
export function numberOf(id: string): number {
  return Number(id.slice(id.indexOf("_") + 1));
}

export function byNumber(one: string, other: string): number {
  return numberOf(one) - numberOf(other);
}

export function isOpen(task: Task): boolean {
  return task.state !== "DONE" && task.state !== "CANCELLED";
}

function workDays(count: number): number {
  if (count < 1 || count > MOST_WORK_DAYS) {
    throw new Refused("MALFORMED", `workDays must be 1 to ${String(MOST_WORK_DAYS)}`);
  }
  return count;
}

function required<Value>(value: Value | null, name: string): Value {
  if (value === null) {
    throw new Refused("MALFORMED", `${name} can't be null; leave it out to keep it as it is`);
  }
  return value;
}

export class Board {
  readonly people: ReadonlySet<string>;
  readonly projects: ReadonlySet<string>;
  readonly days: WorkingDays;
  readonly tasks: Map<string, Task>;

  constructor(
    people: Iterable<string>,
    projects: Iterable<string>,
    days: WorkingDays,
    tasks: Iterable<Task>,
  ) {
    this.people = new Set(people);
    this.projects = new Set(projects);
    this.days = days;
    this.tasks = new Map(Array.from(tasks, (task) => [task.id, task]));
  }

  task(id: string): Task {
    const found = this.tasks.get(id);
    if (!found) throw new Refused("NOT_FOUND", `there is no task '${id}'`);
    return found;
  }

  /** A task whose fields and blockers may change. */
  changeable(id: string): Task {
    const task = this.task(id);
    if (!isOpen(task)) {
      throw new Refused(
        "TASK_CLOSED",
        `${id} is ${task.state}; move it to ${MOVES[task.state].join()} before changing it`,
      );
    }
    return task;
  }

  person(email: string): void {
    if (!this.people.has(email)) {
      throw new Refused("UNKNOWN_PERSON", `'${email}' is not the email of anyone in people`);
    }
  }

  project(id: string): void {
    if (!this.projects.has(id)) throw new Refused("NOT_FOUND", `there is no project '${id}'`);
  }

  openBlockers(task: Task): Task[] {
    return task.blocked_by.map((id) => this.task(id)).filter(isOpen);
  }

  followers(id: string): Task[] {
    return Array.from(this.tasks.values()).filter((task) => task.blocked_by.includes(id));
  }

  /** The first day a task can be due after its open blockers, or null when none has a date. */
  earliest(task: Task): string | null {
    const days = this.openBlockers(task)
      .map((blocker) => blocker.due_date)
      .filter((day) => day !== null)
      .map((day) => this.days.after(day, task.work_days));
    return days.sort().at(-1) ?? null;
  }

  isTooEarly(task: Task): boolean {
    if (!isOpen(task) || task.due_date === null) return false;
    const earliest = this.earliest(task);
    return earliest !== null && task.due_date < earliest;
  }

  /** A date that a request or the starting data gives: it is refused, never moved. */
  checkGiven(task: Task): void {
    if (this.isTooEarly(task)) {
      const earliest = this.earliest(task);
      throw new Refused(
        "TOO_EARLY",
        `'${task.title}' takes ${String(task.work_days)} working days after its blockers are due, ` +
          `so it can't be due before ${String(earliest)}`,
        { earliest },
      );
    }
  }

  /** Moves this task and all that wait for it, only as far as their blockers push them. */
  settle(changed: Task): Moved[] {
    const moved = new Map<string, Moved>();
    const waiting = [changed, ...this.followers(changed.id)];
    for (let task = waiting.shift(); task; task = waiting.shift()) {
      const [from, to] = [task.due_date, this.isTooEarly(task) ? this.earliest(task) : null];
      if (from === null || to === null) continue;
      task.due_date = to;
      moved.set(task.id, { id: task.id, from: moved.get(task.id)?.from ?? from, to });
      waiting.push(...this.followers(task.id));
    }
    return Array.from(moved.values()).sort((one, other) => byNumber(one.id, other.id));
  }

  create(id: string, given: NewTask): Task {
    const task: Task = {
      id,
      project_id: given.projectId,
      title: tidy("title", given.title),
      description: tidy("description", given.description ?? ""),
      owner_email: given.ownerEmail ?? null,
      state: "TODO",
      due_date: given.dueDate ?? null,
      work_days: workDays(given.workDays ?? 1),
      blocked_by: Array.from(new Set(given.blockedByIds ?? [])),
    };
    this.project(task.project_id);
    for (const blocker of task.blocked_by) this.task(blocker);
    task.blocked_by.sort(byNumber);
    if (task.owner_email !== null) this.person(task.owner_email);
    if (task.due_date !== null) this.days.check(task.due_date);
    this.checkGiven(task);
    this.tasks.set(id, task);
    return task;
  }

  update(id: string, given: TaskFields): Moved[] {
    const { projectId, title, description, ownerEmail, dueDate } = given;
    const changes: Partial<Task> = {};
    if (projectId !== undefined) changes.project_id = required(projectId, "projectId");
    if (title !== undefined) changes.title = tidy("title", required(title, "title"));
    if (description !== undefined) {
      changes.description = tidy("description", required(description, "description"));
    }
    if (ownerEmail !== undefined) changes.owner_email = ownerEmail;
    if (dueDate !== undefined) changes.due_date = dueDate;
    if (given.workDays !== undefined) {
      changes.work_days = workDays(required(given.workDays, "workDays"));
    }
    if (Object.keys(changes).length === 0) {
      throw new Refused("MALFORMED", "give at least one field to change");
    }
    const task = this.changeable(id);
    if (changes.project_id !== undefined) this.project(changes.project_id);
    if (typeof ownerEmail === "string") this.person(ownerEmail);
    if (typeof dueDate === "string") this.days.check(dueDate);
    Object.assign(task, changes);
    if (typeof dueDate === "string") this.checkGiven(task);
    return this.settle(task);
  }

  move(id: string, to: State): Moved[] {
    const task = this.task(id);
    const allowed = MOVES[task.state];
    if (!allowed.includes(to)) {
      throw new Refused(
        "WRONG_STEP",
        `${id} is ${task.state} and can't go to ${to}; from here it can go to ${allowed.join(" or ")}`,
        { allowed },
      );
    }
    if (to === "DONE") this.checkUnblocked(task);
    const reopened = !isOpen(task);
    if (reopened) this.checkNoneDoneAfter(task);
    task.state = to;
    return reopened ? this.settle(task) : [];
  }

  checkUnblocked(task: Task): void {
    const openBlockers = this.openBlockers(task).map((blocker) => blocker.id);
    if (openBlockers.length > 0) {
      throw new Refused(
        "BLOCKED",
        `${task.id} can't be DONE while it waits for ${openBlockers.join(", ")}`,
        { openBlockers },
      );
    }
  }

  checkNoneDoneAfter(task: Task): void {
    const doneTasks = this.followers(task.id)
      .filter((follower) => follower.state === "DONE")
      .map((follower) => follower.id)
      .sort(byNumber);
    if (doneTasks.length > 0) {
      throw new Refused(
        "FOLLOWER_DONE",
        `${task.id} can't be opened again while tasks it blocks are DONE: ${doneTasks.join(", ")}`,
        { doneTasks },
      );
    }
  }

  /** The shortest way from a task along its blockers to another, both included, or null. */
  way(from: string, to: string): string[] | null {
    const seen = new Set([from]);
    const ways = [[from]];
    for (const way of ways) {
      const last = way.at(-1) ?? from;
      if (last === to) return way;
      for (const blocker of this.task(last).blocked_by) {
        if (!seen.has(blocker)) ways.push([...way, blocker]);
        seen.add(blocker);
      }
    }
    return null;
  }

  checkNoCircle(id: string, blockerId: string): void {
    const way = this.way(blockerId, id);
    if (way) {
      const circle = [id, ...way];
      throw new Refused(
        "CIRCLE",
        `${id} can't wait for ${blockerId}: the tasks would wait for each other in a circle, ` +
          circle.join(" waits for "),
        { circle },
      );
    }
  }

  link(id: string, blockerId: string): Moved[] {
    this.task(id);
    this.task(blockerId);
    const task = this.changeable(id);
    this.checkNoCircle(id, blockerId);
    if (task.blocked_by.includes(blockerId)) {
      throw new Refused("ALREADY_LINKED", `${id} waits for ${blockerId} already`);
    }
    task.blocked_by = [...task.blocked_by, blockerId].sort(byNumber);
    return this.settle(task);
  }

  unlink(id: string, blockerId: string): void {
    this.task(id);
    this.task(blockerId);
    const task = this.changeable(id);
    if (!task.blocked_by.includes(blockerId)) {
      throw new Refused("NOT_LINKED", `${id} does not wait for ${blockerId}`);
    }
    task.blocked_by = task.blocked_by.filter((one) => one !== blockerId);
  }

  /** Refuses a board that no row of allowed changes could have made. */
  check(): void {
    for (const task of this.tasks.values()) {
      this.project(task.project_id);
      workDays(task.work_days);
      if (task.owner_email !== null) this.person(task.owner_email);
      if (task.due_date !== null) this.days.check(task.due_date);
      for (const blocker of task.blocked_by) this.task(blocker);
    }
    for (const task of this.tasks.values()) {
      for (const blocker of task.blocked_by) this.checkNoCircle(task.id, blocker);
      if (task.state === "DONE") this.checkUnblocked(task);
      this.checkGiven(task);
    }
  }
}
