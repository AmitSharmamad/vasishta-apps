//! The bank's books, and everything the customer reads and changes in them.
//!
//! Each change is checked whole before the first write, so a refused one leaves nothing behind.
//! The numbers in the comments are the rules in RULES.md.

use std::collections::{BTreeMap, BTreeSet};

use chrono::{DateTime, Days, NaiveDate, Utc};
use serde::{Deserialize, Serialize};

use crate::days::{due, in_berlin, next_working, parsed, working, Holidays};
use crate::records::{
    AccountName, Card, CardPayment, CardStatus, Entry, Failure, NewPayee, NewPayment,
    NewStandingOrder, Payee, Payment, PaymentStatus, StandingOrder, Target,
};
use crate::refused::{quoted, Refused};

pub const DAILY_LIMIT: i64 = 200_000;
const MOST_CENTS: i64 = 1_000_000_000;
const NAME: usize = 70;
const REFERENCE: usize = 140;
const REQUEST_ID: usize = 64;
const AHEAD: Days = Days::new(365);
const WIDEST: Days = Days::new(366);
const PAGE: usize = 50;

/// A payment or card payment, by its place in its list.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Serialize, Deserialize)]
pub enum Made {
    Payment(usize),
    Card(usize),
}

/// The requests that were carried out, each by its id, with the id of what it made.
pub type Requests<New> = BTreeMap<String, (New, String)>;

#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize)]
pub struct Ibans {
    pub current: String,
    pub savings: String,
}

#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize)]
pub struct Book {
    pub now: DateTime<Utc>,
    pub holidays: Holidays,
    pub ibans: Ibans,
    pub card: Card,
    pub payees: Vec<Payee>,
    pub payments: Vec<Payment>,
    pub card_payments: Vec<CardPayment>,
    pub orders: Vec<StandingOrder>,
    pub entries: Vec<Entry>,
    pub closed: BTreeSet<String>,
    /// Payments and card payments together, in the order they were made (33).
    pub made: Vec<Made>,
    pub payment_requests: Requests<NewPayment>,
    pub order_requests: Requests<NewStandingOrder>,
}

pub struct PaymentPage {
    pub payments: Vec<Payment>,
    pub more: bool,
    pub card_payments: Vec<CardPayment>,
}

impl Book {
    pub fn new(now: DateTime<Utc>, holidays: Holidays, ibans: Ibans, last_digits: String) -> Self {
        Self {
            now,
            holidays,
            ibans,
            card: Card {
                last_digits,
                frozen: false,
            },
            payees: Vec::new(),
            payments: Vec::new(),
            card_payments: Vec::new(),
            orders: Vec::new(),
            entries: Vec::new(),
            closed: BTreeSet::new(),
            made: Vec::new(),
            payment_requests: BTreeMap::new(),
            order_requests: BTreeMap::new(),
        }
    }

    // Reading

    pub fn today(&self) -> NaiveDate {
        in_berlin(self.now)
    }

    pub fn iban(&self, account: AccountName) -> &str {
        match account {
            AccountName::Current => &self.ibans.current,
            AccountName::Savings => &self.ibans.savings,
        }
    }

    pub fn balance(&self, account: AccountName) -> i64 {
        let last = self.entries.iter().rev().find(|one| one.account == account);
        last.map_or(0, |one| one.balance_after)
    }

    /// The balance less what pending payments and card payments hold (1).
    pub fn available(&self, account: AccountName) -> i64 {
        let payments = self
            .payments
            .iter()
            .filter(|one| one.status == PaymentStatus::Pending && one.from_account == account);
        let cards = self
            .card_payments
            .iter()
            .filter(|one| one.status == CardStatus::Pending && account == AccountName::Current);
        let held =
            payments.map(|one| one.cents).sum::<i64>() + cards.map(|one| one.cents).sum::<i64>();
        self.balance(account) - held
    }

