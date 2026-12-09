//! What the bank keeps, and what it is asked for, whatever the protocol.

use chrono::{DateTime, NaiveDate, Utc};
use serde::{Deserialize, Serialize};

#[derive(Clone, Copy, Debug, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "SCREAMING_SNAKE_CASE")]
pub enum AccountName {
    Current,
    Savings,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "SCREAMING_SNAKE_CASE")]
pub enum PaymentStatus {
    Scheduled,
    Pending,
    Settled,
    Failed,
    Cancelled,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "SCREAMING_SNAKE_CASE")]
pub enum Failure {
    NoMoney,
    OverLimit,
    AccountClosed,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "SCREAMING_SNAKE_CASE")]
pub enum CardStatus {
    Pending,
    Settled,
    Declined,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "SCREAMING_SNAKE_CASE")]
pub enum Frequency {
    Weekly,
    Monthly,
}

/// Where a payment goes: to a payee by id, or to the customer's other account.
#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum Target {
    PayeeId(String),
    ToAccount(AccountName),
}

#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize)]
pub struct Card {
    pub last_digits: String,
    pub frozen: bool,
}

#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize)]
pub struct Payee {
    pub id: String,
    pub name: String,
    pub iban: String,
}

#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize)]
pub struct Payment {
    pub id: String,
    pub status: PaymentStatus,
    pub failure: Option<Failure>,
    pub from_account: AccountName,
    #[serde(flatten)]
    pub target: Target,
    pub cents: i64,
    pub reference: String,
    pub day: NaiveDate,
    pub goes_out: NaiveDate,
    /// None once the payment has failed or been cancelled.
    pub settles: Option<NaiveDate>,
    pub standing_order_id: Option<String>,
    pub made_at: DateTime<Utc>,
}

#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize)]
pub struct CardPayment {
    pub id: String,
    pub status: CardStatus,
    pub shop: String,
    pub cents: i64,
    pub reference: String,
    pub day: NaiveDate,
    /// None when it was declined.
    pub settles: Option<NaiveDate>,
}

#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize)]
pub struct StandingOrder {
    pub id: String,
    pub payee_id: String,
    pub cents: i64,
    pub reference: String,
    pub frequency: Frequency,
    pub first_day: NaiveDate,
    pub last_day: Option<NaiveDate>,
    pub cancelled: bool,
    /// How many of its days have made their payment.
    pub runs: u32,
}

#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize)]
pub struct Entry {
    pub id: String,
    pub account: AccountName,
    pub day: NaiveDate,
    pub name: String,
    pub iban: String,
    pub reference: String,
    pub cents: i64,
    pub balance_after: i64,
    pub payment_id: Option<String>,
}

#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct NewPayee {
    pub name: String,
    pub iban: String,
}

/// A payment as it was asked for; kept word for word, to know the same request again.
#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct NewPayment {
    pub from_account: Option<AccountName>,
    #[serde(default)]
    pub payee_id: String,
    pub to_account: Option<AccountName>,
    pub cents: i64,
    #[serde(default)]
    pub reference: String,
    #[serde(default)]
    pub day: String,
}

/// A standing order as it was asked for, kept the same way.
#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct NewStandingOrder {
    pub payee_id: String,
    pub cents: i64,
    #[serde(default)]
    pub reference: String,
    pub frequency: Option<Frequency>,
    pub first_day: String,
    #[serde(default)]
    pub last_day: String,
}

#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct NewCardPayment {
    pub shop: String,
    pub cents: i64,
    #[serde(default)]
    pub reference: String,
}

#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct MoneyIn {
    pub payer: String,
    pub iban: String,
    pub cents: i64,
    #[serde(default)]
    pub reference: String,
}

#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct CloseAccount {
    pub iban: String,
}
