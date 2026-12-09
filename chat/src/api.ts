/** The API the agent calls: sign-in, then the operation, then its form fields. */

import { createHash, timingSafeEqual } from "node:crypto";
import type { Server } from "node:http";
import { Refused } from "./errors.ts";
import { server } from "./http.ts";
import type { Request } from "./http.ts";
import { FORM, openapi } from "./openapi.ts";
import { operations } from "./operations.ts";
import type { Operation } from "./operations.ts";
import type { Store } from "./store.ts";
import type { Sender } from "./webhooks.ts";

const LARGEST = 100_000;
/** The one field that may be given several times. */
const REPEATED = "events";

function isSame(one: string, other: string): boolean {
  const [first, second] = [one, other].map((text) => createHash("sha256").update(text).digest());
  return first !== undefined && second !== undefined && timingSafeEqual(first, second);
}

function signedIn({ headers }: Request, token: string, store: Store): void {
  const [scheme = "", ...rest] = (headers.authorization ?? "").split(" ");
  const given = rest.join(" ");
  if (scheme.toLowerCase() !== "bearer" || !isSame(given, token) || store.isRevoked()) {
    throw new Refused("not_signed_in", "the bearer token is missing, wrong or revoked");
  }
}

/** The id in a path that has the operation's form; undefined when it has another form. */
function idIn(path: string, { path: form }: Operation): string | undefined {
  const [given, wanted] = [path.split("/"), form.split("/")];
  const at = wanted.indexOf("{id}");
  const fits =
    given.length === wanted.length &&
    wanted.every((part, index) => (index === at ? given[index] !== "" : part === given[index]));
  return fits ? (given[at] ?? "") : undefined;
}

function decoded(id: string): string {
  try {
    return decodeURIComponent(id);
  } catch {
    throw new Refused("malformed", `the id '${id}' in the path is not written right`);
  }
}

function isDecodable(text: string): boolean {
  try {
    return decodeURIComponent(text) !== "";
  } catch {
    return false;
  }
}

/** The names and values of form data; bytes that are not UTF-8 would be read as other signs. */
function pairsIn(sent: Buffer): [string, string][] {
  // URLSearchParams garbles signs beyond ASCII beside a lone %, so it gets them as %C3%AA.
  const text = Array.from(sent, (byte) =>
    byte < 0x80 ? String.fromCharCode(byte) : `%${byte.toString(16)}`,
  ).join("");
  // It drops one leading ?, so it gets one of its own to drop.
  const pairs = [...new URLSearchParams(`?${text}`)];
  const isDoubtful = pairs.flat().some((part) => part.includes("\ufffd"));
  if (isDoubtful && !isDecodable(text)) {
    throw new Refused("malformed", "a field is not in UTF-8; write ê as %C3%AA, and % as %25");
  }
  return pairs;
}

/** The fields where this method has them; an empty one is left out if the operation knows it. */
function fields({ method, query, headers, body }: Request, { given: known }: Operation): object {
  if (body === null) throw new Refused("malformed", `the body is over ${LARGEST} bytes`);
  const inQuery = method === "GET" || method === "DELETE";
  if ((inQuery ? body : query).length > 0) {
    const where = inQuery ? "in the query, not in a body" : "in the body, not in the query";
    throw new Refused("malformed", `${method} takes its fields ${where}`);
  }
  const [type = ""] = (headers["content-type"] ?? "").split(";");
  if (body.length > 0 && type.trim().toLowerCase() !== FORM) {
    throw new Refused("malformed", `send the body as form data, with the Content-Type ${FORM}`);
  }
  const given = pairsIn(inQuery ? Buffer.from(query) : body);
  const named = [...Map.groupBy(given, ([name]) => name)];
  return Object.fromEntries(
    named.flatMap(([name, pairs]): [string, unknown][] => {
      if (name !== REPEATED && pairs.length > 1) {
        throw new Refused("malformed", `${name}: is given more than once`);
      }
      const values = pairs.map(([, value]) => value).filter((value) => value !== "");
      if (values.length === 0 && Object.hasOwn(known.shape, name)) return [];
      return [[name, name === REPEATED ? values : values[0]]];
    }),
  );
}

export function api(store: Store, sender: Sender, token: string, address: string): Server {
  const all = operations(store, sender);
  const file = openapi(all, address);
  return server(
    LARGEST,
    200,
    () => store.read((state) => state.now),
    async (request) => {
      const { method, path } = request;
      if (method === "GET" && path === "/openapi.json") return file;
      signedIn(request, token, store);
      for (const one of all) {
        const id = method === one.method ? idIn(path, one) : undefined;
        if (id !== undefined)
          return { ok: true, ...(await one.run(fields(request, one), decoded(id))) };
      }
      throw new Refused("not_found", `there is no ${method} ${path}`);
    },
  );
}
