//! The contract over gRPC: each message read into the bank's own words, and each answer back.

use std::sync::Arc;
use std::vec::IntoIter;

use tokio_stream::Iter;
use tonic::{Code, Request, Response, Status};

use crate::book::{Book, DAILY_LIMIT};
use crate::contract::{self, bank_server::Bank};
use crate::days::shown;
use crate::records::{
    AccountName, Card, CardPayment, Entry, Failure, Frequency, NewPayee, NewPayment,
    NewStandingOrder, Payee, Payment, PaymentStatus, StandingOrder, Target,
};
use crate::refused::{Kind, Refused};
use crate::store::Store;

pub struct Service {
    pub store: Arc<Store>,
}

type Answer<Message> = Result<Response<Message>, Status>;

impl From<Refused> for Status {
    fn from(refused: Refused) -> Self {
        let code = match refused.kind {
            Kind::Invalid => Code::InvalidArgument,
            Kind::SignedOut => Code::Unauthenticated,
            Kind::Missing => Code::NotFound,
            Kind::Exists => Code::AlreadyExists,
            Kind::Stopped => Code::FailedPrecondition,
        };
        Self::new(code, refused.to_string())
    }
}

#[tonic::async_trait]
impl Bank for Service {
    async fn get_accounts(
        &self,
        _: Request<contract::GetAccountsRequest>,
    ) -> Answer<contract::GetAccountsReply> {
        Ok(Response::new(self.store.read(accounts)))
    }

    type GetStatementStream = Iter<IntoIter<Result<contract::Entry, Status>>>;

    async fn get_statement(
        &self,
        request: Request<contract::GetStatementRequest>,
    ) -> Answer<Self::GetStatementStream> {
        let asked = request.into_inner();
        let account = account(asked.account)?;
        let entries = self.store.read(|book| {
            book.statement(account, &asked.from_day, &asked.to_day, &asked.contains)
        })?;
        let sent: Vec<_> = entries.into_iter().map(|one| Ok(one.into())).collect();
        Ok(Response::new(tokio_stream::iter(sent)))
    }

    async fn list_payees(
        &self,
        request: Request<contract::ListPayeesRequest>,
    ) -> Answer<contract::ListPayeesReply> {
        let contains = request.into_inner().contains;
        let payees = self.store.read(|book| book.find_payees(&contains));
        let payees = payees.into_iter().map(Into::into).collect();
        Ok(Response::new(contract::ListPayeesReply { payees }))
    }

    async fn add_payee(
        &self,
        request: Request<contract::AddPayeeRequest>,
    ) -> Answer<contract::Payee> {
        let contract::AddPayeeRequest { name, iban } = request.into_inner();
        let new = NewPayee { name, iban };
        let payee = self.store.write(|book| book.add_payee(&new))?;
        Ok(Response::new(payee.into()))
    }

    async fn create_payment(
        &self,
        request: Request<contract::CreatePaymentRequest>,
    ) -> Answer<contract::Payment> {
        let asked = request.into_inner();
        let new = NewPayment {
            from_account: account(asked.from_account)?,
            payee_id: asked.payee_id,
            to_account: account(asked.to_account)?,
            cents: asked.cents,
            reference: asked.reference,
            day: asked.day,
        };
        let payment = self
            .store
            .write(|book| book.create_payment(&asked.request_id, &new))?;
        Ok(Response::new(payment.into()))
    }

    async fn get_payment(
        &self,
        request: Request<contract::GetPaymentRequest>,
    ) -> Answer<contract::Payment> {
        let id = request.into_inner().payment_id;
        let payment = self.store.read(|book| book.payment(&id).cloned())?;
        Ok(Response::new(payment.into()))
    }

    async fn list_payments(
        &self,
        request: Request<contract::ListPaymentsRequest>,
    ) -> Answer<contract::ListPaymentsReply> {
        let asked = request.into_inner();
        let status = status(asked.status)?;
        let page = self
            .store
            .read(|book| book.list_payments(status, asked.page))?;
        Ok(Response::new(contract::ListPaymentsReply {
            payments: page.payments.into_iter().map(Into::into).collect(),
            more: Some(page.more),
            card_payments: page.card_payments.into_iter().map(Into::into).collect(),
        }))
    }

