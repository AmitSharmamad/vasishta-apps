//! A second, simple bank written from RULES.md alone, to hold the real one against.

use std::collections::{BTreeMap, BTreeSet};

use bank::contract::{
    AccountName, CardPayment, CreatePaymentRequest, CreateStandingOrderRequest, Entry, Failure,
    Frequency, Payee, Payment, PaymentStatus, StandingOrder,
};
use chrono::{DateTime, Days, NaiveDate, NaiveTime, TimeDelta, Utc};
use serde_json::Value;

use crate::calendar::{berlin, day, months_later, next_working, utc, working, written};

const LIMIT: i64 = 200_000;
const MOST: i64 = 1_000_000_000;

/// What a refusal is called, such as `NO_MONEY`.
pub type Refusal = &'static str;

/// `made` is the place in the order in which payments and card payments were made.
#[derive(Clone, Debug)]
struct Paid {
    shown: Payment,
    made: usize,
    counts_on: Option<NaiveDate>,
}

#[derive(Clone, Debug)]
struct Charged {
    shown: CardPayment,
    made: usize,
    pending: bool,
}

#[derive(Clone, Debug)]
struct Repeated {
    shown: StandingOrder,
    runs: u32,
}

#[derive(Clone, Copy)]
enum Due {
    Payment(usize),
    Card(usize),
}

#[derive(Clone, Debug)]
pub struct Model {
    pub now: DateTime<Utc>,
    holidays: Vec<NaiveDate>,
    ibans: [String; 2],
    pub frozen: bool,
    pub payees: Vec<Payee>,
    closed: BTreeSet<String>,
    payments: Vec<Paid>,
    cards: Vec<Charged>,
    orders: Vec<Repeated>,
    entries: Vec<(AccountName, Entry)>,
    made: usize,
    payment_ids: BTreeMap<String, (CreatePaymentRequest, usize)>,
    order_ids: BTreeMap<String, (CreateStandingOrderRequest, usize)>,
}

fn text(from: &Value) -> String {
    from.as_str().unwrap_or_default().to_owned()
}

fn account(from: &Value) -> i32 {
    from.as_str().map_or(0, |name| {
        AccountName::from_str_name(name).expect("an account").into()
    })
}

/// The day a text names; each has one way to be written.
fn asked(text: &str) -> Result<NaiveDate, Refusal> {
    let found: NaiveDate = text.parse().map_err(|_| "BAD_DAY")?;
    if found.to_string() == text {
        Ok(found)
    } else {
        Err("BAD_DAY")
    }
}

/// The request id, the amount and the reference: rules 4, 19 and 39.
fn check_id(id: &str) -> Result<(), Refusal> {
    match id.chars().count() {
        1..=64 => Ok(()),
        _ => Err("BAD_REQUEST_ID"),
    }
}

fn check_amount(cents: i64, reference: &str) -> Result<(), Refusal> {
    if !(1..=MOST).contains(&cents) {
        return Err("BAD_AMOUNT");
    }
    if reference.chars().count() > 140 {
        return Err("BAD_TEXT");
    }
    Ok(())
}

impl Model {
    /// Does the history in the data again, as the bank should when it loads.
    pub fn new(start: &Value) -> Self {
        let time = |from: &Value| utc(text(from).parse().expect("a time in Berlin"));
        let history = start["history"].as_array().expect("a history");
        let holidays = start["holidays"].as_array().expect("the holidays");
        let mut model = Self {
            now: history
                .first()
                .map_or(time(&start["now"]["local"]), |one| time(&one["at"])),
            holidays: holidays.iter().map(|one| day(&text(one))).collect(),
            ibans: [
                text(&start["ibans"]["current"]),
                text(&start["ibans"]["savings"]),
            ],
            frozen: false,
            payees: Vec::new(),
            closed: BTreeSet::new(),
            payments: Vec::new(),
            cards: Vec::new(),
            orders: Vec::new(),
            entries: Vec::new(),
            made: 0,
            payment_ids: BTreeMap::new(),
            order_ids: BTreeMap::new(),
        };
        for step in history {
            model.forward(time(&step["at"]));
            let (what, with) = step["what"]
                .as_object()
                .and_then(|one| one.iter().next())
                .expect("a step");
            model.replay(what, with);
        }
        model.forward(time(&start["now"]["local"]));
        model
    }

