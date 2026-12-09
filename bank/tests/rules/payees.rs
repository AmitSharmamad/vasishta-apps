//! Payees: rules 22 to 24.

use bank::contract::Payee;
use tonic::Code;

use crate::customer::{invalid, refused, to_payee, Customer};

const GOOD: &str = "GB00ABCD1234567890";

#[tokio::test]
async fn rules_22_and_39_a_name_is_1_to_70_characters_without_the_spaces_around() {
    let mut me = Customer::new().await;
    for name in [
        String::new(),
        "   ".to_owned(),
        "a".repeat(71),
        "ü".repeat(71),
    ] {
        assert_eq!(me.add(&name, GOOD).await, invalid("BAD_TEXT"), "{name}");
    }
    let names = [
        ("x".to_owned(), "x".to_owned()),
        (format!("  {}  ", "a".repeat(70)), "a".repeat(70)),
        ("漢".repeat(70), "漢".repeat(70)),
        (" Two  Words ".to_owned(), "Two  Words".to_owned()),
    ];
    for (place, (given, kept)) in names.into_iter().enumerate() {
        let made = me.add(&given, &format!("GB00ABCD12345678{place}")).await;
        assert_eq!(made.expect("a payee").name, kept);
    }
}

#[tokio::test]
async fn rule_22_an_iban_is_kept_without_spaces_and_in_capitals() {
    let mut me = Customer::new().await;
    let made = me.add("Cleo", " gb00 abcd 1234 5678 90 ").await;
    let expected = Payee {
        id: "payee_3".to_owned(),
        name: "Cleo".to_owned(),
        iban: GOOD.to_owned(),
    };
    assert_eq!(made, Ok(expected.clone()));
    assert_eq!(me.payees("").await[2], expected);
}

#[tokio::test]
async fn rule_22_an_iban_is_15_to_34_long_and_a_german_one_22() {
    let mut me = Customer::new().await;
    let long = |start: &str, rest: usize| format!("{start}{}", "1".repeat(rest));
    let wrong = [
        String::new(),
        long("GB00", 10),
        long("GB00", 31),
        long("DE00", 17),
        long("DE00", 19),
        long("de00", 17),
        long("G100", 18),
        long("1B00", 18),
        long("GBA0", 18),
        long("GB0A", 18),
        "GB00-1234-1234-1234".to_owned(),
        "GB00123412341234.".to_owned(),
    ];
    for iban in wrong {
        assert_eq!(me.add("Cleo", &iban).await, invalid("BAD_IBAN"), "{iban}");
    }
    for iban in [
        long("GB00", 11),
        long("GB00", 30),
        long("DE99", 18),
        long("FR00ABC", 20),
    ] {
        me.add("Cleo", &iban).await.expect("a payee");
    }
}

#[tokio::test]
async fn rule_23_an_iban_is_added_once_however_it_is_written() {
    let mut me = Customer::new().await;
    let exists = refused(Code::AlreadyExists, "PAYEE_EXISTS");
    for iban in ["DE00300000000000000001", "de00 3000 0000 0000 0000 01"] {
        assert_eq!(me.add("Other", iban).await, exists);
    }
    assert_eq!(me.payees("").await.len(), 2);
}

#[tokio::test]
async fn rule_23_the_users_own_accounts_cannot_be_added() {
    let mut me = Customer::new().await;
    for iban in ["DE00100000000000000001", "de00 1000 0000 0000 0000 02"] {
        assert_eq!(me.add("Me", iban).await, invalid("BAD_IBAN"));
    }
}

#[tokio::test]
async fn rules_23_and_24_a_name_can_be_used_twice_and_is_not_checked() {
    let mut me = Customer::new().await;
    assert_eq!(me.add("Ann", GOOD).await.expect("a payee").id, "payee_3");
    let found: Vec<_> = me
        .payees("Ann")
        .await
        .into_iter()
        .map(|one| one.id)
        .collect();
    assert_eq!(found, ["payee_1", "payee_3"]);
    assert_eq!(me.payees("Zoe").await, []);
}

#[tokio::test]
async fn a_new_payee_can_be_paid_at_once() {
    let mut me = Customer::new().await;
    let cleo = me.add("Cleo", GOOD).await.expect("a payee");
    me.pay(to_payee(&cleo.id, 100)).await;
    me.at("2027-03-23T06:00:00").await;
    let entries = me.entries(bank::contract::AccountName::Current).await;
    assert_eq!(
        (entries[0].name.as_str(), entries[0].iban.as_str()),
        ("Cleo", GOOD)
    );
}

#[tokio::test]
async fn rule_37_contains_ignores_capitals() {
    let mut me = Customer::new().await;
    for contains in ["ann", "ANN", "nN"] {
        let found = me.payees(contains).await;
        assert_eq!(found.len(), 1, "{contains}");
        assert_eq!(found[0].name, "Ann");
    }
}
