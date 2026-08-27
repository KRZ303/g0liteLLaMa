use crate::process_tree::kill_owned_process_tree;
use crate::readiness::{Readiness, parse_readiness};
use serde::Serialize;
use std::{
    io::{Read, Write},
    net::TcpStream,
    sync::{
        Arc, Mutex,
        atomic::{AtomicBool, Ordering},
    },
    time::Duration,
};
use tauri::{
    AppHandle, Emitter, Manager, RunEvent, State,
    async_runtime::Receiver,
    menu::{Menu, MenuItem},
    webview::{
        WebviewWindow,
        cookie::{Cookie, SameSite},
    },
};
use tauri_plugin_dialog::DialogExt;
use tauri_plugin_shell::{
    ShellExt,
    process::{CommandChild, CommandEvent},
};

const MAIN_WINDOW: &str = "main";
const SESSION_COOKIE: &str = "g0litellama_session";
const READINESS_WAIT: Duration = Duration::from_secs(10);
const SERVICE_STARTING: &str = "desktop service is already starting";
const SERVICE_RUNNING: &str = "desktop service is already running";

struct DesktopState {
    service_origin: Mutex<Option<String>>,
    child: Mutex<Option<ManagedChild>>,
    service_ready: AtomicBool,
    starting: AtomicBool,
    quitting: AtomicBool,
}

impl Default for DesktopState {
    fn default() -> Self {
        Self {
            service_origin: Mutex::new(None),
            child: Mutex::new(None),
            service_ready: AtomicBool::new(false),
            starting: AtomicBool::new(false),
            quitting: AtomicBool::new(false),
        }
    }
}

#[derive(Debug)]
struct StartLease<'a> {
    starting: &'a AtomicBool,
}

impl Drop for StartLease<'_> {
    fn drop(&mut self) {
        self.starting.store(false, Ordering::Release);
    }
}

fn try_begin_start(state: &DesktopState) -> Result<StartLease<'_>, &'static str> {
    state
        .starting
        .compare_exchange(false, true, Ordering::AcqRel, Ordering::Acquire)
        .map(|_| StartLease {
            starting: &state.starting,
        })
        .map_err(|_| SERVICE_STARTING)
}

struct ManagedChild {
    pid: u32,
    child: Arc<tokio::sync::Mutex<Option<CommandChild>>>,
    terminated: tokio::sync::watch::Receiver<bool>,
}

#[derive(Clone, Serialize)]
struct BootstrapStatus<'a> {
    state: &'a str,
    detail: &'a str,
}

fn main_window(app: &AppHandle) -> Result<WebviewWindow, String> {
    app.get_webview_window(MAIN_WINDOW)
        .ok_or_else(|| "main window is unavailable".into())
}

fn should_focus_main_window(background_test: Option<&str>) -> bool {
    background_test != Some("1")
}

fn show_main(app: &AppHandle) {
    if let Ok(window) = main_window(app) {
        let _ = window.unminimize();
        let _ = window.show();
        if should_focus_main_window(std::env::var("G0LITELLAMA_BACKGROUND_TEST").ok().as_deref()) {
            let _ = window.set_focus();
        }
    }
}

fn assert_trusted_window(window: &WebviewWindow, state: &DesktopState) -> Result<(), String> {
    if window.label() != MAIN_WINDOW {
        return Err("desktop command is unavailable from this window".into());
    }
    let current = window
        .url()
        .map_err(|_| "desktop command origin is unavailable")?;
    let expected = state
        .service_origin
        .lock()
        .map_err(|_| "desktop state is unavailable")?;
    let current_origin = current.origin().ascii_serialization();
    if !is_trusted_service_origin(
        &current_origin,
        expected.as_deref(),
        state.service_ready.load(Ordering::Acquire),
    ) {
        return Err("desktop command is unavailable from this origin".into());
    }
    Ok(())
}

fn is_trusted_service_origin(current: &str, expected: Option<&str>, ready: bool) -> bool {
    ready && expected == Some(current)
}

