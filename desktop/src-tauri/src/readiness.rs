use serde::Deserialize;
use std::net::IpAddr;
use url::Url;

pub const MAX_READINESS_BYTES: usize = 4 << 10;
pub const MAX_CAPABILITY_BYTES: usize = 512;
const PROTOCOL_VERSION: u8 = 1;

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Readiness {
    pub pid: u32,
    pub base_url: Url,
    pub capability: String,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum ReadinessError {
    TooLarge,
    ExtraRecord,
    InvalidRecord,
    ProtocolMismatch,
    PidMismatch,
    InvalidBaseUrl,
    InvalidCapability,
}

impl std::fmt::Display for ReadinessError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        let message = match self {
            Self::TooLarge => "desktop readiness exceeds its size limit",
            Self::ExtraRecord => "desktop readiness contains more than one record",
            Self::InvalidRecord => "desktop readiness is invalid",
            Self::ProtocolMismatch => "desktop readiness protocol is unsupported",
            Self::PidMismatch => "desktop readiness belongs to a different child",
            Self::InvalidBaseUrl => "desktop readiness base URL is invalid",
            Self::InvalidCapability => "desktop readiness capability is invalid",
        };
        f.write_str(message)
    }
}

impl std::error::Error for ReadinessError {}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct WireReadiness {
    #[serde(rename = "protocolVersion")]
    protocol_version: u8,
    pid: u32,
    #[serde(rename = "baseURL")]
    base_url: String,
    capability: String,
}

/// Parses the one readiness line emitted by the exact child process we spawned.
/// Errors intentionally do not retain or display the bootstrap capability.
pub fn parse_readiness(input: &[u8], expected_pid: u32) -> Result<Readiness, ReadinessError> {
    if input.is_empty() || input.len() > MAX_READINESS_BYTES {
        return Err(ReadinessError::TooLarge);
    }
    let input = std::str::from_utf8(input).map_err(|_| ReadinessError::InvalidRecord)?;
    let (record, remainder) = match input.split_once('\n') {
        Some((line, rest)) => (line.trim_end_matches('\r'), rest),
        None => (input, ""),
    };
    if !remainder.trim().is_empty() {
        return Err(ReadinessError::ExtraRecord);
    }
    let wire: WireReadiness =
        serde_json::from_str(record).map_err(|_| ReadinessError::InvalidRecord)?;
    if wire.protocol_version != PROTOCOL_VERSION {
        return Err(ReadinessError::ProtocolMismatch);
    }
    if wire.pid != expected_pid || wire.pid == 0 {
        return Err(ReadinessError::PidMismatch);
    }
    if wire.capability.is_empty() || wire.capability.len() > MAX_CAPABILITY_BYTES {
        return Err(ReadinessError::InvalidCapability);
    }
    let base_url = parse_loopback_origin(&wire.base_url)?;
    Ok(Readiness {
        pid: wire.pid,
        base_url,
        capability: wire.capability,
    })
}

fn parse_loopback_origin(value: &str) -> Result<Url, ReadinessError> {
    let url = Url::parse(value).map_err(|_| ReadinessError::InvalidBaseUrl)?;
    let is_loopback = url
        .host_str()
        .and_then(|host| host.parse::<IpAddr>().ok())
        .is_some_and(|ip| ip.is_loopback());
    if url.scheme() != "http"
        || !is_loopback
        || url.port().filter(|port| *port > 0).is_none()
        || !url.username().is_empty()
        || url.password().is_some()
        || url.path() != "/"
        || url.query().is_some()
        || url.fragment().is_some()
    {
        return Err(ReadinessError::InvalidBaseUrl);
    }
    Ok(url)
}

pub fn redact_secret(value: &str, secret: &str) -> String {
    if secret.is_empty() {
        value.to_owned()
    } else {
        value.replace(secret, "[redacted]")
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn record(pid: u32) -> String {
        format!(
            r#"{{"protocolVersion":1,"pid":{pid},"baseURL":"http://127.0.0.1:9876","capability":"top-secret"}}"#
        )
    }

    #[test]
    fn accepts_one_valid_readiness_record() {
        let parsed = parse_readiness(format!("{}\n  \r\n", record(42)).as_bytes(), 42).unwrap();
        assert_eq!(parsed.pid, 42);
        assert_eq!(parsed.base_url.as_str(), "http://127.0.0.1:9876/");
        assert_eq!(parsed.capability, "top-secret");
    }

    #[test]
    fn rejects_every_identity_mismatch() {
        for (name, value, expected, want) in [
            (
                "protocol",
                record(42).replace("\"protocolVersion\":1", "\"protocolVersion\":2"),
                42,
                ReadinessError::ProtocolMismatch,
            ),
            ("pid", record(42), 43, ReadinessError::PidMismatch),
            (
                "scheme",
                record(42).replace("http://", "https://"),
                42,
                ReadinessError::InvalidBaseUrl,
            ),
            (
                "host",
                record(42).replace("127.0.0.1", "example.com"),
                42,
                ReadinessError::InvalidBaseUrl,
            ),
            (
                "hostname",
                record(42).replace("127.0.0.1", "localhost"),
                42,
                ReadinessError::InvalidBaseUrl,
            ),
            (
                "port",
                record(42).replace(":9876", ""),
                42,
                ReadinessError::InvalidBaseUrl,
            ),
            (
                "path",
                record(42).replace(":9876\"", ":9876/path\""),
                42,
                ReadinessError::InvalidBaseUrl,
            ),
            (
                "query",
                record(42).replace(":9876\"", ":9876/?q=1\""),
                42,
                ReadinessError::InvalidBaseUrl,
            ),
            (
                "fragment",
                record(42).replace(":9876\"", ":9876/#part\""),
                42,
                ReadinessError::InvalidBaseUrl,
            ),
            (
                "user",
                record(42).replace("http://", "http://user@"),
                42,
                ReadinessError::InvalidBaseUrl,
            ),
            (
                "password",
                record(42).replace("http://", "http://user:pass@"),
                42,
                ReadinessError::InvalidBaseUrl,
            ),
            (
                "zero port",
                record(42).replace(":9876", ":0"),
                42,
                ReadinessError::InvalidBaseUrl,
            ),
            (
                "empty capability",
                record(42).replace("top-secret", ""),
                42,
                ReadinessError::InvalidCapability,
            ),
        ] {
            assert_eq!(
                parse_readiness(value.as_bytes(), expected),
                Err(want),
                "{name}"
            );
        }
    }

    #[test]
    fn rejects_bounds_and_extra_records() {
        assert_eq!(
            parse_readiness(&vec![b'x'; MAX_READINESS_BYTES + 1], 42),
            Err(ReadinessError::TooLarge)
        );
        assert_eq!(
            parse_readiness(format!("{}\n{}", record(42), record(42)).as_bytes(), 42),
            Err(ReadinessError::ExtraRecord)
        );
        let oversized = record(42).replace("top-secret", &"x".repeat(MAX_CAPABILITY_BYTES + 1));
        assert_eq!(
            parse_readiness(oversized.as_bytes(), 42),
            Err(ReadinessError::InvalidCapability)
        );
    }

    #[test]
    fn errors_never_expose_capability() {
        let secret = "top-secret";
        let error =
            parse_readiness(record(42).replace("http://", "https://").as_bytes(), 42).unwrap_err();
        assert!(!error.to_string().contains(secret));
        assert_eq!(
            redact_secret("failed top-secret top-secret", secret),
            "failed [redacted] [redacted]"
        );
    }
}
