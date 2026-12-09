//! Thousands of random actions on the bank, through its ports, and on the model in `model.rs`.

use std::fmt::Debug;

use bank::contract::{
    AccountName, CardPayment, CreatePaymentRequest, CreateStandingOrderRequest, GetStatementRequest,
};
use chrono::{DateTime, Days, TimeDelta, Utc};
use proptest::prelude::*;
use proptest::test_runner::{RngAlgorithm, TestRng, TestRunner};
use serde_json::json;
use tokio::runtime::Runtime;
use tonic::Code;

use crate::calendar::written;
use crate::common::small;
use crate::customer::{Answer, Customer};
use crate::model::{Model, Refusal};
use AccountName::{Current, Savings};

const WORK: &str = "DE00200000000000000001";

/// One thing done to both banks; days are counted from the model's today.
#[derive(Clone, Debug)]
enum Act {
    Pay(CreatePaymentRequest, Option<i64>),
    Order(CreateStandingOrderRequest, i64, Option<i64>),
    Cancel(u32),
    CancelOrder(u32),
    Add(u32),
    Freeze(bool),
    Charge(i64),
    Receive(i64),
    Close(u32),
    Wait(i64),
}

fn cents() -> impl Strategy<Value = i64> {
    prop_oneof![
        8 => 1..60_000_i64,
        3 => 60_000..210_000_i64,
        1 => prop_oneof![Just(0), Just(-5), Just(1_000_000_000), Just(1_000_000_001)],
    ]
}

fn payee() -> impl Strategy<Value = String> {
    (1..=4_u32).prop_map(|number| format!("payee_{number}"))
}

fn payment() -> impl Strategy<Value = Act> {
    let way = prop_oneof![
        6 => payee().prop_map(|payee| (1, payee, 0)),
        2 => Just((1, String::new(), 2)),
        2 => Just((2, String::new(), 1)),
        1 => (0..=3, payee(), 0..=3).prop_map(|(from, payee, to)| (from, payee, to)),
    ];
    let day = prop_oneof![
        4 => Just(None),
        6 => (0..9_i64).prop_map(Some),
        1 => prop_oneof![Just(-1), Just(365), Just(366)].prop_map(Some),
    ];
    (way, cents(), 0..40_u32, day).prop_map(|((from, payee_id, to), cents, id, day)| {
        let request = CreatePaymentRequest {
            request_id: format!("{id}"),
            from_account: from,
            payee_id,
            to_account: to,
            cents,
            ..Default::default()
        };
        Act::Pay(request, day)
    })
}

fn order() -> impl Strategy<Value = Act> {
    let last = prop_oneof![Just(None), (-1..90_i64).prop_map(Some)];
    (payee(), cents(), 0..15_u32, 1..=2, 0..40_i64, last).prop_map(
        |(payee_id, cents, id, frequency, first, last)| {
            let request = CreateStandingOrderRequest {
                request_id: format!("{id}"),
                payee_id,
                cents,
                frequency,
                ..Default::default()
            };
            Act::Order(request, first, last)
        },
    )
}

/// Minutes to wait: often to a moment near 06:00 or midnight, now and then for weeks.
fn wait() -> impl Strategy<Value = Act> {
    prop_oneof![
        4 => 0..2_000_i64,
        4 => (0..4_i64, prop_oneof![Just(-1_i64), Just(0), Just(1)])
            .prop_map(|(days, off)| (days * 24 + 21) * 60 + off),
        1 => 0..60_000_i64,
    ]
    .prop_map(|minutes| Act::Wait(minutes.max(0)))
}

fn act() -> impl Strategy<Value = Act> {
    prop_oneof![
        8 => payment(),
        3 => order(),
        2 => (0..16_u32).prop_map(Act::Cancel),
        1 => (0..5_u32).prop_map(Act::CancelOrder),
        1 => (3..=4_u32).prop_map(Act::Add),
        1 => any::<bool>().prop_map(Act::Freeze),
        4 => cents().prop_map(Act::Charge),
        3 => cents().prop_map(Act::Receive),
        1 => (1..=4_u32).prop_map(Act::Close),
        7 => wait(),
    ]
}

