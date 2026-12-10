// Install the packed apps in a running Vasishta and sign it in to each, so that the agent can
// call them all:
//
//   EMAIL=... PASSWORD=... bun jobs/install.ts <address of Vasishta's server> [app...]
//
// The apps must be running and packed (jobs/pack.ts). An app that is installed already is
// installed anew. Two things need more than the package. Vasishta reads a gRPC service's types
// from its spec, which a package does not carry, so Bank and Sheets get theirs with the update
// tool. And it fetches no token for app-to-app OAuth, so Tasks gets one here: it lasts an hour,
// and `bun jobs/install.ts <address> tasks` gives a new one.
import { readFile } from "node:fs/promises";
import { join } from "node:path";

const DIST = join(import.meta.dir, "..", "dist");

type Client = { client_id: string; client_secret: string };
const client = (app: string): Client => ({
  client_id: `${app}-test-client`,
  client_secret: `${app}-test-secret`,
});

/** The test sign-ins of each app's compose.yaml; they guard nothing but made-up data. */
const KEYS: Record<string, string> = {
  chat: "chat-test-token",
  hearth: "hearth-test-key",
  insurance: "maya@halden.example:insurance-test-password",
  notes: "notes-test-key",
  pigeon: "pigeon-test-token",
  sheets: "sheets-test-key",
  travel: "skylark-test-key:skylark-test-secret",
};
const SIGNED_IN = ["bank", "calendar", "lantern", "mail"];
const TOKEN: Record<string, string> = {
  tasks: "http://127.0.0.1:4108/oauth/token",
  quill: "http://127.0.0.1:4114/oauth/token",
};
const TYPES: Record<string, string> = {
  bank: "http://127.0.0.1:4106/spec.json",
  sheets: "http://127.0.0.1:4110/spec.json",
};

const [, , address, ...chosen] = process.argv;
const { EMAIL: email, PASSWORD: password } = process.env;
if (!address || !email || !password) {
  throw new Error("EMAIL=... PASSWORD=... bun jobs/install.ts <address of Vasishta's server>");
}
let cookie = "";

async function ask(method: string, path: string, body?: Uint8Array | object): Promise<Response> {
  const raw = body instanceof Uint8Array;
  const answer = await fetch(`${address}${path}`, {
    method,
    redirect: "manual",
    headers: { cookie, "content-type": raw ? "application/octet-stream" : "application/json" },
    body: raw ? body : body && JSON.stringify(body),
  });
  if (answer.status >= 400) throw new Error(`${method} ${path}: ${await answer.text()}`);
  return answer;
}

/** A tool of the agent's; whoever runs this approves what it would ask the user. */
async function tool(name: string, call: object): Promise<string> {
  const held = (await (await ask("POST", `/tools/${name}`, call)).json()) as { pending?: string };
  if (!held.pending) return JSON.stringify(held);
  return (await ask("POST", `/tools/pending/${held.pending}`, { approve: true })).text();
}

async function kept(name: string, data: Uint8Array): Promise<string> {
  const file = (await (await ask("POST", `/files?name=${name}`, data)).json()) as { path: string };
  return file.path;
}

function where(answer: Response): string {
  const next = answer.headers.get("location");
  if (!next) throw new Error(`${answer.url} sent the browser nowhere`);
  return next;
}

/** What a browser does: to the app, which approves at once, and back to Vasishta with the code. */
async function signIn(app: string): Promise<void> {
  await ask("PUT", `/credentials/${app}/app`, client(app));
  const page = where(await ask("GET", `/oauth/${app}`));
  const back = new URL(where(await fetch(page, { redirect: "manual" })));
  await ask("GET", `/oauth/callback${back.search}`);
}

async function token(app: string, url: string): Promise<void> {
  const form = new URLSearchParams({ grant_type: "client_credentials", ...client(app) });
  const answer = await fetch(url, { method: "POST", body: form });
  if (!answer.ok) throw new Error(`${app} gave no token: ${await answer.text()}`);
  const given = (await answer.json()) as { access_token?: string };
  if (!given.access_token) throw new Error(`${app} gave no token: ${JSON.stringify(given)}`);
  await ask("PUT", `/credentials/${app}`, { value: given.access_token });
}

async function install(app: string, file: string): Promise<void> {
  const path = await kept(file, await readFile(join(DIST, file)));
  const reason = `Install ${app}`;
  const said = await tool("install", { reason, packages: [path] });
  if (!said.includes('"written":true')) throw new Error(`${app} was not installed: ${said}`);
  if (TYPES[app]) {
    const spec = new Uint8Array(await (await fetch(TYPES[app])).arrayBuffer());
    const specs = [{ name: app, file: await kept(`${app}.json`, spec) }];
    const updated = await tool("update", { reason, tool: "grpc", specs });
    if (!updated.includes('"refusal":null')) throw new Error(`${app} has no types: ${updated}`);
  }
  if (KEYS[app]) await ask("PUT", `/credentials/${app}`, { value: KEYS[app] });
  if (SIGNED_IN.includes(app)) await signIn(app);
  if (TOKEN[app]) await token(app, TOKEN[app]);
}

const entered = await ask("POST", "/login", { email, password });
cookie = entered.headers
  .getSetCookie()
  .map((one) => one.split(";")[0])
  .join("; ");
const catalog = JSON.parse(await readFile(join(DIST, "catalog.json"), "utf8")) as {
  packages: { name: string; file: string }[];
};
for (const { name, file } of catalog.packages) {
  if (chosen.length > 0 && !chosen.includes(name)) continue;
  await install(name, file);
  console.log(`${name} is installed`);
}
