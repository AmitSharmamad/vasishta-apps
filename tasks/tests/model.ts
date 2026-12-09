/** A second, plain telling of RULES.md, written without the app's code, to compare the app with. */
import { type Data } from "../src/start.ts";

export type Task = Data["tasks"][number];
export type Kept = Pick<Data, "projects" | "tasks" | "comments">;

export interface Input {
  taskId?: string;
  blockerId?: string;
  projectId?: string;
  title?: string;
  name?: string;
  text?: string;
  description?: string;
  ownerEmail?: string | null;
  leadEmail?: string | null;
  dueDate?: string | null;
  workDays?: number;
  blockedByIds?: string[];
  state?: Task["state"];
}
export interface Moved {
  id: string;
  from: string;
  to: string;
}

export const STATES = ["TODO", "IN_PROGRESS", "IN_REVIEW", "DONE", "CANCELLED"] as const;
export const ALLOWED: Record<Task["state"], Task["state"][]> = {
  TODO: ["IN_PROGRESS", "CANCELLED"],
  IN_PROGRESS: ["TODO", "IN_REVIEW", "CANCELLED"],
  IN_REVIEW: ["IN_PROGRESS", "DONE", "CANCELLED"],
  DONE: ["IN_REVIEW"],
  CANCELLED: ["TODO"],
};
const FIRST_DAY = "2026-01-01";
const LAST_DAY = "2028-12-31";
const DAY = 86_400_000;

/** What the rules refuse: the code, and the details that stand beside it. */
export class No extends Error {
  readonly extensions: Record<string, unknown>;

  constructor(code: string, details: Record<string, unknown> = {}) {
    super(code);
    this.extensions = { code, ...details };
  }
}

export function numberOf(id: string): number {
  return Number(id.slice(id.indexOf("_") + 1));
}

export function byNumber(one: string, other: string): number {
  return numberOf(one) - numberOf(other);
}

export function plain(text: string): string {
  const marks = { from: "̀", to: "ͯ" };
  return Array.from(text.normalize("NFD"))
    .filter((letter) => letter < marks.from || letter > marks.to)
    .join("")
    .toLowerCase();
}

export function isOpen(task: Task): boolean {
  return task.state !== "DONE" && task.state !== "CANCELLED";
}

export function dayAfter(day: string, step = 1): string {
  return new Date(Date.parse(day) + step * DAY).toISOString().slice(0, 10);
}

export class Model {
  data: Data;
  now: string;

  constructor(data: Data, now: string) {
    this.data = structuredClone(data);
    this.now = now;
  }

  get kept(): Kept {
    const { projects, tasks, comments } = this.data;
    return { projects, tasks, comments };
  }

  task(id: string | undefined): Task {
    const found = this.data.tasks.find((one) => one.id === id);
    if (!found) throw new No("NOT_FOUND");
    return found;
  }

  isWorking(day: string): boolean {
    const weekday = new Date(day).getUTCDay();
    return weekday !== 0 && weekday !== 6 && !this.data.holidays.some((one) => one.day === day);
  }

  /** The working day that follows `day` as the `count`th. */
  workingAfter(day: string, count: number): string {
    let found = day;
    for (let left = count; left > 0;) {
      found = dayAfter(found);
      if (this.isWorking(found)) left -= 1;
    }
    return found;
  }

  openBlockers(task: Task): Task[] {
    return task.blocked_by.map((id) => this.task(id)).filter(isOpen);
  }

  isBlocked(task: Task): boolean {
    return isOpen(task) && this.openBlockers(task).length > 0;
  }

  earliest(task: Task): string | null {
    const days = this.openBlockers(task).flatMap((one) =>
      one.due_date ? [this.workingAfter(one.due_date, task.work_days)] : [],
    );
    return days.sort().at(-1) ?? null;
  }

  /** The whole change, or a refusal that leaves everything as it was. */
  act(person: string, name: string, input: Input): { id: string; moved: Moved[] } {
    const before = structuredClone(this.data);
    try {
      const { id, given } = this.change(person, name, input);
      const moved = this.settle(person, given);
      return { id, moved };
    } catch (error) {
      this.data = before;
      throw error;
    }
  }

  /** Makes the change itself. `given` is the task whose due date the request gave. */
  private change(person: string, name: string, input: Input): { id: string; given?: string } {
    switch (name) {
      case "createProject":
        return { id: this.createProject(person, input) };
      case "createTask":
        return this.createTask(person, input);
      case "updateTask":
        return this.updateTask(person, input);
      case "moveTask":
        return { id: this.moveTask(person, input) };
      case "addBlocker":
      case "removeBlocker":
        return { id: this.linkOrUnlink(person, name, input) };
      default:
        return { id: this.addComment(person, input) };
    }
  }

  private next(kind: "project" | "task" | "comment"): string {
    const numbers = this.data[`${kind}s`].map((one) => numberOf(one.id));
    return `${kind}_${String(Math.max(0, ...numbers) + 1)}`;
  }

  private needProject(id: string | undefined): void {
    if (!this.data.projects.some((one) => one.id === id)) throw new No("NOT_FOUND");
  }

  private needPerson(email: string | null | undefined): void {
    if (email == null) return;
    if (!this.data.people.some((one) => one.email === email)) throw new No("UNKNOWN_PERSON");
  }

  private needDay(day: string | null | undefined): void {
    if (day == null) return;
    if (day < FIRST_DAY || day > LAST_DAY) throw new No("BAD_DATE");
    if (this.isWorking(day)) return;
    const near = (step: number) => {
      let found = day;
      while (!this.isWorking(found)) found = dayAfter(found, step);
      return found < FIRST_DAY || found > LAST_DAY ? null : found;
    };
    throw new No("BAD_DATE", { before: near(-1), after: near(1) });
  }

