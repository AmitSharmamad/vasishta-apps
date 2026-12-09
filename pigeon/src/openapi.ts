/** The API file for REST: OpenAPI 3.1, made from the same shapes that check the requests. */

import { nothing, type Route } from "./http.ts";
import { anything, form, text, type Shape } from "./shapes.ts";

export interface Operation extends Route {
  name: string;
  summary: string;
  description: string;
  answer: Shape<unknown>;
}

export const Problem = form({ code: text(), message: text(), details: anything });

function parameters({ path, query }: Operation): object[] {
  const inPath = path.includes("{id}")
    ? [{ name: "id", in: "path", required: true, schema: { type: "string" } }]
    : [];
  const { properties = {}, required = [] } = query.schema as {
    properties?: Record<string, object>;
    required?: string[];
  };
  const inQuery = Object.entries(properties).map(([name, schema]) => ({
    name,
    in: "query",
    required: required.includes(name),
    schema,
  }));
  return [...inPath, ...inQuery];
}

function content({ schema }: Shape<unknown>): object {
  return { content: { "application/json": { schema } } };
}

function described(one: Operation): object {
  return {
    operationId: one.name,
    summary: one.summary,
    description: one.description,
    parameters: parameters(one),
    ...(one.body !== nothing && { requestBody: { required: true, ...content(one.body) } }),
    responses: {
      [one.status]: { description: "Done", ...content(one.answer) },
      "4XX": { description: "Refused; nothing was changed", ...content(form({ error: Problem })) },
    },
  };
}

export function openapi(address: string, operations: Operation[]): object {
  const paths: Record<string, object> = {};
  for (const one of operations) {
    paths[one.path] = { ...paths[one.path], [one.method.toLowerCase()]: described(one) };
  }
  const description =
    "One user's private messages and calls. Contacts have ids like con_3, chats chat_3, messages " +
    "msg_12 and calls call_12. Times are in UTC. Use this API to read, search and send messages " +
    "and to look up calls. To start, pick up, decline or end a call, and to hear at once of new " +
    `messages and calls, use the WebSocket, which ${address}/asyncapi.json describes; ` +
    "POST /live-ticket gives the ticket for it.";
  return {
    openapi: "3.1.0",
    info: { title: "Pigeon", version: "1.0.0", description },
    servers: [{ url: address }],
    security: [{ token: [] }],
    paths,
    components: { securitySchemes: { token: { type: "http", scheme: "bearer" } } },
  };
}
