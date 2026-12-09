/** Both servers in one process: the API on one port, the test controls on another. */

import { readFileSync } from "node:fs";

import { api } from "./api.ts";
import { controls } from "./controls.ts";
import { server } from "./http.ts";
import { Data } from "./shapes.ts";
import { SignIn } from "./signin.ts";
import { Store } from "./store.ts";
import { Sender } from "./webhooks.ts";

const API_PORT = 4104;
const CONTROLS_PORT = 4204;

function setting(name: string): string {
  const value = process.env[name];
  if (value === undefined) {
    throw new Error(`${name} is not set`);
  }
  return value;
}

const data = Data.parse(JSON.parse(readFileSync(setting("MAIL_DATA"), "utf8")));
const sender = new Sender();
const store = new Store(setting("MAIL_FILE"), data, (hooks, news) => {
  sender.tell(hooks, news);
});
const signin = new SignIn(setting("MAIL_CLIENT_ID"), setting("MAIL_CLIENT_SECRET"), store);
const now = () => store.read((box) => box.state.now);
const servers = [
  server(api(store, signin, sender, setting("MAIL_ADDRESS")), now).listen(API_PORT),
  server(controls(store, signin, sender), now).listen(CONTROLS_PORT),
];

process.once("SIGTERM", () => {
  for (const one of servers) {
    one.close();
    one.closeAllConnections();
  }
  store.close();
});
