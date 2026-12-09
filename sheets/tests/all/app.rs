//! The whole app for one test, on a free port with its own file, and short ways to call it.

use std::{path::PathBuf, sync::Arc};

use axum::{body::Body, http::Request as HttpRequest, Router};
use http_body_util::BodyExt;
use serde_json::{json, Value as Json};
use sheets::{
    api::{
        api,
        proto::{
            cell::Value, sheets_client::SheetsClient, Cell, CellInput, Changed, Filter,
            ReadRowsRequest, Row, WriteCellsRequest,
        },
        KEY_HEADER,
    },
    controls::controls,
    store::Store,
};
use tempfile::TempDir;
use tokio::{net::TcpListener, task::JoinHandle};
use tokio_stream::StreamExt;
use tonic::{
    service::{interceptor::InterceptedService, Interceptor},
    transport::Channel,
    Request, Response, Status,
};
use tower::ServiceExt;

pub const KEY: &str = "key-for-tests";
/// The sheets of the small data: two in the workbook `book_1`, and one in `book_2`.
pub const ONE: &str = "sheet_1";
pub const TWO: &str = "sheet_2";
pub const OTHER: &str = "sheet_3";

/// Two workbooks with nothing in them: Small, with the sheets One and Two, and Other, with Sheet1.
pub fn small() -> Json {
    json!({
        "now": "2027-03-22T08:00:00Z",
        "workbooks": [
            {"name": "Small", "sheets": [{"name": "One", "rows": []}, {"name": "Two", "rows": []}]},
            {"name": "Other", "sheets": [{"name": "Sheet1", "rows": []}]},
        ],
    })
}

/// Puts this key on each call, if there is one.
#[derive(Clone)]
pub struct Key(pub Option<&'static str>);

impl Interceptor for Key {
    fn call(&mut self, mut request: Request<()>) -> Result<Request<()>, Status> {
        if let Some(key) = self.0 {
            request.metadata_mut().insert(KEY_HEADER, key.parse().unwrap());
        }
        Ok(request)
    }
}

pub type Client = SheetsClient<InterceptedService<Channel, Key>>;

/// `api` is signed in; `client` gives others; `controls` is the second port.
pub struct App {
    pub api: Client,
    pub address: String,
    controls: Router,
    server: JoinHandle<()>,
    folder: TempDir,
}

impl Drop for App {
    fn drop(&mut self) {
        self.server.abort();
    }
}

impl App {
    pub async fn new() -> Self {
        Self::started(tempfile::tempdir().unwrap()).await
    }

    /// The app stopped and started again on the same file.
    pub async fn restarted(mut self) -> Self {
        let folder = std::mem::replace(&mut self.folder, tempfile::tempdir().unwrap());
        drop(self);
        Self::started(folder).await
    }

    async fn started(folder: TempDir) -> Self {
        let file: PathBuf = folder.path().join("sheets.db");
        let data = serde_json::from_value(small()).unwrap();
        let store = Arc::new(Store::open(&file, data).unwrap());
        let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
        let address = format!("http://{}", listener.local_addr().unwrap());
        let router = api(store.clone(), KEY.into(), &address);
        let server = tokio::spawn(async { axum::serve(listener, router).await.unwrap() });
        let api = client(&address, Some(KEY)).await;
        Self { api, address, controls: controls(store), server, folder }
    }

    /// A call on the test controls: its status and its JSON.
    pub async fn control(&self, method: &str, path: &str, body: Option<Json>) -> (u16, Json) {
        let body = body.map_or_else(Body::empty, |body| body.to_string().into());
        let request = HttpRequest::builder().method(method).uri(path).body(body).unwrap();
        let answer = self.controls.clone().oneshot(request).await.unwrap();
        let status = answer.status().as_u16();
        let body = answer.into_body().collect().await.unwrap().to_bytes();
        (status, serde_json::from_slice(&body).unwrap())
    }

    /// Something from outside that must be accepted.
    pub async fn happen(&self, what: Json) -> Json {
        let (status, body) = self.control("POST", "/happen", Some(what)).await;
        assert_eq!(status, 200, "{body}");
        body
    }

    pub async fn changes(&self) -> Vec<Json> {
        let (_, body) = self.control("GET", "/changes", None).await;
        body["changes"].as_array().unwrap().clone()
    }

    /// Writes cells, each given as its name and its input.
    pub async fn write(&mut self, sheet: &str, cells: &[(&str, &str)]) -> Result<Changed, Status> {
        let cells = cells
            .iter()
            .map(|(cell, input)| CellInput { cell: (*cell).into(), input: (*input).into() })
            .collect();
        let request =
            WriteCellsRequest { sheet_id: sheet.into(), cells, ..WriteCellsRequest::default() };
        self.api.write_cells(request).await.map(Response::into_inner)
    }

    /// The rows of a range, or of the whole sheet for "", that fit each column's criterion.
    pub async fn rows(
        &mut self,
        sheet: &str,
        range: &str,
        filters: &[(&str, &str)],
    ) -> Result<Vec<Row>, Status> {
        let filters = filters
            .iter()
            .map(|(column, criterion)| Filter {
                column: (*column).into(),
                criterion: (*criterion).into(),
            })
            .collect();
        let request = ReadRowsRequest { sheet_id: sheet.into(), range: range.into(), filters };
        self.api.read_rows(request).await?.into_inner().collect().await
    }

    async fn cell(&mut self, sheet: &str, name: &str) -> Cell {
        let mut rows = self.rows(sheet, name, &[]).await.unwrap();
        rows.pop().and_then(|mut row| row.cells.pop()).unwrap_or_default()
    }

    /// What a cell shows; "" when it is empty.
    pub async fn shown(&mut self, sheet: &str, name: &str) -> String {
        match self.cell(sheet, name).await.value {
            None => String::new(),
            Some(Value::Number(text) | Value::Text(text) | Value::Error(text)) => text,
            Some(Value::Truth(truth)) => truth.to_string().to_uppercase(),
        }
    }

    /// A cell's formula; "" when it has none.
    pub async fn formula(&mut self, sheet: &str, name: &str) -> String {
        self.cell(sheet, name).await.formula
    }
}

/// A client with this key, or with none.
pub async fn client(address: &str, key: Option<&'static str>) -> Client {
    let wire = Channel::from_shared(address.to_string()).unwrap().connect().await.unwrap();
    SheetsClient::with_interceptor(wire, Key(key))
}

/// The code at the front of a refusal's message.
pub fn code<T>(answer: Result<T, Status>) -> String {
    let status = answer.err().expect("a refusal");
    status.message().split_once(": ").expect("a code").0.into()
}
