//! Random actions: what must always hold, and that one long step equals many short ones.

use std::collections::BTreeMap;

use bank::book::{Book, DAILY_LIMIT};
use bank::days::parsed;
use bank::records::{
    AccountName, CardStatus, CloseAccount, Entry, Failure, Frequency, MoneyIn, NewCardPayment,
    NewPayment, NewStandingOrder, PaymentStatus, Target,
};
use chrono::{DateTime, Days, TimeDelta, Utc};
use proptest::prelude::*;

use crate::common::{data, small};

/// The longest wait in hours; a step of the same size takes any wait in one.
const LONGEST: i64 = 400;

#[derive(Clone, Debug)]
enum Act {
    Pay {
        payee: u8,
        cents: i64,
        ahead: u64,
    },
    Move {
        from: AccountName,
        cents: i64,
        ahead: u64,
    },
    Cancel(usize),
    Order {
        payee: u8,
        cents: i64,
        weekly: bool,
        ahead: u64,
        lasts: u64,
    },
    CancelOrder(usize),
    Freeze(bool),
    Card(i64),
    Income(i64),
    Close(u8),
    Wait(i64),
}

fn act() -> impl Strategy<Value = Act> {
    let from = prop_oneof![Just(AccountName::Current), Just(AccountName::Savings)];
    let cents = 1..120_000_i64;
    prop_oneof![
        4 => (1..=3_u8, cents.clone(), 0..9_u64)
            .prop_map(|(payee, cents, ahead)| Act::Pay { payee, cents, ahead }),
        2 => (from, cents.clone(), 0..9_u64)
            .prop_map(|(from, cents, ahead)| Act::Move { from, cents, ahead }),
        1 => (0..12_usize).prop_map(Act::Cancel),
        2 => (1..=2_u8, cents.clone(), any::<bool>(), 1..40_u64, 0..90_u64).prop_map(
            |(payee, cents, weekly, ahead, lasts)| Act::Order { payee, cents, weekly, ahead, lasts }
        ),
        1 => (0..4_usize).prop_map(Act::CancelOrder),
        1 => any::<bool>().prop_map(Act::Freeze),
        3 => cents.clone().prop_map(Act::Card),
        2 => cents.prop_map(Act::Income),
        1 => (1..=2_u8).prop_map(Act::Close),
        5 => (1..LONGEST).prop_map(Act::Wait),
    ]
}

/// Does the act; a refused one must leave the book as it was.
fn act_on(book: &mut Book, act: &Act, hours: i64) {
    let before = book.clone();
    let day = |ahead: u64| (book.today() + Days::new(ahead)).to_string();
    let done = match act {
        Act::Pay {
            payee,
            cents,
            ahead,
        } => {
            let new = NewPayment {
                from_account: Some(AccountName::Current),
                payee_id: format!("payee_{payee}"),
                to_account: None,
                cents: *cents,
                reference: String::new(),
                day: day(*ahead),
            };
            book.pay(&new).map(drop)
        }
        Act::Move { from, cents, ahead } => {
            let to = match from {
                AccountName::Current => AccountName::Savings,
                AccountName::Savings => AccountName::Current,
            };
            let new = NewPayment {
                from_account: Some(*from),
                payee_id: String::new(),
                to_account: Some(to),
                cents: *cents,
                reference: String::new(),
                day: day(*ahead),
            };
            book.pay(&new).map(drop)
        }
        Act::Cancel(place) => book.cancel_payment(&format!("pay_{place}")).map(drop),
        Act::Order {
            payee,
            cents,
            weekly,
            ahead,
            lasts,
        } => {
            let new = NewStandingOrder {
                payee_id: format!("payee_{payee}"),
                cents: *cents,
                reference: String::new(),
                frequency: Some(if *weekly {
                    Frequency::Weekly
                } else {
                    Frequency::Monthly
                }),
                first_day: day(*ahead),
                last_day: day(ahead + lasts),
            };
            book.order(&new).map(drop)
        }
        Act::CancelOrder(place) => book.cancel_order(&format!("order_{place}")).map(drop),
        Act::Freeze(frozen) => {
            book.freeze_card(*frozen);
            Ok(())
        }
        Act::Card(cents) => {
            let shop = "Shop".to_owned();
            let new = NewCardPayment {
                shop,
                cents: *cents,
                reference: String::new(),
            };
            book.charge_card(&new).map(drop)
        }
        Act::Income(cents) => {
            let new = MoneyIn {
                payer: "Work".to_owned(),
                iban: "DE00200000000000000001".to_owned(),
                cents: *cents,
                reference: String::new(),
            };
            book.receive(&new).map(drop)
        }
        Act::Close(payee) => {
            let iban = format!("DE0030000000000000000{payee}");
            book.close_account(&CloseAccount { iban }).map(drop)
        }
        Act::Wait(wait) => stepped(book, *wait, hours),
    };
    if done.is_err() {
        assert_eq!(*book, before);
    }
}