    fn replay(&mut self, what: &str, with: &Value) {
        let cents = with["cents"].as_i64().unwrap_or_default();
        let reference = text(&with["reference"]);
        let done = match what {
            "money_in" => self.receive(
                &text(&with["payer"]),
                &text(&with["iban"]),
                cents,
                &reference,
            ),
            "card_payment" => self
                .charge(&text(&with["shop"]), cents, &reference)
                .map(drop),
            "add_payee" => {
                self.add(&text(&with["name"]), &text(&with["iban"]));
                Ok(())
            }
            "close_account" => {
                self.close(&text(&with["iban"]));
                Ok(())
            }
            "cancel_payment" => self.cancel(&text(&with["id"])).map(drop),
            "create_payment" => {
                let request = CreatePaymentRequest {
                    request_id: String::new(),
                    from_account: account(&with["from_account"]),
                    payee_id: text(&with["payee_id"]),
                    to_account: account(&with["to_account"]),
                    cents,
                    reference,
                    day: text(&with["day"]),
                };
                self.new_payment(&request).map(drop)
            }
            "create_standing_order" => {
                let frequency = Frequency::from_str_name(&text(&with["frequency"]));
                let request = CreateStandingOrderRequest {
                    request_id: String::new(),
                    payee_id: text(&with["payee_id"]),
                    cents,
                    reference,
                    frequency: frequency.expect("a frequency").into(),
                    first_day: text(&with["first_day"]),
                    last_day: text(&with["last_day"]),
                };
                self.new_order(&request).map(drop)
            }
            other => panic!("the model does not know {other}"),
        };
        done.expect("the starting data keeps the rules");
    }

    pub fn today(&self) -> NaiveDate {
        berlin(self.now).date()
    }

    fn place(&mut self) -> usize {
        self.made += 1;
        self.made
    }

    pub fn statement(&self, account: AccountName) -> Vec<Entry> {
        let mine = self.entries.iter().filter(|(of, _)| *of == account);
        mine.map(|(_, entry)| entry.clone()).collect()
    }

    pub fn balance(&self, account: AccountName) -> i64 {
        self.statement(account).iter().map(|one| one.cents).sum()
    }

    pub fn available(&self, account: AccountName) -> i64 {
        let held = self.payments.iter().map(|one| &one.shown);
        let held = held
            .filter(|one| one.status() == PaymentStatus::Pending && one.from_account() == account);
        let mut held: i64 = held.map(|one| one.cents).sum();
        if account == AccountName::Current {
            held += self
                .pending_cards()
                .iter()
                .map(|one| one.cents)
                .sum::<i64>();
        }
        self.balance(account) - held
    }

    pub fn limit_left(&self) -> i64 {
        let today = self
            .payments
            .iter()
            .filter(|one| one.counts_on == Some(self.today()));
        LIMIT - today.map(|one| one.shown.cents).sum::<i64>()
    }

    /// Newest first.
    pub fn pending_cards(&self) -> Vec<CardPayment> {
        let pending = self.cards.iter().rev().filter(|one| one.pending);
        pending.map(|one| one.shown.clone()).collect()
    }

    /// Highest number first.
    pub fn payments(&self) -> Vec<Payment> {
        self.payments
            .iter()
            .rev()
            .map(|one| one.shown.clone())
            .collect()
    }

    pub fn orders(&self) -> Vec<StandingOrder> {
        let shown = |one: &Repeated| StandingOrder {
            next_day: self
                .next_run(one)
                .map_or_else(String::new, |(_, goes)| goes.to_string()),
            ..one.shown.clone()
        };
        self.orders.iter().map(shown).collect()
    }

    /// The day an order falls due next and the day that payment goes out.
    fn next_run(&self, order: &Repeated) -> Option<(NaiveDate, NaiveDate)> {
        let first = day(&order.shown.first_day);
        let due = match order.shown.frequency() {
            Frequency::Weekly => first + Days::new(u64::from(order.runs) * 7),
            _ => months_later(first, order.runs),
        };
        let last = &order.shown.last_day;
        let over = !last.is_empty() && due > day(last);
        let ended = order.shown.cancelled == Some(true) || over;
        (!ended).then(|| (due, working(due, &self.holidays)))
    }

