//! The signed-in customer: each of the twelve calls in one line, and times as Berlin shows them.

use axum::http::{Method, StatusCode};
use bank::contract::{
    AccountName, AddPayeeRequest, CancelPaymentRequest, CancelStandingOrderRequest, Card,
    CreatePaymentRequest, CreateStandingOrderRequest, Entry, Frequency, GetAccountsReply,
    GetAccountsRequest, GetPaymentRequest, GetStatementRequest, ListPayeesRequest,
    ListPaymentsReply, ListPaymentsRequest, ListStandingOrdersRequest, Payee, Payment,
    PaymentStatus, SetCardFrozenRequest, StandingOrder,
};
use chrono::NaiveDateTime;
use serde_json::{json, Value};
use tonic::{Code, Response, Status};

use crate::calendar::{utc, written};
use crate::common::{call, small, App};

/// What the bank gave, or the kind of its refusal and the code the message starts with.
pub type Answer<T> = Result<T, (Code, String)>;

pub fn read<T>(answer: Result<Response<T>, Status>) -> Answer<T> {
    answer.map(Response::into_inner).map_err(|status| {
        let (code, words) = status.message().split_once(": ").expect("a code and words");
        assert!(!words.is_empty());
        (status.code(), code.to_owned())
    })
}

pub fn refused<T>(kind: Code, code: &str) -> Answer<T> {
    Err((kind, code.to_owned()))
}

pub fn invalid<T>(code: &str) -> Answer<T> {
    refused(Code::InvalidArgument, code)
}

/// A payment for today from current; the request id is the customer's next one.
pub fn to_payee(payee: &str, cents: i64) -> CreatePaymentRequest {
    CreatePaymentRequest {
        from_account: AccountName::Current.into(),
        payee_id: payee.to_owned(),
        cents,
        ..Default::default()
    }
}

pub fn between(from: AccountName, to: AccountName, cents: i64) -> CreatePaymentRequest {
    CreatePaymentRequest {
        from_account: from.into(),
        to_account: to.into(),
        cents,
        ..Default::default()
    }
}

pub fn on(day: &str, request: CreatePaymentRequest) -> CreatePaymentRequest {
    CreatePaymentRequest {
        day: day.to_owned(),
        ..request
    }
}

pub fn again(
    frequency: Frequency,
    cents: i64,
    first: &str,
    last: &str,
) -> CreateStandingOrderRequest {
    CreateStandingOrderRequest {
        payee_id: "payee_1".to_owned(),
        cents,
        frequency: frequency.into(),
        first_day: first.to_owned(),
        last_day: last.to_owned(),
        ..Default::default()
    }
}

/// The small data with this much in current and in savings.
pub fn holding(current: i64, savings: i64) -> Value {
    let mut start = small();
    start["balances"] = json!({"current": current, "savings": savings});
    start["history"][0]["what"]["money_in"]["cents"] = json!(current + savings);
    start["history"][1]["what"]["create_payment"]["cents"] = json!(savings);
    start
}

pub struct Customer {
    pub app: App,
    ids: u32,
}

impl Customer {
    pub async fn new() -> Self {
        Self::with(small()).await
    }

    pub async fn with(start: Value) -> Self {
        Self::of(App::new(start).await)
    }

    pub fn of(app: App) -> Self {
        Self { app, ids: 0 }
    }

    fn next_id(&mut self) -> String {
        self.ids += 1;
        format!("request {}", self.ids)
    }

    /// Moves the time to this moment in Berlin, such as 2027-03-30T06:00:00.
    pub async fn at(&self, berlin: &str) {
        let local: NaiveDateTime = berlin.parse().expect("a time");
        self.app.forward(&written(utc(local))).await;
    }

    pub async fn accounts(&mut self) -> GetAccountsReply {
        let answer = self.app.bank.get_accounts(GetAccountsRequest {}).await;
        read(answer).expect("the accounts")
    }

    /// The balance of current, then what is available there.
    pub async fn current(&mut self) -> (i64, i64) {
        self.money(0).await
    }

    pub async fn savings(&mut self) -> (i64, i64) {
        self.money(1).await
    }

    async fn money(&mut self, place: usize) -> (i64, i64) {
        let account = self.accounts().await.accounts.swap_remove(place);
        let balance = account.balance.expect("always sent");
        (balance, account.available.expect("always sent"))
    }

    pub async fn limit_left(&mut self) -> i64 {
        self.accounts().await.limit_left.expect("always sent")
    }

    pub async fn statement(&mut self, request: GetStatementRequest) -> Answer<Vec<Entry>> {
        let mut stream = read(self.app.bank.get_statement(request).await)?;
        let mut entries = Vec::new();
        while let Some(entry) = stream.message().await.expect("no fault half way") {
            entries.push(entry);
        }
        Ok(entries)
    }

