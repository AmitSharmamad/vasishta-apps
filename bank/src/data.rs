//! The starting data: what has happened since the account was opened, done again from the start.

use chrono::{DateTime, NaiveDateTime, SubsecRound, TimeZone, Utc};
use chrono_tz::{Europe::Berlin, Tz};
use serde::{Deserialize, Serialize};

use crate::book::{iban, Book, Ibans};
use crate::days::Holidays;
use crate::records::{
    AccountName, CloseAccount, MoneyIn, NewCardPayment, NewPayee, NewPayment, NewStandingOrder,
};
use crate::refused::Refused;

#[derive(Clone, Debug, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Data {
    pub now: Now,
    pub holidays: Holidays,
    pub ibans: Ibans,
    pub card: String,
    pub balances: Balances,
    pub history: Vec<Past>,
}

#[derive(Clone, Debug, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Now {
    pub local: NaiveDateTime,
    pub time_zone: Tz,
}

/// What the history must come to; anything else is refused.
#[derive(Clone, Debug, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Balances {
    pub current: i64,
    pub savings: i64,
}

/// One thing that happened, at a time in Berlin.
#[derive(Clone, Debug, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Past {
    pub at: NaiveDateTime,
    pub what: Deed,
}

#[derive(Clone, Debug, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum Deed {
    AddPayee(NewPayee),
    CreatePayment(NewPayment),
    CancelPayment(Id),
    CreateStandingOrder(NewStandingOrder),
    CancelStandingOrder(Id),
    SetCardFrozen(Frozen),
    CardPayment(NewCardPayment),
    MoneyIn(MoneyIn),
    CloseAccount(CloseAccount),
}

#[derive(Clone, Debug, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Id {
    pub id: String,
}

#[derive(Clone, Debug, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Frozen {
    pub frozen: bool,
}

fn wrong(message: String) -> Refused {
    Refused::invalid("BAD_DATA", message)
}

fn utc(local: NaiveDateTime, zone: Tz) -> Result<DateTime<Utc>, Refused> {
    let at = zone.from_local_datetime(&local).earliest();
    at.map(|one| one.to_utc().trunc_subsecs(0))
        .ok_or_else(|| wrong(format!("{local} does not exist in {zone}")))
}

/// The IBAN of one of the customer's own accounts.
fn own(text: &str) -> Result<String, Refused> {
    iban(text).map_err(|one| wrong(format!("ibans: {one}")))
}

impl Data {
    /// The books as they stand now, filled through the bank's own rules.
    pub fn book(&self) -> Result<Book, Refused> {
        let now = utc(self.now.local, self.now.time_zone)?;
        let start = match self.history.first() {
            Some(first) => utc(first.at, Berlin)?,
            None => now,
        };
        let ibans = Ibans {
            current: own(&self.ibans.current)?,
            savings: own(&self.ibans.savings)?,
        };
        if ibans.current == ibans.savings {
            return Err(wrong("the two accounts have the same IBAN".to_owned()));
        }
        let mut book = Book::new(start, self.holidays.clone(), ibans, self.card.clone());
        for (place, past) in self.history.iter().enumerate() {
            utc(past.at, Berlin)
                .and_then(|at| book.forward(at))
                .and_then(|()| past.what.again(&mut book))
                .map_err(|one| wrong(format!("history {place}, at {}: {one}", past.at)))?;
        }
        book.forward(now)
            .map_err(|_| wrong("now is before the last step of the history".to_owned()))?;
        let found = [AccountName::Current, AccountName::Savings].map(|one| book.balance(one));
        if found != [self.balances.current, self.balances.savings] {
            let [current, savings] = found;
            return Err(wrong(format!(
                "the balances come to {current} and {savings}"
            )));
        }
        Ok(book)
    }
}

impl Deed {
    fn again(&self, book: &mut Book) -> Result<(), Refused> {
        match self {
            Self::AddPayee(new) => book.add_payee(new).map(drop),
            Self::CreatePayment(new) => book.pay(new).map(drop),
            Self::CancelPayment(one) => book.cancel_payment(&one.id).map(drop),
            Self::CreateStandingOrder(new) => book.order(new).map(drop),
            Self::CancelStandingOrder(one) => book.cancel_order(&one.id).map(drop),
            Self::SetCardFrozen(one) => {
                book.freeze_card(one.frozen);
                Ok(())
            }
            Self::CardPayment(new) => book.charge_card(new).map(drop),
            Self::MoneyIn(new) => book.receive(new).map(drop),
            Self::CloseAccount(new) => book.close_account(new).map(drop),
        }
    }
}
