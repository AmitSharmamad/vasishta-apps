//! Both servers in one process: gRPC on one port, the test controls on another.

use std::{
    env,
    error::Error,
    fs,
    io::{Read, Write},
    net::{Ipv4Addr, TcpStream},
    path::Path,
    sync::Arc,
};

use sheets::{api::api, controls::controls, store::Store};
use tokio::net::TcpListener;

const API_PORT: u16 = 4110;
const CONTROLS_PORT: u16 = 4210;

#[tokio::main]
async fn main() -> Result<(), Box<dyn Error>> {
    if env::args().nth(1).as_deref() == Some("health") {
        return healthy();
    }
    let data = serde_json::from_str(&fs::read_to_string(env::var("SHEETS_DATA")?)?)?;
    let store = Store::open(Path::new(&env::var("SHEETS_FILE")?), data)
        .map_err(|refused| format!("{}: {}", refused.code.name(), refused.message))?;
    let store = Arc::new(store);
    let api = api(store.clone(), env::var("SHEETS_KEY")?, &env::var("SHEETS_ADDRESS")?);
    let first = TcpListener::bind((Ipv4Addr::UNSPECIFIED, API_PORT)).await?;
    let second = TcpListener::bind((Ipv4Addr::UNSPECIFIED, CONTROLS_PORT)).await?;
    let api = async { axum::serve(first, api).await };
    let controls = async { axum::serve(second, controls(store)).await };
    tokio::try_join!(api, controls)?;
    Ok(())
}

/// Asks the running app whether it answers; the image has no other program that could.
fn healthy() -> Result<(), Box<dyn Error>> {
    let mut wire = TcpStream::connect((Ipv4Addr::LOCALHOST, CONTROLS_PORT))?;
    wire.write_all(b"GET /health HTTP/1.0\r\n\r\n")?;
    let mut answer = String::new();
    wire.read_to_string(&mut answer)?;
    if answer.contains(" 200 OK") {
        Ok(())
    } else {
        Err(answer.into())
    }
}