/// Moves the time on by `wait` hours, `hours` at a time.
fn stepped(book: &mut Book, wait: i64, hours: i64) -> Result<(), bank::refused::Refused> {
    let end = book.now + TimeDelta::hours(wait);
    while book.now < end {
        book.forward((book.now + TimeDelta::hours(hours)).min(end))?;
    }
    Ok(())
}

fn check(book: &Book) {
    for account in [AccountName::Current, AccountName::Savings] {
        assert!(book.available(account) >= 0);
        let mut sum = 0;
        for entry in book.entries.iter().filter(|one| one.account == account) {
            sum += entry.cents;
            assert_eq!(entry.balance_after, sum);
        }
        assert_eq!(book.balance(account), sum);
    }
    let mut counted = BTreeMap::new();
    for payment in &book.payments {
        let mine = |one: &&Entry| one.payment_id.as_ref() == Some(&payment.id);
        let moved: Vec<i64> = book
            .entries
            .iter()
            .filter(mine)
            .map(|one| one.cents)
            .collect();
        let expected = match (&payment.target, payment.status) {
            (Target::PayeeId(_), PaymentStatus::Settled) => vec![-payment.cents],
            (Target::ToAccount(_), PaymentStatus::Settled) => vec![-payment.cents, payment.cents],
            _ => vec![],
        };
        assert_eq!(moved, expected);
        let sent = matches!(
            payment.status,
            PaymentStatus::Pending | PaymentStatus::Settled
        ) || payment.failure == Some(Failure::AccountClosed);
        if sent && matches!(payment.target, Target::PayeeId(_)) {
            *counted.entry(payment.goes_out).or_insert(0) += payment.cents;
        }
    }
    assert!(counted.values().all(|cents| *cents <= DAILY_LIMIT));
    assert!(book.payments.iter().all(|one| {
        one.status != PaymentStatus::Pending || one.settles.is_some_and(|day| day >= book.today())
    }));
}

proptest! {
    #![proptest_config(ProptestConfig { failure_persistence: None, ..ProptestConfig::default() })]

    #[test]
    fn what_must_hold_holds_however_the_time_is_moved(
        acts in prop::collection::vec(act(), 1..60),
        hours in 1..30_i64,
    ) {
        let mut long = data(small()).book().expect("a book");
        let mut short = long.clone();
        for one in &acts {
            act_on(&mut long, one, LONGEST);
            act_on(&mut short, one, hours);
            check(&long);
            prop_assert_eq!(&long, &short);
        }
    }
}

fn at(text: &str) -> DateTime<Utc> {
    text.parse().expect("a time")
}

fn to_payee(payee: &str, cents: i64, day: &str) -> NewPayment {
    NewPayment {
        from_account: Some(AccountName::Current),
        payee_id: payee.to_owned(),
        to_account: None,
        cents,
        reference: String::new(),
        day: day.to_owned(),
    }
}

/// Rule 33, across the holidays and the clock change: all of it falls on Tuesday 30 March.
#[test]
fn one_morning_settles_then_sends_then_runs_the_orders() {
    let mut book = data(small()).book().expect("a book");
    let order = NewStandingOrder {
        payee_id: "payee_2".to_owned(),
        cents: 40_000,
        reference: String::new(),
        frequency: Some(Frequency::Weekly),
        first_day: "2027-03-28".to_owned(),
        last_day: "2027-03-28".to_owned(),
    };
    book.order(&order).expect("an order");
    book.pay(&to_payee("payee_2", 30_000, "2027-03-27"))
        .expect("a later payment");
    book.forward(at("2027-03-24T11:00:00Z")).expect("later");
    let shop = "Shop".to_owned();
    book.charge_card(&NewCardPayment {
        shop,
        cents: 10_000,
        reference: String::new(),
    })
    .expect("a card payment");
    book.forward(at("2027-03-25T11:00:00Z")).expect("later");
    book.pay(&to_payee("payee_1", 35_000, ""))
        .expect("a payment");
    let iban = "DE00300000000000000001".to_owned();
    book.close_account(&CloseAccount { iban }).expect("closed");

    book.forward(at("2027-03-30T03:59:59Z")).expect("later");
    assert_eq!(book.card_payments[0].status, CardStatus::Pending);
    assert_eq!(book.next_day(&book.orders[0]), parsed("2027-03-30"));
    book.forward(at("2027-03-30T04:00:00Z")).expect("later");
    assert_eq!(book.card_payments[0].status, CardStatus::Settled);
    let seen: Vec<_> = book.payments[1..]
        .iter()
        .map(|one| (one.status, one.failure))
        .collect();
    let expected = [
        (PaymentStatus::Pending, None),
        (PaymentStatus::Failed, Some(Failure::AccountClosed)),
        (PaymentStatus::Pending, None),
    ];
    assert_eq!(seen, expected);
    assert_eq!(book.available(AccountName::Current), 20_000);
    assert_eq!(book.next_day(&book.orders[0]), None);
}