    /// What can still go to payees today (15, 16, 18).
    pub fn limit_left(&self) -> i64 {
        let today = self.today();
        let counted = self.payments.iter().filter(|one| {
            let sent = matches!(one.status, PaymentStatus::Pending | PaymentStatus::Settled)
                || one.failure == Some(Failure::AccountClosed);
            sent && one.goes_out == today && matches!(one.target, Target::PayeeId(_))
        });
        DAILY_LIMIT - counted.map(|one| one.cents).sum::<i64>()
    }

    pub fn statement(
        &self,
        account: Option<AccountName>,
        from_day: &str,
        to_day: &str,
        contains: &str,
    ) -> Result<Vec<Entry>, Refused> {
        let account = chosen(account, "account")?;
        let from = day("from_day", from_day)?;
        let to = day("to_day", to_day)?;
        if to < from {
            return Err(Refused::invalid("BAD_DAY", "to_day is before from_day"));
        }
        if to - WIDEST > from {
            let message = "from_day and to_day are 366 days apart at most; ask in parts";
            return Err(Refused::invalid("BAD_DAY", message));
        }
        let kept = self.entries.iter().filter(|one| {
            one.account == account
                && (from..=to).contains(&one.day)
                && (holds(&one.name, contains) || holds(&one.reference, contains))
        });
        Ok(kept.cloned().collect())
    }

    pub fn find_payees(&self, contains: &str) -> Vec<Payee> {
        let kept = self.payees.iter().filter(|one| holds(&one.name, contains));
        kept.cloned().collect()
    }

    pub fn payee(&self, id: &str) -> Result<&Payee, Refused> {
        self.payees.iter().find(|one| one.id == id).ok_or_else(|| {
            let message = format!("there is no payee {}; see ListPayees", quoted(id));
            Refused::missing("NO_PAYEE", message)
        })
    }

    pub fn payment(&self, id: &str) -> Result<&Payment, Refused> {
        Ok(&self.payments[self.payment_place(id)?])
    }

    fn payment_place(&self, id: &str) -> Result<usize, Refused> {
        let place = self.payments.iter().position(|one| one.id == id);
        place.ok_or_else(|| {
            let message = format!("there is no payment {}; see ListPayments", quoted(id));
            Refused::missing("NO_PAYMENT", message)
        })
    }

    fn order_place(&self, id: &str) -> Result<usize, Refused> {
        let place = self.orders.iter().position(|one| one.id == id);
        place.ok_or_else(|| {
            let message = format!(
                "there is no standing order {}; see ListStandingOrders",
                quoted(id)
            );
            Refused::missing("NO_ORDER", message)
        })
    }

    /// Newest first; page 0 is the first page, since a page left out reads as 0 (37).
    pub fn list_payments(
        &self,
        status: Option<PaymentStatus>,
        page: i32,
    ) -> Result<PaymentPage, Refused> {
        let before = usize::try_from(page)
            .map_err(|_| Refused::invalid("BAD_PAGE", "page counts from 1"))?
            .saturating_sub(1);
        let kept = self.payments.iter().rev();
        let mut rest = kept
            .filter(|one| status.is_none_or(|wanted| one.status == wanted))
            .skip(before.saturating_mul(PAGE));
        let payments = rest.by_ref().take(PAGE).cloned().collect();
        let shows_cards = before == 0 && status.is_none_or(|one| one == PaymentStatus::Pending);
        let cards = self.card_payments.iter().rev();
        Ok(PaymentPage {
            payments,
            more: rest.next().is_some(),
            card_payments: cards
                .filter(|one| shows_cards && one.status == CardStatus::Pending)
                .cloned()
                .collect(),
        })
    }

    /// The next day the order falls due; none when it is cancelled or has ended (28, 29).
    pub fn next_due(&self, order: &StandingOrder) -> Option<NaiveDate> {
        let next = due(order.first_day, order.frequency, order.runs);
        let ended = order.last_day.is_some_and(|last| next > last);
        (!order.cancelled && !ended).then_some(next)
    }

    /// The working day on which the order pays next (27).
    pub fn next_day(&self, order: &StandingOrder) -> Option<NaiveDate> {
        self.next_due(order)
            .map(|next| working(&self.holidays, next))
    }

