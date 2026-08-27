# Desktop Acceptance Evidence

Evidence is revision-specific. Generated bundles, screenshots, traces, models,
runtimes, and databases stay outside Git. Signing, notarization, updater, store,
telemetry, and autostart claims are intentionally absent.

## Platform matrix

| Platform | Build | Native lifecycle and UI | Status |
| --- | --- | --- | --- |
| macOS 26.5.2, Apple M2 Pro arm64 | `scripts/build-desktop.sh /private/tmp/g0litellama-spec-080-dist aarch64-apple-darwin` produced `.app` and unsigned `.dmg` | packaged launch, one service, second instance, shell-crash cleanup passed; deterministic close/hide, tray, long stream/chat, collision, retry, Quit escalation, and residue gates pass through the lifecycle suite | automated priority path accepted; interactive tray screenshot unavailable while the host was locked |
| macOS amd64 path | `scripts/build-desktop.sh /private/tmp/g0litellama-spec-080-dist x86_64-apple-darwin` produced a target-native sidecar, `.app`, and unsigned x64 `.dmg` | bundle contents and sidecar identity passed; native execution is not claimed on arm64 hardware | complete build-path evidence |
| Windows 11 Pro build 26200 ARM64 VM, x64 application target | native PowerShell build produced x64 NSIS and MSI installers; NSIS silent install exposed the icon, desktop executable, and CLI | installed app/CLI launch, one service, second instance, shell-crash cleanup, launch recovery, full Go suite, and x64 Rust suite passed under Windows x64 emulation; uninstall removed program files and preserved external data | automated priority path accepted; interactive native tray screenshot unavailable while the Mac host was locked |
| Linux, Debian 13.6 arm64 VM | native Bash path supports `aarch64`/`x86_64` GNU targets when WebKitGTK/GTK/tray/package prerequisites exist | active Wayland session found, but Go, Rust, Bun, WebKitGTK, tray development packages, and passwordless sudo were unavailable; no bundle was attempted or claimed | secondary prerequisite boundary confirmed, not release-blocking |

The macOS arm64 bundle contains `g0litellama-desktop`, one `g0litellama`
sidecar, UI assets, and platform icons. It contains no model, downloaded
runtime, database, backend evidence, user setting, WebView framework, or thin
CLI release directory. `scripts/build-release.*` continue to produce Go-only
TUI/headless/API executables without the `webassets` build tag.

## Security review

- CSP defaults to self, allows only exact loopback HTTP/WebSocket connection
  targets, and contains no remote HTTPS source or `unsafe-eval`.
- The main window has `core:default` and the application-owned `desktop-bridge`
  capability. The bridge permits directory selection, retry, and Quit only;
  bootstrap status remains an emitted event;
  no generic shell, filesystem, process, or HTTP command is available.
- Tauri launches only the target-named Go sidecar. The builder rejects an
  unsupported target or wrong executable format, so Cargo's test placeholder
  cannot pass a release build.
- Readiness accepts one bounded loopback URL and one-use capability. The secret
  is exchanged outside URLs/storage/logs for a host-only HttpOnly SameSite
  cookie. The Go service rejects untrusted origins and non-loopback desktop
  binds.
- Quit owns only its child process tree, uses graceful stdin first, then bounded
  escalation. Shell crash closes stdin; lifecycle tests require PID and listener
  residue to disappear.
- Windows installer uninstall removed the installed program files while a
  sentinel in the external application home survived. macOS bundle replacement
  has the same program/data separation; destructive data removal is never part
  of the installer path.
- Windows launch recovery identifies one unambiguous listener owner with native
  process APIs, keeps executable allowlisting fail-closed, and escalates only
  the documented `taskkill` force-required response. Its native process/listener
  test passed in the Windows VM.

No signing identities or update endpoints are configured. Artifact provenance
must therefore be established by the release operator's source revision and
hashes.

## WCAG 2.2 AA-oriented audit

