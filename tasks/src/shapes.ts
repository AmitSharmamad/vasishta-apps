/** The API's schema with its two scalars, and the check of any input against a type in it. */
import { readFileSync } from "node:fs";
import {
  buildSchema,
  coerceInputValue,
  extendSchema,
  GraphQLError,
  type GraphQLSchema,
  isInputType,
  isScalarType,
  Kind,
  parse,
  type ValueNode,
} from "graphql";
import { isDay, isMoment } from "./days.ts";
import { Refused } from "./errors.ts";

function source(name: string): string {
  return readFileSync(new URL(name, import.meta.url), "utf8");
}

function scalar(
  schema: GraphQLSchema,
  name: string,
  example: string,
  fits: (text: string) => boolean,
) {
  const type = schema.getType(name);
  if (!isScalarType(type)) throw new Error(`the schema has no scalar ${name}`);
  type.parseValue = (value: unknown) => {
    if (typeof value === "string" && fits(value)) return value;
    throw new GraphQLError(`${name} must be a text like "${example}", with a day that exists`);
  };
  type.parseLiteral = (node: ValueNode) =>
    type.parseValue(node.kind === Kind.STRING ? node.value : undefined);
}

export const schema = buildSchema(source("schema.graphql"));
scalar(schema, "Date", "2027-04-07", isDay);
scalar(schema, "DateTime", "2027-03-22T08:00:00Z", isMoment);

const dataSchema = extendSchema(schema, parse(source("data.graphql")));

/** The value as the input type has it, with defaults; a wrong or unknown field is refused. */
export function shaped(typeName: string, given: unknown): unknown {
  const type = dataSchema.getType(typeName);
  if (!isInputType(type)) throw new Error(`there is no input ${typeName}`);
  return coerceInputValue(given, type, (...[path, , error]) => {
    const where = path.length > 0 ? `${path.join(".")}: ` : "";
    throw new Refused("MALFORMED", where + error.message);
  });
}