    // The customer's changes

    pub fn add_payee(&mut self, new: &NewPayee) -> Result<Payee, Refused> {
        let name = name("name", &new.name)?;
        let iban = iban(&new.iban)?;
        if [&self.ibans.current, &self.ibans.savings].contains(&&iban) {
            let message = "this is the customer's own account; move money to it with to_account";
            return Err(Refused::invalid("BAD_IBAN", message));
        }
        if let Some(known) = self.payees.iter().find(|one| one.iban == iban) {
            let message = format!("{} already has this IBAN: {}", known.id, known.name);
            return Err(Refused::exists("PAYEE_EXISTS", message));
        }
        let id = format!("payee_{}", self.payees.len() + 1);
        let payee = Payee { id, name, iban };
        self.payees.push(payee.clone());
        Ok(payee)
    }

    /// The payment this request made, now or the first time it was sent (19, 20).
    pub fn create_payment(
        &mut self,
        request_id: &str,
        new: &NewPayment,
    ) -> Result<Payment, Refused> {
        if let Some(id) = seen(&self.payment_requests, request_id, new)? {
            return self.payment(&id).cloned();
        }
        let made = self.pay(new)?;
        let kept = (new.clone(), made.id.clone());
        self.payment_requests.insert(request_id.to_owned(), kept);
        Ok(made)
    }

    pub fn pay(&mut self, new: &NewPayment) -> Result<Payment, Refused> {
        let from = chosen(new.from_account, "from_account")?;
        let target = target(from, new)?;
        amount(new.cents)?;
        reference(&new.reference)?;
        let today = self.today();
        let day = match new.day.as_str() {
            "" => today,
            given => self.ahead("day", given, today)?,
        };
        if let Target::PayeeId(id) = &target {
            self.payee(id)?;
        }
        let goes_out = if day == today {
            day
        } else {
            working(&self.holidays, day)
        };
        let payment = Payment {
            id: format!("pay_{}", self.payments.len() + 1),
            status: PaymentStatus::Scheduled,
            failure: None,
            from_account: from,
            settles: Some(self.settles(&target, goes_out)),
            target,
            cents: new.cents,
            reference: new.reference.clone(),
            day,
            goes_out,
            standing_order_id: None,
            made_at: self.now,
        };
        if day == today {
            self.sendable(&payment)?;
        }
        let place = self.keep(payment);
        if day == today {
            self.send(place);
        }
        Ok(self.payments[place].clone())
    }

    /// A payment for today is refused for what would make a later one fail (9, 17).
    fn sendable(&self, payment: &Payment) -> Result<(), Refused> {
        let message = match self.obstacle(payment) {
            None => return Ok(()),
            Some(Failure::OverLimit) => {
                let left = self.limit_left();
                return Err(Refused::stopped(
                    "OVER_LIMIT",
                    format!("{left} cents are left of today's limit"),
                ));
            }
            Some(_) => format!(
                "{} cents are available and {} are needed",
                self.available(payment.from_account),
                payment.cents
            ),
        };
        Err(Refused::stopped("NO_MONEY", message))
    }

    pub fn cancel_payment(&mut self, id: &str) -> Result<Payment, Refused> {
        let place = self.payment_place(id)?;
        let payment = &mut self.payments[place];
        let word = match payment.status {
            PaymentStatus::Scheduled | PaymentStatus::Pending => {
                payment.status = PaymentStatus::Cancelled;
                payment.settles = None;
                return Ok(payment.clone());
            }
            PaymentStatus::Settled => "has settled",
            PaymentStatus::Failed => "has failed",
            PaymentStatus::Cancelled => "is already cancelled",
        };
        let message = format!("{id} {word} and can't be cancelled");
        Err(Refused::stopped("TOO_LATE", message))
    }

