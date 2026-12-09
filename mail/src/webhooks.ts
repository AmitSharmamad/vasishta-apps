/** Deliveries to the addresses that asked for them: signed, tried three times, then given up. */

import { createHmac, randomUUID } from "node:crypto";
import { setTimeout as wait } from "node:timers/promises";

import { Refused } from "./errors.ts";
import type { News, Webhook } from "./mailbox.ts";
import type { NewWebhook } from "./shapes.ts";
import { shown } from "./times.ts";

/** How long after a failed try the next one comes, in real seconds. */
const AGAIN_S = [10, 60];
/** How long an address has for its whole answer. */
const ANSWER_S = 10;

interface Delivery {
  id: string;
  /** The id of its webhook; a test event has none yet. */
  hook: string | null;
  url: string;
  type: string;
  body: string;
  signature: string;
}

interface Sent {
  id: string;
  type: string;
  url: string;
  tries: { at: string; status: number | null }[];
}

/** The proof in X-Mail-Signature: HMAC-SHA256 over the body's bytes. */
export function signature(secret: string, body: string): string {
  return `sha256=${createHmac("sha256", secret).update(body).digest("hex")}`;
}

function delivery(to: NewWebhook, hook: string | null, type: string, more: object): Delivery {
  const id = randomUUID();
  const body = JSON.stringify({ id, type, ...more });
  return { id, hook, url: to.url, type, body, signature: signature(to.secret, body) };
}

export class Sender {
  private readonly again: number[];
  private readonly within: number;
  private log = new Map<string, Sent>();
  private held: Map<string, Delivery> | null = null;
  private last: Delivery | null = null;
  /** The webhooks deleted since the last reset. */
  private gone = new Set<string | null>();

  constructor(again = AGAIN_S, within = ANSWER_S) {
    this.again = again;
    this.within = within;
  }

  /** The test event a new address has to accept. */
  async test(hook: NewWebhook): Promise<void> {
    if (!(await this.post(this.begun(delivery(hook, null, "webhook.test", {}))))) {
      throw new Refused(
        "webhook_refused",
        `${hook.url} did not answer the test event with a 2xx status, so no webhook was made`,
      );
    }
  }

  /** One delivery to each address that wants this kind of news. */
  tell(hooks: Webhook[], { type, mail }: News): void {
    for (const hook of hooks.filter(({ events }) => events.includes(type))) {
      const one = delivery(hook, hook.id, type, { mail });
      if (this.held) {
        this.held.set(one.id, one);
      } else {
        this.last = this.begun(one);
        void this.send(one);
      }
    }
  }

  /** The delivery, put on the list. */
  private begun(one: Delivery): Delivery {
    this.log.set(one.id, { id: one.id, type: one.type, url: one.url, tries: [] });
    return one;
  }

  /** The delivery's first try, with the later ones left to run on their own. */
  private async send(one: Delivery): Promise<void> {
    if (!this.gone.has(one.hook) && !(await this.post(one))) {
      void this.retry(one);
    }
  }

  private async retry(one: Delivery): Promise<void> {
    for (const seconds of this.again) {
      await wait(seconds * 1000, undefined, { ref: false });
      if (this.gone.has(one.hook) || (await this.post(one))) {
        return;
      }
    }
  }

  /** Whether the delivery is done with: accepted, or dropped by a reset. */
  private async post(one: Delivery): Promise<boolean> {
    const sent = this.log.get(one.id);
    if (!sent) {
      return true;
    }
    const tried = { at: shown(new Date()), status: await answered(one, this.within) };
    sent.tries.push(tried);
    return tried.status !== null && tried.status >= 200 && tried.status < 300;
  }

  /** Ends the deliveries of a deleted webhook: those held, and the tries still to come. */
  stop(hook: string): void {
    this.gone.add(hook);
    for (const one of this.held?.values() ?? []) {
      if (one.hook === hook) {
        this.held?.delete(one.id);
      }
    }
  }

  hold(): void {
    this.held ??= new Map();
  }

  /** The held deliveries sent one after another, those named first and in that order. */
  release(order: string[]): void {
    const held = this.held ?? new Map<string, Delivery>();
    const unknown = order.find((id) => !held.has(id));
    if (unknown !== undefined) {
      throw new Refused("not_found", `no held delivery '${unknown}'`);
    }
    const ids = new Set([...order, ...held.keys()]);
    const going = [...ids].flatMap((id) => held.get(id) ?? []).map((one) => this.begun(one));
    this.held = null;
    this.last = going.at(-1) ?? this.last;
    void this.sendAll(going);
  }

  private async sendAll(going: Delivery[]): Promise<void> {
    for (const one of going) {
      await this.send(one);
    }
  }

  async repeat(): Promise<void> {
    await this.post(this.latest());
  }

  async false(): Promise<void> {
    const last = this.latest();
    const wrong = signature("not-the-secret", last.body);
    await this.post(this.begun({ ...last, id: randomUUID(), signature: wrong }));
  }

  private latest(): Delivery {
    if (!this.last) {
      throw new Refused("not_found", "nothing has been delivered yet");
    }
    return this.last;
  }

  clear(): void {
    this.log = new Map();
    this.held = null;
    this.last = null;
    this.gone = new Set();
  }

  shown(): { deliveries: Sent[]; held: string[] } {
    return { deliveries: [...this.log.values()], held: [...(this.held?.keys() ?? [])] };
  }
}

/** The status the address answered with, or none when its whole answer did not come in time. */
async function answered(one: Delivery, within: number): Promise<number | null> {
  try {
    const answer = await fetch(one.url, {
      method: "POST",
      redirect: "manual",
      signal: AbortSignal.timeout(within * 1000),
      headers: {
        "Content-Type": "application/json",
        "X-Mail-Event": one.type,
        "X-Mail-Delivery": one.id,
        "X-Mail-Signature": one.signature,
      },
      body: one.body,
    });
    await answer.body?.pipeTo(new WritableStream());
    return answer.status;
  } catch {
    return null;
  }
}
