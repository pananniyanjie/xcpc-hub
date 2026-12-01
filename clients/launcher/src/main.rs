//! XCPC-Hub Unified Lightweight Client Launcher (`xcpc-launcher.exe`)
//!
//! Workflow:
//! 1. Parse CLI arguments (`--server`, `--role`, `--room`, `--client-id`, `--data-dir`, `--ntp-addr`, `--peer-port`, `--no-exec`).
//! 2. Perform two-tier NTP clock calibration (48-byte UDP SNTPv4 with `GET /api/v1/time` & offline monotonic fallback).
//! 3. Resolve CAS Manifest (`GET /api/v1/p2p/manifests/{role}`), automatically falling back to local `manifest.cache.json`
//!    when central server is down ("中心崩溃绝不影响启动答题"!).
//! 4. Start LAN HTTP Peer Seeder + Same-Subnet UDP Broadcast Beacon + Central Tracker Announcer,
//!    download only missing delta chunks (`cache/chunks/<sha256>`) with strict SHA-256 verification.
//! 5. Assemble application directory (`apps/<role>/`) and spawn `entry_exe` with calibrated environment variables.

use std::env;
use std::path::{Path, PathBuf};
use std::process::{Command, ExitCode};
use std::time::Duration;

use xcpc_launcher::cas_cache::{is_supported_role, CasCache, SUPPORTED_ROLES};
use xcpc_launcher::ntp_sync::{calibrate_monotonic_clock, system_unix_ms};
use xcpc_launcher::p2p_swarm::{
    detect_lan_ipv4_and_subnet, SwarmConfig, SwarmEngine, DEFAULT_BEACON_PORT,
};
use xcpc_launcher::sha256::sha256_hex;

#[derive(Debug, Clone)]
struct CliOptions {
    server: String,
    role: String,
    room: String,
    client_id: String,
    subnet: String,
    ntp_addr: Option<String>,
    data_dir: PathBuf,
    peer_port: u16,
    beacon_port: u16,
    concurrency: usize,
    keep_seeding_secs: u64,
    no_exec: bool,
    passthrough_args: Vec<String>,
}

impl CliOptions {
    fn parse_from_env() -> Result<Self, String> {
        let args: Vec<String> = env::args().skip(1).collect();
        Self::parse_slice(&args)
    }

