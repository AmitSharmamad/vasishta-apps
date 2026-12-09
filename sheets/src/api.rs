//! The gRPC side: the messages of `proto/sheets.proto` to and from what the rules take and give.

use std::{pin::Pin, sync::Arc};

use axum::{middleware::from_fn_with_state, routing::get, Json, Router};
use base64::{prelude::BASE64_STANDARD, Engine};
use serde_json::json;
use tokio_stream::{iter, Stream, StreamExt};
use tonic::{
    service::{interceptor::InterceptedService, Routes},
    Code as Kind, Request, Response, Status,
};

use crate::{
    browser,
    changes::{self, Change, Reply, Shown},
    desk::Filter,
    errors::{refused, Code, Refused},
    store::Store,
};

#[allow(clippy::all, clippy::pedantic, unused_qualifications)]
pub mod proto {
    //! Written by the compiler from the .proto, so its style is not ours to check.
    tonic::include_proto!("gridline.sheets.v1");
}

use proto::sheets_server::{Sheets, SheetsServer};

pub const KEY_HEADER: &str = "x-api-key";
static DESCRIPTORS: &[u8] = include_bytes!(concat!(env!("OUT_DIR"), "/sheets.bin"));
/// Enough for 1000 cells of the longest text.
const LARGEST_MESSAGE: usize = 32 * 1024 * 1024;

/// The service and its `/spec.json`; `address` is where callers reach both.
pub fn api(store: Arc<Store>, key: String, address: &str) -> Router {
    let spec = json!({
        "url": address,
        "version": env!("CARGO_PKG_VERSION"),
        "auth": {"type": "key", "place": "header", "name": KEY_HEADER},
        "descriptors": BASE64_STANDARD.encode(DESCRIPTORS),
    });
    let guarded = store.clone();
    let signed_in = move |request: Request<()>| {
        let given = request.metadata().get(KEY_HEADER).map(AsRef::as_ref);
        if given == Some(key.as_bytes()) && !guarded.key_revoked() {
            Ok(request)
        } else {
            let message = format!("give a working key in the header {KEY_HEADER}");
            Err(refused(Code::NotSignedIn, message).into())
        }
    };
    let service = SheetsServer::new(Service { store: store.clone() })
        .max_decoding_message_size(LARGEST_MESSAGE);
    Routes::new(tonic_web::enable(InterceptedService::new(service, signed_in)))
        .into_axum_router()
        .route("/spec.json", get(|| async { Json(spec) }))
        .layer(from_fn_with_state(store, browser::open))
}

struct Service {
    store: Arc<Store>,
}

type Answer<T> = Result<Response<T>, Status>;

impl Service {
    /// A change to what a sheet holds.
    fn cells(&self, request_id: &str, change: &Change) -> Answer<proto::Changed> {
        match self.store.change(request_id, change)? {
            Reply::Changed(changed) => Ok(Response::new(changed.into())),
            Reply::Workbook(_) => Err(Status::internal("the wrong kind of reply")),
        }
    }

    /// A change to a workbook and its list of sheets.
    fn workbook(&self, request_id: &str, change: &Change) -> Answer<proto::Workbook> {
        match self.store.change(request_id, change)? {
            Reply::Workbook(book) => Ok(Response::new(book.into())),
            Reply::Changed(_) => Err(Status::internal("the wrong kind of reply")),
        }
    }
}

#[tonic::async_trait]
impl Sheets for Service {
    type ReadRowsStream = Pin<Box<dyn Stream<Item = Result<proto::Row, Status>> + Send>>;

    async fn list_workbooks(
        &self,
        request: Request<proto::ListWorkbooksRequest>,
    ) -> Answer<proto::ListWorkbooksReply> {
        let found = self.store.read(|desk| desk.list(&request.get_ref().contains));
        let workbooks = found.into_iter().map(Into::into).collect();
        Ok(Response::new(proto::ListWorkbooksReply { workbooks }))
    }

    async fn read_rows(
        &self,
        request: Request<proto::ReadRowsRequest>,
    ) -> Answer<Self::ReadRowsStream> {
        let given = request.into_inner();
        let filters: Vec<Filter> = given
            .filters
            .into_iter()
            .map(|one| Filter { column: one.column, criterion: one.criterion })
            .collect();
        let rows = self.store.read(|desk| desk.rows(&given.sheet_id, &given.range, &filters))?;
        Ok(Response::new(Box::pin(iter(rows).map(|row| Ok(row.into())))))
    }

    async fn write_cells(
        &self,
        request: Request<proto::WriteCellsRequest>,
    ) -> Answer<proto::Changed> {
        let proto::WriteCellsRequest { sheet_id, cells, if_version, request_id } =
            request.into_inner();
        let cells = cells
            .into_iter()
            .map(|one| changes::CellInput { cell: one.cell, input: one.input })
            .collect();
        self.cells(&request_id, &Change::WriteCells { sheet_id, cells, if_version })
    }

    async fn insert(&self, request: Request<proto::InsertRequest>) -> Answer<proto::Changed> {
        let proto::InsertRequest { sheet_id, lines, if_version, request_id } = request.into_inner();
        self.cells(&request_id, &Change::Insert { sheet_id, lines, if_version })
    }

