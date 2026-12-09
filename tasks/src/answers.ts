/** What the GraphQL fields answer: each record with the names and links the schema gives it. */
import { type Queries } from "./database.ts";
import { shown } from "./days.ts";
import {
  type CommentRow,
  findBlocked,
  findBlockers,
  findComments,
  findPeople,
  findProjects,
  findTasks,
  getComment,
  getProject,
  getTask,
  type Page,
  type Paging,
  type PersonRow,
  type ProjectRow,
  type TaskFilter,
  type TaskRow,
} from "./lists.ts";
import { change, type Done, type Inputs, type Name, userOf } from "./tracker.ts";

function person(row: PersonRow) {
  return { name: row.name, email: row.email, role: row.role, timeZone: row.time_zone };
}

function connection<Row, Node>(page: Page<Row>, node: (row: Row) => Node) {
  const edges = page.edges.map((edge) => ({ cursor: edge.cursor, node: node(edge.row) }));
  return {
    nodes: edges.map((edge) => edge.node),
    edges,
    pageInfo: { hasNextPage: page.hasNextPage, endCursor: edges.at(-1)?.cursor ?? null },
    totalCount: page.totalCount,
  };
}

/** The answers read with the queries of one transaction. */
export class Answers {
  readonly queries: Queries;

  constructor(queries: Queries) {
    this.queries = queries;
  }

  async person(email: string) {
    const rows = await this.queries.rows<PersonRow>("SELECT * FROM people WHERE email = $1", [
      email,
    ]);
    return rows.map(person)[0] ?? null;
  }

  project(row: ProjectRow) {
    return {
      id: row.id,
      name: row.name,
      description: row.description,
      lead: () => (row.lead_email === null ? null : this.person(row.lead_email)),
      createdBy: () => this.person(row.created_by),
      createdAt: shown(row.created_at),
    };
  }

  task(row: TaskRow) {
    const tasks = (page: Page<TaskRow>) => connection(page, (one) => this.task(one));
    return {
      id: row.id,
      project: async () => this.project(await getProject(this.queries, row.project_id)),
      title: row.title,
      description: row.description,
      owner: () => (row.owner_email === null ? null : this.person(row.owner_email)),
      state: row.state,
      dueDate: row.due_date,
      workDays: row.work_days,
      blocked: row.blocked,
      overdue: row.overdue,
      blockedBy: async (paging: Paging) => tasks(await findBlockers(this.queries, row.id, paging)),
      blocks: async (paging: Paging) => tasks(await findBlocked(this.queries, row.id, paging)),
      comments: async (paging: Paging): Promise<unknown> =>
        connection(await findComments(this.queries, row.id, paging), (one) => this.comment(one)),
      createdBy: () => this.person(row.created_by),
      createdAt: shown(row.created_at),
      changedBy: () => this.person(row.changed_by),
      changedAt: shown(row.changed_at),
    };
  }

  comment(row: CommentRow) {
    return {
      id: row.id,
      task: async (): Promise<unknown> => this.task(await getTask(this.queries, row.task_id)),
      author: () => this.person(row.author_email),
      text: row.text,
      createdAt: shown(row.created_at),
    };
  }

  async taskChange(done: Done) {
    return {
      task: this.task(await getTask(this.queries, done.id)),
      moved: done.moved.map(({ id, from, to }) => ({
        task: async () => this.task(await getTask(this.queries, id)),
        from,
        to,
      })),
    };
  }
}

interface Asked extends Paging {
  search?: string | null;
}

interface AskedTasks extends Paging {
  filter?: TaskFilter | null;
  orderBy: "DUE_DATE" | "LAST_CHANGED";
}

interface Given<Act extends Name> {
  input: Inputs[Act] & { requestId?: string | null };
}

/** The fields of Query. */
export function queryRoot(queries: Queries) {
  const answers = new Answers(queries);
  return {
    me: async () => answers.person(await userOf(queries)),
    people: async ({ search, ...paging }: Asked) =>
      connection(await findPeople(queries, search, paging), person),
    projects: async ({ search, ...paging }: Asked) =>
      connection(await findProjects(queries, search, paging), (row) => answers.project(row)),
    tasks: async ({ filter, orderBy, ...paging }: AskedTasks) =>
      connection(await findTasks(queries, filter ?? {}, orderBy, paging), (row) =>
        answers.task(row),
      ),
    task: async ({ id }: { id: string }) => answers.task(await getTask(queries, id)),
  };
}

/** The fields of Mutation, all made by the user, with their answers as the transaction sees them. */
export function mutationRoot(queries: Queries) {
  const answers = new Answers(queries);
  const changed =
    <Act extends Name>(name: Act) =>
    async ({ input }: Given<Act>) =>
      answers.taskChange(await change(queries, null, name, input));
  return {
    createProject: async ({ input }: Given<"createProject">) => {
      const { id } = await change(queries, null, "createProject", input);
      return answers.project(await getProject(queries, id));
    },
    createTask: changed("createTask"),
    updateTask: changed("updateTask"),
    moveTask: changed("moveTask"),
    addBlocker: changed("addBlocker"),
    removeBlocker: changed("removeBlocker"),
    addComment: async ({ input }: Given<"addComment">) => {
      const { id } = await change(queries, null, "addComment", input);
      return answers.comment(await getComment(queries, id));
    },
  };
}