    pub fn forward(&mut self, to: DateTime<Utc>) {
        let six = NaiveTime::from_hms_opt(6, 0, 0).expect("a time");
        let mut morning = self.today();
        while utc(morning.and_time(six)) <= to {
            if utc(morning.and_time(six)) > self.now {
                self.now = utc(morning.and_time(six));
                self.run(morning);
            }
            morning += TimeDelta::days(1);
        }
        self.now = to;
    }

    /// One 06:00, in the order of rule 33.
    fn run(&mut self, today: NaiveDate) {
        let text = today.to_string();
        let payments = self.payments.iter().enumerate().filter(|(_, one)| {
            one.shown.status() == PaymentStatus::Pending && one.shown.settles == text
        });
        let cards = self.cards.iter().enumerate();
        let cards = cards.filter(|(_, one)| one.pending && one.shown.settles == text);
        let mut due: Vec<(usize, Due)> = payments
            .map(|(place, one)| (one.made, Due::Payment(place)))
            .chain(cards.map(|(place, one)| (one.made, Due::Card(place))))
            .collect();
        due.sort_by_key(|(made, _)| *made);
        for (_, one) in due {
            match one {
                Due::Payment(place) => self.settle(place),
                Due::Card(place) => self.settle_card(place),
            }
        }
        for place in 0..self.payments.len() {
            let payment = &self.payments[place].shown;
            if payment.status() == PaymentStatus::Scheduled && payment.goes_out == text {
                self.go_out(place);
            }
        }
        for place in 0..self.orders.len() {
            while let Some((due, goes)) = self.next_run(&self.orders[place]) {
                if goes != today {
                    break;
                }
                self.orders[place].runs += 1;
                let order = self.orders[place].shown.clone();
                let request = CreatePaymentRequest {
                    from_account: AccountName::Current.into(),
                    payee_id: order.payee_id,
                    cents: order.cents,
                    reference: order.reference,
                    ..Default::default()
                };
                let made = self.record(&request, due, today);
                self.payments[made].shown.standing_order_id = order.id;
                self.go_out(made);
            }
        }
    }

    fn write(&mut self, account: AccountName, entry: Entry) {
        let balance_after = Some(self.balance(account) + entry.cents);
        let id = format!("entry_{}", self.entries.len() + 1);
        let day = self.today().to_string();
        self.entries.push((
            account,
            Entry {
                id,
                day,
                balance_after,
                ..entry
            },
        ));
    }

    fn settle(&mut self, place: usize) {
        let payment = self.payments[place].shown.clone();
        let payee = self.payees.iter().find(|one| one.id == payment.payee_id);
        let payee = payee.expect("a payee").clone();
        let shown = &mut self.payments[place].shown;
        if self.closed.contains(&payee.iban) {
            shown.set_status(PaymentStatus::Failed);
            shown.set_failure(Failure::AccountClosed);
            shown.settles = String::new();
            return;
        }
        shown.set_status(PaymentStatus::Settled);
        let entry = Entry {
            name: payee.name,
            iban: payee.iban,
            reference: payment.reference,
            cents: -payment.cents,
            payment_id: payment.id,
            ..Default::default()
        };
        self.write(AccountName::Current, entry);
    }

    fn settle_card(&mut self, place: usize) {
        self.cards[place].pending = false;
        let card = self.cards[place].shown.clone();
        let entry = Entry {
            name: card.name,
            reference: card.reference,
            cents: -card.cents,
            ..Default::default()
        };
        self.write(AccountName::Current, entry);
    }

    fn move_own(&mut self, place: usize) {
        self.payments[place]
            .shown
            .set_status(PaymentStatus::Settled);
        let payment = self.payments[place].shown.clone();
        let (from, to) = (payment.from_account(), payment.to_account());
        for (account, other, cents) in [(from, to, -payment.cents), (to, from, payment.cents)] {
            let (name, iban) = match other {
                AccountName::Savings => ("Savings account", &self.ibans[1]),
                _ => ("Current account", &self.ibans[0]),
            };
            let entry = Entry {
                name: name.to_owned(),
                iban: iban.clone(),
                reference: payment.reference.clone(),
                cents,
                payment_id: payment.id.clone(),
                ..Default::default()
            };
            self.write(account, entry);
        }
    }