    async fn cancel_payment(
        &self,
        request: Request<contract::CancelPaymentRequest>,
    ) -> Answer<contract::Payment> {
        let id = request.into_inner().payment_id;
        let payment = self.store.write(|book| book.cancel_payment(&id))?;
        Ok(Response::new(payment.into()))
    }

    async fn create_standing_order(
        &self,
        request: Request<contract::CreateStandingOrderRequest>,
    ) -> Answer<contract::StandingOrder> {
        let asked = request.into_inner();
        let new = NewStandingOrder {
            payee_id: asked.payee_id,
            cents: asked.cents,
            reference: asked.reference,
            frequency: frequency(asked.frequency)?,
            first_day: asked.first_day,
            last_day: asked.last_day,
        };
        let order = self.store.write(|book| {
            let made = book.create_order(&asked.request_id, &new)?;
            Ok(order(book, made))
        })?;
        Ok(Response::new(order))
    }

    async fn list_standing_orders(
        &self,
        _: Request<contract::ListStandingOrdersRequest>,
    ) -> Answer<contract::ListStandingOrdersReply> {
        let orders = self.store.read(|book| {
            let all = book.orders.iter().cloned();
            all.map(|one| order(book, one)).collect()
        });
        Ok(Response::new(contract::ListStandingOrdersReply { orders }))
    }

    async fn cancel_standing_order(
        &self,
        request: Request<contract::CancelStandingOrderRequest>,
    ) -> Answer<contract::StandingOrder> {
        let id = request.into_inner().order_id;
        let order = self.store.write(|book| {
            let cancelled = book.cancel_order(&id)?;
            Ok(order(book, cancelled))
        })?;
        Ok(Response::new(order))
    }

    async fn set_card_frozen(
        &self,
        request: Request<contract::SetCardFrozenRequest>,
    ) -> Answer<contract::Card> {
        let frozen = request.into_inner().frozen;
        let card = self.store.write(|book| Ok(book.freeze_card(frozen)))?;
        Ok(Response::new(card.into()))
    }
}

// Reading the contract's numbers. Zero means left out; a number it does not have is refused.

fn account(number: i32) -> Result<Option<AccountName>, Refused> {
    match contract::AccountName::try_from(number) {
        Ok(contract::AccountName::Unspecified) => Ok(None),
        Ok(contract::AccountName::Current) => Ok(Some(AccountName::Current)),
        Ok(contract::AccountName::Savings) => Ok(Some(AccountName::Savings)),
        Err(_) => Err(Refused::invalid(
            "BAD_ACCOUNT",
            "an account is CURRENT or SAVINGS",
        )),
    }
}

fn frequency(number: i32) -> Result<Option<Frequency>, Refused> {
    match contract::Frequency::try_from(number) {
        Ok(contract::Frequency::Unspecified) => Ok(None),
        Ok(contract::Frequency::Weekly) => Ok(Some(Frequency::Weekly)),
        Ok(contract::Frequency::Monthly) => Ok(Some(Frequency::Monthly)),
        Err(_) => Err(Refused::invalid(
            "BAD_FREQUENCY",
            "frequency is WEEKLY or MONTHLY",
        )),
    }
}

fn status(number: i32) -> Result<Option<PaymentStatus>, Refused> {
    match contract::PaymentStatus::try_from(number) {
        Ok(contract::PaymentStatus::Unspecified) => Ok(None),
        Ok(contract::PaymentStatus::Scheduled) => Ok(Some(PaymentStatus::Scheduled)),
        Ok(contract::PaymentStatus::Pending) => Ok(Some(PaymentStatus::Pending)),
        Ok(contract::PaymentStatus::Settled) => Ok(Some(PaymentStatus::Settled)),
        Ok(contract::PaymentStatus::Failed) => Ok(Some(PaymentStatus::Failed)),
        Ok(contract::PaymentStatus::Cancelled) => Ok(Some(PaymentStatus::Cancelled)),
        Err(_) => {
            let message = "status is SCHEDULED, PENDING, SETTLED, FAILED or CANCELLED";
            Err(Refused::invalid("BAD_STATUS", message))
        }
    }
}

// Writing the answers

