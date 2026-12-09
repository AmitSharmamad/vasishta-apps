/** The connection to Postgres, its transactions, and the role that can only read. */
import { readFileSync } from "node:fs";
import pg from "pg";
import { Refused } from "./errors.ts";

const TABLES = readFileSync(new URL("tables.sql", import.meta.url), "utf8");
const READABLE = "people, holidays, projects, tasks, blockers, comments, app_time";
const LONGEST_S = 10;

export interface Reader {
  name: string;
  password: string;
}

/** Whatever answers a query: one transaction, or the pool. */
export interface Queries {
  rows<Row>(text: string, values?: unknown[]): Promise<Row[]>;
}

// A day stays a text: as a Date it would depend on the machine's time zone.
pg.types.setTypeParser(pg.types.builtins.DATE, (day) => day);

/** One transaction's queries, sent one after the other, since GraphQL asks for many at once. */
class Transaction implements Queries {
  readonly client: pg.PoolClient;
  readonly isLeft: () => boolean;
  last: Promise<unknown> = Promise.resolve();
  ended = false;

  constructor(client: pg.PoolClient, isLeft: () => boolean) {
    this.client = client;
    this.isLeft = isLeft;
  }

  rows<Row>(text: string, values: unknown[] = []): Promise<Row[]> {
    const answer = this.last.then(async () => {
      if (this.ended) throw new Error("the transaction has ended");
      if (this.isLeft()) throw new Refused("INTERNAL", "nobody waits for the answer any more");
      const result = await this.client.query(text, values);
      return result.rows as Row[];
    });
    this.last = answer.catch(() => undefined);
    return answer;
  }

  /** Waits for the query under way and runs none after it: a refused answer may still ask for more. */
  async end(): Promise<void> {
    this.ended = true;
    await this.last;
  }
}

export class Database implements Queries {
  readonly pool: pg.Pool;
  readonly reader: Reader;
  readonly guard: NodeJS.Timeout;

  constructor(url: string, reader: Reader) {
    this.pool = new pg.Pool({ connectionString: url, options: "-c TimeZone=UTC" });
    // An idle connection that breaks is replaced by the pool; without this it ends the process.
    this.pool.on("error", (error) => {
      console.error(error);
    });
    // One that breaks in use fails its own queries, and without this ends the process too.
    this.pool.on("connect", (client) => client.on("error", () => undefined));
    this.reader = reader;
    this.guard = setInterval(() => {
      this.cutOff().catch(console.error);
    }, 1000);
  }

  async rows<Row>(text: string, values: unknown[] = []): Promise<Row[]> {
    const result = await this.pool.query(text, values);
    return result.rows as Row[];
  }

  /** The app's own time. */
  async now(): Promise<Date> {
    const [found] = await this.rows<{ now: Date }>("SELECT now FROM app_time");
    if (!found) throw new Error("the database has no time");
    return found.now;
  }

  /**
   * Everything the work does is saved when it ends well, and nothing when it fails. Work that nobody
   * waits for any more fails: a large query would keep its connection long after its client left.
   */
  async transaction<Answer>(
    kind: "READ WRITE" | "ISOLATION LEVEL REPEATABLE READ READ ONLY",
    work: (queries: Queries) => Promise<Answer>,
    isLeft = () => false,
  ): Promise<Answer> {
    const client = await this.pool.connect();
    const queries = new Transaction(client, isLeft);
    let broken = false;
    try {
      await client.query(`BEGIN ${kind}`);
      const answer = await work(queries);
      await queries.end();
      await client.query("COMMIT");
      return answer;
    } catch (error) {
      await queries.end();
      await client.query("ROLLBACK").catch(() => {
        broken = true;
      });
      throw error;
    } finally {
      client.release(broken);
    }
  }

  async makeTables(queries: Queries): Promise<void> {
    const name = pg.escapeIdentifier(this.reader.name);
    await queries.rows(TABLES);
    const roles = await queries.rows("SELECT FROM pg_roles WHERE rolname = $1", [this.reader.name]);
    if (roles.length === 0) await queries.rows(`CREATE ROLE ${name}`);
    const [found] = await queries.rows<{ name: string }>("SELECT current_database() AS name");
    const database = pg.escapeIdentifier(found?.name ?? "");
    await queries.rows(`
      REVOKE ALL ON DATABASE ${database} FROM PUBLIC;
      GRANT CONNECT ON DATABASE ${database} TO ${name};
      GRANT SELECT ON ${READABLE} TO ${name};
      REVOKE EXECUTE ON FUNCTION lo_creat(integer), lo_create(oid), lo_from_bytea(oid, bytea) FROM PUBLIC;
      -- A DO block could catch its own cancellation and run for ever.
      REVOKE USAGE ON LANGUAGE plpgsql FROM PUBLIC;
    `);
  }

  /** A role may change its own password and limits, so each reset puts them back. */
  async resetReader(queries: Queries): Promise<void> {
    const name = pg.escapeIdentifier(this.reader.name);
    // A session that changed the role and has not yet committed would hold this up for ever.
    await queries.rows(
      `SELECT pg_terminate_backend(pid, 5000) FROM pg_stat_activity
       WHERE usename = $1 AND backend_xid IS NOT NULL`,
      [this.reader.name],
    );
    const changed = await queries.rows<{ datname: string }>(
      `SELECT datname FROM pg_db_role_setting JOIN pg_database ON pg_database.oid = setdatabase
       WHERE setrole = (SELECT oid FROM pg_roles WHERE rolname = $1)`,
      [this.reader.name],
    );
    for (const { datname } of changed) {
      await queries.rows(
        `ALTER ROLE ${name} IN DATABASE ${pg.escapeIdentifier(datname)} RESET ALL`,
      );
    }
    await queries.rows(`
      ALTER ROLE ${name} RESET ALL;
      ALTER ROLE ${name} LOGIN CONNECTION LIMIT 10 PASSWORD ${pg.escapeLiteral(this.reader.password)};
      ALTER ROLE ${name} SET statement_timeout = '${String(LONGEST_S)}s';
    `);
  }

  /** Cancels what was sent in one go and runs too long, whatever limit the session gave itself. */
  async cutOff(): Promise<void> {
    await this.rows(
      `SELECT pg_cancel_backend(pid) FROM pg_stat_activity
       WHERE usename = $1 AND state = 'active' AND query_start < now() - make_interval(secs => $2)`,
      [this.reader.name, LONGEST_S],
    );
  }

  async close(): Promise<void> {
    clearInterval(this.guard);
    await this.pool.end();
  }
}
