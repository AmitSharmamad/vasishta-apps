/** Deliveries to the addresses that asked for them: signed, tried three times, then given up. */

import { createHmac, randomUUID } from "node:crypto";
import { setTimeout as sleep } from "node:timers/promises";
import { counted, found } from "./chat.ts";
import { Refused } from "./errors.ts";
import type { Delivery, EventType, ShownMessage, State, Webhook } from "./shapes.ts";
import type { Store } from "./store.ts";
import { shown } from "./times.ts";

const VERSION = "v1";
const ANSWER_MS = 10_000;
/** How long after a failed try the next one comes, in real time. */
const AGAIN_MS = [10_000, 60_000];

export interface Told {
  message: ShownMessage;
  emoji?: string;
  person?: string;
  person_name?: string;
}

interface Answer {
  good: boolean;
  status: number | null;
  text: string;
}

export function signature(secret: string, seconds: string, body: string): string {
  const signed = `${VERSION}:${seconds}:${body}`;
  return `${VERSION}=${createHmac("sha256", secret).update(signed).digest("hex")}`;
}

/** One delivery for each address that wants this event, if the user is in the conversation. */
export function tell(state: State, type: EventType, told: Told): void {
  const where = found(state.conversations, told.message.conversation_id, "conversation");
  if (!where.members.includes(state.user)) return;
  for (const hook of state.webhooks.filter((one) => one.events.includes(type))) {
    const id = counted(state, "del");
    state.deliveries.push({
      id,
      webhook_id: hook.id,
      type,
      body: JSON.stringify({ id, type, at: state.now, ...told }),
      status: state.holding ? "held" : "waiting",
      false_proof: false,
      tries: [],
    });
  }
}

/** The held ones in the order they go out: those named first, then the others by id. */
export function release(state: State, named: string[]): string[] {
  const held = state.deliveries.filter((one) => one.status === "held");
  for (const id of named) found(held, id, "held delivery");
  const order = [...new Set([...named, ...held.map((one) => one.id)])];
  for (const one of held) one.status = "waiting";
  state.holding = false;
  return order;
}

export function removeWebhook(state: State, id: string): void {
  const hook = found(state.webhooks, id, "webhook");
  state.webhooks = state.webhooks.filter((one) => one !== hook);
  for (const one of state.deliveries) {
    const open = one.status === "held" || one.status === "waiting";
    if (one.webhook_id === id && open) one.status = "given_up";
  }
}

/** The last true delivery that arrived. */
function last(state: State): Delivery {
  const hooks = state.webhooks.map((hook) => hook.id);
  const delivered = state.deliveries.findLast(
    (one) => one.status === "delivered" && !one.false_proof && hooks.includes(one.webhook_id),
  );
  if (delivered === undefined) throw new Refused("not_found", "nothing has been delivered yet");
  return delivered;
}

export class Sender {
  private readonly store: Store;
  private readonly clock: () => number;
  private readonly again: number[];
  /** Deliveries that something here is already taking care of. */
  private readonly running = new Set<string>();
  private stop = new AbortController();

  /** The real clock and the waits, in milliseconds, can be set by tests. */
  constructor(store: Store, clock: () => number = Date.now, again: number[] = AGAIN_MS) {
    this.store = store;
    this.clock = clock;
    this.again = again;
  }

  /** Starts on every waiting delivery; called after each change that may add one, and at start. */
  wake(): void {
    for (const { id, status } of this.store.read((state) => state.deliveries)) {
      if (status === "waiting" && !this.running.has(id)) {
        this.running.add(id);
        void this.carry(id, this.stop.signal);
      }
    }
  }

  /** Drops everything under way; the store is reset or closed. */
  clear(): void {
    this.stop.abort();
    this.stop = new AbortController();
    this.running.clear();
  }

  /** Whether the address sends a challenge back, as only its true owner would let it. */
  async challenge(url: string, secret: string): Promise<void> {
    const challenge = randomUUID();
    const body = JSON.stringify({ type: "challenge", challenge });
    const { signal } = this.stop;
    const answer = await this.post({ url, secret }, { type: "challenge", body }, signal);
    if (isOver(signal) || !answer.good || !echoes(answer.text, challenge)) {
      throw new Refused(
        "address_refused",
        `${url} has to answer the challenge within 10 seconds with a 2xx status and the JSON ` +
          `{"challenge": "<the same text>"}; its answer was ${answer.status ?? "none"}`,
      );
    }
  }