fn kind(code: &str) -> Code {
    match code {
        "NO_PAYEE" | "NO_PAYMENT" | "NO_ORDER" => Code::NotFound,
        "PAYEE_EXISTS" | "REQUEST_ID_USED" => Code::AlreadyExists,
        "NO_MONEY" | "OVER_LIMIT" | "TOO_LATE" => Code::FailedPrecondition,
        _ => Code::InvalidArgument,
    }
}

fn agree<T: Debug + PartialEq>(real: Answer<T>, model: Result<T, Refusal>) {
    assert_eq!(real, model.map_err(|code| (kind(code), code.to_owned())));
}

fn iban(payee: u32) -> String {
    format!("DE0030000000000000000{payee}")
}

async fn act_on(me: &mut Customer, model: &mut Model, act: &Act) {
    let today = model.today();
    let day = |ahead: i64| (today + TimeDelta::days(ahead)).to_string();
    match act {
        Act::Pay(request, ahead) => {
            let mut request = request.clone();
            request.day = ahead.map_or_else(String::new, day);
            // Rules 19 and 38 disagree on a known id with a number the enums do not have.
            if request.from_account == 3 || request.to_account == 3 {
                request.request_id = "never used".to_owned();
            }
            agree(me.send(request.clone()).await, model.pay(&request));
        }
        Act::Order(request, first, last) => {
            let mut request = request.clone();
            request.first_day = day(*first);
            request.last_day = last.map_or_else(String::new, |more| day(first + more));
            agree(me.send_order(request.clone()).await, model.order(&request));
        }
        Act::Cancel(number) => {
            let id = format!("pay_{number}");
            agree(me.cancel(&id).await, model.cancel(&id));
        }
        Act::CancelOrder(number) => {
            let id = format!("order_{number}");
            agree(me.cancel_order(&id).await, model.cancel_order(&id));
        }
        Act::Add(number) => {
            let iban = iban(*number);
            let answer = me.add("Somebody", &iban).await;
            if model.payees.iter().any(|one| one.iban == iban) {
                agree(answer, Err("PAYEE_EXISTS"));
            } else {
                model.add("Somebody", &iban);
                agree(answer, Ok(model.payees[model.payees.len() - 1].clone()));
            }
        }
        Act::Freeze(frozen) => {
            model.frozen = *frozen;
            assert_eq!(me.freeze(*frozen).await.frozen, Some(*frozen));
        }
        Act::Charge(cents) => match model.charge("Shop", *cents, "") {
            Ok(fine) => {
                let status = if fine { "PENDING" } else { "DECLINED" };
                assert_eq!(me.charge(*cents, "Shop").await["status"], status);
            }
            Err(code) => outside_refuses(me, "card_payment", *cents, code).await,
        },
        Act::Receive(cents) => match model.receive("Work", WORK, *cents, "") {
            Ok(()) => drop(me.receive(*cents).await),
            Err(code) => outside_refuses(me, "money_in", *cents, code).await,
        },
        Act::Close(number) => {
            model.close(&iban(*number));
            me.close(&iban(*number)).await;
        }
        Act::Wait(minutes) => {
            let to: DateTime<Utc> = model.now + TimeDelta::minutes(*minutes);
            model.forward(to);
            me.app.forward(&written(to)).await;
        }
    }
}

async fn outside_refuses(me: &Customer, name: &str, cents: i64, code: &str) {
    let body = if name == "money_in" {
        json!({"name": name, "cents": cents, "payer": "Work", "iban": WORK})
    } else {
        json!({"name": name, "cents": cents, "shop": "Shop"})
    };
    let (_, found) = me
        .turned_down(axum::http::Method::POST, "/happen", &body)
        .await;
    assert_eq!(found, code);
}

