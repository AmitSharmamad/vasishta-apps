//! Compiles the .proto: the Rust types, and the descriptors that `/spec.json` gives.

use std::{env, error::Error, fs, path::PathBuf};

use prost::Message;

fn main() -> Result<(), Box<dyn Error>> {
    println!("cargo:rerun-if-changed=proto/sheets.proto");
    // protox keeps the comments, which are all that a caller is told of each method.
    let files = protox::compile(["proto/sheets.proto"], ["proto"])?;
    fs::write(PathBuf::from(env::var("OUT_DIR")?).join("sheets.bin"), files.encode_to_vec())?;
    tonic_build::configure().compile_fds(files)?;
    Ok(())
}
