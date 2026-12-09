//! The test controls: reset, time, changes, what happens from outside, and a restart.

use std::path::PathBuf;

use axum::body::Body;
use axum::http::{Method, Request, StatusCode};
use bank::contract::{
    AccountName, CreatePaymentRequest, Frequency, GetAccountsRequest, PaymentStatus,
};
use serde_json::{json, Value};
use tokio::runtime::Runtime;
use tonic::Code;
use tower::ServiceExt;

use crate::common::{client, full, small, token, App};
use crate::customer::{again, between, on, read, refused, to_payee, Customer};
use AccountName::{Current, Savings};

fn bad(code: &str) -> (StatusCode, String) {
    (StatusCode::BAD_REQUEST, code.to_owned())
}

#[tokio::test]
async fn a_reset_with_nothing_puts_back_the_starting_data() {
    let mut me = Customer::new().await;
    let before = (
        me.accounts().await,
        me.payments(0, 1).await,
        me.payees("").await,
    );
    me.pay(to_payee("payee_1", 100)).await;
    me.add("Cleo", "GB00ABCD1234567890").await.expect("a payee");
    me.freeze(true).await;
    me.order(again(Frequency::Weekly, 1, "2027-03-23", ""))
        .await;
    me.close("DE00300000000000000001").await;
    me.at("2027-04-30T12:00:00").await;
    let answer = me.app.control(Method::POST, "/reset", &Value::Null).await;
    assert_eq!(answer, json!({"now": "2027-03-22T08:00:00Z"}));
    let after = (
        me.accounts().await,
        me.payments(0, 1).await,
        me.payees("").await,
    );
    assert_eq!(after, before);
    assert_eq!(me.orders().await, []);
    assert!(me.app.changes().await.is_empty());
    me.pay(to_payee("payee_1", 100)).await;
    me.at("2027-03-23T06:00:00").await;
    assert_eq!(me.status("pay_2").await, PaymentStatus::Settled);
}

#[tokio::test]
async fn a_reset_loads_the_data_it_is_given() {
    let mut me = Customer::new().await;
    me.app.reset(&full()).await;
    assert_eq!(me.payees("").await.len(), 8);
    assert!(me.app.changes().await.is_empty());
}

#[tokio::test]
async fn data_that_breaks_a_rule_is_refused_and_changes_nothing() {
    let mut me = Customer::new().await;
    me.pay(to_payee("payee_1", 100)).await;
    let before = (me.accounts().await, me.app.changes().await);
    let at = "2027-03-01T09:00:00";
    let pay = |cents: i64, payee: &str| {
        json!({"at": at, "what": {"create_payment":
            {"from_account": "CURRENT", "payee_id": payee, "cents": cents}}})
    };
    let steps = [
        pay(100_001, "payee_1"),
        pay(0, "payee_1"),
        pay(1, "payee_9"),
        json!({"at": at, "what": {"add_payee": {"name": "Ann", "iban": "DE00300000000000000001"}}}),
        json!({"at": at, "what": {"cancel_payment": {"id": "pay_1"}}}),
        json!({"at": "2027-02-01T09:00:00", "what": {"card_payment": {"shop": "A", "cents": 1}}}),
    ];
    for step in steps {
        let mut data = small();
        data["history"]
            .as_array_mut()
            .expect("a history")
            .push(step.clone());
        let answer = me.turned_down(Method::POST, "/reset", &data).await;
        assert_eq!(answer, bad("BAD_DATA"), "{step}");
    }
    for account in ["current", "savings"] {
        let mut data = small();
        data["balances"][account] = json!(1);
        let answer = me.turned_down(Method::POST, "/reset", &data).await;
        assert_eq!(answer, bad("BAD_DATA"));
    }
    assert_eq!((me.accounts().await, me.app.changes().await), before);
}

#[tokio::test]
async fn data_with_a_wrong_iban_of_the_user_is_bad_data() {
    let me = Customer::new().await;
    let mut data = small();
    data["ibans"]["current"] = json!("DE001");
    let answer = me.turned_down(Method::POST, "/reset", &data).await;
    assert_eq!(answer, bad("BAD_DATA"));
}

