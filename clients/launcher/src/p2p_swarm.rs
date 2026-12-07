//! LAN P2P Swarm Engine:
//! 1. Local HTTP Peer Seeder (`GET /chunks/<sha256>`, `GET /health`)
//! 2. Same-Subnet UDP Broadcast Beacon Discovery (`ANNOUNCE` / `WHO_HAS` / `HAVE`)
//! 3. Central Tracker Coordination (`POST /api/v1/p2p/peers/announce`)
//! 4. Concurrent Swarm Chunk Fetcher with LAN-first priority, `307 Redirect` following,
//!    `X-LAN-Peers` failover, and `429 Retry-After` seeder slot backoff.

use std::collections::{BTreeMap, HashMap, HashSet};
use std::io::{Read, Write};
use std::net::{Ipv4Addr, SocketAddr, TcpListener, TcpStream, UdpSocket};
use std::sync::atomic::{AtomicBool, AtomicUsize, Ordering};
use std::sync::{Arc, Mutex, RwLock};
use std::thread::{self, JoinHandle};
use std::time::{Duration, Instant};

use crate::cas_cache::{CasCache, ChunkMeta};
use crate::http_lite::{http_get, http_post_json, url_encode_component, ParsedUrl};
use crate::json::JsonValue;
use crate::sha256::is_valid_sha256_hex;

pub const BEACON_MAGIC: &str = "XCPC_LAN_BEACON_V1";
pub const DEFAULT_BEACON_PORT: u16 = 19528;

#[derive(Debug, Clone)]
pub struct PeerInfo {
    pub client_id: String,
    pub room_id: String,
    pub subnet_cidr: String,
    pub peer_url: String,
    pub last_seen: Instant,
}

#[derive(Debug, Default)]
pub struct SwarmStats {
    pub peer_hits: usize,
    pub origin_hits: usize,
    pub retry_429_count: usize,
    pub redirect_307_count: usize,
}

/// Local lightweight HTTP/1.1 Peer Seeder serving `GET /chunks/<sha256>` from `CasCache`.
pub struct PeerSeeder {
    listen_addr: SocketAddr,
    peer_url: String,
    stop_flag: Arc<AtomicBool>,
    served_count: Arc<AtomicUsize>,
    join_handle: Option<JoinHandle<()>>,
}

impl PeerSeeder {
    pub fn start(
        cache: CasCache,
        bind_port: u16,
        advertise_ip: &str,
        client_id: String,
    ) -> Result<Self, String> {
        let listener = TcpListener::bind(("0.0.0.0", bind_port))
            .map_err(|e| format!("bind PeerSeeder port {} failed: {}", bind_port, e))?;
        listener
            .set_nonblocking(true)
            .map_err(|e| format!("set_nonblocking failed: {}", e))?;
        let listen_addr = listener
            .local_addr()
            .map_err(|e| format!("local_addr failed: {}", e))?;
        let peer_url = format!("http://{}:{}", advertise_ip, listen_addr.port());

        let stop_flag = Arc::new(AtomicBool::new(false));
        let served_count = Arc::new(AtomicUsize::new(0));

        let stop_clone = Arc::clone(&stop_flag);
        let served_clone = Arc::clone(&served_count);

        let handle = thread::spawn(move || {
            while !stop_clone.load(Ordering::Relaxed) {
                match listener.accept() {
                    Ok((stream, _peer)) => {
                        let cache_c = cache.clone();
                        let cid_c = client_id.clone();
                        let served_c = Arc::clone(&served_clone);
                        thread::spawn(move || {
                            handle_seeder_conn(stream, &cache_c, &cid_c, &served_c);
                        });
                    }
                    Err(ref e) if e.kind() == std::io::ErrorKind::WouldBlock => {
                        thread::sleep(Duration::from_millis(15));
                    }
                    Err(_) => {
                        thread::sleep(Duration::from_millis(25));
                    }
                }
            }
        });

        Ok(Self {
            listen_addr,
            peer_url,
            stop_flag,
            served_count,
            join_handle: Some(handle),
        })
    }

    pub fn peer_url(&self) -> &str {
        &self.peer_url
    }

    pub fn port(&self) -> u16 {
        self.listen_addr.port()
    }

    pub fn served_chunks(&self) -> usize {
        self.served_count.load(Ordering::Relaxed)
    }

    pub fn stop(&mut self) {
        self.stop_flag.store(true, Ordering::Relaxed);
        let _ = TcpStream::connect_timeout(
            &SocketAddr::from(([127, 0, 0, 1], self.listen_addr.port())),
            Duration::from_millis(50),
        );
        if let Some(h) = self.join_handle.take() {
            let _ = h.join();
        }
    }
}

impl Drop for PeerSeeder {
    fn drop(&mut self) {
        self.stop();
    }
}

