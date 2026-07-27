use std::{env, fs, path::PathBuf};

fn main() {
    ensure_external_binary_for_rust_only_builds();
    tauri_build::build();
}

fn ensure_external_binary_for_rust_only_builds() {
    let target = env::var("TARGET").expect("Cargo TARGET is unavailable");
    let extension = if target.contains("windows") {
        ".exe"
    } else {
        ""
    };
    let path = PathBuf::from("binaries").join(format!("g0litellama-{target}{extension}"));
    println!("cargo:rerun-if-changed={}", path.display());
    if path.exists() {
        return;
    }
    fs::create_dir_all(path.parent().expect("sidecar path has no parent"))
        .expect("create generated sidecar directory");
    let placeholder: &[u8] = if extension.is_empty() {
        b"#!/bin/sh\necho 'desktop sidecar is not built' >&2\nexit 1\n"
    } else {
        b"desktop sidecar is not built\r\n"
    };
    fs::write(&path, placeholder).expect("write generated Rust-test sidecar placeholder");
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        fs::set_permissions(&path, fs::Permissions::from_mode(0o755))
            .expect("mark generated sidecar placeholder executable");
    }
}