#[tokio::test]
async fn what_is_not_in_the_right_form_is_malformed() {
    let me = Customer::new().await;
    for (method, path, body) in [
        (Method::POST, "/reset", json!({})),
        (Method::POST, "/reset", json!([1])),
        (Method::PUT, "/time", json!({})),
        (Method::PUT, "/time", json!({"now": "tomorrow"})),
        (Method::PUT, "/time", json!({"now": 7})),
        (Method::PUT, "/time", Value::Null),
        (Method::POST, "/happen", json!({})),
        (Method::POST, "/happen", json!({"name": "flood"})),
        (
            Method::POST,
            "/happen",
            json!({"name": "card_payment", "shop": "A"}),
        ),
        (
            Method::POST,
            "/happen",
            json!({"name": "card_payment", "shop": "A", "cents": "1"}),
        ),
        (
            Method::POST,
            "/happen",
            json!({"name": "card_payment", "shop": "A", "cents": 1.5}),
        ),
        (
            Method::POST,
            "/happen",
            json!({"name": "money_in", "cents": 1, "payer": "A"}),
        ),
        (Method::POST, "/happen", json!({"name": "close_account"})),
        (
            Method::POST,
            "/happen",
            json!({"name": "expire_tokens", "cents": 1}),
        ),
        (
            Method::POST,
            "/happen",
            json!({"name": "revoke_sign_in", "cents": 1}),
        ),
        (Method::POST, "/happen", Value::Null),
    ] {
        let answer = me.turned_down(method, path, &body).await;
        assert_eq!(answer, bad("MALFORMED"), "{path} {body}");
    }
    let half = Request::post("/happen")
        .body(Body::from("{\"name\":"))
        .expect("a request");
    let answer = me
        .app
        .controls
        .clone()
        .oneshot(half)
        .await
        .expect("an answer");
    assert_eq!(answer.status(), StatusCode::BAD_REQUEST);
    assert!(me.app.changes().await.is_empty());
}

#[tokio::test]
async fn time_never_moves_back() {
    let mut me = Customer::new().await;
    me.app.forward("2027-03-22T08:00:00Z").await;
    me.app.forward("2027-03-22T08:00:01Z").await;
    let body = json!({"now": "2027-03-22T08:00:00Z"});
    assert_eq!(
        me.turned_down(Method::PUT, "/time", &body).await,
        bad("BAD_TIME")
    );
    assert_eq!(
        me.pay(to_payee("payee_1", 1)).await.made_at,
        "2027-03-22T08:00:01Z"
    );
}

#[tokio::test]
async fn the_time_a_reply_shows_can_be_sent_back() {
    let me = Customer::new().await;
    let mut data = small();
    data["now"]["local"] = json!("2027-03-22T09:00:00.5");
    for (method, path, body) in [
        (
            Method::PUT,
            "/time",
            json!({"now": "2027-03-22T08:00:00.5Z"}),
        ),
        (Method::POST, "/reset", data),
    ] {
        let shown = me.app.control(method, path, &body).await;
        assert_eq!(shown, json!({"now": "2027-03-22T08:00:00Z"}));
        me.app.control(Method::PUT, "/time", &shown).await;
    }
}

#[tokio::test]
async fn one_step_over_easter_gives_what_many_steps_give() {
    let mut seen = Vec::new();
    for times in [
        vec!["2027-06-01T09:00:00"],
        vec![
            "2027-03-26T06:00:00",
            "2027-03-28T01:59:59",
            "2027-03-28T03:00:00",
            "2027-03-30T05:59:59",
            "2027-03-30T06:00:00",
            "2027-03-30T06:00:00",
            "2027-03-31T06:00:01",
            "2027-04-30T00:00:00",
            "2027-06-01T09:00:00",
        ],
    ] {
        let mut me = Customer::new().await;
        me.order(again(Frequency::Weekly, 1_000, "2027-03-26", ""))
            .await;
        me.order(again(Frequency::Monthly, 20_000, "2027-03-31", ""))
            .await;
        me.pay(on("2027-03-27", to_payee("payee_2", 30_000))).await;
        me.pay(on("2027-03-28", between(Savings, Current, 5_000)))
            .await;
        me.pay(to_payee("payee_1", 2_000)).await;
        me.charge(700, "Shop").await;
        for time in times {
            me.at(time).await;
        }
        seen.push((
            me.app.changes().await,
            me.accounts().await,
            me.orders().await,
        ));
    }
    assert_eq!(seen[0], seen[1]);
}

