//! Two-tier NTPv4/SNTP 48-byte UDP packet synchronization with HTTP `/api/v1/time` fallback
//! and local monotonic clock calibration (`Instant`-backed, immune to wall-clock jumps).

use std::net::{ToSocketAddrs, UdpSocket};
use std::time::{Duration, Instant, SystemTime, UNIX_EPOCH};

use crate::http_lite::{http_get, ParsedUrl};
use crate::json::JsonValue;

/// Seconds between NTP prime epoch (1900-01-01) and Unix epoch (1970-01-01).
pub const NTP_EPOCH_OFFSET: u64 = 2_208_988_800;

#[derive(Debug, Clone, PartialEq)]
pub struct TimeSyncResult {
    pub offset_ms: i64,
    pub rtt_ms: i64,
    pub source: String,
    pub stratum: u8,
    pub offline_fallback: bool,
}

#[derive(Debug, Clone)]
pub struct MonotonicClock {
    anchor_instant: Instant,
    anchor_calibrated_unix_ms: i64,
    pub sync_info: TimeSyncResult,
}

impl MonotonicClock {
    pub fn from_sync(sync_info: TimeSyncResult) -> Self {
        let now_unix_ms = system_unix_ms();
        Self {
            anchor_instant: Instant::now(),
            anchor_calibrated_unix_ms: now_unix_ms.saturating_add(sync_info.offset_ms),
            sync_info,
        }
    }

    /// Returns monotonically non-decreasing calibrated Unix timestamp in milliseconds.
    pub fn now_ms(&self) -> i64 {
        let elapsed_ms = self.anchor_instant.elapsed().as_millis() as i64;
        self.anchor_calibrated_unix_ms.saturating_add(elapsed_ms)
    }

    pub fn offset_ms(&self) -> i64 {
        self.sync_info.offset_ms
    }
}

pub fn system_unix_ms() -> i64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .unwrap_or(Duration::ZERO)
        .as_millis() as i64
}

pub fn unix_nanos_to_ntp(unix_secs: u64, subsec_nanos: u32) -> (u32, u32) {
    let ntp_secs = unix_secs.wrapping_add(NTP_EPOCH_OFFSET) as u32;
    let frac = (((subsec_nanos as u64) << 32) / 1_000_000_000) as u32;
    (ntp_secs, frac)
}

pub fn ntp_to_unix_ms(ntp_secs: u32, ntp_frac: u32) -> i64 {
    let unix_secs = (ntp_secs as i64) - (NTP_EPOCH_OFFSET as i64);
    let nanos = ((ntp_frac as u64) * 1_000_000_000) >> 32;
    unix_secs * 1000 + (nanos as i64) / 1_000_000
}

/// Encodes a standard 48-byte RFC 4330 SNTPv4 client request packet (LI=0, VN=4, Mode=3).
pub fn encode_sntp_request(t1_unix_ms: i64) -> [u8; 48] {
    let mut pkt = [0u8; 48];
    pkt[0] = 0x23; // LI = 0 (00), VN = 4 (100), Mode = 3 Client (011)
    let secs = (t1_unix_ms.div_euclid(1000)) as u64;
    let nanos = ((t1_unix_ms.rem_euclid(1000)) as u32) * 1_000_000;
    let (ntp_sec, ntp_frac) = unix_nanos_to_ntp(secs, nanos);
    pkt[40..44].copy_from_slice(&ntp_sec.to_be_bytes());
    pkt[44..48].copy_from_slice(&ntp_frac.to_be_bytes());
    pkt
}