fn assert_retry_window(window: &WebviewWindow, state: &DesktopState) -> Result<(), String> {
    if assert_trusted_window(window, state).is_ok() {
        return Ok(());
    }
    let current = window
        .url()
        .map_err(|_| "desktop command origin is unavailable")?;
    let expected = state
        .service_origin
        .lock()
        .map_err(|_| "desktop state is unavailable")?;
    if window.label() == MAIN_WINDOW && is_retry_origin_allowed(&current, expected.as_deref()) {
        Ok(())
    } else {
        Err("desktop command is unavailable from this origin".into())
    }
}

fn is_retry_origin_allowed(current: &url::Url, expected: Option<&str>) -> bool {
    expected == Some(current.origin().ascii_serialization().as_str()) || is_bootstrap_url(current)
}

fn is_bootstrap_url(current: &url::Url) -> bool {
    (current.scheme() == "tauri" && current.host_str() == Some("localhost"))
        || ((current.scheme() == "http" || current.scheme() == "https")
            && current.host_str() == Some("tauri.localhost")
            && current.port().is_none())
        || (cfg!(debug_assertions)
            && current.scheme() == "http"
            && current.host_str() == Some("127.0.0.1")
            && current.port() == Some(5173))
}

#[tauri::command]
async fn select_directory(
    window: WebviewWindow,
    state: State<'_, DesktopState>,
) -> Result<Option<String>, String> {
    assert_trusted_window(&window, &state)?;
    let (tx, rx) = tokio::sync::oneshot::channel();
    window.dialog().file().pick_folder(move |folder| {
        let path = folder
            .and_then(|folder| folder.into_path().ok())
            .map(|path| path.to_string_lossy().into_owned());
        let _ = tx.send(path);
    });
    rx.await
        .map_err(|_| "directory selection did not complete".to_owned())
}

#[tauri::command]
async fn retry_desktop_service(
    window: WebviewWindow,
    state: State<'_, DesktopState>,
) -> Result<(), String> {
    assert_retry_window(&window, &state)?;
    bootstrap_status(
        &window.app_handle(),
        "starting",
        "Starting the local desktop service.",
    );
    match start_service(window.app_handle().clone()).await {
        Ok(()) => Ok(()),
        Err(error) if start_is_already_active(&error) => Ok(()),
        Err(error) => {
            report_start_failure(&window.app_handle(), &error);
            Err(error)
        }
    }
}

#[tauri::command]
async fn quit_application(
    window: WebviewWindow,
    state: State<'_, DesktopState>,
) -> Result<(), String> {
    assert_retry_window(&window, &state)?;
    quit(window.app_handle().clone()).await;
    Ok(())
}

