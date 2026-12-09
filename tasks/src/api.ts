/** The API the agent calls: GraphQL at /graphql, and the sign-in in front of it. */
import { type IncomingMessage, type Server } from "node:http";
import {
  type DocumentNode,
  execute,
  type ExecutionResult,
  getNamedType,
  getOperationAST,
  GraphQLError,
  type GraphQLFieldResolver,
  type GraphQLResolveInfo,
  GraphQLSchema,
  isObjectType,
  Kind,
  Lexer,
  type OperationDefinitionNode,
  OperationTypeNode,
  parse,
  Source,
  TokenKind,
  validate,
} from "graphql";
import { mutationRoot, queryRoot } from "./answers.ts";
import { type Database, type Queries } from "./database.ts";
import { Refused } from "./errors.ts";
import { bodyOf, fields, isObject, pathOf, type Reply, serve, TooLong } from "./http.ts";
import { schema } from "./shapes.ts";
import { Denied, type SignIn } from "./signin.ts";
import { type Name } from "./tracker.ts";

/** What lets a page in a browser call from anywhere; the sign-in still guards the data. */
const BROWSER = {
  "access-control-allow-origin": "*",
  "access-control-allow-headers": "authorization, content-type",
  "access-control-expose-headers": "date",
};
const MOST_DEPTH = 50;
const MOST_TOKENS = 10_000;
const OPENING = new Set([TokenKind.BRACE_L, TokenKind.BRACKET_L, TokenKind.PAREN_L]);
const CLOSING = new Set([TokenKind.BRACE_R, TokenKind.BRACKET_R, TokenKind.PAREN_R]);

interface Asked {
  query: string;
  variables: Record<string, unknown> | null;
  operationName: string | null;
}

function asked(body: Record<string, unknown>): Asked {
  const { query, variables = null, operationName = null } = body;
  if (typeof query !== "string") {
    throw new Refused("MALFORMED", 'the body must be like {"query": "...", "variables": {...}}');
  }
  if (variables !== null && !isObject(variables)) {
    throw new Refused("MALFORMED", "variables must be an object");
  }
  if (operationName !== null && typeof operationName !== "string") {
    throw new Refused("MALFORMED", "operationName must be a text");
  }
  return { query, variables, operationName };
}

/** An error as the client sees it: a refusal in full, and nothing of a fault in the app. */
function told(error: GraphQLError) {
  const cause = error.originalError;
  const { message, locations, path } = error.toJSON();
  const where = { ...(locations && { locations }), ...(path && { path }) };
  if (cause instanceof Refused) {
    return { message, ...where, extensions: { code: cause.code, ...cause.details } };
  }
  if (cause && !(cause instanceof GraphQLError)) {
    console.error(cause);
    const sorry = "something went wrong in the app; nothing is wrong with the request";
    return { message: sorry, ...where, extensions: { code: "INTERNAL" } };
  }
  return { message, ...where, extensions: { code: "MALFORMED" } };
}

function replied(result: ExecutionResult): Reply {
  const errors = result.errors?.map(told);
  if (result.data === undefined) return { status: 400, body: { errors } };
  return { status: 200, body: { ...(errors && { errors }), data: result.data } };
}

/** Refuses a document too deep or too long to be read, without reading it as a whole. */
function measure(query: string): void {
  const lexer = new Lexer(new Source(query));
  let depth = 0;
  let count = 0;
  for (let kind = lexer.advance().kind; kind !== TokenKind.EOF; kind = lexer.advance().kind) {
    count += 1;
    if (OPENING.has(kind)) depth += 1;
    if (CLOSING.has(kind)) depth -= 1;
    if (depth > MOST_DEPTH || count > MOST_TOKENS) {
      throw new Refused(
        "MALFORMED",
        `a document may have ${String(MOST_TOKENS)} tokens and ${String(MOST_DEPTH)} brackets ` +
          "inside each other at most",
      );
    }
  }
}

function parsed(query: string): DocumentNode | GraphQLError {
  try {
    measure(query);
    return parse(query);
  } catch (error) {
    if (error instanceof GraphQLError) return error;
    throw error;
  }
}

/**
 * Makes one mutation and works out its whole answer in one transaction, so that an error anywhere
 * in the answer undoes the change. The answer is asked for as a query on the mutation's own type.
 */
