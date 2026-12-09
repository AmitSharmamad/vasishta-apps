/** Both servers in one process: the API on one port, the test controls on another. */

import { readFileSync } from "node:fs";

import { api } from "./api.ts";
import { controls } from "./controls.ts";
import { server } from "./http.ts";
import { Media } from "./media.ts";
import { SignIn } from "./signin.ts";
import { Store } from "./store.ts";

const API_PORT = 4112;
const CONTROLS_PORT = 4212;

function setting(name: string): string {
  const value = process.env[name];
  if (value === undefined || value === "") {
    throw new Error(`${name} is not set`);
  }
  return value;
}

const origins = (process.env["PIGEON_ORIGINS"] ?? "")
  .split(",")
  .map((one) => one.trim())
  .filter((one) => one !== "");
const data: unknown = JSON.parse(readFileSync(setting("PIGEON_DATA"), "utf8"));
const store = new Store(setting("PIGEON_FILE"), data);
const signin = new SignIn(setting("PIGEON_TOKEN"));
const media = new Media(store);
server({ ...api(store, signin, media, setting("PIGEON_ADDRESS")), origins }).listen(API_PORT);
server({ ...controls(store, media), origins }).listen(CONTROLS_PORT);

for (const signal of ["SIGINT", "SIGTERM"]) {
  process.once(signal, () => {
    store.close();
    process.exit();
  });
}
