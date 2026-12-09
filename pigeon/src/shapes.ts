/** Shapes: each one checks a value that was given, and says in JSON Schema what it takes. */

import { Refused } from "./errors.ts";
import { parsed } from "./times.ts";

export type Schema = Record<string, unknown>;

export interface Shape<Value> {
  schema: Schema;
  /** The value, or a refusal that names the place `at` which it was given. */
  read: (given: unknown, at: string) => Value;
}

export type Of<One> = One extends Shape<infer Value> ? Value : never;

type Fields = Record<string, Shape<unknown>>;
type Values<Must extends Fields> = { [Name in keyof Must]: Of<Must[Name]> };

/** A shape of an object that knows its fields. */
export interface Form<Value> extends Shape<Value> {
  must: Fields;
  may: Fields;
}

function wrong(at: string, message: string): Refused {
  return new Refused("malformed", `${at}: ${message}`);
}

/** The same shape with a description for the API files. */
export function said<One extends Shape<unknown>>(description: string, shape: One): One {
  return { ...shape, schema: { ...shape.schema, description } };
}

/** A text of so many characters, counted as Unicode code points. */
export function text(least = 0, most = Infinity): Shape<string> {
  const limits = {
    ...(least > 0 && { minLength: least }),
    ...(most < Infinity && { maxLength: most }),
  };
  return {
    schema: { type: "string", ...limits },
    read: (given, at) => {
      if (typeof given !== "string") {
        throw wrong(at, "give a text");
      }
      const size = Array.from(given).length;
      if (size < least || size > most) {
        throw wrong(at, `give ${String(least)} to ${String(most)} characters`);
      }
      return given;
    },
  };
}

/** A text with at least one character that is not white space. */
export function filled(most: number): Shape<string> {
  const inner = text(1, most);
  return {
    schema: inner.schema,
    read: (given, at) => {
      const value = inner.read(given, at);
      if (value.trim() === "") {
        throw wrong(at, "give more than white space");
      }
      return value;
    },
  };
}

export function whole(least: number, most?: number): Shape<number> {
  const end = most === undefined ? "" : ` to ${String(most)}`;
  return {
    schema: { type: "integer", minimum: least, ...(most !== undefined && { maximum: most }) },
    read: (given, at) => {
      if (
        !Number.isSafeInteger(given) ||
        Number(given) < least ||
        Number(given) > (most ?? Infinity)
      ) {
        throw wrong(at, `give a whole number from ${String(least)}${end}`);
      }
      return Number(given);
    },
  };
}

export const flag: Shape<boolean> = {
  schema: { type: "boolean" },
  read: (given, at) => {
    if (typeof given !== "boolean") {
      throw wrong(at, "give true or false");
    }
    return given;
  },
};

/** A shape for a value in an address, where everything is a text: `true`, `12`. */
export function written<Value extends number | boolean>(shape: Shape<Value>): Shape<Value> {
  return {
    schema: shape.schema,
    read: (given, at) => {
      const values = [true, false, Number(given)];
      return shape.read(values.find((one) => String(one) === given) ?? given, at);
    },
  };
}

export function choice<const Value extends string>(...values: Value[]): Shape<Value> {
  return {
    schema: { type: "string", enum: values },
    read: (given, at) => {
      const found = values.find((one) => one === given);
      if (found === undefined) {
        throw wrong(at, `give ${values.join(" or ")}`);
      }
      return found;
    },
  };
}

/** A time with Z or an offset, read as UTC. */
export const time: Shape<string> = {
  schema: { type: "string", format: "date-time" },
  read: (given, at) => {
    const found = typeof given === "string" ? parsed(given) : null;
    if (found === null) {
      throw wrong(at, "give a time from 1971 to 2998, such as 2027-03-22T08:00:00Z");
    }
    return found;
  },
};

export function nullable<Value>(shape: Shape<Value>): Shape<Value | null> {
  return {
    schema: { anyOf: [shape.schema, { type: "null" }] },
    read: (given, at) => (given === null ? null : shape.read(given, at)),
  };
}

export function list<Value>(shape: Shape<Value>): Shape<Value[]> {
  return {
    schema: { type: "array", items: shape.schema },
    read: (given, at) => {
      if (!Array.isArray(given)) {
        throw wrong(at, "give a list");
      }
      return given.map((one: unknown, index) => shape.read(one, `${at}.${String(index)}`));
    },
  };
}

function isObject(given: unknown): given is Record<string, unknown> {
  return typeof given === "object" && given !== null && !Array.isArray(given);
}

/** Any JSON object, kept as it is. */
export const anything: Shape<Record<string, unknown>> = {
  schema: { type: "object", additionalProperties: true },
  read: (given, at) => {
    if (!isObject(given)) {
      throw wrong(at, "give an object");
    }
    return given;
  },
};

/** An object with the fields it must have, those it may have, and no others. */
export function form<Must extends Fields>(must: Must): Form<Values<Must>>;
export function form<Must extends Fields, May extends Fields>(
  must: Must,
  may: May,
): Form<Values<Must> & Partial<Values<May>>>;
export function form(must: Fields, may: Fields = {}): Form<Values<Fields>> {
  const fields: Fields = { ...must, ...may };
  const properties = Object.entries(fields).map(([name, { schema }]) => [name, schema]);
  const required = Object.keys(must);
  return {
    must,
    may,
    schema: {
      type: "object",
      properties: Object.fromEntries(properties) as Schema,
      ...(required.length > 0 && { required }),
      additionalProperties: false,
    },
    read: (given, at) => {
      const values = anything.read(given, at);
      const unknown = Object.keys(values).find((name) => !Object.hasOwn(fields, name));
      if (unknown !== undefined) {
        const known = Object.keys(fields).join(", ") || "none";
        throw wrong(at, `there is no field ${unknown}; the fields are: ${known}`);
      }
      const missing = required.find((name) => !Object.hasOwn(values, name));
      if (missing !== undefined) {
        throw wrong(at, `${missing} is missing`);
      }
      const read = Object.entries(fields)
        .filter(([name]) => Object.hasOwn(values, name))
        .map(([name, shape]) => [name, shape.read(values[name], `${at}.${name}`)]);
      return Object.fromEntries(read) as Values<Fields>;
    },
  };
}

/** One of several forms, told apart by the value of one field. */
export function oneOf<Forms extends Record<string, Form<unknown>>>(
  field: string,
  forms: Forms,
): Shape<{ [Name in keyof Forms]: { is: Name; with: Of<Forms[Name]> } }[keyof Forms]> {
  const name = choice(...Object.keys(forms));
  return {
    schema: {
      anyOf: Object.entries(forms).map(
        ([one, { must, may }]) => form({ [field]: choice(one), ...must }, may).schema,
      ),
    },
    read: (given, at) => {
      const { [field]: named, ...rest } = anything.read(given, at);
      const is: keyof Forms = name.read(named, `${at}.${field}`);
      return { is, with: forms[is]?.read(rest, at) as Of<Forms[keyof Forms]> };
    },
  };
}