async function mutated(
  database: Database,
  variables: Asked["variables"],
  args: unknown,
  info: GraphQLResolveInfo,
  isLeft: () => boolean,
): Promise<unknown> {
  const type = getNamedType(info.returnType);
  if (!isObjectType(type)) throw new Error(`${info.fieldName} answers with no object`);
  const inner = new GraphQLSchema({ query: type, types: Object.values(schema.getTypeMap()) });
  const operation: OperationDefinitionNode = {
    ...info.operation,
    operation: OperationTypeNode.QUERY,
    selectionSet: {
      kind: Kind.SELECTION_SET,
      selections: info.fieldNodes.flatMap((node) => node.selectionSet?.selections ?? []),
    },
  };
  const document: DocumentNode = {
    kind: Kind.DOCUMENT,
    definitions: [operation, ...Object.values(info.fragments)],
  };
  const work = async (queries: Queries) => {
    const act = mutationRoot(queries)[info.fieldName as Name] as (given: unknown) => unknown;
    const rootValue = await act(args);
    const result = await execute({ schema: inner, document, variableValues: variables, rootValue });
    const error = result.errors?.[0];
    if (error) {
      throw new GraphQLError(error.message, {
        nodes: error.nodes ?? null,
        path: [info.path.key, ...(error.path ?? [])],
        originalError: error.originalError ?? null,
      });
    }
    return result.data;
  };
  return database.transaction("READ WRITE", work, isLeft);
}

async function run(database: Database, request: IncomingMessage): Promise<Reply> {
  const { query, variables, operationName } = asked(fields(await bodyOf(request)));
  const isLeft = () => request.socket.destroyed;
  const document = parsed(query);
  if (document instanceof GraphQLError) return replied({ errors: [document] });
  const faults = validate(schema, document);
  if (faults.length > 0) return replied({ errors: faults });
  const operation = getOperationAST(document, operationName)?.operation;
  if (operation && !schema.getRootType(operation)) {
    throw new Refused("MALFORMED", `there is no ${operation} here, only query and mutation`);
  }
  const given = { schema, document, variableValues: variables, operationName };
  if (operation === OperationTypeNode.MUTATION) {
    // Below the mutations themselves, the answer is there already, under the names the client chose.
    const fieldResolver: GraphQLFieldResolver<Record<string, unknown> | undefined, unknown> = (
      ...[answer, args, , info]
    ) => (answer ? answer[info.path.key] : mutated(database, variables, args, info, isLeft));
    return replied(await execute({ ...given, fieldResolver }));
  }
  const work = async (queries: Queries) =>
    replied(await execute({ ...given, rootValue: queryRoot(queries) }));
  return database.transaction("ISOLATION LEVEL REPEATABLE READ READ ONLY", work, isLeft);
}

async function token(signin: SignIn, request: IncomingMessage): Promise<Reply> {
  const headers = { "cache-control": "no-store" };
  try {
    const form = new URLSearchParams(await bodyOf(request));
    return { status: 200, headers, body: await signin.token(form, request.headers.authorization) };
  } catch (error) {
    if (error instanceof Refused) {
      const status = error instanceof TooLong ? 413 : 400;
      return { status, headers, body: { error: "invalid_request" } };
    }
    if (!(error instanceof Denied)) throw error;
    if (error.message !== "invalid_client") {
      return { status: 400, headers, body: { error: error.message } };
    }
    const again = { ...headers, "www-authenticate": "Basic" };
    return { status: 401, headers: again, body: { error: error.message } };
  }
}

function failed(status: number, refused: Refused, headers: Record<string, string> = {}): Reply {
  const { message, code } = refused;
  return { status, headers, body: { errors: [{ message, extensions: { code } }] } };
}

async function answer(
  database: Database,
  signin: SignIn,
  request: IncomingMessage,
): Promise<Reply> {
  const path = pathOf(request);
  if (path !== "/graphql" && path !== "/oauth/token") {
    return failed(404, new Refused("NOT_FOUND", "there is no such path; send to /graphql"));
  }
  if (request.method === "OPTIONS") return { status: 204, body: undefined };
  if (request.method !== "POST") {
    return failed(405, new Refused("MALFORMED", `send to ${path} with POST`), { allow: "POST" });
  }
  if (path === "/oauth/token") return token(signin, request);
  if (!(await signin.valid(request.headers.authorization))) {
    const message = "the token is missing, wrong or expired; get a new one from /oauth/token";
    return failed(401, new Refused("NOT_SIGNED_IN", message), { "www-authenticate": "Bearer" });
  }
  return run(database, request);
}

async function safely(database: Database, signin: SignIn, request: IncomingMessage) {
  try {
    return await answer(database, signin, request);
  } catch (error) {
    if (error instanceof TooLong) return failed(413, error);
    if (error instanceof Refused) return failed(400, error);
    console.error(error);
    return failed(500, new Refused("INTERNAL", "something went wrong in the app"));
  }
}

/** The app's own time as a header, or none while the database can't be reached. */
async function dated(database: Database): Promise<Record<string, string>> {
  try {
    return { date: (await database.now()).toUTCString() };
  } catch {
    return {};
  }
}

export function api(database: Database, signin: SignIn): Server {
  return serve(async (request) => {
    const reply: Reply = await safely(database, signin, request);
    return { ...reply, headers: { ...reply.headers, ...BROWSER, ...(await dated(database)) } };
  });
}
