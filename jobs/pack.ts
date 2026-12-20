// Pack the apps into .agent files that Vasishta installs, and list them for its Store:
//
//   bun jobs/pack.ts <vasishta>
//
// A package holds the app's manifest.json, its service file, its page and its backend. The page
// is the app's own ui/index.html with Vasishta's bridge put in front of its script: the bridge is
// how any page speaks to its window there. The backend is the app's code as git keeps it, under
// backend/, where Vasishta runs the manifest's own command as it installs the package.
// Everything goes to dist/, where catalog.json lists it.
import { createHash } from "node:crypto";
import { mkdir, mkdtemp, readdir, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";

const ROOT = join(import.meta.dir, "..");
const DIST = join(ROOT, "dist");
const PLACE = "<!-- bridge -->";

type Manifest = {
  name: string;
  version: string;
  description: string;
  service?: string;
  app: { entry: string; opens: string[]; default_for?: string[] };
  backend?: { run: string; stop: string };
};

const sha = (data: Uint8Array) => `sha256:${createHash("sha256").update(data).digest("hex")}`;

/** Vasishta's own bridge as one script; `openOutside` is left where the page can call it. */
async function bridge(vasishta: string): Promise<string> {
  const folder = await mkdtemp(join(tmpdir(), "bridge-"));
  const entry = join(folder, "entry.ts");
  await writeFile(
    entry,
    `import { bridged, openOutside } from ${JSON.stringify(join(vasishta, "apps", "bridge.ts"))};
     Object.assign(window, { openOutside });
     bridged();`,
  );
  const source = join(vasishta, "frontend", "src");
  const out = await Bun.build({
    entrypoints: [entry],
    target: "browser",
    minify: true,
    plugins: [
      {
        name: "vasishta",
        setup(build) {
          build.onResolve({ filter: /^@\// }, ({ path }) => ({
            path: Bun.resolveSync(`./${path.slice(2)}`, source),
          }));
        },
      },
    ],
  });
  await rm(folder, { recursive: true });
  const [script] = out.outputs;
  if (!out.success || !script) throw new AggregateError(out.logs, "the bridge did not build");
  return (await script.text()).replaceAll("</script", "<\\/script");
}

/** What the package carries apart from the backend: its manifest, its service file and its page's source. */
const APART = ["manifest.json", "service/", "ui/"];

/** The app's code as git keeps it, each file under backend/. */
async function backend(folder: string): Promise<Record<string, Buffer>> {
  const listed = Bun.spawnSync(["git", "ls-files", "-z"], { cwd: folder });
  if (listed.exitCode !== 0) throw new Error(`${folder}: ${listed.stderr.toString()}`);
  const held: Record<string, Buffer> = {};
  for (const path of listed.stdout.toString().split("\0")) {
    if (path === "" || APART.some((apart) => path.startsWith(apart))) continue;
    held[`backend/${path}`] = await readFile(join(folder, path));
  }
  return held;
}

/** One app's package in dist/, and its line in the catalog. */
async function packed(app: string, script: string) {
  const folder = join(ROOT, app);
  const manifest = JSON.parse(await readFile(join(folder, "manifest.json"), "utf8")) as Manifest;
  const page = await readFile(join(folder, "ui", "index.html"), "utf8");
  if (!page.includes(PLACE)) throw new Error(`${app}: ui/index.html has no ${PLACE}`);
  const held: Record<string, Buffer> = {
    [manifest.app.entry]: Buffer.from(page.replace(PLACE, () => `<script>${script}</script>`)),
  };
  if (manifest.service) held[manifest.service] = await readFile(join(folder, manifest.service));
  if (manifest.backend) Object.assign(held, await backend(folder));
  const files = Object.fromEntries(Object.entries(held).map(([path, data]) => [path, sha(data)]));
  held["manifest.json"] = Buffer.from(`${JSON.stringify({ ...manifest, files }, null, 2)}\n`);

  const staging = await mkdtemp(join(tmpdir(), `${app}-`));
  for (const [path, data] of Object.entries(held)) {
    await mkdir(dirname(join(staging, path)), { recursive: true });
    await writeFile(join(staging, path), data);
  }
  const file = `${manifest.name}-${manifest.version}.agent`;
  await rm(join(DIST, file), { force: true });
  const paths = Object.keys(held).sort();
  const zip = Bun.spawnSync(["zip", "-X", "-q", join(DIST, file), ...paths], { cwd: staging });
  if (zip.exitCode !== 0) throw new Error(`${app}: ${zip.stderr.toString()}`);
  await rm(staging, { recursive: true });

  const data = await readFile(join(DIST, file));
  const raw = manifest.service ? held[manifest.service] : undefined;
  const service = raw && (JSON.parse(raw.toString()) as { auth: { type: string }; documents: [] });
  return {
    name: manifest.name,
    version: manifest.version,
    description: manifest.description,
    service:
      raw && service
        ? { auth: service.auth.type, documents: service.documents.length, sha256: sha(raw) }
        : null,
    app: { opens: manifest.app.opens, default_for: manifest.app.default_for ?? [] },
    file,
    bytes: data.length,
    sha256: sha(data),
  };
}

const [, , vasishta] = process.argv;
if (!vasishta) throw new Error("say where Vasishta is: bun jobs/pack.ts <vasishta>");
const script = await bridge(resolve(vasishta));
const apps: string[] = [];
for (const entry of (await readdir(ROOT)).sort()) {
  if (await Bun.file(join(ROOT, entry, "manifest.json")).exists()) apps.push(entry);
}
await mkdir(DIST, { recursive: true });
const packages = [];
for (const app of apps) {
  const line = await packed(app, script);
  packages.push(line);
  console.log(`${line.file}  ${line.bytes} bytes`);
}
await writeFile(join(DIST, "catalog.json"), `${JSON.stringify({ packages }, null, 2)}\n`);