    /// The entries of an account from 22 March 2027, when the small data starts, for a year.
    pub async fn entries(&mut self, account: AccountName) -> Vec<Entry> {
        let request = GetStatementRequest {
            account: account.into(),
            from_day: "2027-03-22".to_owned(),
            to_day: "2028-03-20".to_owned(),
            contains: String::new(),
        };
        self.statement(request).await.expect("a statement")
    }

    pub async fn payees(&mut self, contains: &str) -> Vec<Payee> {
        let contains = contains.to_owned();
        let answer = self.app.bank.list_payees(ListPayeesRequest { contains });
        read(answer.await).expect("the payees").payees
    }

    pub async fn add(&mut self, name: &str, iban: &str) -> Answer<Payee> {
        let (name, iban) = (name.to_owned(), iban.to_owned());
        read(
            self.app
                .bank
                .add_payee(AddPayeeRequest { name, iban })
                .await,
        )
    }

    /// Sends the payment exactly as it is.
    pub async fn send(&mut self, request: CreatePaymentRequest) -> Answer<Payment> {
        read(self.app.bank.create_payment(request).await)
    }

    /// Sends the payment with a new request id.
    pub async fn ask(&mut self, request: CreatePaymentRequest) -> Answer<Payment> {
        let request_id = self.next_id();
        self.send(CreatePaymentRequest {
            request_id,
            ..request
        })
        .await
    }

    pub async fn pay(&mut self, request: CreatePaymentRequest) -> Payment {
        self.ask(request).await.expect("a payment")
    }

    pub async fn payment(&mut self, id: &str) -> Answer<Payment> {
        let payment_id = id.to_owned();
        read(
            self.app
                .bank
                .get_payment(GetPaymentRequest { payment_id })
                .await,
        )
    }

    pub async fn status(&mut self, id: &str) -> PaymentStatus {
        self.payment(id).await.expect("the payment").status()
    }

    pub async fn payments(&mut self, status: i32, page: i32) -> Answer<ListPaymentsReply> {
        let request = ListPaymentsRequest { status, page };
        read(self.app.bank.list_payments(request).await)
    }

    pub async fn cancel(&mut self, id: &str) -> Answer<Payment> {
        let payment_id = id.to_owned();
        let request = CancelPaymentRequest { payment_id };
        read(self.app.bank.cancel_payment(request).await)
    }

    /// Sends the standing order exactly as it is.
    pub async fn send_order(
        &mut self,
        request: CreateStandingOrderRequest,
    ) -> Answer<StandingOrder> {
        read(self.app.bank.create_standing_order(request).await)
    }

    /// Sends the standing order with a new request id.
    pub async fn ask_order(
        &mut self,
        request: CreateStandingOrderRequest,
    ) -> Answer<StandingOrder> {
        let request_id = self.next_id();
        self.send_order(CreateStandingOrderRequest {
            request_id,
            ..request
        })
        .await
    }

    pub async fn order(&mut self, request: CreateStandingOrderRequest) -> StandingOrder {
        self.ask_order(request).await.expect("a standing order")
    }

    pub async fn orders(&mut self) -> Vec<StandingOrder> {
        let request = ListStandingOrdersRequest {};
        let answer = self.app.bank.list_standing_orders(request).await;
        read(answer).expect("the standing orders").orders
    }

    pub async fn next_day(&mut self, place: usize) -> String {
        self.orders().await.swap_remove(place).next_day
    }

    pub async fn cancel_order(&mut self, id: &str) -> Answer<StandingOrder> {
        let order_id = id.to_owned();
        let request = CancelStandingOrderRequest { order_id };
        read(self.app.bank.cancel_standing_order(request).await)
    }

    pub async fn freeze(&mut self, frozen: bool) -> Card {
        let answer = self
            .app
            .bank
            .set_card_frozen(SetCardFrozenRequest { frozen });
        read(answer.await).expect("the card")
    }

    pub async fn charge(&self, cents: i64, shop: &str) -> Value {
        let what = json!({"name": "card_payment", "cents": cents, "shop": shop, "reference": ""});
        self.app.happen(&what).await
    }

    pub async fn receive(&self, cents: i64) -> Value {
        let iban = "DE00200000000000000001";
        let what = json!({"name": "money_in", "cents": cents, "payer": "Work", "iban": iban});
        self.app.happen(&what).await
    }

    pub async fn close(&self, iban: &str) -> Value {
        let what = json!({"name": "close_account", "iban": iban});
        self.app.happen(&what).await
    }

    /// A test control that must be refused: the HTTP status and the code.
    pub async fn turned_down(
        &self,
        method: Method,
        path: &str,
        body: &Value,
    ) -> (StatusCode, String) {
        let (status, answer) = call(&self.app.controls, method, path, body).await;
        let error = &answer["error"];
        assert!(error["message"].is_string(), "{answer}");
        (status, error["code"].as_str().expect("a code").to_owned())
    }
}