| Area | Evidence/result |
| --- | --- |
| Keyboard and shortcuts | every workspace is keyboard reachable; command palette arrows/Enter/Escape work; focus returns to the trigger; no tested global shortcut conflict |
| Modal focus | command, recovery, reset, delete, runner-close, and chat rename/close dialogs use native modal focus containment and restore their trigger; destructive defaults focus the safe action |
| Names/order/live state | landmarks, workspace headings, controls, runner tables/tabs, progress, logs, service/task status, errors, and destructive confirmations have explicit names/roles/live regions |
| Contrast/non-color | light/dark primary text exceeds 4.5:1; all three accents (Bone, Iris, Peony) exceed 4.5:1 against the canvas in both themes; state labels pair words/icons with color; focus rings remain visible in both themes |
| Motion | `prefers-reduced-motion` collapses animation and transition duration without changing behavior |
| Reflow/text scaling | exact 1440x900 and 1280x800 viewports plus an effective 200% 640x400 CSS viewport keep page-wide overflow absent; Windows Chromium DPR 1.5 repeated the seven-workspace/reflow screenshot slice; rail compacts and inspector/logs become drawers before text shrinks |
| Targets | primary controls use 44 CSS-pixel targets; compact icon actions retain at least the WCAG 2.2 AA 24 CSS-pixel target or sufficient spacing; native title/tray controls retain platform sizing |

Automated browser and unit coverage found no critical keyboard, focus, label,
contrast, reduced-motion, destructive-confirmation, or reflow failure after the
runner/chat native-dialog correction. The Windows screenshot slice used a 1.5
device scale factor at 1280x800 CSS pixels; the VM's actual desktop was at 200%,
so this is browser-equivalent 150% evidence rather than a native WebView claim.
Platform screen-reader announcement order (VoiceOver and Narrator) and native
tray/window rendering remain manual release checks, not assumed passes.

## Performance

Measured 2026-07-23 on a MacBook Pro (Apple M2 Pro, 10 cores, 16 GB), macOS
26.5.2, native arm64 unsigned release bundle, warm filesystem cache. Three
process starts should be sampled for a formal release; the raw phase-10 sample
below is one fresh build/run and is not presented as a benchmark distribution.

| Measurement | Raw result | Soft target / interpretation |
| --- | ---: | --- |
| production JS+CSS | 365,256 B raw; 99,041 B gzip | below 180-300 KB compressed |
| JS | 260,738 B raw; 78,855 B gzip | measured from all emitted JS chunks |
| CSS | 104,518 B raw; 20,186 B gzip | measured from emitted CSS |
| frontend synchronous mount | 21.900 ms | better than the 25-60 ms soft range; Playwright/Chromium production code path |
| cold process start to Go loopback listener | 502 ms | inside 0.30-0.65 s proxy target; authenticated WebView interactive time was not separately observable by CLI and is not claimed |
| stabilized controller RSS | 93,536 KiB | release Tauri controller after five seconds |
| stabilized Go sidecar RSS | 23,328 KiB | release embedded service after five seconds |
| controller + sidecar RSS | 116,864 KiB (114.1 MiB) | inside 85-155 MB soft footprint |
| 5,000-log burst JS heap delta | 5,731,272 B (5.47 MiB) | browser sends 5,000 entries; UI remains bounded to the newest 500 |
| `.app` / `.dmg` | 38,428,672 B / 16,807,940 B | informational; no models/runtimes/user data |

Bundle bytes use `stat` plus `gzip -9` per emitted JS/CSS asset. RSS uses `ps`
after five seconds. Launch timing starts immediately before process creation and
ends when the owned Go sidecar has a loopback listener. Frontend and long-log
figures come from the browser performance gate; the heap check fails above a
32 MiB delta.

Windows 11 Pro build 26200 ran the x64 package under Windows-on-ARM emulation in
an 8 GB VM. Three installed process samples measured 1,441.0, 698.8, and 757.1
ms from launch to owned loopback listener (757.1 ms median), with combined
controller/sidecar footprints of 77,561,856, 77,070,336, and 77,508,608 bytes.
RAM stayed inside the soft range. The median launch exceeded 650 ms and browser
frontend initialization measured 224.2 ms, above 60 ms; both misses are reported
without relabelling them as passes because x64 emulation is a material factor.
The long-log browser delta was 1,935,760 bytes and remained well below the 32 MiB
guardrail.

## Release checklist

Run the verification commands listed in the active packaging spec. The current
revision completed macOS arm64/amd64 bundles, Windows x64 installers, native
installed lifecycle/uninstall checks, all seven browser workspaces, and the
required CSS viewport/DPR matrix. A signed release still requires direct native
inspection of tray/window behavior, unsigned OS warnings, and VoiceOver/Narrator
announcement order. Finally remove temporary screenshots, bundles, test homes,
processes, and listeners before archiving.
