/** The mailbox kept in one SQLite file: the starting data, and everything as it stands now. */

import { DatabaseSync } from "node:sqlite";
import { isDeepStrictEqual } from "node:util";

import { loaded } from "./data.ts";
import { Mailbox, type News, type State, type Webhook } from "./mailbox.ts";
import type { Data } from "./shapes.ts";
import { byLabel, numberOf } from "./text.ts";

const TABLE = "CREATE TABLE IF NOT EXISTS kept (name TEXT PRIMARY KEY, body TEXT NOT NULL)";
const REPLACE = "ON CONFLICT (name) DO UPDATE SET body = excluded.body";
const WRITE = `INSERT INTO kept VALUES (?, ?) ${REPLACE}`;
const WRITE_ALL = `INSERT INTO kept VALUES ('data', ?), ('first', ?), ('state', ?) ${REPLACE}`;

/** The kinds of records in GET /changes, in their order. */
const KINDS = ["attachments", "labels", "mails", "threads", "webhooks"] as const;

export interface Change {
  kind: string;
  id: string;
  change: "added" | "changed" | "deleted";
  before: object | null;
  after: object | null;
}

/** One mailbox and one file: each change runs alone and is saved whole or not at all. */
export class Store {
  private readonly file: DatabaseSync;
  private readonly tell: (hooks: Webhook[], news: News) => void;
  /** The app's own starting data. */
  private readonly own: Data;
  /** The data loaded last. */
  private data: Data;
  private first: State;
  /** The state as it was last saved. */
  private saved: string;
  private box: Mailbox;

  constructor(path: string, data: Data, tell: (hooks: Webhook[], news: News) => void) {
    this.file = new DatabaseSync(path);
    this.file.exec(TABLE);
    this.tell = tell;
    this.own = data;
    const state = this.kept("state");
    if (state === undefined) {
      this.data = data;
      this.box = loaded(data);
      this.first = structuredClone(this.box.state);
      this.saved = this.saveAll(data, this.box);
    } else {
      this.data = JSON.parse(this.kept("data") ?? "") as Data;
      this.first = JSON.parse(this.kept("first") ?? "") as State;
      this.saved = state;
      this.box = this.opened();
    }
  }

  /** The app's own starting data again, or the data given. */
  reset(data: Data = this.own): void {
    const box = loaded(data);
    this.saved = this.saveAll(data, box);
    this.data = data;
    this.box = box;
    this.first = structuredClone(box.state);
  }

  read<Answer>(act: (box: Mailbox) => Answer): Answer {
    return act(this.box);
  }

  /** The change made, saved and told of; on any failure the mailbox stands as it was. */
  write<Answer>(act: (box: Mailbox) => Answer): Answer {
    try {
      const answer = act(this.box);
      const body = JSON.stringify(this.box.state);
      this.keep("state", body);
      this.saved = body;
      const hooks = Object.values(this.box.state.webhooks);
      for (const news of this.box.news.splice(0)) {
        this.tell(hooks, news);
      }
      return answer;
    } catch (error) {
      this.box = this.opened();
      throw error;
    }
  }

  /** Every record that differs from the start; a webhook's secret is left out. */
  changes(): Change[] {
    return KINDS.flatMap((kind) => {
      const before = records(this.first, kind);
      const after = records(this.box.state, kind);
      return [...new Set([...before.keys(), ...after.keys()])]
        .toSorted(kind === "labels" ? byLabel : (a, b) => numberOf(a) - numberOf(b))
        .flatMap((id) =>
          changed(kind.slice(0, -1), id, before.get(id) ?? null, after.get(id) ?? null),
        );
    });
  }

  kept(name: string): string | undefined {
    const row = this.file.prepare("SELECT body FROM kept WHERE name = ?").get(name);
    return row && String(row["body"]);
  }

  keep(name: string, body: string): void {
    this.file.prepare(WRITE).run(name, body);
  }

  close(): void {
    this.file.close();
  }

  private opened(): Mailbox {
    return new Mailbox(this.data.user, this.data.people, JSON.parse(this.saved) as State);
  }

  /** All three in one statement, so that a failure leaves the file as it was. */
  private saveAll(data: Data, box: Mailbox): string {
    const state = JSON.stringify(box.state);
    this.file.prepare(WRITE_ALL).run(JSON.stringify(data), state, state);
    return state;
  }
}

function records(state: State, kind: (typeof KINDS)[number]): Map<string, object> {
  if (kind === "labels") {
    return new Map(state.labels.map((name) => [name, { name }]));
  }
  if (kind === "webhooks") {
    const hooks = Object.values(state.webhooks);
    return new Map(hooks.map(({ id, url, events }) => [id, { id, url, events }]));
  }
  return new Map<string, object>(Object.entries(state[kind]));
}

function changed(kind: string, id: string, before: object | null, after: object | null): Change[] {
  if (isDeepStrictEqual(before, after)) {
    return [];
  }
  const change = before === null ? "added" : after === null ? "deleted" : "changed";
  return [{ kind, id, change, before, after }];
}