/// Encodes a 48-byte SNTPv4 server response packet (useful for testing & local peer simulation).
pub fn encode_sntp_server_response(
    req: &[u8; 48],
    rx_unix_ms: i64,
    tx_unix_ms: i64,
    stratum: u8,
) -> [u8; 48] {
    let mut resp = [0u8; 48];
    let vn = (req[0] >> 3) & 0x07;
    let vn = if vn == 0 { 4 } else { vn };
    resp[0] = (vn << 3) | 4; // LI=0, Mode=4 (Server)
    resp[1] = stratum;
    resp[2] = 6;
    resp[3] = 0xEC;
    resp[12..16].copy_from_slice(b"XCPC");

    let rx_secs = (rx_unix_ms.div_euclid(1000)) as u64;
    let rx_nanos = ((rx_unix_ms.rem_euclid(1000)) as u32) * 1_000_000;
    let (rx_s, rx_f) = unix_nanos_to_ntp(rx_secs, rx_nanos);

    let tx_secs = (tx_unix_ms.div_euclid(1000)) as u64;
    let tx_nanos = ((tx_unix_ms.rem_euclid(1000)) as u32) * 1_000_000;
    let (tx_s, tx_f) = unix_nanos_to_ntp(tx_secs, tx_nanos);

    // Reference timestamp
    resp[16..20].copy_from_slice(&rx_s.to_be_bytes());
    resp[20..24].copy_from_slice(&rx_f.to_be_bytes());
    // Originate timestamp echoed from client transmit
    resp[24..32].copy_from_slice(&req[40..48]);
    // Receive timestamp (t2)
    resp[32..36].copy_from_slice(&rx_s.to_be_bytes());
    resp[36..40].copy_from_slice(&rx_f.to_be_bytes());
    // Transmit timestamp (t3)
    resp[40..44].copy_from_slice(&tx_s.to_be_bytes());
    resp[44..48].copy_from_slice(&tx_f.to_be_bytes());
    resp
}

#[derive(Debug, Clone, PartialEq)]
pub struct DecodedSntpPacket {
    pub mode: u8,
    pub stratum: u8,
    pub originate_ms: i64,
    pub receive_ms: i64,
    pub transmit_ms: i64,
}

/// Decodes a 48-byte SNTPv4 response and validates basic server fields.
pub fn decode_sntp_response(pkt: &[u8]) -> Result<DecodedSntpPacket, String> {
    if pkt.len() < 48 {
        return Err(format!("SNTP packet too short: {} bytes", pkt.len()));
    }
    let mode = pkt[0] & 0x07;
    if mode != 4 && mode != 5 {
        return Err(format!("unexpected NTP mode {}", mode));
    }
    let stratum = pkt[1];
    if stratum == 0 {
        return Err("NTP Kiss-o'-Death (stratum 0)".to_string());
    }
    let orig_s = u32::from_be_bytes([pkt[24], pkt[25], pkt[26], pkt[27]]);
    let orig_f = u32::from_be_bytes([pkt[28], pkt[29], pkt[30], pkt[31]]);
    let rx_s = u32::from_be_bytes([pkt[32], pkt[33], pkt[34], pkt[35]]);
    let rx_f = u32::from_be_bytes([pkt[36], pkt[37], pkt[38], pkt[39]]);
    let tx_s = u32::from_be_bytes([pkt[40], pkt[41], pkt[42], pkt[43]]);
    let tx_f = u32::from_be_bytes([pkt[44], pkt[45], pkt[46], pkt[47]]);

    if tx_s == 0 {
        return Err("NTP transmit timestamp is zero".to_string());
    }

    Ok(DecodedSntpPacket {
        mode,
        stratum,
        originate_ms: ntp_to_unix_ms(orig_s, orig_f),
        receive_ms: ntp_to_unix_ms(rx_s, rx_f),
        transmit_ms: ntp_to_unix_ms(tx_s, tx_f),
    })
}

/// Computes `(offset_ms, rtt_ms)` using standard RFC 4330 formula:
/// `offset = ((t2 - t1) + (t3 - t4)) / 2`, `rtt = (t4 - t1) - (t3 - t2)`.
pub fn compute_ntp_offset_and_rtt(t1_ms: i64, t2_ms: i64, t3_ms: i64, t4_ms: i64) -> (i64, i64) {
    let offset = ((t2_ms - t1_ms) + (t3_ms - t4_ms)) / 2;
    let rtt = ((t4_ms - t1_ms) - (t3_ms - t2_ms)).max(0);
    (offset, rtt)
}