    /// Whether the money and the limit let this go now; a lack of money is named first.
    fn allowed(&self, request: &Payment) -> Result<(), Failure> {
        if request.cents > self.available(request.from_account()) {
            return Err(Failure::NoMoney);
        }
        if !request.payee_id.is_empty() && request.cents > self.limit_left() {
            return Err(Failure::OverLimit);
        }
        Ok(())
    }

    fn go_out(&mut self, place: usize) {
        let today = self.today();
        match self.allowed(&self.payments[place].shown) {
            Err(failure) => {
                let payment = &mut self.payments[place].shown;
                payment.set_status(PaymentStatus::Failed);
                payment.set_failure(failure);
                payment.settles = String::new();
            }
            Ok(()) if self.payments[place].shown.payee_id.is_empty() => self.move_own(place),
            Ok(()) => {
                let payment = &mut self.payments[place];
                payment.shown.set_status(PaymentStatus::Pending);
                payment.counts_on = Some(today);
            }
        }
    }

    /// Keeps a scheduled payment, and says where.
    fn record(&mut self, request: &CreatePaymentRequest, day: NaiveDate, goes: NaiveDate) -> usize {
        let settles = if request.payee_id.is_empty() {
            goes
        } else {
            next_working(goes, &self.holidays)
        };
        let shown = Payment {
            id: format!("pay_{}", self.payments.len() + 1),
            status: PaymentStatus::Scheduled.into(),
            failure: Failure::Unspecified.into(),
            from_account: request.from_account,
            payee_id: request.payee_id.clone(),
            to_account: request.to_account,
            cents: request.cents,
            reference: request.reference.clone(),
            day: day.to_string(),
            goes_out: goes.to_string(),
            settles: settles.to_string(),
            standing_order_id: String::new(),
            made_at: written(self.now),
        };
        let made = self.place();
        self.payments.push(Paid {
            shown,
            made,
            counts_on: None,
        });
        self.payments.len() - 1
    }

    pub fn pay(&mut self, request: &CreatePaymentRequest) -> Result<Payment, Refusal> {
        check_id(&request.request_id)?;
        if let Some((first, place)) = self.payment_ids.get(&request.request_id) {
            let same = first == request;
            return same
                .then(|| self.payments[*place].shown.clone())
                .ok_or("REQUEST_ID_USED");
        }
        let place = self.new_payment(request)?;
        let kept = (request.clone(), place);
        self.payment_ids.insert(request.request_id.clone(), kept);
        Ok(self.payments[place].shown.clone())
    }

    fn new_payment(&mut self, request: &CreatePaymentRequest) -> Result<usize, Refusal> {
        let own = matches!(
            (request.from_account(), request.to_account()),
            (AccountName::Current, AccountName::Savings)
                | (AccountName::Savings, AccountName::Current)
        );
        let out = request.from_account() == AccountName::Current && request.to_account == 0;
        if !(if request.payee_id.is_empty() {
            own
        } else {
            out
        }) {
            return Err("BAD_ACCOUNT");
        }
        check_amount(request.cents, &request.reference)?;
        let today = self.today();
        let day = if request.day.is_empty() {
            today
        } else {
            asked(&request.day)?
        };
        if day < today || day > today + Days::new(365) {
            return Err("BAD_DAY");
        }
        self.known(&request.payee_id)?;
        if day > today {
            return Ok(self.record(request, day, working(day, &self.holidays)));
        }
        let wanted = Payment {
            from_account: request.from_account,
            payee_id: request.payee_id.clone(),
            cents: request.cents,
            ..Default::default()
        };
        self.allowed(&wanted)
            .map_err(|failure| failure.as_str_name())?;
        let place = self.record(request, today, today);
        self.go_out(place);
        Ok(place)
    }

    /// No payee at all is fine here; a move between the accounts has none.
    fn known(&self, payee: &str) -> Result<(), Refusal> {
        let known = payee.is_empty() || self.payees.iter().any(|one| one.id == payee);
        known.then_some(()).ok_or("NO_PAYEE")
    }

