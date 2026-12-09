/** Both servers in one process: the API on one port, the test controls on another. */
import { readFileSync } from "node:fs";
import { api } from "./api.ts";
import { controls } from "./controls.ts";
import { Database } from "./database.ts";
import { SignIn } from "./signin.ts";
import { open } from "./start.ts";

const API_PORT = 4108;
const CONTROLS_PORT = 4208;

function setting(name: string): string {
  const value = process.env[name];
  if (value === undefined) throw new Error(`${name} is not set`);
  return value;
}

const data: unknown = JSON.parse(readFileSync(setting("TASKS_DATA"), "utf8"));
const reader = { name: "tasks_reader", password: setting("TASKS_READER_PASSWORD") };
const database = new Database(setting("TASKS_DATABASE"), reader);
const signin = new SignIn(database, setting("TASKS_CLIENT_ID"), setting("TASKS_CLIENT_SECRET"));

await open(database, data);
api(database, signin).listen(API_PORT);
controls(database, signin, data).listen(CONTROLS_PORT);