pub fn sync_via_udp_sntp(ntp_addr: &str, timeout: Duration) -> Result<TimeSyncResult, String> {
    let addr = ntp_addr
        .to_socket_addrs()
        .map_err(|e| format!("resolve NTP addr {} failed: {}", ntp_addr, e))?
        .next()
        .ok_or_else(|| format!("no socket addr for {}", ntp_addr))?;

    let bind_addr = if addr.is_ipv4() { "0.0.0.0:0" } else { "[::]:0" };
    let sock = UdpSocket::bind(bind_addr).map_err(|e| format!("bind UDP failed: {}", e))?;
    let _ = sock.set_read_timeout(Some(timeout));
    let _ = sock.set_write_timeout(Some(timeout));

    let t1_ms = system_unix_ms();
    let monotonic_start = Instant::now();
    let req = encode_sntp_request(t1_ms);
    sock.send_to(&req, addr)
        .map_err(|e| format!("send SNTP UDP to {} failed: {}", ntp_addr, e))?;

    let mut resp = [0u8; 48];
    let (n, _) = sock
        .recv_from(&mut resp)
        .map_err(|e| format!("recv SNTP UDP from {} failed: {}", ntp_addr, e))?;
    let t4_ms = t1_ms + monotonic_start.elapsed().as_millis() as i64;

    let decoded = decode_sntp_response(&resp[..n])?;
    let (offset_ms, rtt_ms) =
        compute_ntp_offset_and_rtt(t1_ms, decoded.receive_ms, decoded.transmit_ms, t4_ms);

    Ok(TimeSyncResult {
        offset_ms,
        rtt_ms,
        source: format!("udp-sntp://{}", ntp_addr),
        stratum: decoded.stratum,
        offline_fallback: false,
    })
}

/// Synchronizes via `GET {server}/api/v1/time` (and attempts server-advertised UDP NTP port first if present).
pub fn sync_via_http_time(server_url: &str, timeout: Duration) -> Result<(TimeSyncResult, Option<String>), String> {
    let url = format!("{}/api/v1/time", server_url.trim_end_matches('/'));
    let t1_ms = system_unix_ms();
    let start = Instant::now();
    let resp = http_get(&url, timeout)?;
    let rtt_ms = start.elapsed().as_millis() as i64;
    let t4_ms = t1_ms + rtt_ms;

    if resp.status != 200 {
        return Err(format!("GET /api/v1/time returned HTTP {}", resp.status));
    }

    let text = resp.text()?;
    let json = JsonValue::parse(&text)?;
    let server_time_ms = json
        .get("server_time_ms")
        .and_then(|v| v.as_i64())
        .ok_or_else(|| "missing server_time_ms in /api/v1/time".to_string())?;

    let mut stratum = 3u8;
    let mut advertised_udp: Option<String> = None;
    if let Some(st) = json.get("ntp_status") {
        if let Some(s) = st.get("stratum").and_then(|v| v.as_u64()) {
            stratum = s as u8;
        }
        if let Some(listen_addr) = st.get("listen_udp_addr").and_then(|v| v.as_str()) {
            if !listen_addr.is_empty() && listen_addr != "disabled" {
                advertised_udp = normalize_advertised_udp_addr(server_url, listen_addr);
            }
        }
    }

    let midpoint_ms = t1_ms + (t4_ms - t1_ms) / 2;
    let offset_ms = server_time_ms - midpoint_ms;

    Ok((
        TimeSyncResult {
            offset_ms,
            rtt_ms,
            source: url,
            stratum,
            offline_fallback: false,
        },
        advertised_udp,
    ))
}

fn normalize_advertised_udp_addr(server_url: &str, listen_addr: &str) -> Option<String> {
    let parsed_server = ParsedUrl::parse(server_url).ok()?;
    if let Some(port_str) = listen_addr.strip_prefix(':') {
        return Some(format!("{}:{}", parsed_server.host, port_str));
    }
    if let Some((_, port_str)) = listen_addr.rsplit_once(':') {
        if listen_addr.starts_with("0.0.0.0:") || listen_addr.starts_with("[::]:") || listen_addr.starts_with("::") {
            return Some(format!("{}:{}", parsed_server.host, port_str));
        }
        return Some(listen_addr.to_string());
    }
    None
}

