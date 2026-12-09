//! The whole bank for each test: gRPC on a port of its own, the test controls, and a clock.

use std::path::PathBuf;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::Arc;

use axum::body::{to_bytes, Body};
use axum::http::{Method, Request, Response, StatusCode};
use axum::Router;
use bank::api::api;
use bank::contract::bank_client::BankClient;
use bank::controls::controls;
use bank::data::Data;
use bank::signin::{challenge, SignIn};
use bank::store::Store;
use serde_json::{json, Value};
use tokio::net::TcpListener;
use tonic::metadata::AsciiMetadataValue;
use tonic::service::interceptor::InterceptedService;
use tonic::transport::Channel;
use tonic::Status;
use tower::ServiceExt;

pub const BACK: &str = "http://127.0.0.1:9/back";
const VERIFIER: &str = "vvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvv";

pub type Guard = Box<dyn FnMut(tonic::Request<()>) -> Result<tonic::Request<()>, Status> + Send>;
pub type Client = BankClient<InterceptedService<Channel, Guard>>;

/// 1000 euros in current and 500 in savings, two payees, and nothing under way.
/// It is Monday 22 March 2027, 09:00 in Berlin; Good Friday and Easter Monday are holidays.
pub fn small() -> Value {
    let at = "2027-03-01T09:00:00";
    json!({
        "now": {"local": "2027-03-22T09:00:00", "time_zone": "Europe/Berlin"},
        "holidays": ["2027-03-26", "2027-03-29"],
        "ibans": {"current": "DE00100000000000000001", "savings": "DE00100000000000000002"},
        "card": "1234",
        "balances": {"current": 100_000, "savings": 50_000},
        "history": [
            {"at": at, "what": {"money_in": {
                "payer": "Work", "iban": "DE00200000000000000001", "cents": 150_000}}},
            {"at": at, "what": {"create_payment": {
                "from_account": "CURRENT", "to_account": "SAVINGS", "cents": 50_000}}},
            {"at": at, "what": {"add_payee": {"name": "Ann", "iban": "DE00300000000000000001"}}},
            {"at": at, "what": {"add_payee": {"name": "Ben", "iban": "DE00300000000000000002"}}},
        ],
    })
}

/// The app's own starting data.
pub fn full() -> Value {
    let path = concat!(env!("CARGO_MANIFEST_DIR"), "/data/bank.json");
    let text = std::fs::read_to_string(path).expect("the starting data");
    serde_json::from_str(&text).expect("JSON")
}

pub fn data(value: Value) -> Data {
    serde_json::from_value(value).expect("data in the right form")
}

/// `bank` is signed in; `bare` is not. The rest of the first port, and the second, take `call`.
pub struct App {
    pub bank: Client,
    pub bare: BankClient<Channel>,
    pub api: Router,
    pub controls: Router,
    /// Seconds on the clock that tokens live by; a test moves it by hand.
    pub clock: Arc<AtomicU64>,
    pub tokens: Value,
    pub address: String,
}

impl App {
    /// The bank with this data, in memory.
    pub async fn new(start: Value) -> Self {
        Self::at(PathBuf::from(":memory:"), start).await
    }

    /// The bank with its books in this file, so that a second one can open them again.
    pub async fn at(file: PathBuf, start: Value) -> Self {
        let clock = Arc::new(AtomicU64::new(1_000_000));
        let hand = Arc::clone(&clock);
        let read = Box::new(move || hand.load(Ordering::SeqCst));
        let store = Arc::new(Store::open(&file, data(start)).expect("the data loads"));
        let signin = SignIn::new("test-client".to_owned(), "test-secret".to_owned(), read);
        let signin = Arc::new(signin);
        let listener = TcpListener::bind("127.0.0.1:0").await.expect("a free port");
        let address = format!("http://{}", listener.local_addr().expect("an address"));
        let api = api(Arc::clone(&store), Arc::clone(&signin), &address);
        let server = axum::serve(listener, api.clone());
        tokio::spawn(async move { server.await });
        let tokens = sign_in(&api).await;
        let wire = Channel::from_shared(address.clone()).expect("an address");
        let wire = wire.connect().await.expect("the bank answers");
        Self {
            bank: client(&wire, tokens["access_token"].as_str().expect("a token")),
            bare: BankClient::new(wire),
            api,
            controls: controls(store, signin),
            clock,
            tokens,
            address,
        }
    }

