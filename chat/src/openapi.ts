/** The API file, made from the operations themselves. */

import * as z from "zod";
import type { Operation } from "./operations.ts";

export const FORM = "application/x-www-form-urlencoded";
const DESCRIPTION =
  "A team chat: channels, direct conversations, threads, reactions, search and scheduled " +
  "messages. You act as the one signed-in user. Requests carry form data, never JSON. Every answer " +
  "is HTTP 200: look at `ok`, which is false for a refused request, with its code in `error` and " +
  "what to do in `message`.";

type Schema = z.core.JSONSchema.BaseSchema;

function schema(shape: z.ZodType, io: "input" | "output"): Schema {
  const made = z.toJSONSchema(shape, { io });
  delete made.$schema;
  return made;
}

/** The operation's own words, then each field's: some readers show nothing else. */
function described({ method, description }: Operation, fields: [string, Schema][]): string {
  const lines = fields.map(([name, { description }]) => `- ${name}: ${description ?? ""}`);
  const how = method === "GET" ? "Query fields" : `Send the body as ${FORM}, with the fields`;
  return fields.length === 0 ? description : [description, "", `${how}:`, ...lines].join("\n");
}

function documented(one: Operation): object {
  const given = schema(one.given, "input");
  const fields = Object.entries(given.properties ?? {}) as [string, Schema][];
  const id = { name: "id", in: "path", required: true, schema: { type: "string" } };
  const query = fields.map(([name, { description, ...rest }]) => ({
    name,
    in: "query",
    required: given.required?.includes(name) ?? false,
    description,
    schema: rest,
  }));
  const isRead = one.method === "GET";
  const reply = one.reply.extend({ ok: z.literal(true) });
  const answers = { anyOf: [schema(reply, "output"), { $ref: "#/components/schemas/Refusal" }] };
  return {
    operationId: one.name,
    summary: one.summary,
    description: described(one, fields),
    parameters: [...(one.path.includes("{id}") ? [id] : []), ...(isRead ? query : [])],
    ...(!isRead &&
      fields.length > 0 && {
        requestBody: { required: true, content: { [FORM]: { schema: given } } },
      }),
    responses: {
      200: {
        description: "Done, or refused when ok is false",
        content: { "application/json": { schema: answers } },
      },
    },
  };
}

export function openapi(operations: Operation[], address: string): object {
  const paths: Record<string, Record<string, object>> = {};
  for (const one of operations) {
    paths[one.path] = { ...paths[one.path], [one.method.toLowerCase()]: documented(one) };
  }
  return {
    openapi: "3.1.0",
    info: { title: "Chat", version: "1.0.0", description: DESCRIPTION },
    servers: [{ url: address }],
    security: [{ bearer: [] }],
    paths,
    components: {
      securitySchemes: { bearer: { type: "http", scheme: "bearer" } },
      schemas: {
        Refusal: {
          type: "object",
          properties: {
            ok: { const: false },
            error: { type: "string", description: "The code, like not_member" },
            message: { type: "string", description: "What is wrong and what to give" },
          },
          required: ["ok", "error", "message"],
        },
      },
    },
  };
}