    /// The order this request made, now or the first time it was sent (19, 20).
    pub fn create_order(
        &mut self,
        request_id: &str,
        new: &NewStandingOrder,
    ) -> Result<StandingOrder, Refused> {
        if let Some(id) = seen(&self.order_requests, request_id, new)? {
            return Ok(self.orders[self.order_place(&id)?].clone());
        }
        let made = self.order(new)?;
        let kept = (new.clone(), made.id.clone());
        self.order_requests.insert(request_id.to_owned(), kept);
        Ok(made)
    }

    pub fn order(&mut self, new: &NewStandingOrder) -> Result<StandingOrder, Refused> {
        amount(new.cents)?;
        reference(&new.reference)?;
        let frequency = new
            .frequency
            .ok_or_else(|| Refused::invalid("BAD_FREQUENCY", "frequency is WEEKLY or MONTHLY"))?;
        let first_day = self.ahead("first_day", &new.first_day, self.today() + Days::new(1))?;
        let last_day = match new.last_day.as_str() {
            "" => None,
            given => Some(day("last_day", given)?),
        };
        if last_day.is_some_and(|last| last < first_day) {
            return Err(Refused::invalid("BAD_DAY", "last_day is before first_day"));
        }
        self.payee(&new.payee_id)?;
        let order = StandingOrder {
            id: format!("order_{}", self.orders.len() + 1),
            payee_id: new.payee_id.clone(),
            cents: new.cents,
            reference: new.reference.clone(),
            frequency,
            first_day,
            last_day,
            cancelled: false,
            runs: 0,
        };
        self.orders.push(order.clone());
        Ok(order)
    }

    pub fn cancel_order(&mut self, id: &str) -> Result<StandingOrder, Refused> {
        let place = self.order_place(id)?;
        if self.next_due(&self.orders[place]).is_none() {
            let word = if self.orders[place].cancelled {
                "is already cancelled"
            } else {
                "has ended"
            };
            return Err(Refused::stopped("TOO_LATE", format!("{id} {word}")));
        }
        self.orders[place].cancelled = true;
        Ok(self.orders[place].clone())
    }

    pub fn freeze_card(&mut self, frozen: bool) -> Card {
        self.card.frozen = frozen;
        self.card.clone()
    }

    // Writing

    /// Puts a new payment in the books and gives its place.
    pub fn keep(&mut self, payment: Payment) -> usize {
        self.payments.push(payment);
        self.made.push(Made::Payment(self.payments.len() - 1));
        self.payments.len() - 1
    }

    /// The day a payment that goes out on this day settles (6, 7).
    pub fn settles(&self, target: &Target, goes_out: NaiveDate) -> NaiveDate {
        match target {
            Target::PayeeId(_) => next_working(&self.holidays, goes_out),
            Target::ToAccount(_) => goes_out,
        }
    }

    /// A day from `earliest` up to 365 days after today (11, 25).
    fn ahead(&self, field: &str, given: &str, earliest: NaiveDate) -> Result<NaiveDate, Refused> {
        let latest = self.today() + AHEAD;
        let found = day(field, given)?;
        if found < earliest || found > latest {
            let message = format!("{field} is from {earliest} to {latest}");
            return Err(Refused::invalid("BAD_DAY", message));
        }
        Ok(found)
    }
}

// Checking what was given

/// The id of what this request made before, if it did.
fn seen<New: PartialEq>(
    requests: &Requests<New>,
    request_id: &str,
    new: &New,
) -> Result<Option<String>, Refused> {
    if !(1..=REQUEST_ID).contains(&request_id.chars().count()) {
        let message = "request_id is needed, any text of 1 to 64 characters, new for each request";
        return Err(Refused::invalid("BAD_REQUEST_ID", message));
    }
    match requests.get(request_id) {
        None => Ok(None),
        Some((first, id)) if first == new => Ok(Some(id.clone())),
        Some((_, id)) => {
            let message =
                format!("this request_id already made {id} from another message; give a new one");
            Err(Refused::exists("REQUEST_ID_USED", message))
        }
    }
}