  private createProject(person: string, input: Input): string {
    const { name = "", description = "", leadEmail = null } = input;
    this.needPerson(leadEmail);
    if (this.data.projects.some((one) => plain(one.name) === plain(name))) {
      throw new No("NAME_TAKEN");
    }
    const id = this.next("project");
    const made = { created_by: person, created_at: this.now };
    this.data.projects.push({ id, name, description, lead_email: leadEmail, ...made });
    return id;
  }

  private createTask(person: string, input: Input) {
    const { projectId = "", title = "", description = "", workDays = 1, blockedByIds = [] } = input;
    this.needProject(projectId);
    for (const id of blockedByIds) this.task(id);
    this.needPerson(input.ownerEmail);
    this.needDay(input.dueDate);
    const task: Task = {
      id: this.next("task"),
      project_id: projectId,
      title,
      description,
      owner_email: input.ownerEmail ?? null,
      state: "TODO",
      due_date: input.dueDate ?? null,
      work_days: workDays,
      blocked_by: Array.from(new Set(blockedByIds)).sort(byNumber),
      created_by: person,
      created_at: this.now,
      changed_by: person,
      changed_at: this.now,
    };
    this.data.tasks.push(task);
    return { id: task.id, given: task.id };
  }

  private updateTask(person: string, input: Input) {
    const task = this.task(input.taskId);
    if (!isOpen(task)) throw new No("TASK_CLOSED");
    if (input.projectId !== undefined) this.needProject(input.projectId);
    this.needPerson(input.ownerEmail);
    this.needDay(input.dueDate);
    const before = JSON.stringify(task);
    task.project_id = input.projectId ?? task.project_id;
    task.title = input.title ?? task.title;
    task.description = input.description ?? task.description;
    task.work_days = input.workDays ?? task.work_days;
    if (input.ownerEmail !== undefined) task.owner_email = input.ownerEmail;
    if (input.dueDate !== undefined) task.due_date = input.dueDate;
    if (JSON.stringify(task) !== before) this.touch(person, task);
    return { id: task.id, ...(input.dueDate != null && { given: task.id }) };
  }

  private moveTask(person: string, { taskId, state = "TODO" }: Input): string {
    const task = this.task(taskId);
    const allowed = ALLOWED[task.state];
    if (!allowed.includes(state)) throw new No("WRONG_STEP", { allowed });
    const openBlockers = this.openBlockers(task).map((one) => one.id);
    if (state === "DONE" && openBlockers.length > 0) throw new No("BLOCKED", { openBlockers });
    const followers = this.data.tasks.filter((one) => one.blocked_by.includes(task.id));
    const doneTasks = followers.filter((one) => one.state === "DONE").map((one) => one.id);
    if (!isOpen(task) && doneTasks.length > 0) throw new No("FOLLOWER_DONE", { doneTasks });
    task.state = state;
    this.touch(person, task);
    return task.id;
  }

  private linkOrUnlink(person: string, name: string, { taskId, blockerId }: Input): string {
    const [task, blocker] = [this.task(taskId), this.task(blockerId)];
    if (!isOpen(task)) throw new No("TASK_CLOSED");
    const linked = task.blocked_by.includes(blocker.id);
    if (name === "removeBlocker") {
      if (!linked) throw new No("NOT_LINKED");
      task.blocked_by = task.blocked_by.filter((id) => id !== blocker.id);
    } else {
      const circle = this.circle(task.id, blocker.id);
      if (circle) throw new No("CIRCLE", { circle });
      if (linked) throw new No("ALREADY_LINKED");
      task.blocked_by = [...task.blocked_by, blocker.id].sort(byNumber);
    }
    this.touch(person, task);
    return task.id;
  }

  /** The shortest way from the blocker back to the task, through lower numbers if two are equal. */
  private circle(task: string, blocker: string): string[] | null {
    let ways = [[blocker]];
    const seen = new Set([blocker]);
    while (ways.length > 0) {
      const found = ways.find((way) => way.at(-1) === task);
      if (found) return [task, ...found];
      // The ways stay sorted from the start, so the first to reach a task is the lowest one.
      const longer: string[][] = [];
      for (const way of ways) {
        for (const id of this.task(way.at(-1)).blocked_by.toSorted(byNumber)) {
          if (seen.has(id)) continue;
          seen.add(id);
          longer.push([...way, id]);
        }
      }
      ways = longer;
    }
    return null;
  }

  private addComment(person: string, { taskId, text = "" }: Input): string {
    const { id: task_id } = this.task(taskId);
    const id = this.next("comment");
    this.data.comments.push({ id, task_id, author_email: person, text, created_at: this.now });
    return id;
  }

  private touch(person: string, task: Task): void {
    task.changed_by = person;
    task.changed_at = this.now;
  }

  /** Raises one due date that is too early after another, until none is. */
  private settle(person: string, given: string | undefined): Moved[] {
    const dates = new Map(this.data.tasks.map((one) => [one.id, one.due_date]));
    let past = false;
    const isEarly = (task: Task) =>
      isOpen(task) && (task.due_date ?? "9") < (this.earliest(task) ?? "");
    for (;;) {
      const early = this.data.tasks.find(isEarly);
      if (!early) break;
      const earliest = this.earliest(early);
      if (early.id === given) throw new No("TOO_EARLY", { earliest });
      early.due_date = earliest;
      past ||= (earliest ?? "") > LAST_DAY;
      this.touch(person, early);
    }
    if (past) throw new No("BAD_DATE");
    return this.data.tasks
      .flatMap(({ id, due_date: to }) => {
        const from = dates.get(id);
        return from && to && from !== to ? [{ id, from, to }] : [];
      })
      .sort((one, other) => byNumber(one.id, other.id));
  }
}
