/** The chat kept in one SQLite file: the starting data, and everything as it stands now. */

import { DatabaseSync } from "node:sqlite";
import { loaded } from "./data.ts";
import type { State } from "./shapes.ts";

const TABLE = "CREATE TABLE IF NOT EXISTS kept (name TEXT PRIMARY KEY, body TEXT NOT NULL)";
const WRITE =
  "INSERT INTO kept VALUES (?, ?) ON CONFLICT (name) DO UPDATE SET body = excluded.body";

/** The kinds of record that `changes` tells of, and where they are kept. */
const KINDS = [
  ["conversation", "conversations"],
  ["message", "messages"],
  ["scheduled", "scheduled"],
  ["webhook", "webhooks"],
] as const;

export interface Change {
  kind: string;
  id: string;
  change: "added" | "changed" | "deleted";
  before: object | null;
  after: object | null;
}

/** The records by id, without secrets. */
function records(state: State, list: (typeof KINDS)[number][1]): Map<string, object> {
  return new Map(
    state[list].map((one) => [
      one.id,
      Object.fromEntries(Object.entries(one).filter(([name]) => name !== "secret")),
    ]),
  );
}

/** Nothing here waits, so requests at the same time are carried out one after another. */
export class Store {
  private readonly file: DatabaseSync;
  /** What a reset without data loads. */
  private readonly data: unknown;
  private first: State;
  private state: State;
  private revoked: boolean;

  constructor(path: string, data: unknown) {
    this.file = new DatabaseSync(path);
    this.file.exec(TABLE);
    this.data = data;
    const kept = this.kept("state");
    this.state = (kept ?? loaded(data)) as State;
    this.first = (this.kept("first") ?? this.state) as State;
    this.revoked = this.kept("revoked") === true;
    if (kept === undefined) this.save({ first: this.first, state: this.state });
  }

  private kept(name: string): unknown {
    const row = this.file.prepare("SELECT body FROM kept WHERE name = ?").get(name);
    return row === undefined ? undefined : JSON.parse(String(row.body));
  }

  private save(rows: Record<string, unknown>): void {
    this.file.exec("BEGIN");
    try {
      const write = this.file.prepare(WRITE);
      for (const [name, body] of Object.entries(rows)) write.run(name, JSON.stringify(body));
      this.file.exec("COMMIT");
    } catch (error) {
      this.file.exec("ROLLBACK");
      throw error;
    }
  }

  read<Answer>(act: (state: State) => Answer): Answer {
    return act(this.state);
  }

  /** The change made on a copy, which takes the state's place only once it is saved. */
  write<Answer>(act: (state: State) => Answer): Answer {
    const next = structuredClone(this.state);
    const answer = act(next);
    this.save({ state: next });
    this.state = next;
    return answer;
  }

  reset(data: unknown = this.data): void {
    const fresh = loaded(data);
    this.save({ first: fresh, state: fresh });
    this.first = this.state = fresh;
  }

  /** Whether the sign-in is revoked; it outlives a reset. */
  isRevoked(): boolean {
    return this.revoked;
  }

  revoke(revoked: boolean): void {
    this.save({ revoked });
    this.revoked = revoked;
  }

  /** Every record that differs from the start, by kind, then by id, as new ids come last. */
  changes(): Change[] {
    return KINDS.flatMap(([kind, list]) => {
      const before = records(this.first, list);
      const after = records(this.state, list);
      return [...new Set([...before.keys(), ...after.keys()])].flatMap((id) => {
        const [was, is] = [before.get(id) ?? null, after.get(id) ?? null];
        if (JSON.stringify(was) === JSON.stringify(is)) return [];
        const change = was === null ? "added" : is === null ? "deleted" : "changed";
        return [{ kind, id, change, before: was, after: is }];
      });
    });
  }

  close(): void {
    this.file.close();
  }
}