/// Calibrates local monotonic clock:
/// 1. If `explicit_ntp_addr` is provided, tries 48-byte UDP SNTP directly.
/// 2. Otherwise tries default `<server_host>:8123` / `<server_host>:123` quickly, or queries `GET /api/v1/time`
///    (and upgrades to UDP SNTP if the server advertises `ntp_status.listen_udp_addr`).
/// 3. If central server is completely unreachable (offline emergency!), returns a zero-offset monotonic clock
///    with `offline_fallback = true` so client startup is NEVER blocked!
pub fn calibrate_monotonic_clock(
    server_url: &str,
    explicit_ntp_addr: Option<&str>,
    timeout: Duration,
) -> MonotonicClock {
    if let Some(ntp_addr) = explicit_ntp_addr {
        if !ntp_addr.is_empty() {
            if let Ok(res) = sync_via_udp_sntp(ntp_addr, timeout) {
                return MonotonicClock::from_sync(res);
            }
        }
    }

    // Try fast UDP SNTP on common xcpc-hub UDP port (1123 / 123) before HTTP
    if let Ok(parsed) = ParsedUrl::parse(server_url) {
        let udp_probe_timeout = timeout.min(Duration::from_millis(350));
        for port in [1123u16, 123u16] {
            let candidate = format!("{}:{}", parsed.host, port);
            if let Ok(res) = sync_via_udp_sntp(&candidate, udp_probe_timeout) {
                return MonotonicClock::from_sync(res);
            }
        }
    }

    // Query HTTP /api/v1/time (and optionally refine via advertised UDP NTP socket)
    if let Ok((http_sync, adv_udp)) = sync_via_http_time(server_url, timeout) {
        if let Some(udp_addr) = adv_udp {
            if let Ok(udp_sync) = sync_via_udp_sntp(&udp_addr, timeout.min(Duration::from_millis(500))) {
                return MonotonicClock::from_sync(udp_sync);
            }
        }
        return MonotonicClock::from_sync(http_sync);
    }

    MonotonicClock::from_sync(TimeSyncResult {
        offset_ms: 0,
        rtt_ms: 0,
        source: "local-monotonic-offline".to_string(),
        stratum: 16,
        offline_fallback: true,
    })
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::thread;

    #[test]
    fn test_ntp_packet_codec_and_offset_math() {
        let client_t1 = 1_764_500_000_250i64;
        let req = encode_sntp_request(client_t1);
        assert_eq!(req.len(), 48);
        assert_eq!(req[0], 0x23);

        // Simulate server clock ahead by +1500ms, processing time 10ms, network 20ms each way
        let server_rx = client_t1 + 20 + 1500;
        let server_tx = server_rx + 10;
        let client_t4 = client_t1 + 50;

        let resp = encode_sntp_server_response(&req, server_rx, server_tx, 3);
        let decoded = decode_sntp_response(&resp).expect("decode SNTP response");
        assert_eq!(decoded.mode, 4);
        assert_eq!(decoded.stratum, 3);
        assert!((decoded.originate_ms - client_t1).abs() <= 1);
        assert!((decoded.receive_ms - server_rx).abs() <= 1);
        assert!((decoded.transmit_ms - server_tx).abs() <= 1);

        let (offset_ms, rtt_ms) = compute_ntp_offset_and_rtt(
            client_t1,
            decoded.receive_ms,
            decoded.transmit_ms,
            client_t4,
        );
        assert!((offset_ms - 1500).abs() <= 2, "expected ~1500ms offset, got {}", offset_ms);
        assert!((rtt_ms - 40).abs() <= 2, "expected ~40ms rtt, got {}", rtt_ms);
    }

    #[test]
    fn test_live_udp_sntp_roundtrip() {
        let server_sock = UdpSocket::bind("127.0.0.1:0").expect("bind mock NTP UDP");
        let server_addr = server_sock.local_addr().unwrap();

        let handle = thread::spawn(move || {
            let mut buf = [0u8; 48];
            let (n, peer) = server_sock.recv_from(&mut buf).expect("recv req");
            assert_eq!(n, 48);
            // Pretend server is +2500ms ahead of local machine
            let fake_now = system_unix_ms() + 2500;
            let resp = encode_sntp_server_response(&buf, fake_now, fake_now + 2, 3);
            server_sock.send_to(&resp, peer).expect("send resp");
        });

        let sync = sync_via_udp_sntp(&server_addr.to_string(), Duration::from_secs(2))
            .expect("UDP SNTP sync should succeed");
        handle.join().unwrap();

        assert!(!sync.offline_fallback);
        assert_eq!(sync.stratum, 3);
        assert!(
            (sync.offset_ms - 2500).abs() < 120,
            "offset should be near +2500ms, got {}",
            sync.offset_ms
        );

        let clock = MonotonicClock::from_sync(sync);
        let t_a = clock.now_ms();
        thread::sleep(Duration::from_millis(15));
        let t_b = clock.now_ms();
        assert!(t_b >= t_a + 10);
    }
}