/// Everything the customer can see is the same in both banks, and what must always hold does.
pub async fn same(me: &mut Customer, model: &Model) {
    let seen = me.accounts().await;
    assert_eq!(seen.today, model.today().to_string());
    assert_eq!(seen.limit_left, Some(model.limit_left()));
    assert!(seen.limit_left >= Some(0));
    assert_eq!(seen.card.and_then(|card| card.frozen), Some(model.frozen));
    for (shown, account) in seen.accounts.iter().zip([Current, Savings]) {
        assert_eq!(shown.name(), account);
        assert_eq!(shown.balance, Some(model.balance(account)));
        assert_eq!(shown.available, Some(model.available(account)));
        assert!(shown.available >= Some(0));
        assert_eq!(
            statement(me, model, account).await,
            model.statement(account)
        );
    }
    let (mut payments, mut page) = (Vec::new(), 1);
    loop {
        let reply = me.payments(0, page).await.expect("a page");
        if page == 1 {
            let unnamed = |one: CardPayment| CardPayment {
                id: String::new(),
                ..one
            };
            let cards: Vec<_> = reply.card_payments.into_iter().map(unnamed).collect();
            assert_eq!(cards, model.pending_cards());
        }
        payments.extend(reply.payments);
        page += 1;
        if reply.more != Some(true) {
            break;
        }
    }
    assert_eq!(payments, model.payments());
    assert_eq!(me.orders().await, model.orders());
    assert_eq!(me.payees("").await, model.payees);
}

/// The whole statement since the account was opened, a year at a time.
async fn statement(
    me: &mut Customer,
    model: &Model,
    account: AccountName,
) -> Vec<bank::contract::Entry> {
    let mut from = "2026-09-01".parse::<chrono::NaiveDate>().expect("a day");
    let mut entries = Vec::new();
    while from <= model.today() {
        let request = GetStatementRequest {
            account: account.into(),
            from_day: from.to_string(),
            to_day: (from + Days::new(366)).to_string(),
            contains: String::new(),
        };
        entries.extend(me.statement(request).await.expect("a statement"));
        from += TimeDelta::days(367);
    }
    entries
}

/// The same seed each time; `PROPTEST_CASES` sets how many lists of actions are tried.
#[test]
fn the_bank_does_what_the_model_does() {
    let runtime = Runtime::new().expect("a runtime");
    let me = runtime.block_on(Customer::new());
    let me = std::cell::RefCell::new(me);
    let config = ProptestConfig {
        failure_persistence: None,
        max_shrink_iters: 2_000,
        ..ProptestConfig::default()
    };
    let seed = TestRng::deterministic_rng(RngAlgorithm::ChaCha);
    let mut runner = TestRunner::new_with_rng(config, seed);
    let acts = prop::collection::vec(act(), 1..50);
    let outcome = runner.run(&acts, |acts| {
        let mut me = me.borrow_mut();
        runtime.block_on(async {
            me.app.reset(&small()).await;
            let mut model = Model::new(&small());
            for one in &acts {
                act_on(&mut me, &mut model, one).await;
                same(&mut me, &model).await;
            }
        });
        Ok(())
    });
    if let Err(fault) = outcome {
        panic!("{fault}");
    }
}

/// The same actions, twice from the same start: every record is the same.
#[test]
fn the_same_actions_give_the_same_data() {
    let mut runner = TestRunner::new_with_rng(
        ProptestConfig {
            failure_persistence: None,
            ..ProptestConfig::with_cases(20)
        },
        TestRng::deterministic_rng(RngAlgorithm::ChaCha),
    );
    let runtime = Runtime::new().expect("a runtime");
    let acts = prop::collection::vec(act(), 50..100);
    let outcome = runner.run(&acts, |acts| {
        let play = || async {
            let mut me = Customer::new().await;
            let mut model = Model::new(&small());
            for one in &acts {
                act_on(&mut me, &mut model, one).await;
            }
            me.app.changes().await
        };
        assert_eq!(runtime.block_on(play()), runtime.block_on(play()));
        Ok(())
    });
    if let Err(fault) = outcome {
        panic!("{fault}");
    }
}
