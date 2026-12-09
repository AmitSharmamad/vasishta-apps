//! The books kept in one SQLite file: as they were at the last reset, and as they stand now.

use std::error::Error;
use std::path::Path;
use std::sync::{Mutex, MutexGuard, PoisonError};

use chrono::{DateTime, Utc};
use rusqlite::{params, Connection};
use serde::Serialize;
use serde_json::{json, Value};

use crate::book::Book;
use crate::data::Data;
use crate::refused::Refused;

const TABLE: &str = "CREATE TABLE IF NOT EXISTS kept (name TEXT PRIMARY KEY, body TEXT NOT NULL)";
const READ: &str = "SELECT body FROM kept WHERE name = 'first' OR name = 'now' ORDER BY name";
const WRITE: &str =
    "INSERT INTO kept VALUES (?, ?) ON CONFLICT (name) DO UPDATE SET body = excluded.body";

struct Kept {
    file: Connection,
    first: Book,
    now: Book,
}

/// One lock, one book and one file: each change is saved whole or not at all.
pub struct Store {
    start: Data,
    kept: Mutex<Kept>,
}

impl Store {
    /// The books from the file, or from the starting data when the file is new.
    pub fn open(path: &Path, start: Data) -> Result<Self, Box<dyn Error>> {
        let fresh = start.book()?;
        let mut file = Connection::open(path)?;
        file.execute(TABLE, [])?;
        let rows = file
            .prepare(READ)?
            .query_map([], |row| row.get(0))?
            .collect::<Result<Vec<String>, _>>()?;
        let (first, now) = if let [first, now] = rows.as_slice() {
            (serde_json::from_str(first)?, serde_json::from_str(now)?)
        } else {
            save(&mut file, &[("first", &fresh), ("now", &fresh)])?;
            (fresh.clone(), fresh)
        };
        let kept = Mutex::new(Kept { file, first, now });
        Ok(Self { start, kept })
    }

    /// The books are replaced only once a change is saved, so they are whole even after a panic.
    fn lock(&self) -> MutexGuard<Kept> {
        self.kept.lock().unwrap_or_else(PoisonError::into_inner)
    }

    pub fn read<Answer>(&self, look: impl FnOnce(&Book) -> Answer) -> Answer {
        look(&self.lock().now)
    }

    /// The change made on a copy, saved, and only then put in place.
    pub fn write<Answer>(
        &self,
        change: impl FnOnce(&mut Book) -> Result<Answer, Refused>,
    ) -> Result<Answer, Refused> {
        let mut kept = self.lock();
        let mut next = kept.now.clone();
        let answer = change(&mut next)?;
        save(&mut kept.file, &[("now", &next)]).expect("the bank's file can be written");
        kept.now = next;
        Ok(answer)
    }

    pub fn reset(&self, data: Option<&Data>) -> Result<(), Refused> {
        let fresh = data.unwrap_or(&self.start).book()?;
        let mut kept = self.lock();
        save(&mut kept.file, &[("first", &fresh), ("now", &fresh)])
            .expect("the bank's file can be written");
        kept.first = fresh.clone();
        kept.now = fresh;
        Ok(())
    }

    pub fn forward(&self, to: DateTime<Utc>) -> Result<(), Refused> {
        self.write(|book| book.forward(to))
    }

    /// Every record that differs from the last reset, kind by kind and then by number.
    pub fn changes(&self) -> Vec<Value> {
        let kept = self.lock();
        let (first, now) = (&kept.first, &kept.now);
        let cards = compared("card", &[&first.card], &[&now.card], |_| "card".to_owned());
        [
            cards,
            compared("payee", &first.payees, &now.payees, |one| one.id.clone()),
            compared("payment", &first.payments, &now.payments, |one| {
                one.id.clone()
            }),
            compared(
                "card_payment",
                &first.card_payments,
                &now.card_payments,
                |one| one.id.clone(),
            ),
            compared("standing_order", &first.orders, &now.orders, |one| {
                one.id.clone()
            }),
            compared("entry", &first.entries, &now.entries, |one| one.id.clone()),
            now.closed
                .difference(&first.closed)
                .map(|iban| {
                    change(
                        "closed_account",
                        iban,
                        None::<&Value>,
                        &json!({"iban": iban}),
                    )
                })
                .collect(),
        ]
        .concat()
    }
}

fn save(file: &mut Connection, books: &[(&str, &Book)]) -> Result<(), Box<dyn Error>> {
    let whole = file.transaction()?;
    for (name, book) in books {
        whole.execute(WRITE, params![name, serde_json::to_string(book)?])?;
    }
    Ok(whole.commit()?)
}

/// The differences between two lists; nothing is ever taken out of one, so places match.
fn compared<Record: PartialEq + Serialize>(
    kind: &str,
    first: &[Record],
    now: &[Record],
    id: impl Fn(&Record) -> String,
) -> Vec<Value> {
    now.iter()
        .enumerate()
        .map(|(place, after)| (first.get(place), after))
        .filter(|(before, after)| *before != Some(*after))
        .map(|(before, after)| change(kind, &id(after), before, after))
        .collect()
}

fn change(kind: &str, id: &str, before: Option<&impl Serialize>, after: &impl Serialize) -> Value {
    let what = if before.is_some() { "changed" } else { "added" };
    json!({"kind": kind, "id": id, "change": what, "before": before, "after": after})
}