  async repeat(): Promise<void> {
    const { id } = this.store.read(last);
    await this.attempt(id, this.stop.signal);
  }

  async false(): Promise<void> {
    const id = this.store.write((state) => {
      const { webhook_id, type, body } = last(state);
      const made = counted(state, "del");
      const copied = JSON.stringify({ ...(JSON.parse(body) as object), id: made });
      const rest = { status: "given_up" as const, false_proof: true, tries: [] };
      state.deliveries.push({ id: made, webhook_id, type, body: copied, ...rest });
      return made;
    });
    await this.attempt(id, this.stop.signal);
  }

  /** Sends these one after another, each with its first try; later tries go on by themselves. */
  async inOrder(ids: string[]): Promise<void> {
    const { signal } = this.stop;
    for (const id of ids) this.running.add(id);
    for (const id of ids) {
      await this.attempt(id, signal);
      if (isOver(signal)) return;
      this.running.delete(id);
      this.wake();
    }
  }

  private async carry(id: string, signal: AbortSignal): Promise<void> {
    for (;;) {
      const one = this.store.read((state) => state.deliveries.find((each) => each.id === id));
      if (one?.status !== "waiting") break;
      const wait = one.tries.length === 0 ? 0 : (this.again[one.tries.length - 1] ?? 0);
      await sleep(wait, undefined, { signal }).catch(() => undefined);
      await this.attempt(id, signal);
      if (isOver(signal)) return;
    }
    this.running.delete(id);
  }

  /** One try, and what came of it. Nothing is sent or written once the webhook is gone. */
  private async attempt(id: string, signal: AbortSignal): Promise<void> {
    if (isOver(signal)) return;
    const { one, hook } = this.store.read((state) => {
      const delivery = found(state.deliveries, id, "delivery");
      return { one: delivery, hook: hookOf(state, delivery) };
    });
    if (hook === undefined) return;
    const at = shown(this.clock());
    const secret = one.false_proof ? `not ${hook.secret}` : hook.secret;
    const { good, status } = await this.post({ url: hook.url, secret }, one, signal);
    if (isOver(signal)) return;
    this.store.write((state) => {
      const sent = found(state.deliveries, id, "delivery");
      sent.tries.push({ at, status });
      if (good) sent.status = "delivered";
      else if (sent.status === "waiting" && sent.tries.length > this.again.length) {
        sent.status = "given_up";
      }
    });
  }

  private async post(
    { url, secret }: Pick<Webhook, "url" | "secret">,
    { id, type, body }: { id?: string; type: string; body: string },
    stop: AbortSignal,
  ): Promise<Answer> {
    const seconds = String(Math.floor(this.clock() / 1000));
    try {
      const answer = await fetch(url, {
        method: "POST",
        headers: {
          ...(id !== undefined && { "X-Chat-Delivery": id }),
          "Content-Type": "application/json",
          "X-Chat-Event": type,
          "X-Chat-Time": seconds,
          "X-Chat-Signature": signature(secret, seconds, body),
        },
        body,
        redirect: "manual",
        signal: AbortSignal.any([stop, AbortSignal.timeout(ANSWER_MS)]),
      });
      return { good: answer.ok, status: answer.status, text: await answer.text() };
    } catch {
      return { good: false, status: null, text: "" };
    }
  }
}

/** Asked anew each time, as it can change during a wait. */
function isOver(signal: AbortSignal): boolean {
  return signal.aborted;
}

function hookOf(state: State, one: Delivery): Webhook | undefined {
  return state.webhooks.find((hook) => hook.id === one.webhook_id);
}

function echoes(text: string, challenge: string): boolean {
  try {
    const answer: unknown = JSON.parse(text);
    return (
      typeof answer === "object" &&
      answer !== null &&
      "challenge" in answer &&
      answer.challenge === challenge
    );
  } catch {
    return false;
  }
}
