/** One WebSocket connection: what it is sent, what it asks for, and when it is dropped. */

import type { RawData, WebSocket } from "ws";

import { Refused } from "./errors.ts";
import { parse } from "./json.ts";
import { anything, choice, text, whole, type Form } from "./shapes.ts";

export const MOST_IN_TEXT = 64_000;
const MOST_WAITING = 1_000_000;
const AFTER_RESET = 4001;
/** Messages go out as bytes, since of a string only the characters would be counted as waiting. */
const AS_TEXT = { binary: false };

/** Something a client can ask for by its name, given as `do`. */
export interface Deed {
  fields: Form<unknown>;
  summary: string;
  act: (client: Client, given: unknown) => object;
}

/** A deed whose `act` gets what the form read; what it gives back goes into the reply. */
export function deed<Fields>(
  summary: string,
  fields: Form<Fields>,
  act: (client: Client, given: Fields) => object,
): Deed {
  return { summary, fields, act: (client, given) => act(client, given as Fields) };
}

const numberId = whole(0);
const textId = text(1, 100);

function idOf(given: unknown): string | number {
  return typeof given === "number" ? numberId.read(given, "id") : textId.read(given, "id");
}

export class Client {
  private readonly socket: WebSocket;
  private answeredPing = true;
  /** How many bytes still wait of what the client missed and asked for. */
  private missedWaiting = 0;

  constructor(socket: WebSocket) {
    this.socket = socket;
    // A broken connection closes by itself, and whenGone tells of it.
    socket.on("error", () => undefined);
    socket.on("pong", () => {
      this.answeredPing = true;
    });
  }

  send(message: object): void {
    this.sendText(JSON.stringify(message));
  }

  /** A message already written out. A client that takes in too little is dropped instead. */
  sendText(message: string): void {
    if (this.socket.bufferedAmount > MOST_WAITING + this.missedWaiting) {
      this.socket.terminate();
    } else {
      this.socket.send(Buffer.from(message), AS_TEXT);
    }
  }

  /** What the client missed, however much it is. */
  sendMissed(messages: string[]): void {
    for (const one of messages) {
      const before = this.socket.bufferedAmount;
      this.socket.send(Buffer.from(one), AS_TEXT, () => {
        this.missedWaiting -= size;
      });
      const size = this.socket.bufferedAmount - before;
      this.missedWaiting += size;
    }
  }

  /** Does what the client asks for, in order, with one reply to each, until it is told to go. */
  serve(deeds: Record<string, Deed>): void {
    this.socket.on("message", (data: RawData, isBinary: boolean) => {
      if (this.socket.readyState === this.socket.OPEN) {
        this.send({ type: "reply", ...this.reply(deeds, data as Buffer, isBinary) });
      }
    });
  }

  whenGone(act: () => void): void {
    this.socket.on("close", act);
  }

  /** Drops the client if it did not answer the last ping. */
  ping(): void {
    if (this.answeredPing) {
      this.answeredPing = false;
      this.socket.ping();
    } else {
      this.socket.terminate();
    }
  }

  /** Says that the data was reset, and closes. */
  closeAfterReset(): void {
    this.send({ type: "reset" });
    this.socket.close(AFTER_RESET, "reset");
  }

  private reply(deeds: Record<string, Deed>, data: Buffer, isBinary: boolean): object {
    let id: string | number | null = null;
    try {
      if (isBinary) {
        throw new Refused("malformed", "send JSON as a text, not as bytes");
      }
      const { id: given, do: name, ...rest } = anything.read(parse(data), "request");
      id = idOf(given);
      const wanted = choice(...Object.keys(deeds)).read(name, "do");
      const fields = deeds[wanted]?.fields.read(rest, "request");
      return { id, ok: true, ...deeds[wanted]?.act(this, fields) };
    } catch (error) {
      if (error instanceof Refused) {
        return { id, ok: false, ...error.body() };
      }
      console.error(error);
      const message = "something went wrong in the app; nothing was changed";
      return { id, ok: false, error: { code: "failed", message, details: {} } };
    }
  }
}
