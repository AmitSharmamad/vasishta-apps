/** The test controls, on their own port: reset, time, changes, and what happens from outside. */
import { type IncomingMessage, type Server } from "node:http";
import { type Database } from "./database.ts";
import { isMoment, shown } from "./days.ts";
import { Refused } from "./errors.ts";
import { bodyOf, fields, json, pathOf, type Reply, serve } from "./http.ts";
import { shaped } from "./shapes.ts";
import { type SignIn } from "./signin.ts";
import { changes, load } from "./start.ts";
import { change, holdTime, type Inputs, type Name } from "./tracker.ts";

/** What another person can do: the change, and the input it takes. */
const HAPPENINGS = new Map<unknown, [Name, string]>([
  ["create_task", ["createTask", "CreateTaskInput"]],
  ["update_task", ["updateTask", "UpdateTaskInput"]],
  ["move_task", ["moveTask", "MoveTaskInput"]],
  ["add_blocker", ["addBlocker", "BlockerInput"]],
  ["remove_blocker", ["removeBlocker", "BlockerInput"]],
  ["add_comment", ["addComment", "AddCommentInput"]],
]);

class Controls {
  readonly database: Database;
  readonly signin: SignIn;
  readonly data: unknown;

  constructor(database: Database, signin: SignIn, data: unknown) {
    this.database = database;
    this.signin = signin;
    this.data = data;
  }

  async health() {
    return { now: shown(await this.database.now()) };
  }

  async reset(body: string) {
    const data = body === "" ? this.data : json(body);
    await this.database.transaction("READ WRITE", async (queries) => {
      await holdTime(queries);
      await load(queries, data);
      await this.database.resetReader(queries);
    });
    return this.health();
  }

  async forward(body: string) {
    const { now, ...rest } = fields(body);
    if (typeof now !== "string" || !isMoment(now) || Object.keys(rest).length > 0) {
      throw new Refused("MALFORMED", 'the body must be like {"now": "2027-03-22T08:00:00Z"}');
    }
    await this.database.transaction("READ WRITE", async (queries) => {
      const before = await holdTime(queries);
      if (now < before) {
        throw new Refused("MALFORMED", `the time only moves forward, and it is ${before}`);
      }
      await queries.rows("UPDATE app_time SET now = $1", [now]);
    });
    return this.health();
  }

  async happen(body: string) {
    const { name, person, ...input } = fields(body);
    if (name === "expire_tokens") {
      await this.signin.expire();
      return { done: name };
    }
    const found = HAPPENINGS.get(name);
    if (!found) {
      const names = Array.from(HAPPENINGS.keys()).join(", ");
      throw new Refused("MALFORMED", `name must be one of ${names}, expire_tokens`);
    }
    const [act, type] = found;
    const other = await this.otherPerson(person);
    const given = shaped(type, input) as Inputs[Name];
    return this.database.transaction("READ WRITE", (queries) => change(queries, other, act, given));
  }

  async otherPerson(email: unknown): Promise<string> {
    if (typeof email !== "string") throw new Refused("MALFORMED", "person must be an email");
    const people = await this.database.rows<{ email: string; is_me: boolean }>(
      "SELECT email, is_me FROM people",
    );
    const found = people.find((one) => one.email === email);
    if (!found) throw new Refused("UNKNOWN_PERSON", `'${email}' is not in people`);
    if (found.is_me) {
      throw new Refused("MALFORMED", "this is for other people; the user acts through the API");
    }
    return email;
  }

  async answer(request: IncomingMessage): Promise<Reply> {
    const body = await bodyOf(request);
    switch (`${request.method ?? ""} ${pathOf(request)}`) {
      case "GET /health":
        return { status: 200, body: await this.health() };
      case "POST /reset":
        return { status: 200, body: await this.reset(body) };
      case "PUT /time":
        return { status: 200, body: await this.forward(body) };
      case "GET /changes":
        return { status: 200, body: { changes: await changes(this.database) } };
      case "POST /happen":
        return { status: 200, body: await this.happen(body) };
      default:
        return failed(404, new Refused("NOT_FOUND", "there is no such path and method"));
    }
  }
}

function failed(status: number, { code, message, details }: Refused): Reply {
  return { status, body: { error: { code, message, details } } };
}

export function controls(database: Database, signin: SignIn, data: unknown): Server {
  const held = new Controls(database, signin, data);
  return serve(async (request) => {
    try {
      return await held.answer(request);
    } catch (error) {
      if (error instanceof Refused) return failed(400, error);
      console.error(error);
      return failed(500, new Refused("INTERNAL", String(error)));
    }
  });
}
