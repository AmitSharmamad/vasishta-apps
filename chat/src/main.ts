/** Both servers in one process: the API on one port, the test controls on another. */

import { readFileSync } from "node:fs";
import { api } from "./api.ts";
import { controls } from "./controls.ts";
import { Store } from "./store.ts";
import { Sender } from "./webhooks.ts";

const API_PORT = 4102;
const CONTROLS_PORT = 4202;

function setting(name: string): string {
  const value = process.env[name];
  if (value === undefined || value === "") throw new Error(`${name} is not set`);
  return value;
}

const data: unknown = JSON.parse(readFileSync(setting("CHAT_DATA"), "utf8"));
const store = new Store(setting("CHAT_FILE"), data);
const sender = new Sender(store);
const servers = [
  api(store, sender, setting("CHAT_TOKEN"), setting("CHAT_ADDRESS")).listen(API_PORT),
  controls(store, sender).listen(CONTROLS_PORT),
];
sender.wake();

for (const signal of ["SIGINT", "SIGTERM"] as const) {
  process.once(signal, () => {
    sender.clear();
    for (const one of servers) one.close().closeAllConnections();
    store.close();
  });
}
