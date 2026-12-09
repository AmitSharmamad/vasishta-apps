/** App-to-app OAuth: the client's id and secret for a token that lasts an hour of real time. */
import { createHash, randomBytes, timingSafeEqual } from "node:crypto";
import { type Queries } from "./database.ts";

const TOKEN_S = 3600;

/** A request for a token turned down, by OAuth's own name for the reason. */
export class Denied extends Error {}

function hash(text: string): string {
  return createHash("sha256").update(text).digest("hex");
}

function same(one: string, other: string): boolean {
  return timingSafeEqual(Buffer.from(hash(one)), Buffer.from(hash(other)));
}

/** A field of a form, which may be there once. */
function field(form: URLSearchParams, name: string): string | null {
  const values = form.getAll(name);
  if (values.length > 1) throw new Denied("invalid_request");
  return values[0] ?? null;
}

/** A word in the encoding of a form; one that is not stays as it is, and fits nothing. */
function decoded(word: string): string {
  try {
    return decodeURIComponent(word.replaceAll("+", " "));
  } catch {
    return word;
  }
}

/** What follows the kind in a header of exactly two words, or null. */
function credentials(header: string | undefined, wanted: string): string | null {
  const [kind = "", held = "", ...rest] = (header ?? "").split(" ");
  return kind.toLowerCase() === wanted && held !== "" && rest.length === 0 ? held : null;
}

/** The id and secret from an HTTP Basic header, each in the encoding of a form. */
function basic(header: string | undefined): [string, string] | null {
  if (header === undefined) return null;
  const text = Buffer.from(credentials(header, "basic") ?? "", "base64").toString();
  const colon = text.indexOf(":");
  if (colon < 0) throw new Denied("invalid_request");
  return [decoded(text.slice(0, colon)), decoded(text.slice(colon + 1))];
}

export class SignIn {
  readonly queries: Queries;
  readonly clientId: string;
  readonly clientSecret: string;
  readonly clock: () => number;

  constructor(queries: Queries, clientId: string, clientSecret: string, clock = Date.now) {
    this.queries = queries;
    this.clientId = clientId;
    this.clientSecret = clientSecret;
    this.clock = clock;
  }

  async token(form: URLSearchParams, header: string | undefined) {
    const grant = field(form, "grant_type");
    const [id, secret] = [field(form, "client_id"), field(form, "client_secret")];
    const inHeader = basic(header);
    const inForm: [string, string] | null = id !== null && secret !== null ? [id, secret] : null;
    const client = inHeader ?? inForm;
    if (grant === null || client === null || (inHeader && (id !== null || secret !== null))) {
      throw new Denied("invalid_request");
    }
    const known = same(client[0], this.clientId);
    if (!same(client[1], this.clientSecret) || !known) throw new Denied("invalid_client");
    if (grant !== "client_credentials") throw new Denied("unsupported_grant_type");

    const token = randomBytes(32).toString("base64url");
    await this.queries.rows("DELETE FROM kept.tokens WHERE ends_at <= $1", [this.clock()]);
    await this.queries.rows("INSERT INTO kept.tokens (hash, ends_at) VALUES ($1, $2)", [
      hash(token),
      this.clock() + TOKEN_S * 1000,
    ]);
    return { access_token: token, token_type: "Bearer", expires_in: TOKEN_S };
  }

  async valid(header: string | undefined): Promise<boolean> {
    const token = credentials(header, "bearer");
    if (token === null) return false;
    const found = await this.queries.rows(
      "SELECT FROM kept.tokens WHERE hash = $1 AND ends_at > $2",
      [hash(token), this.clock()],
    );
    return found.length === 1;
  }

  async expire(): Promise<void> {
    await this.queries.rows("DELETE FROM kept.tokens");
  }
}