async fn start_service(app: AppHandle) -> Result<(), String> {
    let state = app.state::<DesktopState>();
    if state.quitting.load(Ordering::Acquire) {
        return Err("desktop is quitting".into());
    }
    let _start = try_begin_start(&state).map_err(str::to_owned)?;
    if state
        .child
        .lock()
        .map_err(|_| "desktop state is unavailable")?
        .is_some()
    {
        return Err(SERVICE_RUNNING.into());
    }
    let command = app
        .shell()
        .sidecar("g0litellama")
        .map_err(|_| "desktop service is unavailable")?
        .arg("--desktop-service");
    #[cfg(debug_assertions)]
    let command = command
        .arg("--desktop-dev-origin")
        .arg("http://127.0.0.1:5173");
    let (mut output, child) = command
        .spawn()
        .map_err(|_| "desktop service did not start")?;
    let pid = child.pid();
    let child = Arc::new(tokio::sync::Mutex::new(Some(child)));
    let (terminated_sender, terminated) = tokio::sync::watch::channel(false);
    let termination_monitor = terminated.clone();
    let child_registered = state.child.lock().ok().is_some_and(|mut managed| {
        *managed = Some(ManagedChild {
            pid,
            child: child.clone(),
            terminated,
        });
        true
    });
    if !child_registered {
        kill_and_reap(child, output, terminated_sender).await;
        return Err("desktop state is unavailable".into());
    }
    monitor_child_exit(app.clone(), pid, termination_monitor);
    let readiness = match wait_for_readiness(&mut output, pid, READINESS_WAIT).await {
        Ok(line) => line,
        Err(error) => {
            kill_and_reap(child, output, terminated_sender).await;
            return Err(error);
        }
    };
    let session = match exchange_capability(&readiness.base_url, &readiness.capability) {
        Ok(session) => session,
        Err(error) => {
            kill_and_reap(child, output, terminated_sender).await;
            return Err(error);
        }
    };
    let window = match main_window(&app) {
        Ok(window) => window,
        Err(error) => {
            kill_and_reap(child, output, terminated_sender).await;
            return Err(error);
        }
    };
    if let Err(error) = set_session_cookie(&window, &readiness.base_url, &session)
        .and_then(|_| health_check(&readiness.base_url, &session))
    {
        kill_and_reap(child, output, terminated_sender).await;
        return Err(error);
    }
    if state.quitting.load(Ordering::Acquire) {
        kill_and_reap(child, output, terminated_sender).await;
        return Err("desktop is quitting".into());
    }
    let origin = readiness.base_url.origin().ascii_serialization();
    let previous_origin = state
        .service_origin
        .lock()
        .map_err(|_| "desktop state is unavailable")?
        .replace(origin);
    if let Err(error) = window.navigate(readiness.base_url) {
        *state
            .service_origin
            .lock()
            .map_err(|_| "desktop state is unavailable")? = previous_origin;
        kill_and_reap(child, output, terminated_sender).await;
        return Err(format!(
            "desktop window could not navigate to the service: {error}"
        ));
    }
    state.service_ready.store(true, Ordering::Release);
    spawn_event_drain(app.clone(), child, output, terminated_sender);
    bootstrap_status(&app, "ready", "Desktop service is ready.");
    show_main(&app);
    Ok(())
}

async fn wait_for_readiness(
    output: &mut Receiver<CommandEvent>,
    pid: u32,
    timeout: Duration,
) -> Result<Readiness, String> {
    tokio::time::timeout(timeout, async {
        loop {
            match output.recv().await {
                Some(CommandEvent::Stdout(line)) => {
                    return parse_readiness(&line, pid).map_err(|error| error.to_string());
                }
                Some(CommandEvent::Terminated(_)) | Some(CommandEvent::Error(_)) | None => {
                    return Err("desktop service exited before readiness".into());
                }
                Some(CommandEvent::Stderr(_)) => continue,
                Some(_) => {
                    return Err("desktop service emitted an unsupported readiness event".into());
                }
            }
        }
    })
    .await
    .map_err(|_| "desktop service readiness timed out".to_owned())?
}

async fn kill_and_reap(
    child: Arc<tokio::sync::Mutex<Option<CommandChild>>>,
    mut output: Receiver<CommandEvent>,
    terminated: tokio::sync::watch::Sender<bool>,
) {
    if let Some(child) = child.lock().await.take() {
        kill_owned_child(child).await;
    }
    drain_until_termination(&mut output).await;
    let _ = terminated.send(true);
}