    /// A test control that must be accepted.
    pub async fn control(&self, method: Method, path: &str, body: &Value) -> Value {
        let (status, answer) = call(&self.controls, method, path, body).await;
        assert_eq!(status, StatusCode::OK, "{answer}");
        answer
    }

    pub async fn reset(&self, data: &Value) {
        self.control(Method::POST, "/reset", data).await;
    }

    /// Moves the bank's time to a UTC time such as 2027-03-23T05:00:00Z.
    pub async fn forward(&self, now: &str) {
        let moved = self
            .control(Method::PUT, "/time", &json!({"now": now}))
            .await;
        assert_eq!(moved, json!({"now": now}));
    }

    pub async fn happen(&self, what: &Value) -> Value {
        self.control(Method::POST, "/happen", what).await
    }

    pub async fn changes(&self) -> Vec<Value> {
        let found = self.control(Method::GET, "/changes", &Value::Null).await;
        found["changes"].as_array().expect("a list").clone()
    }
}

/// A client that sends this token with each call.
pub fn client(wire: &Channel, token: &str) -> Client {
    let header = AsciiMetadataValue::try_from(format!("Bearer {token}")).expect("plain text");
    let guard: Guard = Box::new(move |mut request| {
        request
            .metadata_mut()
            .insert("authorization", header.clone());
        Ok(request)
    });
    BankClient::with_interceptor(wire.clone(), guard)
}

async fn sent(to: &Router, request: Request<Body>) -> Response<Body> {
    to.clone().oneshot(request).await.expect("an answer")
}

async fn read(answer: Response<Body>) -> (StatusCode, Value) {
    let status = answer.status();
    let body = to_bytes(answer.into_body(), usize::MAX)
        .await
        .expect("a whole body");
    (status, serde_json::from_slice(&body).expect("JSON"))
}

/// One HTTP call with a JSON body, or with none when the body is null.
pub async fn call(to: &Router, method: Method, path: &str, body: &Value) -> (StatusCode, Value) {
    let body = if body.is_null() {
        Body::empty()
    } else {
        Body::from(body.to_string())
    };
    let request = Request::builder().method(method).uri(path).body(body);
    read(sent(to, request.expect("a request")).await).await
}

/// A POST to the token endpoint, as a form.
pub async fn token(api: &Router, form: &[(&str, &str)]) -> (StatusCode, Value) {
    let request = Request::post("/oauth/token")
        .header("content-type", "application/x-www-form-urlencoded")
        .body(Body::from(
            serde_urlencoded::to_string(form).expect("a form"),
        ));
    read(sent(api, request.expect("a request")).await).await
}

/// The whole way through the sign-in page: the tokens, as the token endpoint gives them.
pub async fn sign_in(api: &Router) -> Value {
    let query = serde_urlencoded::to_string([
        ("response_type", "code"),
        ("client_id", "test-client"),
        ("redirect_uri", BACK),
        ("state", "s 1"),
        ("code_challenge", &challenge(VERIFIER)),
        ("code_challenge_method", "S256"),
    ]);
    let path = format!("/oauth/authorize?{}", query.expect("a query"));
    let page = sent(
        api,
        Request::get(path).body(Body::empty()).expect("a request"),
    )
    .await;
    assert_eq!(page.status(), StatusCode::FOUND);
    let back = page.headers()["location"].to_str().expect("plain text");
    let query = back
        .strip_prefix(BACK)
        .and_then(|rest| rest.strip_prefix("?code="));
    let (code, state) = query.and_then(|rest| rest.split_once('&')).expect("a code");
    assert_eq!(state, "state=s+1");
    let form = [
        ("grant_type", "authorization_code"),
        ("client_id", "test-client"),
        ("client_secret", "test-secret"),
        ("code", code),
        ("redirect_uri", BACK),
        ("code_verifier", VERIFIER),
    ];
    let (status, tokens) = token(api, &form).await;
    assert_eq!(status, StatusCode::OK, "{tokens}");
    tokens
}