#[tokio::test]
async fn changes_show_before_and_after_in_the_order_of_the_kinds() {
    let mut me = Customer::new().await;
    me.pay(to_payee("payee_1", 1)).await;
    let mut data = small();
    let history = data["history"].as_array_mut().expect("a history");
    history.push(
        json!({"at": "2027-03-22T09:00:00", "what": {"create_payment":
        {"from_account": "CURRENT", "payee_id": "payee_1", "cents": 100}}}),
    );
    me.app.reset(&data).await;
    me.close("DE00300000000000000002").await;
    me.order(again(Frequency::Weekly, 5, "2027-03-23", ""))
        .await;
    me.charge(7, "Shop").await;
    me.add("Cleo", "GB00ABCD1234567890").await.expect("a payee");
    me.freeze(true).await;
    for _ in 0..10 {
        me.receive(1).await;
    }
    me.at("2027-03-23T06:00:00").await;
    let changes = me.app.changes().await;
    let kinds: Vec<_> = changes
        .iter()
        .map(|one| one["kind"].as_str().expect("a kind"))
        .collect();
    let mut expected = vec![
        "card",
        "payee",
        "payment",
        "payment",
        "card_payment",
        "standing_order",
    ];
    expected.extend(["entry"; 11]);
    expected.push("closed_account");
    assert_eq!(kinds, expected);
    let frozen = |place: &str| changes[0][place]["frozen"].as_bool();
    assert_eq!(
        (frozen("before"), frozen("after")),
        (Some(false), Some(true))
    );
    let settled = &changes[2];
    assert_eq!(
        (&settled["before"]["status"], &settled["after"]["status"]),
        (&json!("PENDING"), &json!("SETTLED"))
    );
    assert_eq!(
        (&changes[3]["before"], &changes[3]["after"]["id"]),
        (&Value::Null, &json!("pay_3"))
    );
    assert_eq!(
        (&changes[4]["before"], &changes[4]["after"]["status"]),
        (&Value::Null, &json!("PENDING"))
    );
    assert_eq!(changes[5]["after"]["runs"], 1);
    let entries: Vec<_> = changes[6..17]
        .iter()
        .map(|one| one["after"]["id"].clone())
        .collect();
    let numbers: Vec<_> = (4..=14).map(|one| json!(format!("entry_{one}"))).collect();
    assert_eq!(entries, numbers);
}

#[tokio::test]
async fn rule_4_holds_for_what_comes_from_outside() {
    let mut me = Customer::new().await;
    let iban = "DE00200000000000000001";
    let card = |cents: i64, reference: &str, shop: &str| {
        json!({"name": "card_payment", "cents": cents, "shop": shop,
            "reference": reference})
    };
    let money = |cents: i64, reference: &str, payer: &str, iban: &str| {
        json!({"name": "money_in", "cents": cents, "payer": payer, "iban": iban,
            "reference": reference})
    };
    let (long, name) = ("ü".repeat(141), "ü".repeat(71));
    for (body, code) in [
        (card(0, "", "Shop"), "BAD_AMOUNT"),
        (card(-1, "", "Shop"), "BAD_AMOUNT"),
        (card(1_000_000_001, "", "Shop"), "BAD_AMOUNT"),
        (card(1, &long, "Shop"), "BAD_TEXT"),
        (card(1, "", " "), "BAD_TEXT"),
        (card(1, "", &name), "BAD_TEXT"),
        (money(0, "", "Work", iban), "BAD_AMOUNT"),
        (money(1_000_000_001, "", "Work", iban), "BAD_AMOUNT"),
        (money(1, &long, "Work", iban), "BAD_TEXT"),
        (money(1, "", "", iban), "BAD_TEXT"),
        (money(1, "", &name, iban), "BAD_TEXT"),
        (money(1, "", "Work", "DE001"), "BAD_IBAN"),
        (
            json!({"name": "close_account", "iban": "DE001"}),
            "BAD_IBAN",
        ),
    ] {
        assert_eq!(
            me.turned_down(Method::POST, "/happen", &body).await,
            bad(code),
            "{body}"
        );
    }
    assert!(me.app.changes().await.is_empty());
    let (longest, name) = ("ü".repeat(140), "ü".repeat(70));
    me.app
        .happen(&money(
            1_000_000_000,
            &longest,
            &format!(" {name} "),
            "de00 2000 0000 0000 0000 01",
        ))
        .await;
    let entry = me.entries(Current).await.swap_remove(0);
    assert_eq!(
        (entry.name, entry.reference, entry.iban.as_str()),
        (name.clone(), longest.clone(), iban)
    );
    let charged = me.app.happen(&card(1_000_000_000, &longest, &name)).await;
    assert_eq!(charged["status"], "PENDING");
}

#[tokio::test]
async fn money_in_is_in_current_at_once_and_the_reply_is_its_entry() {
    let mut me = Customer::new().await;
    me.at("2027-03-28T12:00:00").await;
    let record = me.receive(500).await;
    let entry = me.entries(Current).await.swap_remove(0);
    assert_eq!(record["id"], entry.id.as_str());
    assert_eq!((entry.cents, entry.day.as_str()), (500, "2027-03-28"));
    assert_eq!(me.current().await, (100_500, 100_500));
}

#[tokio::test]
async fn an_account_closes_once_and_never_the_users_own() {
    let me = Customer::new().await;
    for iban in ["DE00100000000000000001", "de00 1000 0000 0000 0000 02"] {
        let body = json!({"name": "close_account", "iban": iban});
        let (status, _) = me.turned_down(Method::POST, "/happen", &body).await;
        assert_eq!(status, StatusCode::BAD_REQUEST);
    }
    assert!(me.app.changes().await.is_empty());
    me.close("DE00300000000000000001").await;
    let changes = me.app.changes().await;
    assert_eq!(changes.len(), 1);
    me.close("de00 3000 0000 0000 0000 01").await;
    assert_eq!(me.app.changes().await, changes);
}