    fn parse_slice(args: &[String]) -> Result<Self, String> {
        let mut server = env::var("XCPC_SERVER").unwrap_or_else(|_| "http://127.0.0.1:8080".to_string());
        let mut role = env::var("XCPC_ROLE").unwrap_or_else(|_| "exam-client".to_string());
        let mut room = env::var("XCPC_ROOM").unwrap_or_else(|_| "room_default".to_string());
        let mut client_id = env::var("XCPC_CLIENT_ID").unwrap_or_default();
        let mut subnet = env::var("XCPC_SUBNET").unwrap_or_default();
        let mut ntp_addr: Option<String> = env::var("XCPC_NTP_ADDR").ok();
        let mut data_dir = env::current_exe()
            .ok()
            .and_then(|p| p.parent().map(|d| d.join("xcpc_runtime")))
            .unwrap_or_else(|| PathBuf::from("."));
        let mut peer_port: u16 = 0;
        let mut beacon_port: u16 = DEFAULT_BEACON_PORT;
        let mut concurrency: usize = 4;
        let mut keep_seeding_secs: u64 = 0;
        let mut no_exec = false;
        let mut passthrough_args = Vec::new();

        let mut i = 0;
        while i < args.len() {
            match args[i].as_str() {
                "--help" | "-h" => {
                    print_usage();
                    std::process::exit(0);
                }
                "--version" | "-V" => {
                    println!("xcpc-launcher {}", env!("CARGO_PKG_VERSION"));
                    std::process::exit(0);
                }
                "--server" => {
                    i += 1;
                    server = args.get(i).ok_or("--server requires URL")?.clone();
                }
                "--role" => {
                    i += 1;
                    role = args.get(i).ok_or("--role requires value")?.clone();
                }
                "--room" => {
                    i += 1;
                    room = args.get(i).ok_or("--room requires value")?.clone();
                }
                "--client-id" => {
                    i += 1;
                    client_id = args.get(i).ok_or("--client-id requires value")?.clone();
                }
                "--subnet" => {
                    i += 1;
                    subnet = args.get(i).ok_or("--subnet requires CIDR")?.clone();
                }
                "--ntp-addr" => {
                    i += 1;
                    ntp_addr = Some(args.get(i).ok_or("--ntp-addr requires host:port")?.clone());
                }
                "--data-dir" => {
                    i += 1;
                    data_dir = PathBuf::from(args.get(i).ok_or("--data-dir requires path")?);
                }
                "--peer-port" => {
                    i += 1;
                    peer_port = args
                        .get(i)
                        .ok_or("--peer-port requires port")?
                        .parse()
                        .map_err(|_| "invalid --peer-port")?;
                }
                "--beacon-port" => {
                    i += 1;
                    beacon_port = args
                        .get(i)
                        .ok_or("--beacon-port requires port")?
                        .parse()
                        .map_err(|_| "invalid --beacon-port")?;
                }
                "--concurrency" => {
                    i += 1;
                    concurrency = args
                        .get(i)
                        .ok_or("--concurrency requires number")?
                        .parse()
                        .map_err(|_| "invalid --concurrency")?;
                }
                "--seed-seconds" => {
                    i += 1;
                    keep_seeding_secs = args
                        .get(i)
                        .ok_or("--seed-seconds requires seconds")?
                        .parse()
                        .map_err(|_| "invalid --seed-seconds")?;
                }
                "--no-exec" | "--stage-only" => {
                    no_exec = true;
                }
                "--" => {
                    passthrough_args.extend_from_slice(&args[i + 1..]);
                    break;
                }
                other => {
                    if let Some(v) = other.strip_prefix("--server=") {
                        server = v.to_string();
                    } else if let Some(v) = other.strip_prefix("--role=") {
                        role = v.to_string();
                    } else if let Some(v) = other.strip_prefix("--room=") {
                        room = v.to_string();
                    } else {
                        return Err(format!("unknown argument '{}' (use --help)", other));
                    }
                }
            }
            i += 1;
        }

        if !is_supported_role(&role) {
            eprintln!(
                "[WARN] Non-standard role '{}'; standard roles are: {}",
                role,
                SUPPORTED_ROLES.join("|")
            );
        }

        if client_id.is_empty() {
            let host = env::var("COMPUTERNAME")
                .or_else(|_| env::var("HOSTNAME"))
                .unwrap_or_else(|_| "host".to_string());
            let short_fp = &sha256_hex(format!("{}:{}:{}", host, room, role).as_bytes())[..10];
            client_id = format!("{}_{}_{}", role, host.to_ascii_lowercase(), short_fp);
        }

        Ok(Self {
            server,
            role,
            room,
            client_id,
            subnet,
            ntp_addr,
            data_dir,
            peer_port,
            beacon_port,
            concurrency,
            keep_seeding_secs,
            no_exec,
            passthrough_args,
        })
    }
}

fn print_usage() {
    println!(
        "XCPC-Hub Unified Lightweight Client Launcher (v{})\n\n\
         Usage:\n  \
           xcpc-launcher.exe --server http://127.0.0.1:8080 --role <ROLE> --room <ROOM_ID> [options]\n\n\
         Roles:\n  \
           exam-client | screen-client | balloon-client | print-client | command-client | live-client\n\n\
         Options:\n  \
           --server <URL>          Central XCPC-Hub base URL (default: http://127.0.0.1:8080)\n  \
           --role <ROLE>           Target client package role (default: exam-client)\n  \
           --room <ROOM_ID>        Contest room identifier for LAN P2P scoping (e.g. room_302)\n  \
           --client-id <ID>        Explicit device client ID\n  \
           --subnet <CIDR>         Explicit LAN subnet CIDR (auto-detected if omitted)\n  \
           --ntp-addr <HOST:PORT>  Explicit UDP SNTP address\n  \
           --data-dir <DIR>        CAS cache & unpacked app directory\n  \
           --peer-port <PORT>      Local HTTP Peer Seeder port (default: 0 auto)\n  \
           --beacon-port <PORT>    Same-subnet UDP Broadcast Beacon port (default: 19528)\n  \
           --seed-seconds <SEC>    Keep seeding chunks on LAN for SEC seconds after launch\n  \
           --no-exec               Sync & assemble package only without executing entry_exe",
        env!("CARGO_PKG_VERSION")
    );
}