impl From<AccountName> for contract::AccountName {
    fn from(name: AccountName) -> Self {
        match name {
            AccountName::Current => Self::Current,
            AccountName::Savings => Self::Savings,
        }
    }
}

impl From<PaymentStatus> for contract::PaymentStatus {
    fn from(status: PaymentStatus) -> Self {
        match status {
            PaymentStatus::Scheduled => Self::Scheduled,
            PaymentStatus::Pending => Self::Pending,
            PaymentStatus::Settled => Self::Settled,
            PaymentStatus::Failed => Self::Failed,
            PaymentStatus::Cancelled => Self::Cancelled,
        }
    }
}

impl From<Failure> for contract::Failure {
    fn from(failure: Failure) -> Self {
        match failure {
            Failure::NoMoney => Self::NoMoney,
            Failure::OverLimit => Self::OverLimit,
            Failure::AccountClosed => Self::AccountClosed,
        }
    }
}

impl From<Frequency> for contract::Frequency {
    fn from(frequency: Frequency) -> Self {
        match frequency {
            Frequency::Weekly => Self::Weekly,
            Frequency::Monthly => Self::Monthly,
        }
    }
}

/// A day or an id as text, empty when there is none.
fn text(value: Option<impl ToString>) -> String {
    value.map(|one| one.to_string()).unwrap_or_default()
}

fn accounts(book: &Book) -> contract::GetAccountsReply {
    let accounts = [AccountName::Current, AccountName::Savings].map(|name| contract::Account {
        name: contract::AccountName::from(name).into(),
        iban: book.iban(name).to_owned(),
        balance: Some(book.balance(name)),
        available: Some(book.available(name)),
    });
    contract::GetAccountsReply {
        accounts: accounts.into(),
        card: Some(book.card.clone().into()),
        daily_limit: DAILY_LIMIT,
        limit_left: Some(book.limit_left()),
        today: book.today().to_string(),
    }
}

fn order(book: &Book, one: StandingOrder) -> contract::StandingOrder {
    contract::StandingOrder {
        next_day: text(book.next_day(&one)),
        id: one.id,
        payee_id: one.payee_id,
        cents: one.cents,
        reference: one.reference,
        frequency: contract::Frequency::from(one.frequency).into(),
        first_day: one.first_day.to_string(),
        last_day: text(one.last_day),
        cancelled: Some(one.cancelled),
    }
}

impl From<Card> for contract::Card {
    fn from(card: Card) -> Self {
        Self {
            last_digits: card.last_digits,
            frozen: Some(card.frozen),
        }
    }
}

impl From<Payee> for contract::Payee {
    fn from(payee: Payee) -> Self {
        Self {
            id: payee.id,
            name: payee.name,
            iban: payee.iban,
        }
    }
}

impl From<Entry> for contract::Entry {
    fn from(entry: Entry) -> Self {
        Self {
            id: entry.id,
            day: entry.day.to_string(),
            name: entry.name,
            iban: entry.iban,
            reference: entry.reference,
            cents: entry.cents,
            balance_after: Some(entry.balance_after),
            payment_id: text(entry.payment_id),
        }
    }
}

impl From<Payment> for contract::Payment {
    fn from(payment: Payment) -> Self {
        let (payee_id, to_account) = match payment.target {
            Target::PayeeId(id) => (id, contract::AccountName::Unspecified),
            Target::ToAccount(name) => (String::new(), name.into()),
        };
        let failure = payment.failure.map(contract::Failure::from);
        Self {
            id: payment.id,
            status: contract::PaymentStatus::from(payment.status).into(),
            failure: failure.unwrap_or_default().into(),
            from_account: contract::AccountName::from(payment.from_account).into(),
            payee_id,
            to_account: to_account.into(),
            cents: payment.cents,
            reference: payment.reference,
            day: payment.day.to_string(),
            goes_out: payment.goes_out.to_string(),
            settles: text(payment.settles),
            standing_order_id: text(payment.standing_order_id),
            made_at: shown(payment.made_at),
        }
    }
}

impl From<CardPayment> for contract::CardPayment {
    fn from(payment: CardPayment) -> Self {
        Self {
            id: payment.id,
            name: payment.shop,
            reference: payment.reference,
            cents: payment.cents,
            day: payment.day.to_string(),
            settles: text(payment.settles),
        }
    }
}
