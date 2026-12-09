/** Who may come in: the token of programs, and tickets for one WebSocket connection each. */

import { randomBytes, timingSafeEqual } from "node:crypto";

import { Refused } from "./errors.ts";

export const TICKET_SECONDS = 30;
const BEARER = "bearer ";

export class SignIn {
  private readonly token: string;
  /** The real clock, in milliseconds. */
  private readonly clock: () => number;
  /** Each ticket not used yet, and when it runs out. */
  private readonly tickets = new Map<string, number>();

  constructor(token: string, clock: () => number = Date.now) {
    this.token = token;
    this.clock = clock;
  }

  /** Refuses anything but the token in an Authorization header. */
  check(authorization = ""): void {
    const isBearer = authorization.toLowerCase().startsWith(BEARER);
    const given = Buffer.from(isBearer ? authorization.slice(BEARER.length) : "");
    const wanted = Buffer.from(this.token);
    if (given.length !== wanted.length || !timingSafeEqual(given, wanted)) {
      throw new Refused("not_signed_in", "the bearer token is missing or wrong");
    }
  }

  ticket(): string {
    const now = this.clock();
    for (const [ticket, end] of this.tickets) {
      if (end <= now) {
        this.tickets.delete(ticket);
      }
    }
    const made = randomBytes(24).toString("base64url");
    this.tickets.set(made, now + TICKET_SECONDS * 1000);
    return made;
  }

  /** Uses a ticket up, once its connection stands. */
  use(ticket: string): void {
    this.tickets.delete(ticket);
  }

  /** Refuses a ticket that opens nothing. */
  checkTicket(ticket: string): void {
    const end = this.tickets.get(ticket);
    if (end === undefined || end <= this.clock()) {
      const text = "the ticket is wrong, used or older than 30 seconds; get a new one";
      throw new Refused("not_signed_in", text);
    }
  }
}