fn main() -> ExitCode {
    let opts = match CliOptions::parse_from_env() {
        Ok(o) => o,
        Err(e) => {
            eprintln!("[ERROR] {}", e);
            print_usage();
            return ExitCode::from(2);
        }
    };

    println!(
        "[XCPC-Launcher] Starting role='{}' room='{}' server='{}' client_id='{}'",
        opts.role, opts.room, opts.server, opts.client_id
    );

    // Step 1: Two-tier NTP clock calibration (UDP 48-byte SNTP -> HTTP /api/v1/time -> Offline Monotonic)
    let clock = calibrate_monotonic_clock(
        &opts.server,
        opts.ntp_addr.as_deref(),
        Duration::from_millis(1500),
    );
    println!(
        "[NTP] source='{}' stratum={} offset_ms={} rtt_ms={} calibrated_now_ms={} offline={}",
        clock.sync_info.source,
        clock.sync_info.stratum,
        clock.sync_info.offset_ms,
        clock.sync_info.rtt_ms,
        clock.now_ms(),
        clock.sync_info.offline_fallback
    );

    // Step 2: Initialize local CAS cache & resolve manifest (Offline-First Continuity!)
    let cache = match CasCache::new(&opts.data_dir) {
        Ok(c) => c,
        Err(e) => {
            eprintln!("[ERROR] Failed to initialize CAS cache at {:?}: {}", opts.data_dir, e);
            return ExitCode::from(1);
        }
    };

    let resolution = match cache.resolve_manifest(
        &opts.server,
        &opts.role,
        Duration::from_millis(2500),
    ) {
        Ok(r) => r,
        Err(e) => {
            eprintln!("[ERROR] Cannot resolve manifest for '{}': {}", opts.role, e);
            return ExitCode::from(1);
        }
    };

    if resolution.offline_cached {
        println!(
            "[CAS] OFFLINE CONTINUITY MODE: Central server unreachable; loaded local manifest.cache.json (version={})",
            resolution.manifest.version
        );
    } else {
        println!(
            "[CAS] Loaded latest manifest app='{}' version='{}' files={} total_bytes={}",
            resolution.manifest.app_id,
            resolution.manifest.version,
            resolution.manifest.files.len(),
            resolution.manifest.total_size
        );
    }

    // Step 3: Start LAN P2P Swarm (HTTP Peer Seeder + UDP Broadcast Beacon + Tracker) & sync delta chunks
    let (lan_ip, detected_subnet) = detect_lan_ipv4_and_subnet(&opts.server);
    let subnet_cidr = if opts.subnet.is_empty() {
        detected_subnet
    } else {
        opts.subnet.clone()
    };

    let swarm_cfg = SwarmConfig {
        server_url: opts.server.clone(),
        client_id: opts.client_id.clone(),
        room_id: opts.room.clone(),
        subnet_cidr: subnet_cidr.clone(),
        concurrency: opts.concurrency,
        peer_timeout: Duration::from_millis(1800),
        origin_timeout: Duration::from_secs(10),
        max_429_retries: 8,
        extra_beacon_ports: vec![],
    };

    let swarm = match SwarmEngine::start(
        swarm_cfg,
        cache.clone(),
        opts.peer_port,
        opts.beacon_port,
        &lan_ip,
    ) {
        Ok(s) => s,
        Err(e) => {
            eprintln!("[ERROR] Failed to start LAN P2P Swarm engine: {}", e);
            return ExitCode::from(1);
        }
    };

    println!(
        "[P2P] Seeder active at {} (subnet={}, udp_beacon_port={})",
        swarm.seeder.peer_url(),
        subnet_cidr,
        swarm.beacon.local_port()
    );

    let missing = cache.diff_missing_chunks(&resolution.manifest);
    if missing.is_empty() {
        println!("[CAS] All chunks already cached & SHA-256 verified (0 bytes needed).");
    } else {
        println!(
            "[P2P] Syncing {} missing delta chunks via LAN Swarm / Origin...",
            missing.len()
        );
        let t0 = system_unix_ms();
        match swarm.sync_missing_chunks(&missing) {
            Ok(stats) => {
                let elapsed = (system_unix_ms() - t0).max(1);
                println!(
                    "[P2P] Delta sync complete in {}ms (peer_hits={}, origin_hits={}, 307_redirects={}, 429_backoffs={})",
                    elapsed,
                    stats.peer_hits,
                    stats.origin_hits,
                    stats.redirect_307_count,
                    stats.retry_429_count
                );
            }
            Err(e) => {
                eprintln!("[ERROR] Failed to download missing chunks: {}", e);
                return ExitCode::from(1);
            }
        }
    }

    // Step 4: Assemble target directory & verify full-file SHA-256
    let app_dir = cache.app_install_dir(&opts.role);
    let entry_path = match cache.assemble_to_dir(&resolution.manifest, &app_dir) {
        Ok(p) => p,
        Err(e) => {
            eprintln!("[ERROR] Failed to assemble '{}' into {:?}: {}", opts.role, app_dir, e);
            return ExitCode::from(1);
        }
    };
    println!("[CAS] Application assembled & verified: {:?}", entry_path);

    if opts.no_exec {
        if opts.keep_seeding_secs > 0 {
            println!(
                "[P2P] Holding LAN seeder open for {}s (--seed-seconds)...",
                opts.keep_seeding_secs
            );
            std::thread::sleep(Duration::from_secs(opts.keep_seeding_secs));
        }
        return ExitCode::SUCCESS;
    }

    // Step 5: Verify entry executable against signed manifest before launching
    if let Err(e) = resolution.manifest.verify_entry_executable(&entry_path) {
        eprintln!("[SECURITY] Refusing to launch {:?}: {}", entry_path, e);
        return ExitCode::from(1);
    }

    // Step 6: Spawn entry_exe with calibrated NTP offset & contest context env vars
    match spawn_entry_executable(&entry_path, &app_dir, &opts, clock.offset_ms()) {
        Ok(pid) => {
            println!(
                "[LAUNCH] Spawned {:?} (pid={}) successfully!",
                entry_path, pid
            );
            if opts.keep_seeding_secs > 0 {
                std::thread::sleep(Duration::from_secs(opts.keep_seeding_secs));
            }
            ExitCode::SUCCESS
        }
        Err(e) => {
            eprintln!("[ERROR] Failed to launch {:?}: {}", entry_path, e);
            ExitCode::from(1)
        }
    }
}

