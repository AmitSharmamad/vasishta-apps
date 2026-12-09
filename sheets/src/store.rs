//! The workbooks kept in one `SQLite` file: one lock, and each change saved whole or not at all.

use std::{
    path::Path,
    sync::{Mutex, MutexGuard, PoisonError},
};

use chrono::{DateTime, Utc};
use rusqlite::{params, Connection, OptionalExtension};
use serde::Serialize;
use serde_json::Value as Json;

use crate::{
    changes::{Change, Reply},
    data::{differences, Data, Kept},
    desk::Desk,
    errors::{refused, Code, Outcome, Refused},
};

const TABLES: &str = "
    CREATE TABLE IF NOT EXISTS kept (name TEXT PRIMARY KEY, body TEXT NOT NULL);
    CREATE TABLE IF NOT EXISTS requests (id TEXT PRIMARY KEY, change TEXT NOT NULL, reply TEXT NOT NULL);
";
const WRITE: &str =
    "INSERT INTO kept VALUES (?1, ?2) ON CONFLICT (name) DO UPDATE SET body = excluded.body";
const REQUEST_ID: usize = 64;

struct Held {
    file: Connection,
    /// The desk as the last reset left it.
    first: Desk,
    desk: Desk,
    key_revoked: bool,
}

pub struct Store {
    start: Data,
    held: Mutex<Held>,
}

impl From<rusqlite::Error> for Refused {
    fn from(error: rusqlite::Error) -> Self {
        refused(Code::NotSaved, error.to_string())
    }
}

impl From<serde_json::Error> for Refused {
    fn from(error: serde_json::Error) -> Self {
        refused(Code::Malformed, error.to_string())
    }
}

impl Store {
    /// What the file holds, or the starting data if it holds nothing yet.
    pub fn open(path: &Path, start: Data) -> Outcome<Self> {
        let mut file = Connection::open(path)?;
        file.execute_batch(TABLES)?;
        if kept(&file, "state")?.is_none() {
            load(&mut file, &start)?;
        }
        let body = |name| Ok::<_, Refused>(kept(&file, name)?.unwrap_or_default());
        let first = serde_json::from_str::<Data>(&body("data")?)?.desk()?;
        let desk = serde_json::from_str::<Kept>(&body("state")?)?.desk()?;
        let key_revoked = body("key_revoked")? == "true";
        Ok(Self { start, held: Mutex::new(Held { file, first, desk, key_revoked }) })
    }

    /// A panic while the lock is held leaves the desk whole, since a change is made on a copy.
    fn held(&self) -> MutexGuard<Held> {
        self.held.lock().unwrap_or_else(PoisonError::into_inner)
    }

    pub fn read<T>(&self, act: impl FnOnce(&Desk) -> T) -> T {
        act(&self.held().desk)
    }

    /// Makes the change once for each request id; an empty id stands for none.
    pub fn change(&self, request_id: &str, change: &Change) -> Outcome<Reply> {
        if request_id.chars().count() > REQUEST_ID {
            let message = format!("a request_id is at most {REQUEST_ID} characters");
            return Err(refused(Code::BadRequestId, message));
        }
        let mut held = self.held();
        let body = serde_json::to_string(change)?;
        if !request_id.is_empty() {
            if let Some((before, reply)) = held.request(request_id)? {
                if before == body {
                    return Ok(serde_json::from_str(&reply)?);
                }
                let message = "this request_id was used for another request; give a new one";
                return Err(refused(Code::RequestIdUsed, message));
            }
        }
        let mut desk = held.desk.clone();
        let reply = desk.apply(change)?;
        let saved = held.file.transaction()?;
        save(&saved, "state", &Kept::of(&desk))?;
        if !request_id.is_empty() {
            let answer = serde_json::to_string(&reply)?;
            saved.execute(
                "INSERT INTO requests VALUES (?1, ?2, ?3)",
                [request_id, &body, &answer],
            )?;
        }
        saved.commit()?;
        held.desk = desk;
        Ok(reply)
    }

    /// Puts back the starting data, or loads the data given.
    pub fn reset(&self, data: Option<&Data>) -> Outcome<()> {
        let mut held = self.held();
        let desk = load(&mut held.file, data.unwrap_or(&self.start))?;
        held.first = desk.clone();
        held.desk = desk;
        Ok(())
    }

    pub fn forward(&self, to: DateTime<Utc>) -> Outcome<()> {
        let mut held = self.held();
        if to < held.desk.now {
            return Err(refused(Code::Malformed, "the time only moves forward"));
        }
        let desk = Desk { now: to, ..held.desk.clone() };
        save(&held.file, "state", &Kept::of(&desk))?;
        held.desk = desk;
        Ok(())
    }

    pub fn changes(&self) -> Vec<Json> {
        let held = self.held();
        differences(&held.first, &held.desk)
    }

    pub fn key_revoked(&self) -> bool {
        self.held().key_revoked
    }

    pub fn revoke_key(&self, revoked: bool) -> Outcome<()> {
        let mut held = self.held();
        save(&held.file, "key_revoked", &revoked)?;
        held.key_revoked = revoked;
        Ok(())
    }
}

impl Held {
    /// The change and the reply kept under a request id.
    fn request(&self, id: &str) -> Outcome<Option<(String, String)>> {
        let sql = "SELECT change, reply FROM requests WHERE id = ?1";
        let found = self.file.query_row(sql, [id], |row| Ok((row.get(0)?, row.get(1)?)));
        Ok(found.optional()?)
    }
}

/// Makes the file hold this data and nothing else but whether the key is revoked.
fn load(file: &mut Connection, data: &Data) -> Outcome<Desk> {
    let desk = data.desk()?;
    let saved = file.transaction()?;
    save(&saved, "data", data)?;
    save(&saved, "state", &Kept::of(&desk))?;
    saved.execute("DELETE FROM requests", [])?;
    saved.commit()?;
    Ok(desk)
}

fn kept(file: &Connection, name: &str) -> Outcome<Option<String>> {
    let sql = "SELECT body FROM kept WHERE name = ?1";
    Ok(file.query_row(sql, [name], |row| row.get(0)).optional()?)
}

fn save(file: &Connection, name: &str, body: &impl Serialize) -> Outcome<()> {
    file.execute(WRITE, params![name, serde_json::to_string(body)?])?;
    Ok(())
}