fn handle_seeder_conn(
    mut stream: TcpStream,
    cache: &CasCache,
    client_id: &str,
    served_count: &AtomicUsize,
) {
    let _ = stream.set_read_timeout(Some(Duration::from_secs(3)));
    let _ = stream.set_write_timeout(Some(Duration::from_secs(10)));

    let mut req_buf = [0u8; 2048];
    let n = match stream.read(&mut req_buf) {
        Ok(n) if n > 0 => n,
        _ => return,
    };
    let req_str = match std::str::from_utf8(&req_buf[..n]) {
        Ok(s) => s,
        Err(_) => return,
    };
    let first_line = req_str.lines().next().unwrap_or("");
    let mut parts = first_line.split_whitespace();
    let method = parts.next().unwrap_or("");
    let raw_path = parts.next().unwrap_or("");
    let path = raw_path.split('?').next().unwrap_or("");

    if method != "GET" {
        let _ = write_http_reply(&mut stream, 405, "text/plain", b"Method Not Allowed");
        return;
    }

    if path == "/health" {
        let body = format!(r#"{{"status":"ok","client_id":"{}"}}"#, client_id);
        let _ = write_http_reply(&mut stream, 200, "application/json", body.as_bytes());
        return;
    }

    if let Some(sha) = path.strip_prefix("/chunks/") {
        let sha_clean = sha.trim().to_ascii_lowercase();
        if !is_valid_sha256_hex(&sha_clean) {
            let _ = write_http_reply(&mut stream, 400, "text/plain", b"Invalid SHA256");
            return;
        }
        match cache.read_chunk(&sha_clean) {
            Ok(bytes) => {
                if write_http_reply(&mut stream, 200, "application/octet-stream", &bytes).is_ok() {
                    served_count.fetch_add(1, Ordering::Relaxed);
                }
            }
            Err(_) => {
                let _ = write_http_reply(&mut stream, 404, "text/plain", b"Chunk Not Found");
            }
        }
        return;
    }

    let _ = write_http_reply(&mut stream, 404, "text/plain", b"Not Found");
}

fn write_http_reply(
    stream: &mut TcpStream,
    status: u16,
    content_type: &str,
    body: &[u8],
) -> std::io::Result<()> {
    let reason = match status {
        200 => "OK",
        400 => "Bad Request",
        404 => "Not Found",
        405 => "Method Not Allowed",
        _ => "Response",
    };
    let head = format!(
        "HTTP/1.1 {} {}\r\nContent-Type: {}\r\nContent-Length: {}\r\nConnection: close\r\n\r\n",
        status,
        reason,
        content_type,
        body.len()
    );
    stream.write_all(head.as_bytes())?;
    stream.write_all(body)?;
    stream.flush()
}

/// Same-subnet UDP Broadcast Beacon service for decentralized LAN peer & chunk discovery.
pub struct UdpBeacon {
    local_port: u16,
    socket: UdpSocket,
    client_id: String,
    room_id: String,
    subnet_cidr: String,
    peer_url: String,
    subnet_bcast_ip: Option<Ipv4Addr>,
    peers: Arc<RwLock<HashMap<String, PeerInfo>>>,
    chunk_providers: Arc<RwLock<HashMap<String, HashSet<String>>>>,
    stop_flag: Arc<AtomicBool>,
    join_handle: Option<JoinHandle<()>>,
}

impl UdpBeacon {
    pub fn start(
        bind_port: u16,
        client_id: String,
        room_id: String,
        subnet_cidr: String,
        peer_url: String,
        cache: CasCache,
    ) -> Result<Self, String> {
        let socket = UdpSocket::bind(("0.0.0.0", bind_port))
            .or_else(|_| UdpSocket::bind(("0.0.0.0", 0)))
            .map_err(|e| format!("bind UDP beacon failed: {}", e))?;
        let _ = socket.set_broadcast(true);
        let _ = socket.set_read_timeout(Some(Duration::from_millis(80)));
        let local_port = socket
            .local_addr()
            .map_err(|e| format!("UDP local_addr failed: {}", e))?
            .port();

        let recv_sock = socket
            .try_clone()
            .map_err(|e| format!("clone UDP socket failed: {}", e))?;

        let peers: Arc<RwLock<HashMap<String, PeerInfo>>> = Arc::new(RwLock::new(HashMap::new()));
        let chunk_providers: Arc<RwLock<HashMap<String, HashSet<String>>>> =
            Arc::new(RwLock::new(HashMap::new()));
        let stop_flag = Arc::new(AtomicBool::new(false));

        let peers_c = Arc::clone(&peers);
        let providers_c = Arc::clone(&chunk_providers);
        let stop_c = Arc::clone(&stop_flag);
        let self_cid = client_id.clone();
        let self_room = room_id.clone();
        let self_subnet = subnet_cidr.clone();
        let self_peer_url = peer_url.clone();

        let handle = thread::spawn(move || {
            let mut buf = [0u8; 2048];
            while !stop_c.load(Ordering::Relaxed) {
                if let Ok((n, src_addr)) = recv_sock.recv_from(&mut buf) {
                    if let Ok(txt) = std::str::from_utf8(&buf[..n]) {
                        if let Ok(val) = JsonValue::parse(txt) {
                            handle_beacon_packet(
                                &val,
                                src_addr,
                                &recv_sock,
                                &self_cid,
                                &self_room,
                                &self_subnet,
                                &self_peer_url,
                                &cache,
                                &peers_c,
                                &providers_c,
                            );
                        }
                    }
                }
            }
        });

        let subnet_bcast_ip = compute_subnet_broadcast(&subnet_cidr);
        let beacon = Self {
            local_port,
            socket,
            client_id,
            room_id,
            subnet_cidr,
            peer_url,
            subnet_bcast_ip,
            peers,
            chunk_providers,
            stop_flag,
            join_handle: Some(handle),
        };
        beacon.broadcast_announce(&[]);
        Ok(beacon)
    }

    pub fn local_port(&self) -> u16 {
        self.local_port
    }

    pub fn broadcast_announce(&self, extra_ports: &[u16]) {
        let msg = build_beacon_json(
            "ANNOUNCE",
            &self.client_id,
            &self.room_id,
            &self.subnet_cidr,
            &self.peer_url,
            None,
        );
        self.send_to_lan(msg.as_bytes(), extra_ports);
    }

    pub fn query_chunk_on_lan(&self, sha256: &str, extra_ports: &[u16]) {
        let msg = build_beacon_json(
            "WHO_HAS",
            &self.client_id,
            &self.room_id,
            &self.subnet_cidr,
            &self.peer_url,
            Some(sha256),
        );
        self.send_to_lan(msg.as_bytes(), extra_ports);
    }

    fn send_to_lan(&self, payload: &[u8], extra_ports: &[u16]) {
        let mut target_ports = vec![DEFAULT_BEACON_PORT, self.local_port];
        for &p in extra_ports {
            if !target_ports.contains(&p) {
                target_ports.push(p);
            }
        }
        for port in target_ports {
            if port == 0 {
                continue;
            }
            if let Some(bcast) = self.subnet_bcast_ip {
                let _ = self.socket.send_to(payload, SocketAddr::from((bcast, port)));
            }
            let _ = self
                .socket
                .send_to(payload, SocketAddr::from(([255, 255, 255, 255], port)));
            // Also send to loopback for multi-instance local testing on the same host
            let _ = self
                .socket
                .send_to(payload, SocketAddr::from(([127, 0, 0, 1], port)));
        }
    }

    /// Returns candidate chunk URLs (`http://peer:port/chunks/<sha256>`) discovered via UDP Beacon.
    pub fn candidate_peer_chunk_urls(&self, sha256: &str) -> Vec<String> {
        let mut urls = Vec::new();
        let mut seen = HashSet::new();

        if let Ok(prov) = self.chunk_providers.read() {
            if let Some(peer_urls) = prov.get(sha256) {
                for base in peer_urls {
                    let full = format!("{}/chunks/{}", base.trim_end_matches('/'), sha256);
                    if seen.insert(full.clone()) {
                        urls.push(full);
                    }
                }
            }
        }

        let cutoff = Duration::from_secs(120);
        if let Ok(peers) = self.peers.read() {
            for p in peers.values() {
                if p.last_seen.elapsed() <= cutoff {
                    let full = format!("{}/chunks/{}", p.peer_url.trim_end_matches('/'), sha256);
                    if seen.insert(full.clone()) {
                        urls.push(full);
                    }
                }
            }
        }
        urls
    }

    pub fn stop(&mut self) {
        self.stop_flag.store(true, Ordering::Relaxed);
        if let Some(h) = self.join_handle.take() {
            let _ = h.join();
        }
    }
}

impl Drop for UdpBeacon {
    fn drop(&mut self) {
        self.stop();
    }
}

#[allow(clippy::too_many_arguments)]
fn handle_beacon_packet(
    val: &JsonValue,
    src_addr: SocketAddr,
    sock: &UdpSocket,
    self_cid: &str,
    self_room: &str,
    self_subnet: &str,
    self_peer_url: &str,
    cache: &CasCache,
    peers: &RwLock<HashMap<String, PeerInfo>>,
    providers: &RwLock<HashMap<String, HashSet<String>>>,
) {
    if val.get("magic").and_then(|v| v.as_str()) != Some(BEACON_MAGIC) {
        return;
    }
    let sender_id = match val.get("client_id").and_then(|v| v.as_str()) {
        Some(id) if !id.is_empty() && id != self_cid => id,
        _ => return,
    };
    let kind = val.get("kind").and_then(|v| v.as_str()).unwrap_or("");
    let sender_room = val.get("room_id").and_then(|v| v.as_str()).unwrap_or("");
    let sender_subnet = val
        .get("subnet_cidr")
        .and_then(|v| v.as_str())
        .unwrap_or("");
    let sender_peer_url = val.get("peer_url").and_then(|v| v.as_str()).unwrap_or("");

    let same_scope = (!self_subnet.is_empty() && self_subnet == sender_subnet)
        || (!self_room.is_empty() && self_room == sender_room);
    if !same_scope {
        return;
    }

    if !sender_peer_url.is_empty() {
        if let Ok(mut map) = peers.write() {
            map.insert(
                sender_id.to_string(),
                PeerInfo {
                    client_id: sender_id.to_string(),
                    room_id: sender_room.to_string(),
                    subnet_cidr: sender_subnet.to_string(),
                    peer_url: sender_peer_url.to_string(),
                    last_seen: Instant::now(),
                },
            );
        }
    }

    match kind {
        "WHO_HAS" => {
            if let Some(sha) = val.get("sha256").and_then(|v| v.as_str()) {
                if cache.has_valid_chunk(sha, None) {
                    let reply = build_beacon_json(
                        "HAVE",
                        self_cid,
                        self_room,
                        self_subnet,
                        self_peer_url,
                        Some(sha),
                    );
                    let _ = sock.send_to(reply.as_bytes(), src_addr);
                }
            }
        }
        "HAVE" => {
            if let (Some(sha), false) = (
                val.get("sha256").and_then(|v| v.as_str()),
                sender_peer_url.is_empty(),
            ) {
                if let Ok(mut prov) = providers.write() {
                    prov.entry(sha.to_ascii_lowercase())
                        .or_default()
                        .insert(sender_peer_url.to_string());
                }
            }
        }
        _ => {}
    }
}

fn build_beacon_json(
    kind: &str,
    client_id: &str,
    room_id: &str,
    subnet_cidr: &str,
    peer_url: &str,
    sha256: Option<&str>,
) -> String {
    let mut m = BTreeMap::new();
    m.insert("magic".to_string(), JsonValue::Str(BEACON_MAGIC.to_string()));
    m.insert("kind".to_string(), JsonValue::Str(kind.to_string()));
    m.insert(
        "client_id".to_string(),
        JsonValue::Str(client_id.to_string()),
    );
    m.insert("room_id".to_string(), JsonValue::Str(room_id.to_string()));
    m.insert(
        "subnet_cidr".to_string(),
        JsonValue::Str(subnet_cidr.to_string()),
    );
    m.insert("peer_url".to_string(), JsonValue::Str(peer_url.to_string()));
    if let Some(s) = sha256 {
        m.insert("sha256".to_string(), JsonValue::Str(s.to_string()));
    }
    JsonValue::Object(m).to_json_string()
}

fn compute_subnet_broadcast(cidr: &str) -> Option<Ipv4Addr> {
    let (ip_part, prefix_part) = cidr.split_once('/')?;
    let prefix: u32 = prefix_part.parse().ok()?;
    if prefix > 32 {
        return None;
    }
    let ip: Ipv4Addr = ip_part.parse().ok()?;
    let ip_u32 = u32::from(ip);
    let mask = if prefix == 0 {
        0
    } else {
        !0u32 << (32 - prefix)
    };
    Some(Ipv4Addr::from(ip_u32 | !mask))
}

/// Auto-detects local LAN IPv4 address and `/24` subnet CIDR used to reach `server_url`.
pub fn detect_lan_ipv4_and_subnet(server_url: &str) -> (String, String) {
    let probe_target = ParsedUrl::parse(server_url)
        .map(|u| format!("{}:{}", u.host, u.port))
        .unwrap_or_else(|_| "8.8.8.8:80".to_string());

    if let Ok(sock) = UdpSocket::bind("0.0.0.0:0") {
        if sock.connect(&probe_target).is_ok() {
            if let Ok(SocketAddr::V4(v4)) = sock.local_addr() {
                let ip = *v4.ip();
                let oct = ip.octets();
                if !ip.is_unspecified() {
                    return (
                        ip.to_string(),
                        format!("{}.{}.{}.0/24", oct[0], oct[1], oct[2]),
                    );
                }
            }
        }
    }
    ("127.0.0.1".to_string(), "127.0.0.0/24".to_string())
}

/// Announces local cached chunks to central Tracker (`POST /api/v1/p2p/peers/announce`)
/// and optionally queries LAN peers holding `want_chunk`.
pub fn announce_to_tracker(
    server_url: &str,
    client_id: &str,
    subnet_cidr: &str,
    room_id: &str,
    peer_url: &str,
    chunks: &[String],
    want_chunk: Option<&str>,
    timeout: Duration,
) -> Result<Vec<String>, String> {
    let url = format!("{}/api/v1/p2p/peers/announce", server_url.trim_end_matches('/'));
    let mut obj = BTreeMap::new();
    obj.insert(
        "client_id".to_string(),
        JsonValue::Str(client_id.to_string()),
    );
    obj.insert(
        "subnet_cidr".to_string(),
        JsonValue::Str(subnet_cidr.to_string()),
    );
    obj.insert("room_id".to_string(), JsonValue::Str(room_id.to_string()));
    obj.insert("peer_url".to_string(), JsonValue::Str(peer_url.to_string()));
    obj.insert(
        "chunks".to_string(),
        JsonValue::Array(chunks.iter().cloned().map(JsonValue::Str).collect()),
    );
    if let Some(want) = want_chunk {
        obj.insert("want_chunk".to_string(), JsonValue::Str(want.to_string()));
    }

    let body = JsonValue::Object(obj).to_json_string();
    let resp = http_post_json(&url, &body, timeout)?;
    if resp.status != 200 {
        return Err(format!("tracker announce returned HTTP {}", resp.status));
    }

    let mut peers = Vec::new();
    if let Ok(txt) = resp.text() {
        if let Ok(val) = JsonValue::parse(&txt) {
            if let Some(arr) = val.get("lan_peers").and_then(|v| v.as_array()) {
                for item in arr {
                    if let Some(u) = item.as_str() {
                        peers.push(u.to_string());
                    }
                }
            }
        }
    }
    Ok(peers)
}

#[derive(Clone)]
pub struct SwarmConfig {
    pub server_url: String,
    pub client_id: String,
    pub room_id: String,
    pub subnet_cidr: String,
    pub concurrency: usize,
    pub peer_timeout: Duration,
    pub origin_timeout: Duration,
    pub max_429_retries: usize,
    pub extra_beacon_ports: Vec<u16>,
}

/// Orchestrates LAN P2P + Origin CAS chunk downloading with concurrent workers.
pub struct SwarmEngine {
    pub config: SwarmConfig,
    pub cache: CasCache,
    pub seeder: PeerSeeder,
    pub beacon: UdpBeacon,
}

impl SwarmEngine {
    pub fn start(
        config: SwarmConfig,
        cache: CasCache,
        peer_bind_port: u16,
        beacon_bind_port: u16,
        advertise_ip: &str,
    ) -> Result<Self, String> {
        let seeder = PeerSeeder::start(
            cache.clone(),
            peer_bind_port,
            advertise_ip,
            config.client_id.clone(),
        )?;
        let beacon = UdpBeacon::start(
            beacon_bind_port,
            config.client_id.clone(),
            config.room_id.clone(),
            config.subnet_cidr.clone(),
            seeder.peer_url().to_string(),
            cache.clone(),
        )?;

        // Initial tracker announce of already-cached chunks (non-fatal if offline)
        let existing = cache.list_cached_chunks();
        let _ = announce_to_tracker(
            &config.server_url,
            &config.client_id,
            &config.subnet_cidr,
            &config.room_id,
            seeder.peer_url(),
            &existing,
            None,
            Duration::from_millis(800),
        );
        beacon.broadcast_announce(&config.extra_beacon_ports);

        Ok(Self {
            config,
            cache,
            seeder,
            beacon,
        })
    }

    /// Downloads all missing chunks using concurrent LAN-P2P-first workers.
    pub fn sync_missing_chunks(&self, missing: &[ChunkMeta]) -> Result<SwarmStats, String> {
        self.sync_missing_chunks_with_progress(missing, |_, _, _, _| {})
    }

    /// Downloads all missing chunks using concurrent LAN-P2P-first workers and invokes
    /// `on_progress(done_chunks, total_chunks, done_bytes, total_bytes)` after each chunk completes.
    pub fn sync_missing_chunks_with_progress<F>(
        &self,
        missing: &[ChunkMeta],
        on_progress: F,
    ) -> Result<SwarmStats, String>
    where
        F: Fn(usize, usize, u64, u64) + Send + Sync + 'static,
    {
        if missing.is_empty() {
            on_progress(0, 0, 0, 0);
            return Ok(SwarmStats::default());
        }

        let total_chunks = missing.len();
        let total_bytes: u64 = missing.iter().map(|c| c.size as u64).sum();
        let done_chunks = Arc::new(AtomicUsize::new(0));
        let done_bytes = Arc::new(AtomicUsize::new(0));
        let progress_cb = Arc::new(on_progress);
        progress_cb(0, total_chunks, 0, total_bytes);

        // Broadcast WHO_HAS queries upfront so LAN neighbors reply with HAVE packets immediately
        for chunk in missing.iter().take(32) {
            self.beacon
                .query_chunk_on_lan(&chunk.sha256, &self.config.extra_beacon_ports);
        }
        thread::sleep(Duration::from_millis(35));

        let queue: Arc<Mutex<Vec<ChunkMeta>>> = Arc::new(Mutex::new(missing.to_vec()));
        let first_err: Arc<Mutex<Option<String>>> = Arc::new(Mutex::new(None));
        let peer_hits = Arc::new(AtomicUsize::new(0));
        let origin_hits = Arc::new(AtomicUsize::new(0));
        let retry_429 = Arc::new(AtomicUsize::new(0));
        let redirect_307 = Arc::new(AtomicUsize::new(0));

        let worker_count = self.config.concurrency.max(1).min(missing.len());
        let mut handles = Vec::with_capacity(worker_count);

        for _ in 0..worker_count {
            let q = Arc::clone(&queue);
            let err_slot = Arc::clone(&first_err);
            let ph = Arc::clone(&peer_hits);
            let oh = Arc::clone(&origin_hits);
            let r429 = Arc::clone(&retry_429);
            let r307 = Arc::clone(&redirect_307);
            let dc = Arc::clone(&done_chunks);
            let db = Arc::clone(&done_bytes);
            let pcb = Arc::clone(&progress_cb);
            let cfg = self.config.clone();
            let cache = self.cache.clone();
            let my_peer_url = self.seeder.peer_url().to_string();
            let beacon_ref_candidates = {
                // Snapshot current known peers + allow per-chunk tracker/UDP lookup
                let mut map = HashMap::new();
                for c in missing {
                    map.insert(
                        c.sha256.clone(),
                        self.beacon.candidate_peer_chunk_urls(&c.sha256),
                    );
                }
                map
            };

            handles.push(thread::spawn(move || loop {
                if err_slot.lock().unwrap().is_some() {
                    return;
                }
                let next_chunk = {
                    let mut guard = q.lock().unwrap();
                    guard.pop()
                };
                let chunk = match next_chunk {
                    Some(c) => c,
                    None => return,
                };

                let initial_udp_peers = beacon_ref_candidates
                    .get(&chunk.sha256)
                    .cloned()
                    .unwrap_or_default();

                match fetch_single_chunk(
                    &cfg,
                    &cache,
                    &my_peer_url,
                    &chunk,
                    &initial_udp_peers,
                    &ph,
                    &oh,
                    &r429,
                    &r307,
                ) {
                    Ok(()) => {
                        let cur_c = dc.fetch_add(1, Ordering::SeqCst) + 1;
                        let cur_b = db.fetch_add(chunk.size, Ordering::SeqCst) + chunk.size;
                        pcb(cur_c, total_chunks, cur_b as u64, total_bytes);
                        // Announce newly acquired chunk to central tracker so peers in same room can pull from us!
                        let _ = announce_to_tracker(
                            &cfg.server_url,
                            &cfg.client_id,
                            &cfg.subnet_cidr,
                            &cfg.room_id,
                            &my_peer_url,
                            std::slice::from_ref(&chunk.sha256),
                            None,
                            Duration::from_millis(500),
                        );
                    }
                    Err(e) => {
                        let mut guard = err_slot.lock().unwrap();
                        if guard.is_none() {
                            *guard = Some(e);
                        }
                        return;
                    }
                }
            }));
        }

        for h in handles {
            let _ = h.join();
        }

        if let Some(err) = first_err.lock().unwrap().take() {
            return Err(err);
        }

        Ok(SwarmStats {
            peer_hits: peer_hits.load(Ordering::Relaxed),
            origin_hits: origin_hits.load(Ordering::Relaxed),
            retry_429_count: retry_429.load(Ordering::Relaxed),
            redirect_307_count: redirect_307.load(Ordering::Relaxed),
        })
    }
}

#[allow(clippy::too_many_arguments)]
fn fetch_single_chunk(
    cfg: &SwarmConfig,
    cache: &CasCache,
    my_peer_url: &str,
    chunk: &ChunkMeta,
    udp_peer_urls: &[String],
    peer_hits: &AtomicUsize,
    origin_hits: &AtomicUsize,
    retry_429: &AtomicUsize,
    redirect_307: &AtomicUsize,
) -> Result<(), String> {
    if cache.has_valid_chunk(&chunk.sha256, Some(chunk.size)) {
        return Ok(());
    }

    // 1. Collect LAN peer candidates from UDP Broadcast Beacon + Central Tracker `want_chunk`
    let mut lan_urls: Vec<String> = udp_peer_urls.to_vec();
    if let Ok(tracker_peers) = announce_to_tracker(
        &cfg.server_url,
        &cfg.client_id,
        &cfg.subnet_cidr,
        &cfg.room_id,
        my_peer_url,
        &[],
        Some(&chunk.sha256),
        cfg.peer_timeout,
    ) {
        for u in tracker_peers {
            if !lan_urls.contains(&u) {
                lan_urls.push(u);
            }
        }
    }

    // Try LAN peers concurrently (race up to 3 LAN peers at once)
    if try_download_from_peers(&lan_urls, my_peer_url, &chunk.sha256, cache, cfg.peer_timeout) {
        peer_hits.fetch_add(1, Ordering::Relaxed);
        return Ok(());
    }

    // 2. Fallback to Origin `/api/v1/p2p/chunks/<sha256>` with `307 Redirect` & `429 Retry-After` handling
    let base_origin_url = format!(
        "{}/api/v1/p2p/chunks/{}?client_id={}&subnet={}&room_id={}",
        cfg.server_url.trim_end_matches('/'),
        chunk.sha256,
        url_encode_component(&cfg.client_id),
        url_encode_component(&cfg.subnet_cidr),
        url_encode_component(&cfg.room_id),
    );

    let mut force_origin = false;
    for attempt in 0..=cfg.max_429_retries {
        let req_url = if force_origin {
            format!("{}&force_origin=1", base_origin_url)
        } else {
            base_origin_url.clone()
        };

        let resp = http_get(&req_url, cfg.origin_timeout)?;
        match resp.status {
            200 => {
                cache.put_chunk(&chunk.sha256, &resp.body)?;
                origin_hits.fetch_add(1, Ordering::Relaxed);
                return Ok(());
            }
            301 | 302 | 307 | 308 => {
                redirect_307.fetch_add(1, Ordering::Relaxed);
                let mut redirected_peers = Vec::new();
                if let Some(loc) = resp.header("location") {
                    redirected_peers.push(loc.to_string());
                }
                if let Some(x_peers) = resp.header("x-lan-peers") {
                    for p in x_peers.split(',') {
                        let p = p.trim();
                        if !p.is_empty() && !redirected_peers.contains(&p.to_string()) {
                            redirected_peers.push(p.to_string());
                        }
                    }
                }
                if try_download_from_peers(
                    &redirected_peers,
                    my_peer_url,
                    &chunk.sha256,
                    cache,
                    cfg.peer_timeout,
                ) {
                    peer_hits.fetch_add(1, Ordering::Relaxed);
                    return Ok(());
                }
                // Redirected LAN peer was unreachable -> force origin on next iteration
                force_origin = true;
            }
            429 => {
                retry_429.fetch_add(1, Ordering::Relaxed);
                if attempt == cfg.max_429_retries {
                    return Err(format!(
                        "chunk {} exceeded max 429 Retry-After attempts",
                        chunk.sha256
                    ));
                }
                let wait_secs = resp
                    .header("retry-after")
                    .and_then(|s| s.trim().parse::<u64>().ok())
                    .unwrap_or(1)
                    .min(5);

                // Check if 429 body included `lan_peers`
                if let Ok(txt) = resp.text() {
                    if let Ok(val) = JsonValue::parse(&txt) {
                        if let Some(arr) = val.get("lan_peers").and_then(|v| v.as_array()) {
                            let body_peers: Vec<String> = arr
                                .iter()
                                .filter_map(|x| x.as_str().map(|s| s.to_string()))
                                .collect();
                            if try_download_from_peers(
                                &body_peers,
                                my_peer_url,
                                &chunk.sha256,
                                cache,
                                cfg.peer_timeout,
                            ) {
                                peer_hits.fetch_add(1, Ordering::Relaxed);
                                return Ok(());
                            }
                        }
                    }
                }

                thread::sleep(Duration::from_millis(wait_secs * 350 + 150));
            }
            other => {
                return Err(format!(
                    "origin download for chunk {} failed with HTTP {}",
                    chunk.sha256, other
                ));
            }
        }
    }

    Err(format!("unable to fetch chunk {}", chunk.sha256))
}

fn try_download_from_peers(
    candidate_urls: &[String],
    my_peer_url: &str,
    expected_sha256: &str,
    cache: &CasCache,
    timeout: Duration,
) -> bool {
    let filtered: Vec<String> = candidate_urls
        .iter()
        .filter(|u| !u.starts_with(my_peer_url))
        .cloned()
        .collect();
    if filtered.is_empty() {
        return false;
    }

    // Race up to 3 LAN peers concurrently
    let batch_size = filtered.len().min(3);
    let winner_bytes: Arc<Mutex<Option<Vec<u8>>>> = Arc::new(Mutex::new(None));
    let mut handles = Vec::with_capacity(batch_size);

    for url in filtered.iter().take(batch_size).cloned() {
        let win = Arc::clone(&winner_bytes);
        let sha = expected_sha256.to_string();
        handles.push(thread::spawn(move || {
            if win.lock().unwrap().is_some() {
                return;
            }
            if let Ok(resp) = http_get(&url, timeout) {
                if resp.status == 200 && crate::sha256::sha256_hex(&resp.body).eq_ignore_ascii_case(&sha) {
                    let mut g = win.lock().unwrap();
                    if g.is_none() {
                        *g = Some(resp.body);
                    }
                }
            }
        }));
    }
    for h in handles {
        let _ = h.join();
    }

    if let Some(bytes) = winner_bytes.lock().unwrap().take() {
        if cache.put_chunk(expected_sha256, &bytes).is_ok() {
            return true;
        }
    }

    // Sequential fallback for any remaining peers beyond first 3
    for url in filtered.iter().skip(batch_size) {
        if let Ok(resp) = http_get(url, timeout) {
            if resp.status == 200 && cache.put_chunk(expected_sha256, &resp.body).is_ok() {
                return true;
            }
        }
    }
    false
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::sha256::sha256_hex;
    use std::fs;
    use std::path::PathBuf;

    fn temp_dir(label: &str) -> PathBuf {
        let p = std::env::temp_dir().join(format!(
            "xcpc_p2p_test_{}_{}_{}",
            label,
            std::process::id(),
            crate::ntp_sync::system_unix_ms()
        ));
        let _ = fs::remove_dir_all(&p);
        fs::create_dir_all(&p).unwrap();
        p
    }

    #[test]
    fn test_lan_peer_http_and_udp_beacon_chunk_transfer() {
        let dir_a = temp_dir("peer_a");
        let dir_b = temp_dir("peer_b");
        let cache_a = CasCache::new(&dir_a).unwrap();
        let cache_b = CasCache::new(&dir_b).unwrap();

        let data = b"XCPC LAN P2P Peer-to-Peer High Speed Chunk Payload 2026!";
        let sha = sha256_hex(data);
        cache_a.put_chunk(&sha, data).unwrap();

        // Start Peer A (seeder + UDP beacon)
        let cfg_a = SwarmConfig {
            server_url: "http://127.0.0.1:9".to_string(), // Origin completely down!
            client_id: "seat_01".to_string(),
            room_id: "room_302".to_string(),
            subnet_cidr: "127.0.0.0/24".to_string(),
            concurrency: 2,
            peer_timeout: Duration::from_secs(2),
            origin_timeout: Duration::from_millis(200),
            max_429_retries: 1,
            extra_beacon_ports: vec![],
        };
        let engine_a = SwarmEngine::start(cfg_a, cache_a, 0, 0, "127.0.0.1").unwrap();
        let beacon_port_a = engine_a.beacon.local_port();

        // Start Peer B in the same room_302, pointing UDP beacon discovery to Peer A's port, while Origin is down!
        let cfg_b = SwarmConfig {
            server_url: "http://127.0.0.1:9".to_string(),
            client_id: "seat_02".to_string(),
            room_id: "room_302".to_string(),
            subnet_cidr: "127.0.0.0/24".to_string(),
            concurrency: 2,
            peer_timeout: Duration::from_secs(2),
            origin_timeout: Duration::from_millis(200),
            max_429_retries: 1,
            extra_beacon_ports: vec![beacon_port_a],
        };
        let engine_b = SwarmEngine::start(cfg_b, cache_b.clone(), 0, 0, "127.0.0.1").unwrap();

        let missing = vec![ChunkMeta {
            index: 0,
            sha256: sha.clone(),
            size: data.len(),
        }];
        let stats = engine_b
            .sync_missing_chunks(&missing)
            .expect("Peer B should pull chunk directly from LAN Peer A even with Origin offline");

        assert_eq!(stats.peer_hits, 1);
        assert_eq!(stats.origin_hits, 0);
        assert!(engine_a.seeder.served_chunks() >= 1);
        assert_eq!(cache_b.read_chunk(&sha).unwrap(), data);

        drop(engine_b);
        drop(engine_a);
        let _ = fs::remove_dir_all(&dir_a);
        let _ = fs::remove_dir_all(&dir_b);
    }

    #[test]
    fn test_origin_307_redirect_and_429_retry_after() {
        let dir_seed = temp_dir("seed_307");
        let dir_client = temp_dir("client_307");
        let cache_seed = CasCache::new(&dir_seed).unwrap();
        let cache_client = CasCache::new(&dir_client).unwrap();

        let chunk_peer_bytes = b"Chunk served via 307 Temporary Redirect to LAN Seeder";
        let chunk_429_bytes = b"Chunk served from Origin after 429 Retry-After Backoff";
        let sha_peer = sha256_hex(chunk_peer_bytes);
        let sha_429 = sha256_hex(chunk_429_bytes);

        cache_seed.put_chunk(&sha_peer, chunk_peer_bytes).unwrap();
        let mut seeder =
            PeerSeeder::start(cache_seed, 0, "127.0.0.1", "seeder_node".to_string()).unwrap();
        let seeder_url = seeder.peer_url().to_string();

        // Start a mock Central Server handling 307 Redirect (for sha_peer) and 429 -> 200 (for sha_429)
        let origin_listener = TcpListener::bind("127.0.0.1:0").unwrap();
        let origin_addr = origin_listener.local_addr().unwrap();
        let sha_peer_c = sha_peer.clone();
        let sha_429_c = sha_429.clone();
        let hits_429 = Arc::new(AtomicUsize::new(0));
        let hits_429_c = Arc::clone(&hits_429);
        let stop_srv = Arc::new(AtomicBool::new(false));
        let stop_srv_c = Arc::clone(&stop_srv);
        origin_listener.set_nonblocking(true).unwrap();

        let srv_thread = thread::spawn(move || {
            while !stop_srv_c.load(Ordering::Relaxed) {
                if let Ok((mut s, _)) = origin_listener.accept() {
                    let mut buf = [0u8; 2048];
                    let _ = s.set_read_timeout(Some(Duration::from_secs(2)));
                    let n = s.read(&mut buf).unwrap_or(0);
                    let req = String::from_utf8_lossy(&buf[..n]);
                    let line = req.lines().next().unwrap_or("");
                    if line.starts_with("POST /api/v1/p2p/peers/announce") {
                        let _ = write_http_reply(&mut s, 200, "application/json", br#"{"lan_peers":[]}"#);
                    } else if line.contains(&sha_peer_c) {
                        let redirect_loc = format!("{}/chunks/{}", seeder_url, sha_peer_c);
                        let resp = format!(
                            "HTTP/1.1 307 Temporary Redirect\r\nLocation: {}\r\nX-LAN-Peers: {}\r\nContent-Length: 0\r\nConnection: close\r\n\r\n",
                            redirect_loc, redirect_loc
                        );
                        let _ = s.write_all(resp.as_bytes());
                    } else if line.contains(&sha_429_c) {
                        let prev = hits_429_c.fetch_add(1, Ordering::Relaxed);
                        if prev == 0 {
                            let body = r#"{"error":"seeder_throttled_wait_for_lan_peer","lan_peers":[]}"#;
                            let resp = format!(
                                "HTTP/1.1 429 Too Many Requests\r\nRetry-After: 1\r\nContent-Type: application/json\r\nContent-Length: {}\r\nConnection: close\r\n\r\n{}",
                                body.len(),
                                body
                            );
                            let _ = s.write_all(resp.as_bytes());
                        } else {
                            let _ = write_http_reply(
                                &mut s,
                                200,
                                "application/octet-stream",
                                chunk_429_bytes,
                            );
                        }
                    } else {
                        let _ = write_http_reply(&mut s, 404, "text/plain", b"not found");
                    }
                } else {
                    thread::sleep(Duration::from_millis(10));
                }
            }
        });

        let cfg = SwarmConfig {
            server_url: format!("http://{}", origin_addr),
            client_id: "client_test".to_string(),
            room_id: "room_999".to_string(),
            subnet_cidr: "10.99.0.0/24".to_string(),
            concurrency: 2,
            peer_timeout: Duration::from_secs(2),
            origin_timeout: Duration::from_secs(2),
            max_429_retries: 3,
            extra_beacon_ports: vec![],
        };
        let engine = SwarmEngine::start(cfg, cache_client.clone(), 0, 0, "127.0.0.1").unwrap();
        let stats = engine
            .sync_missing_chunks(&[
                ChunkMeta {
                    index: 0,
                    sha256: sha_peer.clone(),
                    size: chunk_peer_bytes.len(),
                },
                ChunkMeta {
                    index: 1,
                    sha256: sha_429.clone(),
                    size: chunk_429_bytes.len(),
                },
            ])
            .expect("should handle both 307 redirect and 429 backoff");

        assert_eq!(stats.redirect_307_count, 1);
        assert_eq!(stats.peer_hits, 1);
        assert_eq!(stats.retry_429_count, 1);
        assert_eq!(stats.origin_hits, 1);
        assert_eq!(cache_client.read_chunk(&sha_peer).unwrap(), chunk_peer_bytes);
        assert_eq!(cache_client.read_chunk(&sha_429).unwrap(), chunk_429_bytes);

        stop_srv.store(true, Ordering::Relaxed);
        let _ = srv_thread.join();
        seeder.stop();
        drop(engine);
        let _ = fs::remove_dir_all(&dir_seed);
        let _ = fs::remove_dir_all(&dir_client);
    }
}
