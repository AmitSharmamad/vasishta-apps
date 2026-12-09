/** The API file: OpenAPI 3.1, made from the same shapes that check the requests. */

import { z } from "zod";

import { Problem } from "./shapes.ts";

const DESCRIPTION =
  "One user's mailbox. Mails have ids like msg_12 and lie in threads, with ids like thr_5. " +
  "Labels, the inbox, the archive and the trash hold whole threads. Times are in UTC.";

export interface Described {
  method: string;
  path: string;
  name: string;
  summary: string;
  description: string;
  query: z.ZodObject | null;
  body: z.ZodType | null;
  /** The shape of the answer; null when it has no body, "file" when it is a file's bytes. */
  answer: z.ZodType | "file" | null;
  status: number;
}

function schema(shape: z.ZodType, io: "input" | "output"): object {
  const made: Record<string, unknown> = z.toJSONSchema(shape, { io });
  return Object.fromEntries(Object.entries(made).filter(([name]) => name !== "$schema"));
}

function parameters({ path, query }: Described): object[] {
  const named = path
    .split("/")
    .filter((part) => part.startsWith("{"))
    .map((part) => ({
      name: part.slice(1, -1),
      in: "path",
      required: true,
      schema: { type: "string" },
    }));
  const { properties = {} } = query ? z.toJSONSchema(query, { io: "input" }) : {};
  const asked = Object.entries(properties).map(([name, kind]) => ({
    name,
    in: "query",
    required: false,
    schema: kind,
  }));
  return [...named, ...asked];
}

function content(answer: Described["answer"]): object {
  if (answer === null) {
    return {};
  }
  if (answer === "file") {
    const types = ["text/plain", "text/csv", "application/pdf"];
    return { content: Object.fromEntries(types.map((type) => [type, {}])) };
  }
  return { content: { "application/json": { schema: schema(answer, "output") } } };
}

function operation(one: Described): object {
  const body = one.body && {
    required: true,
    content: { "application/json": { schema: schema(one.body, "input") } },
  };
  return {
    operationId: one.name,
    summary: one.summary,
    description: one.description,
    parameters: parameters(one),
    ...(body && { requestBody: body }),
    responses: {
      [one.status]: { description: "Done", ...content(one.answer) },
      "4XX": { description: "Refused; nothing was changed", ...content(Problem) },
    },
  };
}

export function openapi(address: string, operations: Described[]): object {
  const paths: Record<string, Record<string, object>> = {};
  for (const one of operations) {
    paths[one.path] = { ...paths[one.path], [one.method.toLowerCase()]: operation(one) };
  }
  const flow = {
    authorizationUrl: `${address}/oauth/authorize`,
    tokenUrl: `${address}/oauth/token`,
    refreshUrl: `${address}/oauth/token`,
    scopes: { mail: "Read, send and change mail" },
  };
  return {
    openapi: "3.1.0",
    info: { title: "Mail", version: "1.0.0", description: DESCRIPTION },
    servers: [{ url: address }],
    security: [{ oauth: ["mail"] }],
    paths,
    components: {
      securitySchemes: { oauth: { type: "oauth2", flows: { authorizationCode: flow } } },
    },
  };
}