    async fn delete(&self, request: Request<proto::DeleteRequest>) -> Answer<proto::Changed> {
        let proto::DeleteRequest { sheet_id, lines, if_version, request_id } = request.into_inner();
        self.cells(&request_id, &Change::Delete { sheet_id, lines, if_version })
    }

    async fn sort_rows(&self, request: Request<proto::SortRowsRequest>) -> Answer<proto::Changed> {
        let proto::SortRowsRequest { sheet_id, range, by, if_version, request_id } =
            request.into_inner();
        let by = by
            .into_iter()
            .map(|one| changes::SortColumn { column: one.column, descending: one.descending })
            .collect();
        self.cells(&request_id, &Change::SortRows { sheet_id, range, by, if_version })
    }

    async fn import_csv(
        &self,
        request: Request<proto::ImportCsvRequest>,
    ) -> Answer<proto::Changed> {
        let given = request.into_inner();
        let separator = match proto::Separator::try_from(given.separator) {
            Ok(proto::Separator::Unspecified) => String::new(),
            Ok(known) => known.as_str_name().into(),
            Err(_) => given.separator.to_string(),
        };
        let change = Change::ImportCsv {
            sheet_id: given.sheet_id,
            at: given.at,
            separator,
            decimal_comma: given.decimal_comma,
            text: given.text,
            if_version: given.if_version,
        };
        self.cells(&given.request_id, &change)
    }

    async fn create_workbook(
        &self,
        request: Request<proto::CreateWorkbookRequest>,
    ) -> Answer<proto::Workbook> {
        let proto::CreateWorkbookRequest { name, sheets, request_id } = request.into_inner();
        self.workbook(&request_id, &Change::CreateWorkbook { name, sheets })
    }

    async fn add_sheet(&self, request: Request<proto::AddSheetRequest>) -> Answer<proto::Workbook> {
        let proto::AddSheetRequest { workbook_id, name, if_version, request_id } =
            request.into_inner();
        self.workbook(&request_id, &Change::AddSheet { workbook_id, name, if_version })
    }

    async fn rename_sheet(
        &self,
        request: Request<proto::RenameSheetRequest>,
    ) -> Answer<proto::Workbook> {
        let proto::RenameSheetRequest { sheet_id, name, if_version, request_id } =
            request.into_inner();
        self.workbook(&request_id, &Change::RenameSheet { sheet_id, name, if_version })
    }

    async fn delete_sheet(
        &self,
        request: Request<proto::DeleteSheetRequest>,
    ) -> Answer<proto::Workbook> {
        let proto::DeleteSheetRequest { sheet_id, if_version, request_id } = request.into_inner();
        self.workbook(&request_id, &Change::DeleteSheet { sheet_id, if_version })
    }
}

impl From<Refused> for Status {
    fn from(refused: Refused) -> Self {
        let kind = match refused.code {
            Code::BadCell
            | Code::BadRange
            | Code::BadText
            | Code::BadFormula
            | Code::BadSort
            | Code::BadFilter
            | Code::BadCsv
            | Code::BadName
            | Code::BadRequestId => Kind::InvalidArgument,
            Code::NotSignedIn => Kind::Unauthenticated,
            Code::NoWorkbook | Code::NoSheet => Kind::NotFound,
            Code::NameTaken | Code::RequestIdUsed => Kind::AlreadyExists,
            Code::Changed => Kind::Aborted,
            Code::LastSheet => Kind::FailedPrecondition,
            Code::TooBig | Code::TooMuchWork => Kind::ResourceExhausted,
            Code::NotSaved | Code::Malformed => Kind::Internal,
        };
        Self::new(kind, format!("{}: {}", refused.code.name(), refused.message))
    }
}

/// A count as the messages carry it; every count here is far below the type's end.
fn count(number: u32) -> i32 {
    number.try_into().unwrap_or(i32::MAX)
}

impl From<changes::CellSeen> for proto::Cell {
    fn from(seen: changes::CellSeen) -> Self {
        let value = seen.value.map(|value| match value {
            Shown::Number(number) => proto::cell::Value::Number(number),
            Shown::Text(text) => proto::cell::Value::Text(text),
            Shown::Truth(truth) => proto::cell::Value::Truth(truth),
            Shown::Error(error) => proto::cell::Value::Error(error),
        });
        Self { cell: seen.cell, value, formula: seen.formula.unwrap_or_default() }
    }
}

impl From<changes::RowSeen> for proto::Row {
    fn from(seen: changes::RowSeen) -> Self {
        let cells = seen.cells.into_iter().map(Into::into).collect();
        Self { row: count(seen.row), cells, version: seen.version }
    }
}

impl From<changes::Changed> for proto::Changed {
    fn from(seen: changes::Changed) -> Self {
        let cells = seen.cells.into_iter().map(Into::into).collect();
        Self { version: seen.version, range: seen.range.unwrap_or_default(), cells }
    }
}

impl From<changes::WorkbookSeen> for proto::Workbook {
    fn from(seen: changes::WorkbookSeen) -> Self {
        let sheets = seen.sheets.into_iter().map(|sheet| proto::Sheet {
            id: sheet.id,
            name: sheet.name,
            used: sheet.used.unwrap_or_default(),
        });
        Self { id: seen.id, name: seen.name, version: seen.version, sheets: sheets.collect() }
    }
}