async fn kill_owned_child(child: CommandChild) {
    let pid = child.pid();
    let _ = tauri::async_runtime::spawn_blocking(move || kill_owned_process_tree(pid)).await;
    let _ = child.kill();
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum DrainOutcome {
    Terminated,
    UnexpectedOutput,
}

async fn drain_post_readiness(output: &mut Receiver<CommandEvent>) -> DrainOutcome {
    while let Some(event) = output.recv().await {
        match event {
            CommandEvent::Terminated(_) => return DrainOutcome::Terminated,
            CommandEvent::Stdout(_) | CommandEvent::Error(_) => {
                return DrainOutcome::UnexpectedOutput;
            }
            _ => {}
        }
    }
    DrainOutcome::Terminated
}

async fn drain_until_termination(output: &mut Receiver<CommandEvent>) {
    while !matches!(
        output.recv().await,
        Some(CommandEvent::Terminated(_)) | None
    ) {}
}

fn spawn_event_drain(
    app: AppHandle,
    child: Arc<tokio::sync::Mutex<Option<CommandChild>>>,
    mut output: Receiver<CommandEvent>,
    terminated: tokio::sync::watch::Sender<bool>,
) {
    tauri::async_runtime::spawn(async move {
        if drain_post_readiness(&mut output).await == DrainOutcome::UnexpectedOutput {
            let state = app.state::<DesktopState>();
            if !state.quitting.load(Ordering::Acquire) {
                state.service_ready.store(false, Ordering::Release);
                bootstrap_status(
                    &app,
                    "failed",
                    "Desktop service emitted unexpected output after readiness. Retry to start a fresh local service.",
                );
                if let Some(child) = child.lock().await.take() {
                    kill_owned_child(child).await;
                }
            }
            drain_until_termination(&mut output).await;
        }
        let _ = terminated.send(true);
    });
}

async fn wait_for_termination(
    terminated: &mut tokio::sync::watch::Receiver<bool>,
    timeout: Duration,
) -> bool {
    if *terminated.borrow() {
        return true;
    }
    tokio::time::timeout(timeout, terminated.wait_for(|value| *value))
        .await
        .is_ok()
}

fn monitor_child_exit(
    app: AppHandle,
    pid: u32,
    mut terminated: tokio::sync::watch::Receiver<bool>,
) {
    tauri::async_runtime::spawn(async move {
        if !*terminated.borrow() {
            let _ = terminated.wait_for(|value| *value).await;
        }
        let state = app.state::<DesktopState>();
        let quitting = state.quitting.load(Ordering::Acquire);
        let reported = state.child.lock().ok().is_some_and(|mut child| {
            let active_pid = child.as_ref().map(|managed| managed.pid);
            if active_pid == Some(pid) && !quitting {
                let was_ready = state.service_ready.swap(false, Ordering::AcqRel);
                child.take();
                should_report_child_exit(pid, active_pid, quitting, was_ready)
            } else {
                false
            }
        });
        if reported {
            bootstrap_status(
                &app,
                "failed",
                "Desktop service stopped unexpectedly. Retry to start a fresh local service.",
            );
        }
    });
}

fn exchange_capability(base_url: &url::Url, capability: &str) -> Result<String, String> {
    let body = serde_json::to_string(&serde_json::json!({"capability": capability}))
        .map_err(|_| "desktop session request failed")?;
    let response = request(
        base_url,
        "POST",
        "/g0litellama/v1/desktop/session",
        Some(&body),
        None,
    )?;
    if !response.starts_with("HTTP/1.1 204") && !response.starts_with("HTTP/1.0 204") {
        return Err("desktop session exchange failed".into());
    }
    response
        .lines()
        .find_map(|line| {
            line.strip_prefix("Set-Cookie:")
                .or_else(|| line.strip_prefix("set-cookie:"))
        })
        .and_then(|line| line.trim().split(';').next())
        .and_then(|pair| pair.strip_prefix("g0litellama_session="))
        .map(str::to_owned)
        .filter(|value| !value.is_empty())
        .ok_or_else(|| "desktop session exchange failed".into())
}

fn health_check(base_url: &url::Url, session: &str) -> Result<(), String> {
    let response = request(
        base_url,
        "GET",
        "/g0litellama/v1/health",
        None,
        Some(session),
    )?;
    if response.starts_with("HTTP/1.1 200") || response.starts_with("HTTP/1.0 200") {
        Ok(())
    } else {
        Err("desktop service health check failed".into())
    }
}

fn request(
    base_url: &url::Url,
    method: &str,
    path: &str,
    body: Option<&str>,
    session: Option<&str>,
) -> Result<String, String> {
    let host = base_url
        .host_str()
        .ok_or_else(|| "desktop service URL is invalid")?;
    let port = base_url
        .port_or_known_default()
        .ok_or_else(|| "desktop service URL is invalid")?;
    let mut stream =
        TcpStream::connect((host, port)).map_err(|_| "desktop service is unavailable")?;
    stream
        .set_read_timeout(Some(Duration::from_secs(3)))
        .map_err(|_| "desktop service is unavailable")?;
    let body = body.unwrap_or("");
    let cookie = session
        .map(|session| format!("Cookie: {SESSION_COOKIE}={session}\r\n"))
        .unwrap_or_default();
    let request = format!(
        "{method} {path} HTTP/1.1\r\nHost: {host}:{port}\r\nConnection: close\r\nContent-Type: application/json\r\nContent-Length: {}\r\n{cookie}\r\n{body}",
        body.len()
    );
    stream
        .write_all(request.as_bytes())
        .map_err(|_| "desktop service request failed")?;
    let mut response = String::new();
    stream
        .take(8 << 10)
        .read_to_string(&mut response)
        .map_err(|_| "desktop service request failed")?;
    Ok(response)
}

fn set_session_cookie(
    window: &WebviewWindow,
    base_url: &url::Url,
    session: &str,
) -> Result<(), String> {
    let host = base_url
        .host_str()
        .ok_or_else(|| "desktop service URL is invalid")?;
    // WebView cookie stores require an explicit domain. Readiness accepts only
    // numeric loopback literals, and a domain without a leading dot is exact-host.
    let cookie = Cookie::build((SESSION_COOKIE, session.to_owned()))
        .domain(host.to_owned())
        .path("/")
        .http_only(true)
        .same_site(SameSite::Strict)
        .build();
    window
        .set_cookie(cookie)
        .map_err(|_| "desktop session cookie could not be set".to_owned())
}

async fn quit(app: AppHandle) {
    let state = app.state::<DesktopState>();
    if !try_begin_quit(&state.quitting) {
        return;
    }
    let managed = state
        .child
        .lock()
        .ok()
        .and_then(|mut managed| managed.take());
    if let Some(mut managed) = managed {
        let already_exited = *managed.terminated.borrow();
        if !already_exited {
            if let Some(child) = managed.child.lock().await.as_mut() {
                let _ = child.write(b"quit\n");
            }
        }
        if !already_exited
            && !wait_for_termination(&mut managed.terminated, Duration::from_secs(2)).await
        {
            if let Some(child) = managed.child.lock().await.take() {
                kill_owned_child(child).await;
            }
            if managed
                .terminated
                .wait_for(|terminated| *terminated)
                .await
                .is_err()
            {
                bootstrap_status(
                    &app,
                    "failed",
                    "Desktop service termination could not be confirmed; the shell will remain open.",
                );
                show_main(&app);
                return;
            }
        }
    }
    app.exit(0);
}

fn try_begin_quit(quitting: &AtomicBool) -> bool {
    quitting
        .compare_exchange(false, true, Ordering::AcqRel, Ordering::Acquire)
        .is_ok()
}

fn should_intercept_exit(code: Option<i32>, quitting: bool) -> bool {
    code.is_none() && !quitting
}

fn start_is_already_active(error: &str) -> bool {
    matches!(error, SERVICE_STARTING | SERVICE_RUNNING)
}

fn report_start_failure(app: &AppHandle, error: &str) {
    if should_report_start_failure(error) {
        bootstrap_status(app, "failed", error);
    }
}

fn should_report_start_failure(error: &str) -> bool {
    !start_is_already_active(error)
}

fn should_report_child_exit(
    pid: u32,
    active_pid: Option<u32>,
    quitting: bool,
    was_ready: bool,
) -> bool {
    was_ready && !quitting && active_pid == Some(pid)
}

fn bootstrap_status(app: &AppHandle, state: &str, detail: &str) {
    let _ = app.emit(
        "desktop-bootstrap-status",
        BootstrapStatus { state, detail },
    );
}

pub fn run() {
    let builder = tauri::Builder::default();

    #[cfg(debug_assertions)]
    let builder = builder.plugin(
        tauri_plugin_mcp_bridge::Builder::new()
            .bind_address("127.0.0.1")
            .build(),
    );

    builder
        .plugin(tauri_plugin_single_instance::init(|app, _, _| {
            show_main(app)
        }))
        .plugin(tauri_plugin_dialog::init())
        .plugin(tauri_plugin_shell::init())
        .manage(DesktopState::default())
        .invoke_handler(tauri::generate_handler![
            select_directory,
            retry_desktop_service,
            quit_application
        ])
        .setup(|app| {
            let show = MenuItem::with_id(app, "show", "Show", true, None::<&str>)?;
            let hide = MenuItem::with_id(app, "hide", "Hide", true, None::<&str>)?;
            let quit_item = MenuItem::with_id(app, "quit", "Quit", true, None::<&str>)?;
            let menu = Menu::with_items(app, &[&show, &hide, &quit_item])?;
            let tray = tauri::tray::TrayIconBuilder::with_id("main")
                .menu(&menu)
                .icon(tauri::include_image!("icons/tray-icon.png"))
                .tooltip("g0liteLLaMa")
                .on_menu_event(|app, event| match event.id().as_ref() {
                    "show" => show_main(app),
                    "hide" => {
                        if let Ok(window) = main_window(app) {
                            let _ = window.hide();
                        }
                    }
                    "quit" => {
                        let handle = app.clone();
                        tauri::async_runtime::spawn(async move { quit(handle).await });
                    }
                    _ => {}
                });
            #[cfg(target_os = "macos")]
            let tray = tray.icon_as_template(true).title("G0");
            tray.build(app)?;
            let handle = app.handle().clone();
            show_main(&handle);
            bootstrap_status(&handle, "starting", "Starting the local desktop service.");
            tauri::async_runtime::spawn(async move {
                if let Err(error) = start_service(handle.clone()).await {
                    report_start_failure(&handle, &error);
                }
            });
            Ok(())
        })
        .on_window_event(|window, event| {
            if let tauri::WindowEvent::CloseRequested { api, .. } = event {
                let state = window.state::<DesktopState>();
                if !state.quitting.load(Ordering::Acquire) {
                    api.prevent_close();
                    let _ = window.hide();
                }
            }
        })
        .build(tauri::generate_context!())
        .expect("build desktop app")
        .run(|app, event| {
            if let RunEvent::ExitRequested { code, api, .. } = event {
                let state = app.state::<DesktopState>();
                if should_intercept_exit(code, state.quitting.load(Ordering::Acquire)) {
                    api.prevent_exit();
                    let handle = app.clone();
                    tauri::async_runtime::spawn(async move { quit(handle).await });
                }
            }
        });
}

#[cfg(test)]
mod tests {
    use super::*;
    use tauri_plugin_shell::process::TerminatedPayload;

    #[test]
    fn background_test_launch_does_not_focus_the_main_window() {
        assert!(!should_focus_main_window(Some("1")));
        assert!(should_focus_main_window(None));
    }

    #[test]
    fn sidecar_events_are_continuously_drained_until_termination() {
        tauri::async_runtime::block_on(async {
            let (events, mut output) = tauri::async_runtime::channel(1);
            let drain =
                tauri::async_runtime::spawn(async move { drain_post_readiness(&mut output).await });
            for sequence in 0..64 {
                events
                    .send(CommandEvent::Stderr(format!("log-{sequence}").into_bytes()))
                    .await
                    .unwrap();
            }
            events
                .send(CommandEvent::Terminated(TerminatedPayload {
                    code: Some(0),
                    signal: None,
                }))
                .await
                .unwrap();
            assert_eq!(drain.await.unwrap(), DrainOutcome::Terminated);
        });
    }

    #[test]
    fn second_stdout_record_is_rejected_after_readiness() {
        tauri::async_runtime::block_on(async {
            let (events, mut output) = tauri::async_runtime::channel(1);
            events
                .send(CommandEvent::Stdout(b"second readiness record".to_vec()))
                .await
                .unwrap();
            assert_eq!(
                drain_post_readiness(&mut output).await,
                DrainOutcome::UnexpectedOutput
            );
        });
    }

    #[test]
    fn readiness_deadline_is_global_despite_child_chatter() {
        tauri::async_runtime::block_on(async {
            let (events, mut output) = tauri::async_runtime::channel(1);
            tauri::async_runtime::spawn(async move {
                while events
                    .send(CommandEvent::Stderr(b"still starting".to_vec()))
                    .await
                    .is_ok()
                {
                    tokio::time::sleep(Duration::from_millis(1)).await;
                }
            });
            let started = std::time::Instant::now();
            assert_eq!(
                wait_for_readiness(&mut output, 42, Duration::from_millis(20)).await,
                Err("desktop service readiness timed out".to_owned())
            );
            assert!(started.elapsed() < Duration::from_millis(200));
        });
    }

    #[test]
    fn malformed_first_readiness_record_fails_immediately() {
        tauri::async_runtime::block_on(async {
            let (events, mut output) = tauri::async_runtime::channel(1);
            events
                .send(CommandEvent::Stdout(b"not-json".to_vec()))
                .await
                .unwrap();
            assert_eq!(
                wait_for_readiness(&mut output, 42, Duration::from_secs(1)).await,
                Err("desktop readiness is invalid".to_owned())
            );
        });
    }

    #[test]
    fn service_start_is_single_flight_and_releases_after_completion() {
        let state = DesktopState::default();
        let lease = try_begin_start(&state).unwrap();
        assert_eq!(try_begin_start(&state).unwrap_err(), SERVICE_STARTING);
        drop(lease);
        assert!(try_begin_start(&state).is_ok());
    }

    #[test]
    fn duplicate_retry_is_idempotent_while_service_starts_or_runs() {
        assert!(start_is_already_active(SERVICE_STARTING));
        assert!(start_is_already_active(SERVICE_RUNNING));
        assert!(!start_is_already_active(
            "desktop service readiness timed out"
        ));
        assert!(!should_report_start_failure(SERVICE_STARTING));
        assert!(!should_report_start_failure(SERVICE_RUNNING));
        assert!(should_report_start_failure(
            "desktop service readiness timed out"
        ));
    }

    #[test]
    fn native_exit_requests_enter_graceful_shutdown_only_once() {
        let quitting = AtomicBool::new(false);
        assert!(try_begin_quit(&quitting));
        assert!(!try_begin_quit(&quitting));
        assert!(should_intercept_exit(None, false));
        assert!(!should_intercept_exit(None, true));
        assert!(!should_intercept_exit(Some(0), false));
    }

    #[test]
    fn graceful_wait_is_bounded_before_escalation() {
        tauri::async_runtime::block_on(async {
            let (sender, mut terminated) = tokio::sync::watch::channel(false);
            assert!(!wait_for_termination(&mut terminated, Duration::ZERO).await);
            sender.send(true).unwrap();
            assert!(wait_for_termination(&mut terminated, Duration::ZERO).await);
        });
    }

    #[test]
    fn bootstrap_origin_accepts_tauri_platform_urls_and_exact_vite_dev_url() {
        for url in [
            "tauri://localhost",
            "http://tauri.localhost",
            "https://tauri.localhost",
            "http://127.0.0.1:5173",
        ] {
            assert!(is_bootstrap_url(&url::Url::parse(url).unwrap()), "{url}");
        }
        assert!(!is_bootstrap_url(
            &url::Url::parse("http://127.0.0.1:49152").unwrap()
        ));
    }

    #[test]
    fn bootstrap_retry_survives_service_origin_registration_race() {
        let current = url::Url::parse("http://127.0.0.1:5173").unwrap();
        assert!(is_retry_origin_allowed(
            &current,
            Some("http://127.0.0.1:64830")
        ));
    }

    #[test]
    fn only_the_active_child_reports_an_unexpected_exit() {
        assert!(should_report_child_exit(42, Some(42), false, true));
        assert!(!should_report_child_exit(42, Some(43), false, true));
        assert!(!should_report_child_exit(42, Some(42), true, true));
        assert!(!should_report_child_exit(42, Some(42), false, false));
    }

    #[test]
    fn crashed_service_origin_loses_privileged_ipc_trust() {
        let origin = "http://127.0.0.1:49152";
        assert!(is_trusted_service_origin(origin, Some(origin), true));
        assert!(!is_trusted_service_origin(origin, Some(origin), false));
        assert!(!is_trusted_service_origin(
            "http://127.0.0.1:49153",
            Some(origin),
            true
        ));
    }
}
