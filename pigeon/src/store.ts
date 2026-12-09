/** Everything kept in one SQLite file: the data loaded last, how it stands now, and the events. */

import { DatabaseSync } from "node:sqlite";
import { isDeepStrictEqual } from "node:util";

import { loaded } from "./deeds.ts";
import { Data, type Event } from "./forms.ts";
import { Phone, standing, type Message, type State } from "./phone.ts";

const TABLES = `
  CREATE TABLE IF NOT EXISTS kept (name TEXT PRIMARY KEY, body TEXT NOT NULL);
  CREATE TABLE IF NOT EXISTS events (position INTEGER PRIMARY KEY, body TEXT NOT NULL);
`;
const KEEP = "INSERT INTO kept VALUES (?, ?) ON CONFLICT (name) DO UPDATE SET body = excluded.body";

export interface Change {
  kind: string;
  id: string;
  change: "added" | "changed" | "deleted";
  before: object | null;
  after: object | null;
}

/** Those who want to know: of each change once it is saved, and of a reset. */
export interface Listener {
  changed: (events: Event[]) => void;
  reset: () => void;
}

/** One phone and one file: each change runs alone and is saved whole or not at all. */
export class Store {
  readonly listeners: Listener[] = [];
  private readonly file: DatabaseSync;
  private readonly clock: () => number;
  /** The app's own starting data, as it was given. */
  private readonly own: unknown;
  /** How it was right after the last reset. */
  private first: State;
  /** How it was last saved. */
  private saved: string;
  private phone: Phone;
  /** How often data was loaded into this file. */
  private resets: number;
  private timer: NodeJS.Timeout | undefined;

  constructor(path: string, own: unknown, clock: () => number = Date.now) {
    this.file = new DatabaseSync(path);
    this.file.exec(TABLES);
    this.clock = clock;
    this.own = own;
    this.resets = Number(this.kept("resets") ?? 0);
    const state = this.kept("state");
    if (state === undefined) {
      const fresh = this.load(own);
      this.first = fresh.first;
      this.saved = fresh.saved;
    } else {
      this.first = JSON.parse(this.kept("first") ?? "") as State;
      this.saved = state;
    }
    this.phone = this.opened();
    this.settle();
  }

  /** The app's own starting data again, or the data given. */
  reset(data: unknown = this.own): void {
    const { first, saved } = this.load(data);
    this.first = first;
    this.saved = saved;
    this.phone = this.opened();
    this.wake();
    for (const one of this.listeners) {
      one.reset();
    }
  }

  /** Another one after each reset, the same one after a restart. */
  resetId(): string {
    return `reset_${String(this.resets)}`;
  }

  read<Answer>(act: (phone: Phone) => Answer): Answer {
    this.settle();
    return act(this.phone);
  }

  write<Answer>(act: (phone: Phone) => Answer): Answer {
    this.settle();
    return this.change(act);
  }

  /** Ends a ringing that has run out by the real clock, or waits until it does. */
  settle(): void {
    if (this.phone.isRungOut()) {
      this.change((phone) => {
        phone.settle();
      });
    } else {
      this.wake();
    }
  }

  /** The events after this position, as they were sent. */
  after(position: number): string[] {
    const rows = this.file
      .prepare("SELECT body FROM events WHERE position > ? ORDER BY position")
      .all(position);
    return rows.map((row) => String(row["body"]));
  }

  /** Every record that differs from how it was after the last reset. */
  changes(): Change[] {
    this.settle();
    const { state } = this.phone;
    return [
      ...compared("call", this.first.calls, state.calls),
      ...compared("message", this.first.messages.map(record), state.messages.map(record)),
    ];
  }

  close(): void {
    clearTimeout(this.timer);
    this.file.close();
  }

  /** The change made, saved and told of; on any failure everything stands as it was. */
  private change<Answer>(act: (phone: Phone) => Answer): Answer {
    let answer: Answer;
    let saved: string;
    const { phone } = this;
    try {
      answer = act(phone);
      saved = JSON.stringify(phone.state);
      this.together(() => {
        this.file.prepare(KEEP).run("state", saved);
        for (const one of phone.events) {
          this.file
            .prepare("INSERT INTO events VALUES (?, ?)")
            .run(one.position, JSON.stringify(one));
        }
      });
    } catch (error) {
      this.phone = this.opened();
      throw error;
    }
    this.saved = saved;
    this.wake();
    const events = phone.events.splice(0);
    for (const one of this.listeners) {
      one.changed(events);
    }
    return answer;
  }

  private load(given: unknown): { first: State; saved: string } {
    const first = loaded(Data.read(given, "data"), this.clock);
    const saved = JSON.stringify(first);
    this.together(() => {
      this.file.prepare(KEEP).run("first", saved);
      this.file.prepare(KEEP).run("state", saved);
      this.file.prepare(KEEP).run("resets", String(this.resets + 1));
      this.file.exec("DELETE FROM events");
    });
    this.resets += 1;
    return { first, saved };
  }

  private together(act: () => void): void {
    this.file.exec("BEGIN IMMEDIATE");
    try {
      act();
      this.file.exec("COMMIT");
    } catch (error) {
      if (this.file.isTransaction) {
        this.file.exec("ROLLBACK");
      }
      throw error;
    }
  }

  private opened(): Phone {
    return new Phone(JSON.parse(this.saved) as State, this.clock);
  }

  private kept(name: string): string | undefined {
    const row = this.file.prepare("SELECT body FROM kept WHERE name = ?").get(name);
    return row && String(row["body"]);
  }

  private wake(): void {
    clearTimeout(this.timer);
    const { rings_out } = this.phone.state;
    if (rings_out !== null) {
      this.timer = setTimeout(
        () => {
          this.settle();
        },
        Math.max(1, rings_out - this.clock()),
      );
    }
  }
}

/** A message as GET /changes shows it. */
function record(message: Message): Omit<Message, "request_id"> {
  const { id, chat_id, from_id, answers_id, sent_at, deleted_at, read_at, people } = message;
  const text = standing(message);
  return { id, chat_id, from_id, text, answers_id, sent_at, deleted_at, read_at, people };
}

/** Nothing is ever taken out of these lists, and ids count up, so both are in the same order. */
function compared(kind: string, before: { id: string }[], after: { id: string }[]): Change[] {
  return after.flatMap((one, index): Change[] => {
    const old = before[index] ?? null;
    if (isDeepStrictEqual(old, one)) {
      return [];
    }
    return [{ kind, id: one.id, change: old ? "changed" : "added", before: old, after: one }];
  });
}
