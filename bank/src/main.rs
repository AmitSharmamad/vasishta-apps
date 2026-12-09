//! Both servers in one process: the bank on one port, the test controls on another.

use std::error::Error;
use std::future::IntoFuture;
use std::path::Path;
use std::sync::Arc;
use std::{env, fs};

use bank::api::api;
use bank::controls::controls;
use bank::signin::{real_clock, SignIn};
use bank::store::Store;
use tokio::net::TcpListener;

const API_PORT: u16 = 4106;
const CONTROLS_PORT: u16 = 4206;

fn setting(name: &str) -> Result<String, String> {
    env::var(name).map_err(|fault| format!("{name}: {fault}"))
}

#[tokio::main]
async fn main() -> Result<(), Box<dyn Error>> {
    let start = serde_json::from_str(&fs::read_to_string(setting("BANK_DATA")?)?)?;
    let store = Arc::new(Store::open(Path::new(&setting("BANK_FILE")?), start)?);
    let (id, secret) = (setting("BANK_CLIENT_ID")?, setting("BANK_CLIENT_SECRET")?);
    let signin = Arc::new(SignIn::new(id, secret, real_clock()));
    let bank = api(
        Arc::clone(&store),
        Arc::clone(&signin),
        &setting("BANK_ADDRESS")?,
    );
    let first = TcpListener::bind(("0.0.0.0", API_PORT)).await?;
    let second = TcpListener::bind(("0.0.0.0", CONTROLS_PORT)).await?;
    tokio::try_join!(
        axum::serve(first, bank).into_future(),
        axum::serve(second, controls(store, signin)).into_future(),
    )?;
    Ok(())
}
