//! The bank's clock: what falls due at 06:00 in Berlin, and the writing of entries.

use chrono::{DateTime, NaiveDate, Utc};

use crate::book::{Book, Made};
use crate::days::{is_working, six, working};
use crate::records::{
    AccountName, CardStatus, Entry, Failure, Payment, PaymentStatus, StandingOrder, Target,
};
use crate::refused::Refused;

/// The other side of an entry: who it is, and their IBAN when there is one.
pub struct Party {
    pub name: String,
    pub iban: String,
}

impl Book {
    /// Moves the clock, stopping at each 06:00 on the way.
    pub fn forward(&mut self, to: DateTime<Utc>) -> Result<(), Refused> {
        if to < self.now {
            return Err(Refused::invalid(
                "BAD_TIME",
                "the bank's time only moves forward",
            ));
        }
        for day in self.today().iter_days() {
            let at = six(day);
            if at > to {
                break;
            }
            if at > self.now {
                self.now = at;
                self.morning(day);
            }
        }
        self.now = to;
        Ok(())
    }

    /// One morning, in the order of rule 33.
    fn morning(&mut self, today: NaiveDate) {
        if !is_working(&self.holidays, today) {
            return;
        }
        for made in self.made.clone() {
            match made {
                Made::Payment(place) => {
                    let one = &self.payments[place];
                    if one.status == PaymentStatus::Pending && one.settles == Some(today) {
                        self.settle(place);
                    }
                }
                Made::Card(place) => {
                    let one = &self.card_payments[place];
                    if one.status == CardStatus::Pending && one.settles == Some(today) {
                        self.settle_card(place);
                    }
                }
            }
        }
        for place in 0..self.payments.len() {
            let one = &self.payments[place];
            if one.status == PaymentStatus::Scheduled && one.goes_out == today {
                self.send(place);
            }
        }
        for place in 0..self.orders.len() {
            self.run(place, today);
        }
    }

    /// Makes the order's payment for each of its days that goes out this morning (27).
    fn run(&mut self, place: usize, today: NaiveDate) {
        while let Some(day) = self
            .next_due(&self.orders[place])
            .filter(|day| working(&self.holidays, *day) <= today)
        {
            self.orders[place].runs += 1;
            let payment = self.ordered(&self.orders[place], day, today);
            let made = self.keep(payment);
            self.send(made);
        }
    }

    fn ordered(&self, order: &StandingOrder, day: NaiveDate, today: NaiveDate) -> Payment {
        let target = Target::PayeeId(order.payee_id.clone());
        Payment {
            id: format!("pay_{}", self.payments.len() + 1),
            status: PaymentStatus::Scheduled,
            failure: None,
            from_account: AccountName::Current,
            settles: Some(self.settles(&target, today)),
            target,
            cents: order.cents,
            reference: order.reference.clone(),
            day,
            goes_out: today,
            standing_order_id: Some(order.id.clone()),
            made_at: self.now,
        }
    }

    /// Why a payment can't go out now, if it can't; a lack of money comes first (14).
    pub fn obstacle(&self, payment: &Payment) -> Option<Failure> {
        if payment.cents > self.available(payment.from_account) {
            return Some(Failure::NoMoney);
        }
        let limited = matches!(payment.target, Target::PayeeId(_));
        (limited && payment.cents > self.limit_left()).then_some(Failure::OverLimit)
    }

    /// The payment goes out: its money is held, or moved at once between own accounts (5, 7, 14).
    pub fn send(&mut self, place: usize) {
        if let Some(failure) = self.obstacle(&self.payments[place]) {
            self.fail(place, failure);
        } else if let Target::ToAccount(_) = self.payments[place].target {
            self.settle(place);
        } else {
            self.payments[place].status = PaymentStatus::Pending;
        }
    }

    fn fail(&mut self, place: usize, failure: Failure) {
        let payment = &mut self.payments[place];
        payment.status = PaymentStatus::Failed;
        payment.failure = Some(failure);
        payment.settles = None;
    }

    /// The money moves, unless the payee's account has closed (10).
    fn settle(&mut self, place: usize) {
        let payment = self.payments[place].clone();
        let from = payment.from_account;
        let id = Some(payment.id.as_str());
        match &payment.target {
            Target::PayeeId(payee) => {
                let payee = self.payees.iter().find(|one| one.id == *payee);
                let payee = payee.expect("a payment's payee is never removed");
                if self.closed.contains(&payee.iban) {
                    return self.fail(place, Failure::AccountClosed);
                }
                let party = Party {
                    name: payee.name.clone(),
                    iban: payee.iban.clone(),
                };
                self.write(from, party, &payment.reference, -payment.cents, id);
            }
            Target::ToAccount(to) => {
                self.write(from, self.own(*to), &payment.reference, -payment.cents, id);
                self.write(*to, self.own(from), &payment.reference, payment.cents, id);
            }
        }
        self.payments[place].status = PaymentStatus::Settled;
    }

    fn settle_card(&mut self, place: usize) {
        let one = self.card_payments[place].clone();
        let party = Party {
            name: one.shop,
            iban: String::new(),
        };
        self.write(
            AccountName::Current,
            party,
            &one.reference,
            -one.cents,
            None,
        );
        self.card_payments[place].status = CardStatus::Settled;
    }

    fn own(&self, account: AccountName) -> Party {
        let name = match account {
            AccountName::Current => "Current account",
            AccountName::Savings => "Savings account",
        };
        Party {
            name: name.to_owned(),
            iban: self.iban(account).to_owned(),
        }
    }

    /// The one place where a balance changes (3).
    pub fn write(
        &mut self,
        account: AccountName,
        party: Party,
        reference: &str,
        cents: i64,
        payment_id: Option<&str>,
    ) -> Entry {
        let entry = Entry {
            id: format!("entry_{}", self.entries.len() + 1),
            account,
            day: self.today(),
            name: party.name,
            iban: party.iban,
            reference: reference.to_owned(),
            cents,
            balance_after: self.balance(account) + cents,
            payment_id: payment_id.map(str::to_owned),
        };
        self.entries.push(entry.clone());
        entry
    }
}