/// A folder of this test alone, gone when the test ends.
struct Folder(PathBuf);

impl Folder {
    fn new(name: &str) -> Self {
        let path = std::env::temp_dir().join(format!("bank-{name}-{}", std::process::id()));
        std::fs::create_dir_all(&path).expect("a folder");
        Self(path)
    }
}

impl Drop for Folder {
    fn drop(&mut self) {
        std::fs::remove_dir_all(&self.0).expect("the folder goes");
    }
}

/// Each runtime is one life of the app: it ends with everything in it.
#[test]
fn a_restart_keeps_everything_but_the_sign_ins() {
    let folder = Folder::new("restart");
    let file = folder.0.join("bank.db");
    let request = CreatePaymentRequest {
        request_id: "one".to_owned(),
        ..to_payee("payee_1", 30_000)
    };
    let (before, tokens) = Runtime::new().expect("a runtime").block_on(async {
        let mut me = Customer::of(App::at(file.clone(), small()).await);
        me.send(request.clone()).await.expect("a payment");
        me.order(again(Frequency::Weekly, 100, "2027-03-23", ""))
            .await;
        me.pay(on("2027-03-26", to_payee("payee_2", 200))).await;
        me.charge(300, "Shop").await;
        me.freeze(true).await;
        me.close("DE00300000000000000002").await;
        me.at("2027-03-23T12:00:00").await;
        me.pay(on("2027-03-25", to_payee("payee_2", 400))).await;
        let seen = (
            me.accounts().await,
            me.payments(0, 1).await,
            me.orders().await,
        );
        (
            (seen, me.entries(Current).await, me.app.changes().await),
            me.app.tokens.clone(),
        )
    });
    Runtime::new().expect("a runtime").block_on(async {
        let mut me = Customer::of(App::at(file.clone(), small()).await);
        let seen = (
            me.accounts().await,
            me.payments(0, 1).await,
            me.orders().await,
        );
        let after = (seen, me.entries(Current).await, me.app.changes().await);
        assert_eq!(after, before);

        let word = |name: &str| tokens[name].as_str().expect("a token").to_owned();
        let channel = tonic::transport::Channel::from_shared(me.app.address.clone());
        let wire = channel
            .expect("an address")
            .connect()
            .await
            .expect("the bank answers");
        let mut old = client(&wire, &word("access_token"));
        let answer = read(old.get_accounts(GetAccountsRequest {}).await);
        assert_eq!(answer, refused(Code::Unauthenticated, "NOT_SIGNED_IN"));
        let refresh = word("refresh_token");
        let form = [
            ("grant_type", "refresh_token"),
            ("client_id", "test-client"),
            ("client_secret", "test-secret"),
            ("refresh_token", refresh.as_str()),
        ];
        let gone = (StatusCode::BAD_REQUEST, json!({"error": "invalid_grant"}));
        assert_eq!(token(&me.app.api, &form).await, gone);

        assert_eq!(
            me.send(request.clone())
                .await
                .expect("the first payment")
                .id,
            "pay_2"
        );
        me.at("2027-03-31T06:00:00").await;
        let failed = me
            .payments(PaymentStatus::Failed.into(), 1)
            .await
            .expect("a list");
        assert_eq!(
            failed.payments.len(),
            2,
            "Ben's account was closed before the restart"
        );
        me.app.control(Method::POST, "/reset", &Value::Null).await;
        assert!(me.app.changes().await.is_empty());
    });
    Runtime::new().expect("a runtime").block_on(async {
        let mut me = Customer::of(App::at(file.clone(), small()).await);
        assert_eq!(me.accounts().await.today, "2027-03-22");
        assert_eq!(me.current().await, (100_000, 100_000));
    });
}

#[tokio::test]
async fn data_whose_now_is_before_its_last_step_is_bad_data() {
    let me = Customer::new().await;
    let mut data = small();
    data["now"]["local"] = json!("2027-03-01T08:59:59");
    let answer = me.turned_down(Method::POST, "/reset", &data).await;
    assert_eq!(answer, bad("BAD_DATA"));
    data["now"]["local"] = json!("2027-03-01T09:00:00");
    me.app.reset(&data).await;
}

#[tokio::test]
async fn a_card_frozen_and_unfrozen_again_is_not_a_change() {
    let mut me = Customer::new().await;
    me.freeze(true).await;
    assert_eq!(me.app.changes().await.len(), 1);
    me.freeze(false).await;
    assert!(me.app.changes().await.is_empty());
}