fn chosen(account: Option<AccountName>, field: &str) -> Result<AccountName, Refused> {
    account.ok_or_else(|| Refused::invalid("BAD_ACCOUNT", format!("{field} is CURRENT or SAVINGS")))
}

/// Exactly one of the two, and one that this account may pay (8).
fn target(from: AccountName, new: &NewPayment) -> Result<Target, Refused> {
    let message = match (new.payee_id.as_str(), new.to_account) {
        ("", None) => "give payee_id or to_account",
        ("", Some(to)) if to != from => return Ok(Target::ToAccount(to)),
        ("", Some(_)) => "from_account and to_account are the same",
        (_, Some(_)) => "give payee_id or to_account, not both",
        (_, None) if from == AccountName::Savings => {
            "payees are paid from CURRENT only; move the money to CURRENT first"
        }
        (id, None) => return Ok(Target::PayeeId(id.to_owned())),
    };
    Err(Refused::invalid("BAD_ACCOUNT", message))
}

pub fn amount(cents: i64) -> Result<(), Refused> {
    if (1..=MOST_CENTS).contains(&cents) {
        return Ok(());
    }
    let message = format!("cents is a whole number of euro cents, from 1 to {MOST_CENTS}");
    Err(Refused::invalid("BAD_AMOUNT", message))
}

pub fn reference(text: &str) -> Result<(), Refused> {
    if text.chars().count() <= REFERENCE {
        return Ok(());
    }
    let message = format!("reference is {REFERENCE} characters at most");
    Err(Refused::invalid("BAD_TEXT", message))
}

/// A name without the spaces around it.
pub fn name(field: &str, text: &str) -> Result<String, Refused> {
    let name = text.trim_matches(' ');
    if (1..=NAME).contains(&name.chars().count()) {
        return Ok(name.to_owned());
    }
    let message = format!("{field} is needed, {NAME} characters at most");
    Err(Refused::invalid("BAD_TEXT", message))
}

/// The IBAN without spaces, in capitals (22).
pub fn iban(text: &str) -> Result<String, Refused> {
    let iban = text.replace(' ', "").to_ascii_uppercase();
    let bytes = iban.as_bytes();
    let formed = (15..=34).contains(&bytes.len())
        && bytes[..2].iter().all(u8::is_ascii_uppercase)
        && bytes[2..4].iter().all(u8::is_ascii_digit)
        && bytes[4..].iter().all(u8::is_ascii_alphanumeric);
    if formed && (!iban.starts_with("DE") || iban.len() == 22) {
        return Ok(iban);
    }
    let message = format!(
        "{} is not an IBAN: two letters, two digits, then 11 to 30 letters or digits; a German one \
         has 22 characters",
        quoted(text)
    );
    Err(Refused::invalid("BAD_IBAN", message))
}

fn day(field: &str, text: &str) -> Result<NaiveDate, Refused> {
    parsed(text).ok_or_else(|| {
        let message = format!("{field} is a day such as 2027-03-31, not {}", quoted(text));
        Refused::invalid("BAD_DAY", message)
    })
}

/// Whether the text holds the other, capitals or not (35).
fn holds(text: &str, wanted: &str) -> bool {
    text.to_lowercase().contains(&wanted.to_lowercase())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn an_iban_is_tidied_and_its_form_checked() {
        let good = iban("de00 5001 0517 0000 0310 31").expect("an IBAN");
        assert_eq!(good, "DE00500105170000031031");
        assert!(iban("NO0012345678901").is_ok());
        assert!(iban(&format!("MT00{}", "A".repeat(30))).is_ok());
        for wrong in [
            "",
            "DE0050010517000003103",
            "DE005001051700000310311",
            "D100500105170000031031",
            "DEA0500105170000031031",
            "DE00-5001-0517-0000-03",
            "NO001234567890",
            "ÄÖ00500105170000031031",
        ] {
            assert_eq!(
                iban(wrong).map_err(|one| one.code),
                Err("BAD_IBAN"),
                "{wrong}"
            );
        }
        assert!(iban(&format!("MT00{}", "A".repeat(31))).is_err());
    }
}