    pub fn cancel(&mut self, id: &str) -> Result<Payment, Refusal> {
        let mut payments = self.payments.iter_mut();
        let payment = payments
            .find(|one| one.shown.id == id)
            .ok_or("NO_PAYMENT")?;
        let open = [PaymentStatus::Scheduled, PaymentStatus::Pending];
        if !open.contains(&payment.shown.status()) {
            return Err("TOO_LATE");
        }
        payment.counts_on = None;
        payment.shown.set_status(PaymentStatus::Cancelled);
        payment.shown.settles = String::new();
        Ok(payment.shown.clone())
    }

    pub fn order(
        &mut self,
        request: &CreateStandingOrderRequest,
    ) -> Result<StandingOrder, Refusal> {
        check_id(&request.request_id)?;
        if let Some((first, place)) = self.order_ids.get(&request.request_id) {
            let same = first == request;
            return same
                .then(|| self.orders().swap_remove(*place))
                .ok_or("REQUEST_ID_USED");
        }
        let place = self.new_order(request)?;
        self.order_ids
            .insert(request.request_id.clone(), (request.clone(), place));
        Ok(self.orders().swap_remove(place))
    }

    fn new_order(&mut self, request: &CreateStandingOrderRequest) -> Result<usize, Refusal> {
        check_amount(request.cents, &request.reference)?;
        if request.frequency() == Frequency::Unspecified {
            return Err("BAD_FREQUENCY");
        }
        let (first, today) = (asked(&request.first_day)?, self.today());
        if first <= today || first > today + Days::new(365) {
            return Err("BAD_DAY");
        }
        if !request.last_day.is_empty() && asked(&request.last_day)? < first {
            return Err("BAD_DAY");
        }
        self.known(&request.payee_id)?;
        let shown = StandingOrder {
            id: format!("order_{}", self.orders.len() + 1),
            payee_id: request.payee_id.clone(),
            cents: request.cents,
            reference: request.reference.clone(),
            frequency: request.frequency,
            first_day: request.first_day.clone(),
            last_day: request.last_day.clone(),
            next_day: String::new(),
            cancelled: Some(false),
        };
        self.orders.push(Repeated { shown, runs: 0 });
        Ok(self.orders.len() - 1)
    }

    pub fn cancel_order(&mut self, id: &str) -> Result<StandingOrder, Refusal> {
        let place = self
            .orders
            .iter()
            .position(|one| one.shown.id == id)
            .ok_or("NO_ORDER")?;
        self.next_run(&self.orders[place]).ok_or("TOO_LATE")?;
        self.orders[place].shown.cancelled = Some(true);
        Ok(self.orders[place].shown.clone())
    }

    /// A payee whose name and IBAN are known to be good.
    pub fn add(&mut self, name: &str, iban: &str) {
        let id = format!("payee_{}", self.payees.len() + 1);
        let (name, iban) = (name.to_owned(), iban.to_owned());
        self.payees.push(Payee { id, name, iban });
    }

    pub fn close(&mut self, iban: &str) {
        self.closed.insert(iban.to_owned());
    }

    pub fn receive(
        &mut self,
        payer: &str,
        iban: &str,
        cents: i64,
        reference: &str,
    ) -> Result<(), Refusal> {
        check_amount(cents, reference)?;
        let entry = Entry {
            name: payer.to_owned(),
            iban: iban.to_owned(),
            reference: reference.to_owned(),
            cents,
            ..Default::default()
        };
        self.write(AccountName::Current, entry);
        Ok(())
    }

    /// Whether the card was charged; a declined payment leaves nothing the customer sees.
    pub fn charge(&mut self, shop: &str, cents: i64, reference: &str) -> Result<bool, Refusal> {
        check_amount(cents, reference)?;
        let fine = !self.frozen && cents <= self.available(AccountName::Current);
        let today = self.today();
        let second = next_working(next_working(today, &self.holidays), &self.holidays);
        let shown = CardPayment {
            id: String::new(),
            name: shop.to_owned(),
            reference: reference.to_owned(),
            cents,
            day: today.to_string(),
            settles: second.to_string(),
        };
        let made = self.place();
        self.cards.push(Charged {
            shown,
            made,
            pending: fine,
        });
        Ok(fine)
    }
}