fn spawn_entry_executable(
    entry_path: &Path,
    working_dir: &Path,
    opts: &CliOptions,
    ntp_offset_ms: i64,
) -> Result<u32, String> {
    let ext = entry_path
        .extension()
        .and_then(|s| s.to_str())
        .unwrap_or("")
        .to_ascii_lowercase();

    let mut cmd = if ext == "bat" || ext == "cmd" {
        let mut c = Command::new("cmd.exe");
        c.arg("/C").arg(entry_path);
        c
    } else if ext == "py" {
        let mut c = Command::new("python");
        c.arg(entry_path);
        c
    } else {
        Command::new(entry_path)
    };

    cmd.current_dir(working_dir)
        .args(&opts.passthrough_args)
        .env("XCPC_SERVER_URL", &opts.server)
        .env("XCPC_ROLE", &opts.role)
        .env("XCPC_ROOM_ID", &opts.room)
        .env("XCPC_CLIENT_ID", &opts.client_id)
        .env("XCPC_NTP_OFFSET_MS", ntp_offset_ms.to_string());

    let child = cmd
        .spawn()
        .map_err(|e| format!("process spawn error: {}", e))?;
    Ok(child.id())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_cli_options_parsing() {
        let raw = vec![
            "--server".to_string(),
            "http://192.168.30.1:8080".to_string(),
            "--role".to_string(),
            "balloon-client".to_string(),
            "--room".to_string(),
            "room_302".to_string(),
            "--no-exec".to_string(),
        ];
        let parsed = CliOptions::parse_slice(&raw).expect("parse CLI options");
        assert_eq!(parsed.server, "http://192.168.30.1:8080");
        assert_eq!(parsed.role, "balloon-client");
        assert_eq!(parsed.room, "room_302");
        assert!(parsed.no_exec);
        assert!(parsed.client_id.starts_with("balloon-client_"));
    }
}
