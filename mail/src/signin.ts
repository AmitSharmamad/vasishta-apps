/**
 * OAuth for the one test user: a code with PKCE, a token for an hour, a refresh token, revoking.
 * Tokens live by the real clock, never by the mailbox's own date, and outlive a reset and a restart.
 */

import { createHash, randomBytes, timingSafeEqual } from "node:crypto";

const TOKEN_S = 3600;
const CODE_S = 300;

/** A sign-in step turned down, by OAuth's own name for the reason. */
export class Denied extends Error {}

/** Codes, access tokens and refresh tokens that work; each access token with its refresh token. */
interface Granted {
  codes: Record<string, { redirect: string; asked: string; until: number }>;
  access: Record<string, { refresh: string; until: number }>;
  refresh: string[];
}

interface Token {
  access_token: string;
  token_type: "Bearer";
  expires_in: number;
}

/** Where the sign-ins are kept as text. */
interface Kept {
  kept: (name: string) => string | undefined;
  keep: (name: string, body: string) => void;
}

function digest(text: string): Buffer {
  return createHash("sha256").update(text).digest();
}

export function challenge(verifier: string): string {
  return digest(verifier).toString("base64url");
}

function same(one: string, other: string): boolean {
  return timingSafeEqual(digest(one), digest(other));
}

function secret(): string {
  return randomBytes(32).toString("base64url");
}

export class SignIn {
  private readonly id: string;
  private readonly secret: string;
  private readonly store: Kept;
  private readonly clock: () => number;
  private granted: Granted;

  /** `clock` gives the real time in seconds. */
  constructor(id: string, secret: string, store: Kept, clock = () => Date.now() / 1000) {
    this.id = id;
    this.secret = secret;
    this.store = store;
    this.clock = clock;
    const kept = store.kept("signin");
    this.granted =
      kept === undefined ? { codes: {}, access: {}, refresh: [] } : (JSON.parse(kept) as Granted);
  }

  /** The code the browser goes back with. */
  authorize(client: string, redirect: string, asked: string, method: string): string {
    if (client !== this.id) {
      throw new Denied("unauthorized_client");
    }
    if (method !== "S256" || asked === "" || !URL.canParse(redirect)) {
      throw new Denied("invalid_request");
    }
    const code = secret();
    this.granted.codes[code] = { redirect, asked, until: this.clock() + CODE_S };
    this.save();
    return code;
  }

  client(id: string, given: string): void {
    if (!same(id, this.id) || !same(given, this.secret)) {
      throw new Denied("invalid_client");
    }
  }

  /** A code works once, for its own address and verifier. */
  exchange(code: string, redirect: string, verifier: string): Token & { refresh_token: string } {
    const held = this.granted.codes[code];
    this.granted.codes = without(this.granted.codes, ([name]) => name === code);
    this.save();
    if (!held || held.until <= this.clock()) {
      throw new Denied("invalid_grant");
    }
    if (held.redirect !== redirect || !same(held.asked, challenge(verifier))) {
      throw new Denied("invalid_grant");
    }
    const refresh = secret();
    this.granted.refresh.push(refresh);
    return { ...this.issue(refresh), refresh_token: refresh };
  }

  renew(refresh: string): Token {
    if (!this.granted.refresh.includes(refresh)) {
      throw new Denied("invalid_grant");
    }
    return this.issue(refresh);
  }

  private issue(refresh: string): Token {
    const token = secret();
    const now = this.clock();
    const access = without(this.granted.access, ([, { until }]) => until <= now);
    this.granted.access = { ...access, [token]: { refresh, until: now + TOKEN_S } };
    this.save();
    return { access_token: token, token_type: "Bearer", expires_in: TOKEN_S };
  }

  valid(header: string | undefined): boolean {
    const [kind = "", token = "", ...more] = (header ?? "").split(" ");
    const held = more.length === 0 ? this.granted.access[token] : undefined;
    return kind.toLowerCase() === "bearer" && held !== undefined && held.until > this.clock();
  }

  /** One token stops working; a refresh token takes the access tokens that came from it along. */
  revoke(token: string): void {
    const { access, refresh } = this.granted;
    this.granted.refresh = refresh.filter((one) => one !== token);
    this.granted.access = without(
      access,
      ([name, held]) => name === token || held.refresh === token,
    );
    this.save();
  }

  expire(): void {
    this.granted.access = {};
    this.save();
  }

  revokeAll(): void {
    this.granted = { codes: {}, access: {}, refresh: [] };
    this.save();
  }

  private save(): void {
    this.store.keep("signin", JSON.stringify(this.granted));
  }
}

function without<Kept>(
  kept: Record<string, Kept>,
  gone: (entry: [string, Kept]) => boolean,
): Record<string, Kept> {
  return Object.fromEntries(Object.entries(kept).filter((entry) => !gone(entry)));
}
