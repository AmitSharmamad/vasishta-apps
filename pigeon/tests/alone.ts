/** The app in a process of its own with the real clock, so that a test can kill it. */

import { api } from "../src/api.ts";
import { controls } from "../src/controls.ts";
import { server } from "../src/http.ts";
import { Media } from "../src/media.ts";
import { SignIn } from "../src/signin.ts";
import { Store } from "../src/store.ts";
import { SMALL, TOKEN } from "./app.ts";

const [file = "", port = "", second = ""] = process.argv.slice(2);
const store = new Store(file, SMALL);
const media = new Media(store);
const address = `http://127.0.0.1:${port}`;
const both = [api(store, new SignIn(TOKEN), media, address), controls(store, media)];
const ports = [Number(port), Number(second)];
for (const [index, one] of both.entries()) {
  await new Promise<void>((ready) =>
    server({ ...one, origins: [] }).listen(ports[index], "127.0.0.1", ready),
  );
}
process.stdout.write("ready\n");
