//! Compiles the contract twice: into Rust, and into the descriptors `/spec.json` gives out.

use std::{env, error::Error, fs, path::Path};

fn main() -> Result<(), Box<dyn Error>> {
    println!("cargo:rerun-if-changed=proto/bank.proto");
    let mut compiler = protox::Compiler::new(["proto"])?;
    compiler.include_imports(true).include_source_info(true);
    compiler.open_file("bank.proto")?;
    let descriptors = Path::new(&env::var("OUT_DIR")?).join("bank.bin");
    fs::write(descriptors, compiler.encode_file_descriptor_set())?;
    tonic_build::configure().compile_fds(compiler.file_descriptor_set())?;
    Ok(())
}
